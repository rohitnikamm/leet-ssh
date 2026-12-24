package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/review"
)

// withMouse turns the mouse on for m, with a wheel clock that lets every
// event through.
func withMouse(m *Model, f *fakeBackend) {
	f.mouse, m.mouse = true, true
	m.syncMouse()
	at := now
	m.wheelClock = func() time.Time { at = at.Add(time.Second); return at }
}

// cellFrom finds text on the screen at row from or lower (under the
// header's tabs, which share names with Home's cards).
func cellFrom(t *testing.T, view, text string, from int) (int, int) {
	t.Helper()
	for y, l := range strings.Split(ansi.Strip(view), "\n") {
		if y < from {
			continue
		}
		if i := strings.Index(l, text); i >= 0 {
			return ansi.StringWidth(l[:i]), y
		}
	}
	t.Fatalf("%q is not on the screen under row %d:\n%s", text, from, ansi.Strip(view))
	return 0, 0
}

var rateSizes = [][2]int{{120, 40}, {100, 30}, {80, 24}, {64, 22}, {60, 20}}

// The d card: a click on a rating rates it; skip and close click too.
func TestClickRaterCard(t *testing.T) {
	for _, sz := range rateSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			open := func() (*Model, *fakeBackend, string) {
				m, f := reviewModel(t, termenv.Ascii)
				withMouse(m, f)
				m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				press(m, "7")
				press(m, "d")
				if m.rater == nil {
					t.Fatal("d did not open the rating card")
				}
				return m, f, m.rater.box.slug
			}
			m, f, slug := open()
			click(t, m, "4 Easy")
			if m.rater != nil {
				t.Error("the card stayed after a click on Easy")
			}
			if c, ok := f.Review().Card(slug); !ok || c.Last().Rating != review.Easy {
				t.Errorf("%s not rated Easy by the click", slug)
			}

			m, f, slug = open()
			before, _ := f.Review().Card(slug)
			click(t, m, "skip")
			if m.rater != nil {
				t.Error("skip left the card open")
			}
			if after, _ := f.Review().Card(slug); len(after.Logs) != len(before.Logs) {
				t.Error("skip rated it")
			}

			m, _, _ = open()
			click(t, m, "close")
			if m.rater != nil {
				t.Error("close left the card open")
			}
		})
	}
}

// The Accepted card: a click on a rating saves it, at every size the
// card lays its boxes out in, and the card's keys click once it's rated.
func TestClickAcceptedRating(t *testing.T) {
	for _, sz := range rateSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, f := reviewModel(t, termenv.Ascii)
			withMouse(m, f)
			m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			m.openProblem("3sum", "test")
			m.Update(questionMsg{slug: "3sum", q: f.q})
			if _, _, err := f.EnsureSolution(f.q, m.prob.lang); err != nil {
				t.Fatal(err)
			}
			m.prob.verdict = newVerdictView(m, leetcode.KindSubmit)
			m.prob.showVerdict()
			m.Update(verdictMsg{v: f.sub})
			if m.prob.verdict.rate == nil {
				t.Fatal("no rating box")
			}
			m.prob.verdict.frame = tickFrames // the badge at rest
			v := m.View()
			if !strings.Contains(ansi.Strip(v), "2 Hard") {
				// A short card scrolls: the wheel brings the ratings up.
				x, y := cell(t, v, "Accepted")
				for i := 0; i < 10 && !strings.Contains(ansi.Strip(m.View()), "2 Hard"); i++ {
					wheel(m, x, y+2, 1)
				}
			}
			click(t, m, "2 Hard")
			c, ok := f.Review().Card("3sum")
			if !ok || c.Last().Rating != review.Hard || !m.prob.verdict.rate.done {
				t.Fatalf("the click on Hard didn't rate it:\n%s", ansi.Strip(m.View()))
			}
			click(t, m, "close")
			if m.prob.modal != modalNone {
				t.Errorf("close didn't close the card:\n%s", ansi.Strip(m.View()))
			}
		})
	}
}

// A click under the Accepted card's ratings, or on the card's padding,
// rates nothing.
func TestClickAcceptedMisses(t *testing.T) {
	m, f := reviewModel(t, termenv.Ascii)
	withMouse(m, f)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openProblem("3sum", "test")
	m.Update(questionMsg{slug: "3sum", q: f.q})
	f.EnsureSolution(f.q, m.prob.lang)
	m.prob.verdict = newVerdictView(m, leetcode.KindSubmit)
	m.prob.showVerdict()
	m.Update(verdictMsg{v: f.sub})
	before, _ := f.Review().Card("3sum")
	x, y := cell(t, m.View(), "How hard was it for you?")
	clickAt(m, x, y)
	clickAt(m, 0, y)
	if after, _ := f.Review().Card("3sum"); len(after.Logs) != len(before.Logs) || m.prob.verdict.rate.done {
		t.Error("a click off the ratings rated")
	}
}

// The Attempts window: a click picks an attempt, the wheel scrolls its
// code, and esc closes it, side by side and stacked.
func TestClickAttempts(t *testing.T) {
	for _, sz := range [][2]int{{120, 40}, {70, 30}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, f := reviewModel(t, termenv.Ascii)
			withMouse(m, f)
			m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			path, _, _ := f.EnsureSolution(f.q, "python3")
			var long strings.Builder
			for i := 1; i <= 80; i++ {
				fmt.Fprintf(&long, "# first try, line %d\n", i)
			}
			os.WriteFile(path, []byte(long.String()), 0o644)
			f.KeepAttempt("3sum", "python3")
			os.WriteFile(path, []byte("# second try\n"), 0o644)
			f.KeepAttempt("3sum", "python3")
			m.openProblem("3sum", "test")
			m.prob.lang = "python3"
			m.Update(questionMsg{slug: "3sum", q: f.q})
			press(m, "A")
			if m.prob.modal != modalAttempts {
				t.Fatal("A did not open the attempts")
			}
			if !strings.Contains(ansi.Strip(m.View()), "# second try") {
				t.Fatal("the newest attempt isn't first")
			}
			click(t, m, "Attempt 1")
			if m.prob.attempt.cursor != 1 || !strings.Contains(ansi.Strip(m.View()), "line 1") {
				t.Fatalf("the click didn't pick attempt 1:\n%s", ansi.Strip(m.View()))
			}
			x, y := cell(t, m.View(), "line 2")
			wheel(m, x, y, 1)
			if m.prob.attempt.scroll == 0 || strings.Contains(ansi.Strip(m.View()), "line 2\n") {
				t.Errorf("the wheel didn't scroll the code (scroll %d)", m.prob.attempt.scroll)
			}
			click(t, m, "Attempt 2")
			if m.prob.attempt.cursor != 0 || m.prob.attempt.scroll != 0 {
				t.Error("the click didn't go back to attempt 2 at its top")
			}
			click(t, m, "close")
			if m.prob.modal != modalNone {
				t.Error("close didn't close the attempts")
			}
		})
	}
}

// Home's cards open their lists (and All problems the All tab) at every
// size Home lays them out in, signed in or not.
func TestClickHomeCards(t *testing.T) {
	sizes := [][2]int{{200, 50}, {170, 46}, {140, 40}, {120, 34}, {100, 30}, {80, 26}, {70, 24}}
	for _, signedIn := range []bool{true, false} {
		for _, sz := range sizes {
			t.Run(fmt.Sprintf("%dx%d/%v", sz[0], sz[1], signedIn), func(t *testing.T) {
				m, _ := listModel(t, sz[0], sz[1])
				if !signedIn {
					m.profile = nil // the plain boxes
				}
				for _, c := range []struct {
					text string
					tab  tabID
				}{{"NeetCode 150", tabNeet}, {"Blind 75", tabBlind}, {"All problems", tabAll}} {
					m.tab = tabHome
					v := m.View()
					if c.tab == tabAll && !strings.Contains(strings.Join(strings.Split(ansi.Strip(v), "\n")[2:], "\n"), c.text) {
						continue // the plain boxes have no All card
					}
					x, y := cellFrom(t, v, c.text, 2)
					clickAt(m, x, y)
					if m.tab != c.tab {
						t.Errorf("%s opened tab %d, not %d:\n%s", c.text, m.tab, c.tab, ansi.Strip(v))
					}
				}
			})
		}
	}
}
