package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/review"
)

// Review is the spaced-repetition deck (review.json), opened on first use.
func (s *Service) Review() *review.Deck {
	s.deckOnce.Do(func() {
		d, err := review.Open(s.Paths.ReviewFile, s.Config().ReviewRetention)
		if err != nil {
			log.Error("review deck", "err", err)
			// An in-memory deck in a temporary place, so leet still works and
			// the unreadable file is left alone.
			d, _ = review.Open(filepath.Join(os.TempDir(), fmt.Sprintf("leet-review-%d.json", os.Getpid())), 0)
		}
		s.deck = d
	})
	return s.deck
}

// Attempt is a kept copy of a solution.
type Attempt struct {
	N    int
	Lang string
	Path string
	At   time.Time
}

var attemptRe = regexp.MustCompile(`^attempt-(\d+)\.(\w+)$`)

func (s *Service) attemptsDir(slug string) string {
	return filepath.Join(s.Paths.SolutionsDir, "attempts", slug)
}

// Attempts lists slug's kept attempts, oldest first.
func (s *Service) Attempts(slug string) []Attempt {
	ents, err := os.ReadDir(s.attemptsDir(slug))
	if err != nil {
		return nil
	}
	var out []Attempt
	for _, e := range ents {
		m := attemptRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		info, _ := e.Info()
		a := Attempt{N: n, Path: filepath.Join(s.attemptsDir(slug), e.Name())}
		if info != nil {
			a.At = info.ModTime()
		}
		for _, l := range leetcode.Langs {
			if l.Ext == m[2] {
				a.Lang = l.Slug
				break
			}
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}

// KeepAttempt copies the solution file to attempts/<slug>/attempt-N, the
// next number, and returns N. When the latest attempt already holds the
// same code it returns that one's number and writes nothing.
func (s *Service) KeepAttempt(slug, lang string) (int, error) {
	code, err := os.ReadFile(s.SolutionPath(slug, lang))
	if err != nil {
		return 0, err
	}
	as := s.Attempts(slug)
	if len(as) > 0 {
		last := as[len(as)-1]
		if b, err := os.ReadFile(last.Path); err == nil && bytes.Equal(b, code) {
			return last.N, nil
		}
	}
	n := 1
	if len(as) > 0 {
		n = as[len(as)-1].N + 1
	}
	dir := s.attemptsDir(slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	path := filepath.Join(dir, fmt.Sprintf("attempt-%d.%s", n, leetcode.LangBySlug(lang).Ext))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	if _, err := f.Write(code); err != nil {
		f.Close()
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	_ = s.Review().SetAttempts(slug, n)
	return n, nil
}

// FreshSolution starts slug over in lang for a review: the current file
// is kept as an attempt (unless it is still the starter code), then the
// starter code replaces it. It returns the path and the attempt kept (0
// when none was).
func (s *Service) FreshSolution(q *leetcode.Question, lang string) (string, int, error) {
	path := s.SolutionPath(q.Slug, lang)
	kept := 0
	if b, err := os.ReadFile(path); err == nil && !s.isStarter(q, lang, b) {
		n, err := s.KeepAttempt(q.Slug, lang)
		if err != nil {
			return "", 0, fmt.Errorf("could not keep your last attempt, so the file is left as it is: %w", err)
		}
		kept = n
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return "", kept, err
	}
	p, _, err := s.EnsureSolution(q, lang)
	return p, kept, err
}

func (s *Service) isStarter(q *leetcode.Question, lang string, b []byte) bool {
	snip, ok := q.Snippet(lang)
	return ok && bytes.Contains(b, []byte(snip.Code)) && len(bytes.TrimSpace(b)) <= len(snip.Code)+200
}
