package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/review"
)

// reviewModel is a model with a deck: a few cards rated over the past
// weeks so some are due on `now`.
func reviewModel(t *testing.T, p termenv.Profile) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.home.dialFrame = dialFrames
	d := f.Review()
	rate := func(slug string, daysAgo int, rs ...review.Rating) {
		at := now.AddDate(0, 0, -daysAgo)
		for _, r := range rs {
			if _, err := d.Rate(slug, r, at, review.Log{Seconds: 900, Tries: 1, Lang: "python3"}); err != nil {
				t.Fatal(err)
			}
			at = at.AddDate(0, 0, 2)
		}
	}
	rate("two-sum", 30, review.Good, review.Good)
	rate("3sum", 6, review.Hard)
	rate("valid-palindrome", 4, review.Again)
	rate("container-with-most-water", 2, review.Easy)
	rate("trapping-rain-water", 20, review.Hard, review.Again)
	return m, f
}

func plainLines(s string) []string { return strings.Split(ansi.Strip(s), "\n") }

// The standing resize rule: exactly h lines, none wider than w, no wide
// character cut in half; and a big → small → big round trip draws the
// same frame.
var ruleSizes = []struct{ w, h int }{{60, 20}, {80, 24}, {100, 30}, {120, 36}, {131, 58}, {200, 60}}

func checkFrame(t *testing.T, view string, w, h int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) != h {
		t.Errorf("%d×%d: %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("%d×%d: line %d is %d wide: %q", w, h, i, lw, ansi.Strip(l))
			return
		}
		if strings.ContainsRune(ansi.Strip(l), '\uFFFD') {
			t.Errorf("%d×%d: line %d has a broken character", w, h, i)
		}
	}
}

func checkResizes(t *testing.T, m *Model) {
	t.Helper()
	for _, sz := range ruleSizes {
		m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		checkFrame(t, m.View(), sz.w, sz.h)
	}
	m.Update(tea.WindowSizeMsg{Width: 131, Height: 58})
	first := m.View()
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m.View()
	m.Update(tea.WindowSizeMsg{Width: 131, Height: 58})
	if second := m.View(); second != first {
		t.Error("131×58 → 60×20 → 131×58 does not draw the same frame")
	}
}

func TestReviewTab(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 36}, {180, 50}, {80, 24}} {
		m, _ := reviewModel(t, termenv.Ascii)
		m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
		if m.tab != tabReview {
			t.Fatal("2 should open Review")
		}
		m.Update(tea.KeyMsg{Type: tea.KeyRight})
		v := m.View()
		checkFrame(t, v, sz.w, sz.h)
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			golden.RequireEqual(t, []byte(ansi.Strip(v)))
		})
	}
	m, _ := reviewModel(t, termenv.TrueColor)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	checkResizes(t, m)
	head := plainLines(m.View())[0]
	if !strings.Contains(head, "Review  4 ") {
		t.Errorf("the Review tab should show 4 due: %q", head)
	}
}

func TestReviewEmpty(t *testing.T) {
	f := newFake(t, true)
	m := newTestModel(f)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Your Review deck is empty") {
		t.Errorf("empty state:\n%s", v)
	}
	checkResizes(t, m)
}

// Patterns: NeetCode's section first, else the first topic; the dominant
// technique joins it.
func TestPatterns(t *testing.T) {
	m, _ := reviewModel(t, termenv.Ascii)
	if got := m.patternOf("3sum"); got != "Two Pointers" {
		t.Errorf("3sum pattern %q", got)
	}
	rows := m.reviewPatterns(nil)
	if len(rows) == 0 {
		t.Fatal("no patterns")
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].memory < rows[i-1].memory {
			t.Errorf("patterns not weakest first: %v", rows)
		}
	}
	if n := m.dueCount(); n != 4 {
		t.Errorf("%d due, want 4", n)
	}
}

func TestRatingBox(t *testing.T) {
	for _, w := range []int{100, 60, 40} {
		m, _ := reviewModel(t, termenv.Ascii)
		b := m.newRatingBox("3sum", "python3", 31*60, 2, false, true)
		if b.suggest != review.Hard {
			t.Errorf("31 min and 2 tries on a Medium suggests %v", b.suggest)
		}
		out := ansi.Strip(strings.Join(b.view(m, w), "\n"))
		for i, l := range strings.Split(out, "\n") {
			if ansi.StringWidth(l) > w {
				t.Errorf("w=%d line %d is %d wide", w, i, ansi.StringWidth(l))
			}
		}
		t.Run(fmt.Sprint(w), func(t *testing.T) { golden.RequireEqual(t, []byte(out)) })
	}
}

// Accepted submit: the card asks how hard it was; 3 saves Good, keeps the
// code as an attempt, and the line says when it comes back.
func TestAcceptedRates(t *testing.T) {
	m, f := reviewModel(t, termenv.Ascii)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openProblem("3sum", "test")
	m.Update(questionMsg{slug: "3sum", q: f.q})
	if _, _, err := f.EnsureSolution(f.q, m.prob.lang); err != nil {
		t.Fatal(err)
	}
	m.prob.submits = 2
	m.prob.verdict = newVerdictView(m, leetcode.KindSubmit)
	m.prob.showVerdict()
	m.Update(verdictMsg{v: f.sub})
	if m.prob.verdict.rate == nil {
		t.Fatal("no rating box after an Accepted submit")
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "How hard was it for you?") {
		t.Errorf("no rating box:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	c, ok := f.Review().Card("3sum")
	if !ok || c.Last().Rating != review.Good || c.Last().Attempt != 1 {
		t.Errorf("card %+v", c.Last())
	}
	if len(f.Attempts("3sum")) != 1 {
		t.Error("the code was not kept as an attempt")
	}
	v = ansi.Strip(m.View())
	if !strings.Contains(v, "Saved to Review under") || !strings.Contains(v, "attempt 1") {
		t.Errorf("no saved line:\n%s", v)
	}
	// The card still closes with enter afterwards.
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.prob.modal != modalNone {
		t.Error("enter did not close the card")
	}
	checkResizes(t, m)
}

// d on a list opens the rating card for the selected problem.
func TestRateFromList(t *testing.T) {
	m, f := reviewModel(t, termenv.Ascii)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("6")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	if m.rater == nil {
		t.Fatal("d did not open the rating card")
	}
	slug := m.rater.box.slug
	checkResizes(t, m)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4")})
	if m.rater != nil {
		t.Error("the card did not close after rating")
	}
	if c, ok := f.Review().Card(slug); !ok || c.Last().Rating != review.Easy {
		t.Errorf("%s not rated Easy", slug)
	}
	// D still cycles the difficulty filter.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	if m.all.diff != 1 {
		t.Error("D did not change the difficulty filter")
	}
}

// Home's d walks through solved problems not in Review.
func TestRateQueue(t *testing.T) {
	m, _ := reviewModel(t, termenv.Ascii)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	n := len(m.unrated())
	if n == 0 {
		t.Skip("the fixtures have no unrated solved problems")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	if m.rater == nil || m.rater.total != n {
		t.Fatalf("queue of %d expected", n)
	}
	if !strings.Contains(ansi.Strip(m.View()), "not in Review yet") {
		t.Error("no queue position")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if n > 1 && (m.rater == nil || len(m.rater.queue) != n-2) {
		t.Error("s did not move to the next problem")
	}
}

// A session runs through what is due; leaving one unrated asks first.
func TestReviewSession(t *testing.T) {
	m, f := reviewModel(t, termenv.Ascii)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if m.session == nil || len(m.session.slugs) != 4 || m.prob == nil {
		t.Fatalf("session %+v", m.session)
	}
	if !strings.Contains(m.prob.crumb, "1 of 4") {
		t.Errorf("crumb %q", m.prob.crumb)
	}
	first := m.session.current()
	m.Update(questionMsg{slug: first, q: &leetcode.Question{Slug: first, Title: "x"}})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.confirm == nil {
		t.Fatal("leaving unrated should ask")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Giving up usually means Again") {
		t.Error("no confirm card")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if c, _ := f.Review().Card(first); c.Last().Rating != review.Again || !c.Last().At.Equal(now) {
		t.Errorf("not rated Again: %+v", c.Last())
	}
	if m.session == nil || m.session.i != 1 || !strings.Contains(m.prob.crumb, "2 of 4") {
		t.Fatal("did not move to the second problem")
	}
	// Rating moves on after a moment.
	m.openRater(m.session.current(), "python3")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	m.Update(sessionNextMsg{})
	if m.session.i != 2 {
		t.Error("a rating did not advance the session")
	}
}

func TestFreshPractice(t *testing.T) {
	m, f := reviewModel(t, termenv.Ascii)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	path, _, _ := f.EnsureSolution(f.q, "python3")
	if err := os.WriteFile(path, []byte("class Solution: pass  # mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.practice("3sum", "Review")
	m.prob.lang = "python3"
	_, cmd := m.Update(questionMsg{slug: "3sum", q: f.q})
	for _, msg := range collect(cmd) {
		m.Update(msg)
	}
	if len(f.Attempts("3sum")) != 1 {
		t.Fatal("the old code was not kept")
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "# mine") {
		t.Error("the solution file was not started over")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	if m.prob.modal != modalAttempts || !strings.Contains(ansi.Strip(m.View()), "# mine") {
		t.Errorf("A should show the kept attempt:\n%s", ansi.Strip(m.View()))
	}
	checkResizes(t, m)
}

// collect runs cmd and any batch inside it, returning the messages (not
// ticks: those would wait).
func collect(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if b, ok := msg.(tea.BatchMsg); ok {
			var out []tea.Msg
			for _, c := range b {
				out = append(out, collect(c)...)
			}
			return out
		}
		return []tea.Msg{msg}
	case <-time.After(300 * time.Millisecond):
		return nil
	}
}

// In the split view an Accepted opens the rating card over the editor,
// and it takes the keys even though vim has focus.
func TestSplitAcceptedRater(t *testing.T) {
	m, f := reviewModel(t, termenv.Ascii)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.openProblem("3sum", "test")
	m.Update(questionMsg{slug: "3sum", q: f.q})
	f.EnsureSolution(f.q, m.prob.lang)
	m.prob.verdict = newVerdictView(m, leetcode.KindSubmit)
	m.prob.verdict.split = true
	m.Update(verdictMsg{v: f.sub})
	if m.rater == nil {
		t.Fatal("no rating card after a split-view Accepted")
	}
	checkFrame(t, m.View(), 120, 36)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	if c, ok := f.Review().Card("3sum"); !ok || c.Last().Rating != review.Hard {
		t.Error("not rated Hard")
	}
}

// The capability profiles: Review draws the same with block images as with
// kitty graphics (nothing on it is an image).
func TestReviewProfiles(t *testing.T) {
	var frames []string
	for _, proto := range []images.Protocol{images.Blocks, images.Kitty} {
		f := newFake(t, true)
		m := New(Options{Backend: f, Renderer: colourRenderer(termenv.TrueColor), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Images: proto, TrueColor: true, Send: func([]byte) {}})
		m.SetProblems(fixtureProblems())
		m.SetProfile(fixtureProfile(f))
		f.Review().Rate("3sum", review.Hard, now.AddDate(0, 0, -6), review.Log{})
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
		frames = append(frames, m.View())
	}
	if frames[0] != frames[1] {
		t.Error("Review differs between block images and kitty")
	}
}
