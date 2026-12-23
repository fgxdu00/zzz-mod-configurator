package store

import (
	"slices"
	"time"

	"github.com/fgxdu00/zzz-mod-configurator/internal/gamebanana"
)

// Favorite is a mod with a star. One from GameBanana is known by its page, installed or not,
// and any other by its place in the mods folder.
type Favorite struct {
	Key  string          `json:"key,omitempty"` // of an installed mod without a page
	Time time.Time       `json:"time"`
	Card gamebanana.Card `json:"card"` // how it looked the last time
}

func (f Favorite) is(g Favorite) bool { return f.Key == g.Key && f.Card.ID == g.Card.ID }

// Favorites returns the mods with a star, the newest first.
func (s *Store) Favorites() ([]Favorite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.favorites()
}

func (s *Store) favorites() ([]Favorite, error) {
	v := []Favorite{}
	return v, s.load("favorites.json", &v)
}

func (s *Store) SetFavorite(f Favorite, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.favorites()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, f.is)
	if on == (i >= 0) {
		return nil
	}
	if on {
		list = append([]Favorite{f}, list...)
	} else {
		list = slices.Delete(list, i, i+1)
	}
	return s.save("favorites.json", list)
}

// RenewFavorites replaces the cards of favorites with newer ones.
func (s *Store) RenewFavorites(cards []gamebanana.Card) ([]Favorite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.favorites()
	if err != nil {
		return nil, err
	}
	changed := false
	for i := range list {
		for _, c := range cards {
			if c.ID == list[i].Card.ID && c != list[i].Card {
				list[i].Card, changed = c, true
			}
		}
	}
	if changed {
		err = s.save("favorites.json", list)
	}
	return list, err
}
