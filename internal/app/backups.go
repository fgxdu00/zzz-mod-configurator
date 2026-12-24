package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

// Backup is one change that can be taken back, with what is kept for it.
type Backup struct {
	ID     string    `json:"id"`
	Time   time.Time `json:"time"`
	Title  string    `json:"title"`
	Mod    bool      `json:"mod"` // a whole mod, and not only its configs
	Paths  []string  `json:"paths"`
	Size   int64     `json:"size"`
	Undone bool      `json:"undone"`

	kept string
}

// Keep says how long backups stay. Zero means for good.
type Keep struct {
	ModDays    int `json:"modDays"`
	ConfigDays int `json:"configDays"`
	MaxGB      int `json:"maxGB"` // for whole mods
}

// newest is how long a backup always stays, so that the Undo button works.
const newest = 24 * time.Hour

func (a *App) Backups() ([]Backup, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.backups()
}

func (a *App) backups() ([]Backup, error) {
	es, err := a.Store.History()
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, e := range es {
		b := Backup{ID: e.ID, Time: e.Time, Title: e.Title, Undone: e.Undone, Mod: e.Swap != nil, Paths: []string{}}
		if s := e.Swap; s != nil {
			for _, p := range []string{s.In, s.Out} {
				if p != "" && !slices.Contains(b.Paths, p) {
					b.Paths = append(b.Paths, p)
				}
			}
			if kept := filepath.FromSlash(s.Kept); strings.HasPrefix(s.Kept, "kept/") && filepath.IsLocal(kept) && filepath.Dir(kept) == "kept" {
				b.kept = filepath.Join(a.Store.Dir, kept)
				b.Size = dirSize(b.kept)
			}
		}
		for _, f := range slices.Concat(e.Files, e.Pictures) {
			b.Paths = append(b.Paths, f.Path)
			b.Size += a.Store.BlobSize(f.Before)
		}
		out = append(out, b)
	}
	return out, nil
}

func dirSize(dir string) (size int64) {
	filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if i, err := e.Info(); err == nil {
				size += i.Size()
			}
		}
		return nil
	})
	return size
}

// expired picks the backups that k does not keep. list has the newest first.
func expired(list []Backup, k Keep, now time.Time) []Backup {
	out, sum := []Backup{}, int64(0)
	for _, b := range list {
		days := k.ConfigDays
		if b.Mod {
			days = k.ModDays
			sum += b.Size
		}
		age := now.Sub(b.Time)
		old := days > 0 && age > time.Duration(days)*24*time.Hour
		full := b.Mod && b.Size > 0 && k.MaxGB > 0 && sum > int64(k.MaxGB)<<30
		if age > newest && (old || full) {
			out = append(out, b)
			if b.Mod {
				sum -= b.Size
			}
		}
	}
	return out
}

func total(list []Backup) (size int64) {
	for _, b := range list {
		size += b.Size
	}
	return size
}

// SetKeep changes how long backups stay and deletes those that are too old now. With try it
// only tells how many that would be.
func (a *App) SetKeep(k Keep, try bool) (n int, size int64, err error) {
	if k.ModDays < 0 || k.ConfigDays < 0 || k.MaxGB < 0 {
		return 0, 0, errors.New("that is not a number of days")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	list, err := a.backups()
	if err != nil {
		return 0, 0, err
	}
	list = expired(list, k, time.Now())
	if try {
		return len(list), total(list), nil
	}
	set, err := a.Store.Settings()
	if err != nil {
		return 0, 0, err
	}
	set.KeepMods, set.KeepConfigs, set.KeepGB = k.ModDays, k.ConfigDays, k.MaxGB
	if err := a.Store.SaveSettings(set); err != nil {
		return 0, 0, err
	}
	return len(list), total(list), a.forget(list)
}

// BackUpMods says if removed mods and old versions are kept.
func (a *App) BackUpMods(on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	set, err := a.Store.Settings()
	if err != nil {
		return err
	}
	set.NoModBackups = !on
	return a.Store.SaveSettings(set)
}

// CleanBackups deletes what the settings do not keep.
func (a *App) CleanBackups() error {
	set, err := a.Store.Settings()
	if err != nil {
		return err
	}
	k := Keep{set.KeepMods, set.KeepConfigs, set.KeepGB}
	if k == (Keep{}) {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	list, err := a.backups()
	if err != nil {
		return err
	}
	return a.forget(expired(list, k, time.Now()))
}

// DeleteBackups deletes the given backups for good. The mods themselves stay as they are.
func (a *App) DeleteBackups(ids []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	list, err := a.backups()
	if err != nil {
		return err
	}
	return a.forget(slices.DeleteFunc(list, func(b Backup) bool { return !slices.Contains(ids, b.ID) }))
}

func (a *App) forget(list []Backup) error {
	if len(list) == 0 {
		return nil
	}
	var errs error
	for _, b := range list {
		if b.kept != "" {
			if err := os.RemoveAll(b.kept); err != nil {
				errs = errors.Join(errs, err)
				continue // it stays on the list
			}
		}
		errs = errors.Join(errs, a.Store.DeleteEntry(b.ID))
	}
	return errors.Join(errs, a.Store.Prune())
}

// saw notes a mod page in the browsing history.
func (a *App) saw(v store.Visit) error {
	set, err := a.Store.Settings()
	if err != nil || set.NoVisits {
		return err
	}
	return a.Store.AddVisit(v)
}

func visit(m *gamebanana.Mod, what string) store.Visit {
	return store.Visit{Mod: m.ID, What: what, Time: time.Now(), Name: m.Name, Author: m.Author, Category: m.Category, Image: m.Image, Adult: m.Adult}
}

// Viewed notes that the page of a mod is open.
func (a *App) Viewed(id int) error {
	m, err := a.GB.Mod(context.Background(), id, false) // the page was just loaded, so this is at hand
	if err != nil {
		return err
	}
	return a.saw(visit(m, "viewed"))
}
