package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

var (
	difficultyFilters = []string{"All", "Easy", "Medium", "Hard"}
	statusFilters     = []string{"All", "Solved", "Attempted", "To do", "New"}
)

// allView is every LeetCode problem, paged, searchable and filterable.
type allView struct {
	m      *Model
	plist  list.Model
	diff   int
	status int
	tags   []string // only problems with all of these
	w, h   int
	count  int
	hits   hits // the rows, as last drawn
}

func newAllView(m *Model) *allView {
	a := &allView{m: m}
	a.plist = newProblemList(&m.st, nil, 60, 10, true)
	a.tags = m.o.Backend.TagFilter("all")
	return a
}

func (a *allView) keep(p leetcode.Problem) bool {
	if a.diff > 0 && p.Difficulty != difficultyFilters[a.diff] {
		return false
	}
	if !hasAllTags(p, a.tags) {
		return false
	}
	switch a.status {
	case 1:
		return p.Status == "ac"
	case 2:
		return p.Status == "notac"
	case 3:
		return p.Status == ""
	case 4:
		return p.New
	}
	return true
}

func (a *allView) rebuild() {
	var items []list.Item
	for _, p := range a.m.problems {
		if a.keep(p) {
			items = append(items, problemItem{p})
		}
	}
	a.count = len(items)
	idx := a.plist.Index()
	a.plist.SetItems(items)
	if idx < len(items) {
		a.plist.Select(idx)
	}
}

func (a *allView) resize(w, h int) {
	a.w, a.h = w, h
	a.plist.SetSize(w-4, h-4) // pane border+padding, heading line, split bar
}

func (a *allView) typing() bool { return a.plist.SettingFilter() }

func (a *allView) handleKey(msg tea.KeyMsg) tea.Cmd {
	if !a.plist.SettingFilter() {
		switch msg.String() {
		case "D":
			a.diff = (a.diff + 1) % len(difficultyFilters)
			a.plist.Select(0)
			a.rebuild()
			return nil
		case "f":
			a.status = (a.status + 1) % len(statusFilters)
			a.plist.Select(0)
			a.rebuild()
			return nil
		case "t":
			a.m.picker = newTagPicker(a.m, "All problems", a.m.problems, a.tags, func(sel []string) tea.Cmd {
				a.setTags(sel)
				return nil
			})
			return nil
		case "T":
			a.setTags(nil)
			return nil
		case "enter", "right":
			if it, ok := a.plist.SelectedItem().(problemItem); ok {
				pl := a.playlist()
				return func() tea.Msg { return openProblemMsg{it.p.Slug, "All problems", pl} }
			}
			return nil
		case "q":
			a.m.tab = tabHome
			return nil
		case "esc":
			if !a.plist.IsFiltered() {
				a.m.tab = tabHome
				return nil
			}
		}
	}
	var cmd tea.Cmd
	a.plist, cmd = a.plist.Update(msg)
	return cmd
}

func (a *allView) setTags(sel []string) {
	a.tags = sel
	a.m.o.Backend.SetTagFilter("all", sel)
	a.plist.Select(0)
	a.rebuild()
}

// search opens the search over every problem, with no filters.
func (a *allView) search() tea.Cmd {
	a.diff, a.status = 0, 0
	if len(a.tags) > 0 {
		a.setTags(nil)
	}
	a.plist.ResetFilter()
	a.plist.Select(0)
	a.rebuild()
	var cmd tea.Cmd
	a.plist, cmd = a.plist.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	return cmd
}

func (a *allView) chips() string {
	st := a.m.st
	chip := func(label string, opts []string, sel int) string {
		s := st.Muted.Render(label + " ")
		if sel == 0 {
			return s + st.Chip.Render(opts[0])
		}
		return s + st.ChipActive.Render(opts[sel])
	}
	return chip("D", difficultyFilters, a.diff) + "  " + chip("f", statusFilters, a.status)
}

func (a *allView) view() string {
	st := a.m.st
	var head string
	switch {
	case a.plist.FilterState() != list.Unfiltered:
		head = filterHead(st, a.plist)
		if len(a.tags) > 0 || a.diff > 0 || a.status > 0 {
			head += st.Muted.Render("  (filtered)")
		}
	default:
		left := st.Section.Render("All problems") + st.Muted.Render(fmt.Sprintf("  %d", a.count))
		chips := a.chips()
		room := a.w - 4 - lipgloss.Width(left) - lipgloss.Width(chips) - 3
		chips = tagChips(st, a.tags, room) + "  " + chips
		head = left + spaces(a.w-4-lipgloss.Width(left)-lipgloss.Width(chips)) + chips
	}
	body := a.plist.View()
	split := a.m.splitHeader(a.m.countsOf(a.slugs()), a.w-4)
	a.hits = nil
	if len(a.m.problems) > 0 {
		// The pane's border and padding, the heading, the split bar.
		rowHits(&a.hits, &a.plist, 2, 1+linesAt(head, a.w-4)+linesAt(split, a.w-4), a.enter)
	}
	if len(a.m.problems) == 0 {
		switch {
		case a.m.loading && a.m.loadTotal > 0:
			body = "\n  " + a.m.spin.View() + st.Muted.Render(fmt.Sprintf(" Fetching the problem list from LeetCode… %d/%d pages", a.m.loadDone, a.m.loadTotal))
		case a.m.loading:
			body = "\n  " + a.m.spin.View() + st.Muted.Render(" Fetching the problem list from LeetCode…")
		case a.m.loadErr != nil:
			body = "\n  " + st.FlashErr.Render("Could not fetch problems: "+a.m.loadErr.Error()) + "\n  " + st.Muted.Render("Press R to try again.")
		}
	}
	return st.PaneFocused.Width(a.w - 2).Height(a.h - 2).Render(head + "\n" + split + "\n" + body)
}

// enter is the enter key, for a click on a row.
func (a *allView) enter() tea.Cmd { return a.handleKey(tea.KeyMsg{Type: tea.KeyEnter}) }

// slugs is every problem's slug.
func (a *allView) slugs() []string {
	out := make([]string, len(a.m.problems))
	for i, p := range a.m.problems {
		out[i] = p.Slug
	}
	return out
}

func spaces(n int) string {
	if n < 1 {
		n = 1
	}
	return fmt.Sprintf("%*s", n, "")
}
