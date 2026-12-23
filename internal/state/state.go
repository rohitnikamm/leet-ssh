// Package state remembers per-problem choices: language and custom run input.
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

// Store is a small JSON file, shared by all sessions.
type Store struct {
	path string
	mu   sync.Mutex
	data map[string]Problem
}

// Open loads the state file (a missing file is an empty state).
func Open(path string) (*Store, error) {
	s := &Store{path: path, data: map[string]Problem{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.data); err != nil {
		s.data = map[string]Problem{}
	}
	return s, nil
}

// Get returns what is remembered for slug.
func (s *Store) Get(slug string) Problem {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data[slug]
}

// Update changes the entry for slug and saves the file.
func (s *Store) Update(slug string, f func(*Problem)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.data[slug]
	f(&p)
	s.data[slug] = p
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.path, b, 0o600)
}
