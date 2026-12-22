//go:build windows

// A stand-in for the game in the Windows test: it opens a window, loads Direct3D by name
// like the game does, and writes down which file it got.
package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func main() {
	runtime.LockOSThread()
	user := windows.NewLazySystemDLL("user32.dll")
	class, _ := syscall.UTF16PtrFromString("STATIC")
	title, _ := syscall.UTF16PtrFromString("Stand-in for the game")
	user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), 0x10CF0000, 50, 50, 400, 200, 0, 0, 0, 0)
	user.NewProc("SetTimer").Call(0, 0, 500, 0)
	exe, _ := os.Executable()
	var msg [64]byte
	for i := 0; i < 60; i++ {
		user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		h, err := windows.LoadLibrary("d3d11.dll")
		if err != nil {
			continue
		}
		var b [1024]uint16
		windows.GetModuleFileName(h, &b[0], uint32(len(b)))
		os.WriteFile(filepath.Join(filepath.Dir(exe), "d3d11.txt"), []byte(windows.UTF16ToString(b[:])), 0o644)
	}
}
