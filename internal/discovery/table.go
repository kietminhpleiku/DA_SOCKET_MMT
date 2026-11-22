package discovery

import (
	"slices"
	"strings"
	"sync"
	"time"
)

type Table struct {
	mu    sync.RWMutex
	peers map[string]Peer
}

func (t *Table) Upsert(p Peer) (added, changed bool) {
	if p.ID == "" {
		return false, false
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.peers == nil {
		t.peers = make(map[string]Peer)
	}

	old, exists := t.peers[p.ID]
	if !exists {
		t.peers[p.ID] = p
		return true, true
	}

	changed = !old.sameState(p)
	t.peers[p.ID] = p
	return false, changed
}

func (t *Table) Remove(id string) (Peer, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	p, ok := t.peers[id]
	if ok {
		delete(t.peers, id)
	}
	return p, ok
}

func (t *Table) Snapshot() []Peer {
	t.mu.RLock()
	out := make([]Peer, 0, len(t.peers))
	for _, p := range t.peers {
		out = append(out, p)
	}
	t.mu.RUnlock()

	sortPeers(out)
	return out
}

func (t *Table) Sweep(now time.Time, timeout time.Duration) []Peer {
	if timeout <= 0 {
		return nil
	}

	t.mu.Lock()
	var expired []Peer
	for id, p := range t.peers {
		if now.Sub(p.LastSeen) > timeout {
			expired = append(expired, p)
			delete(t.peers, id)
		}
	}
	t.mu.Unlock()

	sortPeers(expired)
	return expired
}

func sortPeers(ps []Peer) {
	slices.SortFunc(ps, func(a, b Peer) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}
