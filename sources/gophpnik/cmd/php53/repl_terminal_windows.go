package main

import (
	"os"
	"syscall"
	"unsafe"
)

func init() {
	replTerminalColumns = func() int {
		var info struct {
			Size, Cursor [2]int16
			Attributes   uint16
			Window       [4]int16
			Maximum      [2]int16
		}
		proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleScreenBufferInfo")
		if ok, _, _ := proc.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&info))); ok != 0 {
			width := int(info.Window[2] - info.Window[0] + 1)
			if width > 0 {
				return width
			}
		}
		return 80
	}
	prepareREPLTerminal = func(file *os.File) (func(), bool) {
		handle := syscall.Handle(file.Fd())
		var original uint32
		if syscall.GetConsoleMode(handle, &original) != nil {
			return func() {}, false
		}
		setMode := syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")
		// Keep processed input (Ctrl-C); disable line input and echo. Modern Windows
		// consoles encode cursor/function keys as VT sequences for the line reader.
		mode := (original &^ uint32(0x0002|0x0004)) | 0x0200
		if ok, _, _ := setMode.Call(uintptr(handle), uintptr(mode)); ok == 0 {
			return func() {}, false
		}
		output := syscall.Handle(os.Stdout.Fd())
		var outputMode uint32
		if syscall.GetConsoleMode(output, &outputMode) != nil {
			setMode.Call(uintptr(handle), uintptr(original))
			return func() {}, false
		}
		if ok, _, _ := setMode.Call(uintptr(output), uintptr(outputMode|0x0004)); ok == 0 {
			setMode.Call(uintptr(handle), uintptr(original))
			return func() {}, false
		}
		return func() {
			setMode.Call(uintptr(handle), uintptr(original))
			setMode.Call(uintptr(output), uintptr(outputMode))
		}, true
	}
}
