package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
)

type homeView struct {
	cursor int // selected recent problem

	dialStarted bool // the dials' opening animation has begun
	dialFrame   int  // its frame (dialFrames: done)

	shown []int // the recent problems recentView drew, a line each under its heading
	hits  hits  // their rows and the boxes', as last drawn

	boxHits hits // the boxes (the dials, the lists), in their own lines
}

// cardTab is the tab each of Home's cards opens: All problems, then the
// lists in lists.All's order, which is the curated tabs' order.
var cardTab = []tabID{tabAll, tabNeet, tabBlind, tabStarred}

// noteCard makes a w×ht area of the boxes open card i's tab.
func (h *homeView) noteCard(m *Model, i, x, y, w, ht int) {
	if i < len(cardTab) {
		t := cardTab[i]
		h.boxHits.click(x, y, w, ht, func() tea.Cmd { return m.switchTab(t) })
	}
}

func (h *homeView) recent(m *Model) []leetcode.RecentAC {
	if m.profile == nil || m.profile.Progress == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []leetcode.RecentAC
	for _, r := range m.profile.Progress.Recent {
		if !seen[r.Slug] {
			seen[r.Slug] = true
			out = append(out, r)
		}
	}
	return out
}

func (h *homeView) handleKey(m *Model, msg tea.KeyMsg) tea.Cmd {
	rec := h.recent(m)
	switch msg.String() {
	case "q":
		return tea.Quit
	case "up", "k":
		if h.cursor > 0 {
			h.cursor--
		}
	case "down", "j":
		if h.cursor < len(rec)-1 {
			h.cursor++
		}
	case "t":
		if m.adventOn() {
			if h.treeInline(m) {
				return m.replayTree()
			}
			m.advent.overlay = true
			return nil
		}
	case "enter":
		if h.cursor < len(rec) {
			return func() tea.Msg { return openProblemMsg{rec[h.cursor].Slug, "Home › Recently solved", nil} }
		}
	}
	return nil
}

func greeting(t time.Time) string {
	switch h := t.Hour(); {
	case h < 5:
		return "Up late"
	case h < 12:
		return "Good morning"
	case h < 18:
		return "Good afternoon"
	default:
		return "Good evening"
	}
}

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return t.Format("Jan 2006")
}

// listProgress counts solved problems in a curated list.
func (m *Model) listProgress(l lists.List) (done, total int) {
	for _, s := range l.Slugs() {
		total++
		if m.bySlug[s].Solved() {
			done++
		}
	}
	return
}

func (h *homeView) view(m *Model) string {
	st := m.st
	w, bh := m.w, m.bodyHeight()
	inner := w - 4 // left/right margin of 2
	h.hits, h.shown, h.boxHits = nil, nil, nil

	// Greeting line.
	name := ""
	if m.profile != nil && m.profile.Username != "" {
		name = ", " + m.profile.Username
	}
	greet := st.Title.Render(greeting(m.o.Now())+name) + st.Muted.Render(".")
	streak := ""
	if p := m.progress(); p != nil {
		streak = st.Accent.Render("✶ ") + st.Text.Render(fmt.Sprintf("%d-day streak", p.Streak))
		if p.TotalActiveDays > 0 {
			streak += st.Muted.Render(fmt.Sprintf(" · %d active days", p.TotalActiveDays))
		}
	}
	if n := m.dueCount(); n > 0 {
		rv := st.r.NewStyle().Foreground(st.T.Medium).Bold(true).Render(fmt.Sprintf("↻ Review · %d due", n)) + st.Faint.Render("  ·  ")
		if lipgloss.Width(greet)+lipgloss.Width(rv)+lipgloss.Width(streak)+2 > inner {
			streak = strings.SplitN(streak, " · ", 2)[0]
		}
		if lipgloss.Width(greet)+lipgloss.Width(rv)+lipgloss.Width(streak)+2 <= inner {
			streak = rv + streak
		}
	}
	top := greet + strings.Repeat(" ", max(1, inner-lipgloss.Width(greet)-lipgloss.Width(streak))) + streak

	boxes := h.dials(m, inner, bh-3-1-3)
	if boxes == "" {
		boxes = h.boxes(m, inner)
	}

	used := 2 + lipgloss.Height(boxes) + 1
	// December: the advent tree beside the activity and recent problems
	// when there is room, else a line that t opens it from.
	m.advent.inline = false
	tree, leftW := "", inner
	if m.adventOn() {
		rows := bh - used - 1
		s := treeScale(rows)
		tw, th := treeCardSize(s)
		if inner-tw-2 >= 60 && rows >= th {
			tree = m.treeCard(rows)
			leftW = inner - tw - 2
			m.advent.inline = true
		}
	}
	activity := ""
	if p := m.progress(); p != nil && bh-used >= 9+2+5 {
		activity = h.activityView(m, p, leftW)
		used += lipgloss.Height(activity) + 1
	}
	recentRows := bh - used - 2
	note := ""
	if m.adventOn() && tree == "" {
		note = m.adventLine()
	}
	recent := h.recentView(m, leftW, recentRows, note)

	lower := ""
	if activity != "" {
		lower += activity + "\n\n"
	}
	lower += recent
	if tree != "" {
		lower = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(leftW).Render(lower), "  ", tree)
	}
	out := "\n" + top + "\n\n" + boxes + "\n"
	h.hits = append(h.hits, h.boxHits.moved(2, 3)...) // the margin; under the greeting
	if lower != "" {
		out += "\n" + lower
		// The recent rows: under the boxes and the activity, then the
		// heading; the margin of 2 in.
		y := strings.Count(out, "\n") - strings.Count(lower, "\n") + 1
		if activity != "" {
			y += lipgloss.Height(activity) + 1
		}
		for k, i := range h.shown {
			h.hits.click(2, y+k, leftW, 1, func() tea.Cmd {
				h.cursor = i
				return h.handleKey(m, tea.KeyMsg{Type: tea.KeyEnter})
			})
		}
	}
	return indent(out, 2)
}

// treeInline is whether Home has the tree beside the activity right now.
func (h *homeView) treeInline(m *Model) bool { return m.advent.inline }

// boxes is the plain Solved and Lists boxes: signed out, or while loading.
func (h *homeView) boxes(m *Model, inner int) string {
	st := m.st
	twoCol := inner >= 76
	colW := inner
	if twoCol {
		colW = (inner - 2) / 2
	}
	solved := h.solvedBox(m, colW)
	listsBox := h.listsBox(m, colW)
	var boxes string
	lx, ly := 0, 0
	if twoCol {
		hgt := max(lipgloss.Height(solved), lipgloss.Height(listsBox))
		solved = st.Pane.Width(colW - 2).Height(hgt).Render(solved)
		listsBox = st.Pane.Width(colW - 2).Height(hgt).Render(listsBox)
		boxes = lipgloss.JoinHorizontal(lipgloss.Top, solved, "  ", listsBox)
		lx = lipgloss.Width(solved) + 2
	} else {
		solved = st.Pane.Width(colW - 2).Render(solved)
		listsBox = st.Pane.Width(colW - 2).Render(listsBox)
		boxes = solved + "\n" + listsBox
		ly = lipgloss.Height(solved)
	}
	// Each list's row, under the border and the heading.
	for i := range lists.All() {
		h.noteCard(m, i+1, lx, ly+2+i, lipgloss.Width(listsBox), 1)
	}
	return boxes
}

func (m *Model) progress() *leetcode.Progress {
	if m.profile == nil {
		return nil
	}
	return m.profile.Progress
}

func (h *homeView) solvedBox(m *Model, w int) string {
	st := m.st
	if !m.o.Backend.SignedIn() {
		if src := m.o.Backend.SignInSource(); src != "" {
			return st.Section.Render("Not signed in") + "\n" +
				st.Text.Width(w-4).Render("Browse freely. To run, submit and see your progress, sign in to leetcode.com in "+src+"; leet picks it up from there.") + "\n" +
				st.Muted.Width(w-4).Render("First time: run leet signin in a terminal.")
		}
		return st.Section.Render("Not signed in") + "\n" +
			st.Text.Width(w-4).Render("Browse freely. To run, submit and see your progress, add your LeetCode cookies to") + "\n" +
			st.Accent.Render("~/.config/leet/config.toml") + "\n" +
			st.Muted.Width(w-4).Render("The steps are at the top of that file.")
	}
	p := m.progress()
	if p == nil {
		msg := "Loading your progress…"
		if m.profileErr != nil {
			msg = "Could not load progress: " + m.profileErr.Error()
		}
		return st.Section.Render("Solved") + "\n" + st.Muted.Render(ansi.Truncate(msg, w-4, "…"))
	}
	all := p.Solved["All"]
	totalAll := p.Totals["All"]
	out := st.Section.Render("Solved") + "  " + st.Bold.Render(fmt.Sprint(all)) + st.Muted.Render(fmt.Sprintf(" / %d", totalAll))
	barW := w - 4 - 7 - 12
	for _, d := range []string{"Easy", "Medium", "Hard"} {
		cnt := fmt.Sprintf("%4d", p.Solved[d]) + st.Faint.Render(fmt.Sprintf(" / %-4d", p.Totals[d]))
		out += "\n" + st.Difficulty(d).Render(fmt.Sprintf("%-7s", d)) + diffBar(st, d, p.Solved[d], p.Totals[d], barW) + " " + st.Text.Render(cnt)
	}
	return out
}

func diffBar(st Styles, d string, done, total, w int) string {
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
	return st.Difficulty(d).Render(strings.Repeat("━", filled)) + st.Faint.Render(strings.Repeat("━", w-filled))
}

func (h *homeView) listsBox(m *Model, w int) string {
	st := m.st
	out := st.Section.Render("Lists")
	labelW := 14
	barW := w - 4 - labelW - 10
	for _, l := range lists.All() {
		done, total := m.listProgress(l)
		out += "\n" + st.Text.Render(fmt.Sprintf("%-*s", labelW, l.Name)) + bar(st, done, total, barW) +
			" " + st.Bold.Render(fmt.Sprintf("%3d", done)) + st.Faint.Render(fmt.Sprintf(" / %d", total))
	}
	switch {
	case m.loading && m.loadTotal > 0:
		out += "\n" + st.Muted.Render(fmt.Sprintf("Fetching problems %d/%d ", m.loadDone, m.loadTotal)) + bar(st, m.loadDone, m.loadTotal, max(barW-8, 4))
	case m.loading:
		out += "\n" + st.Muted.Render("Fetching the problem list…")
	case m.loadErr != nil:
		out += "\n" + st.FlashErr.Render(ansi.Truncate("Problem list: "+m.loadErr.Error(), w-4, "…"))
	default:
		out += "\n" + st.Muted.Render(fmt.Sprintf("%d problems on LeetCode", len(m.problems)))
	}
	return out
}

func (h *homeView) recentView(m *Model, w, rows int, note string) string {
	st := m.st
	if rows < 2 {
		return note
	}
	out := st.Section.Render("Recently solved")
	if note != "" {
		out += strings.Repeat(" ", max(w-4-lipgloss.Width(out)-lipgloss.Width(note), 2)) + note
	}
	rec := h.recent(m)
	if !m.o.Backend.SignedIn() {
		return out + "\n" + st.Muted.Render("Sign in to see what you solved lately. Meanwhile: press 3 for NeetCode 150.")
	}
	if len(rec) == 0 {
		return out + "\n" + st.Muted.Render("Nothing yet. Press 3 for NeetCode 150 and start with Arrays & Hashing.")
	}
	if h.cursor >= len(rec) {
		h.cursor = len(rec) - 1
	}
	start := 0
	if h.cursor >= rows-1 {
		start = h.cursor - (rows - 2)
	}
	for i := start; i < len(rec) && i-start < rows-1; i++ {
		r := rec[i]
		h.shown = append(h.shown, i)
		p := m.problem(r.Slug)
		right := st.Difficulty(p.Difficulty).Render(fmt.Sprintf("%-6s", p.Difficulty)) + "  " + st.Muted.Render(fmt.Sprintf("%9s", ago(m.o.Now(), r.At)))
		titleW := w - 4 - lipgloss.Width(right) - 1
		title := ansi.Truncate(r.Title, titleW, "…")
		pad := strings.Repeat(" ", max(0, titleW-lipgloss.Width(title)))
		if i == h.cursor {
			out += "\n" + st.Accent.Render("▌ ") + st.Good.Render("✓ ") + st.Bold.Render(title) + pad + " " + right
		} else {
			out += "\n" + "  " + st.Good.Render("✓ ") + st.Text.Render(title) + pad + " " + right
		}
	}
	return out
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

func heatLevel(n int) int {
	switch {
	case n <= 0:
		return 0
	case n < 3:
		return 1
	case n < 6:
		return 2
	case n < 10:
		return 3
	}
	return 4
}

// activityView is a GitHub-style grid of submissions per day, newest week on the right.
func (h *homeView) activityView(m *Model, p *leetcode.Progress, w int) string {
	st := m.st
	weeks := min((w-6)/2, 52)
	now := m.o.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	// Start on the Monday weeks-1 weeks ago.
	offset := (int(today.Weekday()) + 6) % 7
	start := today.AddDate(0, 0, -offset-7*(weeks-1))
	cells := make([]lipgloss.Style, len(st.T.Heat))
	for i, c := range st.T.Heat {
		cells[i] = st.r.NewStyle().Foreground(c)
	}
	days := []string{"Mon", "   ", "Wed", "   ", "Fri", "   ", "Sun"}
	levels := make([][7]int, weeks)
	total := 0
	for wk := 0; wk < weeks; wk++ {
		for d := 0; d < 7; d++ {
			day := start.AddDate(0, 0, wk*7+d)
			if day.After(today) {
				levels[wk][d] = -1
				continue
			}
			n := p.Calendar[day.Unix()]
			total += n
			levels[wk][d] = heatLevel(n)
		}
	}
	art, pixels := m.heatArt(levels)
	var b strings.Builder
	for d := 0; d < 7; d++ {
		b.WriteString(st.Faint.Render(days[d]) + " ")
		if pixels {
			b.WriteString(art[d])
		} else {
			for wk := 0; wk < weeks; wk++ {
				if lv := levels[wk][d]; lv < 0 {
					b.WriteString("  ")
				} else {
					b.WriteString(cells[lv].Render("■") + " ")
				}
			}
		}
		if d < 6 {
			b.WriteString("\n")
		}
	}
	head := st.Section.Render("Activity") + st.Muted.Render(fmt.Sprintf("  %d submissions in the last %d weeks", total, weeks))
	return head + "\n" + b.String()
}
