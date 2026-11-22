//go:build windows

package discovery

import (
	"fmt"
	"syscall"
)

func setSocketOptions(fd uintptr) error {
	if err := syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("discovery: set SO_REUSEADDR: %w", err)
	}
	if err := syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1); err != nil {
		return fmt.Errorf("discovery: set SO_BROADCAST: %w", err)
	}
	return nil
}
