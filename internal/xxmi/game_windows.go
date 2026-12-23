package xxmi

import (
	"errors"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	isIconic      = user32.NewProc("IsIconic")
	getWindowText = user32.NewProc("GetWindowTextW")
	setWindowText = user32.NewProc("SetWindowTextW")
	sendInput     = user32.NewProc("SendInput")
	keyState      = user32.NewProc("GetAsyncKeyState")
)

// The callback is made once, because Go cannot free one.
var (
	search  sync.Mutex
	wanted  uint32
	windowN int
	iconicN int
	onEach  = syscall.NewCallback(func(w windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(w, &pid)
		if pid == wanted && windows.IsWindowVisible(w) {
			windowN++
			if r, _, _ := isIconic.Call(uintptr(w)); r != 0 {
				iconicN++
			}
		}
		return 1
	})
)

// Game looks for the game and its window.
func Game() GameState {
	pid := process(GameExe)
	if pid == 0 {
		return GameState{}
	}
	search.Lock()
	defer search.Unlock()
	wanted, windowN, iconicN = pid, 0, 0
	windows.EnumWindows(onEach, nil)
	return GameState{Running: true, Minimized: windowN > 0 && windowN == iconicN}
}

type keyInput struct {
	kind uint32
	_    uint32
	vk   uint16
	scan uint16
	flag uint32
	time uint32
	_    uint32
	info uintptr
	_    [8]byte
}

// seen is long enough for the loader, which looks once per picture. A game in the background can be slow.
const seen = 250 * time.Millisecond

var pressing sync.Mutex

// Press presses a function key, 1 to 12, so that the mod loader in the game sees it. Either the app's
// window or the game has to be in front. Windows lets only an administrator send keys to the game,
// which runs with such rights itself. An old game was started before the loader knew the app's title.
func Press(f int, old bool) error {
	if f < 1 || f > 12 {
		return errors.New("there is no such key")
	}
	pressing.Lock()
	defer pressing.Unlock()
	w := windows.GetForegroundWindow()
	var pid uint32
	windows.GetWindowThreadProcessId(w, &pid)
	switch {
	case w == 0:
		return ErrNotInFront
	case pid == windows.GetCurrentProcessId() || pid == Window.Load():
		if old {
			return ErrNotInFront
		}
	case Admin() && pid == process(GameExe):
		// With Shift or the like held down, as while playing, it would be another hotkey.
		for _, k := range []uintptr{windows.VK_SHIFT, windows.VK_CONTROL, windows.VK_MENU, windows.VK_LWIN, windows.VK_RWIN} {
			if r, _, _ := keyState.Call(k); r&0x8000 != 0 {
				return ErrNotInFront
			}
		}
		return tap(f)
	default:
		return ErrNotInFront
	}
	var title [256]uint16
	getWindowText.Call(uintptr(w), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	name, err := windows.UTF16PtrFromString(KeyTitle)
	if err != nil {
		return err
	}
	if r, _, err := setWindowText.Call(uintptr(w), uintptr(unsafe.Pointer(name))); r == 0 {
		return err
	}
	defer setWindowText.Call(uintptr(w), uintptr(unsafe.Pointer(&title[0])))
	// The loader only looks at the keys while the title is there. It has to see the key up before and
	// after, or it takes the next press for the same one and does nothing.
	time.Sleep(seen)
	defer time.Sleep(seen)
	return tap(f)
}

func tap(f int) error {
	k := keyInput{kind: 1, vk: uint16(windows.VK_F1 + f - 1), scan: uint16(0x3B + f - 1)}
	if f > 10 {
		k.scan = uint16(0x57 + f - 11)
	}
	send := func() error {
		if r, _, err := sendInput.Call(1, uintptr(unsafe.Pointer(&k)), unsafe.Sizeof(k)); r != 1 {
			return err
		}
		return nil
	}
	if err := send(); err != nil {
		return err
	}
	time.Sleep(seen)
	k.flag = 2 // up
	return send()
}

// Drives lists the disks that are built in.
func Drives() []Drive {
	out := []Drive{}
	all, _ := windows.GetLogicalDrives()
	for i := range 26 {
		if all&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := windows.UTF16PtrFromString(root)
		if windows.GetDriveType(p) != windows.DRIVE_FIXED {
			continue
		}
		var free, total uint64
		if windows.GetDiskFreeSpaceEx(p, &free, &total, nil) != nil || total == 0 {
			continue
		}
		var name [windows.MAX_PATH + 1]uint16
		windows.GetVolumeInformation(p, &name[0], uint32(len(name)), nil, nil, nil, nil, 0)
		out = append(out, Drive{Path: root, Name: strings.TrimSpace(windows.UTF16ToString(name[:])), Free: int64(free), Total: int64(total)})
	}
	return out
}
