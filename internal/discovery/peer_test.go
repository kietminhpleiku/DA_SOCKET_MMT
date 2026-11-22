package discovery

import (
	"testing"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

func TestPeerAddr(t *testing.T) {
	tests := []struct {
		name string
		peer Peer
		want string
	}{
		{
			name: "ipv4 host",
			peer: Peer{IP: "192.168.100.91", TCPPort: 5000},
			want: "192.168.100.91:5000",
		},
		{
			name: "ipv6 host",
			peer: Peer{IP: "::1", TCPPort: 5000},
			want: "[::1]:5000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.peer.Addr(); got != tt.want {
				t.Errorf("Addr() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPeerSameStateIgnoresLastSeen(t *testing.T) {
	base := testPeer(testIDAlice, "alice")
	later := base
	later.LastSeen = base.LastSeen.Add(5 * time.Second)

	if !base.sameState(later) {
		t.Fatal("sameState() = false for identical visible state with a newer LastSeen")
	}
}

func TestPeerSameStateDetectsVisibleChanges(t *testing.T) {
	base := testPeer(testIDAlice, "alice")
	tests := []struct {
		name   string
		mutate func(*Peer)
	}{
		{"name", func(p *Peer) { p.Name = "bob" }},
		{"status", func(p *Peer) { p.Status = presence.StatusAway }},
		{"ip", func(p *Peer) { p.IP = "192.168.1.11" }},
		{"tcp port", func(p *Peer) { p.TCPPort = 5001 }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			other := base
			tt.mutate(&other)

			if base.sameState(other) {
				t.Fatalf("sameState() = true after the %s changed", tt.name)
			}
		})
	}
}

func TestPeerFromPresence(t *testing.T) {
	now := time.Unix(1234, 0)
	got := peerFromPresence(presence.Presence{
		Kind:    presence.KindHello,
		Name:    "alice",
		TCPPort: 5000,
		Status:  presence.StatusAway,
		ID:      testIDAlice,
	}, "192.168.1.12", now)

	want := Peer{
		ID:       testIDAlice,
		Name:     "alice",
		Status:   presence.StatusAway,
		IP:       "192.168.1.12",
		TCPPort:  5000,
		LastSeen: now,
	}
	if got != want {
		t.Errorf("peerFromPresence() = %+v, want %+v", got, want)
	}
}
