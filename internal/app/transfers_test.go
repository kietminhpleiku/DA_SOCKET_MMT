package app

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/files"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

// start must refuse new transfers once shutdown began and must cancel the ones
// already running.
func TestTransferTrackerCancelsAndRefusesNewWork(t *testing.T) {
	tr := newTransferTracker(context.Background())

	started := make(chan struct{})
	stopped := make(chan struct{})
	if !tr.start(func(ctx context.Context) {
		close(started)
		defer close(stopped)
		<-ctx.Done()
	}) {
		t.Fatal("start rejected a transfer before shutdown")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("transfer did not start")
	}

	if !tr.shutdown(time.Second) {
		t.Fatal("shutdown timed out on a cancellable transfer")
	}
	select {
	case <-stopped:
	default:
		t.Fatal("shutdown returned before the transfer observed cancellation")
	}
	if tr.start(func(context.Context) {}) {
		t.Fatal("start accepted a transfer after shutdown")
	}
}

// A transfer that ignores cancellation must not block shutdown past the bound.
func TestTransferTrackerShutdownIsBounded(t *testing.T) {
	tr := newTransferTracker(context.Background())

	release := make(chan struct{})
	if !tr.start(func(context.Context) { <-release }) {
		t.Fatal("start rejected the transfer")
	}
	defer close(release)

	start := time.Now()
	done := tr.shutdown(50 * time.Millisecond)
	if done {
		t.Fatal("shutdown reported success while a transfer was still running")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("bounded shutdown took %s", elapsed)
	}
}

// Parent cancellation must reach tracked transfers without an explicit call.
func TestTransferTrackerFollowsParentContext(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	tr := newTransferTracker(parent)

	stopped := make(chan struct{})
	if !tr.start(func(ctx context.Context) {
		defer close(stopped)
		<-ctx.Done()
	}) {
		t.Fatal("start rejected the transfer")
	}

	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("parent cancellation did not reach the transfer")
	}
	tr.shutdown(time.Second)
}

// The tracker must stop a real outgoing transfer to a peer that stalls after the
// handshake, and shutdown must return promptly.
func TestTransferTrackerStopsStalledFileSend(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	release := make(chan struct{})
	defer close(release)
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		hello, err := wire.NewReader(nc).Read()
		if err != nil || hello.Type != wire.TypeHello {
			return
		}
		if err := wire.NewWriter(nc).Hello("peer", "22222222", 4321, wire.ModeFile); err != nil {
			return
		}
		<-release
	}()

	path := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(path, make([]byte, 8<<20), 0o644); err != nil {
		t.Fatal(err)
	}

	tr := newTransferTracker(context.Background())
	sendErr := make(chan error, 1)
	if !tr.start(func(ctx context.Context) {
		sendErr <- files.Send(ctx, files.Config{
			Name: "me", ID: "11111111", Port: 1234, PeerID: "22222222", PeerName: "peer",
		}, ln.Addr().String(), path, nil)
	}) {
		t.Fatal("start rejected the transfer")
	}

	time.Sleep(50 * time.Millisecond) // let the send block on the stalled peer

	start := time.Now()
	if !tr.shutdown(time.Second) {
		t.Fatal("shutdown did not stop the stalled transfer")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("shutdown took %s", elapsed)
	}

	select {
	case err := <-sendErr:
		if err == nil {
			t.Fatal("cancelled transfer reported success")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled transfer did not return")
	}
}
