//go:build !windows

package xxmi

import (
	"os"
	"os/exec"
)

func free(string) int64 { return -1 }

func setTimes(path string, i os.FileInfo) error {
	return os.Chtimes(path, i.ModTime(), i.ModTime())
}

func running(string) bool { return false }

func start(exe string, args []string) error { return exec.Command(exe, args...).Start() }
