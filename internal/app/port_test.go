package app

import (
	"fmt"
	"net"
	"testing"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/chat"
)

func testChatConfig() chat.Config {
	return chat.Config{Name: "me", ID: "0011aabb"}
}

func bindLocalPort(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("reserve a TCP port: %v", err)
	}
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func TestStartEngineUsesRequestedPortWhenFree(t *testing.T) {
	ln, port := bindLocalPort(t)
	ln.Close() // release; startEngine must take this exact port

	engine, got, err := startEngine(testChatConfig(), nil, port, 5)
	if err != nil {
		t.Fatalf("startEngine: %v", err)
	}
	defer engine.Close()

	if got != port {
		t.Fatalf("picked port %d, want %d", got, port)
	}
}

func TestStartEngineSkipsOccupiedPort(t *testing.T) {
	ln, port := bindLocalPort(t)
	defer ln.Close() // stays bound: the scan must move past it

	engine, got, err := startEngine(testChatConfig(), nil, port, 10)
	if err != nil {
		t.Fatalf("startEngine: %v", err)
	}
	defer engine.Close()

	if got == port {
		t.Fatalf("picked occupied port %d", got)
	}
	if got < port || got >= port+10 {
		t.Fatalf("picked port %d outside [%d, %d)", got, port, port+10)
	}
}

func TestStartEngineErrorsWhenRangeExhausted(t *testing.T) {
	ln1, port := bindLocalPort(t)
	defer ln1.Close()
	ln2, err := net.Listen("tcp", fmt.Sprintf(":%d", port+1))
	if err == nil {
		defer ln2.Close() // bound by us or already busy: either way occupied
	}

	_, _, err = startEngine(testChatConfig(), nil, port, 2)
	if err == nil {
		t.Fatal("startEngine succeeded with the whole range occupied")
	}
}
