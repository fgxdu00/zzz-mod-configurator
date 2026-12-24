package store

import "slices"

// Broken is a mod that the user marked as broken. The mark stays when the mod is removed, so that
// its page still shows it.
type Broken struct {
	Key  string `json:"key"`            // of the installed mod
	Page int    `json:"page,omitempty"` // its number on GameBanana
}

// Broken returns the marked mods.
func (s *Store) Broken() ([]Broken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.broken()
}

func (s *Store) broken() ([]Broken, error) {
	v := []Broken{}
	return v, s.load("broken.json", &v)
}

// SetBroken marks a mod. Without on, it takes the mark from the mod with this key, or from all mods
// of the page if there is no key.
func (s *Store) SetBroken(b Broken, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.broken()
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(x Broken) bool {
		if b.Key == "" {
			return x.Page == b.Page
		}
		return x.Key == b.Key
	})
	if on {
		list = append(list, b)
	}
	return s.save("broken.json", list)
}
