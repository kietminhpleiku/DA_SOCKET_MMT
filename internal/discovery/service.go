package discovery

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

type Config struct {
	Name      string
	ID        string
	TCPPort   int
	UDPPort   int
	Broadcast string
}

type EventKind int

const (
	PeerOnline EventKind = iota
	PeerUpdated
	PeerOffline
)

type Event struct {
	Kind EventKind
	Peer Peer
}

// Package variables, not constants, so tests can shorten them.
var (
	helloInterval = 3 * time.Second
	sweepInterval = 1 * time.Second
	peerTimeout   = 10 * time.Second
)

type Service struct {
	cfg    Config
	conn   *net.UDPConn
	table  *Table
	events chan Event

	done chan struct{}
	wg   sync.WaitGroup

	closeOnce sync.Once
	closeErr  error

	mu     sync.Mutex
	status presence.Status
	wake   chan struct{}
}

func Start(cfg Config) (*Service, error) {
	cfg.ID = strings.ToLower(cfg.ID) // Decode lowercases, so self-ignore must compare lowercased
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	conn, err := listenUDP(cfg.UDPPort)
	if err != nil {
		return nil, err
	}

	s := &Service{
		cfg:    cfg,
		conn:   conn,
		table:  new(Table),
		events: make(chan Event, 64),
		done:   make(chan struct{}),
		status: presence.StatusOnline,
		wake:   make(chan struct{}, 1),
	}

	s.sendHello() // one immediately, before the first tick

	s.wg.Add(3)
	go s.listenLoop()
	go s.sweepLoop()
	go s.broadcastLoop()
	return s, nil
}

func (s *Service) Events() <-chan Event { return s.events }
func (s *Service) Table() *Table        { return s.table }

func (s *Service) SetStatus(status string) {
	next := presence.Status(status)
	if !next.Valid() {
		return
	}

	s.mu.Lock()
	s.status = next
	s.mu.Unlock()

	select {
	case s.wake <- struct{}{}:
	default: // a wake is already pending
	}
}

func (s *Service) currentStatus() presence.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) Close() error {
	s.closeOnce.Do(func() {
		s.sendBye()
		close(s.done)
		s.closeErr = s.conn.Close() // unblocks ReadFromUDP
		s.wg.Wait()
		close(s.events)
	})
	return s.closeErr
}

func (c Config) validate() error {
	if err := (presence.Presence{
		Kind:    presence.KindHello,
		Name:    c.Name,
		TCPPort: c.TCPPort,
		Status:  presence.StatusOnline,
		ID:      c.ID,
	}).Validate(); err != nil {
		return fmt.Errorf("discovery: invalid config: %w", err)
	}
	if c.UDPPort < 1 || c.UDPPort > 65535 {
		return fmt.Errorf("discovery: invalid UDP port %d", c.UDPPort)
	}
	return nil
}

func listenUDP(port int) (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: controlSocket}

	pc, err := lc.ListenPacket(context.Background(), "udp4", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, fmt.Errorf("discovery: bind udp :%d: %w", port, err)
	}
	conn, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close()
		return nil, fmt.Errorf("discovery: unexpected packet connection %T", pc)
	}
	return conn, nil
}

func controlSocket(_, _ string, raw syscall.RawConn) error {
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		sockErr = setSocketOptions(fd)
	}); err != nil {
		return err
	}
	return sockErr
}

func (s *Service) broadcastLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(helloInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.sendHello()
		case <-s.wake:
			s.sendHello()
		case <-s.done:
			return
		}
	}
}

func (s *Service) sweepLoop() {
	defer s.wg.Done()

	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			for _, peer := range s.table.Sweep(time.Now(), peerTimeout) {
				s.emit(Event{Kind: PeerOffline, Peer: peer})
			}
		case <-s.done:
			return
		}
	}
}

func (s *Service) listenLoop() {
	defer s.wg.Done()

	buf := make([]byte, 2048)
	for {
		n, addr, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			return // socket closed, or a fatal read error
		}

		p, err := presence.Decode(buf[:n])
		if err != nil || p.ID == s.cfg.ID {
			continue // malformed, or our own broadcast
		}
		s.handle(p, addr.IP.String())
	}
}

func (s *Service) sendHello() {
	s.send(presence.Encode(presence.Presence{
		Kind:    presence.KindHello,
		Name:    s.cfg.Name,
		TCPPort: s.cfg.TCPPort,
		Status:  s.currentStatus(),
		ID:      s.cfg.ID,
	}))
}

func (s *Service) sendBye() {
	s.send(presence.Encode(presence.Presence{
		Kind: presence.KindBye,
		Name: s.cfg.Name,
		ID:   s.cfg.ID,
	}))
}

func (s *Service) send(payload string) {
	if payload == "" {
		return
	}

	data := []byte(payload)
	for _, target := range broadcastTargets(s.cfg.UDPPort, s.cfg.Broadcast, systemInterfaces()) {
		addr, err := net.ResolveUDPAddr("udp4", target)
		if err != nil {
			continue
		}
		_, _ = s.conn.WriteToUDP(data, addr) // one failed target must not stop the rest
	}
}

func (s *Service) handle(p presence.Presence, ip string) {
	switch p.Kind {
	case presence.KindHello:
		peer := peerFromPresence(p, ip, time.Now())
		added, changed := s.table.Upsert(peer)
		switch {
		case added:
			s.emit(Event{Kind: PeerOnline, Peer: peer})
		case changed:
			s.emit(Event{Kind: PeerUpdated, Peer: peer})
		}

	case presence.KindBye:
		if peer, ok := s.table.Remove(p.ID); ok {
			s.emit(Event{Kind: PeerOffline, Peer: peer})
		}
	}
}

func (s *Service) emit(event Event) {
	select {
	case s.events <- event:
	default:
		// Slow consumer: drop. The table stays authoritative.
	}
}
