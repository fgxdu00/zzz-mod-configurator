package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/fgxdu00/zzz-mod-configurator/internal/xxmi"
)

// When the app runs as administrator, its window is a process of its own with normal rights. Windows
// does not let anyone drop files from Explorer on an administrator's window, and a browser that shows
// pages from the internet should not have such rights anyway.

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	postMessage     = user32.NewProc("PostMessageW")
	allowForeground = user32.NewProc("AllowSetForegroundWindow")
	advapi32        = windows.NewLazySystemDLL("advapi32.dll")
	createWithToken = advapi32.NewProc("CreateProcessWithTokenW")
	restrictToken   = advapi32.NewProc("CreateRestrictedToken")
)

func admin() bool { return xxmi.Admin() }

// elevate starts the app again as administrator. Windows asks the user first.
func elevate(exe string, args []string) error {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return err
	}
	here, _ := os.Getwd()
	dir, _ := windows.UTF16PtrFromString(here)
	return windows.ShellExecute(0, verb, file, line, dir, windows.SW_SHOWNORMAL)
}

// userToken is the token of the desktop, which has the user's normal rights. Where the desktop
// has more, it is the app's own one, reduced to that.
func userToken() (windows.Token, error) {
	const access = windows.TOKEN_QUERY | windows.TOKEN_DUPLICATE | windows.TOKEN_ASSIGN_PRIMARY | windows.TOKEN_ADJUST_DEFAULT | windows.TOKEN_ADJUST_SESSIONID
	var out windows.Token
	fmt.Fprintln(os.Stderr, "shell", windows.GetShellWindow())
	if w := windows.GetShellWindow(); w != 0 {
		var pid uint32
		windows.GetWindowThreadProcessId(w, &pid)
		if p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
			defer windows.CloseHandle(p)
			var t windows.Token
			if windows.OpenProcessToken(p, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &t) == nil {
				defer t.Close()
				if !t.IsElevated() {
					return out, windows.DuplicateTokenEx(t, access, nil, windows.SecurityImpersonation, windows.TokenPrimary, &out)
				}
			}
		}
	}
	var own windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), access, &own); err != nil {
		return out, err
	}
	defer own.Close()
	luaToken := uintptr(4)
	if strings.Contains(os.Getenv("PROBE"), "plain") { luaToken = 0 }
	if strings.Contains(os.Getenv("PROBE"), "max") { luaToken = 1 } // without the rights that make it an administrator's
	if r, _, err := restrictToken.Call(uintptr(own), luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&out))); r == 0 {
		return out, err
	}
	sid, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err == nil && !strings.Contains(os.Getenv("PROBE"), "high") {
		label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_INTEGRITY}}
		err = windows.SetTokenInformation(out, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size())
	}
	if err != nil {
		out.Close()
	}
	return out, err
}

// asUser starts a program with the user's normal rights. It waits until its thread is resumed.
func asUser(args ...string) (windows.ProcessInformation, error) {
	var p windows.ProcessInformation
	line := windows.ComposeCommandLine(args)
	if len(line) > 1000 {
		return p, errors.New("the command is too long") // for this function of Windows
	}
	cmd, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return p, err
	}
	t, err := userToken()
	if err != nil {
		return p, err
	}
	defer t.Close()
	start := windows.StartupInfo{}
	start.Cb = uint32(unsafe.Sizeof(start))
	r, _, err := createWithToken.Call(uintptr(t), 0, 0, uintptr(unsafe.Pointer(cmd)), windows.CREATE_SUSPENDED|windows.CREATE_UNICODE_ENVIRONMENT, 0, 0, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&p)))
	if r == 0 {
		return p, err
	}
	allowForeground.Call(uintptr(p.ProcessId))
	return p, nil
}

func resume(p windows.ProcessInformation) {
	windows.ResumeThread(p.Thread)
	windows.CloseHandle(p.Thread)
}

// startAsUser starts a program with the user's normal rights and does not wait for it.
func startAsUser(args ...string) error {
	p, err := asUser(args...)
	if err != nil {
		return err
	}
	resume(p)
	return windows.CloseHandle(p.Process)
}

const noWebView = 3 // exit code of the window's process

var errNoWindow = errors.New("the window did not open")

// windowAsUser shows the window in a process with normal rights until it is closed or quit is closed.
func windowAsUser(url, data string, quit <-chan struct{}) error {
	exe, err := os.Executable()
	if err != nil {
		return errNoWindow
	}
	p, err := asUser(exe, "-show", url, "-data", data)
	if err != nil {
		noteWindow(data, err.Error())
		return errNoWindow
	}
	defer windows.CloseHandle(p.Process)
	// The window goes when this process does, whatever ends it.
	if job, err := windows.CreateJobObject(nil, nil); err == nil && !strings.Contains(os.Getenv("PROBE"), "nojob") {
		defer windows.CloseHandle(job)
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
		windows.AssignProcessToJobObject(job, p.Process)
	}
	xxmi.Window.Store(p.ProcessId)
	defer xxmi.Window.Store(0)
	since := time.Now()
	resume(p)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		windows.WaitForSingleObject(p.Process, windows.INFINITE)
	}()
	select {
	case <-quit:
		closeWindows(p.ProcessId)
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			windows.TerminateProcess(p.Process, 1)
			<-closed
		}
		return nil
	case <-closed:
	}
	var code uint32
	windows.GetExitCodeProcess(p.Process, &code)
	if code == noWebView {
		return browser(url, quit)
	}
	if code != 0 && time.Since(since) < 10*time.Second {
		noteWindow(data, fmt.Sprintf("ended with code %#x", code))
		return errNoWindow
	}
	return nil
}

// noteWindow leaves a trace of why the window has administrator rights after all.
func noteWindow(data, text string) {
	f, err := os.OpenFile(filepath.Join(data, "window.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, time.Now().Format(time.DateTime), text)
}

var (
	closing  atomic.Uint32
	closeOne = syscall.NewCallback(func(w windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(w, &pid)
		if pid == closing.Load() && windows.IsWindowVisible(w) {
			const wmClose = 0x10
			postMessage.Call(uintptr(w), wmClose, 0, 0)
		}
		return 1
	})
)

func closeWindows(pid uint32) {
	closing.Store(pid)
	windows.EnumWindows(closeOne, nil)
}

// openAsUser opens a web page in the browser, which should not run as administrator either.
func openAsUser(target string) error {
	if !strings.HasPrefix(target, "https://") {
		return errors.ErrUnsupported
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	return startAsUser(dir+`\rundll32.exe`, "url.dll,FileProtocolHandler", target)
}
