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
	Target  string // the app's .exe
	Version string // of the app that runs
	dir     string // where a new version arrives
	kept    string // the version before this one
}

func At(target, version string) Place {
	data := filepath.Join(filepath.Dir(target), "data")
	// The name does not end in .exe, so that nobody opens the old version by mistake.
	return Place{Target: target, Version: version, dir: filepath.Join(data, "update"), kept: filepath.Join(data, "previous", "ZZZ Mod Configurator.old")}
}

func (p Place) new() string { return filepath.Join(p.dir, "ZZZ Mod Configurator.exe") }
func (p Place) old() string { return filepath.Join(p.dir, "old.exe") }

// Ready tells if a complete new version is waiting. An older one than this does not count.
func (p Place) Ready() bool {
	if !whole(p.new()) {
		return false
	}
	v := fileVersion(p.new())
	return v == "" || Compare(v, p.Version) >= 0
}

// first is the first version that can update itself. Going back to an older one would be a dead end.
const first = "2.7"

// Previous is the version that GoBack brings back, or empty.
func (p Place) Previous() string {
	if v := fileVersion(p.kept); Compare(v, first) >= 0 && Compare(v, p.Version) < 0 && whole(p.kept) {
		return v
	}
	return ""
}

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
	return p.swap(p.new())
}

// GoBack swaps this version for the one before. A new version that waits is deleted.
func (p Place) GoBack() error {
	if p.Previous() == "" {
		return errors.New("there is no earlier version to go back to")
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	if err := os.Remove(p.new()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return p.swap(p.kept)
}

func (p Place) swap(from string) error {
	os.Remove(p.old())
	if err := os.Rename(p.Target, p.old()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(from, p.Target); err != nil {
		return errors.Join(err, os.Rename(p.old(), p.Target))
	}
	return nil
}

// Clean puts the replaced version where GoBack finds it. It may need a moment to close first.
func (p Place) Clean() {
	for range 50 {
		if _, err := os.Stat(p.old()); errors.Is(err, fs.ErrNotExist) {
			return
		}
		os.MkdirAll(filepath.Dir(p.kept), 0o755)
		if os.Rename(p.old(), p.kept) == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
