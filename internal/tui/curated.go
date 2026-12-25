package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
)

// curatedView is NeetCode 150 / Blind 75: patterns on the left, problems on the right.
type curatedView struct {
	m      *Model
	list   lists.List
	group  int
	focus  int           // 0 patterns, 1 problems
	note   func() string // a faint line under the patterns, if any
	gOff   int
	plist  list.Model
	w, h   int
	leftW  int
	rightW int
	tags   []string // only problems with all of these
	empty  string   // said in place of a group with no problems
	hits   hits     // the patterns and the problems, as last drawn
}

func newCuratedView(m *Model, l lists.List) *curatedView {
	c := &curatedView{m: m, list: l}
	c.plist = m.newProblemList(nil, 40, 10, true)
	c.tags = m.o.Backend.TagFilter(c.key())
	c.rebuild()
	return c
}

// key names the list in state.json: "neetcode150", "blind75".
func (c *curatedView) key() string { return strings.ToLower(strings.ReplaceAll(c.list.Name, " ", "")) }

// matches counts the problems in group i that pass the tag filter.
func (c *curatedView) matches(i int) int {
	n := 0
	for _, s := range c.list.Groups[i].Slugs {
		if hasAllTags(c.m.problem(s), c.tags) {
			n++
		}
	}
	return n
}

func (c *curatedView) setTags(sel []string) {
	c.tags = sel
	c.m.o.Backend.SetTagFilter(c.key(), sel)
	c.plist.Select(0)
	c.rebuild()
}

func (c *curatedView) openTags() {
	var ps []leetcode.Problem
	for _, s := range c.list.Slugs() {
		ps = append(ps, c.m.problem(s))
	}
	c.m.picker = newTagPicker(c.m, c.list.Name, ps, c.tags, func(sel []string) tea.Cmd {
		c.setTags(sel)
		return nil
	})
}

// setList puts a changed list in (NeetCode changed who is in it).
func (c *curatedView) setList(l lists.List) {
	name := c.list.Groups[c.group].Name
	c.list = l
	c.group = 0
	for i, g := range l.Groups {
		if g.Name == name {
			c.group = i
		}
	}
	c.gOff = min(c.gOff, max(len(l.Groups)-1, 0))
	c.rebuild()
}

func (c *curatedView) rebuild() {
	g := c.list.Groups[c.group]
	var ps []list.Item
	for _, s := range g.Slugs {
		if p := c.m.problem(s); hasAllTags(p, c.tags) {
			ps = append(ps, problemItem{p})
		}
	}
	idx := c.plist.Index()
	c.plist.SetItems(ps)
	if idx < len(ps) {
		c.plist.Select(idx)
	}
}

func (c *curatedView) resize(w, h int) {
	c.w, c.h = w, h
	c.leftW = 30
	if w >= 110 {
		c.leftW = 36
	}
	c.rightW = w - c.leftW - 1
	// pane borders (2) + padding (2)
	c.plist.SetSize(c.rightW-4, h-3)
}

func (c *curatedView) typing() bool { return c.focus == 1 && c.plist.SettingFilter() }

func (c *curatedView) handleKey(msg tea.KeyMsg) tea.Cmd {
	if c.focus == 0 {
		switch msg.String() {
		case "up", "k":
			if c.group > 0 {
				c.group--
				c.plist.Select(0)
				c.rebuild()
			}
		case "down", "j":
			if c.group < len(c.list.Groups)-1 {
				c.group++
				c.plist.Select(0)
				c.rebuild()
			}
		case "home", "g":
			c.group = 0
			c.rebuild()
		case "end", "G":
			c.group = len(c.list.Groups) - 1
			c.rebuild()
		case "enter", "right", "l":
			c.focus = 1
		case "q", "esc":
			c.m.tab = tabHome
		case "t":
			c.openTags()
		case "T":
			c.setTags(nil)
		case "/":
			c.focus = 1
			var cmd tea.Cmd
			c.plist, cmd = c.plist.Update(msg)
			return cmd
		}
		return nil
	}
	if !c.plist.SettingFilter() {
		switch msg.String() {
		case "enter", "right", "l":
			if it, ok := c.plist.SelectedItem().(problemItem); ok {
				crumb := c.list.Name + " › " + c.list.Groups[c.group].Name
				pl := c.playlist()
				return func() tea.Msg { return openProblemMsg{it.p.Slug, crumb, pl} }
			}
			return nil
		case "left", "h", "q":
			c.plist.ResetFilter()
			c.focus = 0
			return nil
		case "t":
			c.openTags()
			return nil
		case "T":
			c.setTags(nil)
			return nil
		case "esc":
			if c.plist.IsFiltered() {
				break
			}
			c.focus = 0
			return nil
		}
	}
	var cmd tea.Cmd
	c.plist, cmd = c.plist.Update(msg)
	return cmd
}

func (c *curatedView) view() string {
	st := c.m.st
	innerH := c.h - 2
	c.hits = nil

	// Left: patterns with progress.
	var rows []string
	title := st.Section.Render(c.list.Name)
	done, total := c.m.listProgress(c.list)
	rows = append(rows, title+strings.Repeat(" ", max(1, c.leftW-4-lipgloss.Width(title)-7))+st.Muted.Render(fmt.Sprintf("%3d/%-3d", done, total)))
	rows = append(rows, c.m.splitHeader(c.m.countsList(c.list), c.leftW-4))
	visible := innerH - 2
	note := ""
	if c.note != nil {
		note = c.note()
	}
	if note != "" {
		visible = max(visible-2, 1) // a blank line, then the note
	}
	if c.group < c.gOff {
		c.gOff = c.group
	}
	if c.group >= c.gOff+visible {
		c.gOff = c.group - visible + 1
	}
	for i := c.gOff; i < len(c.list.Groups) && i < c.gOff+visible; i++ {
		g := c.list.Groups[i]
		gd := 0
		for _, s := range g.Slugs {
			if c.m.bySlug[s].Solved() {
				gd++
			}
		}
		count := fmt.Sprintf("%d/%d", gd, len(g.Slugs))
		nameW := c.leftW - 4 - 2 - len(count) - 1
		name := ansi.Truncate(g.Name, nameW, "…")
		pad := strings.Repeat(" ", max(0, nameW-lipgloss.Width(name)))
		countS := st.Faint.Render(count)
		if gd == len(g.Slugs) && gd > 0 {
			countS = st.Good.Render(count)
		} else if gd > 0 {
			countS = st.Muted.Render(count)
		}
		// Under the pane's top border, the title and the split bar.
		c.hits.click(2, 3+i-c.gOff, c.leftW-4, 1, func() tea.Cmd { return c.clickGroup(i) })
		if len(c.tags) > 0 && i != c.group {
			if n := c.matches(i); n == 0 {
				rows = append(rows, "  "+st.Faint.Render(name)+pad+" "+st.Faint.Render(count))
				continue
			}
		}
		if i == c.group {
			marker := st.Accent.Render("▌ ")
			if c.focus != 0 {
				marker = st.Muted.Render("▌ ")
			}
			rows = append(rows, marker+st.Bold.Render(name)+pad+" "+countS)
		} else {
			rows = append(rows, "  "+st.Text.Render(name)+pad+" "+countS)
		}
	}
	if note != "" && len(rows)+2 <= innerH {
		rows = append(rows, "", st.Muted.Render(ansi.Truncate(note, c.leftW-4, "…")))
	}
	leftStyle, rightStyle := st.PaneFocused, st.Pane
	if c.focus == 1 {
		leftStyle, rightStyle = st.Pane, st.PaneFocused
	}
	left := leftStyle.Width(c.leftW - 2).Height(innerH).Render(strings.Join(rows, "\n"))

	// Right: problems in the pattern.
	g := c.list.Groups[c.group]
	gd := 0
	for _, s := range g.Slugs {
		if c.m.bySlug[s].Solved() {
			gd++
		}
	}
	head := st.Section.Render(g.Name) + st.Muted.Render(fmt.Sprintf("  %d of %d solved", gd, len(g.Slugs)))
	if lipgloss.Width(head) > c.rightW-4 {
		head = st.Section.Render(g.Name) + st.Muted.Render(fmt.Sprintf("  %d of %d", gd, len(g.Slugs)))
	}
	if len(c.tags) > 0 {
		head = st.Section.Render(g.Name) + st.Muted.Render(fmt.Sprintf("  %d of %d", len(c.plist.Items()), len(g.Slugs)))
		chips := tagChips(st, c.tags, c.rightW-4-lipgloss.Width(head)-2)
		head += spaces(c.rightW-4-lipgloss.Width(head)-lipgloss.Width(chips)) + chips
	}
	if c.plist.FilterState() != list.Unfiltered {
		head = filterHead(st, c.plist)
	}
	if c.m.loading && len(c.m.problems) == 0 {
		head += "  " + c.m.spin.View() + st.Muted.Render(" fetching")
	}
	head = ansi.Truncate(head, max(c.rightW-4, 1), "…") // one line, however narrow
	right := rightStyle.Width(c.rightW - 2).Height(innerH).Render(head + "\n" + c.listBody())
	// The right pane starts after the left one and a space.
	rowHits(&c.hits, &c.plist, c.leftW+1+2, 1+linesAt(head, c.rightW-4), func() tea.Cmd {
		c.focus = 1
		return c.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	})
	return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
}

// clickGroup picks pattern i as the arrow keys would and then does what
// enter does there: the focus goes to its problems.
func (c *curatedView) clickGroup(i int) tea.Cmd {
	if c.focus == 1 {
		c.plist.ResetFilter() // as ← does
		c.focus = 0
	}
	if i != c.group {
		c.group = i
		c.plist.Select(0)
		c.rebuild()
	}
	return c.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
}

// listBody is the list; its filter input is drawn in the heading instead.
func (c *curatedView) listBody() string {
	if c.empty != "" && len(c.list.Groups[c.group].Slugs) == 0 {
		return "\n" + c.m.st.Muted.Render(c.empty)
	}
	return c.plist.View()
}
