package app

import (
	"errors"
	"fmt"
	"syscall"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/chat"
)

// Auto TCP-port selection: when the caller did not pick a port, the app
// listens on the first free port scanning upward from 5000, so several
// instances can share a host without passing --port by hand.
const (
	autoPortStart = 5000
	autoPortTries = 100
)

// startEngine returns a chat engine listening on the first free port in
// [start, start+tries). A port already in use is skipped; any other listen
// error aborts the scan and is returned as-is.
func startEngine(cfg chat.Config, logf func(string, ...any), start, tries int) (*chat.Engine, int, error) {
	for p := start; p < start+tries; p++ {
		cfg.Port = p
		engine, err := chat.New(cfg, logf)
		if err == nil {
			return engine, p, nil
		}
		if !isAddrInUse(err) {
			return nil, 0, fmt.Errorf("app: listen on TCP port %d: %w", p, err)
		}
	}
	return nil, 0, fmt.Errorf("app: no free TCP port in %d-%d; pass --port to choose one", start, start+tries-1)
}

func isAddrInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}
