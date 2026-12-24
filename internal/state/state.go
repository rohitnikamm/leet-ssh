// Package state remembers per-problem choices (language, custom run input)
// and per-list choices (the tag filter).
package state

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Problem is what leet remembers about one problem.
type Problem struct {
	Lang  string `json:"lang,omitempty"`
	Input string `json:"input,omitempty"`
}

// file is state.json. Version 1 was the problems map on its own.
type file struct {
	Version  int                 `json:"version"`
	Problems map[string]Problem  `json:"problems"`
	Tags     map[string][]string `json:"tags,omitempty"` // list ("all", "neetcode150", ...) -> selected tags
	// Accepted is the local dates ("2026-12-23") with an Accepted
	// submission that leet has seen; AcceptedSince is when it started
	// keeping them. They light the advent tree.
	Accepted      map[string]bool `json:"accepted,omitempty"`
	AcceptedSince string          `json:"accepted_since,omitempty"`
	// TreeShown is the last date whose tree animation has played.
	TreeShown string `json:"tree_shown,omitempty"`
	// PresentsOpened is the year whose Christmas presents have opened.
	PresentsOpened int `json:"presents_opened,omitempty"`
	// Playlist is the filtered list the last problem was opened from, so
	// [ and ] still walk it after a restart.
	Playlist *Playlist `json:"playlist,omitempty"`
}

// Playlist is a list of problems as it was filtered and sorted when one
// of them was opened.
type Playlist struct {
	Name   string   `json:"name"`   // "Depth-First Search", "NeetCode 150 › Trees"
	Source string   `json:"source"` // "all", "list:<key>:<section>", "company"
	Chips  []Chip   `json:"chips,omitempty"`
	Sort   string   `json:"sort,omitempty"` // "", "number", "difficulty", "acceptance"
	Slugs  []string `json:"slugs"`          // as filtered and sorted
	From   []string `json:"from,omitempty"` // the list before its filters, when Source can't rebuild it
}

// Chip is one filter of a playlist: Kind is "diff" (Easy), "status"
// (Solved, Attempted, To do), "tag" or "q" (a search).
type Chip struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Store is a small JSON file, shared by all sessions.
type Store struct {
	path string
	mu   sync.Mutex
	data file
}

// Open loads the state file (a missing or unreadable file is an empty state).
func Open(path string) (*Store, error) {
	s := &Store{path: path, data: file{Version: 2, Problems: map[string]Problem{}, Tags: map[string][]string{}}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var probe struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(b, &probe) == nil && probe.Version >= 2 {
		var f file
		if json.Unmarshal(b, &f) == nil {
			f.Version = s.data.Version
			s.data = f
		}
	} else {
		var old map[string]Problem
		if json.Unmarshal(b, &old) == nil {
			s.data.Problems = old
		}
	}
	if s.data.Problems == nil {
		s.data.Problems = map[string]Problem{}
	}
	if s.data.Tags == nil {
		s.data.Tags = map[string][]string{}
	}
	return s, nil
}

// Get returns what is remembered for slug.
func (s *Store) Get(slug string) Problem {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.Problems[slug]
}

// Slugs is every problem leet remembers something about.
func (s *Store) Slugs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.data.Problems))
	for k := range s.data.Problems {
		out = append(out, k)
	}
	return out
}

// Update changes the entry for slug and saves the file.
func (s *Store) Update(slug string, f func(*Problem)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.data.Problems[slug]
	f(&p)
	s.data.Problems[slug] = p
	return s.save()
}

// Tags returns the tag filter remembered for a list.
func (s *Store) Tags(list string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.data.Tags[list]...)
}

// SetTags remembers a list's tag filter (none forgets it) and saves the file.
func (s *Store) SetTags(list string, tags []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(tags) == 0 {
		delete(s.data.Tags, list)
	} else {
		s.data.Tags[list] = append([]string(nil), tags...)
	}
	return s.save()
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	// Write a temporary file and rename it over, so a crash mid-write
	// never leaves half a file.
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// AcceptedDays is the dates with an Accepted submission leet has seen, and
// the date it began keeping them ("" before the first).
func (s *Store) AcceptedDays() (map[string]bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]bool, len(s.data.Accepted))
	for k, v := range s.data.Accepted {
		out[k] = v
	}
	return out, s.data.AcceptedSince
}

// RecordAccepted adds dates ("2006-01-02") with an Accepted submission;
// today starts the record if it is the first time.
func (s *Store) RecordAccepted(today string, dates ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	if s.data.AcceptedSince == "" {
		s.data.AcceptedSince = today
		changed = true
	}
	if s.data.Accepted == nil {
		s.data.Accepted = map[string]bool{}
	}
	for _, d := range dates {
		if !s.data.Accepted[d] {
			s.data.Accepted[d] = true
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.save()
}

// TreeShownOn is the last date whose tree animation has played.
func (s *Store) TreeShownOn() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.TreeShown
}

// SetTreeShown remembers that date's animation has played.
func (s *Store) SetTreeShown(date string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.TreeShown = date
	return s.save()
}

// PresentsOpenedIn is the year whose Christmas presents have opened (0:
// none yet).
func (s *Store) PresentsOpenedIn() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.PresentsOpened
}

// SetPresentsOpened remembers that year's presents have opened.
func (s *Store) SetPresentsOpened(year int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.PresentsOpened = year
	return s.save()
}

// Playlist is the last list a problem was opened from (nil: none).
func (s *Store) Playlist() *Playlist {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Playlist == nil {
		return nil
	}
	p := *s.data.Playlist
	p.Chips = append([]Chip(nil), p.Chips...)
	p.From = append([]string(nil), p.From...)
	p.Slugs = append([]string(nil), p.Slugs...)
	return &p
}

// SetPlaylist remembers the list a problem was opened from.
func (s *Store) SetPlaylist(p *Playlist) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Playlist = p
	return s.save()
}
