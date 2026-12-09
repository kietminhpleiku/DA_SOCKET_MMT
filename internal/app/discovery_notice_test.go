package app

import (
	"testing"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/discovery"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

// feedDiscoveryEvent drives one discovery event through the handler and
// returns the lines printed by this call only.
func feedDiscoveryEvent(t *testing.T, a *App, ui *fakeLoopUI, ev discovery.Event) []string {
	t.Helper()
	before := len(ui.lines(t))
	a.handleDiscoveryEvent(ev)
	return ui.lines(t)[before:]
}

func TestDiscoveryNoticesPrintOnlyOnStatusChange(t *testing.T) {
	ui := &fakeLoopUI{}
	a := &App{cfg: Config{Name: "me"}, ui: ui, state: NewState()}
	peer := discovery.Peer{ID: "0011aabb", Name: "wEdoS", Status: presence.StatusOnline, IP: "10.0.0.5", TCPPort: 5000}

	// First appearance announces the status.
	got := feedDiscoveryEvent(t, a, ui, discovery.Event{Kind: discovery.PeerOnline, Peer: peer})
	want := []string{"[*] wEdoS is now online"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("online notice = %q, want %q", got, want)
	}

	// A table update that does not change the status (name or port edit,
	// repeated /status with the same value) must stay silent.
	samePort := peer
	samePort.TCPPort = 5001
	if got := feedDiscoveryEvent(t, a, ui, discovery.Event{Kind: discovery.PeerUpdated, Peer: samePort}); len(got) != 0 {
		t.Fatalf("status-unchanged update printed %q, want nothing", got)
	}

	// A real status change reprints the notice.
	away := peer
	away.Status = presence.StatusAway
	got = feedDiscoveryEvent(t, a, ui, discovery.Event{Kind: discovery.PeerUpdated, Peer: away})
	want = []string{"[*] wEdoS is now away"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("away notice = %q, want %q", got, want)
	}

	// Repeated away updates stay silent.
	if got := feedDiscoveryEvent(t, a, ui, discovery.Event{Kind: discovery.PeerUpdated, Peer: away}); len(got) != 0 {
		t.Fatalf("repeated away printed %q, want nothing", got)
	}

	// Going offline is a status change.
	got = feedDiscoveryEvent(t, a, ui, discovery.Event{Kind: discovery.PeerOffline, Peer: away})
	want = []string{"[*] wEdoS is now offline"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("offline notice = %q, want %q", got, want)
	}

	// Coming back online is a transition, so it prints again.
	got = feedDiscoveryEvent(t, a, ui, discovery.Event{Kind: discovery.PeerOnline, Peer: peer})
	want = []string{"[*] wEdoS is now online"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("return notice = %q, want %q", got, want)
	}
}

func TestDiscoveryNoticeUsesArrivedStatus(t *testing.T) {
	ui := &fakeLoopUI{}
	a := &App{cfg: Config{Name: "me"}, ui: ui, state: NewState()}
	awayPeer := discovery.Peer{ID: "0011aabb", Name: "wEdoS", Status: presence.StatusAway, IP: "10.0.0.5", TCPPort: 5000}

	// A peer whose first HELLO already says away must not be announced as online.
	got := feedDiscoveryEvent(t, a, ui, discovery.Event{Kind: discovery.PeerOnline, Peer: awayPeer})
	want := []string{"[*] wEdoS is now away"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("first-appearance notice = %q, want %q", got, want)
	}
}
