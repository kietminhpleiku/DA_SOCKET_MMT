package app

import (
	"sync"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/discovery"
)

type ChatEntry struct {
	Sender string
	Text   string
	At     time.Time
	Self   bool
}

type PeerState struct {
	PeerID  string
	Name    string
	Addr    string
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
	cp := *ps
	return &cp
}

func (s *State) RecordIncoming(peerID, name, addr, text string, at time.Time) (isCurrent bool, unread int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ps := s.ensureLocked(peerID, name, addr)
	ps.History = append(ps.History, ChatEntry{
		Sender: ps.Name,
		Text:   text,
		At:     at,
		Self:   false,
	})

	if s.partner != nil && s.partner.PeerID == peerID {
		return true, 0
	}
	ps.Unread++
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
	})
}

func (s *State) DrainUnread(peerID string) []ChatEntry {
	s.mu.Lock()
	defer s.mu.Unlock()

	ps, ok := s.peers[peerID]
	if !ok || ps.Unread == 0 {
		return nil
	}
	n := ps.Unread
	if n > len(ps.History) {
		n = len(ps.History)
	}
	out := append([]ChatEntry(nil), ps.History[len(ps.History)-n:]...)
	ps.Unread = 0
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
		out = append(out, *ps)
	}
	return out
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
