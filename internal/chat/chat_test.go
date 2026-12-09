package chat

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

func useWriteTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := writeTimeout
	writeTimeout = d
	t.Cleanup(func() { writeTimeout = old })
}

func useByeTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := byeTimeout
	byeTimeout = d
	t.Cleanup(func() { byeTimeout = old })
}

func TestConnMessageWriteIsBounded(t *testing.T) {
	useWriteTimeout(t, 25*time.Millisecond)
	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()

	c := newConn(server, false)
	start := time.Now()
	err := c.writeMsg(strings.Repeat("x", 4096))
	if err == nil {
		t.Fatal("write to unread pipe succeeded, want timeout")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("bounded write took %s, want < 1s", elapsed)
	}
}

func TestConnHandshakeWriteIsBounded(t *testing.T) {
	useWriteTimeout(t, 25*time.Millisecond)
	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()

	c := newConn(server, true)
	start := time.Now()
	err := c.writeHello("me", "11111111", 1234, wire.ModeChat)
	if err == nil {
		t.Fatal("handshake write to unread pipe succeeded, want timeout")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("bounded handshake took %s, want < 1s", elapsed)
	}
}

func TestStalledSendDoesNotBlockEngineClose(t *testing.T) {
	useWriteTimeout(t, 5*time.Second)
	useByeTimeout(t, 50*time.Millisecond)

	e, err := New(Config{Name: "me", ID: "11111111", Port: 0}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	server, client := net.Pipe()
	defer client.Close()
	c := newConn(server, true)
	if !e.track(c) {
		t.Fatal("track rejected connection")
	}
	s := &Session{PeerID: "22222222", Name: "peer"}
	s.add(c)

	sendErr := make(chan error, 1)
	go func() {
		sendErr <- e.Send(s, strings.Repeat("y", 4096))
	}()

	time.Sleep(20 * time.Millisecond) // let the write block on the unread pipe

	start := time.Now()
	if err := e.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Close took %s, want < 1s despite stalled Send", elapsed)
	}

	select {
	case <-sendErr:
	case <-time.After(time.Second):
		t.Fatal("stalled Send did not return after Close")
	}
}

func TestSendOverPipePreservesFrame(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()

	c := newConn(server, true)
	s := &Session{PeerID: "22222222", Name: "peer"}
	s.add(c)
	e := &Engine{}

	frame := make(chan wire.Frame, 1)
	readErr := make(chan error, 1)
	go func() {
		f, err := wire.NewReader(client).Read()
		if err != nil {
			readErr <- err
			return
		}
		frame <- f
	}()

	if err := e.Send(s, "hello\nworld"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	select {
	case err := <-readErr:
		t.Fatalf("read frame: %v", err)
	case f := <-frame:
		if f.Type != wire.TypeMsg || f.Text != "hello\nworld" {
			t.Fatalf("frame = %#v, want MSG hello\\nworld", f)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out reading frame")
	}
}

func TestIdleSessionStaysConnectedAfterHandshake(t *testing.T) {
	old := handshakeTimeout
	handshakeTimeout = 30 * time.Millisecond
	t.Cleanup(func() { handshakeTimeout = old })

	server, client := net.Pipe()
	defer client.Close()
	defer server.Close()

	c := newConn(server, false)
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- wire.NewWriter(client).Hello("peer", "22222222", 4242, wire.ModeChat)
	}()

	if _, err := c.readHello(); err != nil {
		t.Fatalf("readHello: %v", err)
	}
	if err := <-writeDone; err != nil {
		t.Fatalf("write hello: %v", err)
	}

	e := &Engine{events: make(chan Event, 8), done: make(chan struct{})}
	s := &Session{PeerID: "22222222", Name: "peer"}
	go e.runChat(s, c, false)

	select {
	case ev := <-e.events:
		if ev.Kind != Connected {
			t.Fatalf("first event = %v, want Connected", ev.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Connected")
	}

	// Longer than the handshake read deadline: an idle connection must survive.
	time.Sleep(2 * handshakeTimeout)

	if err := wire.NewWriter(client).Msg("late"); err != nil {
		t.Fatalf("write late message: %v", err)
	}
	select {
	case ev := <-e.events:
		if ev.Kind != Message || ev.Text != "late" {
			t.Fatalf("event = %#v, want Message late", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("idle session was disconnected or message not delivered")
	}
}

func TestWriteAfterCloseFails(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()

	c := newConn(server, false)
	c.Close()
	if err := c.writeMsg("hi"); err == nil {
		t.Fatal("write after Close succeeded, want error")
	}
}
