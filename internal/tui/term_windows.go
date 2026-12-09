//go:build windows

package tui

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode = kernel32.NewProc("SetConsoleMode")
)

const (
	enableProcessedInput            = 0x0001
	enableLineInput                 = 0x0002
	enableEchoInput                 = 0x0004
	enableVirtualTerminalInput      = 0x0200
	enableVirtualTerminalProcessing = 0x0004
)

func enableRawMode(f *os.File) (func(), bool) {
	inHandle := syscall.Handle(f.Fd())
	var origIn uint32
	r1, _, _ := procGetConsoleMode.Call(uintptr(inHandle), uintptr(unsafe.Pointer(&origIn)))
	if r1 == 0 {
		return nil, false
	}

	rawIn := origIn
	rawIn &^= enableLineInput | enableEchoInput | enableProcessedInput
	rawIn |= enableVirtualTerminalInput
	r2, _, _ := procSetConsoleMode.Call(uintptr(inHandle), uintptr(rawIn))
	if r2 == 0 {
		return nil, false
	}

	outHandle, _ := syscall.GetStdHandle(syscall.STD_OUTPUT_HANDLE)
	var origOut uint32
	hasOut := false
	if outHandle != 0 && outHandle != syscall.InvalidHandle {
		if ok, _, _ := procGetConsoleMode.Call(uintptr(outHandle), uintptr(unsafe.Pointer(&origOut))); ok != 0 {
			hasOut = true
			_, _, _ = procSetConsoleMode.Call(uintptr(outHandle), uintptr(origOut|enableVirtualTerminalProcessing))
		}
	}

	return func() {
		_, _, _ = procSetConsoleMode.Call(uintptr(inHandle), uintptr(origIn))
		if hasOut {
			_, _, _ = procSetConsoleMode.Call(uintptr(outHandle), uintptr(origOut))
		}
	}, true
}
