package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackups(t *testing.T) {
	a, _, _ := shop(t)
	yes := true
	r := InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", On: true}
	first := finish(t, a, r)
	if v, err := a.Store.Visits(); err != nil || len(v) != 1 || v[0].What != "installed" || v[0].Mod != 77 {
		t.Fatal(v, err)
	}
	m := a.Mod(first.Key)
	if _, err := a.Apply([]ModChange{{Mod: m.ID, Bake: &yes}}); err != nil {
		t.Fatal(err)
	}
	baked := read(t, m.Dir(), "coat.ini")
	r.Replace = m.ID
	second := finish(t, a, r)
	list, err := a.Backups()
	if err != nil || len(list) != 3 || !list[0].Mod || list[0].Size == 0 || list[1].Mod || list[1].Size == 0 || list[2].Size != 0 {
		t.Fatal(list, err)
	}

	// Everything is new, so nothing goes, whatever the settings.
	if n, _, err := a.SetKeep(Keep{1, 1, 1}, false); err != nil || n != 0 {
		t.Error(n, err)
	}
	// Two days ago.
	age := func(id string, d time.Duration) {
		e, err := a.Store.Entry(id)
		if err != nil {
			t.Fatal(err)
		}
		e.Time = e.Time.Add(-d)
		a.Store.SaveEntry(e)
	}
	age(list[1].ID, 48*time.Hour)
	if n, size, err := a.SetKeep(Keep{ConfigDays: 1}, true); err != nil || n != 1 || size == 0 {
		t.Error(n, size, err)
	}
	if l, _ := a.Backups(); len(l) != 3 {
		t.Error("only asking deleted something")
	}
	if set, _ := a.Store.Settings(); set.KeepMods != 1 {
		t.Error("only asking changed the settings")
	}
	if n, _, err := a.SetKeep(Keep{ConfigDays: 7}, false); err != nil || n != 0 {
		t.Error(n, err)
	}
	if n, _, err := a.SetKeep(Keep{ConfigDays: 1}, false); err != nil || n != 1 {
		t.Error(n, err)
	}
	if bs, _ := os.ReadDir(filepath.Join(a.Store.Dir, "blobs")); len(bs) != 0 {
		t.Error("copies are left", bs)
	}

	// The old version is still there and comes back.
	if err := a.Undo(second.Entry, false); err != nil || read(t, m.Dir(), "coat.ini") != baked {
		t.Fatal(err)
	}
	list, _ = a.Backups()
	age(list[0].ID, 48*time.Hour)
	if err := a.CleanBackups(); err != nil {
		t.Fatal(err)
	}
	if l, _ := a.Backups(); len(l) != len(list) {
		t.Error("a mod went with the configs")
	}
	ids := []string{}
	for _, b := range list {
		ids = append(ids, b.ID)
	}
	if err := a.DeleteBackups(ids); err != nil {
		t.Fatal(err)
	}
	if ks, _ := os.ReadDir(filepath.Join(a.Store.Dir, "kept")); len(ks) != 0 {
		t.Error("kept mods are left", ks)
	}
	if read(t, m.Dir(), "coat.ini") != baked {
		t.Error("the installed mod changed")
	}
}

func TestExpired(t *testing.T) {
	now := time.Now()
	b := func(id string, days int, gb int64, mod bool) Backup {
		return Backup{ID: id, Time: now.AddDate(0, 0, -days), Size: gb << 30, Mod: mod}
	}
	list := []Backup{b("a", 0, 6, true), b("b", 3, 1, true), b("c", 4, 9, false), b("d", 5, 4, true), b("e", 40, 1, true)}
	for want, k := range map[string]Keep{"": {}, "bde": {MaxGB: 5}, "d": {MaxGB: 8}, "e": {ModDays: 30}, "c": {ConfigDays: 1}, "bcde": {ModDays: 1, ConfigDays: 1}} {
		got := ""
		for _, x := range expired(list, k, now) {
			got += x.ID
		}
		if got != want {
			t.Errorf("%+v: %q, want %q", k, got, want)
		}
	}
}

func kept(a *App) (n int, size int64) {
	list, _ := a.Backups()
	for _, b := range list {
		if b.Mod && b.Size > 0 {
			n, size = n+1, size+b.Size
		}
	}
	return n, size
}
