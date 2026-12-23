//go:build windows

// A stand-in for the game in the Windows test: it opens a window, loads Direct3D by name like the
// game does, writes down which file it got, and draws, so that the mod loader works as in the game.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DXGI_SWAP_CHAIN_DESC
type swapDesc struct {
	width, height, rateN, rateD, format, scan, scaling uint32
	samples, quality, usage, buffers                   uint32
	window                                             uintptr
	windowed, effect, flags                            uint32
}

func main() {
	runtime.LockOSThread()
	user := windows.NewLazySystemDLL("user32.dll")
	class, _ := syscall.UTF16PtrFromString("STATIC")
	title, _ := syscall.UTF16PtrFromString("Stand-in for the game")
	w, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), 0x10CF0000, 50, 50, 400, 200, 0, 0, 0, 0)
	exe, _ := os.Executable()
	note := func(name, text string) { os.WriteFile(filepath.Join(filepath.Dir(exe), name), []byte(text), 0o644) }
	peek, dispatch := user.NewProc("PeekMessageW"), user.NewProc("DispatchMessageW")

	var swap uintptr
	var loaded string
	for end := time.Now().Add(4 * time.Minute); time.Now().Before(end); time.Sleep(16 * time.Millisecond) {
		var msg [64]byte
		for {
			if r, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); r == 0 {
				break
			}
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
		if swap != 0 {
			vtable := *(**[18]uintptr)(unsafe.Pointer(swap))
			syscall.SyscallN(vtable[8], swap, 0, 0) // Present
			continue
		}
		h, err := windows.LoadLibrary("d3d11.dll")
		if err != nil {
			continue
		}
		var b [1024]uint16
		windows.GetModuleFileName(h, &b[0], uint32(len(b)))
		if name := windows.UTF16ToString(b[:]); name != loaded {
			loaded = name
			note("d3d11.txt", name)
		}
		if time.Until(end) > 235*time.Second {
			continue // the launcher gets time to put its library in
		}
		create, err := windows.GetProcAddress(h, "D3D11CreateDeviceAndSwapChain")
		if err != nil {
			continue
		}
		d := swapDesc{width: 400, height: 200, rateN: 60, rateD: 1, format: 28, samples: 1, usage: 0x20, buffers: 2, window: w, windowed: 1}
		var device, context uintptr
		var level uint32
		const warp = 5
		r, _, _ := syscall.SyscallN(create, 0, warp, 0, 0, 0, 0, 7, uintptr(unsafe.Pointer(&d)), uintptr(unsafe.Pointer(&swap)),
			uintptr(unsafe.Pointer(&device)), uintptr(unsafe.Pointer(&level)), uintptr(unsafe.Pointer(&context)))
		note("draws.txt", fmt.Sprintf("0x%x", uint32(r)))
		if r != 0 {
			swap = 0
			time.Sleep(time.Second)
		}
	}
}
