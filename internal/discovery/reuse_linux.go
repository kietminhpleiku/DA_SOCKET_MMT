//go:build linux

package discovery

import (
	"fmt"
	"syscall"
)

// Linux asm-generic value. syscall.SO_REUSEPORT is not defined on
// linux/amd64, 386 or arm. mips uses 0x200 instead of 0xf.
const soReusePort = 0xf

func setSocketOptions(fd uintptr) error {
	if err := syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("discovery: set SO_REUSEADDR: %w", err)
	}
	if err := syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soReusePort, 1); err != nil {
		return fmt.Errorf("discovery: set SO_REUSEPORT: %w", err)
	}
	if err := syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1); err != nil {
		return fmt.Errorf("discovery: set SO_BROADCAST: %w", err)
	}
	return nil
}
