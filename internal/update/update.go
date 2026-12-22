// Package update puts a new version of the app in place of the old one. Windows does not let
// anyone overwrite a program that is open, but it can be renamed, so the app does that itself.
package update

import (
	"debug/buildinfo"
	"debug/pe"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const module = "github.com/fgxdu00/zzz-mod-configurator"

// Place is where a new version waits and which file it replaces.
type Place struct {
	Target string // the app's .exe
	dir    string
}

func At(target string) Place {
	return Place{Target: target, dir: filepath.Join(filepath.Dir(target), "data", "update")}
}

func (p Place) new() string { return filepath.Join(p.dir, "ZZZ Mod Configurator.exe") }
func (p Place) old() string { return filepath.Join(p.dir, "old.exe") }

// Ready tells if a complete new version is waiting.
func (p Place) Ready() bool { return whole(p.new()) }

// whole tells if a file is this app and has been copied to its end.
func whole(path string) bool {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	f, err := pe.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	for _, s := range f.Sections {
		if int64(s.Offset)+int64(s.Size) > st.Size() {
			return false
		}
	}
	b, err := buildinfo.ReadFile(path)
	return err == nil && b.Path == module
}

// Apply swaps the files. When it fails, the old version is still in its place.
func (p Place) Apply() error {
	if !p.Ready() {
		return errors.New("there is no new version to start")
	}
	os.Remove(p.old())
	if err := os.Rename(p.Target, p.old()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(p.new(), p.Target); err != nil {
		return errors.Join(err, os.Rename(p.old(), p.Target))
	}
	return nil
}

// Clean removes the replaced version. It may need a moment to close first.
func (p Place) Clean() {
	for range 50 {
		if err := os.Remove(p.old()); err == nil || errors.Is(err, fs.ErrNotExist) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
