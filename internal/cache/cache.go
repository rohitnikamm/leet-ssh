// Package cache keeps LeetCode responses on disk as JSON files.
package cache

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// MaxAge is how long cached data is used before it is fetched again.
const MaxAge = 7 * 24 * time.Hour

// Store is a folder of JSON files, one per key.
type Store struct {
	Dir string
	Now func() time.Time
	mu  sync.Mutex
}

// New returns a store rooted at dir (created on first write).
func New(dir string) *Store { return &Store{Dir: dir, Now: time.Now} }

type entry struct {
	SavedAt time.Time       `json:"saved_at"`
	Data    json.RawMessage `json:"data"`
}

var unsafeChars = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func (s *Store) path(key string) string {
	return filepath.Join(s.Dir, unsafeChars.ReplaceAllString(key, "_")+".json")
}

// Get decodes the value for key into v. found is false when nothing is
// cached; fresh is false when the entry is older than maxAge.
func (s *Store) Get(key string, maxAge time.Duration, v any) (found, fresh bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	var e entry
	if err := json.Unmarshal(data, &e); err != nil {
		return false, false, nil // a broken file counts as a miss
	}
	if err := json.Unmarshal(e.Data, v); err != nil {
		return false, false, nil
	}
	return true, s.Now().Sub(e.SavedAt) < maxAge, nil
}

// Put stores v under key.
func (s *Store) Put(key string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data, err := json.Marshal(entry{SavedAt: s.Now(), Data: raw})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	return writeAtomic(s.path(key), data)
}

// writeAtomic writes through a temporary file of its own, so two writers
// of the same file (two sessions) never trip over each other's.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o600)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
