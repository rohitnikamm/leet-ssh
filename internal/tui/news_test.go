package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/state"
)

func newsModel(t *testing.T, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	f.newSet = map[string]time.Time{"3sum": now.Add(-time.Hour), "two-sum": now.Add(-48 * time.Hour)}
	m := New(Options{Backend: f, Renderer: colourRenderer(termenv.Ascii), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m, f
}

// New problems carry a badge in the lists, and the All tab's f has New.
func TestNewBadgeAndFilter(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 36}, {80, 24}, {60, 20}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m, _ := newsModel(t, sz.w, sz.h)
			press(m, "6ffff") // All, f to New (All › Solved › Attempted › To do › New)
			if m.all.status != 4 || m.all.count != 2 {
				t.Fatalf("the New filter: status %d, %d problems", m.all.status, m.all.count)
			}
			v := m.View()
			checkFrame(t, v, sz.w, sz.h)
			if !strings.Contains(v, "New") || !strings.Contains(v, " new ") {
				t.Fatalf("the chip and the badge:\n%s", v)
			}
			golden.RequireEqual(t, []byte(v))
		})
	}
	m, _ := newsModel(t, 120, 36)
	press(m, "3") // NeetCode 150, Arrays & Hashing: Two Sum is new there too
	if !strings.Contains(m.View(), "Two Sum new") {
		t.Fatalf("the badge in a curated list:\n%s", m.View())
	}
	// The list panel's chips filter New the same way.
	chip := state.Chip{Kind: "status", Value: "New"}
	if !keepChip(m.problem("3sum"), chip) || keepChip(m.problem("valid-anagram"), chip) {
		t.Fatal("the New chip")
	}
}

// A look's report shows once as a toast; the lists take NeetCode's changes.
func TestNewsToast(t *testing.T) {
	t.Cleanup(func() { lists.Apply(nil) })
	m, f := newsModel(t, 120, 36)
	f.newSet["brand-new"] = now
	lists.Apply([]lists.Change{{List: "neetcode150", Slug: "brand-new", Pattern: "Graphs", Join: true}})
	f.news = app.NewReport{At: now, Problems: []app.NewProblem{{Slug: "brand-new", Title: "Brand New", From: "NeetCode"}, {Slug: "p-2", Title: "P2", From: "LeetCode"}},
		Lists: []lists.Change{{List: "neetcode150", Slug: "brand-new", Pattern: "Graphs", Join: true}}}
	news, ok := f.TakeNews()
	feed(m, syncMsg{gen: m.syncGen, news: news, hasNew: ok})
	if !strings.Contains(m.flash, "2 new problems") || !strings.Contains(m.flash, "joined the NeetCode 150") {
		t.Fatalf("toast %q", m.flash)
	}
	if !strings.Contains(m.flash, "All › f New") {
		t.Fatalf("the toast says where they are: %q", m.flash)
	}
	if !slices.Contains(m.curated[0].list.Slugs(), "brand-new") {
		t.Fatal("the NeetCode 150 view has the new member")
	}
	if _, ok := f.TakeNews(); ok {
		t.Fatal("shown once")
	}
}

// R refetches the list, then looks for new problems.
func TestRefreshLooksForNew(t *testing.T) {
	m, f := newsModel(t, 120, 36)
	m.checkAfter = true
	feed(m, problemsMsg{ps: fixtureProblems()})
	if f.checks != 1 || !strings.Contains(m.flash, "Up to date") {
		t.Fatalf("checks %d, flash %q", f.checks, m.flash)
	}
	f.checkRep = app.NewReport{At: now, Solutions: []string{"3sum"}}
	m.checkAfter = true
	feed(m, problemsMsg{ps: fixtureProblems()})
	if !strings.Contains(m.flash, "a new NeetCode solution: 3Sum") {
		t.Fatalf("flash %q", m.flash)
	}
	feed(m, problemsMsg{ps: fixtureProblems()})
	if f.checks != 2 {
		t.Fatal("only after R")
	}
}
