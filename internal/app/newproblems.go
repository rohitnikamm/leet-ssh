package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/neetcode"
)

// Watching for new problems: once a day (leet serve) and on R, leet reads
// LeetCode's problem list and NeetCode's repository and compares them with
// what it saw last. Problems it hasn't seen are "new" for a week; NeetCode
// adding write-ups or changing who is in the NeetCode 150 or Blind 75 is
// news too. The first look only learns what there is: nothing is new yet.

// CheckEvery is how often serve looks.
const CheckEvery = 24 * time.Hour

// NewFor is how long a problem counts as new.
const NewFor = 7 * 24 * time.Hour

// prefetchNew caps how many new problems one look fetches ahead.
const prefetchNew = 30

// NewProblem is a problem leet hadn't seen before.
type NewProblem struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
	From  string `json:"from"` // "LeetCode", "NeetCode"
}

// NewReport is what one look found.
type NewReport struct {
	At        time.Time      `json:"at"`
	Problems  []NewProblem   `json:"problems,omitempty"`
	Solutions []string       `json:"solutions,omitempty"` // slugs with a new NeetCode write-up
	Lists     []lists.Change `json:"lists,omitempty"`
	Shown     bool           `json:"shown,omitempty"` // a session has shown it
}

// Empty reports whether the look found nothing.
func (r NewReport) Empty() bool {
	return len(r.Problems) == 0 && len(r.Solutions) == 0 && len(r.Lists) == 0
}

// Summary is the report in a line: "3 new problems · 2 new NeetCode
// solutions · Two Sum joined the NeetCode 150".
func (r NewReport) Summary(title func(string) string) string {
	var parts []string
	switch n := len(r.Problems); {
	case n == 1:
		parts = append(parts, "1 new problem: "+r.Problems[0].Title)
	case n > 1:
		parts = append(parts, fmt.Sprintf("%d new problems", n))
	}
	switch n := len(r.Solutions); {
	case n == 1:
		parts = append(parts, "a new NeetCode solution: "+title(r.Solutions[0]))
	case n > 1:
		parts = append(parts, fmt.Sprintf("%d new NeetCode solutions", n))
	}
	names := map[string]string{"neetcode150": "the NeetCode 150", "blind75": "the Blind 75"}
	if len(r.Lists) == 1 {
		c := r.Lists[0]
		verb := " left "
		if c.Join {
			verb = " joined "
		}
		parts = append(parts, title(c.Slug)+verb+names[c.List])
	} else if len(r.Lists) > 1 {
		parts = append(parts, fmt.Sprintf("%d changes to NeetCode's lists", len(r.Lists)))
	}
	return strings.Join(parts, " · ")
}

// newsFile is what leet remembers between looks (cache/new.json).
type newsFile struct {
	Known     []string             `json:"known"` // LeetCode slugs seen, sorted
	NeetSHA   string               `json:"neetcode_sha"`
	FirstSeen map[string]time.Time `json:"first_seen"`
	Changes   []lists.Change       `json:"list_changes"` // on top of the built-in lists
	LastCheck time.Time            `json:"last_check"`
	Latest    NewReport            `json:"latest"`
}

func (s *Service) newsPath() string { return filepath.Join(s.Paths.CacheDir, "new.json") }

func (s *Service) loadNews() newsFile {
	var f newsFile
	if b, err := os.ReadFile(s.newsPath()); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if f.FirstSeen == nil {
		f.FirstSeen = map[string]time.Time{}
	}
	return f
}

func (s *Service) saveNews(f newsFile) error {
	if err := os.MkdirAll(s.Paths.CacheDir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	tmp := s.newsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.newsPath())
}

// ApplyListChanges puts NeetCode's recorded list changes on the built-in
// lists (at start).
func (s *Service) ApplyListChanges() {
	s.newsMu.Lock()
	defer s.newsMu.Unlock()
	lists.Apply(s.loadNews().Changes)
}

// NewProblems are the problems first seen in the last week, with when.
func (s *Service) NewProblems() map[string]time.Time {
	s.newsMu.Lock()
	defer s.newsMu.Unlock()
	out := map[string]time.Time{}
	for slug, at := range s.loadNews().FirstSeen {
		if s.now().Sub(at) < NewFor {
			out[slug] = at
		}
	}
	return out
}

// TakeNews is the latest look's report if no session has shown it yet
// (and marks it shown); ok false otherwise.
func (s *Service) TakeNews() (NewReport, bool) {
	s.newsMu.Lock()
	defer s.newsMu.Unlock()
	f := s.loadNews()
	if f.Latest.Shown || f.Latest.Empty() || s.now().Sub(f.Latest.At) > NewFor {
		return NewReport{}, false
	}
	f.Latest.Shown = true
	_ = s.saveNews(f)
	r := f.Latest
	r.Shown = false
	return r, true
}

// CheckNew looks for new problems, at most once a day unless force. Its
// report is also kept for TakeNews.
func (s *Service) CheckNew(ctx context.Context, force bool) (NewReport, error) {
	s.checkMu.Lock() // one look at a time
	defer s.checkMu.Unlock()
	s.newsMu.Lock()
	f := s.loadNews()
	s.newsMu.Unlock()
	if !force && !f.LastCheck.IsZero() && s.now().Sub(f.LastCheck) < CheckEvery {
		return f.Latest, nil
	}
	now := s.now()
	rep := NewReport{At: now}
	seen := func(slug string) {
		if _, ok := f.FirstSeen[slug]; !ok {
			f.FirstSeen[slug] = now
		}
	}
	var errs []error

	// LeetCode: slugs not in the list before.
	if all, err := s.latestProblems(ctx); err != nil {
		errs = append(errs, fmt.Errorf("LeetCode: %w", err))
	} else if len(all) > 0 {
		first := len(f.Known) == 0
		known := map[string]bool{}
		for _, k := range f.Known {
			known[k] = true
		}
		for _, p := range all {
			if !known[p.Slug] {
				known[p.Slug] = true
				if !first {
					seen(p.Slug)
					rep.Problems = append(rep.Problems, NewProblem{p.Slug, p.Title, "LeetCode"})
				}
			}
		}
		f.Known = f.Known[:0]
		for k := range known {
			f.Known = append(f.Known, k)
		}
		sort.Strings(f.Known)
	}

	// NeetCode: a new commit's entries, write-ups and list changes.
	old := s.neet().Cached()
	if ix, err := s.neet().Index(ctx, true); err != nil {
		errs = append(errs, fmt.Errorf("NeetCode: %w", err))
	} else if old != nil && ix.SHA != old.SHA {
		s.diffNeetCode(old, ix, &f, &rep, seen)
	}
	if ix := s.neet().Cached(); ix != nil {
		f.NeetSHA = ix.SHA
	}

	// Fetch the new ones ahead, so they open at once (and offline).
	for i, p := range rep.Problems {
		if i >= prefetchNew || ctx.Err() != nil {
			break
		}
		if _, err := s.Question(ctx, p.Slug, false); err != nil {
			log.Warn("new problems: prefetch", "slug", p.Slug, "err", err)
		}
	}
	for i, slug := range rep.Solutions {
		if i >= prefetchNew || ctx.Err() != nil {
			break
		}
		_, _ = s.NeetCodeSolution(ctx, slug, "python3", false)
	}

	// Forget first-seen dates long past.
	for slug, at := range f.FirstSeen {
		if now.Sub(at) > 4*NewFor {
			delete(f.FirstSeen, slug)
		}
	}
	if len(errs) < 2 {
		f.LastCheck = now // one source answering is a look; both failing tries again sooner
	}
	if !rep.Empty() {
		f.Latest = rep
	}
	s.newsMu.Lock()
	err := s.saveNews(f)
	lists.Apply(f.Changes)
	s.newsMu.Unlock()
	log.Info("new problems", "problems", len(rep.Problems), "solutions", len(rep.Solutions), "list_changes", len(rep.Lists), "errors", len(errs))
	if len(errs) > 0 {
		err = errors.Join(errs...)
	}
	return rep, err
}

// latestProblems is LeetCode's list: the cached one when it was fetched in
// the last few minutes (R fetched it just before), else fetched now.
func (s *Service) latestProblems(ctx context.Context) ([]leetcode.Problem, error) {
	var cached []leetcode.Problem
	if found, fresh, _ := s.Cache.Get(s.cacheKey("problems"), 5*time.Minute, &cached); found && fresh && len(cached) > 0 {
		return cached, nil
	}
	return s.Problems(ctx, true, nil)
}

func (s *Service) diffNeetCode(old, ix *neetcode.Index, f *newsFile, rep *NewReport, seen func(string)) {
	for _, e := range ix.Problems {
		slug := e.Slug()
		if slug == "" {
			continue
		}
		before, had := old.Lookup(slug)
		if !had && !slices.ContainsFunc(rep.Problems, func(p NewProblem) bool { return p.Slug == slug }) {
			if _, ok := f.FirstSeen[slug]; !ok {
				seen(slug)
				rep.Problems = append(rep.Problems, NewProblem{slug, e.Problem, "NeetCode"})
			}
		}
		if ix.ArticleName(slug) != "" && old.ArticleName(slug) == "" {
			rep.Solutions = append(rep.Solutions, slug)
		}
		for _, l := range []struct {
			key       string
			now, then bool
		}{{"neetcode150", e.NeetCode150, before.NeetCode150}, {"blind75", e.Blind75, before.Blind75}} {
			if l.now != l.then {
				c := lists.Change{List: l.key, Slug: slug, Pattern: e.Pattern, Join: l.now}
				f.Changes = append(f.Changes, c)
				rep.Lists = append(rep.Lists, c)
			}
		}
	}
	// Entries NeetCode removed leave its lists too.
	for _, e := range old.Problems {
		if _, ok := ix.Lookup(e.Slug()); ok {
			continue
		}
		for _, l := range []struct {
			key string
			in  bool
		}{{"neetcode150", e.NeetCode150}, {"blind75", e.Blind75}} {
			if l.in {
				c := lists.Change{List: l.key, Slug: e.Slug(), Join: false}
				f.Changes = append(f.Changes, c)
				rep.Lists = append(rep.Lists, c)
			}
		}
	}
}

// WatchNew looks for new problems now and then every CheckEvery (checking
// hourly whether a day has passed, so a sleeping Mac catches up), until ctx
// ends. For leet serve.
func (s *Service) WatchNew(ctx context.Context) {
	look := func() {
		c, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if _, err := s.CheckNew(c, false); err != nil {
			log.Warn("new problems", "err", err)
		}
	}
	look()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			look()
		}
	}
}
