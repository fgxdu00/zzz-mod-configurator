package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFavorites(t *testing.T) {
	a, _, mods := shop(t)
	ctx := t.Context()
	d := finish(t, a, InstallRequest{Mod: 77, Files: []int{700}, Name: "Coat", Category: "Anna"})
	dir := filepath.Join(mods, "Bella", "Hat")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "hat.ini"), []byte(jacket), 0o644)
	if a.Mod(d.Key) == nil {
		t.Fatal("not installed")
	}
	for range 2 { // twice is the same as once
		if err := a.SetFavorite(ctx, 77, "", true); err != nil {
			t.Fatal(err)
		}
		if err := a.SetFavorite(ctx, 0, "bella/hat", true); err != nil {
			t.Fatal(err)
		}
	}
	l, err := a.Store.Favorites()
	if err != nil || len(l) != 2 || l[0].Key != "bella/hat" || l[0].Card.Name != "Hat" || l[1].Card.ID != 77 || l[1].Card.Name == "" {
		t.Fatal(l, err)
	}
	for _, bad := range []struct {
		id  int
		key string
	}{{0, ""}, {77, "x"}, {0, "bella/none"}, {-1, ""}} {
		if a.SetFavorite(ctx, bad.id, bad.key, true) == nil {
			t.Error(bad)
		}
	}
	if err := a.SetFavorite(ctx, 77, "", false); err != nil {
		t.Fatal(err)
	}
	if l, _ = a.Store.Favorites(); len(l) != 1 {
		t.Error(l)
	}
}
