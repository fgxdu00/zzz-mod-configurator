package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

var errNoSet = errors.New("that preset is gone")

// SaveSet makes a preset of mods, or changes the one with this ID. Mods are given by their keys.
func (a *App) SaveSet(id, name string, keys []string) (*store.Set, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if name = strings.TrimSpace(name); name == "" {
		return nil, errors.New("give the preset a name")
	}
	sets, err := a.Store.Sets()
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(sets, func(s store.Set) bool { return s.ID == id })
	if id != "" && at < 0 {
		return nil, errNoSet
	}
	if slices.ContainsFunc(sets, func(s store.Set) bool { return s.ID != id && strings.EqualFold(s.Name, name) }) {
		return nil, fmt.Errorf("there already is a preset named %s", name)
	}
	if err := a.scan(); err != nil {
		return nil, err
	}
	now := time.Now()
	set := store.Set{ID: id, Name: name, Mods: []store.SetMod{}, Time: now}
	if at < 0 {
		set.ID = now.Format("20060102-150405.000000")
	}
	for _, k := range keys {
		k = library.ModKey(k)
		if slices.ContainsFunc(set.Mods, func(m store.SetMod) bool { return m.Key == k }) {
			continue
		}
		if m := a.lib.Find(k); m != nil {
			set.Mods = append(set.Mods, store.SetMod{Key: k, Name: m.Name})
		} else if at >= 0 { // removed for now, but it stays in the preset
			if i := slices.IndexFunc(sets[at].Mods, func(m store.SetMod) bool { return m.Key == k }); i >= 0 {
				set.Mods = append(set.Mods, sets[at].Mods[i])
			}
		}
	}
	if at < 0 {
		sets = append(sets, set)
	} else {
		sets[at] = set
	}
	return &set, a.Store.SaveSets(sets)
}

// DeleteSet forgets a preset. The mods stay as they are.
func (a *App) DeleteSet(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	sets, err := a.Store.Sets()
	if err != nil {
		return err
	}
	return a.Store.SaveSets(slices.DeleteFunc(sets, func(s store.Set) bool { return s.ID == id }))
}

// Used tells what using a preset did.
type Used struct {
	On      int      `json:"on"`
	Off     int      `json:"off"`
	Missing []string `json:"missing"` // names of mods that are not installed any more
	Before  []string `json:"before"`  // keys of the mods that were enabled, for undo
}

// UseSet enables the mods of a preset and disables all others.
func (a *App) UseSet(id string) (*Used, error) {
	sets, err := a.Store.Sets()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(sets, func(s store.Set) bool { return s.ID == id })
	if i < 0 {
		return nil, errNoSet
	}
	u, err := a.enableOnly(sets[i].Mods)
	if err == nil {
		err = a.FollowSet(id)
	}
	return u, err
}

// FollowSet notes which preset is in use, so that the app can tell what was changed since. It may be empty.
func (a *App) FollowSet(id string) error {
	set, err := a.Store.Settings()
	if err != nil || set.CurrentSet == id {
		return err
	}
	set.CurrentSet = id
	return a.Store.SaveSettings(set)
}

// UseMods does the same with a list of keys.
func (a *App) UseMods(keys []string) (*Used, error) {
	mods := []store.SetMod{}
	for _, k := range keys {
		mods = append(mods, store.SetMod{Key: library.ModKey(k), Name: k})
	}
	return a.enableOnly(mods)
}

// enableOnly goes back to where it was if a folder cannot be switched, because half a preset is
// not what anyone wants.
func (a *App) enableOnly(mods []store.SetMod) (*Used, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.scan(); err != nil {
		return nil, err
	}
	u, want := &Used{Missing: []string{}, Before: []string{}}, map[string]bool{}
	for _, m := range mods {
		want[m.Key] = true
		if a.lib.Find(m.Key) == nil {
			u.Missing = append(u.Missing, m.Name)
		}
	}
	turn := func(on map[string]bool) error {
		var errs []error
		for _, m := range a.lib.Mods {
			if m.Active == on[m.Key] {
				continue
			}
			if err := a.rename(m, on[m.Key]); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(append(errs, a.scan())...)
	}
	before := map[string]bool{}
	for _, m := range a.lib.Mods {
		if m.Active {
			before[m.Key] = true
			u.Before = append(u.Before, m.Key)
		}
		switch {
		case want[m.Key] && !m.Active:
			u.On++
		case !want[m.Key] && m.Active:
			u.Off++
		}
	}
	if u.On+u.Off == 0 {
		return u, nil
	}
	if err := turn(want); err != nil {
		return nil, errors.Join(fmt.Errorf("the preset was not used: %w", err), turn(before))
	}
	a.changed()
	return u, nil
}
