package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/app"
)

// starredFake has two lists: Favorite (Two Sum, 3Sum) and Graphs to redo
// (Number Of Islands).
func starredFake(t *testing.T) *fakeBackend {
	f := newFake(t, true)
	f.stars = []app.StarList{
		{Slug: "fav", Name: "Favorite", Slugs: []string{"two-sum", "3sum"}},
		{Slug: "graphs", Name: "Graphs to redo", Slugs: []string{"number-of-islands"}},
	}
	return f
}

func sized(m *Model, w, h int) *Model {
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func TestStarredTabNumbers(t *testing.T) {
	m := sized(newTestModel(starredFake(t)), 120, 40)
	for k, want := range map[string]tabID{"5": tabStarred, "6": tabCompanies, "7": tabAll, "8": tabSettings, "4": tabBlind} {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) // not its commands: Companies would load
		if m.tab != want {
			t.Errorf("%s: tab %d, want %d", k, m.tab, want)
		}
		m.tab = tabHome
	}
	if !strings.Contains(ansi.Strip(m.View()), "Blind 75  Starred  Companies") {
		t.Errorf("tab bar: %q", plainLines(m.View())[0])
	}
}

func TestStarredTabShowsLists(t *testing.T) {
	m := sized(newTestModel(starredFake(t)), 120, 40)
	press(m, "5")
	v := ansi.Strip(m.View())
	for _, s := range []string{"Starred", "Favorite", "Graphs to redo", "3Sum", m.problem("two-sum").Title} {
		if !strings.Contains(v, s) {
			t.Errorf("missing %q", s)
		}
	}
	if strings.Contains(v, "★") {
		t.Error("Starred's own rows show ★")
	}
	press(m, "j") // Graphs to redo
	v = ansi.Strip(m.View())
	if !strings.Contains(v, m.problem("number-of-islands").Title) || strings.Contains(v, "3Sum") {
		t.Error("the second list's problems don't show")
	}
	press(m, "\r\r") // into the problems, then open one
	if m.prob == nil || m.prob.slug != "number-of-islands" {
		t.Fatalf("opened %v", m.prob)
	}
}

func TestStarOnRows(t *testing.T) {
	m := sized(newTestModel(starredFake(t)), 120, 40)
	press(m, "3") // NeetCode 150, Arrays & Hashing has Two Sum
	var row string
	for _, l := range plainLines(m.View()) {
		if strings.Contains(l, m.problem("two-sum").Title) {
			row = l
		}
	}
	if !strings.Contains(row, "★") {
		t.Errorf("Two Sum's row has no ★: %q", row)
	}
	for _, l := range plainLines(m.View()) {
		if strings.Contains(l, m.problem("valid-anagram").Title) && strings.Contains(l, "★") {
			t.Errorf("an unstarred row has a ★: %q", l)
		}
	}
	if p, _ := m.selectedProblem(); !m.isStarred("two-sum") || p.Slug == "" {
		t.Error("bySlug isn't marked")
	}
}

func TestStarredEmptyStates(t *testing.T) {
	out := newFake(t, false)
	m := sized(newTestModel(out), 120, 40)
	press(m, "5")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Sign in to see your LeetCode lists") {
		t.Errorf("signed out:\n%s", v)
	}
	none := newFake(t, true)
	m = sized(newTestModel(none), 120, 40)
	press(m, "5")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "No lists yet") {
		t.Errorf("no lists:\n%s", v)
	}
	press(m, "jk\rq") // keys with nothing to move over don't panic
	empty := newFake(t, true)
	empty.stars = []app.StarList{{Slug: "fav", Name: "Favorite", Slugs: []string{}}}
	m = sized(newTestModel(empty), 120, 40)
	press(m, "5")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Nothing here yet · + on any problem saves it here") {
		t.Errorf("empty list:\n%s", v)
	}
}

func TestStarredResizes(t *testing.T) {
	m := newTestModel(starredFake(t))
	for _, sz := range ruleSizes {
		sized(m, sz.w, sz.h)
		press(m, "5")
		checkFrame(t, m.View(), sz.w, sz.h)
	}
}

func TestStarsArriveLater(t *testing.T) {
	f := newFake(t, true)
	m := sized(newTestModel(f), 120, 40)
	press(m, "5")
	m.Update(starsMsg{lists: []app.StarList{{Slug: "fav", Name: "Favorite", Slugs: []string{"3sum"}}}})
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "3Sum") || !m.isStarred("3sum") {
		t.Errorf("lists from LeetCode don't show:\n%s", v)
	}
}
