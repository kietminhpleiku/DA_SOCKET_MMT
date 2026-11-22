package discovery

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestTableUpsertInsertsThenRefreshes(t *testing.T) {
	var tbl Table
	first := testPeer(testIDAlice, "alice")

	added, changed := tbl.Upsert(first)
	if !added || !changed {
		t.Fatalf("Upsert(new) = (%v, %v), want (true, true)", added, changed)
	}
	if got := tbl.Snapshot(); len(got) != 1 || got[0] != first {
		t.Fatalf("Snapshot() = %+v, want [%+v]", got, first)
	}

	later := first
	later.LastSeen = first.LastSeen.Add(3 * time.Second)
	added, changed = tbl.Upsert(later)
	if added || changed {
		t.Fatalf("Upsert(same state, newer LastSeen) = (%v, %v), want (false, false)", added, changed)
	}
	if got := tbl.Snapshot(); got[0].LastSeen != later.LastSeen {
		t.Fatalf("LastSeen = %v, want %v", got[0].LastSeen, later.LastSeen)
	}
}

func TestTableUpsertDetectsVisibleChanges(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Peer)
	}{
		{"name", func(p *Peer) { p.Name = "bob" }},
		{"status", func(p *Peer) { p.Status = "away" }},
		{"ip", func(p *Peer) { p.IP = "192.168.1.11" }},
		{"tcp port", func(p *Peer) { p.TCPPort = 5001 }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var tbl Table
			base := testPeer(testIDAlice, "alice")
			tbl.Upsert(base)

			next := base
			tt.mutate(&next)

			added, changed := tbl.Upsert(next)
			if added || !changed {
				t.Fatalf("Upsert(changed %s) = (%v, %v), want (false, true)", tt.name, added, changed)
			}
			if got := tbl.Snapshot()[0]; got != next {
				t.Fatalf("stored peer = %+v, want %+v", got, next)
			}
		})
	}
}

func TestTableUpsertKeysByID(t *testing.T) {
	var tbl Table
	tbl.Upsert(testPeer(testIDAlice, "minh"))
	tbl.Upsert(testPeer(testIDBob, "minh"))

	if got := tbl.Snapshot(); len(got) != 2 {
		t.Fatalf("two IDs with the same name yielded %d peers, want 2", len(got))
	}

	renamed := testPeer(testIDAlice, "quan")
	added, changed := tbl.Upsert(renamed)
	if added || !changed {
		t.Fatalf("Upsert(rename) = (%v, %v), want (false, true)", added, changed)
	}
	if got := tbl.Snapshot(); len(got) != 2 {
		t.Fatalf("rename created a new peer; got %d peers, want 2", len(got))
	}
}

func TestTableUpsertIgnoresEmptyID(t *testing.T) {
	var tbl Table
	added, changed := tbl.Upsert(Peer{Name: "alice", TCPPort: 5000})

	if added || changed {
		t.Fatalf("Upsert(empty ID) = (%v, %v), want (false, false)", added, changed)
	}
	if got := tbl.Snapshot(); len(got) != 0 {
		t.Fatalf("empty ID was stored: %+v", got)
	}
}

func TestTableRemove(t *testing.T) {
	var tbl Table
	peer := testPeer(testIDAlice, "alice")
	tbl.Upsert(peer)

	got, ok := tbl.Remove(testIDAlice)
	if !ok {
		t.Fatal("Remove(known ID) reported not found")
	}
	if got != peer {
		t.Fatalf("Remove() = %+v, want %+v", got, peer)
	}
	if got := tbl.Snapshot(); len(got) != 0 {
		t.Fatalf("Snapshot() after Remove = %+v, want empty", got)
	}

	if _, ok := tbl.Remove(testIDAlice); ok {
		t.Fatal("Remove(absent ID) reported found")
	}
}

func TestTableSweepRemovesOnlyExpired(t *testing.T) {
	now := time.Unix(10_000, 0)
	timeout := 10 * time.Second

	fresh := testPeer(testIDAlice, "alice")
	fresh.LastSeen = now.Add(-9900 * time.Millisecond)

	edge := testPeer(testIDBob, "bob")
	edge.LastSeen = now.Add(-timeout)

	stale := testPeer(testIDCarol, "carol")
	stale.LastSeen = now.Add(-timeout - 100*time.Millisecond)

	var tbl Table
	for _, peer := range []Peer{fresh, edge, stale} {
		tbl.Upsert(peer)
	}

	got := tbl.Sweep(now, timeout)
	if len(got) != 1 || got[0].ID != testIDCarol {
		t.Fatalf("Sweep() = %+v, want only %s", got, testIDCarol)
	}

	snap := tbl.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("Snapshot() after Sweep has %d peers, want 2", len(snap))
	}
	for _, peer := range snap {
		if peer.ID == testIDCarol {
			t.Fatal("expired peer is still in the table")
		}
	}
}

func TestTableSweepNonPositiveTimeoutRemovesNothing(t *testing.T) {
	var tbl Table
	tbl.Upsert(testPeer(testIDAlice, "alice"))

	for _, timeout := range []time.Duration{0, -time.Second} {
		if got := tbl.Sweep(time.Unix(10_000, 0), timeout); len(got) != 0 {
			t.Fatalf("Sweep(timeout=%v) = %+v, want none", timeout, got)
		}
	}
	if got := tbl.Snapshot(); len(got) != 1 {
		t.Fatalf("Snapshot() = %+v, want the peer to survive", got)
	}
}

func TestTableSnapshotOrdersByNameThenID(t *testing.T) {
	var tbl Table
	tbl.Upsert(testPeer("22222222", "alice"))
	tbl.Upsert(testPeer("11111111", "alice"))
	tbl.Upsert(testPeer(testIDBob, "bob"))

	want := []string{"11111111", "22222222", testIDBob}
	got := tbl.Snapshot()
	if len(got) != len(want) {
		t.Fatalf("Snapshot() has %d peers, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ID != want[i] {
			t.Fatalf("Snapshot()[%d].ID = %s, want %s (order %+v)", i, got[i].ID, want[i], got)
		}
	}
}

func TestTableSnapshotIsIndependent(t *testing.T) {
	var tbl Table
	tbl.Upsert(testPeer(testIDAlice, "alice"))

	snap := tbl.Snapshot()
	snap[0].Name = "mutated"
	snap = append(snap, testPeer(testIDBob, "bob"))

	again := tbl.Snapshot()
	if len(again) != 1 {
		t.Fatalf("Snapshot() after caller mutation has %d peers, want 1", len(again))
	}
	if again[0].Name != "alice" {
		t.Fatalf("caller mutation leaked into the table: Name = %q", again[0].Name)
	}
}

func TestTableConcurrentAccess(t *testing.T) {
	var tbl Table
	var wg sync.WaitGroup

	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				id := fmt.Sprintf("%08x", worker*1000+i)
				peer := testPeer(id, "peer")
				peer.LastSeen = time.Now()

				tbl.Upsert(peer)
				_ = tbl.Snapshot()
				if i%7 == 0 {
					_ = tbl.Sweep(time.Now(), time.Nanosecond)
				}
				if i%11 == 0 {
					tbl.Remove(id)
				}
				if i%13 == 0 {
					tbl.Remove(testIDCarol)
				}
			}
		}(worker)
	}

	wg.Wait()
}
