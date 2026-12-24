package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/review"
)

// listModel is panelModel with mouse = "on", on Home: Premium, a few
// company problems and a Review deck, so every list has rows.
func listModel(t *testing.T, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	m, f := panelModel(t, termenv.Ascii, w, h)
	f.premium = true
	f.company = []leetcode.Problem{
		{FrontendID: "1", Slug: "two-sum", Title: "Two Sum", Difficulty: "Easy", Frequency: 100, AcRate: 58},
		{FrontendID: "146", Slug: "lru-cache", Title: "LRU Cache", Difficulty: "Medium", Frequency: 81.2, AcRate: 45},
		{FrontendID: "200", Slug: "number-of-islands", Title: "Number of Islands", Difficulty: "Medium", Frequency: 77.9, AcRate: 62},
	}
	m.SetProfile(fixtureProfile(f))
	m.home.dialFrame = dialFrames
	// The companies and their lists come at once (feed would follow the
	// spinner while they load).
	cs, _ := f.Companies(context.Background(), false)
	m.companies.update(companiesMsg{cs: cs})
	for _, c := range cs {
		for _, p := range leetcode.Periods {
			m.companies.probs[c.Slug+"/"+p.Slug] = f.company
		}
	}
	d := f.Review()
	for i, slug := range []string{"two-sum", "3sum", "valid-palindrome", "container-with-most-water"} {
		if _, err := d.Rate(slug, review.Good, now.AddDate(0, 0, -3*i-1), review.Log{Lang: "python3"}); err != nil {
			t.Fatal(err)
		}
	}
	// Searches don't blink, so typing in them doesn't wait on the cursor.
	for _, l := range []*list.Model{&m.all.plist, &m.curated[0].plist, &m.curated[1].plist, &m.companies.clist, &m.companies.plist} {
		l.FilterInput.Cursor.SetMode(cursor.CursorStatic)
	}
	f.mouse, m.mouse = true, true
	m.syncMouse()
	at := now
	m.wheelClock = func() time.Time { at = at.Add(time.Second); return at }
	return m, f
}

// shown is the item on row j of the page l shows, or the next one after
// it whose title starts unlike the rest of the page's, so a click on
// that start finds it.
func shown(l list.Model, j int) leetcode.Problem {
	start, end := l.Paginator.GetSliceBounds(len(l.VisibleItems()))
	page := l.VisibleItems()[start:end]
	for k := j; k < len(page); k++ {
		p := page[k].(problemItem).p
		n := 0
		for _, o := range page {
			if strings.Contains(o.(problemItem).p.Title, titleStart(p.Title)) {
				n++
			}
		}
		if n == 1 {
			return p
		}
	}
	return page[j].(problemItem).p
}

// titleStart is the start of a title, as narrow rows still show it.
func titleStart(title string) string {
	if r := []rune(title); len(r) > 14 {
		return string(r[:14])
	}
	return title
}

// opened checks that a click opened slug.
func opened(t *testing.T, m *Model, slug, what string) {
	t.Helper()
	if m.prob == nil || m.prob.slug != slug {
		got := "nothing"
		if m.prob != nil {
			got = m.prob.slug
		}
		t.Fatalf("%s: a click opened %s, not %s:\n%s", what, got, slug, ansi.Strip(m.View()))
	}
}

// A click on a row opens that row's problem in every list, as enter would,
// at the rule's sizes and after a resize.
func TestClickListRows(t *testing.T) {
	type list struct {
		name string
		// open goes to the list and returns the row to click and what it opens.
		open func(t *testing.T, m *Model) (text, slug string)
		then func(t *testing.T, m *Model) // checks after the click
	}
	lists := []list{
		{name: "All", open: func(t *testing.T, m *Model) (string, string) {
			press(m, "7")
			p := shown(m.all.plist, 3)
			return p.Title, p.Slug
		}, then: func(t *testing.T, m *Model) {
			if m.prob.crumb != "All problems" || m.playlist == nil || m.playlist.Name != "All problems" {
				t.Errorf("the crumb or the playlist isn't the list's: %q", m.prob.crumb)
			}
		}},
		{name: "NeetCode problems", open: func(t *testing.T, m *Model) (string, string) {
			press(m, "3") // the focus is on the patterns: the click moves it
			p := shown(m.curated[0].plist, 2)
			return p.Title, p.Slug
		}, then: func(t *testing.T, m *Model) {
			if !strings.HasPrefix(m.prob.crumb, "NeetCode 150 › Arrays & Hashing") {
				t.Errorf("crumb %q", m.prob.crumb)
			}
		}},
		{name: "NeetCode pattern", open: func(t *testing.T, m *Model) (string, string) {
			press(m, "3")
			click(t, m, "Sliding Window")
			c := m.curated[0]
			if c.list.Groups[c.group].Name != "Sliding Window" || c.focus != 1 {
				t.Fatalf("the pattern click: %q, focus %d", c.list.Groups[c.group].Name, c.focus)
			}
			p := shown(c.plist, 1)
			return p.Title, p.Slug
		}},
		{name: "Blind 75", open: func(t *testing.T, m *Model) (string, string) {
			press(m, "4")
			p := shown(m.curated[1].plist, 1)
			return p.Title, p.Slug
		}},
		{name: "Companies", open: func(t *testing.T, m *Model) (string, string) {
			press(m, "6")
			click(t, m, "Google")
			if m.companies.company == nil || m.companies.company.Name != "Google" {
				t.Fatal("the company row didn't open Google's list")
			}
			return "LRU Cache", "lru-cache"
		}, then: func(t *testing.T, m *Model) {
			if !strings.HasPrefix(m.prob.crumb, "Companies › Google") {
				t.Errorf("crumb %q", m.prob.crumb)
			}
		}},
		{name: "Review", open: func(t *testing.T, m *Model) (string, string) {
			press(m, "2")
			rows := m.reviewPatterns(nil)
			other := 1 - m.review.pat // the label of the selected one heads the cards too
			click(t, m, titleStart(rows[other].label))
			if m.review.pat != other || m.review.focus != 1 {
				t.Fatalf("the pattern click: pattern %d, focus %d", m.review.pat, m.review.focus)
			}
			c := rows[other].cards[len(rows[other].cards)-1]
			return m.problem(c.Slug).Title, c.Slug
		}, then: func(t *testing.T, m *Model) {
			if !m.prob.fresh || !strings.HasPrefix(m.prob.crumb, "Review › ") {
				t.Errorf("not practised as enter does: fresh %v, crumb %q", m.prob.fresh, m.prob.crumb)
			}
		}},
		{name: "Home recent", open: func(t *testing.T, m *Model) (string, string) {
			return "Two Sum", "two-sum"
		}, then: func(t *testing.T, m *Model) {
			if m.prob.crumb != "Home › Recently solved" || m.home.cursor != 2 {
				t.Errorf("crumb %q, cursor %d", m.prob.crumb, m.home.cursor)
			}
		}},
		{name: "list panel", open: func(t *testing.T, m *Model) (string, string) {
			press(m, "7\rL")
			slug := m.panelRows()[4]
			return titleStart(m.problem(slug).Title), slug
		}, then: func(t *testing.T, m *Model) {
			if m.panel != nil || m.playlistIndex(m.prob.slug) != 4 {
				t.Errorf("the panel stayed open or the list lost its place: %d", m.playlistIndex(m.prob.slug))
			}
		}},
		{name: "queue", open: func(t *testing.T, m *Model) (string, string) {
			f := m.o.Backend.(*fakeBackend)
			f.queue = []app.Queued{{ID: "1", Slug: "3sum", Title: "3Sum", Lang: "python3", At: now},
				{ID: "2", Slug: "valid-anagram", Title: "Valid Anagram", Lang: "python3", At: now}}
			press(m, "Q")
			return "Valid Anagram", "valid-anagram"
		}, then: func(t *testing.T, m *Model) {
			if m.queue != nil || m.prob.crumb != "Queue" {
				t.Errorf("the queue stayed open (%v) or crumb %q", m.queue != nil, m.prob.crumb)
			}
		}},
	}
	sizes := []struct {
		w, h         int
		resizeW, rsH int // then resized to this before the list is drawn
	}{{120, 40, 0, 0}, {80, 24, 0, 0}, {120, 40, 90, 28}, {80, 24, 130, 44}}
	for _, l := range lists {
		for _, sz := range sizes {
			name := fmt.Sprintf("%s/%dx%d", l.name, sz.w, sz.h)
			if sz.resizeW > 0 {
				name += fmt.Sprintf("→%dx%d", sz.resizeW, sz.rsH)
			}
			t.Run(name, func(t *testing.T) {
				m, _ := listModel(t, sz.w, sz.h)
				text, slug := l.open(t, m)
				if sz.resizeW > 0 {
					m.View()
					m.Update(tea.WindowSizeMsg{Width: sz.resizeW, Height: sz.rsH})
				}
				click(t, m, titleStart(text))
				opened(t, m, slug, l.name)
				if l.then != nil {
					l.then(t, m)
				}
			})
		}
	}
}

// Past the first page the rows are that page's: a click opens the row
// under the pointer, not the one at that place on page one.
func TestClickRowsPastFirstPage(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		m, _ := listModel(t, sz.w, sz.h)
		press(m, "7")
		pressKey(m, tea.KeyPgDown)
		pressKey(m, tea.KeyPgDown)
		pressKey(m, tea.KeyDown)
		if m.all.plist.Paginator.Page != 2 {
			t.Fatalf("page %d", m.all.plist.Paginator.Page)
		}
		p := shown(m.all.plist, 4)
		click(t, m, titleStart(p.Title))
		opened(t, m, p.Slug, "All, page 3")

		// The panel scrolled to the end of its list.
		press(m, "LG")
		m.View()
		rows := m.panelRows()
		if m.panel.off == 0 {
			t.Fatal("the panel didn't scroll")
		}
		slug := rows[m.panel.off+1]
		click(t, m, titleStart(m.problem(slug).Title))
		opened(t, m, slug, "the panel, scrolled")
	}
}

// In a search, a click on a result opens it: while typing (the search is
// accepted first, in the one click) and once accepted.
func TestClickSearchResults(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		at := fmt.Sprintf("%dx%d", sz.w, sz.h)
		// Global search from Home, still typing.
		m, _ := listModel(t, sz.w, sz.h)
		press(m, "/valid")
		if !m.all.plist.SettingFilter() {
			t.Fatal("not typing")
		}
		p := shown(m.all.plist, 1)
		click(t, m, titleStart(p.Title))
		opened(t, m, p.Slug, at+": a search being typed")
		if m.all.plist.SettingFilter() || m.all.plist.FilterValue() != "valid" {
			t.Errorf("%s: the search wasn't accepted: typing %v, %q", at, m.all.plist.SettingFilter(), m.all.plist.FilterValue())
		}
		if m.playlist == nil || len(m.playlist.Slugs) != len(m.all.plist.VisibleItems()) {
			t.Errorf("%s: the playlist isn't the results", at)
		}

		// "/" and nothing typed yet: every row.
		m, _ = listModel(t, sz.w, sz.h)
		press(m, "7/")
		p = shown(m.all.plist, 2)
		click(t, m, titleStart(p.Title))
		opened(t, m, p.Slug, at+": an empty search")

		// Accepted, on a NeetCode pattern.
		m, _ = listModel(t, sz.w, sz.h)
		press(m, "3l/dup\r")
		p = shown(m.curated[0].plist, 0)
		click(t, m, titleStart(p.Title))
		opened(t, m, p.Slug, at+": NeetCode, filtered")

		// A company's list, typing.
		m, _ = listModel(t, sz.w, sz.h)
		press(m, "6")
		click(t, m, "Amazon")
		press(m, "/isl")
		click(t, m, "Number of Islands")
		opened(t, m, "number-of-islands", at+": a company, typing")

		// The companies themselves, typing.
		m, _ = listModel(t, sz.w, sz.h)
		press(m, "6/oo")
		click(t, m, "Google")
		if m.companies.company == nil || m.companies.company.Name != "Google" {
			t.Fatalf("%s: a click on a company found by search", at)
		}

		// The panel's search, typing.
		m, _ = listModel(t, sz.w, sz.h)
		press(m, "7\rL/pal")
		rows := m.panelRows()
		if !m.panel.searching || len(rows) == 0 {
			t.Fatal("the panel isn't searching")
		}
		click(t, m, titleStart(m.problem(rows[0]).Title))
		opened(t, m, rows[0], at+": the panel's search")
	}
}

// The pickers: a tag row toggles as space does, a language row picks it
// as enter does (in its search too), a theme row keeps it.
func TestClickPickers(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		m, f := listModel(t, sz.w, sz.h)
		press(m, "7t")
		tag := m.picker.visible()[1].name
		click(t, m, tag)
		if !m.picker.sel[tag] || len(m.picker.sel) != 1 {
			t.Fatalf("a click on %s: %v", tag, m.picker.sel)
		}
		click(t, m, "Clear all tags")
		if len(m.picker.sel) != 0 || m.picker == nil {
			t.Fatalf("clear: %v", m.picker.sel)
		}
		click(t, m, tag)
		press(m, "\r")
		if len(m.all.tags) != 1 || m.all.tags[0] != tag {
			t.Fatalf("applied %v", m.all.tags)
		}

		// The language picker over a problem.
		press(m, open3sum)
		press(m, "l")
		click(t, m, "Java")
		if m.prob.modal != modalNone || f.langs["3sum"] != "java" {
			t.Fatalf("Java: modal %d, %v", m.prob.modal, f.langs)
		}
		press(m, "l")
		m.prob.langs.FilterInput.Cursor.SetMode(cursor.CursorStatic)
		press(m, "/ru")
		click(t, m, "Rust")
		if m.prob.modal != modalNone || f.langs["3sum"] != "rust" {
			t.Fatalf("Rust from the search: modal %d, %v", m.prob.modal, f.langs)
		}

		// The themes.
		m.openThemes()
		th := themes[3]
		click(t, m, th.Title)
		if m.themes != nil || m.st.T.Name != th.Name || f.theme != th.Name {
			t.Fatalf("theme %q: %q saved %q", th.Name, m.st.T.Name, f.theme)
		}
	}
}

// Only real rows click: not the blank space under the last one, nor the
// headings above them.
func TestClickOnlyRows(t *testing.T) {
	m, _ := listModel(t, 120, 40)
	press(m, "7D") // Easy: the list's last page has blank space under it
	pressKey(m, tea.KeyEnd)
	l := m.all.plist
	last := len(l.VisibleItems()) - l.Paginator.Page*l.Paginator.PerPage - 1
	x, y := cell(t, m.View(), titleStart(shown(l, last).Title))
	clickAt(m, x, y+1)
	clickAt(m, x, y+3)
	_, hy := cell(t, m.View(), "All problems")
	clickAt(m, 10, hy)
	clickAt(m, 10, hy+1)
	if m.prob != nil {
		t.Fatalf("a click off the rows opened %s", m.prob.slug)
	}
	// Companies' column names, a pattern's heading.
	press(m, "6")
	click(t, m, "Amazon")
	click(t, m, "Title")
	press(m, "3")
	click(t, m, "NeetCode 150")
	if m.prob != nil || m.curated[0].focus != 0 {
		t.Fatal("a heading clicked")
	}
}

// Whatever is drawn over a list takes the click: help, the tree card, the
// tag picker, the confirm card, the queue; and the list panel over a page.
func TestClicksUnderOverlaysOnRows(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		at := fmt.Sprintf("%dx%d", sz.w, sz.h)
		for _, c := range []struct {
			name string
			keys string
			set  func(m *Model)
			gone func(m *Model) bool // the overlay closed
		}{
			{name: "help", keys: "?", gone: func(m *Model) bool { return !m.showHelp }},
			{name: "tag picker", keys: "t", gone: func(m *Model) bool { return m.picker == nil }},
			{name: "confirm", set: func(m *Model) { m.confirm = &confirmGiveUp{slug: "3sum"} }, gone: func(m *Model) bool { return m.confirm == nil }},
			{name: "queue", keys: "Q", gone: func(m *Model) bool { return m.queue == nil }},
		} {
			m, _ := listModel(t, sz.w, sz.h)
			press(m, "7")
			// The row's first cells: left of any card.
			_, y := cell(t, m.View(), titleStart(shown(m.all.plist, 5).Title))
			press(m, c.keys)
			if c.set != nil {
				c.set(m)
			}
			m.View()
			clickAt(m, 3, y)
			if m.prob != nil || c.gone(m) {
				t.Errorf("%s %s: a click went through to the row (or closed it)", at, c.name)
			}
		}

		// The tree card over Home's recent rows.
		m, f := adventModel(t, dec23, "off", termenv.Ascii, sz.w, sz.h)
		m.SetProfile(fixtureProfile(f)) // with the recent problems
		f.mouse, m.mouse = true, true
		m.syncMouse()
		_, y := cell(t, m.View(), "Two Sum")
		press(m, "t")
		if !m.advent.overlay {
			t.Fatalf("%s: no tree card", at)
		}
		m.View()
		clickAt(m, 4, y)
		if m.prob != nil {
			t.Errorf("%s: a click went through the tree card", at)
		}

		clickAt(m, 2, y-1)
		press(m, "t") // closed: the row works again
		click(t, m, "Two Sum")
		opened(t, m, "two-sum", at+" after the tree card")

		// The list panel over a problem page: the page's tabs.
		m, _ = listModel(t, sz.w, sz.h)
		press(m, open3sum)
		slug := m.prob.slug
		tx, ty := cell(t, m.View(), "Description")
		press(m, "L")
		m.View()
		clickAt(m, tx, ty)
		if m.prob.slug != slug || m.panel == nil || m.prob.side.tab != tabDesc {
			t.Errorf("%s: a click under the panel reached the page", at)
		}
		// The language picker's rows go when it closes.
		press(m, "Ll")
		lx, ly := cell(t, m.View(), "Java")
		press(m, "\x1b")
		m.View()
		clickAt(m, lx, ly)
		if f := m.o.Backend.(*fakeBackend); f.langs[slug] == "java" {
			t.Errorf("%s: the language picker clicked after it closed", at)
		}
	}
}

// A click on a row through the keys' own path keeps the keys working the
// same: with the mouse on, j and enter still open the row.
func TestRowKeysWithMouseOn(t *testing.T) {
	m, _ := listModel(t, 120, 40)
	press(m, "7jj\r")
	opened(t, m, m.all.plist.VisibleItems()[2].(problemItem).p.Slug, "keys")
	press(m, "q3jl\r")
	opened(t, m, "valid-palindrome", "NeetCode keys")
}
