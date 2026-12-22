package main

import (
	"errors"
	"os/exec"
	"path/filepath"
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
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return nil, errors.New("The app is already open.")
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

// openTarget opens a folder in Explorer or a web page in the default browser.
func openTarget(target string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, t, nil, nil, windows.SW_SHOWNORMAL)
}

// window shows the app until its window is closed or quit is closed.
func window(url, data string, quit <-chan struct{}) error {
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
		return browser(url, quit)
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
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return err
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
