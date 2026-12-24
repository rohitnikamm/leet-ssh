package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// Starred lists are the user's own LeetCode lists (Favorite and the ones
// they made). stars.json in the config dir keeps them as last read from
// LeetCode, and the changes made in leet that LeetCode hasn't had yet;
// leet shows the two together, so a star shows at once, offline too. The
// queue watcher sends the changes in order.

// StarList is one of the user's lists.
type StarList struct {
	Slug  string   `json:"slug"`
	Name  string   `json:"name"`
	Slugs []string `json:"slugs"`
}

type starChange struct {
	List  string    `json:"list"`
	Slug  string    `json:"slug"`
	On    bool      `json:"on"`
	At    time.Time `json:"at"`
	Tries int       `json:"tries,omitempty"` // LeetCode answered with an error
}

type starsFile struct {
	Lists   []StarList   `json:"lists"`
	Fetched time.Time    `json:"fetched,omitzero"`
	Pending []starChange `json:"pending,omitempty"`
}

// starTries is how many times a change LeetCode keeps failing is tried.
const starTries = 5

func (s *Service) starsPath() string { return filepath.Join(s.Paths.ConfigDir, "stars.json") }

// withStars runs f on stars.json under the locks, saving it when f
// returns true.
func (s *Service) withStars(f func(sf *starsFile) bool) error {
	s.starsMu.Lock()
	defer s.starsMu.Unlock()
	unlock, err := s.lockFile(s.starsPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	var sf starsFile
	if b, err := os.ReadFile(s.starsPath()); err == nil {
		if err := json.Unmarshal(b, &sf); err != nil {
			return fmt.Errorf("stars.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !f(&sf) {
		return nil
	}
	b, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.starsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.starsPath())
}

// applied is the lists with the pending changes made.
func (sf *starsFile) applied() []StarList {
	out := make([]StarList, len(sf.Lists))
	for i, l := range sf.Lists {
		out[i] = StarList{Slug: l.Slug, Name: l.Name, Slugs: slices.Clone(l.Slugs)}
	}
	for _, c := range sf.Pending {
		for i := range out {
			if out[i].Slug == c.List {
				out[i].Slugs = setIn(out[i].Slugs, c.Slug, c.On)
			}
		}
	}
	return out
}

// setIn puts slug in (on) or takes it out of a list of slugs.
func setIn(slugs []string, slug string, on bool) []string {
	has := slices.Contains(slugs, slug)
	switch {
	case on && !has:
		return append(slugs, slug)
	case !on && has:
		return slices.DeleteFunc(slugs, func(x string) bool { return x == slug })
	}
	return slugs
}

// StarLists is the lists as last read, with the waiting changes made.
func (s *Service) StarLists() []StarList {
	var out []StarList
	_ = s.withStars(func(sf *starsFile) bool { out = sf.applied(); return false })
	return out
}

// PendingStars is how many changes LeetCode hasn't had yet.
func (s *Service) PendingStars() int {
	n := 0
	_ = s.withStars(func(sf *starsFile) bool { n = len(sf.Pending); return false })
	return n
}

// SetStar puts slug in list (on) or takes it out. It shows at once and is
// sent in the background; undoing a change not sent yet drops it.
func (s *Service) SetStar(list, slug string, on bool) error {
	err := s.withStars(func(sf *starsFile) bool {
		for i, c := range sf.Pending {
			if c.List == list && c.Slug == slug {
				if c.On == on {
					return false
				}
				sf.Pending = slices.Delete(sf.Pending, i, i+1) // undone before it went
				return true
			}
		}
		for _, l := range sf.Lists {
			if l.Slug == list && slices.Contains(l.Slugs, slug) == on {
				return false // already so on LeetCode
			}
		}
		sf.Pending = append(sf.Pending, starChange{List: list, Slug: slug, On: on, At: s.Now()})
		return true
	})
	if err == nil {
		s.KickQueue()
	}
	return err
}

// ReplayStars sends the waiting changes in order. It stops at the first
// LeetCode can't take now (offline, signed out, busy), which stays first;
// one LeetCode refuses (the list is gone) is dropped, as is one that fails
// starTries times. It returns how many LeetCode has now.
func (s *Service) ReplayStars(ctx context.Context) (int, error) {
	if !s.starsSend.TryLock() {
		return 0, nil
	}
	defer s.starsSend.Unlock()
	sent := 0
	for {
		var c starChange
		ok := false
		if err := s.withStars(func(sf *starsFile) bool {
			if len(sf.Pending) > 0 {
				c, ok = sf.Pending[0], true
			}
			return false
		}); err != nil || !ok {
			return sent, err
		}
		err := s.withAuth(ctx, func(cl *leetcode.Client) error {
			if c.On {
				return cl.AddToList(ctx, c.List, c.Slug)
			}
			return cl.RemoveFromList(ctx, c.List, c.Slug)
		})
		var le *leetcode.ListError
		done := err == nil || leetcode.IsAlreadyDone(err)
		drop := !done && errors.As(err, &le)
		if !done && !drop {
			if IsOffline(err) || errors.Is(err, leetcode.ErrSignedOut) || ctx.Err() != nil {
				return sent, err
			}
			c.Tries++
			drop = c.Tries >= starTries
		}
		if drop {
			log.Warn("star dropped", "list", c.List, "slug", c.Slug, "err", err)
		}
		if e := s.withStars(func(sf *starsFile) bool {
			if len(sf.Pending) == 0 || sf.Pending[0].List != c.List || sf.Pending[0].Slug != c.Slug {
				return false // undone meanwhile
			}
			if !done && !drop {
				sf.Pending[0].Tries = c.Tries
				return true
			}
			sf.Pending = sf.Pending[1:]
			if done {
				for i := range sf.Lists {
					if sf.Lists[i].Slug == c.List {
						sf.Lists[i].Slugs = setIn(sf.Lists[i].Slugs, c.Slug, c.On)
					}
				}
			}
			return true
		}); e != nil {
			return sent, e
		}
		if !done && !drop {
			return sent, err
		}
		if done {
			sent++
		}
	}
}

// RefreshStars sends the waiting changes, then reads the lists and their
// problems again. Offline, it returns the lists as kept, with the error.
func (s *Service) RefreshStars(ctx context.Context) ([]StarList, error) {
	if _, err := s.ReplayStars(ctx); err != nil && (IsOffline(err) || errors.Is(err, leetcode.ErrSignedOut)) {
		return s.StarLists(), err
	}
	var lists []StarList
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		ls, err := c.MyLists(ctx)
		if err != nil {
			return err
		}
		lists = lists[:0]
		for _, l := range ls {
			ps, err := c.ListProblems(ctx, l.Slug)
			if err != nil {
				return err
			}
			sl := StarList{Slug: l.Slug, Name: l.Name, Slugs: []string{}}
			for _, p := range ps {
				sl.Slugs = append(sl.Slugs, p.Slug)
			}
			lists = append(lists, sl)
		}
		return nil
	})
	if err != nil {
		return s.StarLists(), err
	}
	var out []StarList
	err = s.withStars(func(sf *starsFile) bool {
		sf.Lists, sf.Fetched = lists, s.Now()
		out = sf.applied()
		return true
	})
	return out, err
}

// NewStarList makes an empty list on LeetCode and keeps it.
func (s *Service) NewStarList(ctx context.Context, name string) (StarList, error) {
	var l leetcode.List
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		var err error
		l, err = c.NewList(ctx, name)
		return err
	})
	if err != nil {
		return StarList{}, err
	}
	sl := StarList{Slug: l.Slug, Name: l.Name, Slugs: []string{}}
	err = s.withStars(func(sf *starsFile) bool {
		sf.Lists = append(sf.Lists, sl)
		return true
	})
	return sl, err
}
