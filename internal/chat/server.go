package chat

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

func (e *Engine) acceptLoop() {
	for {
		nc, err := e.ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			e.logf("chat: accept: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if !e.spawn(func() { e.serveInbound(nc) }) {
			nc.Close()
		}
	}
}

func (e *Engine) serveInbound(nc net.Conn) {
	c := newConn(nc, false)
	if !e.track(c) {
		return
	}
	defer e.untrack(c)

	hello, err := c.readHello()
	if err != nil {
		e.logf("chat: handshake from %s: %v", nc.RemoteAddr(), err)
		return
	}
	if hello.ID == e.cfg.ID {
		return
	}
	if hello.Mode == wire.ModeFile && e.cfg.OnFile == nil {
		e.logf("chat: %s: file connection refused, no OnFile hook", nc.RemoteAddr())
		return
	}
	if err := c.writeHello(e.cfg.Name, e.cfg.ID, e.cfg.Port, hello.Mode); err != nil {
		return
	}

	s := e.session(hello.ID, hello.Name, listenAddr(nc, hello.Port))
	if hello.Mode == wire.ModeFile {
		e.runFiles(s, c)
		return
	}
	e.runChat(s, c, false)
}

func (e *Engine) runChat(s *Session, c *conn, alwaysAnnounce bool) {
	if first := s.add(c); first || alwaysAnnounce {
		e.emit(Event{Kind: Connected, Session: s})
	}
	defer func() {
		if last := s.remove(c); last {
			e.emit(Event{Kind: Disconnected, Session: s})
		}
	}()

	for {
		f, err := c.r.Read()
		if err == io.EOF {
			return
		}
		if err != nil {
			e.emit(Event{Kind: Error, Session: s, Err: fmt.Errorf("connection to %s: %w", s.Name, err)})
			return
		}
		switch f.Type {
		case wire.TypeMsg:
			e.emit(Event{Kind: Message, Session: s, Text: f.Text})
		case wire.TypeBye:
			return
		default:
			err := fmt.Errorf("connection to %s: unexpected %s frame", s.Name, f.Type)
			e.emit(Event{Kind: Error, Session: s, Err: err})
			return
		}
	}
}

func (e *Engine) runFiles(s *Session, c *conn) {
	for {
		if err := c.armFileRead(); err != nil {
			e.emit(Event{Kind: Error, Session: s, Err: fmt.Errorf("file connection from %s: %w", s.Name, err)})
			return
		}
		f, err := c.r.Read()
		if err == io.EOF {
			return
		}
		if err != nil {
			e.emit(Event{Kind: Error, Session: s, Err: fmt.Errorf("file connection from %s: %w", s.Name, err)})
			return
		}
		switch f.Type {
		case wire.TypeFile:
			err := e.cfg.OnFile(s.PeerID, s.Name, bufio.NewReader(c.boundBody(f.Body)), f.FileName, f.Size)
			if err != nil {
				e.emit(Event{Kind: Error, Session: s, Err: fmt.Errorf("file %q from %s: %w", f.FileName, s.Name, err)})
				return
			}
		case wire.TypeBye:
			return
		default:
			err := fmt.Errorf("file connection from %s: unexpected %s frame", s.Name, f.Type)
			e.emit(Event{Kind: Error, Session: s, Err: err})
			return
		}
	}
}

func listenAddr(nc net.Conn, port int) string {
	host, _, _ := net.SplitHostPort(nc.RemoteAddr().String())
	return net.JoinHostPort(host, strconv.Itoa(port))
}
