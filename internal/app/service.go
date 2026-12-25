// Package app ties the LeetCode client, the cache and the remembered state
// together for the TUI.
package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/rohitnikamm/leet/internal/viz"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rohitnikamm/leet/internal/ask"
	"github.com/rohitnikamm/leet/internal/browser"
	"github.com/rohitnikamm/leet/internal/cache"
	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/neetcode"
	"github.com/rohitnikamm/leet/internal/review"
	"github.com/rohitnikamm/leet/internal/state"
)

// Profile is what the home screen shows about the user.
type Profile struct {
	SignedIn bool               `json:"signed_in"`
	Username string             `json:"username"`
	Premium  bool               `json:"premium"`
	Progress *leetcode.Progress `json:"progress"`
}

// Backend is everything the TUI needs. Service implements it; tests fake it.
type Backend interface {
	SignedIn() bool
	Problems(ctx context.Context, force bool, progress func(done, total int)) ([]leetcode.Problem, error)
	Question(ctx context.Context, slug string, force bool) (*leetcode.Question, error)
	Profile(ctx context.Context, force bool) (*Profile, error)
	Companies(ctx context.Context, force bool) ([]leetcode.Company, error)
	CompanyProblems(ctx context.Context, company, period string, force bool) ([]leetcode.Problem, error)
	Run(ctx context.Context, q *leetcode.Question, lang, code, input string) (leetcode.Verdict, error)
	Submit(ctx context.Context, q *leetcode.Question, lang, code string) (leetcode.Verdict, error)

	Lang(slug string) string
	SetLang(slug, lang string)
	CustomInput(slug string) string
	SetCustomInput(slug, input string)
	// TagFilter is the tag filter remembered for a list ("all", "neetcode150", ...).
	TagFilter(list string) []string
	SetTagFilter(list string, tags []string)

	SolutionPath(slug, lang string) string
	EnsureSolution(q *leetcode.Question, lang string) (path string, created bool, err error)
	ReadSolution(slug, lang string) (string, error)
	Editor(sessionEnv []string) string
	DisplayPath(path string) string

	// Images fetches (from the cache when it can) and decodes statement images.
	Images(ctx context.Context, refs []images.Ref) []*images.Image
	// OpenFile opens a file on the Mac with its default app (Preview for images).
	OpenFile(path string) error

	// ThemeSetting is config.toml's theme and background.
	ThemeSetting() (theme, background string)
	// SetTheme saves them to config.toml.
	SetTheme(theme, background string) error
	// Effects is config.toml's snow, animations and advent settings.
	Effects() (snow, animations, advent string)
	// SnowSweep is config.toml's snow_sweep = "on".
	SnowSweep() bool
	// Mouse is config.toml's mouse = "on".
	Mouse() bool
	PanelFrosted() bool
	// SetSnow writes config.toml's snow ("auto", "on" or "off").
	SetSnow(value string) error

	// Sync applies the user's latest LeetCode submissions to the problem
	// statuses (see sync.go).
	Sync(ctx context.Context) (SyncResult, error)
	// LastSubmission is the code of the latest submission of slug in lang.
	LastSubmission(ctx context.Context, slug, lang string) (code string, ok bool, err error)
	// PrefillSolution writes code as the solution file unless one exists.
	PrefillSolution(q *leetcode.Question, lang, code string) (path string, written bool, err error)
	// AcceptedDays is the dates ("2006-01-02") with an Accepted
	// submission, and the date leet began keeping them.
	AcceptedDays() (days map[string]bool, since string)
	// TreeShown and SetTreeShown remember the last date whose advent tree
	// animation has played.
	TreeShown() string
	SetTreeShown(date string)
	// PresentsOpened and SetPresentsOpened remember the year whose
	// Christmas presents have opened on the tree.
	PresentsOpened() int
	SetPresentsOpened(year int)
	// SignInSource is the browser the cookies come from ("Chrome"), or ""
	// when they are pasted by hand.
	SignInSource() string
	// SignInStatus is the latest automatic sign-in refresh.
	SignInStatus() SignInEvent

	// Review is the spaced-repetition deck.
	Review() *review.Deck
	// KeepAttempt copies the solution to the next attempt-N file.
	KeepAttempt(slug, lang string) (int, error)
	// FreshSolution keeps the current file as an attempt and starts over.
	FreshSolution(q *leetcode.Question, lang string) (path string, kept int, err error)
	// Attempts lists the kept attempts, oldest first.
	Attempts(slug string) []Attempt

	// SubmissionStats is the runtime and memory distribution of an
	// accepted submission (cached).
	SubmissionStats(ctx context.Context, id string) (*leetcode.SubmissionStats, error)

	// Playlist is the filtered list the last problem was opened from.
	Playlist() *state.Playlist
	SetPlaylist(p *state.Playlist)
	// Visualize traces a Python solution on one test case, locally.
	Visualize(ctx context.Context, j viz.Job) (*viz.Trace, error)

	// Settings is config.toml's keys the Settings page shows (never the
	// cookies), with defaults filled in.
	Settings() map[string]string
	// SetSetting writes one of them (config.SetSetting).
	SetSetting(key, value string) error
	// SignInInfo says where the sign-in comes from and until when; no
	// cookie values.
	SignInInfo() SignInInfo
	// SignIn reads the cookies from the browser again (leet signin).
	SignIn(ctx context.Context, profile string) (SignInResult, error)

	// NeetCodeSolution, NeetCodeHints, VideoTitle, HasMPV, OpenVideo and
	// ReplaceSolution are in neetcode.go.
	// CommunitySolutions is a page of the community's solutions (15 a
	// page from skip), cached; Solution is one in full.
	// NewProblems are the problems first seen in the last week; TakeNews
	// the latest look's report once; CheckNew looks now (force) or when a
	// day has passed.
	// AskProviders are the tutors and whether each CLI is installed;
	// AskSignedIn checks one's sign-in where its CLI can say (codex);
	// Ask streams an answer; AskHistory / AskSave / AskClear keep each
	// problem's conversation.
	// Offline (offline.go, queue.go): RunLocal runs the solution here
	// (Python, JavaScript, TypeScript, Go, C++, Swift) against the examples; Enqueue keeps a submit for later, Queue lists them,
	// CancelQueued drops one, TakeQueueResults is the judged ones no
	// session has shown, KickQueue tries the queue now; SaveOffline saves
	// the offline lists, OfflineInfo is the latest save.
	RunLocal(ctx context.Context, q *leetcode.Question, lang, code, input string) (leetcode.Verdict, error)
	Enqueue(q *leetcode.Question, lang, code string) (Queued, error)
	Queue() []Queued
	CancelQueued(id string) error
	TakeQueueResults() []QueueResult
	KickQueue()
	SaveOffline(ctx context.Context, progress func(done, total int)) (OfflineReport, error)
	// Starred lists (stars.go): StarLists is the user's LeetCode lists as
	// last read, with the changes not yet sent applied; RefreshStars sends
	// those changes and reads the lists again; SetStar puts a problem in a
	// list or takes it out (sent in the background); NewStarList makes a
	// list (online only); PendingStars counts the changes waiting.
	StarLists() []StarList
	RefreshStars(ctx context.Context) ([]StarList, error)
	SetStar(list, slug string, on bool) error
	NewStarList(ctx context.Context, name string) (StarList, error)
	PendingStars() int
	// MoreStarLists is how many lists LeetCode left out of its answer.
	MoreStarLists() int
	OfflineInfo() OfflineReport
	AskProviders() []AskProvider
	AskSignedIn(ctx context.Context, provider string) (known, ok bool)
	Ask(ctx context.Context, provider string, c ask.Context, history []ask.Turn, question string, emit func(ask.Event)) error
	AskHistory(slug string) []ask.Turn
	AskSave(slug string, turns []ask.Turn) error
	AskClear(slug string) error
	NewProblems() map[string]time.Time
	TakeNews() (NewReport, bool)
	CheckNew(ctx context.Context, force bool) (NewReport, error)
	CommunitySolutions(ctx context.Context, slug, order, query, lang string, skip int, force bool) (leetcode.SolutionsPage, error)
	CommunitySolution(ctx context.Context, topicID string) (leetcode.Post, string, error)
	// Discussion is page pageNo of a problem's comments (20 a page);
	// Replies a comment's replies.
	Discussion(ctx context.Context, slug, order string, pageNo int, force bool) (leetcode.Discussion, error)
	Replies(ctx context.Context, commentID int) ([]leetcode.Comment, error)
	NeetCodeSolution(ctx context.Context, slug, lang string, force bool) (*neetcode.Solution, error)
	NeetCodeHints(ctx context.Context, slug string) ([]neetcode.Hint, error)
	VideoTitle(ctx context.Context, id string) string
	HasMPV() bool
	OpenVideo(id string, mpv bool) error
	ReplaceSolution(q *leetcode.Question, lang, code, from string) (path string, kept int, err error)
}

// Service is the real Backend.
type Service struct {
	Paths config.Paths
	Cache *cache.Store
	State *state.Store

	// NewClient builds a LeetCode client from the cookies; tests point it elsewhere.
	NewClient func(cfg config.Config) *leetcode.Client
	// Cookies reads the sign-in from the browser; tests fake it.
	Cookies CookieReader
	Now     func() time.Time
	Open    func(path string) error // OpenFile; nil runs /usr/bin/open
	// NeetCode is NeetCode's repository (made on first use); tests point it
	// at a fake.
	NeetCode *neetcode.Source
	OEmbed   string                 // YouTube's oEmbed endpoint; "" is the real one
	OpenURL  func(url string) error // OpenVideo; nil runs open or mpv

	mu       sync.Mutex
	problems []leetcode.Problem
	// fullStatuses is the result of a background full sync, until the
	// next Sync hands it to the TUI.
	fullStatuses map[string]string
	fullRunning  bool
	synced       map[string]string // statuses learned by Sync this run
	event        SignInEvent
	imgs         *images.Store
	deckOnce     sync.Once
	deck         *review.Deck

	slowUntil time.Time // LeetCode asked for fewer community requests until then
	// AskRunner runs the tutor CLIs; tests point it at fakes.
	AskRunner *ask.Runner
	newsMu    sync.Mutex // new.json
	offlineMu sync.Mutex // one save for offline at a time
	queueMu   sync.Mutex // queue.json, in this process
	starsMu   sync.Mutex // stars.json, in this process
	starsSend sync.Mutex // one sender of the star changes at a time
	// pending is PendingStars' answer for stars.json as last seen.
	pending struct {
		sync.Mutex
		ok   bool
		mod  time.Time
		size int64
		n    int
	}
	replayMu  sync.Mutex // one replay of the queue at a time
	queueKick chan struct{}
	kickOnce  sync.Once
	checkMu   sync.Mutex // one look for new problems at a time

	refreshMu sync.Mutex // one browser read at a time
	lastRead  time.Time
	lastFP    string
	lastErr   error
}

// NewService opens the cache and state under p.
func NewService(p config.Paths) (*Service, error) {
	if _, err := config.Load(p); err != nil {
		return nil, err
	}
	st, err := state.Open(p.StateFile)
	if err != nil {
		return nil, err
	}
	s := &Service{
		Paths: p,
		Cache: cache.New(p.CacheDir),
		State: st,
		NewClient: func(cfg config.Config) *leetcode.Client {
			return leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		},
		Cookies: browser.New(p.Home),
		Now:     time.Now,
	}
	s.ApplyListChanges() // NeetCode's changes to its lists since leet's copy
	return s, nil
}

// Config reads config.toml again, so new cookies work without a restart.
func (s *Service) Config() config.Config {
	cfg, err := config.Load(s.Paths)
	if err != nil {
		cfg, _ = config.Parse(nil)
	}
	return cfg
}

func (s *Service) client() *leetcode.Client { return s.NewClient(s.Config()) }

// SignedIn reports whether cookies are configured.
func (s *Service) SignedIn() bool { return s.Config().SignedIn() }

func (s *Service) cacheKey(base string) string {
	if s.SignedIn() {
		return base + "_user" // statuses depend on who is asking
	}
	return base + "_anon"
}

// Problems returns the full problem list, from the cache when it is fresh.
func (s *Service) Problems(ctx context.Context, force bool, progress func(done, total int)) ([]leetcode.Problem, error) {
	key := s.cacheKey("problems")
	var cached []leetcode.Problem
	found, fresh, _ := s.Cache.Get(key, cache.MaxAge, &cached)
	if found && fresh && !force {
		s.setProblems(cached)
		return cached, nil
	}
	all, err := s.client().AllProblems(ctx, progress)
	if err != nil {
		if found {
			s.setProblems(cached)
			return cached, nil // stale beats nothing
		}
		return nil, err
	}
	_ = s.Cache.Put(key, all)
	_ = s.Cache.Put(key+"_synced", s.Now()) // statuses are fresh: no full sync today
	s.setProblems(all)
	return all, nil
}

func (s *Service) setProblems(p []leetcode.Problem) {
	s.mu.Lock()
	for i := range p {
		switch want := s.synced[p[i].Slug]; {
		case want == "ac":
			p[i].Status = "ac"
		case want == "notac" && p[i].Status == "":
			p[i].Status = "notac"
		}
	}
	s.problems = p
	s.mu.Unlock()
}

// markSolved records an Accepted submission in the cached list.
func (s *Service) markSolved(slug string) {
	key := s.cacheKey("problems")
	s.mu.Lock()
	for i := range s.problems {
		if s.problems[i].Slug == slug {
			s.problems[i].Status = "ac"
		}
	}
	p := s.problems
	s.mu.Unlock()
	if p != nil {
		_ = s.Cache.Put(key, p)
	}
	_ = os.Remove(filepath.Join(s.Cache.Dir, s.cacheKey("profile")+".json"))
}

// Question returns one problem with its statement.
func (s *Service) Question(ctx context.Context, slug string, force bool) (*leetcode.Question, error) {
	key := s.cacheKey("question_" + slug)
	var q leetcode.Question
	found, fresh, _ := s.Cache.Get(key, cache.MaxAge, &q)
	if found && fresh && !force {
		return &q, nil
	}
	got, err := s.client().Question(ctx, slug)
	if err != nil {
		if found {
			return &q, nil
		}
		return nil, err
	}
	_ = s.Cache.Put(key, got)
	return got, nil
}

// Profile returns the signed-in user's progress (cached for 15 minutes).
// With a browser as cookie source it first reads the browser if there are no
// cookies yet or the stored session has expired.
func (s *Service) Profile(ctx context.Context, force bool) (*Profile, error) {
	cfg := s.Config()
	if cfg.AutoSignIn() && (!cfg.SignedIn() || s.sessionExpired()) {
		if _, err := s.refresh(ctx, cfg); err != nil && !cfg.SignedIn() {
			if quietSignedOut(err) {
				return &Profile{}, nil
			}
			return &Profile{}, s.signInError(cfg, err)
		}
	}
	if !s.SignedIn() {
		return &Profile{}, nil
	}
	key := s.cacheKey("profile")
	var p Profile
	found, fresh, _ := s.Cache.Get(key, 15*time.Minute, &p)
	if found && fresh && !force {
		return &p, nil
	}
	var me leetcode.UserStatus
	var client *leetcode.Client
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		var err error
		me, err = c.Me(ctx)
		if err == nil && (!me.IsSignedIn || me.Username == "") {
			err = leetcode.ErrRejected
		}
		client = c
		return err
	})
	if err != nil {
		if found && !authFailed(err) {
			return &p, nil
		}
		return nil, err
	}
	p = Profile{SignedIn: true, Username: me.Username, Premium: me.IsPremium != nil && *me.IsPremium}
	if prog, err := client.Progress(ctx, me.Username); err == nil {
		p.Progress = prog
		var at []time.Time
		for _, r := range prog.Recent {
			at = append(at, r.At)
		}
		s.RecordAccepted(at...)
	}
	_ = s.Cache.Put(s.cacheKey("profile"), p)
	return &p, nil
}

// Companies lists company tags.
func (s *Service) Companies(ctx context.Context, force bool) ([]leetcode.Company, error) {
	var out []leetcode.Company
	found, fresh, _ := s.Cache.Get("companies", cache.MaxAge, &out)
	if found && fresh && !force {
		return out, nil
	}
	got, err := s.client().Companies(ctx)
	if err != nil {
		if found {
			return out, nil
		}
		return nil, err
	}
	_ = s.Cache.Put("companies", got)
	return got, nil
}

// CompanyProblems returns a company's list for a period (Premium only).
func (s *Service) CompanyProblems(ctx context.Context, company, period string, force bool) ([]leetcode.Problem, error) {
	key := s.cacheKey("company_" + company + "_" + period)
	var out []leetcode.Problem
	found, fresh, _ := s.Cache.Get(key, cache.MaxAge, &out)
	if found && fresh && !force && len(out) > 0 {
		return out, nil
	}
	got, err := s.client().CompanyProblems(ctx, company, period)
	if err != nil {
		if found {
			return out, nil
		}
		return nil, err
	}
	if len(got) > 0 {
		_ = s.Cache.Put(key, got)
	}
	return got, nil
}

// Run runs code on the sample (or custom) input.
func (s *Service) Run(ctx context.Context, q *leetcode.Question, lang, code, input string) (leetcode.Verdict, error) {
	var v leetcode.Verdict
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		var err error
		v, err = c.Run(ctx, q, lang, code, input)
		return err
	})
	return v, err
}

// Submit sends code to the judge.
func (s *Service) Submit(ctx context.Context, q *leetcode.Question, lang, code string) (leetcode.Verdict, error) {
	var v leetcode.Verdict
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		var err error
		v, err = c.Submit(ctx, q, lang, code)
		return err
	})
	if err == nil && v.Accepted {
		s.markSolved(q.Slug)
		s.RecordAccepted(s.Now())
	}
	return v, err
}

// AcceptedDays is the local dates with an Accepted submission leet has
// seen, and the date it began keeping them.
func (s *Service) AcceptedDays() (map[string]bool, string) { return s.State.AcceptedDays() }

// RecordAccepted remembers the days of Accepted submissions.
func (s *Service) RecordAccepted(at ...time.Time) {
	var days []string
	for _, t := range at {
		days = append(days, t.Local().Format(time.DateOnly))
	}
	_ = s.State.RecordAccepted(s.Now().Format(time.DateOnly), days...)
}

// TreeShown is the last date whose advent tree animation has played.
func (s *Service) TreeShown() string { return s.State.TreeShownOn() }

// SetTreeShown remembers that date's animation has played.
func (s *Service) SetTreeShown(date string) { _ = s.State.SetTreeShown(date) }

// PresentsOpened is the year whose Christmas presents have opened.
func (s *Service) PresentsOpened() int { return s.State.PresentsOpenedIn() }

// SetPresentsOpened remembers that year's presents have opened.
func (s *Service) SetPresentsOpened(year int) { _ = s.State.SetPresentsOpened(year) }

// Lang is the language remembered for slug, or the default.
func (s *Service) Lang(slug string) string {
	if l := s.State.Get(slug).Lang; l != "" {
		return l
	}
	return s.Config().DefaultLanguage
}

// SetLang remembers a language for slug.
func (s *Service) SetLang(slug, lang string) {
	_ = s.State.Update(slug, func(p *state.Problem) { p.Lang = lang })
}

// CustomInput is the saved Run input for slug ("" means the examples).
func (s *Service) CustomInput(slug string) string { return s.State.Get(slug).Input }

// SetCustomInput saves Run input for slug ("" goes back to the examples).
func (s *Service) SetCustomInput(slug, input string) {
	_ = s.State.Update(slug, func(p *state.Problem) { p.Input = input })
}

// TagFilter is the tag filter remembered for a list.
func (s *Service) TagFilter(list string) []string { return s.State.Tags(list) }

// SetTagFilter remembers a list's tag filter.
func (s *Service) SetTagFilter(list string, tags []string) { _ = s.State.SetTags(list, tags) }

// Images fetches statement images into ~/.config/leet/cache/img.
func (s *Service) Images(ctx context.Context, refs []images.Ref) []*images.Image {
	s.mu.Lock()
	if s.imgs == nil {
		s.imgs = images.NewStore(filepath.Join(s.Paths.CacheDir, "img"))
	}
	st := s.imgs
	s.mu.Unlock()
	return st.Load(ctx, refs)
}

// OpenFile runs `open path` (the server is on the same Mac as the person).
func (s *Service) OpenFile(path string) error {
	if s.Open != nil {
		return s.Open(path)
	}
	return exec.Command("/usr/bin/open", path).Run()
}

// Settings reads the keys config.Settable names from config.toml.
func (s *Service) Settings() map[string]string {
	c := s.Config()
	or := func(v, def string) string {
		if strings.TrimSpace(v) == "" {
			return def
		}
		return v
	}
	return map[string]string{
		"theme":            or(c.Theme, "leet"),
		"background":       or(c.Background, "auto"),
		"snow":             or(c.Snow, "auto"),
		"snow_sweep":       or(c.SnowSweep, "off"),
		"mouse":            or(c.Mouse, "off"),
		"panel_backdrop":   or(c.PanelBackdrop, "solid"),
		"animations":       or(c.Animations, "on"),
		"advent":           or(c.Advent, "auto"),
		"images":           or(c.Images, "auto"),
		"default_language": c.DefaultLanguage,
		"editor":           c.Editor,
		"sync_interval":    or(c.SyncInterval, "2m"),
		"ask_provider":     or(c.AskProvider, "claude"),
	}
}

// SetSetting writes one setting to config.toml.
func (s *Service) SetSetting(key, value string) error { return config.SetSetting(s.Paths, key, value) }

// ThemeSetting reads theme and background from config.toml.
func (s *Service) ThemeSetting() (string, string) {
	c := s.Config()
	return c.Theme, c.Background
}

// Effects reads snow, animations and advent from config.toml.
// SetSnow writes snow = value to config.toml, leaving every other line as
// it is.
func (s *Service) SetSnow(value string) error {
	return config.SetValues(s.Paths, []string{"snow"}, map[string]string{"snow": value})
}

// SnowSweep reports whether the mouse may sweep snow (snow_sweep = "on").
func (s *Service) SnowSweep() bool { return s.Config().SnowSweep == "on" }

// Mouse reports whether leet may take the mouse (mouse = "on").
func (s *Service) Mouse() bool { return s.Config().Mouse == "on" }

func (s *Service) PanelFrosted() bool { return s.Config().PanelBackdrop == "frosted" }

func (s *Service) Effects() (string, string, string) {
	c := s.Config()
	return c.Snow, c.Animations, c.Advent
}

// SetTheme writes theme and background to config.toml.
func (s *Service) SetTheme(theme, background string) error {
	return config.SetValues(s.Paths, []string{"theme", "background"}, map[string]string{"theme": theme, "background": background})
}

// SolutionPath is ~/leet/solutions/<slug>.<ext>.
func (s *Service) SolutionPath(slug, lang string) string {
	return filepath.Join(s.Paths.SolutionsDir, slug+"."+leetcode.LangBySlug(lang).Ext)
}

// EnsureSolution writes the starter code if the file does not exist yet.
func (s *Service) EnsureSolution(q *leetcode.Question, lang string) (string, bool, error) {
	path := s.SolutionPath(q.Slug, lang)
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	}
	snip, ok := q.Snippet(lang)
	if !ok {
		return "", false, fmt.Errorf("LeetCode has no %s starter code for this problem", leetcode.LangBySlug(lang).Name)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", false, err
	}
	l := leetcode.LangBySlug(lang)
	header := fmt.Sprintf("%s %s. %s\n%s %s\n\n", l.Comment, q.FrontendID, q.Title, l.Comment, q.URL())
	if err := os.WriteFile(path, []byte(header+snip.Code+"\n"), 0o644); err != nil {
		return "", false, err
	}
	return path, true, nil
}

// ReadSolution returns the solution file's contents.
func (s *Service) ReadSolution(slug, lang string) (string, error) {
	b, err := os.ReadFile(s.SolutionPath(slug, lang))
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("no solution yet: press e to write one")
	}
	return string(b), err
}

// LeetEditor is Editor's answer for leet's own editor.
const LeetEditor = "leet"

// Editor is what e and E edit in: leet's own editor ("leet") unless
// config.toml's editor names a command. "$EDITOR" means the SSH client's
// $EDITOR (if it sends it), then the server's, then vim.
func (s *Service) Editor(sessionEnv []string) string {
	e := strings.TrimSpace(s.Config().Editor)
	switch e {
	case "", LeetEditor:
		return LeetEditor
	case "$EDITOR":
	default:
		return e
	}
	for _, kv := range sessionEnv {
		if v, ok := strings.CutPrefix(kv, "EDITOR="); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if e := strings.TrimSpace(os.Getenv("EDITOR")); e != "" {
		return e
	}
	return "vim"
}

// DisplayPath shortens the home folder to ~.
func (s *Service) DisplayPath(path string) string {
	if rel, err := filepath.Rel(s.Paths.Home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + rel
	}
	return path
}

// Playlist is the filtered list the last problem was opened from.
func (s *Service) Playlist() *state.Playlist { return s.State.Playlist() }

// SetPlaylist remembers it (state.json).
func (s *Service) SetPlaylist(p *state.Playlist) { _ = s.State.SetPlaylist(p) }

// Visualize runs the tracer here, sandboxed, with the default limits.
func (s *Service) Visualize(ctx context.Context, j viz.Job) (*viz.Trace, error) {
	return viz.Run(ctx, j, 0)
}
