package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// Keeping leet in step with leetcode.com. The problem list (with a status
// per problem) is cached for a week, so on its own a problem solved on the
// website would take that long to show a ✓ here. Sync closes the gap: the
// TUI calls it when a session starts and every couple of minutes after,
// and it reads the latest submissions (cheap) and, once a day, the whole
// status list again in the background.

// SyncResult is what changed since the TUI last asked.
type SyncResult struct {
	// Statuses are problem statuses to apply: "ac" or "notac".
	Statuses map[string]string
	// Solved are problems that turned solved with this sync.
	Solved []string
	// Full is set when Statuses is the whole list from a daily refresh.
	Full bool
}

// FullSyncEvery is how often the whole status list is fetched again.
const FullSyncEvery = 24 * time.Hour

const syncLimit = 20

// Sync reads the user's latest submissions and applies them to the cached
// problem list. It starts a full refresh in the background at most once a
// day; its result comes with a later Sync.
func (s *Service) Sync(ctx context.Context) (SyncResult, error) {
	res := SyncResult{Statuses: map[string]string{}}
	if !s.SignedIn() {
		return res, nil
	}
	s.mu.Lock()
	if full := s.fullStatuses; full != nil {
		s.fullStatuses = nil
		res.Full = true
		for k, v := range full {
			res.Statuses[k] = v
		}
	}
	s.mu.Unlock()
	s.maybeFullSync()

	user := s.username(ctx)
	var recent []leetcode.Submission
	nAC := 0
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		var err error
		if user != "" {
			if recent, err = c.RecentAccepted(ctx, user, syncLimit); err != nil {
				return err
			}
			nAC = len(recent)
		}
		// Any verdict (to mark tried-but-unsolved). If LeetCode stops
		// answering this, the solved marks still come from above.
		if subs, err := c.RecentSubmissions(ctx, syncLimit); err == nil {
			recent = append(recent, subs...)
		} else {
			log.Warn("sync: submissionList failed", "err", err)
		}
		return nil
	})
	if err != nil {
		log.Warn("sync", "status", "error", "err", err)
		return res, err
	}
	var acAt []time.Time
	for _, sub := range recent {
		if sub.Accepted() {
			acAt = append(acAt, sub.At)
		}
	}
	s.RecordAccepted(acAt...)
	for _, sub := range recent {
		switch {
		case sub.Accepted():
			res.Statuses[sub.Slug] = "ac"
		case res.Statuses[sub.Slug] == "":
			res.Statuses[sub.Slug] = "notac"
		}
	}
	res.Solved = s.applyStatuses(res.Statuses)
	attempted := 0
	for _, v := range res.Statuses {
		if v == "notac" {
			attempted++
		}
	}
	log.Info("sync", "recent_ac", nAC, "newly_solved", len(res.Solved), "attempted", attempted, "full", res.Full, "status", "ok")
	if len(res.Solved) > 0 {
		_ = os.Remove(filepath.Join(s.Cache.Dir, s.cacheKey("profile")+".json")) // new counts and calendar
	}
	return res, nil
}

// applyStatuses sets statuses in the cached list: "ac" always wins, "notac"
// only fills in a problem never tried. It returns the problems that turned
// solved.
func (s *Service) applyStatuses(st map[string]string) []string {
	s.mu.Lock()
	if s.synced == nil {
		s.synced = map[string]string{}
	}
	for k, v := range st {
		if v == "ac" || s.synced[k] == "" {
			s.synced[k] = v
		}
	}
	var solved []string
	changed := false
	for i := range s.problems {
		p := &s.problems[i]
		want, ok := st[p.Slug]
		if !ok || want == p.Status {
			continue
		}
		switch {
		case want == "ac":
			p.Status = "ac"
			solved = append(solved, p.Slug)
			changed = true
		case want == "notac" && p.Status == "":
			p.Status = "notac"
			changed = true
		}
	}
	ps := s.problems
	s.mu.Unlock()
	if changed {
		_ = s.Cache.Put(s.cacheKey("problems"), ps)
	}
	return solved
}

// username is the signed-in user's name, from the cached profile when there
// is one.
func (s *Service) username(ctx context.Context) string {
	var p Profile
	if found, _, _ := s.Cache.Get(s.cacheKey("profile"), 365*24*time.Hour, &p); found && p.Username != "" {
		return p.Username
	}
	if p, err := s.Profile(ctx, false); err == nil && p != nil {
		return p.Username
	}
	return ""
}

// maybeFullSync fetches every problem's status again in the background when
// the last full fetch is a day old.
func (s *Service) maybeFullSync() {
	key := s.cacheKey("problems") + "_synced"
	var at time.Time
	found, fresh, _ := s.Cache.Get(key, FullSyncEvery, &at)
	s.mu.Lock()
	if (found && fresh) || s.fullRunning {
		s.mu.Unlock()
		return
	}
	if !found {
		// First run: the list itself was just fetched (or is about to be);
		// count from now.
		s.mu.Unlock()
		_ = s.Cache.Put(key, s.Now())
		return
	}
	s.fullRunning = true
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		defer func() { s.mu.Lock(); s.fullRunning = false; s.mu.Unlock() }()
		var all []leetcode.Problem
		err := s.withAuth(ctx, func(c *leetcode.Client) error {
			var err error
			all, err = c.AllProblems(ctx, nil)
			return err
		})
		if err != nil || len(all) == 0 {
			return
		}
		st := make(map[string]string, len(all))
		for _, p := range all {
			if p.Status != "" {
				st[p.Slug] = p.Status
			}
		}
		_ = s.Cache.Put(s.cacheKey("problems"), all)
		_ = s.Cache.Put(key, s.Now())
		s.mu.Lock()
		s.problems = all
		s.fullStatuses = st
		s.mu.Unlock()
	}()
}

// LastSubmission is the code of the user's latest LeetCode submission of
// slug in lang, if there is one.
func (s *Service) LastSubmission(ctx context.Context, slug, lang string) (string, bool, error) {
	if !s.SignedIn() {
		return "", false, nil
	}
	var code string
	found := false
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		subs, err := c.QuestionSubmissions(ctx, slug, 20)
		if err != nil {
			log.Warn("prefill: questionSubmissionList failed", "slug", slug, "err", err)
			return err
		}
		for _, sub := range subs {
			if !strings.EqualFold(sub.Lang, lang) {
				continue
			}
			code, _, err = c.SubmissionCode(ctx, sub.ID)
			if err != nil {
				log.Warn("prefill: submissionDetails failed", "slug", slug, "err", err)
				return err
			}
			found = code != ""
			return nil
		}
		return nil
	})
	switch {
	case err != nil:
		log.Info("prefill", "slug", slug, "lang", lang, "result", "error: "+err.Error())
	case found:
		log.Info("prefill", "slug", slug, "lang", lang, "result", "ok")
	default:
		log.Info("prefill", "slug", slug, "lang", lang, "result", "none")
	}
	return code, found, err
}

// PrefillSolution writes code as the solution file for slug in lang, only if
// there is no such file yet.
func (s *Service) PrefillSolution(q *leetcode.Question, lang, code string) (string, bool, error) {
	path := s.SolutionPath(q.Slug, lang)
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	}
	if err := os.MkdirAll(s.Paths.SolutionsDir, 0o755); err != nil {
		return "", false, err
	}
	l := leetcode.LangBySlug(lang)
	header := l.Comment + " " + q.FrontendID + ". " + q.Title + "\n" + l.Comment + " " + q.URL() + "\n" +
		l.Comment + " Your last submission on LeetCode.\n\n"
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return path, false, nil // someone made it meanwhile: keep theirs
	}
	defer f.Close()
	if _, err := f.WriteString(header + strings.TrimRight(code, "\n") + "\n"); err != nil {
		return "", false, err
	}
	return path, true, nil
}
