package chat

import (
	"errors"
	"net"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

var handshakeTimeout = wire.HandshakeTimeout

const (
	dialTimeout = 5 * time.Second
	byeTimeout  = 1 * time.Second
)

var errNotHello = errors.New("chat: first frame is not HELLO")

type conn struct {
	net.Conn
	r        *wire.Reader
	w        *wire.Writer
	outbound bool
}

func newConn(nc net.Conn, outbound bool) *conn {
	return &conn{Conn: nc, r: wire.NewReader(nc), w: wire.NewWriter(nc), outbound: outbound}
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

func (c *conn) sayBye() {
	c.SetWriteDeadline(time.Now().Add(byeTimeout))
	c.w.Bye()
	c.Close()
}
