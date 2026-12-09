package app

import (
	"sync"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/chat"
)

// sendQueueCapacity bounds both pending and in-flight ordinary sends. One
// worker serializes them, preserving input order without running a goroutine
// per message.
const sendQueueCapacity = 32

type sendRequest struct {
	Partner Partner
	Session *chat.Session
	Text    string
}

type sendResult struct {
	Partner Partner
	Text    string
	Err     error
}

// sendQueue is a bounded FIFO with a single worker. enqueue never blocks the
// event loop; it returns false when the queue is full or shutting down. The
// worker only transports results: recording history and printing stay in the
// app event loop.
type sendQueue struct {
	mu      sync.Mutex
	closing bool

	send     func(*chat.Session, string) error
	requests chan sendRequest
	resCh    chan sendResult
	slots    chan struct{}
	done     chan struct{}
	doneOnce sync.Once
}

func newSendQueue(capacity int, send func(*chat.Session, string) error) *sendQueue {
	if capacity < 1 {
		capacity = 1
	}
	q := &sendQueue{
		send:     send,
		requests: make(chan sendRequest, capacity),
		resCh:    make(chan sendResult, capacity),
		slots:    make(chan struct{}, capacity),
		done:     make(chan struct{}),
	}
	go q.run()
	return q
}

func (q *sendQueue) enqueue(req sendRequest) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closing {
		return false
	}
	select {
	case <-q.done:
		return false
	default:
	}

	// A slot covers a request until its result has been queued. Because the
	// slots and requests channels have the same capacity, taking a slot also
	// guarantees room in requests, so the send below cannot block while holding
	// q.mu.
	select {
	case q.slots <- struct{}{}:
	default:
		return false
	}
	select {
	case q.requests <- req:
		return true
	case <-q.done:
		<-q.slots
		return false
	}
}

func (q *sendQueue) results() <-chan sendResult { return q.resCh }

// closeInput stops accepting work and lets the worker drain everything that
// was already accepted, including requests still in flight. The worker closes
// the results channel when it finishes.
func (q *sendQueue) closeInput() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closing {
		return
	}
	q.closing = true
	close(q.requests)
}

// cancel stops the worker promptly. Pending requests are dropped, not drained,
// and a result that is not already buffered is abandoned so cancellation can
// never leave the worker blocked on the results channel.
func (q *sendQueue) cancel() {
	q.doneOnce.Do(func() {
		close(q.done)
	})
}

func (q *sendQueue) run() {
	defer close(q.resCh)
	for {
		select {
		case <-q.done:
			return
		default:
		}

		select {
		case <-q.done:
			return
		case req, ok := <-q.requests:
			if !ok {
				return
			}
			// A cancel can race with a buffered request becoming ready.
			select {
			case <-q.done:
				return
			default:
			}

			err := q.send(req.Session, req.Text)
			select {
			case q.resCh <- sendResult{Partner: req.Partner, Text: req.Text, Err: err}:
			case <-q.done:
				return
			}
			<-q.slots
		}
	}
}
