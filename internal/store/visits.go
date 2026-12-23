package store

import (
	"slices"
	"time"
)

// Visit is a mod on GameBanana that the user looked at or installed.
type Visit struct {
	Mod      int       `json:"mod"`
	What     string    `json:"what"` // viewed, installed, updated or reinstalled
	Time     time.Time `json:"time"`
	Name     string    `json:"name"`
	Author   string    `json:"author"`
	Category string    `json:"category"`
	Image    string    `json:"image"`
	Adult    bool      `json:"adult"`
}

const maxVisits = 3000

// Visits returns the browsing history, newest first.
func (s *Store) Visits() ([]Visit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.visits()
}

func (s *Store) visits() ([]Visit, error) {
	v := []Visit{}
	return v, s.load("visits.json", &v)
}

// AddVisit puts a visit on top. The same thing on the same day is only there once.
func (s *Store) AddVisit(v Visit) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.visits()
	if err != nil {
		return err
	}
	day := v.Time.Local().Format(time.DateOnly)
	list = slices.DeleteFunc(list, func(o Visit) bool {
		return o.Mod == v.Mod && o.What == v.What && o.Time.Local().Format(time.DateOnly) == day
	})
	list = append([]Visit{v}, list...)
	return s.save("visits.json", list[:min(len(list), maxVisits)])
}

// ForgetVisits takes out the visits that match.
func (s *Store) ForgetVisits(match func(Visit) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.visits()
	if err != nil {
		return err
	}
	return s.save("visits.json", slices.DeleteFunc(list, match))
}
