package app

import (
	"errors"
	"slices"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/library"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

// SetBroken marks an installed mod as broken or takes the mark away. Only the user decides that.
// A mod that is not installed any more can lose its mark by the number of its page.
func (a *App) SetBroken(key string, page int, on bool) error {
	if key == "" && (on || page <= 0) {
		return errors.New("that is not an installed mod")
	}
	b := store.Broken{Key: key, Page: page}
	if on {
		lib, err := a.Library()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(lib.Mods, func(m *library.Mod) bool { return m.Key == key })
		if i < 0 {
			return errors.New("that mod is not in the mods folder any more")
		}
		b.Page = gamebanana.ModID(lib.Mods[i].URL)
	}
	return a.Store.SetBroken(b, on)
}
