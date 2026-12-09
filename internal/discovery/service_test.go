package discovery

import (
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

// withTimings overrides the service's timing knobs for one test and restores
// them afterwards. Tests using it must not call t.Parallel.
func withTimings(t *testing.T, hello, sweep, timeout time.Duration) {
	t.Helper()
	oldHello, oldSweep, oldTimeout := helloInterval, sweepInterval, peerTimeout
	helloInterval, sweepInterval, peerTimeout = hello, sweep, timeout
	t.Cleanup(func() {
		helloInterval, sweepInterval, peerTimeout = oldHello, oldSweep, oldTimeout
	})
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatalf("reserve a UDP port: %v", err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func testConfig(name, id string, tcpPort, udpPort int) Config {
	return Config{
		Name:    name,
		ID:      id,
		TCPPort: tcpPort,
		UDPPort: udpPort,
	}
}

func startTestService(t *testing.T, cfg Config) *Service {
	t.Helper()
	service, err := Start(cfg)
	if err != nil {
		t.Fatalf("Start(%+v): %v", cfg, err)
	}
	t.Cleanup(func() { _ = service.Close() })
	return service
}

// sendDatagram delivers a raw presence payload by unicast to the local
// listener. This exercises parsing without depending on broadcast support.
func sendDatagram(t *testing.T, port int, payload string) {
	t.Helper()
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatalf("dial discovery port %d: %v", port, err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte(payload)); err != nil {
		t.Fatalf("write presence %q: %v", payload, err)
	}
}

func tryWaitEvent(events <-chan Event, timeout time.Duration, match func(Event) bool) (Event, bool) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				return Event{}, false
			}
			if match(event) {
				return event, true
			}
		case <-timer.C:
			return Event{}, false
		}
	}
}

func waitEvent(t *testing.T, events <-chan Event, timeout time.Duration, match func(Event) bool) Event {
	t.Helper()
	event, ok := tryWaitEvent(events, timeout, match)
	if !ok {
		t.Fatalf("timed out after %s waiting for a matching event", timeout)
	}
	return event
}

func assertNoEvent(t *testing.T, events <-chan Event, duration time.Duration, match func(Event) bool) {
	t.Helper()
	timer := time.NewTimer(duration)
	defer timer.Stop()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				return
			}
			if match(event) {
				t.Fatalf("unexpected event: %+v", event)
			}
		case <-timer.C:
			return
		}
	}
}

func eventually(t *testing.T, timeout time.Duration, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if condition() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func tablePeer(tbl *Table, id string) (Peer, bool) {
	for _, peer := range tbl.Snapshot() {
		if peer.ID == id {
			return peer, true
		}
	}
	return Peer{}, false
}

func tableHasPeer(tbl *Table, id string) bool {
	_, ok := tablePeer(tbl, id)
	return ok
}

func requireEventsClosed(t *testing.T, events <-chan Event) {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		case <-timer.C:
			t.Fatal("events channel was not closed by Close")
		}
	}
}

func TestStartRejectsInvalidConfig(t *testing.T) {
	base := testConfig("alice", testIDAlice, 5000, freeUDPPort(t))
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty name", func(c *Config) { c.Name = "" }},
		{"name with space", func(c *Config) { c.Name = "al ice" }},
		{"name too long", func(c *Config) { c.Name = strings.Repeat("a", 33) }},
		{"tcp port zero", func(c *Config) { c.TCPPort = 0 }},
		{"tcp port too high", func(c *Config) { c.TCPPort = 65536 }},
		{"udp port zero", func(c *Config) { c.UDPPort = 0 }},
		{"udp port too high", func(c *Config) { c.UDPPort = 65536 }},
		{"empty id", func(c *Config) { c.ID = "" }},
		{"short id", func(c *Config) { c.ID = "abc" }},
		{"non-hex id", func(c *Config) { c.ID = "zzzzzzzz" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			tt.mutate(&cfg)

			service, err := Start(cfg)
			if err == nil {
				if service != nil {
					_ = service.Close()
				}
				t.Fatalf("Start(%+v) succeeded, want a validation error", cfg)
			}
		})
	}
}

func TestStartAndClose(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, freeUDPPort(t)))

	if service.Table() == nil {
		t.Fatal("Table() = nil")
	}
	if err := service.Close(); err != nil {
		t.Fatalf("first Close() error: %v", err)
	}
	if err := service.Close(); err != nil {
		t.Fatalf("second Close() error: %v", err)
	}
	requireEventsClosed(t, service.Events())
}

func TestServiceLearnsPeerFromHello(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)

	event := waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	})
	if event.Peer.Name != "bob" ||
		event.Peer.Status != presence.StatusOnline ||
		event.Peer.IP != "127.0.0.1" ||
		event.Peer.TCPPort != 5001 {
		t.Fatalf("peer = %+v, want bob at 127.0.0.1:5001 online", event.Peer)
	}
	if got, want := event.Peer.Addr(), "127.0.0.1:5001"; got != want {
		t.Fatalf("Addr() = %q, want %q", got, want)
	}

	eventually(t, 2*time.Second, "bob in the table", func() bool {
		return tableHasPeer(service.Table(), testIDBob)
	})
	if tableHasPeer(service.Table(), testIDAlice) {
		t.Fatal("service listed itself in the table")
	}
}

func TestServiceIgnoresOwnID(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	sendDatagram(t, port, "HELLO|impostor|5999|away|"+testIDAlice)

	assertNoEvent(t, service.Events(), 300*time.Millisecond, func(Event) bool { return true })
	if got := service.Table().Snapshot(); len(got) != 0 {
		t.Fatalf("table = %+v, want empty after a self-datagram", got)
	}
}

func TestServiceIgnoresMalformedDatagrams(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	for _, payload := range []string{
		"",
		"not a presence frame",
		"HELLO|bad name|5000|online|" + testIDBob,
		"HELLO|bob|99999|online|" + testIDBob,
		"HELLO|bob|5000|sleeping|" + testIDBob,
		"HELLO|bob|5000|online|zzzzzzzz",
		"BYE|bob|",
	} {
		sendDatagram(t, port, payload)
	}

	assertNoEvent(t, service.Events(), 300*time.Millisecond, func(Event) bool { return true })
	if got := service.Table().Snapshot(); len(got) != 0 {
		t.Fatalf("table = %+v, want empty after malformed datagrams", got)
	}
}

func TestServiceUpdatesPeerOnChange(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)
	waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	})

	// An identical HELLO only refreshes LastSeen; it must not emit an update.
	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)
	assertNoEvent(t, service.Events(), 300*time.Millisecond, func(event Event) bool {
		return event.Kind == PeerUpdated && event.Peer.ID == testIDBob
	})

	sendDatagram(t, port, "HELLO|bob|5001|away|"+testIDBob)
	event := waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerUpdated && event.Peer.ID == testIDBob
	})
	if event.Peer.Status != presence.StatusAway {
		t.Fatalf("status = %q, want away", event.Peer.Status)
	}

	eventually(t, 2*time.Second, "bob marked away", func() bool {
		peer, ok := tablePeer(service.Table(), testIDBob)
		return ok && peer.Status == presence.StatusAway
	})
}

func TestServiceRemovesPeerOnBye(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)
	waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	})

	sendDatagram(t, port, "BYE|bob|"+testIDBob)
	waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOffline && event.Peer.ID == testIDBob
	})
	eventually(t, 2*time.Second, "bob removed", func() bool {
		return !tableHasPeer(service.Table(), testIDBob)
	})

	// A BYE for a peer we never saw is a no-op.
	sendDatagram(t, port, "BYE|carol|"+testIDCarol)
	assertNoEvent(t, service.Events(), 300*time.Millisecond, func(event Event) bool {
		return event.Kind == PeerOffline && event.Peer.ID == testIDCarol
	})
}

func TestServiceExpiresSilentPeer(t *testing.T) {
	withTimings(t, time.Hour, 20*time.Millisecond, 150*time.Millisecond)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)
	waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	})

	waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOffline && event.Peer.ID == testIDBob
	})
	if tableHasPeer(service.Table(), testIDBob) {
		t.Fatal("expired peer is still in the table")
	}
}

func TestServicesDiscoverEachOther(t *testing.T) {
	withTimings(t, 100*time.Millisecond, 50*time.Millisecond, time.Hour)
	port := freeUDPPort(t)

	alice := startTestService(t, testConfig("alice", testIDAlice, 5000, port))
	bob := startTestService(t, testConfig("bob", testIDBob, 5001, port))

	if _, ok := tryWaitEvent(alice.Events(), 5*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	}); !ok {
		t.Skip("broadcast unavailable in this environment")
	}
	if _, ok := tryWaitEvent(bob.Events(), 5*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDAlice
	}); !ok {
		t.Skip("broadcast unavailable in this environment")
	}

	if tableHasPeer(alice.Table(), testIDAlice) {
		t.Fatal("alice listed herself")
	}
	if tableHasPeer(bob.Table(), testIDBob) {
		t.Fatal("bob listed himself")
	}
	for name, peer := range map[string]Peer{
		"alice sees bob": func() Peer { p, _ := tablePeer(alice.Table(), testIDBob); return p }(),
		"bob sees alice": func() Peer { p, _ := tablePeer(bob.Table(), testIDAlice); return p }(),
	} {
		if peer.Status != presence.StatusOnline {
			t.Fatalf("%s: status = %q, want online", name, peer.Status)
		}
	}
}

func TestServiceCloseSendsBye(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)

	alice := startTestService(t, testConfig("alice", testIDAlice, 5000, port))
	bob := startTestService(t, testConfig("bob", testIDBob, 5001, port))

	if _, ok := tryWaitEvent(alice.Events(), 5*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	}); !ok {
		t.Skip("broadcast unavailable in this environment")
	}

	if err := bob.Close(); err != nil {
		t.Fatalf("bob.Close(): %v", err)
	}

	waitEvent(t, alice.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOffline && event.Peer.ID == testIDBob
	})
	eventually(t, 2*time.Second, "bob removed from alice's table", func() bool {
		return !tableHasPeer(alice.Table(), testIDBob)
	})
}

func TestServiceSetStatusBroadcastsImmediately(t *testing.T) {
	// A one-hour hello interval means only SetStatus can carry Alice's state
	// to Bob during this test.
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)

	alice := startTestService(t, testConfig("alice", testIDAlice, 5000, port))
	bob := startTestService(t, testConfig("bob", testIDBob, 5001, port))

	// Bob's startup HELLO is what Alice must observe.
	if _, ok := tryWaitEvent(alice.Events(), 5*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	}); !ok {
		t.Skip("broadcast unavailable in this environment")
	}

	alice.SetStatus("away")
	event := waitEvent(t, bob.Events(), 2*time.Second, func(event Event) bool {
		if event.Peer.ID != testIDAlice {
			return false
		}
		return event.Kind == PeerOnline || event.Kind == PeerUpdated
	})
	if event.Peer.Status != presence.StatusAway {
		t.Fatalf("alice status = %q, want away", event.Peer.Status)
	}

	alice.SetStatus("online")
	waitEvent(t, bob.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerUpdated &&
			event.Peer.ID == testIDAlice &&
			event.Peer.Status == presence.StatusOnline
	})
	eventually(t, 2*time.Second, "alice online in bob's table", func() bool {
		peer, ok := tablePeer(bob.Table(), testIDAlice)
		return ok && peer.Status == presence.StatusOnline
	})
}

func TestNextReadBackoff(t *testing.T) {
	if got := nextReadBackoff(0); got != readBackoffMin {
		t.Fatalf("nextReadBackoff(0) = %s, want %s", got, readBackoffMin)
	}
	if got := nextReadBackoff(readBackoffMin); got != 2*readBackoffMin {
		t.Fatalf("nextReadBackoff(min) = %s, want %s", got, 2*readBackoffMin)
	}
	if got := nextReadBackoff(readBackoffMax); got != readBackoffMax {
		t.Fatalf("nextReadBackoff(max) = %s, want %s", got, readBackoffMax)
	}
	if got := nextReadBackoff(readBackoffMax / 2); got != readBackoffMax {
		t.Fatalf("nextReadBackoff(max/2) = %s, want %s", got, readBackoffMax)
	}
	// The streak must keep doubling until it is capped, never exceed the cap.
	backoff := nextReadBackoff(0)
	for i := 0; i < 20; i++ {
		next := nextReadBackoff(backoff)
		if next < backoff || next > readBackoffMax {
			t.Fatalf("backoff went from %s to %s, want a monotonic value <= %s", backoff, next, readBackoffMax)
		}
		backoff = next
	}
	if backoff != readBackoffMax {
		t.Fatalf("backoff settled at %s, want %s", backoff, readBackoffMax)
	}
}

func TestNoteReadErrorLogsOncePerStreak(t *testing.T) {
	var logged []error
	old := readErrorLog
	readErrorLog = func(_ string, args ...any) {
		if len(args) == 1 {
			err, _ := args[0].(error)
			logged = append(logged, err)
		}
	}
	t.Cleanup(func() { readErrorLog = old })

	service := &Service{}
	sentinel := errors.New("boom")

	backoff := service.noteReadError(sentinel, 0)
	if backoff != readBackoffMin {
		t.Fatalf("first backoff = %s, want %s", backoff, readBackoffMin)
	}
	if len(logged) != 1 {
		t.Fatalf("logged %d errors after the first failure, want 1", len(logged))
	}

	for i := 0; i < 5; i++ {
		backoff = service.noteReadError(sentinel, backoff)
	}
	if len(logged) != 1 {
		t.Fatalf("logged %d errors during one streak, want 1", len(logged))
	}
	if backoff <= readBackoffMin {
		t.Fatalf("backoff = %s, want it to grow past %s", backoff, readBackoffMin)
	}

	// A successful read resets the streak: the next error is logged again.
	backoff = service.noteReadError(sentinel, 0)
	if len(logged) != 2 {
		t.Fatalf("logged %d errors after a new streak, want 2", len(logged))
	}
	if backoff != readBackoffMin {
		t.Fatalf("new streak backoff = %s, want %s", backoff, readBackoffMin)
	}
}

// An oversized datagram is truncated on Unix and rejected with WSAEMSGSIZE on
// Windows. Either way the loop must keep reading, so a valid HELLO that follows
// still reaches the table.
func TestServiceSurvivesOversizeDatagram(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	sendDatagram(t, port, "HELLO|"+strings.Repeat("x", 3000)+"|5001|online|"+testIDBob)
	sendDatagram(t, port, strings.Repeat("A", 4096))
	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)

	event := waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	})
	if event.Peer.Name != "bob" {
		t.Fatalf("peer = %+v, want bob", event.Peer)
	}
}

// A burst of junk must not stop the loop, starve it, or make it spin: the next
// valid HELLO is still handled and Close stays prompt.
func TestServiceSurvivesGarbageFlood(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	service := startTestService(t, testConfig("alice", testIDAlice, 5000, port))

	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatalf("dial discovery port %d: %v", port, err)
	}
	for i := 0; i < 200; i++ {
		if _, err := conn.Write([]byte("garbage payload without any separator")); err != nil {
			conn.Close()
			t.Fatalf("write garbage datagram %d: %v", i, err)
		}
	}
	conn.Close()

	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)
	waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	})

	start := time.Now()
	if err := service.Close(); err != nil {
		t.Fatalf("Close(): %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Close took %s, want it prompt", elapsed)
	}
	requireEventsClosed(t, service.Events())
}

// A recoverable read error (anything but net.ErrClosed) must not stop the
// listener. The first read is a synthetic error; the retry delegates to the
// real socket, so a valid HELLO that follows must still produce PeerOnline.
// Returning on any error makes this test time out.
func TestServiceRetriesAfterTransientReadError(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	cfg := testConfig("alice", testIDAlice, 5000, port)

	var injected atomic.Bool
	injectedErr := errors.New("injected transient read error")
	cfg.readFrom = func(conn *net.UDPConn, b []byte) (int, *net.UDPAddr, error) {
		if injected.CompareAndSwap(false, true) {
			return 0, nil, injectedErr
		}
		return conn.ReadFromUDP(b)
	}
	service := startTestService(t, cfg)

	sendDatagram(t, port, "HELLO|bob|5001|online|"+testIDBob)

	event := waitEvent(t, service.Events(), 2*time.Second, func(event Event) bool {
		return event.Kind == PeerOnline && event.Peer.ID == testIDBob
	})
	if event.Peer.Name != "bob" {
		t.Fatalf("peer = %+v, want bob", event.Peer)
	}
	if !injected.Load() {
		t.Fatal("the synthetic read error was never injected")
	}
}

// A read error that never clears must be retried with a bounded backoff, not a
// hot loop, and Close must win a pending pause immediately instead of waiting
// it out. The injected read never returns net.ErrClosed, so only the done
// select can end the loop.
func TestServiceBacksOffOnPersistentReadError(t *testing.T) {
	withTimings(t, time.Hour, time.Hour, time.Hour)
	port := freeUDPPort(t)
	cfg := testConfig("alice", testIDAlice, 5000, port)

	var reads atomic.Int64
	cfg.readFrom = func(*net.UDPConn, []byte) (int, *net.UDPAddr, error) {
		reads.Add(1)
		return 0, nil, errors.New("injected persistent read error")
	}

	oldLog := readErrorLog
	readErrorLog = func(string, ...any) {}
	t.Cleanup(func() { readErrorLog = oldLog })

	service := startTestService(t, cfg)

	// Four attempts require the doubling pause (5+10+20 ms): the loop survived
	// the error and retried. Returning on the first error stays at one read.
	eventually(t, 2*time.Second, "four read attempts", func() bool {
		return reads.Load() >= 4
	})

	before := reads.Load()
	time.Sleep(100 * time.Millisecond)
	if delta := reads.Load() - before; delta > 20 {
		t.Fatalf("%d reads in 100 ms after backoff, want a bounded number", delta)
	}

	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- service.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close(): %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not return within 1s while a read backoff was pending")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Close took %s, want it prompt", elapsed)
	}
}
