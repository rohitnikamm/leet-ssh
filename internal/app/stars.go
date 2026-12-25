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
	// Next is when a change that failed is tried again.
	Next time.Time `json:"next,omitzero"`
	// Sending is when a leet began sending it: an undo then goes after it
	// instead of dropping it. A mark older than sendingFor is a leet that
	// stopped mid-send, and the change is sent again.
	Sending time.Time `json:"sending,omitzero"`
}

type starsFile struct {
	Lists   []StarList   `json:"lists"`
	Fetched time.Time    `json:"fetched,omitzero"`
	Pending []starChange `json:"pending,omitempty"`
	// More is how many lists LeetCode left out of its answer.
	More int `json:"more,omitempty"`
	// Gen goes up when a leet changes Lists from its own sends, so a
	// refresh in another leet knows that what it read may be older.
	Gen int `json:"gen,omitempty"`
}

const (
	// A change LeetCode keeps failing is dropped once it has failed
	// starTries times and for starGiveUp.
	starTries  = 5
	starGiveUp = 24 * time.Hour
)

// starBackoff is the wait after a change's nth failure: 30 s doubling,
// at most 30 minutes.
func starBackoff(n int) time.Duration {
	return min(30*time.Second<<min(n-1, 6), 30*time.Minute)
}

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
			// Damaged: set it aside and start again. The lists come back
			// from LeetCode; changes not sent yet are in the copy.
			bad := fmt.Sprintf("%s.bad-%d", s.starsPath(), s.Now().Unix())
			log.Warn("stars.json can't be read; set aside", "copy", bad, "err", err)
			if err := os.Rename(s.starsPath(), bad); err != nil {
				return fmt.Errorf("stars.json: %w", err)
			}
			sf = starsFile{}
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

// PendingStars is how many changes LeetCode hasn't had yet. It is asked
// on every frame the save card is open, so it reads stars.json again only
// when the file has changed.
func (s *Service) PendingStars() int {
	fi, err := os.Stat(s.starsPath())
	var mod time.Time
	var size int64
	if err == nil {
		mod, size = fi.ModTime(), fi.Size()
	}
	c := &s.pending
	c.Lock()
	defer c.Unlock()
	if c.ok && c.mod.Equal(mod) && c.size == size {
		return c.n
	}
	n := 0
	if s.withStars(func(sf *starsFile) bool { n = len(sf.Pending); return false }) != nil {
		return 0
	}
	c.ok, c.mod, c.size, c.n = true, mod, size, n
	return n
}

// MoreStarLists is how many of the user's lists LeetCode left out.
func (s *Service) MoreStarLists() int {
	n := 0
	_ = s.withStars(func(sf *starsFile) bool { n = sf.More; return false })
	return n
}

// SetStar puts slug in list (on) or takes it out. It shows at once and is
// sent in the background; undoing a change not sent yet drops it, and one
// on its way is followed by the undo.
func (s *Service) SetStar(list, slug string, on bool) error {
	err := s.withStars(func(sf *starsFile) bool {
		for i := len(sf.Pending) - 1; i >= 0; i-- {
			c := sf.Pending[i]
			if c.List != list || c.Slug != slug {
				continue
			}
			if c.On == on {
				return false
			}
			if !c.Sending.IsZero() {
				break // on its way: the undo goes after it
			}
			sf.Pending = slices.Delete(sf.Pending, i, i+1) // undone before it went
			return true
		}
		if i := slices.IndexFunc(sf.Pending, func(c starChange) bool { return c.List == list && c.Slug == slug }); i >= 0 {
			sf.Pending = append(sf.Pending, starChange{List: list, Slug: slug, On: on, At: s.Now()})
			return true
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

// ReplayStars sends the waiting changes in order. It stops, keeping them
// all, while LeetCode can't be reached or won't take the sign-in. One
// LeetCode refuses (the list is gone) is dropped; one that fails waits,
// longer each time, while the changes behind it go, and is dropped once
// it has failed starTries times and for starGiveUp. It returns how many
// LeetCode has now.
func (s *Service) ReplayStars(ctx context.Context) (int, error) {
	if !s.starsSend.TryLock() {
		return 0, nil // a refresh or another send is on it
	}
	defer s.starsSend.Unlock()
	return s.replayStars(ctx)
}

// next marks the first change that can go now as on its way and returns
// it; false when none can.
func (s *Service) nextStar() (starChange, bool, error) {
	var c starChange
	ok := false
	err := s.withStars(func(sf *starsFile) bool {
		now := s.Now()
		for i, p := range sf.Pending {
			earlier := slices.ContainsFunc(sf.Pending[:i], func(e starChange) bool { return e.List == p.List && e.Slug == p.Slug })
			if earlier {
				continue // its pair goes first
			}
			if !p.Sending.IsZero() && now.Sub(p.Sending) < sendingFor {
				continue // another leet is sending it
			}
			if p.Next.After(now) {
				continue
			}
			sf.Pending[i].Sending = now
			c, ok = sf.Pending[i], true
			return true
		}
		return false
	})
	return c, ok, err
}

// settle records what became of c: done (LeetCode has it), dropped, or
// kept to try again (tried counts a failure).
func (s *Service) settle(c starChange, done, drop, tried bool) error {
	return s.withStars(func(sf *starsFile) bool {
		i := slices.IndexFunc(sf.Pending, func(p starChange) bool {
			return p.List == c.List && p.Slug == c.Slug && p.On == c.On && p.Sending.Equal(c.Sending)
		})
		if i < 0 {
			return false
		}
		if !done && !drop {
			p := &sf.Pending[i]
			p.Sending = time.Time{}
			if tried {
				p.Tries++
				p.Next = s.Now().Add(starBackoff(p.Tries))
			}
			return true
		}
		sf.Pending = slices.Delete(sf.Pending, i, i+1)
		if done {
			sf.Gen++
			for j := range sf.Lists {
				if sf.Lists[j].Slug == c.List {
					sf.Lists[j].Slugs = setIn(sf.Lists[j].Slugs, c.Slug, c.On)
				}
			}
		}
		return true
	})
}

// waitForSignIn reports whether err means LeetCode can't take changes
// now: offline, or the sign-in is missing, refused or unreadable.
func waitForSignIn(ctx context.Context, err error) bool {
	var se *SignInError
	return IsOffline(err) || authFailed(err) || errors.As(err, &se) || ctx.Err() != nil
}

func (s *Service) replayStars(ctx context.Context) (int, error) {
	sent := 0
	var last error
	for {
		c, ok, err := s.nextStar()
		if err != nil || !ok {
			if err == nil {
				err = last
			}
			return sent, err
		}
		err = s.withAuth(ctx, func(cl *leetcode.Client) error {
			if c.On {
				return cl.AddToList(ctx, c.List, c.Slug)
			}
			return cl.RemoveFromList(ctx, c.List, c.Slug)
		})
		var le *leetcode.ListError
		done := err == nil || leetcode.IsAlreadyDone(err)
		drop := !done && errors.As(err, &le)
		if !done && !drop && waitForSignIn(ctx, err) {
			if e := s.settle(c, false, false, false); e != nil {
				return sent, e
			}
			return sent, err
		}
		if !done && !drop {
			drop = c.Tries+1 >= starTries && s.Now().Sub(c.At) >= starGiveUp
			last = err
		}
		if drop {
			log.Warn("star dropped", "list", c.List, "slug", c.Slug, "err", err)
		}
		if e := s.settle(c, done, drop, !done && !drop); e != nil {
			return sent, e
		}
		if done {
			sent++
		}
	}
}

// RefreshStars sends the waiting changes, then reads the lists and their
// problems again. It waits for a send on its way, so what it reads has
// it. Offline, it returns the lists as kept, with the error.
func (s *Service) RefreshStars(ctx context.Context) ([]StarList, error) {
	s.starsSend.Lock()
	defer s.starsSend.Unlock()
	if _, err := s.replayStars(ctx); err != nil && waitForSignIn(ctx, err) {
		return s.StarLists(), err
	}
	// Another leet may send a change while this one reads: then what was
	// read can be older than stars.json, and it is read again.
	var out []StarList
	for try := 0; ; try++ {
		gen := 0
		if err := s.withStars(func(sf *starsFile) bool { gen = sf.Gen; return false }); err != nil {
			return nil, err
		}
		lists, more, err := s.readStarLists(ctx)
		if err != nil {
			return s.StarLists(), err
		}
		stale := false
		err = s.withStars(func(sf *starsFile) bool {
			if sf.Gen != gen && try < 2 {
				stale = true
				return false
			}
			sf.Lists, sf.More, sf.Fetched = lists, more, s.Now()
			out = sf.applied()
			return true
		})
		if !stale {
			return out, err
		}
	}
}

// readStarLists reads the lists and their problems from LeetCode.
func (s *Service) readStarLists(ctx context.Context) ([]StarList, int, error) {
	var lists []StarList
	more := 0
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		ls, n, err := c.MyLists(ctx)
		if err != nil {
			return err
		}
		lists, more = lists[:0], n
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
	return lists, more, err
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
		sf.Gen++
		return true
	})
	return sl, err
}
