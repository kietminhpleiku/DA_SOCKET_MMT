package app

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/chat"
)

type fakeLoopUI struct {
	mu  sync.Mutex
	out []string
}

func (f *fakeLoopUI) Printf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = append(f.out, fmt.Sprintf(format, args...))
}

func (f *fakeLoopUI) SetPrompt(string) {}

// lines returns a copy of everything printed so far.
func (f *fakeLoopUI) lines(t *testing.T) []string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.out...)
}

func newLoopTestApp(t *testing.T, send func(*chat.Session, string) error) (*App, *fakeLoopUI) {
	t.Helper()
	ui := &fakeLoopUI{}
	a := &App{
		cfg:   Config{Name: "me"},
		ui:    ui,
		state: NewState(),
		sends: newSendQueue(1, send),
	}
	t.Cleanup(a.sends.cancel)
	return a, ui
}

func enqueueBlockedSend(t *testing.T, a *App, started chan struct{}) {
	t.Helper()
	if !a.sends.enqueue(sendRequest{Partner: Partner{PeerID: "p", Name: "Peer"}, Text: "queued"}) {
		t.Fatal("enqueue blocked send failed")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start the blocked send")
	}
}

func assertLoopStopsPromptly(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("input termination waited for the stalled send instead of stopping immediately")
	}
}

func TestRunLoopExplicitQuitStopsImmediately(t *testing.T) {
	for _, cmd := range []string{"/quit", "/exit"} {
		t.Run(cmd, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()

			a, _ := newLoopTestApp(t, func(_ *chat.Session, _ string) error {
				close(started)
				<-release
				return nil
			})
			enqueueBlockedSend(t, a, started)

			lines := make(chan string, 1)
			lines <- cmd
			done := make(chan struct{})
			go func() {
				a.runLoop(context.Background(), lines, nil, nil, func() bool { return false })
				close(done)
			}()

			assertLoopStopsPromptly(t, done)
			if ps := a.state.EnsurePeer("p", "", ""); len(ps.History) != 0 {
				t.Fatalf("queued send was recorded after immediate %s: %#v", cmd, ps.History)
			}
		})
	}
}

func TestRunLoopRawInputCloseStopsImmediately(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()

	a, _ := newLoopTestApp(t, func(_ *chat.Session, _ string) error {
		close(started)
		<-release
		return nil
	})
	enqueueBlockedSend(t, a, started)

	lines := make(chan string)
	close(lines)
	done := make(chan struct{})
	go func() {
		a.runLoop(context.Background(), lines, nil, nil, func() bool { return true })
		close(done)
	}()

	assertLoopStopsPromptly(t, done)
}

func TestRunLoopContextCancelStopsImmediately(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()

	a, _ := newLoopTestApp(t, func(_ *chat.Session, _ string) error {
		close(started)
		<-release
		return nil
	})
	enqueueBlockedSend(t, a, started)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		a.runLoop(ctx, make(chan string), nil, nil, func() bool { return false })
		close(done)
	}()

	assertLoopStopsPromptly(t, done)
}

func TestRunLoopPlainEOFStillDrains(t *testing.T) {
	old := sendDrainTimeout
	sendDrainTimeout = 2 * time.Second
	t.Cleanup(func() { sendDrainTimeout = old })

	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()

	a, _ := newLoopTestApp(t, func(_ *chat.Session, _ string) error {
		close(started)
		<-release
		return nil
	})
	enqueueBlockedSend(t, a, started)

	lines := make(chan string)
	close(lines)
	done := make(chan struct{})
	go func() {
		a.runLoop(context.Background(), lines, nil, nil, func() bool { return false })
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("plain EOF returned before the queued send was drained")
	case <-time.After(100 * time.Millisecond):
	}

	unblock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("plain EOF did not return after the queued send completed")
	}

	ps := a.state.EnsurePeer("p", "", "")
	if len(ps.History) != 1 || ps.History[0].Text != "queued" || !ps.History[0].Self {
		t.Fatalf("drained history = %#v, want one successful self message", ps.History)
	}
}
