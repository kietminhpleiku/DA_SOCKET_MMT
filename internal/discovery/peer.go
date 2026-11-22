package discovery

import (
	"net"
	"strconv"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

type Peer struct {
	ID       string
	Name     string
	Status   presence.Status
	IP       string
	TCPPort  int
	LastSeen time.Time
}

func (p Peer) Addr() string {
	return net.JoinHostPort(p.IP, strconv.Itoa(p.TCPPort))
}

func (p Peer) sameState(q Peer) bool {
	return p.Name == q.Name &&
		p.Status == q.Status &&
		p.IP == q.IP &&
		p.TCPPort == q.TCPPort
}

func peerFromPresence(p presence.Presence, ip string, now time.Time) Peer {
	return Peer{
		ID:       p.ID,
		Name:     p.Name,
		Status:   p.Status,
		IP:       ip,
		TCPPort:  p.TCPPort,
		LastSeen: now,
	}
}
