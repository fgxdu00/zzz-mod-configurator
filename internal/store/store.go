// Package store keeps the app's own data: settings, presets, what was baked, and a
// copy of every file from before each change. It never writes into the mods folder.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"
)

type Settings struct {
	ModsDir  string `json:"modsDir"`
	BlurNSFW bool   `json:"blurNsfw"`
	Sort     string `json:"sort,omitempty"`
	Reverse  bool   `json:"reverse,omitempty"`

	SkipLauncher bool `json:"skipLauncher,omitempty"` // start the game without the window of XXMI
	NoCache      bool `json:"noCache,omitempty"`      // the mod loader does not keep the shaders it made
	Admin        bool `json:"admin,omitempty"`        // run as administrator, to reach the game while it is in front
	NoReload     bool `json:"noReload,omitempty"`     // changes are not loaded by themselves in a running game

	BrowseSort string `json:"browseSort,omitempty"`
	HideAdult  bool   `json:"hideAdult,omitempty"`
	EnableNew  bool   `json:"enableNew,omitempty"` // switch new mods on right after installing
	NoVisits   bool   `json:"noVisits,omitempty"`  // no browsing history

	// How long backups stay. Zero is for good.
	KeepMods     int    `json:"keepMods,omitempty"`     // days, for whole mods
	KeepConfigs  int    `json:"keepConfigs,omitempty"`  // days, for configs
	NoModBackups bool   `json:"noModBackups,omitempty"` // removed mods and old versions are deleted right away
	CurrentSet   string `json:"currentSet,omitempty"`   // the preset that is in use, also after changes
	KeepGB       int    `json:"keepGB,omitempty"`       // for whole mods

	Updates    string `json:"updates,omitempty"`    // of this app: "" installs them, "tell" only tells, "off" does not look
	Last       string `json:"last,omitempty"`       // the version that ran the last time
	SkipUpdate string `json:"skipUpdate,omitempty"` // the user went back from this version

	OneConnection bool `json:"oneConnection,omitempty"` // fast download is off
	Connections   int  `json:"connections,omitempty"`   // per file, for fast download; 0 is the default
}

// DownloadConnections is how many connections one file may use.
func (s Settings) DownloadConnections() int {
	switch {
	case s.OneConnection:
		return 1
	case s.Connections <= 0:
		return 16
	}
	return min(s.Connections, 16)
}

// Preset is a saved look: values per config file.
type Preset struct {
	Name   string                       `json:"name"`
	Values map[string]map[string]string `json:"values"`
	Time   time.Time                    `json:"time"`
}

// Record is what this app last did to a mod, so it can be done again after the
// mod is updated.
type Record struct {
	Baked  bool                         `json:"baked"`
	Hidden bool                         `json:"hidden"`
	Values map[string]map[string]string `json:"values"`
}

type Snapshot struct {
	Key    string `json:"key"`  // config file, independent of enabled/disabled
	Path   string `json:"path"` // relative path when it was saved
	Before string `json:"before"`
	After  string `json:"after"`
}

type Entry struct {
	ID    string     `json:"id"`
	Time  time.Time  `json:"time"`
	Title string     `json:"title"`
	Files []Snapshot `json:"files"`
	Swap  *Swap      `json:"swap,omitempty"`
	// Pictures of a mod that were replaced. Before is empty for a new one, and After for a deleted one.
	Pictures []Snapshot `json:"pictures,omitempty"`
	Undone   bool       `json:"undone"`
}

// Swap is a whole mod folder that was put into the mods folder, taken out of it, or both.
type Swap struct {
	In   string `json:"in,omitempty"`   // the mod that came in, as Category/Folder
	Out  string `json:"out,omitempty"`  // where the mod that went out had been
	Kept string `json:"kept,omitempty"` // where its folder is now, inside the data folder
}

type Store struct {
	Dir string
	mu  sync.Mutex
}

func Open(dir string) (*Store, error) {
	for _, d := range []string{"history", "blobs"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	return &Store{Dir: dir}, nil
}

func Hash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (s *Store) writeFile(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) save(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return s.writeFile(filepath.Join(s.Dir, name), b)
}

func (s *Store) load(name string, v any) error {
	b, err := os.ReadFile(filepath.Join(s.Dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s is damaged: %w", name, err)
	}
	return nil
}

func (s *Store) Settings() (Settings, error) {
	var v Settings
	return v, s.load("settings.json", &v)
}
func (s *Store) SaveSettings(v Settings) error { return s.save("settings.json", v) }

func (s *Store) Presets() (map[string][]Preset, error) {
	v := map[string][]Preset{}
	return v, s.load("presets.json", &v)
}
func (s *Store) SavePresets(v map[string][]Preset) error { return s.save("presets.json", v) }

func (s *Store) Records() (map[string]Record, error) {
	v := map[string]Record{}
	return v, s.load("records.json", &v)
}
func (s *Store) SaveRecords(v map[string]Record) error { return s.save("records.json", v) }

// Keep stores a copy of a file's content and returns its hash.
func (s *Store) Keep(b []byte) (string, error) {
	h := Hash(b)
	p := filepath.Join(s.Dir, "blobs", h)
	if old, err := os.ReadFile(p); err == nil && Hash(old) == h {
		return h, nil
	}
	return h, s.writeFile(p, b)
}

func (s *Store) Blob(h string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, "blobs", filepath.Base(h)))
	if err != nil {
		return nil, err
	}
	if Hash(b) != h {
		return nil, fmt.Errorf("the backup copy is damaged")
	}
	return b, nil
}

func (s *Store) SaveEntry(e *Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.ID == "" {
		e.Time = time.Now()
		e.ID = e.Time.Format("20060102-150405.000000")
	}
	return s.save(filepath.Join("history", e.ID+".json"), e)
}

func (s *Store) Entry(id string) (*Entry, error) {
	e := &Entry{}
	if err := s.load(filepath.Join("history", filepath.Base(id)+".json"), e); err != nil {
		return nil, err
	}
	if e.ID == "" {
		return nil, fmt.Errorf("that change is not in the history")
	}
	return e, nil
}

func (s *Store) History() ([]*Entry, error) {
	fs, err := filepath.Glob(filepath.Join(s.Dir, "history", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(fs)))
	out := []*Entry{}
	for _, f := range fs {
		id := filepath.Base(f)
		if e, err := s.Entry(id[:len(id)-len(".json")]); err == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Store) DeleteEntry(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return os.Remove(filepath.Join(s.Dir, "history", filepath.Base(id)+".json"))
}

func (s *Store) BlobSize(h string) int64 {
	if st, err := os.Stat(filepath.Join(s.Dir, "blobs", filepath.Base(h))); err == nil && st.Mode().IsRegular() {
		return st.Size()
	}
	return 0
}

// Prune deletes copies that no change needs any more. It does nothing if a change cannot be
// read, because that one may need them.
func (s *Store) Prune() error {
	fs, err := filepath.Glob(filepath.Join(s.Dir, "history", "*.json"))
	if err != nil {
		return err
	}
	es, err := s.History()
	if err != nil || len(es) != len(fs) {
		return err
	}
	used := map[string]bool{}
	for _, e := range es {
		for _, f := range slices.Concat(e.Files, e.Pictures) {
			used[f.Before] = true
		}
	}
	bs, err := os.ReadDir(filepath.Join(s.Dir, "blobs"))
	for _, b := range bs {
		if !used[b.Name()] {
			err = errors.Join(err, os.Remove(filepath.Join(s.Dir, "blobs", b.Name())))
		}
	}
	return err
}
