package chat

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

type Config struct {
	Name string
	ID   string
	Port int

	OnFile func(peerID, peerName string, r *bufio.Reader, name string, size int64) error
}

type EventKind int

const (
	Connected EventKind = iota
	Disconnected
	Message
	Error
)

type Event struct {
	Kind    EventKind
	Session *Session
	Text    string
	Err     error
	At      time.Time
}

var ErrNotConnected = errors.New("chat: not connected")

type Engine struct {
	cfg    Config
	logf   func(string, ...any)
	ln     net.Listener
	events chan Event
	done   chan struct{}
	wg     sync.WaitGroup

	closeOnce sync.Once

	mu       sync.Mutex
	closed   bool
	sessions map[string]*Session
	conns    map[*conn]bool
}

func New(cfg Config, logf func(string, ...any)) (*Engine, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	cfg.ID = strings.ToLower(cfg.ID)
	if cfg.Port < 0 || cfg.Port > 65535 {
		return nil, fmt.Errorf("chat: invalid TCP port %d", cfg.Port)
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		return nil, fmt.Errorf("chat: listen on TCP port %d: %w", cfg.Port, err)
	}
	cfg.Port = ln.Addr().(*net.TCPAddr).Port

	if err := wire.NewWriter(io.Discard).Hello(cfg.Name, cfg.ID, cfg.Port, wire.ModeChat); err != nil {
		ln.Close()
		return nil, fmt.Errorf("chat: invalid name %q or id %q", cfg.Name, cfg.ID)
	}

	e := &Engine{
		cfg:      cfg,
		logf:     logf,
		ln:       ln,
		events:   make(chan Event, 128),
		done:     make(chan struct{}),
		sessions: make(map[string]*Session),
		conns:    make(map[*conn]bool),
	}
	e.spawn(e.acceptLoop)
	return e, nil
}

func (e *Engine) Events() <-chan Event { return e.events }

func (e *Engine) Session(peerID string) *Session {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sessions[strings.ToLower(peerID)]
}

func (e *Engine) ConnectAsync(peerID, name, addr string) {
	peerID = strings.ToLower(peerID)
	s := e.session(peerID, name, addr)
	e.spawn(func() {
		if s.Connected() {
			e.emit(Event{Kind: Connected, Session: s})
			return
		}

		nc, err := net.DialTimeout("tcp", addr, dialTimeout)
		if err != nil {
			e.emit(Event{Kind: Error, Session: s, Err: fmt.Errorf("cannot reach %s: %w", s.Name, err)})
			return
		}
		c := newConn(nc, true)
		if !e.track(c) {
			return
		}
		defer e.untrack(c)

		if err := e.dialHandshake(c, peerID); err != nil {
			e.emit(Event{Kind: Error, Session: s, Err: fmt.Errorf("cannot reach %s: %w", s.Name, err)})
			return
		}
		e.runChat(s, c, true)
	})
}

func (e *Engine) dialHandshake(c *conn, peerID string) error {
	if err := c.writeHello(e.cfg.Name, e.cfg.ID, e.cfg.Port, wire.ModeChat); err != nil {
		return err
	}
	hello, err := c.readHello()
	if err != nil {
		return err
	}
	if hello.ID != peerID {
		return fmt.Errorf("%s is not peer %s", c.RemoteAddr(), peerID)
	}
	if hello.Mode != wire.ModeChat {
		return fmt.Errorf("peer answered in %s mode", hello.Mode)
	}
	return nil
}

func (e *Engine) Send(s *Session, text string) error {
	if s == nil {
		return ErrNotConnected
	}
	c := s.pick()
	if c == nil {
		return ErrNotConnected
	}
	err := c.writeMsg(text)
	if err == wire.ErrMsgTooLarge || err == wire.ErrMalformed {
		return err
	}
	if err != nil {
		c.Close()
	}
	return err
}

func (e *Engine) Close() error {
	e.closeOnce.Do(func() {
		e.mu.Lock()
		e.closed = true
		conns := make([]*conn, 0, len(e.conns))
		for c := range e.conns {
			conns = append(conns, c)
		}
		e.mu.Unlock()

		close(e.done)
		e.ln.Close()
		for _, c := range conns {
			c.sayBye()
		}
		e.wg.Wait()
		close(e.events)
	})
	return nil
}

func (e *Engine) session(peerID, name, addr string) *Session {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[peerID]
	if s == nil {
		s = &Session{PeerID: peerID, Name: name, Addr: addr}
		e.sessions[peerID] = s
	}
	return s
}

func (e *Engine) spawn(fn func()) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		fn()
	}()
	return true
}

func (e *Engine) track(c *conn) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		c.Close()
		return false
	}
	e.conns[c] = true
	return true
}

func (e *Engine) untrack(c *conn) {
	e.mu.Lock()
	delete(e.conns, c)
	e.mu.Unlock()
	c.Close()
}

func (e *Engine) emit(ev Event) {
	ev.At = time.Now()
	select {
	case <-e.done:
		return
	default:
	}
	select {
	case e.events <- ev:
	case <-e.done:
	}
}
