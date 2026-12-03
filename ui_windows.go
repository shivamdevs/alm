//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// Enable ANSI escape processing on Windows consoles (Windows 10+).
// If it can't be enabled (legacy console), fall back to plain output.
func init() {
	if !colorOn {
		return
	}
	const enableVirtualTerminalProcessing = 0x0004
	k32 := syscall.NewLazyDLL("kernel32.dll")
	getMode, setMode := k32.NewProc("GetConsoleMode"), k32.NewProc("SetConsoleMode")
	ok := true
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		var mode uint32
		h := f.Fd()
		if r, _, _ := getMode.Call(h, uintptr(unsafe.Pointer(&mode))); r == 0 {
			ok = false
			continue
		}
		if r, _, _ := setMode.Call(h, uintptr(mode|enableVirtualTerminalProcessing)); r == 0 {
			ok = false
		}
	}
	if !ok {
		colorOn = false
	}
}
