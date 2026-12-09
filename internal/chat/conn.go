package chat

import (
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

var (
	handshakeTimeout = wire.HandshakeTimeout
	dialTimeout      = 5 * time.Second
	writeTimeout     = 10 * time.Second
	byeTimeout       = 1 * time.Second
)

// fileChunkTimeout bounds each network read while a file frame header or body is
// being consumed. It is applied per read and cleared between frames, so a
// stalled transfer fails instead of hanging, and an idle chat connection keeps
// no deadline at all. A non-positive value disables the bound.
var fileChunkTimeout = 30 * time.Second

var (
	errNotHello    = errors.New("chat: first frame is not HELLO")
	errConnClosing = errors.New("chat: connection is closing")
)

type conn struct {
	net.Conn
	r        *wire.Reader
	w        *wire.Writer
	outbound bool

	// writeMu serializes every write and its deadline with shutdown. The
	// embedded writer also serializes, but a deadline must cover the write it
	// belongs to, so it is set while this lock is held.
	writeMu sync.Mutex
	closing atomic.Bool
}

func newConn(nc net.Conn, outbound bool) *conn {
	return &conn{Conn: nc, r: wire.NewReader(nc), w: wire.NewWriter(nc), outbound: outbound}
}

// writeWithTimeout performs one bounded write. The closing check is repeated
// after the deadline is set so shutdown cannot be overridden by a write that
// raced past the first check, and every write resets the deadline so a later
// idle period is not affected by a stale value.
func (c *conn) writeWithTimeout(timeout time.Duration, write func() error) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.closing.Load() {
		return errConnClosing
	}
	if err := c.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	if c.closing.Load() {
		return errConnClosing
	}
	return write()
}

func (c *conn) writeHello(name, id string, port int, mode string) error {
	timeout := handshakeTimeout
	if writeTimeout < timeout {
		timeout = writeTimeout
	}
	return c.writeWithTimeout(timeout, func() error {
		return c.w.Hello(name, id, port, mode)
	})
}

func (c *conn) writeMsg(text string) error {
	return c.writeWithTimeout(writeTimeout, func() error {
		return c.w.Msg(text)
	})
}

func (c *conn) readHello() (wire.Frame, error) {
	c.SetReadDeadline(time.Now().Add(handshakeTimeout))
	defer c.SetReadDeadline(time.Time{})

	f, err := c.r.Read()
	if err != nil {
		return wire.Frame{}, err
	}
	if f.Type != wire.TypeHello {
		return wire.Frame{}, errNotHello
	}
	return f, nil
}

// armFileRead bounds the read of one file-frame header (and the previous body's
// trailer). A file-mode connection is a transfer stream, so a silent peer is cut
// off after the chunk timeout; runChat keeps no idle deadline at all.
func (c *conn) armFileRead() error {
	if fileChunkTimeout <= 0 {
		return nil
	}
	return c.SetReadDeadline(time.Now().Add(fileChunkTimeout))
}

// boundBody refreshes the read deadline before each read of a file body, so a
// sender that stalls mid-chunk fails the transfer instead of wedging the
// receiver. The receiver's own consumption stays the pacing signal.
func (c *conn) boundBody(r io.Reader) io.Reader {
	if fileChunkTimeout <= 0 {
		return r
	}
	return &deadlineReader{conn: c.Conn, r: r, timeout: fileChunkTimeout}
}

type deadlineReader struct {
	conn    net.Conn
	r       io.Reader
	timeout time.Duration
}

func (d *deadlineReader) Read(p []byte) (int, error) {
	if err := d.conn.SetReadDeadline(time.Now().Add(d.timeout)); err != nil {
		return 0, err
	}
	return d.r.Read(p)
}

// sayBye marks the connection as closing and interrupts any write already
// blocked on a stalled peer. The initial deadline is deliberately set before
// taking writeMu: SetWriteDeadline is safe to call concurrently with Write and
// it is the only way to unblock a write from outside that write's mutex.
func (c *conn) sayBye() {
	c.closing.Store(true)
	_ = c.SetWriteDeadline(time.Now().Add(byeTimeout))

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.SetWriteDeadline(time.Now().Add(byeTimeout))
	_ = c.w.Bye()
	_ = c.Close()
}
