package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
	"github.com/fgxdu00/zzz-mod-configurator/internal/store"
)

// SetFavorite gives a mod a star or takes it away. A mod with a page is named by its number,
// any other by its key.
func (a *App) SetFavorite(ctx context.Context, id int, key string, on bool) error {
	f := store.Favorite{Key: key, Time: time.Now(), Card: gamebanana.Card{ID: id}}
	if (id > 0) == (key != "") {
		return errors.New("that is not a mod")
	}
	if !on {
		return a.Store.SetFavorite(f, false)
	}
	lib, err := a.Library()
	if err != nil && id == 0 {
		return err
	}
	if lib != nil { // what is known without the site
		for _, m := range lib.Mods {
			if m.Key == key || id > 0 && gamebanana.ModID(m.URL) == id {
				f.Card = gamebanana.Card{ID: id, Name: m.Name, Author: m.Author, Category: m.Category, Adult: m.NSFW}
				break
			}
		}
	}
	if id > 0 {
		cards, err := a.GB.Many(ctx, []int{id}, false)
		if len(cards) == 1 {
			f.Card = cards[0]
		} else if f.Card.Name == "" {
			return cmp.Or(err, error(gamebanana.ErrGone))
		}
	} else if f.Card.Name == "" {
		return errors.New("that mod is not in the mods folder any more")
	}
	return a.Store.SetFavorite(f, true)
}

// RenewFavorites asks the site about the favorites.
func (a *App) RenewFavorites(ctx context.Context) ([]store.Favorite, error) {
	list, err := a.Store.Favorites()
	if err != nil {
		return nil, err
	}
	ids := []int{}
	for _, f := range list {
		if f.Card.ID > 0 && !slices.Contains(ids, f.Card.ID) {
			ids = append(ids, f.Card.ID)
		}
	}
	cards, err := a.GB.Many(ctx, ids, false)
	if err != nil {
		return nil, err
	}
	return a.Store.RenewFavorites(cards)
}
