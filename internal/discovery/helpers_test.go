package discovery

import (
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

// Shared fixtures for the discovery tests. IDs are the 8-hex form that
// presence.Decode requires.
const (
	testIDAlice = "aaaaaaaa"
	testIDBob   = "bbbbbbbb"
	testIDCarol = "cccccccc"
)

func testPeer(id, name string) Peer {
	return Peer{
		ID:       id,
		Name:     name,
		Status:   presence.StatusOnline,
		IP:       "192.168.1.10",
		TCPPort:  5000,
		LastSeen: time.Unix(1000, 0),
	}
}
