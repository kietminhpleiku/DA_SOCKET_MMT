package app

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/chat"
)

func collectResults(t *testing.T, q *sendQueue) []sendResult {
	t.Helper()
	var out []sendResult
	deadline := time.After(2 * time.Second)
	for {
		select {
		case res, ok := <-q.results():
			if !ok {
				return out
			}
			out = append(out, res)
		case <-deadline:
			t.Fatal("timed out waiting for send results")
		}
	}
}

func TestSendQueueProcessesFIFO(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	q := newSendQueue(4, func(_ *chat.Session, text string) error {
		mu.Lock()
		sent = append(sent, text)
		mu.Unlock()
		return nil
	})
	defer q.cancel()

	for _, text := range []string{"one", "two", "three"} {
		if !q.enqueue(sendRequest{Text: text}) {
			t.Fatalf("enqueue(%q) = false, want true", text)
		}
	}
	q.closeInput()

	results := collectResults(t, q)
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	for i, want := range []string{"one", "two", "three"} {
		if results[i].Text != want {
			t.Fatalf("result %d = %q, want %q", i, results[i].Text, want)
		}
		if results[i].Err != nil {
			t.Fatalf("result %d error = %v", i, results[i].Err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 3 || sent[0] != "one" || sent[1] != "two" || sent[2] != "three" {
		t.Fatalf("send order = %#v, want FIFO", sent)
	}
}

func TestSendQueueFullReportsFailure(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	q := newSendQueue(1, func(_ *chat.Session, _ string) error {
		close(started)
		<-release
		return nil
	})
	defer q.cancel()

	if !q.enqueue(sendRequest{Text: "first"}) {
		t.Fatal("first enqueue = false, want true")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start first send")
	}
	if q.enqueue(sendRequest{Text: "second"}) {
		t.Fatal("second enqueue = true, want false while queue/in-flight is full")
	}

	close(release)
	q.closeInput()
	results := collectResults(t, q)
	if len(results) != 1 || results[0].Text != "first" {
		t.Fatalf("results = %#v, want only first", results)
	}
}

func TestSendQueueReportsSendFailure(t *testing.T) {
	wantErr := errors.New("peer gone")
	q := newSendQueue(2, func(_ *chat.Session, _ string) error { return wantErr })
	defer q.cancel()

	if !q.enqueue(sendRequest{Text: "hi"}) {
		t.Fatal("enqueue = false, want true")
	}
	q.closeInput()
	results := collectResults(t, q)
	if len(results) != 1 || !errors.Is(results[0].Err, wantErr) {
		t.Fatalf("results = %#v, want one error %v", results, wantErr)
	}
}

func TestSendQueueCancelStopsWithoutDraining(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	q := newSendQueue(3, func(_ *chat.Session, _ string) error {
		mu.Lock()
		calls++
		first := calls == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		return nil
	})
	defer q.cancel()

	for _, text := range []string{"one", "two", "three"} {
		if !q.enqueue(sendRequest{Text: text}) {
			t.Fatalf("enqueue(%q) = false, want true", text)
		}
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}

	q.cancel()
	close(release)

	done := make(chan struct{})
	go func() {
		for range q.results() {
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("results channel did not close after cancel")
	}

	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("send called %d times, want 1 (pending work must not be drained)", calls)
	}
}

func TestSendQueueGracefulDrainCompletesPendingWork(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var sent []string
	q := newSendQueue(3, func(_ *chat.Session, text string) error {
		mu.Lock()
		sent = append(sent, text)
		first := len(sent) == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		return nil
	})
	defer q.cancel()

	for _, text := range []string{"one", "two", "three"} {
		if !q.enqueue(sendRequest{Text: text}) {
			t.Fatalf("enqueue(%q) = false, want true", text)
		}
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}

	q.closeInput()
	close(release)

	results := collectResults(t, q)
	if len(results) != 3 {
		t.Fatalf("got %d results, want 3", len(results))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 3 || sent[0] != "one" || sent[1] != "two" || sent[2] != "three" {
		t.Fatalf("sent = %#v, want all pending messages in order", sent)
	}
}

func TestSendQueueRejectsEnqueueAfterCancel(t *testing.T) {
	q := newSendQueue(1, func(_ *chat.Session, _ string) error { return nil })
	q.cancel()
	if q.enqueue(sendRequest{Text: "late"}) {
		t.Fatal("enqueue after cancel = true, want false")
	}
}
