package store

import "time"

// Set is a named choice of mods. Using it enables these and disables all others.
type Set struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Mods []SetMod  `json:"mods"`
	Time time.Time `json:"time"`
}

// SetMod keeps the name too, to tell which mod is missing.
type SetMod struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func (s *Store) Sets() ([]Set, error) {
	v := []Set{}
	return v, s.load("sets.json", &v)
}

func (s *Store) SaveSets(v []Set) error { return s.save("sets.json", v) }

// Queued is a download that goes on after the app was closed.
type Queued struct {
	Mod      int    `json:"mod"`
	Files    []int  `json:"files"`
	Name     string `json:"name"`
	Category string `json:"category"`
	On       bool   `json:"on"`
	Replace  string `json:"replace,omitempty"`
	Again    bool   `json:"again,omitempty"`
	Paused   bool   `json:"paused,omitempty"`
}

func (s *Store) Queue() ([]Queued, error) {
	v := []Queued{}
	return v, s.load("queue.json", &v)
}

func (s *Store) SaveQueue(v []Queued) error { return s.save("queue.json", v) }
