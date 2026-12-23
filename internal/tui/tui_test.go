package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
)

var now = time.Date(2026, 12, 23, 20, 15, 0, 0, time.Local)

// fakeBackend serves fixtures; nothing touches the network.
type fakeBackend struct {
	signedIn bool
	premium  bool
	dir      string
	q        *leetcode.Question
	run, sub leetcode.Verdict
	langs    map[string]string
	inputs   map[string]string
	company  []leetcode.Problem

	source    string // SignInSource: "Chrome", or "" for hand-pasted cookies
	refreshOn bool   // Run reports a sign-in refresh
	mu        sync.Mutex
	event     app.SignInEvent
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
	}
}

func (f *fakeBackend) SignedIn() bool { return f.signedIn }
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
func (f *fakeBackend) Editor([]string) string      { return "true" } // /usr/bin/true: an editor that exits at once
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
				if s == "3sum" {
					p.FrontendID, p.Title, p.Difficulty = "15", "3Sum", "Medium"
				}
				ps = append(ps, p)
				id++
			}
		}
	}
	return ps
}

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
	goldenScreens(t, "two_pointers", signedIn, step{keys: "2", wait: "Arrays & Hashing"}, step{keys: "j\r", wait: "Trapping"})
}

func TestBlind75(t *testing.T) {
	goldenScreens(t, "blind75", signedIn, step{keys: "3", wait: "Dynamic Programming"})
}

func TestProblemView(t *testing.T) {
	goldenScreens(t, "3sum", signedIn, step{keys: "2j\rjj\r", wait: "triplets"})
}

func TestSubmitAccepted(t *testing.T) {
	goldenScreens(t, "submit_accepted", signedIn,
		step{keys: "2j\rjj\r", wait: "triplets"},
		step{keys: "e", wait: "Saved"},
		step{keys: "s", wait: "beats"})
}

func TestRunWrongAnswer(t *testing.T) {
	goldenScreens(t, "run_wrong", signedIn,
		step{keys: "2j\rjj\r", wait: "triplets"},
		step{keys: "e", wait: "Saved"},
		step{keys: "r", wait: "Expected"})
}

func TestRunSignedOut(t *testing.T) {
	// Chrome as cookie source: the backend tried Chrome and found no sign-in.
	goldenScreens(t, "run_signed_out", signedOut,
		step{keys: "2j\rjj\r", wait: "triplets"},
		step{keys: "e", wait: "Saved"},
		step{keys: "r", wait: "press r again"})
	// Hand-pasted cookies: the card shows before anything is sent.
	goldenScreens(t, "run_signed_out_manual", signedOutManual, step{keys: "2j\rjj\r", wait: "triplets"}, step{keys: "r", wait: "Sign in"})
}

func TestSignInRefreshNotice(t *testing.T) {
	f := newFake(t, true)
	f.refreshOn = true
	out := ansi.Strip(screen(t, newTestModel(f), 100, 30,
		step{keys: "2j\rjj\r", wait: "triplets"},
		step{keys: "e", wait: "Saved"},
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
	goldenScreens(t, "submit_wrong", mk, step{keys: "2j\rjj\r", wait: "triplets"}, step{keys: "e", wait: "Saved"}, step{keys: "s", wait: "Expected"})
}

func TestCompileErrorCard(t *testing.T) {
	mk := func(t *testing.T) *Model {
		f := newFake(t, true)
		f.sub = loadVerdict(t, "submit_compile_error.json", leetcode.KindSubmit, "", 0)
		return newTestModel(f)
	}
	goldenScreens(t, "compile_error", mk, step{keys: "2j\rjj\r", wait: "triplets"}, step{keys: "e", wait: "Saved"}, step{keys: "s", wait: "Compile Error"})
}

func TestAllTab(t *testing.T) {
	goldenScreens(t, "all", signedIn, step{keys: "5", wait: "All problems"}, step{keys: "df", wait: "Solved"})
	goldenScreens(t, "all_search", signedIn, step{keys: "5/two", wait: "two▏   7 found"})
}

func TestCompaniesNeedPremium(t *testing.T) {
	goldenScreens(t, "companies", signedIn, step{keys: "4", wait: "Bloomberg"}, step{keys: "\r", wait: "Premium"})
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
	goldenScreens(t, "companies_premium", mk, step{keys: "4", wait: "Bloomberg"}, step{keys: "\r", wait: "LRU Cache"})
}

func TestHelp(t *testing.T) {
	goldenScreens(t, "help_problem", signedIn, step{keys: "2j\rjj\r", wait: "triplets"}, step{keys: "?", wait: "any key"})
}

func TestLanguagePicker(t *testing.T) {
	f := newFake(t, true)
	m := newTestModel(f)
	out := screen(t, m, 80, 24, step{keys: "2j\rjj\r", wait: "triplets"}, step{keys: "l", wait: "Language"}, step{keys: "k\r", wait: "Language: Java"})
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
	screen(t, m, 80, 24, step{keys: "2j\rjj\r", wait: "triplets"}, step{keys: "i", wait: "Run input"}, step{keys: "\r[5]\x1b", wait: "custom input"})
	if !strings.HasSuffix(f.inputs["3sum"], "[5]") {
		t.Errorf("custom input = %q", f.inputs["3sum"])
	}
}

func TestTinyWindow(t *testing.T) {
	out := screen(t, signedIn(t), 40, 10)
	if !strings.Contains(out, "at least") {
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

// The Accepted card ticks in: a dot grows into a check, then the word types in.
func TestAcceptedTickIn(t *testing.T) {
	f := newFake(t, true)
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true})
	m.SetProblems(fixtureProblems())
	m.w, m.h = 80, 24
	m.prob = newProblemView(m, "3sum", "test")
	m.prob.q = f.q
	m.prob.resize(80, 21)
	v := newVerdictView(m, leetcode.KindSubmit)
	v.resize(80, 21)
	m.prob.verdict = v
	sub := f.sub
	if cmd := v.finish(&sub, nil); cmd == nil {
		t.Fatal("finish should start the animation")
	}
	first := ansi.Strip(v.view())
	if strings.Contains(first, "Accepted") || !strings.Contains(first, "·") {
		t.Errorf("frame 0 should show only a dot:\n%s", first)
	}
	var frames []string
	for i := 0; i < tickFrames; i++ {
		v.update(tickInMsg{})
		frames = append(frames, ansi.Strip(v.view()))
	}
	if !strings.Contains(frames[len(frames)-1], "✓  Accepted") {
		t.Errorf("last frame should show the full heading:\n%s", frames[len(frames)-1])
	}
	partial := false
	for _, fr := range frames {
		if strings.Contains(fr, "✓  Acc") && !strings.Contains(fr, "Accepted") {
			partial = true
		}
	}
	if !partial {
		t.Error("the heading should type in over several frames")
	}
	if cmd, _ := v.update(tickInMsg{}); cmd != nil {
		t.Error("animation should stop after the last frame")
	}
}
