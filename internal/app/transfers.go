package app

import (
	"context"
	"sync"
	"time"
)

// transferDrainTimeout bounds how long shutdown waits for outgoing file
// transfers. Cancelling closes each transfer's connection, which interrupts a
// blocked read or write immediately, so the wait is normally very short.
var transferDrainTimeout = 2 * time.Second

// transferTracker owns the background file sends. It gives them one context,
// refuses new work once shutdown started, and lets shutdown wait for them with a
// bound. Without it, a /send goroutine could outlive the TUI and print into a
// restored terminal, or keep a socket open during engine teardown.
type transferTracker struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	closed bool
}

func newTransferTracker(parent context.Context) *transferTracker {
	ctx, cancel := context.WithCancel(parent)
	return &transferTracker{ctx: ctx, cancel: cancel}
}

// start runs fn with the tracker context. It reports false when shutdown already
// began, in which case fn is not run.
func (t *transferTracker) start(fn func(context.Context)) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.wg.Add(1)
	ctx := t.ctx
	go func() {
		defer t.wg.Done()
		fn(ctx)
	}()
	return true
}

// shutdown stops accepting transfers, cancels the running ones, and waits up to
// timeout for them to return. It reports whether every transfer finished. The
// waiting goroutine is abandoned only when the bound expires; it exits as soon as
// the remaining transfers do.
func (t *transferTracker) shutdown(timeout time.Duration) bool {
	t.mu.Lock()
	if !t.closed {
		t.closed = true
		t.cancel()
	}
	t.mu.Unlock()

	done := make(chan struct{})
	go func() {
		t.wg.Wait()
		close(done)
	}()

	if timeout <= 0 {
		<-done
		return true
	}
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}
