//go:build discovery_service

package discovery

import (
	"net"
	"strings"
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
