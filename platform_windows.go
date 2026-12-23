package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

func message(text string, icon uint32) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(appName)
	windows.MessageBox(0, t, c, icon)
}

func fail(err error) { message(err.Error(), windows.MB_ICONERROR) }

// single allows one window per data folder, so two copies never write at once.
func single(data string) (func(), error) {
	p, err := filepath.Abs(data)
	if err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(`Local\zmc-` + strings.ReplaceAll(strings.ToLower(p), `\`, "/"))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateMutex(nil, false, name)
	// Access is denied if the other one runs as administrator.
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, errors.New("The app is already open.")
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

// openTarget opens a folder in Explorer or a web page in the default browser.
func openTarget(target string) error {
	if admin() && openAsUser(target) == nil {
		return nil
	}
	verb, _ := windows.UTF16PtrFromString("open")
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, t, nil, nil, windows.SW_SHOWNORMAL)
}

// window shows the app until its window is closed or quit is closed.
func window(url, data string, quit <-chan struct{}) error {
	if admin() {
		if err := windowAsUser(url, data, quit); err != errNoWindow {
			return err
		}
	}
	err := show(url, data, quit)
	if err == errNoWebView {
		return browser(url, quit)
	}
	return err
}

var errNoWebView = errors.New("this PC has no WebView2")

// showOnly is the process that only has the window.
func showOnly(url, data string) {
	if err := show(url, data, nil); err == errNoWebView {
		os.Exit(noWebView)
	} else if err != nil {
		os.Exit(1)
	}
}

func show(url, data string, quit <-chan struct{}) error {
	if f, err := os.OpenFile(filepath.Join(data, "window.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666); err == nil { debug.SetCrashOutput(f, debug.CrashOptions{}); f.Close() }
	profile, err := filepath.Abs(data)
	if err != nil {
		return err
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(profile, "webview"),
		WindowOptions: webview2.WindowOptions{
			Title: appName, Width: 1320, Height: 860, IconId: 1, Center: true,
		},
	})
	if w == nil {
		return errNoWebView
	}
	defer w.Destroy()
	darkTitle(uintptr(w.Window()))
	w.SetSize(900, 600, webview2.HintMin)
	w.Navigate(url)
	go func() {
		<-quit
		w.Dispatch(w.Terminate)
	}()
	w.Run()
	return nil
}

func darkTitle(hwnd uintptr) {
	on := int32(1)
	bar := uint32(0x202020) // the same as the page; Windows 10 ignores it
	set := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	set.Call(hwnd, 20, uintptr(unsafe.Pointer(&on)), 4)
	set.Call(hwnd, 35, uintptr(unsafe.Pointer(&bar)), 4)
}

// browser is used on the rare PC without Microsoft's WebView2 component.
func browser(url string, quit <-chan struct{}) error {
	if !admin() || startAsUser("rundll32.exe", "url.dll,FileProtocolHandler", url) != nil {
		cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			return err
		}
	}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		message("The app is open in your browser, because this PC has no WebView2.\n\nPress OK when you are done to close it.", windows.MB_ICONINFORMATION)
	}()
	select {
	case <-closed:
	case <-quit:
	}
	return nil
}
