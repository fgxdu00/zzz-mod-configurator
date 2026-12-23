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

// Game can be told by an environment variable, to try out the window without the game.
func Game() GameState {
	return GameState{Running: os.Getenv("ZMC_GAME") != "", Minimized: os.Getenv("ZMC_GAME") == "minimized"}
}

func Admin() bool { return os.Getenv("ZMC_ADMIN") != "" }

func Press(f int, old bool) error { return nil }

func Drives() []Drive {
	return []Drive{{Path: `C:\`, Name: "Test disk", Free: 60e9, Total: 335e9}, {Path: `F:\`, Free: 188e9, Total: 466e9}}
}

func start(exe string, args []string) error { return exec.Command(exe, args...).Start() }
