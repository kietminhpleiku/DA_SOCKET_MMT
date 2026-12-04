package chat

import "sync"

type Session struct {
	PeerID string
	Name   string
	Addr   string

	mu    sync.Mutex
	conns []*conn
}

func (s *Session) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns) > 0
}

func (s *Session) add(c *conn) (first bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conns = append(s.conns, c)
	return len(s.conns) == 1
}

func (s *Session) remove(c *conn) (last bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.conns {
		if x == c {
			s.conns = append(s.conns[:i], s.conns[i+1:]...)
			return len(s.conns) == 0
		}
	}
	return false
}

func (s *Session) pick() *conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		if c.outbound {
			return c
		}
	}
	if len(s.conns) > 0 {
		return s.conns[0]
	}
	return nil
}
