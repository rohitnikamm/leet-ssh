package tui

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/paginator"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// problemItem is a problem row in a bubbles list.
type problemItem struct{ p leetcode.Problem }

// FilterValue is "15 3Sum", then the tags after a \x1f for #searches.
func (i problemItem) FilterValue() string {
	return i.p.FrontendID + " " + i.p.Title + tagSep + strings.Join(i.p.Tags, tagSep)
}

// tagSep separates the searchable title from the tags in a FilterValue.
const tagSep = "\x1f"

// problemDelegate draws one problem per line:
//
//	▌ ✓   15  3Sum                                   Medium  40%
type problemDelegate struct {
	st       *Styles // the model's, so a theme change shows at once
	showRate bool
	showFreq bool
	starred  func(slug string) bool // a ★ after the title; nil: none
}

func (d problemDelegate) Height() int                         { return 1 }
func (d problemDelegate) Spacing() int                        { return 0 }
func (d problemDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (d problemDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(problemItem)
	if !ok {
		return
	}
	star := d.starred != nil && d.starred(it.p.Slug)
	fmt.Fprint(w, problemRow(*d.st, it.p, m.Width(), index == m.Index(), d.showRate && m.Width() >= 70, d.showFreq, star))
}

func statusIcon(st Styles, status string) string {
	switch status {
	case "ac":
		return st.Good.Render("✓")
	case "notac":
		return st.Warn.Render("◐")
	}
	return st.Faint.Render("·")
}

func problemRow(st Styles, p leetcode.Problem, width int, selected, showRate, showFreq, starred bool) string {
	diffW := 7
	right := st.Difficulty(p.Difficulty).Render(fmt.Sprintf("%-6s", p.Difficulty))
	rightW := diffW
	if showRate {
		right += st.Muted.Render(fmt.Sprintf(" %3.0f%%", p.AcRate))
		rightW += 5
	}
	if showFreq && p.Frequency > 0 {
		right = st.Muted.Render(fmt.Sprintf("%3.0f%% ", p.Frequency)) + right
		rightW += 5
	}
	id := fmt.Sprintf("%5s", p.FrontendID)
	lock := ""
	lockW := 0
	if p.PaidOnly {
		lock = " " + st.Muted.Render("◆")
		lockW = 2
	}
	if starred {
		lock += " " + st.Medium.Render("★")
		lockW += 2
	}
	if p.New && width >= 40 {
		lock += " " + st.Accent.Render("new")
		lockW += 4
	}
	// 2 bar + 2 icon + 5 id + 2 gap + title + lock + 1 gap + right
	titleW := width - 2 - 2 - 5 - 2 - lockW - 1 - rightW
	// A narrow pane: the rate, then the frequency, then the difficulty's
	// word give way so the title keeps 8 columns and the row one line.
	if titleW < 8 && showRate {
		showRate = false
		titleW += 5
	}
	if titleW < 8 && showFreq && p.Frequency > 0 {
		showFreq = false
		titleW += 5
	}
	short := titleW < 8
	if short {
		titleW += diffW - 2
	}
	if showRate || showFreq || short {
		d := fmt.Sprintf("%-6s", p.Difficulty)
		if short {
			d = fmt.Sprintf("%-1.1s", p.Difficulty)
		}
		right = st.Difficulty(p.Difficulty).Render(d)
		if showRate {
			right += st.Muted.Render(fmt.Sprintf(" %3.0f%%", p.AcRate))
		}
		if showFreq && p.Frequency > 0 {
			right = st.Muted.Render(fmt.Sprintf("%3.0f%% ", p.Frequency)) + right
		}
	} else {
		right = st.Difficulty(p.Difficulty).Render(fmt.Sprintf("%-6s", p.Difficulty))
	}
	titleW = max(titleW, 1)
	title := ansi.Truncate(p.Title, titleW, "…")
	pad := strings.Repeat(" ", max(0, titleW-lipgloss.Width(title)))

	bar := "  "
	idS := st.Muted.Render(id)
	titleS := st.Text.Render(title)
	if selected {
		bar = st.Accent.Render("▌ ")
		titleS = st.Bold.Render(title)
		idS = st.Accent.Render(id)
	}
	icon := statusIcon(st, p.Status)
	if p.Queued {
		icon = st.Medium.Render("⧗") // a submit waits to be sent
	}
	return bar + icon + " " + idS + "  " + titleS + lock + pad + " " + right
}

// newProblemList makes a bubbles list of problems with leet's keys and look.
func (m *Model) newProblemList(items []list.Item, w, h int, showRate bool) list.Model {
	st := &m.st
	d := problemDelegate{st: st, showRate: showRate, starred: m.isStarred}
	l := list.New(items, d, w, h)
	styleList(*st, &l)
	return l
}

// styleList applies leet's colours and keys to a bubbles list.
func styleList(st Styles, l *list.Model) {
	l.SetShowTitle(false)
	l.SetShowHelp(false)
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(true)
	l.SetShowFilter(false) // leet draws the filter input itself
	l.DisableQuitKeybindings()
	l.KeyMap.NextPage = key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdn", "next page"))
	l.KeyMap.PrevPage = key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "prev page"))
	l.KeyMap.ShowFullHelp.SetEnabled(false)
	l.KeyMap.CloseFullHelp.SetEnabled(false)

	s := list.DefaultStyles()
	s.TitleBar = st.r.NewStyle()
	s.Title = st.Section
	s.FilterPrompt = st.Accent
	s.FilterCursor = st.Accent
	s.DefaultFilterCharacterMatch = st.r.NewStyle().Underline(true)
	s.StatusBar = st.Muted
	s.StatusEmpty = st.Muted
	s.StatusBarActiveFilter = st.Accent
	s.StatusBarFilterCount = st.Faint
	s.NoItems = st.Muted.PaddingLeft(2)
	s.PaginationStyle = st.r.NewStyle().PaddingLeft(2)
	s.HelpStyle = st.Muted
	s.ActivePaginationDot = st.Accent.SetString("•")
	s.InactivePaginationDot = st.Faint.SetString("•")
	s.ArabicPagination = st.Faint
	s.DividerDot = st.Faint.SetString(" • ")
	l.Styles = s
	l.FilterInput.PromptStyle = st.Accent
	l.FilterInput.Cursor.Style = st.Accent
	l.FilterInput.TextStyle = st.Text
	l.FilterInput.Prompt = "/ "
	l.SetStatusBarItemName("problem", "problems")
	l.Filter = substringFilter
	l.Paginator.Type = paginator.Arabic
}

// substringFilter keeps items containing every word of the search, in any
// order (case-insensitive). LeetCode titles are short, so fuzzy matching finds
// far too much. A word starting with # must match one of the problem's tags
// instead (#dfs, #hash, #two-pointers).
//
// The closest title ranks first: the title (or number) the search names
// exactly, then titles that start with it, then earlier matches in the title,
// then shorter titles, so "reverse linked list" finds 206 before 92 Reverse
// Linked List II, and "two sum" finds 1 before 167 and 653. The problem number
// in front of the title does not count towards where a word matched.
func substringFilter(term string, targets []string) []list.Rank {
	var words, tagWords []string
	for _, w := range strings.Fields(strings.ToLower(term)) {
		if strings.HasPrefix(w, "#") {
			if w = strings.TrimLeft(w, "#"); w != "" {
				tagWords = append(tagWords, w)
			}
			continue
		}
		words = append(words, w)
	}
	phrase := strings.Join(words, " ")
	type score struct{ kind, first, length int }
	var ranks []list.Rank
	var scores []score
	for i, t := range targets {
		main, tagPart, _ := strings.Cut(t, tagSep)
		if !tagsMatch(tagWords, tagPart) {
			continue
		}
		lt := strings.ToLower(main)
		id, title, cut := strings.Cut(lt, " ")
		if !cut || strings.TrimLeft(id, "0123456789") != "" {
			id, title = "", lt
		}
		off := len(lt) - len(title) // where the title starts
		var matched []int
		first := len(title)
		if len(words) == 0 {
			first = 0 // only #tags: keep the list's order
		}
		sc := score{kind: 2, length: len(title)}
		switch {
		case len(words) == 0:
			sc = score{}
		case title == phrase || id != "" && id == phrase:
			sc.kind = 0
		case strings.HasPrefix(title, phrase):
			sc.kind = 1
		}
		ok := true
		for _, w := range words {
			at := strings.Index(lt, w)
			if at < 0 {
				ok = false
				break
			}
			first = min(first, max(at-off, 0))
			for j := 0; j < len([]rune(w)); j++ {
				matched = append(matched, len([]rune(lt[:at]))+j)
			}
		}
		if ok {
			sc.first = first
			ranks = append(ranks, list.Rank{Index: i, MatchedIndexes: matched})
			scores = append(scores, sc)
		}
	}
	idx := make([]int, len(ranks))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		x, y := scores[idx[a]], scores[idx[b]]
		if x.kind != y.kind {
			return x.kind < y.kind
		}
		if x.first != y.first {
			return x.first < y.first
		}
		return x.length < y.length
	})
	out := make([]list.Rank, len(ranks))
	for i, j := range idx {
		out[i] = ranks[j]
	}
	return out
}

// tagsMatch reports whether every #word matches one of the tags in tagPart.
func tagsMatch(words []string, tagPart string) bool {
	if len(words) == 0 {
		return true
	}
	tags := strings.Split(tagPart, tagSep)
	for _, w := range words {
		found := false
		for _, t := range tags {
			if t != "" && tagTermMatches(w, t) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// updateList passes msg to a list. bubbles filters in the background, one
// command per keystroke, and those can finish out of order: results for "tw"
// may land after the ones for "two". So when results arrive, check they are for
// the current search and filter again (synchronously) if not. bubbles also does
// not recount its pages then; SetSize makes it.
func updateList(l *list.Model, msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	*l, cmd = l.Update(msg)
	if _, ok := msg.(list.FilterMatchesMsg); ok {
		if l.FilterState() != list.Unfiltered && l.FilterValue() != "" {
			items := l.Items()
			targets := make([]string, len(items))
			for i, it := range items {
				targets[i] = it.FilterValue()
			}
			if len(substringFilter(l.FilterValue(), targets)) != len(l.VisibleItems()) {
				typing := l.SettingFilter()
				l.SetFilterText(l.FilterValue())
				if typing {
					l.SetFilterState(list.Filtering)
				}
			}
		}
		l.SetSize(l.Width(), l.Height())
	}
	return cmd
}

// filterHead draws the search line for a list that is being filtered.
func filterHead(st Styles, l list.Model) string {
	cursor := ""
	if l.SettingFilter() {
		cursor = st.Accent.Render("▏")
	}
	return st.Accent.Render("/ ") + st.Text.Render(l.FilterValue()) + cursor +
		st.Muted.Render(fmt.Sprintf("   %d found", len(l.VisibleItems())))
}

func problemItems(ps []leetcode.Problem) []list.Item {
	items := make([]list.Item, len(ps))
	for i, p := range ps {
		items[i] = problemItem{p}
	}
	return items
}

// companyItem is a company row.
type companyItem struct{ c leetcode.Company }

func (i companyItem) FilterValue() string { return i.c.Name }

type companyDelegate struct{ st *Styles }

func (d companyDelegate) Height() int                         { return 1 }
func (d companyDelegate) Spacing() int                        { return 0 }
func (d companyDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }
func (d companyDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(companyItem)
	if !ok {
		return
	}
	count := fmt.Sprintf("%d problems", it.c.QuestionCount)
	nameW := m.Width() - 2 - 1 - len(count) - 1
	name := ansi.Truncate(it.c.Name, max(nameW, 6), "…")
	pad := strings.Repeat(" ", max(0, nameW-lipgloss.Width(name)))
	if index == m.Index() {
		fmt.Fprint(w, d.st.Accent.Render("▌ ")+d.st.Bold.Render(name)+pad+" "+d.st.Muted.Render(count))
		return
	}
	fmt.Fprint(w, "  "+d.st.Text.Render(name)+pad+" "+d.st.Faint.Render(count))
}

// bar draws a static progress bar of width w.
func bar(st Styles, done, total, w int) string {
	if w < 1 {
		return ""
	}
	filled := 0
	if total > 0 {
		filled = done * w / total
		if done > 0 && filled == 0 {
			filled = 1
		}
	}
	return st.Accent.Render(strings.Repeat("━", filled)) + st.Faint.Render(strings.Repeat("━", w-filled))
}

// rowHits notes a click region on each row l shows, the page's first row
// at (x, y) in the view's lines and columns. A click selects the row (a
// search being typed is accepted first, so the click is one action) and
// runs enter, the view's own enter. leet's lists draw one line a row with
// no gap, and the regions stop at the last row: the blank space under it
// and the page dots don't click.
func rowHits(h *hits, l *list.Model, x, y int, enter func() tea.Cmd) {
	start, end := l.Paginator.GetSliceBounds(len(l.VisibleItems()))
	for j := 0; j < end-start; j++ {
		i := start + j
		h.click(x, y+j, l.Width(), 1, func() tea.Cmd {
			pickRow(l, i)
			return enter()
		})
	}
}

// pickRow selects row i of what l shows, accepting a search being typed.
func pickRow(l *list.Model, i int) {
	if l.SettingFilter() {
		if l.FilterValue() == "" {
			l.ResetFilter() // "/" and nothing typed: every row, in order
		} else {
			*l, _ = l.Update(tea.KeyMsg{Type: tea.KeyEnter})
		}
	}
	l.Select(i)
}

// linesAt is how many lines s takes wrapped to w columns, as a pane w
// wide draws it.
func linesAt(s string, w int) int {
	return lipgloss.Height(lipgloss.NewStyle().Width(max(w, 1)).Render(s))
}

// cardAt is where overlay puts card over a w×h area: its top-left cell.
func cardAt(card string, w, h int) (int, int) {
	return max((w-min(lipgloss.Width(card), w))/2, 0), max((h-strings.Count(card, "\n")-1)/2, 0)
}
