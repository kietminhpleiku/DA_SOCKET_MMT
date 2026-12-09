package chat

import (
	"bufio"
	"io"
	"net"
	"testing"
	"time"
)

func useFileChunkTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := fileChunkTimeout
	fileChunkTimeout = d
	t.Cleanup(func() { fileChunkTimeout = old })
}

// A peer that sends a FILE header and then stalls must not wedge the receiver
// forever: body reads are bounded per chunk, while an idle chat connection keeps
// no deadline at all.
func TestFileBodyReadIsBounded(t *testing.T) {
	useFileChunkTimeout(t, 50*time.Millisecond)

	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()

	bodyErr := make(chan error, 1)
	e := &Engine{
		events: make(chan Event, 8),
		done:   make(chan struct{}),
		cfg: Config{
			Name: "me",
			ID:   "11111111",
			OnFile: func(_, _ string, r *bufio.Reader, _ string, _ int64) error {
				_, err := io.Copy(io.Discard, r)
				bodyErr <- err
				return err
			},
		},
	}
	c := newConn(server, false)
	s := &Session{PeerID: "22222222", Name: "peer", Addr: "127.0.0.1:1"}

	done := make(chan struct{})
	go func() {
		e.runFiles(s, c)
		close(done)
	}()

	// FILE header for 1000 bytes, then no body.
	if _, err := io.WriteString(client, "FILE|a.bin|1000|"); err != nil {
		t.Fatalf("write header: %v", err)
	}

	select {
	case err := <-bodyErr:
		if err == nil {
			t.Fatal("stalled body read returned no error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("receiver body read was not bounded")
	}

	select {
	case ev := <-e.events:
		if ev.Kind != Error {
			t.Fatalf("event = %#v, want Error after a stalled body", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no Error event after the body read failed")
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runFiles stayed alive after the failed body")
	}
}

// A peer that completes the handshake and then sends nothing must not hold a
// file connection open forever.
func TestFileHeaderReadIsBounded(t *testing.T) {
	useFileChunkTimeout(t, 40*time.Millisecond)

	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()

	e := &Engine{
		events: make(chan Event, 8),
		done:   make(chan struct{}),
		cfg:    Config{Name: "me", ID: "11111111"},
	}
	c := newConn(server, false)
	s := &Session{PeerID: "22222222", Name: "peer", Addr: "127.0.0.1:1"}

	done := make(chan struct{})
	go func() {
		e.runFiles(s, c)
		close(done)
	}()

	select {
	case ev := <-e.events:
		if ev.Kind != Error {
			t.Fatalf("event = %#v, want Error after a silent peer", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("file header read was not bounded")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runFiles stayed alive after the header read failed")
	}
}

// A complete transfer followed by BYE must still exit cleanly while the chunk
// timeout is armed, so the bound does not break healthy transfers.
func TestFileTransferCompletesWithinChunkTimeout(t *testing.T) {
	useFileChunkTimeout(t, 2*time.Second)

	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()

	received := make(chan string, 1)
	e := &Engine{
		events: make(chan Event, 8),
		done:   make(chan struct{}),
		cfg: Config{
			Name: "me",
			ID:   "11111111",
			OnFile: func(_, _ string, r *bufio.Reader, _ string, size int64) error {
				buf := make([]byte, size)
				if _, err := io.ReadFull(r, buf); err != nil {
					return err
				}
				received <- string(buf)
				return nil
			},
		},
	}
	c := newConn(server, false)
	s := &Session{PeerID: "22222222", Name: "peer", Addr: "127.0.0.1:1"}

	done := make(chan struct{})
	go func() {
		e.runFiles(s, c)
		close(done)
	}()

	if _, err := io.WriteString(client, "FILE|a.bin|6|abcdef|BYE|"); err != nil {
		t.Fatalf("write frames: %v", err)
	}
	select {
	case got := <-received:
		if got != "abcdef" {
			t.Fatalf("body = %q, want abcdef", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("body not delivered")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runFiles did not exit after BYE")
	}
	select {
	case ev := <-e.events:
		t.Fatalf("unexpected event after a healthy transfer: %#v", ev)
	default:
	}
}
