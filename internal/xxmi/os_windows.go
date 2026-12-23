package xxmi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// free is the room on the drive of a folder that may not exist yet.
func free(dir string) int64 {
	for !isDir(dir) && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return -1
	}
	var n uint64
	if windows.GetDiskFreeSpaceEx(p, &n, nil, nil) != nil {
		return -1
	}
	return int64(n)
}

// setTimes copies the dates, also the one of creation: the app sorts mods by it.
func setTimes(path string, i os.FileInfo) error {
	d, ok := i.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return os.Chtimes(path, i.ModTime(), i.ModTime())
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	f, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(f)
	c, w := windows.Filetime(d.CreationTime), windows.Filetime(d.LastWriteTime)
	return windows.SetFileTime(f, &c, nil, &w)
}

// Admin tells if the app runs as administrator.
func Admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func running(exe string) bool { return process(exe) != 0 }

// process finds a running program by its file name. Zero means that it is not running.
func process(exe string) uint32 {
	s, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(s)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(s, &e); err == nil; err = windows.Process32Next(s, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), exe) {
			return e.ProcessID
		}
	}
	return 0
}

// start asks Windows to open the launcher. It needs administrator rights, like the game.
func start(exe string, args []string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	arg, _ := windows.UTF16PtrFromString(strings.Join(args, " "))
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	err = windows.ShellExecute(0, verb, file, arg, dir, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errors.New("Windows asked for permission to start XXMI and the answer was no")
	}
	return err
}
