//go:build darwin

package tui

import (
	"os"
	"syscall"
	"unsafe"
)

func enableRawMode(f *os.File) (func(), bool) {
	fd := f.Fd()
	var orig syscall.Termios
	if _, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		fd,
		syscall.TIOCGETA,
		uintptr(unsafe.Pointer(&orig)),
		0, 0, 0,
	); errno != 0 {
		return nil, false
	}

	raw := orig
	raw.Iflag &^= syscall.IXON | syscall.ICRNL | syscall.BRKINT | syscall.INPCK | syscall.ISTRIP
	raw.Lflag &^= syscall.ECHO | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0

	if _, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		fd,
		syscall.TIOCSETA,
		uintptr(unsafe.Pointer(&raw)),
		0, 0, 0,
	); errno != 0 {
		return nil, false
	}

	return func() {
		_, _, _ = syscall.Syscall6(
			syscall.SYS_IOCTL,
			fd,
			syscall.TIOCSETA,
			uintptr(unsafe.Pointer(&orig)),
			0, 0, 0,
		)
	}, true
}
