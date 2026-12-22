package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
)

// Categories come from a file at first, so the list is there at once and also without internet.
func (a *App) Categories(ctx context.Context) ([]gamebanana.Category, error) {
	p := filepath.Join(a.Store.Dir, "categories.json")
	load := func(ctx context.Context) ([]gamebanana.Category, error) {
		cs, raw, err := a.GB.Categories(ctx)
		if err == nil {
			os.WriteFile(p, raw, 0o644)
		}
		return cs, err
	}
	if b, err := os.ReadFile(p); err == nil {
		if cs := gamebanana.ParseCategories(b); len(cs) > 0 {
			if st, err := os.Stat(p); err != nil || time.Since(st.ModTime()) > 12*time.Hour {
				go load(context.Background())
			}
			return cs, nil
		}
	}
	return load(ctx)
}

// InstalledCards returns what GameBanana says about the mods that are installed. With fresh, it
// asks the site again and fails if that does not work.
func (a *App) InstalledCards(ctx context.Context, fresh bool) ([]gamebanana.Card, error) {
	lib, err := a.Library()
	if err != nil {
		return nil, err
	}
	ids := []int{}
	for _, m := range lib.Mods {
		if id := gamebanana.ModID(m.URL); id > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return a.GB.Many(ctx, ids, fresh)
}
