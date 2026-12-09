package app

import (
	"strconv"
	"testing"
	"time"
)

func TestHistoryBoundedToNewestEntries(t *testing.T) {
	s := NewState()
	for i := 0; i < maxHistory+5; i++ {
		s.RecordIncoming("peer", "Peer", "addr", "m"+strconv.Itoa(i), time.Now())
	}

	got := s.EnsurePeer("peer", "", "")
	if len(got.History) != maxHistory {
		t.Fatalf("history length = %d, want %d", len(got.History), maxHistory)
	}
	if got.History[0].Text != "m5" {
		t.Fatalf("oldest retained = %q, want %q", got.History[0].Text, "m5")
	}
	last := "m" + strconv.Itoa(maxHistory+4)
	if got.History[len(got.History)-1].Text != last {
		t.Fatalf("newest retained = %q, want %q", got.History[len(got.History)-1].Text, last)
	}
}

func TestHistoryTrimReusesBacking(t *testing.T) {
	s := NewState()
	at := time.Now()
	for i := 0; i < maxHistory; i++ {
		s.RecordIncoming("peer", "Peer", "", "seed", at)
	}

	s.mu.Lock()
	ps := s.peers["peer"]
	// Force exactly one spare capacity slot. A true in-place trim keeps this
	// buffer and its base; a reslice-only trim moves the base and leaves a
	// smaller capacity behind.
	backing := make([]ChatEntry, maxHistory, maxHistory+1)
	copy(backing, ps.History)
	ps.History = backing
	baseBefore := &ps.History[0]
	capBefore := cap(ps.History)
	s.mu.Unlock()

	s.RecordIncoming("peer", "Peer", "", "newest", at)

	s.mu.Lock()
	baseAfter := &ps.History[0]
	capAfter := cap(ps.History)
	s.mu.Unlock()

	if capAfter != capBefore {
		t.Fatalf("trim changed capacity from %d to %d; a reslice-only trim erodes capacity instead of reusing the buffer", capBefore, capAfter)
	}
	if baseAfter != baseBefore {
		t.Fatal("trim moved the history base instead of overwriting in place")
	}
}

func TestHistoryTrimEvictsPrivateBacking(t *testing.T) {
	s := NewState()
	for i := 0; i < maxHistory; i++ {
		s.RecordIncoming("peer", "Peer", "", "m"+strconv.Itoa(i), time.Now())
	}

	s.mu.Lock()
	ps := s.peers["peer"]
	if len(ps.History) != maxHistory {
		s.mu.Unlock()
		t.Fatalf("initial history length = %d, want %d", len(ps.History), maxHistory)
	}
	s.mu.Unlock()

	s.RecordIncoming("peer", "Peer", "", "newest", time.Now())

	s.mu.Lock()
	hist := ps.History
	backing := hist[:cap(hist)]
	length := len(hist)
	first := hist[0].Text
	last := hist[length-1].Text
	retainsEvicted := false
	for _, e := range backing {
		if e.Text == "m0" {
			retainsEvicted = true
			break
		}
	}
	s.mu.Unlock()

	if length != maxHistory {
		t.Fatalf("history length = %d, want %d", length, maxHistory)
	}
	if first != "m1" {
		t.Fatalf("oldest retained = %q, want %q", first, "m1")
	}
	if last != "newest" {
		t.Fatalf("newest retained = %q, want %q", last, "newest")
	}
	// A reslice-only trim keeps the dropped entry in the original backing
	// array; a proper shift/overwrite or fixed buffer must not.
	if retainsEvicted {
		t.Fatal("evicted text is still retained in the private history backing array")
	}
}

func TestUnreadCountsRetainedIncomingMessagesNotSuffix(t *testing.T) {
	s := NewState()
	t0 := time.Now()
	s.RecordIncoming("p", "Peer", "", "a", t0)
	s.RecordOutgoing("p", "Peer", "", "me", "x", t0)
	s.RecordIncoming("p", "Peer", "", "b", t0)
	s.RecordOutgoing("p", "Peer", "", "me", "y", t0)

	if got := s.UnreadCount("p"); got != 2 {
		t.Fatalf("unread = %d, want 2", got)
	}
	got := s.DrainUnread("p")
	if len(got) != 2 || got[0].Text != "a" || got[1].Text != "b" {
		t.Fatalf("drained = %#v, want a then b", got)
	}
	if s.UnreadCount("p") != 0 {
		t.Fatal("unread not cleared after drain")
	}
	if again := s.DrainUnread("p"); again != nil {
		t.Fatalf("second drain = %#v, want nil", again)
	}

	s.RecordIncoming("p", "Peer", "", "c", t0)
	if got := s.DrainUnread("p"); len(got) != 1 || got[0].Text != "c" {
		t.Fatalf("drained after new message = %#v, want c", got)
	}
}

func TestUnreadCountBoundedByRetainedHistory(t *testing.T) {
	s := NewState()
	for i := 0; i < maxHistory+10; i++ {
		s.RecordIncoming("p", "Peer", "", "m"+strconv.Itoa(i), time.Now())
	}
	if got := s.UnreadCount("p"); got != maxHistory {
		t.Fatalf("unread = %d, want %d", got, maxHistory)
	}
	drained := s.DrainUnread("p")
	if len(drained) != maxHistory {
		t.Fatalf("drained %d messages, want %d", len(drained), maxHistory)
	}
	if drained[0].Text != "m10" {
		t.Fatalf("first retained unread = %q, want %q", drained[0].Text, "m10")
	}
}

func TestCurrentPeerMessagesMarkedRead(t *testing.T) {
	s := NewState()
	s.SetPartner(&Partner{PeerID: "p", Name: "Peer"})
	isCurrent, unread := s.RecordIncoming("p", "Peer", "", "hello", time.Now())
	if !isCurrent || unread != 0 {
		t.Fatalf("isCurrent=%v unread=%d, want true 0", isCurrent, unread)
	}
	if got := s.UnreadCount("p"); got != 0 {
		t.Fatalf("unread = %d, want 0", got)
	}

	ps := s.EnsurePeer("p", "", "")
	if len(ps.History) != 1 || !ps.History[0].Read {
		t.Fatalf("history = %#v, want one read entry", ps.History)
	}
}

func TestReturnedPeerStateDoesNotShareHistoryBackingArray(t *testing.T) {
	s := NewState()
	s.RecordIncoming("p", "Peer", "addr", "original", time.Now())

	got := s.EnsurePeer("p", "", "")
	got.History[0].Text = "mutated"
	got.History = append(got.History, ChatEntry{Text: "extra"})

	again := s.EnsurePeer("p", "", "")
	if again.History[0].Text != "original" {
		t.Fatalf("internal history mutated: %q", again.History[0].Text)
	}
	if len(again.History) != 1 {
		t.Fatalf("internal history length = %d, want 1", len(again.History))
	}

	known := s.KnownPeers()
	if len(known) != 1 {
		t.Fatalf("KnownPeers length = %d, want 1", len(known))
	}
	known[0].History[0].Text = "mutated again"
	final := s.EnsurePeer("p", "", "")
	if final.History[0].Text != "original" {
		t.Fatalf("KnownPeers exposed history backing array: %q", final.History[0].Text)
	}
}
