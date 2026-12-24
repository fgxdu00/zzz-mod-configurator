package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBroken(t *testing.T) {
	a, _, mods := shop(t)
	d := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna", On: true})
	dir := filepath.Join(mods, "Bella", "Hat")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "hat.ini"), []byte(jacket), 0o644)
	set := func(key string, page int, on bool, want int) {
		t.Helper()
		if err := a.SetBroken(key, page, on); err != nil {
			t.Fatal(err)
		}
		if l, err := a.Store.Broken(); err != nil || len(l) != want {
			t.Fatal(l, err)
		}
	}
	set(d.Key, 0, true, 1)
	set(d.Key, 0, true, 1) // twice is the same as once
	set("bella/hat", 0, true, 2)
	if l, _ := a.Store.Broken(); l[0].Page != 77 || l[1].Page != 0 {
		t.Error(l)
	}
	if m := a.Mod(d.Key); m == nil || !m.Active {
		t.Error("the mark changed the mod")
	}
	set("bella/hat", 0, false, 1)
	if _, err := a.Remove(a.Mod(d.Key).ID); err != nil {
		t.Fatal(err)
	}
	if a.SetBroken(d.Key, 0, true) == nil || a.SetBroken("", 77, true) == nil || a.SetBroken("", 0, false) == nil {
		t.Error("marked something that is not installed")
	}
	set("", 77, false, 0) // the page of a removed mod
}
