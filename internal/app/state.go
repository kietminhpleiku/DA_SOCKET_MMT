package app

import (
	"sync"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/discovery"
)

// maxHistory bounds the retained transcript per peer. It matches the ring
// buffer size documented in the project plan.
const maxHistory = 300

type ChatEntry struct {
	Sender string
	Text   string
	At     time.Time
	Self   bool
	// Read is only meaningful for incoming entries. Outgoing entries are always
	// safe to treat as read.
	Read bool
}

type PeerState struct {
	PeerID string
	Name   string
	Addr   string
	// Status is the last presence status announced for this peer. It drives
	// the "is now online/away/offline" notices: unchanged updates stay silent.
	Status  string
	Unread  int
	History []ChatEntry
}

type Partner struct {
	PeerID string
	Name   string
	Addr   string
}

type State struct {
	mu       sync.Mutex
	partner  *Partner
	peers    map[string]*PeerState
	lastList []discovery.Peer
}

func NewState() *State {
	return &State{
		peers: make(map[string]*PeerState),
	}
}

func (s *State) Partner() *Partner {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.partner == nil {
		return nil
	}
	cp := *s.partner
	return &cp
}

func (s *State) SetPartner(p *Partner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p == nil {
		s.partner = nil
		return
	}
	cp := *p
	s.partner = &cp
}

func (s *State) SetLastList(list []discovery.Peer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastList = append([]discovery.Peer(nil), list...)
}

func (s *State) LastList() []discovery.Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]discovery.Peer(nil), s.lastList...)
}

func (s *State) EnsurePeer(peerID, name, addr string) *PeerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps := s.ensureLocked(peerID, name, addr)
	cp := clonePeerState(ps)
	return &cp
}

func (s *State) RecordIncoming(peerID, name, addr, text string, at time.Time) (isCurrent bool, unread int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ps := s.ensureLocked(peerID, name, addr)
	isCurrent = s.partner != nil && s.partner.PeerID == peerID
	ps.History = append(ps.History, ChatEntry{
		Sender: ps.Name,
		Text:   text,
		At:     at,
		Self:   false,
		Read:   isCurrent,
	})
	if isCurrent {
		trimHistoryLocked(ps)
		return true, 0
	}
	ps.Unread++
	trimHistoryLocked(ps)
	return false, ps.Unread
}

func (s *State) RecordOutgoing(peerID, name, addr, selfName, text string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ps := s.ensureLocked(peerID, name, addr)
	ps.History = append(ps.History, ChatEntry{
		Sender: selfName,
		Text:   text,
		At:     at,
		Self:   true,
		Read:   true,
	})
	trimHistoryLocked(ps)
}

// DrainUnread replays and marks every retained unread incoming entry, in
// chronological order. Outgoing entries interleave with incoming ones once
// sends are asynchronous, so unread messages are not simply the newest suffix
// of the history slice.
func (s *State) DrainUnread(peerID string) []ChatEntry {
	s.mu.Lock()
	defer s.mu.Unlock()

	ps, ok := s.peers[peerID]
	if !ok || ps.Unread == 0 {
		return nil
	}
	out := make([]ChatEntry, 0, ps.Unread)
	for i := range ps.History {
		e := &ps.History[i]
		if e.Self || e.Read {
			continue
		}
		e.Read = true
		out = append(out, *e)
	}
	ps.Unread = 0
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *State) UnreadCount(peerID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ps, ok := s.peers[peerID]; ok {
		return ps.Unread
	}
	return 0
}

func (s *State) KnownPeers() []PeerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PeerState, 0, len(s.peers))
	for _, ps := range s.peers {
		out = append(out, clonePeerState(ps))
	}
	return out
}

// clonePeerState copies the history slice so callers cannot mutate the
// state's backing array or retain released entries through it.
func clonePeerState(ps *PeerState) PeerState {
	cp := *ps
	if len(ps.History) > 0 {
		cp.History = make([]ChatEntry, len(ps.History))
		copy(cp.History, ps.History)
	} else {
		cp.History = nil
	}
	return cp
}

// trimHistoryLocked keeps the newest maxHistory entries. It shifts the
// retained window over the same bounded buffer and zeroes the abandoned tail,
// so no allocation happens per message and evicted text can be reclaimed.
// An evicted unread incoming entry also leaves the retained unread count.
func trimHistoryLocked(ps *PeerState) {
	if len(ps.History) <= maxHistory {
		return
	}
	drop := len(ps.History) - maxHistory
	for _, e := range ps.History[:drop] {
		if !e.Self && !e.Read && ps.Unread > 0 {
			ps.Unread--
		}
	}
	copy(ps.History, ps.History[drop:])
	for i := len(ps.History) - drop; i < len(ps.History); i++ {
		ps.History[i] = ChatEntry{}
	}
	ps.History = ps.History[:maxHistory]
}

// SetPeerStatus records peerID's announced presence status and reports
// whether it changed from the previously recorded value.
func (s *State) SetPeerStatus(peerID, status string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ps := s.ensureLocked(peerID, "", "")
	if ps.Status == status {
		return false
	}
	ps.Status = status
	return true
}

func (s *State) ensureLocked(peerID, name, addr string) *PeerState {
	ps, ok := s.peers[peerID]
	if !ok {
		ps = &PeerState{PeerID: peerID}
		s.peers[peerID] = ps
	}
	if name != "" {
		ps.Name = name
	}
	if addr != "" {
		ps.Addr = addr
	}
	return ps
}
