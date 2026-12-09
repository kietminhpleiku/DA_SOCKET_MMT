//go:build !linux && !darwin && !windows

package tui

import "os"

func enableRawMode(_ *os.File) (func(), bool) {
	return nil, false
}
