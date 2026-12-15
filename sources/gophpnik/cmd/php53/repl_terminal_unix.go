//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"os"
	"syscall"
	"unsafe"
)

func init() {
	replTerminalColumns = func() int {
		var size struct{ Rows, Cols, X, Y uint16 }
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
		if errno == 0 && size.Cols > 0 {
			return int(size.Cols)
		}
		return 80
	}
	prepareREPLTerminal = func(file *os.File) (func(), bool) {
		fd := file.Fd()
		var original syscall.Termios
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, replGetTermios, uintptr(unsafe.Pointer(&original))); errno != 0 {
			return func() {}, false
		}
		mode := original
		// Preserve ISIG so Ctrl+C reaches the foreground interrupt handler.
		mode.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ECHONL | syscall.IEXTEN
		mode.Iflag &^= syscall.IXON
		mode.Cc[syscall.VMIN] = 1
		mode.Cc[syscall.VTIME] = 0
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, replSetTermios, uintptr(unsafe.Pointer(&mode))); errno != 0 {
			return func() {}, false
		}
		return func() { syscall.Syscall(syscall.SYS_IOCTL, fd, replSetTermios, uintptr(unsafe.Pointer(&original))) }, true
	}
}
