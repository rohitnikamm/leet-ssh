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
			s.data.Problems, s.data.Tags = f.Problems, f.Tags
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
	return os.WriteFile(s.path, b, 0o600)
}
