package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rohitnikamm/leet/internal/viz"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/ask"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/neetcode"
	"github.com/rohitnikamm/leet/internal/review"
	"github.com/rohitnikamm/leet/internal/state"
)

var now = time.Date(2026, 12, 23, 20, 15, 0, 0, time.Local)

// fakeBackend serves fixtures; nothing touches the network.
type fakeBackend struct {
	// starred lists
	stars      []app.StarList
	starSets   []string // SetStar calls: "list slug on"
	starsErr   error    // RefreshStars and NewStarList fail with it
	refreshes  int
	newListErr error
	moreLists  int // MoreStarLists
	// offline
	local        []string // RunLocal calls: slug:input
	localV       *leetcode.Verdict
	localErr     error
	queue        []app.Queued
	qResults     []app.QueueResult
	kicks        int
	saveRep      app.OfflineReport
	offSaveErr   error
	saveCalls    int
	offInfo      app.OfflineReport
	netErr       error // Run, Submit and Sync fail with it (no network)
	netSubmits   int
	askProviders []app.AskProvider
	askSigned    [2]bool // known, ok
	asked        []string
	askCtx       ask.Context
	askHist      []ask.Turn
	askReply     []string
	askModel     string
	askErr       error
	askBlock     chan struct{} // Ask waits on it (a long answer)
	askSaved     map[string][]ask.Turn
	newSet       map[string]time.Time
	news         app.NewReport // TakeNews' report
	newsShown    bool
	checkRep     app.NewReport // CheckNew's
	checks       int
	cs           []leetcode.Post   // community solutions
	csBody       map[string]string // their content by topic id
	csErr        error
	csPer        int
	csCalls      []string
	disc         []leetcode.Comment
	discErr      error
	discCalls    []string
	replies      map[int][]leetcode.Comment
	visualize    func(viz.Job) (*viz.Trace, error)
	settings     map[string]string // Settings over the defaults below
	saves        []string          // SetSetting calls, "key=value"
	saveErr      error
	info         app.SignInInfo
	signIn       func() (app.SignInResult, error)
	mouse        bool               // mouse = "on"
	nc           *neetcode.Solution // NeetCodeSolution's answer
	ncErr        error
	ncHints      []neetcode.Hint
	ncCalls      int
	video        string // VideoTitle's answer
	mpv          bool
	videos       []string // OpenVideo calls, "id" or "mpv:id"
	replaced     []string // ReplaceSolution calls, "lang:code"
	frosted      bool
	signedIn     bool
	premium      bool
	dir          string
	q            *leetcode.Question
	run, sub     leetcode.Verdict
	langs        map[string]string
	inputs       map[string]string
	company      []leetcode.Problem

	tags           map[string][]string
	imgs           []*images.Image // what Images returns
	opened         []string        // OpenFile calls
	editor         string          // the editor command; "" is true(1)
	theme, bg      string
	snow           string // "" is off
	sweep          bool   // snow_sweep = "on"
	snowSaved      []string
	anim           string // "" is on
	accepted       map[string]bool
	acceptedSince  string
	treeShown      string
	presentsOpened int
	syncs          int
	syncStatuses   map[string]string
	lastSub        map[string]string // slug.lang → code
	advent         string
	themeSaves     int
	source         string // SignInSource: "Chrome", or "" for hand-pasted cookies
	refreshOn      bool   // Run reports a sign-in refresh
	mu             sync.Mutex
	event          app.SignInEvent
	deck           *review.Deck
	attempts       map[string][]app.Attempt
	statsErr       error // SubmissionStats fails with it
	playlist       *state.Playlist
}

func loadQuestion(t *testing.T, slug string) *leetcode.Question {
	t.Helper()
	b, err := os.ReadFile("../leetcode/testdata/question_" + slug + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Data struct {
			Question *leetcode.Question `json:"question"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d.Data.Question
}

func loadVerdict(t *testing.T, name string, kind leetcode.Kind, input string, cases int) leetcode.Verdict {
	t.Helper()
	b, err := os.ReadFile("../leetcode/testdata/check/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var r leetcode.CheckResponse
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return leetcode.ParseVerdict(kind, r, input, cases)
}

func newFake(t *testing.T, signedIn bool) *fakeBackend {
	q := loadQuestion(t, "3sum")
	return &fakeBackend{
		signedIn: signedIn,
		dir:      t.TempDir(),
		q:        q,
		run:      loadVerdict(t, "run_wrong.json", leetcode.KindRun, q.TestInput(), 3),
		sub:      loadVerdict(t, "submit_accepted.json", leetcode.KindSubmit, "", 0),
		langs:    map[string]string{},
		inputs:   map[string]string{},
		source:   "Chrome",
		tags:     map[string][]string{},
	}
}

func (f *fakeBackend) Images(_ context.Context, refs []images.Ref) []*images.Image {
	out := make([]*images.Image, len(refs))
	for i := range refs {
		if i < len(f.imgs) {
			im := *f.imgs[i]
			im.Ref = refs[i]
			out[i] = &im
		}
	}
	return out
}
func (f *fakeBackend) OpenFile(p string) error { f.opened = append(f.opened, p); return nil }

func (f *fakeBackend) TagFilter(list string) []string { return f.tags[list] }
func (f *fakeBackend) ThemeSetting() (string, string) { return f.theme, f.bg }
func (f *fakeBackend) Sync(context.Context) (app.SyncResult, error) {
	f.syncs++
	if f.netErr != nil {
		return app.SyncResult{}, f.netErr
	}
	return app.SyncResult{Statuses: f.syncStatuses}, nil
}
func (f *fakeBackend) LastSubmission(_ context.Context, slug, lang string) (string, bool, error) {
	code, ok := f.lastSub[slug+"."+lang]
	return code, ok, nil
}
func (f *fakeBackend) PrefillSolution(q *leetcode.Question, lang, code string) (string, bool, error) {
	path := f.SolutionPath(q.Slug, lang)
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	return path, true, os.WriteFile(path, []byte(code), 0o644)
}
func (f *fakeBackend) AcceptedDays() (map[string]bool, string) { return f.accepted, f.acceptedSince }
func (f *fakeBackend) TreeShown() string                       { return f.treeShown }
func (f *fakeBackend) SetTreeShown(d string)                   { f.treeShown = d }
func (f *fakeBackend) PresentsOpened() int                     { return f.presentsOpened }
func (f *fakeBackend) SetPresentsOpened(y int)                 { f.presentsOpened = y }
func (f *fakeBackend) Settings() map[string]string {
	or := func(v, def string) string {
		if v == "" {
			return def
		}
		return v
	}
	sweep, backdrop := "off", "solid"
	if f.sweep {
		sweep = "on"
	}
	if f.frosted {
		backdrop = "frosted"
	}
	mouse := "off"
	if f.mouse {
		mouse = "on"
	}
	s := map[string]string{"theme": or(f.theme, "leet"), "background": or(f.bg, "auto"), "snow": or(f.snow, "off"), "mouse": mouse,
		"snow_sweep": sweep, "panel_backdrop": backdrop, "animations": or(f.anim, "on"), "advent": or(f.advent, "off"),
		"images": "auto", "default_language": "python3", "editor": "", "sync_interval": "2m", "ask_provider": "claude"}
	for k, v := range f.settings {
		s[k] = v
	}
	return s
}
func (f *fakeBackend) SetSetting(k, v string) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saves = append(f.saves, k+"="+v)
	if f.settings == nil {
		f.settings = map[string]string{}
	}
	f.settings[k] = v
	return nil
}
func (f *fakeBackend) SignInInfo() app.SignInInfo        { return f.info }
func (f *fakeBackend) NewProblems() map[string]time.Time { return f.newSet }
func (f *fakeBackend) RunLocal(_ context.Context, q *leetcode.Question, lang, code, input string) (leetcode.Verdict, error) {
	f.local = append(f.local, q.Slug+":"+input)
	if f.localV != nil {
		return *f.localV, f.localErr
	}
	return leetcode.Verdict{Kind: leetcode.KindRun, Local: true, StatusCode: leetcode.StatusAccepted, Status: "Accepted", Accepted: true, Lang: "Python 3",
		TotalCorrect: 1, TotalTestcases: 1, Cases: []leetcode.Case{{Input: "[-1,0,1,2,-1,-4]", Output: "[[-1,-1,2],[-1,0,1]]", Expected: "[[-1,-1,2],[-1,0,1]]", Pass: true}}}, f.localErr
}
func (f *fakeBackend) Enqueue(q *leetcode.Question, lang, code string) (app.Queued, error) {
	it := app.Queued{ID: fmt.Sprint(len(f.queue) + 1), Slug: q.Slug, Title: q.Title, Lang: lang, Code: code, At: now}
	f.queue = append(f.queue, it)
	return it, nil
}
func (f *fakeBackend) Queue() []app.Queued { return slices.Clone(f.queue) }
func (f *fakeBackend) CancelQueued(id string) error {
	for i, it := range f.queue {
		if it.ID == id {
			f.queue = append(f.queue[:i], f.queue[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("not queued")
}
func (f *fakeBackend) TakeQueueResults() []app.QueueResult {
	r := f.qResults
	f.qResults = nil
	return r
}
func (f *fakeBackend) KickQueue() { f.kicks++ }
func (f *fakeBackend) SaveOffline(_ context.Context, progress func(done, total int)) (app.OfflineReport, error) {
	f.saveCalls++
	if progress != nil {
		progress(1, 2)
		progress(2, 2)
	}
	if f.offSaveErr == nil {
		f.offInfo = f.saveRep
	}
	return f.saveRep, f.offSaveErr
}
func (f *fakeBackend) OfflineInfo() app.OfflineReport { return f.offInfo }
func (f *fakeBackend) AskProviders() []app.AskProvider {
	if f.askProviders != nil {
		return f.askProviders
	}
	return []app.AskProvider{{Provider: ask.Providers[0], Installed: true}, {Provider: ask.Providers[1], Installed: false}}
}
func (f *fakeBackend) AskSignedIn(_ context.Context, id string) (bool, bool) {
	return f.askSigned[0], f.askSigned[1]
}
func (f *fakeBackend) Ask(ctx context.Context, provider string, c ask.Context, history []ask.Turn, q string, emit func(ask.Event)) error {
	f.asked = append(f.asked, provider+": "+q)
	f.askCtx = c
	f.askHist = history
	if f.askBlock != nil {
		<-f.askBlock
		return ctx.Err()
	}
	if f.askModel != "" {
		emit(ask.Event{Model: f.askModel})
	}
	for _, part := range f.askReply {
		emit(ask.Event{Text: part})
	}
	return f.askErr
}
func (f *fakeBackend) AskHistory(slug string) []ask.Turn { return f.askSaved[slug] }
func (f *fakeBackend) AskSave(slug string, t []ask.Turn) error {
	if f.askSaved == nil {
		f.askSaved = map[string][]ask.Turn{}
	}
	f.askSaved[slug] = slices.Clone(t)
	return nil
}
func (f *fakeBackend) AskClear(slug string) error { delete(f.askSaved, slug); return nil }
func (f *fakeBackend) TakeNews() (app.NewReport, bool) {
	r, ok := f.news, !f.news.Empty() && !f.newsShown
	f.newsShown = true
	return r, ok
}
func (f *fakeBackend) CheckNew(context.Context, bool) (app.NewReport, error) {
	f.checks++
	return f.checkRep, nil
}
func (f *fakeBackend) CommunitySolutions(_ context.Context, slug, order, query, lang string, skip int, force bool) (leetcode.SolutionsPage, error) {
	f.csCalls = append(f.csCalls, fmt.Sprintf("%s|%s|%s|%d", order, query, lang, skip))
	if f.csErr != nil {
		return leetcode.SolutionsPage{}, f.csErr
	}
	var posts []leetcode.Post
	for _, x := range f.cs {
		if query != "" && !strings.Contains(strings.ToLower(x.Title), strings.ToLower(query)) {
			continue
		}
		if lang != "" && !slices.Contains(x.Tags, lang) {
			continue
		}
		posts = append(posts, x)
	}
	if order == leetcode.MostRecent {
		slices.SortFunc(posts, func(a, b leetcode.Post) int { return b.Created.Compare(a.Created) })
	}
	page := leetcode.SolutionsPage{Total: len(posts)}
	if skip < len(posts) {
		posts = posts[skip:]
	} else {
		posts = nil
	}
	per := f.csPer
	if per == 0 {
		per = 15
	}
	if len(posts) > per {
		posts, page.More = posts[:per], true
	}
	page.Posts = posts
	return page, nil
}
func (f *fakeBackend) CommunitySolution(_ context.Context, id string) (leetcode.Post, string, error) {
	for _, x := range f.cs {
		if x.TopicID == id {
			return x, f.csBody[id], f.csErr
		}
	}
	return leetcode.Post{}, "", fmt.Errorf("no such post")
}
func (f *fakeBackend) Discussion(_ context.Context, slug, order string, pageNo int, force bool) (leetcode.Discussion, error) {
	f.discCalls = append(f.discCalls, fmt.Sprintf("%s|%d", order, pageNo))
	if f.discErr != nil {
		return leetcode.Discussion{}, f.discErr
	}
	cs := slices.Clone(f.disc)
	if order == leetcode.CommentsNewest {
		slices.SortFunc(cs, func(a, b leetcode.Comment) int { return b.Created.Compare(a.Created) })
	}
	d := leetcode.Discussion{TopicID: 1, Total: len(cs)}
	from := (pageNo - 1) * 20
	if from < len(cs) {
		d.Comments = cs[from:min(from+20, len(cs))]
	}
	return d, nil
}
func (f *fakeBackend) Replies(_ context.Context, id int) ([]leetcode.Comment, error) {
	return f.replies[id], nil
}
func (f *fakeBackend) NeetCodeSolution(_ context.Context, slug, lang string, force bool) (*neetcode.Solution, error) {
	f.ncCalls++
	return f.nc, f.ncErr
}
func (f *fakeBackend) NeetCodeHints(context.Context, string) ([]neetcode.Hint, error) {
	return f.ncHints, f.ncErr
}
func (f *fakeBackend) VideoTitle(context.Context, string) string { return f.video }
func (f *fakeBackend) HasMPV() bool                              { return f.mpv }
func (f *fakeBackend) OpenVideo(id string, mpv bool) error {
	if mpv {
		id = "mpv:" + id
	}
	f.videos = append(f.videos, id)
	return nil
}
func (f *fakeBackend) ReplaceSolution(q *leetcode.Question, lang, code, from string) (string, int, error) {
	f.replaced = append(f.replaced, lang+":"+code)
	path := f.SolutionPath(q.Slug, lang)
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		return "", 0, err
	}
	return path, 2, nil
}
func (f *fakeBackend) SignIn(context.Context, string) (app.SignInResult, error) {
	if f.signIn == nil {
		return app.SignInResult{}, errors.New("no browser here")
	}
	return f.signIn()
}
func (f *fakeBackend) SnowSweep() bool    { return f.sweep }
func (f *fakeBackend) Mouse() bool        { return f.mouse }
func (f *fakeBackend) PanelFrosted() bool { return f.frosted }
func (f *fakeBackend) SetSnow(v string) error {
	f.snow = v
	f.snowSaved = append(f.snowSaved, v)
	return nil
}
func (f *fakeBackend) Effects() (string, string, string) {
	anim := f.anim
	if anim == "" {
		anim = "on"
	}
	if f.snow == "" {
		return "off", anim, "off" // goldens: no snow or tree unless a test asks
	}
	return f.snow, anim, f.advent
}
func (f *fakeBackend) SetTheme(t, bg string) error {
	f.theme, f.bg = t, bg
	f.themeSaves++
	return nil
}
func (f *fakeBackend) SetTagFilter(list string, tags []string) {
	if len(tags) == 0 {
		delete(f.tags, list)
		return
	}
	f.tags[list] = tags
}

func (f *fakeBackend) SignedIn() bool { return f.signedIn }
func (f *fakeBackend) Visualize(_ context.Context, j viz.Job) (*viz.Trace, error) {
	if f.visualize != nil {
		return f.visualize(j)
	}
	return nil, fmt.Errorf("no trace fixture")
}
func (f *fakeBackend) Problems(context.Context, bool, func(int, int)) ([]leetcode.Problem, error) {
	return fixtureProblems(), nil
}
func (f *fakeBackend) Question(_ context.Context, slug string, _ bool) (*leetcode.Question, error) {
	if slug == "3sum" {
		return f.q, nil
	}
	return nil, fmt.Errorf("no fixture for %s", slug)
}
func (f *fakeBackend) Profile(context.Context, bool) (*app.Profile, error) {
	return fixtureProfile(f), nil
}
func (f *fakeBackend) Companies(context.Context, bool) ([]leetcode.Company, error) {
	return []leetcode.Company{{Name: "Amazon", Slug: "amazon", QuestionCount: 2021}, {Name: "Google", Slug: "google", QuestionCount: 2281},
		{Name: "Meta", Slug: "facebook", QuestionCount: 1371}, {Name: "Bloomberg", Slug: "bloomberg", QuestionCount: 1206}}, nil
}
func (f *fakeBackend) CompanyProblems(context.Context, string, string, bool) ([]leetcode.Problem, error) {
	return f.company, nil
}
func (f *fakeBackend) signInErr() error {
	if f.source == "" {
		return leetcode.ErrSignedOut
	}
	return &app.SignInError{Message: "Sign in to leetcode.com in " + f.source + ", then press r again.", Hint: app.ManualHint}
}
func (f *fakeBackend) Run(context.Context, *leetcode.Question, string, string, string) (leetcode.Verdict, error) {
	time.Sleep(30 * time.Millisecond)
	if f.netErr != nil {
		return leetcode.Verdict{}, f.netErr
	}
	if !f.signedIn {
		return leetcode.Verdict{}, f.signInErr()
	}
	if f.refreshOn {
		f.mu.Lock()
		f.event = app.SignInEvent{At: now.Add(time.Second), Message: "Refreshed sign-in from Chrome"}
		f.mu.Unlock()
	}
	return f.run, nil
}
func (f *fakeBackend) Submit(context.Context, *leetcode.Question, string, string) (leetcode.Verdict, error) {
	time.Sleep(30 * time.Millisecond)
	if f.netErr != nil {
		f.netSubmits++
		return leetcode.Verdict{}, f.netErr
	}
	if !f.signedIn {
		return leetcode.Verdict{}, f.signInErr()
	}
	return f.sub, nil
}
func (f *fakeBackend) SignInSource() string { return f.source }
func (f *fakeBackend) SignInStatus() app.SignInEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.event
}
func (f *fakeBackend) Lang(slug string) string {
	if l := f.langs[slug]; l != "" {
		return l
	}
	return "python3"
}
func (f *fakeBackend) SetLang(slug, lang string)         { f.langs[slug] = lang }
func (f *fakeBackend) CustomInput(slug string) string    { return f.inputs[slug] }
func (f *fakeBackend) SetCustomInput(slug, input string) { f.inputs[slug] = input }
func (f *fakeBackend) SolutionPath(slug, lang string) string {
	return filepath.Join(f.dir, slug+"."+leetcode.LangBySlug(lang).Ext)
}
func (f *fakeBackend) EnsureSolution(q *leetcode.Question, lang string) (string, bool, error) {
	p := f.SolutionPath(q.Slug, lang)
	if _, err := os.Stat(p); err == nil {
		return p, false, nil
	}
	s, _ := q.Snippet(lang)
	return p, true, os.WriteFile(p, []byte(s.Code), 0o644)
}
func (f *fakeBackend) ReadSolution(slug, lang string) (string, error) {
	b, err := os.ReadFile(f.SolutionPath(slug, lang))
	if err != nil {
		return "", fmt.Errorf("no solution yet: press e to write one")
	}
	return string(b), nil
}
func (f *fakeBackend) Editor([]string) string {
	if f.editor != "" {
		return f.editor
	}
	return "true" // /usr/bin/true: an editor that exits at once
}
func (f *fakeBackend) DisplayPath(p string) string { return "~/leet/solutions/" + filepath.Base(p) }

func fixtureProblems() []leetcode.Problem {
	var ps []leetcode.Problem
	id := 1
	solved := map[string]string{"two-sum": "ac", "valid-palindrome": "ac", "3sum": "notac", "contains-duplicate": "ac",
		"valid-anagram": "ac", "best-time-to-buy-and-sell-stock": "ac", "container-with-most-water": "ac"}
	diffs := []string{"Easy", "Medium", "Hard"}
	seen := map[string]bool{}
	for _, l := range lists.All() {
		for _, g := range l.Groups {
			for _, s := range g.Slugs {
				if seen[s] {
					continue
				}
				seen[s] = true
				p := leetcode.Problem{FrontendID: fmt.Sprint(id), Slug: s, Title: titleFromSlug(s), Difficulty: diffs[id%3], Status: solved[s], AcRate: 40 + float64(id%50)}
				p.Tags = []string{fixtureTags[id%len(fixtureTags)]}
				if id%2 == 0 {
					p.Tags = append(p.Tags, fixtureTags[(id/2+3)%len(fixtureTags)])
				}
				if s == "3sum" {
					p.FrontendID, p.Title, p.Difficulty = "15", "3Sum", "Medium"
					p.Tags = []string{"Array", "Two Pointers", "Sorting"}
				}
				ps = append(ps, p)
				id++
			}
		}
	}
	return ps
}

var fixtureTags = []string{"Array", "Hash Table", "String", "Two Pointers", "Dynamic Programming",
	"Depth-First Search", "Tree", "Binary Search", "Linked List", "Breadth-First Search", "Sorting"}

func fixtureProfile(f *fakeBackend) *app.Profile {
	if !f.signedIn {
		return &app.Profile{}
	}
	return &app.Profile{SignedIn: true, Username: "rohit", Premium: f.premium, Progress: &leetcode.Progress{
		Username: "rohit",
		Solved:   map[string]int{"All": 214, "Easy": 92, "Medium": 104, "Hard": 18},
		Totals:   map[string]int{"All": 4152, "Easy": 982, "Medium": 2166, "Hard": 1004},
		Streak:   12, TotalActiveDays: 140,
		Calendar: fixtureCalendar(),
		Recent: []leetcode.RecentAC{
			{Title: "Container With Most Water", Slug: "container-with-most-water", At: now.Add(-2 * time.Hour)},
			{Title: "Valid Palindrome", Slug: "valid-palindrome", At: now.Add(-26 * time.Hour)},
			{Title: "Two Sum", Slug: "two-sum", At: now.Add(-3 * 24 * time.Hour)},
			{Title: "Best Time to Buy and Sell Stock", Slug: "best-time-to-buy-and-sell-stock", At: now.Add(-9 * 24 * time.Hour)},
		},
	}}
}

func testRenderer() *lipgloss.Renderer {
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(termenv.Ascii)
	r.SetHasDarkBackground(true)
	return r
}

func newTestModel(b *fakeBackend) *Model {
	m := New(Options{Backend: b, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(b))
	return m
}

type step struct {
	keys string // sent one rune at a time; "\r" enter, "\x1b" esc
	wait string // wait until the output contains this
}

func send(tm *teatest.TestModel, keys string) {
	for _, r := range keys {
		switch r {
		case '\r':
			tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
		case '\x1b':
			tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
		case '\t':
			tm.Send(tea.KeyMsg{Type: tea.KeyTab})
		default:
			tm.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
}

// screen drives a model at w×h and returns its final View.
func screen(t *testing.T, m *Model, w, h int, steps ...step) string {
	t.Helper()
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(w, h))
	for _, s := range steps {
		send(tm, s.keys)
		if s.wait != "" {
			want := []byte(s.wait)
			teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, want) },
				teatest.WithDuration(5*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
		}
	}
	time.Sleep(50 * time.Millisecond)
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	fm := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*Model)
	return fm.View()
}

var sizes = []struct{ w, h int }{{80, 24}, {120, 40}}

func goldenScreens(t *testing.T, name string, mk func(t *testing.T) *Model, steps ...step) {
	for _, sz := range sizes {
		t.Run(fmt.Sprintf("%s_%dx%d", name, sz.w, sz.h), func(t *testing.T) {
			// Goldens hold the text layout; colours are checked by eye.
			out := ansi.Strip(screen(t, mk(t), sz.w, sz.h, steps...))
			for i, l := range strings.Split(out, "\n") {
				if lipgloss.Width(l) > sz.w {
					t.Errorf("line %d is %d wide (> %d): %q", i, lipgloss.Width(l), sz.w, l)
				}
			}
			if n := strings.Count(out, "\n") + 1; n != sz.h {
				t.Errorf("view has %d lines, want %d", n, sz.h)
			}
			golden.RequireEqual(t, []byte(out))
		})
	}
}

func signedIn(t *testing.T) *Model  { return newTestModel(newFake(t, true)) }
func signedOut(t *testing.T) *Model { return newTestModel(newFake(t, false)) }
func signedOutManual(t *testing.T) *Model {
	f := newFake(t, false)
	f.source = ""
	return newTestModel(f)
}

func TestHome(t *testing.T) {
	goldenScreens(t, "signed_in", signedIn, step{wait: "Recently solved"})
	goldenScreens(t, "signed_out", signedOut, step{wait: "Not signed in"})
	goldenScreens(t, "signed_out_manual", signedOutManual, step{wait: "Not signed in"})
}

func TestNeetCodeTwoPointers(t *testing.T) {
	goldenScreens(t, "two_pointers", signedIn, step{keys: "3", wait: "Arrays & Hashing"}, step{keys: "j\r", wait: "Trapping"})
}

func TestBlind75(t *testing.T) {
	goldenScreens(t, "blind75", signedIn, step{keys: "4", wait: "Dynamic Programming"})
}

func TestProblemView(t *testing.T) {
	goldenScreens(t, "3sum", signedIn, step{keys: "3j\rjj\r", wait: "triplets"})
}

func TestSubmitAccepted(t *testing.T) {
	goldenScreens(t, "submit_accepted", signedIn,
		step{keys: "3j\rjj\r", wait: "triplets"},
		step{keys: "E", wait: "Saved"},
		step{keys: "s", wait: "beats"})
}

func TestRunWrongAnswer(t *testing.T) {
	goldenScreens(t, "run_wrong", signedIn,
		step{keys: "3j\rjj\r", wait: "triplets"},
		step{keys: "E", wait: "Saved"},
		step{keys: "r", wait: "Expected"})
}

func TestRunSignedOut(t *testing.T) {
	// Chrome as cookie source: the backend tried Chrome and found no sign-in.
	goldenScreens(t, "run_signed_out", signedOut,
		step{keys: "3j\rjj\r", wait: "triplets"},
		step{keys: "E", wait: "Saved"},
		step{keys: "r", wait: "ssh leet signin"})
	// Hand-pasted cookies: the card shows before anything is sent.
	goldenScreens(t, "run_signed_out_manual", signedOutManual, step{keys: "3j\rjj\r", wait: "triplets"}, step{keys: "r", wait: "Not signed in"})
}

func TestSignInRefreshNotice(t *testing.T) {
	f := newFake(t, true)
	f.refreshOn = true
	out := ansi.Strip(screen(t, newTestModel(f), 100, 30,
		step{keys: "3j\rjj\r", wait: "triplets"},
		step{keys: "E", wait: "Saved"},
		step{keys: "r", wait: "Refreshed sign-in from Chrome"}))
	if !strings.Contains(out, "Refreshed sign-in from Chrome") {
		t.Errorf("no refresh notice in the status line:\n%s", out)
	}
}

func TestSubmitWrongAnswerCard(t *testing.T) {
	mk := func(t *testing.T) *Model {
		f := newFake(t, true)
		f.sub = loadVerdict(t, "submit_wrong.json", leetcode.KindSubmit, "", 0)
		return newTestModel(f)
	}
	goldenScreens(t, "submit_wrong", mk, step{keys: "3j\rjj\r", wait: "triplets"}, step{keys: "E", wait: "Saved"}, step{keys: "s", wait: "Expected"})
}

func TestCompileErrorCard(t *testing.T) {
	mk := func(t *testing.T) *Model {
		f := newFake(t, true)
		f.sub = loadVerdict(t, "submit_compile_error.json", leetcode.KindSubmit, "", 0)
		return newTestModel(f)
	}
	goldenScreens(t, "compile_error", mk, step{keys: "3j\rjj\r", wait: "triplets"}, step{keys: "E", wait: "Saved"}, step{keys: "s", wait: "Compile Error"})
}

func TestAllTab(t *testing.T) {
	goldenScreens(t, "all", signedIn, step{keys: "7", wait: "All problems"}, step{keys: "Df", wait: "Solved"})
	goldenScreens(t, "all_search", signedIn, step{keys: "7/two", wait: "two▏   7 found"})
}

func TestCompaniesNeedPremium(t *testing.T) {
	goldenScreens(t, "companies", signedIn, step{keys: "6", wait: "Bloomberg"}, step{keys: "\r", wait: "Premium"})
}

func TestCompaniesPremium(t *testing.T) {
	mk := func(t *testing.T) *Model {
		f := newFake(t, true)
		f.premium = true
		f.company = []leetcode.Problem{
			{FrontendID: "1", Slug: "two-sum", Title: "Two Sum", Difficulty: "Easy", Frequency: 100, AcRate: 58},
			{FrontendID: "146", Slug: "lru-cache", Title: "LRU Cache", Difficulty: "Medium", Frequency: 81.2, AcRate: 45},
			{FrontendID: "200", Slug: "number-of-islands", Title: "Number of Islands", Difficulty: "Medium", Frequency: 77.9, AcRate: 62},
		}
		return newTestModel(f)
	}
	goldenScreens(t, "companies_premium", mk, step{keys: "6", wait: "Bloomberg"}, step{keys: "\r", wait: "LRU Cache"})
}

func TestHelp(t *testing.T) {
	goldenScreens(t, "help_problem", signedIn, step{keys: "3j\rjj\r", wait: "triplets"}, step{keys: "?", wait: "any key"})
}

func TestLanguagePicker(t *testing.T) {
	f := newFake(t, true)
	m := newTestModel(f)
	out := screen(t, m, 80, 24, step{keys: "3j\rjj\r", wait: "triplets"}, step{keys: "l", wait: "Language"}, step{keys: "k\r", wait: "Language: Java"})
	if f.langs["3sum"] != "java" {
		t.Errorf("language not saved: %v", f.langs)
	}
	if !strings.Contains(out, "3sum.java") {
		t.Errorf("status line should show the java file:\n%s", out)
	}
}

func TestCustomInput(t *testing.T) {
	f := newFake(t, true)
	m := newTestModel(f)
	screen(t, m, 80, 24, step{keys: "3j\rjj\r", wait: "triplets"}, step{keys: "i", wait: "Run input"}, step{keys: "\r[5]\x1b", wait: "custom input"})
	if !strings.HasSuffix(f.inputs["3sum"], "[5]") {
		t.Errorf("custom input = %q", f.inputs["3sum"])
	}
}

func TestTinyWindow(t *testing.T) {
	out := screen(t, signedIn(t), 40, 10)
	if !strings.Contains(out, "Make the window a little bigger") {
		t.Errorf("tiny window: %q", out)
	}
}

func TestMarkdown(t *testing.T) {
	q := loadQuestion(t, "3sum")
	md := ProblemMarkdown(q)
	for _, want := range []string{"**Example 1:**", "10^5", "Hints"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
	prem := ProblemMarkdown(loadQuestion(t, "meeting-rooms"))
	if !strings.Contains(prem, "Premium") {
		t.Errorf("premium note missing: %s", prem)
	}
}

func TestSubstringFilter(t *testing.T) {
	ranks := substringFilter("sum two", []string{"1 Two Sum", "2 Add Two Numbers", "167 Two Sum II", "15 3Sum"})
	if len(ranks) != 2 || ranks[0].Index != 0 || ranks[1].Index != 2 {
		t.Errorf("ranks = %+v", ranks)
	}
}

func TestTagSearch(t *testing.T) {
	targets := []string{
		"200 Number of Islands" + tagSep + "Array" + tagSep + "Depth-First Search" + tagSep + "Breadth-First Search",
		"1 Two Sum" + tagSep + "Array" + tagSep + "Hash Table",
		"206 Reverse Linked List" + tagSep + "Linked List" + tagSep + "Recursion",
		"70 Climbing Stairs" + tagSep + "Math" + tagSep + "Dynamic Programming",
		"338 Counting Bits" + tagSep + "Dynamic Programming" + tagSep + "Bit Manipulation",
		"307 Range Sum Query - Mutable" + tagSep + "Binary Indexed Tree",
		"98 Validate Binary Search Tree" + tagSep + "Binary Search Tree",
		"704 Binary Search" + tagSep + "Binary Search",
	}
	idx := func(term string) []int {
		var out []int
		for _, r := range substringFilter(term, targets) {
			out = append(out, r.Index)
		}
		sort.Ints(out)
		return out
	}
	for term, want := range map[string][]int{
		"#dfs":           {0},
		"#bfs":           {0},
		"#dp":            {3, 4},
		"#ll":            {2},
		"#bit":           {4},
		"#bst":           {6},
		"#hash":          {1},
		"#array sum":     {1},
		"#depth-first":   {0},
		"#binary search": {6, 7}, // the plain word "search" is matched in titles
		"array":          nil,    // plain words search titles, not tags
		"#":              {0, 1, 2, 3, 4, 5, 6, 7},
		"#dp #bit":       {4},
		"#nope":          nil,
	} {
		if got := idx(term); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%q -> %v, want %v", term, got, want)
		}
	}
}

func TestTagPickerAll(t *testing.T) {
	f := newFake(t, true)
	goldenScreens(t, "picker", func(t *testing.T) *Model { return newTestModel(f) }, step{keys: "7", wait: "All problems"}, step{keys: "t", wait: "Clear all tags"})
	var f2 *fakeBackend
	goldenScreens(t, "applied", func(t *testing.T) *Model { f2 = newFake(t, true); return newTestModel(f2) },
		step{keys: "7", wait: "All problems"},
		step{keys: "t", wait: "Clear all tags"},
		step{keys: "two", wait: "Two Pointers"},
		step{keys: " \r", wait: "t  Two Pointers"})
	if got := f2.tags["all"]; len(got) != 1 || got[0] != "Two Pointers" {
		t.Errorf("tag filter not remembered: %v", got)
	}
	// Every problem on screen has the tag, and the count says how many.
	m := newTestModel(f2)
	m.SetProblems(fixtureProblems())
	n := 0
	for _, p := range fixtureProblems() {
		if hasAllTags(p, []string{"Two Pointers"}) {
			n++
		}
	}
	if m.all.count != n || n == 0 {
		t.Errorf("All count = %d, want %d", m.all.count, n)
	}
}

func TestTagPickerKeys(t *testing.T) {
	f := newFake(t, true)
	m := newTestModel(f)
	m.w, m.h = 100, 30
	m.resize()
	m.tab = tabAll
	press := func(keys ...tea.KeyMsg) {
		for _, k := range keys {
			m.handleKey(k)
		}
	}
	r := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
	press(r("t"))
	if m.picker == nil {
		t.Fatal("t did not open the picker")
	}
	press(r("dfs"))
	if v := m.picker.visible(); len(v) != 1 || v[0].name != "Depth-First Search" {
		t.Fatalf("dfs narrowed to %v", v)
	}
	press(tea.KeyMsg{Type: tea.KeySpace}, tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyBackspace})
	press(r("array"), tea.KeyMsg{Type: tea.KeySpace}, tea.KeyMsg{Type: tea.KeyEsc})
	if m.picker != nil || len(m.all.tags) != 0 {
		t.Fatalf("esc should cancel: tags %v", m.all.tags)
	}
	press(r("t"), r("dfs"), tea.KeyMsg{Type: tea.KeySpace}, tea.KeyMsg{Type: tea.KeyCtrlU}, r("array"), tea.KeyMsg{Type: tea.KeySpace}, tea.KeyMsg{Type: tea.KeyEnter})
	if fmt.Sprint(m.all.tags) != "[Array Depth-First Search]" {
		t.Fatalf("tags = %v", m.all.tags)
	}
	for _, it := range m.all.plist.Items() {
		if p := it.(problemItem).p; !hasAllTags(p, m.all.tags) {
			t.Errorf("%s does not have both tags", p.Title)
		}
	}
	press(r("T"))
	if len(m.all.tags) != 0 || len(f.tags["all"]) != 0 {
		t.Error("T should clear the tags")
	}
	// The clear row: enter on it clears too.
	press(r("t"), tea.KeyMsg{Type: tea.KeySpace}, tea.KeyMsg{Type: tea.KeyUp}, tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.all.tags) != 0 {
		t.Errorf("clear row: %v", m.all.tags)
	}
	// Remembered tags come back in a new session.
	f.tags["all"] = []string{"Tree"}
	if m2 := newTestModel(f); fmt.Sprint(m2.all.tags) != "[Tree]" {
		t.Errorf("new session tags = %v", m2.all.tags)
	}
}

func TestCuratedTags(t *testing.T) {
	mk := func(t *testing.T) *Model {
		f := newFake(t, true)
		f.tags["neetcode150"] = []string{"Two Pointers"}
		return newTestModel(f)
	}
	goldenScreens(t, "neetcode_two_pointers_tag", mk, step{keys: "3", wait: "t  Two Pointers"}, step{keys: "j\r", wait: "3Sum"})
}

func TestGlobalSearch(t *testing.T) {
	mk := func(t *testing.T) *Model {
		f := newFake(t, true)
		f.tags["all"] = []string{"Tree"} // global search starts from every problem
		return newTestModel(f)
	}
	goldenScreens(t, "from_home", mk, step{keys: "/", wait: "found"}, step{keys: "#two", wait: "3Sum"})
	// ctrl+f works from a problem too.
	m := mk(t)
	out := ansi.Strip(screen(t, m, 80, 24, step{keys: "3j\rjj\r", wait: "triplets"}))
	_ = out
	m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlF})
	if m.prob != nil || m.tab != tabAll || !m.all.plist.SettingFilter() {
		t.Errorf("ctrl+f: prob %v tab %v filtering %v", m.prob != nil, m.tab, m.all.plist.SettingFilter())
	}
}

func fixtureCalendar() map[int64]int {
	cal := map[int64]int{}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for i := 0; i < 200; i++ {
		if n := (i*7 + i/3) % 13; n%4 != 0 {
			cal[today.AddDate(0, 0, -i).Unix()] = n
		}
	}
	return cal
}

// diagram is a small tree-like picture: white, a dark ring, two edges.
func diagram() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 240, 160))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	dark := color.RGBA{30, 30, 30, 255}
	for y := 0; y < 160; y++ {
		for x := 0; x < 240; x++ {
			d := math.Hypot(float64(x-120), float64(y-40))
			if d > 18 && d < 22 {
				img.SetRGBA(x, y, dark)
			}
		}
	}
	for i := 0; i < 80; i++ {
		img.SetRGBA(110-i, 58+i, dark)
		img.SetRGBA(130+i, 58+i, dark)
	}
	return img
}

// withImages gives the 3sum fixture n pictures in its statement.
func withImages(t *testing.T, f *fakeBackend, n int) {
	t.Helper()
	var tags string
	for i := 0; i < n; i++ {
		tags += fmt.Sprintf(`<p><img alt="Example tree %d" src="https://assets.leetcode.com/uploads/tree%d.png" style="width: 240px; height: 160px;" /></p>`, i+1, i)
		p := filepath.Join(f.dir, fmt.Sprintf("tree%d.png", i))
		var b bytes.Buffer
		if err := png.Encode(&b, diagram()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		f.imgs = append(f.imgs, &images.Image{Path: p, Img: diagram()})
	}
	q := *f.q
	at := strings.Index(q.Content, "</p>") + len("</p>")
	q.Content = q.Content[:at] + tags + q.Content[at:]
	f.q = &q
}

func TestProblemImageBlocks(t *testing.T) {
	mk := func(t *testing.T) *Model {
		f := newFake(t, true)
		withImages(t, f, 1)
		return newTestModel(f)
	}
	goldenScreens(t, "image_blocks", mk, step{keys: "3j\rjj\r", wait: "1 image"})
}

func TestOpenImages(t *testing.T) {
	f := newFake(t, true)
	withImages(t, f, 1)
	screen(t, newTestModel(f), 100, 30, step{keys: "3j\rjj\r", wait: "o to open"}, step{keys: "o", wait: "Preview"})
	if len(f.opened) != 1 || filepath.Base(f.opened[0]) != "tree0.png" {
		t.Errorf("opened %v", f.opened)
	}
	f2 := newFake(t, true)
	withImages(t, f2, 2)
	out := ansi.Strip(screen(t, newTestModel(f2), 100, 30,
		step{keys: "3j\rjj\r", wait: "2 images · o to open"},
		step{keys: "o", wait: "Example tree 2"},
		step{keys: "j\r", wait: "Opened"}))
	if len(f2.opened) != 1 || filepath.Base(f2.opened[0]) != "tree1.png" {
		t.Errorf("opened %v", f2.opened)
	}
	if !strings.Contains(out, "Opened Example tree 2 in Preview") {
		t.Errorf("no flash:\n%s", out)
	}
}

func imageModel(t *testing.T, proto images.Protocol, sent *syncBytes) *Model {
	f := newFake(t, true)
	withImages(t, f, 1)
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true,
		Images: proto, Send: sent.add, CellW: 8, CellH: 16})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	return m
}

type syncBytes struct {
	mu sync.Mutex
	b  []string
}

func (s *syncBytes) add(p []byte) { s.mu.Lock(); s.b = append(s.b, string(p)); s.mu.Unlock() }
func (s *syncBytes) all() string  { s.mu.Lock(); defer s.mu.Unlock(); return strings.Join(s.b, "") }

func TestKittyImages(t *testing.T) {
	sent := &syncBytes{}
	m := imageModel(t, images.Kitty, sent)
	out := screen(t, m, 100, 30, step{keys: "3j\rjj\r", wait: "o to open"})
	if !strings.Contains(out, "\U0010EEEE") {
		t.Error("no placeholder cells on screen")
	}
	if strings.Contains(out, "▀") {
		t.Error("kitty mode drew blocks")
	}
	tx := sent.all()
	id := fmt.Sprintf("a=T,U=1,f=100,q=2,i=%d,", kittyID("https://assets.leetcode.com/uploads/tree0.png"))
	if strings.Count(tx, id) != 1 {
		t.Errorf("image sent %d times", strings.Count(tx, id))
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if !strings.Contains(sent.all(), "a=d,d=I") {
		t.Error("closing the problem did not free the image")
	}
}

func TestITerm2Overlay(t *testing.T) {
	sent := &syncBytes{}
	m := imageModel(t, images.ITerm2, sent)
	out := screen(t, m, 100, 30, step{keys: "3j\rjj\r", wait: "o to open"})
	lines := strings.Split(out, "\n")
	if len(lines) != 30 {
		t.Fatalf("%d lines", len(lines))
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, "\x1b]1337;File=inline=1;") || !strings.Contains(last, "\x1b7\x1b[") || !strings.HasSuffix(last, "\x1b8") {
		t.Errorf("no iTerm2 image at the end of the frame: %.200q", last)
	}
	if strings.Contains(out, "7777;i=") {
		t.Error("row markers left in the output")
	}
	if !strings.Contains(out, "▀") {
		t.Error("rows under the image should hold the block picture")
	}
	if w := ansi.StringWidth(last); w > 100 {
		t.Errorf("last line is %d wide", w)
	}
	// Where the image is on screen: the first block row.
	y := -1
	for i, l := range lines {
		if strings.Contains(l, "▀") {
			y = i
			break
		}
	}
	if !strings.Contains(last, fmt.Sprintf("\x1b[%d;", y+1)) {
		t.Errorf("image not placed at row %d", y+1)
	}
	// A card over the statement: no image drawn over it.
	m.prob.modal = modalImages
	if v := m.View(); strings.Contains(v, "1337;File") {
		t.Error("image drawn over a modal")
	}
	m.prob.modal = modalNone
	// Scroll past part of the image: the overlay is cropped to what is visible.
	m.prob.vp.SetYOffset(m.prob.vp.YOffset + 3)
	if v := m.View(); !strings.Contains(v, "1337;File") || strings.Contains(v, fmt.Sprintf("\x1b[%d;", y+1)+"3H") {
		t.Errorf("scrolled overlay wrong")
	}
}

func TestSixelOverlay(t *testing.T) {
	m := imageModel(t, images.Sixel, &syncBytes{})
	out := screen(t, m, 100, 30, step{keys: "3j\rjj\r", wait: "o to open"})
	if !strings.Contains(out, "\x1bP0;1q") {
		t.Error("no sixel image in the frame")
	}
}

func (f *fakeBackend) Review() *review.Deck {
	if f.deck == nil {
		d, err := review.Open(filepath.Join(f.dir, "review.json"), 0)
		if err != nil {
			panic(err)
		}
		f.deck = d
	}
	return f.deck
}

func (f *fakeBackend) KeepAttempt(slug, lang string) (int, error) {
	b, err := os.ReadFile(f.SolutionPath(slug, lang))
	if err != nil {
		return 0, err
	}
	if f.attempts == nil {
		f.attempts = map[string][]app.Attempt{}
	}
	n := len(f.attempts[slug]) + 1
	p := filepath.Join(f.dir, fmt.Sprintf("%s-attempt-%d.%s", slug, n, leetcode.LangBySlug(lang).Ext))
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return 0, err
	}
	f.attempts[slug] = append(f.attempts[slug], app.Attempt{N: n, Lang: lang, Path: p, At: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)})
	return n, nil
}

func (f *fakeBackend) FreshSolution(q *leetcode.Question, lang string) (string, int, error) {
	n := 0
	if _, err := os.Stat(f.SolutionPath(q.Slug, lang)); err == nil {
		if n, err = f.KeepAttempt(q.Slug, lang); err != nil {
			return "", 0, err
		}
		os.Remove(f.SolutionPath(q.Slug, lang))
	}
	p, _, err := f.EnsureSolution(q, lang)
	return p, n, err
}

func (f *fakeBackend) Attempts(slug string) []app.Attempt {
	return append([]app.Attempt(nil), f.attempts[slug]...)
}

func (f *fakeBackend) SubmissionStats(_ context.Context, id string) (*leetcode.SubmissionStats, error) {
	if f.statsErr != nil {
		return nil, f.statsErr
	}
	b, err := os.ReadFile("../leetcode/testdata/submission_details.json")
	if err != nil {
		return nil, err
	}
	return leetcode.ParseSubmissionStats(b)
}

func (f *fakeBackend) Playlist() *state.Playlist     { return f.playlist }
func (f *fakeBackend) SetPlaylist(p *state.Playlist) { f.playlist = p }

// The closest title comes first, whatever its number.
func TestSearchClosestTitleFirst(t *testing.T) {
	first := func(term string, targets ...string) string {
		t.Helper()
		ranks := substringFilter(term, targets)
		if len(ranks) == 0 {
			t.Fatalf("%q found nothing", term)
		}
		return targets[ranks[0].Index]
	}
	if got := first("reverse linked list", "92 Reverse Linked List II", "206 Reverse Linked List"); got != "206 Reverse Linked List" {
		t.Errorf("reverse linked list: %s", got)
	}
	if got := first("two sum", "167 Two Sum II - Input Array Is Sorted", "653 Two Sum IV - Input is a BST", "1 Two Sum"); got != "1 Two Sum" {
		t.Errorf("two sum: %s", got)
	}
	if got := first("Two Sum II", "653 Two Sum IV - Input is a BST", "1 Two Sum", "167 Two Sum II - Input Array Is Sorted"); got != "167 Two Sum II - Input Array Is Sorted" {
		t.Errorf("prefix: %s", got)
	}
	if got := first("15", "150 Evaluate Reverse Polish Notation", "215 Kth Largest Element in an Array", "15 3Sum"); got != "15 3Sum" {
		t.Errorf("number: %s", got)
	}
	if got := first("tree", "105 Construct Binary Tree from Preorder and Inorder Traversal", "208 Implement Trie (Prefix Tree)", "226 Invert Binary Tree"); got != "226 Invert Binary Tree" {
		t.Errorf("earlier in a shorter title: %s", got)
	}
	// #tags alone keep the list's order.
	ranks := substringFilter("#array", []string{"9 B" + tagSep + "Array", "1 A" + tagSep + "Array"})
	if len(ranks) != 2 || ranks[0].Index != 0 {
		t.Errorf("tags only: %+v", ranks)
	}
}

func (f *fakeBackend) StarLists() []app.StarList {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]app.StarList, len(f.stars))
	for i, l := range f.stars {
		out[i] = app.StarList{Slug: l.Slug, Name: l.Name, Slugs: slices.Clone(l.Slugs)}
	}
	return out
}

func (f *fakeBackend) RefreshStars(context.Context) ([]app.StarList, error) {
	f.mu.Lock()
	f.refreshes++
	err := f.starsErr
	f.mu.Unlock()
	return f.StarLists(), err
}

func (f *fakeBackend) SetStar(list, slug string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starSets = append(f.starSets, fmt.Sprint(list, " ", slug, " ", on))
	for i := range f.stars {
		if f.stars[i].Slug != list {
			continue
		}
		has := slices.Contains(f.stars[i].Slugs, slug)
		if on && !has {
			f.stars[i].Slugs = append(f.stars[i].Slugs, slug)
		} else if !on && has {
			f.stars[i].Slugs = slices.DeleteFunc(f.stars[i].Slugs, func(x string) bool { return x == slug })
		}
	}
	return nil
}

func (f *fakeBackend) NewStarList(_ context.Context, name string) (app.StarList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.newListErr != nil {
		return app.StarList{}, f.newListErr
	}
	l := app.StarList{Slug: fmt.Sprintf("new%d", len(f.stars)), Name: name, Slugs: []string{}}
	f.stars = append(f.stars, l)
	return l, nil
}

func (f *fakeBackend) PendingStars() int { return 0 }

func (f *fakeBackend) MoreStarLists() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.moreLists
}
