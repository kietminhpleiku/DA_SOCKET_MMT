package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

func useFileWriteTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := fileWriteTimeout
	fileWriteTimeout = d
	t.Cleanup(func() { fileWriteTimeout = old })
}

// stallingPeer accepts one file connection, answers the handshake, then stops
// reading so the sender blocks on a full socket buffer.
func stallingPeer(t *testing.T) (addr string, closePeer func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	release := make(chan struct{})
	var once sync.Once
	stop := func() {
		once.Do(func() { close(release) })
		ln.Close()
	}
	t.Cleanup(stop)

	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()

		r := wire.NewReader(nc)
		hello, err := r.Read()
		if err != nil || hello.Type != wire.TypeHello {
			return
		}
		if err := wire.NewWriter(nc).Hello("peer", "22222222", 4321, wire.ModeFile); err != nil {
			return
		}
		<-release
	}()

	return ln.Addr().String(), stop
}

// receivingPeer accepts one file connection and drains the whole transfer.
func receivingPeer(t *testing.T) (addr string, body *bytes.Buffer, done <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	body = &bytes.Buffer{}
	errC := make(chan error, 1)
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			errC <- err
			return
		}
		defer nc.Close()

		r := wire.NewReader(nc)
		hello, err := r.Read()
		if err != nil {
			errC <- err
			return
		}
		if err := wire.NewWriter(nc).Hello("peer", "22222222", 4321, hello.Mode); err != nil {
			errC <- err
			return
		}
		frame, err := r.Read()
		if err != nil {
			errC <- err
			return
		}
		if frame.Type != wire.TypeFile {
			errC <- errors.New("expected FILE frame")
			return
		}
		if _, err := io.Copy(body, frame.Body); err != nil {
			errC <- err
			return
		}
		if _, err := r.Read(); err != nil && err != io.EOF {
			errC <- err
			return
		}
		errC <- nil
	}()

	return ln.Addr().String(), body, errC
}

func writeTempFile(t *testing.T, size int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "payload.bin")
	data := bytes.Repeat([]byte("0123456789abcdef"), size/16+1)[:size]
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func senderConfig() Config {
	return Config{Name: "me", ID: "11111111", Port: 1234, PeerID: "22222222", PeerName: "peer"}
}

// A cancelled send must stop promptly even when the peer never reads the body.
func TestSendCancelledWhilePeerStalls(t *testing.T) {
	addr, stop := stallingPeer(t)
	defer stop()

	ctx, cancel := context.WithCancel(context.Background())
	errC := make(chan error, 1)
	go func() {
		errC <- Send(ctx, senderConfig(), addr, writeTempFile(t, 4<<20), nil)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-errC:
		if err == nil {
			t.Fatal("cancelled send reported success")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("send error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled send did not return")
	}
}

// Without cancellation, a peer that stops reading must hit the per-write
// deadline instead of wedging the sender forever.
func TestSendHasPerChunkWriteDeadline(t *testing.T) {
	useFileWriteTimeout(t, 50*time.Millisecond)
	addr, stop := stallingPeer(t)
	defer stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errC := make(chan error, 1)
	go func() {
		errC <- Send(ctx, senderConfig(), addr, writeTempFile(t, 8<<20), nil)
	}()

	select {
	case err := <-errC:
		if err == nil {
			t.Fatal("send to a stalled peer reported success")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("send to a stalled peer ignored the write deadline")
	}
}

func TestSendDeliversBody(t *testing.T) {
	addr, body, done := receivingPeer(t)
	path := writeTempFile(t, 300<<10)
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var logs []string
	var mu sync.Mutex
	logf := func(format string, args ...any) {
		mu.Lock()
		logs = append(logs, format)
		mu.Unlock()
	}

	if err := Send(context.Background(), senderConfig(), addr, path, logf); err != nil {
		t.Fatalf("Send: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("peer: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("peer did not finish the transfer")
	}
	if !bytes.Equal(body.Bytes(), want) {
		t.Fatalf("received %d bytes, want %d", body.Len(), len(want))
	}
}

// SendAsync keeps its original fire-and-forget contract for existing callers.
func TestSendAsyncStillDelivers(t *testing.T) {
	addr, body, done := receivingPeer(t)
	path := writeTempFile(t, 64<<10)
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	finished := make(chan struct{})
	SendAsync(senderConfig(), addr, path, func(format string, args ...any) {
		if strings.Contains(format, "Sent") {
			close(finished)
		}
	})

	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("SendAsync did not report completion")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("peer: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("peer did not finish the transfer")
	}
	if !bytes.Equal(body.Bytes(), want) {
		t.Fatalf("received %d bytes, want %d", body.Len(), len(want))
	}
}

func TestSendReportsMissingFile(t *testing.T) {
	err := Send(context.Background(), senderConfig(), "127.0.0.1:1", filepath.Join(t.TempDir(), "missing.bin"), nil)
	if err == nil {
		t.Fatal("Send reported success for a missing file")
	}
}

func TestSendZeroByteFile(t *testing.T) {
	addr, body, done := receivingPeer(t)
	path := filepath.Join(t.TempDir(), "empty.bin")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Send(context.Background(), senderConfig(), addr, path, nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("peer: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("peer did not finish the empty transfer")
	}
	if body.Len() != 0 {
		t.Fatalf("peer received %d bytes for an empty file", body.Len())
	}
}

// A peer that answers in chat mode must fail the transfer cleanly.
func TestSendRejectsChatModeAnswer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		if _, err := wire.NewReader(nc).Read(); err != nil {
			return
		}
		_ = wire.NewWriter(nc).Hello("peer", "22222222", 4321, wire.ModeChat)
	}()

	err = Send(context.Background(), senderConfig(), ln.Addr().String(), writeTempFile(t, 1024), nil)
	if err == nil {
		t.Fatal("Send accepted a chat-mode answer for a file transfer")
	}
	if !strings.Contains(err.Error(), "file transfer mode") {
		t.Fatalf("Send error = %v, want a file-mode rejection", err)
	}
}
