package tui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/review"
)

// The Review tab: the spaced-repetition deck by pattern, weakest first,
// with what is due. Patterns are NeetCode 150's sections for problems in
// it, else the problem's first LeetCode topic.

var shortTags = map[string]string{
	"Depth-First Search":    "DFS",
	"Breadth-First Search":  "BFS",
	"Dynamic Programming":   "DP",
	"Binary Search Tree":    "BST",
	"Heap (Priority Queue)": "Heap",
}

func shortTag(t string) string {
	if s, ok := shortTags[t]; ok {
		return s
	}
	return t
}

// techniqueTags may name a pattern's style ("Trees · DFS").
var techniqueTags = map[string]bool{
	"Depth-First Search": true, "Breadth-First Search": true, "Union Find": true, "Monotonic Stack": true,
	"Prefix Sum": true, "Greedy": true, "Memoization": true, "Topological Sort": true, "Bit Manipulation": true,
	"Recursion": true, "Divide and Conquer": true, "Sliding Window": true, "Two Pointers": true,
	"Binary Search": true, "Backtracking": true, "Dynamic Programming": true, "Hash Table": true,
	"Heap (Priority Queue)": true, "Trie": true, "Shortest Path": true,
}

var neetSections map[string]string

// patternOf is slug's pattern.
func (m *Model) patternOf(slug string) string {
	if neetSections == nil {
		neetSections = map[string]string{}
		for _, g := range lists.NeetCode150().Groups {
			for _, s := range g.Slugs {
				neetSections[s] = g.Name
			}
		}
	}
	if g, ok := neetSections[slug]; ok {
		return g
	}
	if p := m.problem(slug); len(p.Tags) > 0 {
		return p.Tags[0]
	}
	return "Other"
}

type patternRow struct {
	name   string // the pattern
	label  string // "Trees · DFS"
	cards  []review.Card
	due    int
	memory float64 // average chance of solving now
}

// patternLabel is slug's pattern with its dominant technique.
func (m *Model) patternLabel(slug string) string {
	name := m.patternOf(slug)
	for _, r := range m.reviewPatterns(nil) {
		if r.name == name {
			return r.label
		}
	}
	if t := m.dominantTag(name, []string{slug}); t != "" {
		return name + " · " + t
	}
	return name
}

// dominantTag is the technique tag at least half of slugs carry (not the
// pattern itself), short form.
func (m *Model) dominantTag(pattern string, slugs []string) string {
	n := map[string]int{}
	for _, s := range slugs {
		for _, t := range m.problem(s).Tags {
			if techniqueTags[t] && normTag(t) != normTag(pattern) {
				n[t]++
			}
		}
	}
	best, bn := "", 0
	for t, c := range n {
		if c > bn || c == bn && t < best {
			best, bn = t, c
		}
	}
	if bn == 0 || bn*2 < len(slugs) {
		return ""
	}
	return shortTag(best)
}

// reviewPatterns groups the deck by pattern (only cards with all of tags),
// weakest memory first.
func (m *Model) reviewPatterns(tags []string) []patternRow {
	deck := m.o.Backend.Review()
	now := m.o.Now()
	by := map[string]*patternRow{}
	for _, c := range deck.Cards() {
		if len(tags) > 0 && !hasAllTags(m.problem(c.Slug), tags) {
			continue
		}
		name := m.patternOf(c.Slug)
		r := by[name]
		if r == nil {
			r = &patternRow{name: name}
			by[name] = r
		}
		r.cards = append(r.cards, c)
		if c.DueBy(now) {
			r.due++
		}
		r.memory += deck.Memory(c, now)
	}
	out := make([]patternRow, 0, len(by))
	for _, r := range by {
		r.memory /= float64(len(r.cards))
		var slugs []string
		for _, c := range r.cards {
			slugs = append(slugs, c.Slug)
		}
		r.label = r.name
		if t := m.dominantTag(r.name, slugs); t != "" {
			r.label += " · " + t
		}
		sort.SliceStable(r.cards, func(i, j int) bool { return r.cards[i].Due().Before(r.cards[j].Due()) })
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if math.Abs(out[i].memory-out[j].memory) > 1e-9 {
			return out[i].memory < out[j].memory
		}
		return out[i].name < out[j].name
	})
	return out
}

// dueCount is how many cards are due today.
func (m *Model) dueCount() int {
	n := 0
	now := m.o.Now()
	for _, c := range m.o.Backend.Review().Cards() {
		if c.DueBy(now) {
			n++
		}
	}
	return n
}

type reviewView struct {
	pat, card int // cursors
	focus     int // 0 patterns, 1 cards
	tags      []string
	hits      hits // the patterns and the cards, as last drawn
}

func (r *reviewView) clamp(rows []patternRow) {
	r.pat = max(0, min(r.pat, len(rows)-1))
	if len(rows) == 0 {
		r.card = 0
		return
	}
	r.card = max(0, min(r.card, len(rows[r.pat].cards)-1))
}

func (r *reviewView) selected(m *Model) (review.Card, bool) {
	rows := m.reviewPatterns(r.tags)
	r.clamp(rows)
	if len(rows) == 0 || len(rows[r.pat].cards) == 0 {
		return review.Card{}, false
	}
	return rows[r.pat].cards[r.card], true
}

func (r *reviewView) handleKey(m *Model, msg tea.KeyMsg) tea.Cmd {
	rows := m.reviewPatterns(r.tags)
	r.clamp(rows)
	switch msg.String() {
	case "up", "k":
		if r.focus == 0 {
			r.pat, r.card = max(r.pat-1, 0), 0
		} else {
			r.card = max(r.card-1, 0)
		}
	case "down", "j":
		if r.focus == 0 {
			r.pat, r.card = min(r.pat+1, max(len(rows)-1, 0)), 0
		} else if len(rows) > 0 {
			r.card = min(r.card+1, len(rows[r.pat].cards)-1)
		}
	case "left", "h":
		r.focus = 0
	case "right", "l":
		r.focus = 1
	case "enter":
		if r.focus == 0 {
			r.focus = 1
			return nil
		}
		if c, ok := r.selected(m); ok {
			return m.practice(c.Slug, "Review › "+rows[r.pat].label)
		}
	case "p":
		return m.startSession()
	case "t":
		var ps []leetcode.Problem
		for _, c := range m.o.Backend.Review().Cards() {
			ps = append(ps, m.problem(c.Slug))
		}
		m.picker = newTagPicker(m, "Review", ps, r.tags, func(sel []string) tea.Cmd {
			r.tags, r.pat, r.card = sel, 0, 0
			return nil
		})
	case "T":
		r.tags, r.pat, r.card = nil, 0, 0
	case "q", "esc":
		m.tab = tabHome
	}
	return nil
}

// memoryBar is 8 segments, coloured by how likely you'd solve it today.
func memoryBar(st Styles, p float64) string {
	n := int(math.Round(p * 8))
	c := st.T.Bad
	switch {
	case p >= 0.7:
		c = st.T.Good
	case p >= 0.4:
		c = st.T.Medium
	}
	return st.r.NewStyle().Foreground(c).Render(strings.Repeat("▰", n)) + st.Faint.Render(strings.Repeat("▱", 8-n))
}

func (r *reviewView) view(m *Model) string {
	st := m.st
	w, h := m.w, m.bodyHeight()
	inner := w - 4
	now := m.o.Now()
	deck := m.o.Backend.Review()
	r.hits = nil
	rows := m.reviewPatterns(r.tags)
	r.clamp(rows)
	cards := deck.Cards()

	// Header.
	due, week := 0, 0
	for _, c := range cards {
		if c.DueBy(now) {
			due++
		}
		if !c.Due().After(review.EndOfDay(now.AddDate(0, 0, 6))) {
			week++
		}
	}
	left := st.Title.Render("Review") + "  "
	if due > 0 {
		left += st.r.NewStyle().Foreground(st.T.Medium).Bold(true).Render(fmt.Sprintf("%d due today", due))
	} else {
		left += st.Good.Render("nothing due today")
	}
	left += st.Muted.Render(fmt.Sprintf(" · %d this week · %d in your deck", week, len(cards)))
	right := ""
	if ret, n := deck.Retention(now, 30); n > 0 {
		right = st.Muted.Render("retention ") + st.Good.Bold(true).Render(fmt.Sprintf("%.0f%%", ret*100)) + st.Muted.Render(" last 30 days")
	}
	head := " " + left
	if right != "" && lipgloss.Width(left)+lipgloss.Width(right)+4 <= w-2 {
		head += strings.Repeat(" ", w-2-lipgloss.Width(left)-lipgloss.Width(right)-1) + right
	}
	head = ansi.Truncate(head, w-1, "…")
	if len(r.tags) > 0 {
		head += "\n " + st.Muted.Render("tags: ") + tagChips(st, r.tags, w-10) + st.Faint.Render("  T clears")
	}
	bodyH := h - lipgloss.Height(head) - 1

	if len(cards) == 0 {
		lines := []string{
			st.Title.Render("Your Review deck is empty"),
			"",
			st.Text.Render(ansi.Wordwrap("After an Accepted, rate how hard it was (1-4) and leet brings the problem back when you're likely to forget it, like Anki.", min(inner, 70), " ")),
			"",
			st.Key.Render("d") + st.Muted.Render(" on any problem rates one you solved elsewhere"),
		}
		if n := len(m.unrated()); n > 0 {
			lines = append(lines, st.Key.Render("d")+st.Muted.Render(fmt.Sprintf(" here rates your %d solved problems one by one", n)))
		}
		return head + "\n\n" + lipgloss.Place(w, bodyH, lipgloss.Center, lipgloss.Center, strings.Join(lines, "\n"))
	}

	// Patterns box.
	pw := min(max(inner*38/100, 34), 52)
	stacked := inner < 90
	if stacked {
		pw = w - 2
	}
	nameW := max(pw-4-17, 8)
	plines := []string{st.Faint.Render(fmt.Sprintf("  %-*s %-5s %s", nameW, "pattern", "due", "memory"))}
	patOn := []int{-1} // the pattern on each line, -1 for none
	for i, pr := range rows {
		patOn = append(patOn, i)
		mark := "  "
		name := ansi.Truncate(pr.label, nameW, "…")
		ns := st.Text
		if i == r.pat {
			mark = st.Accent.Render("▌ ")
			ns = st.Bold
		}
		d := st.Faint.Render("·")
		if pr.due > 0 {
			d = st.r.NewStyle().Foreground(st.T.Medium).Bold(true).Render(fmt.Sprint(pr.due))
		}
		dueCol := d + st.Muted.Render(fmt.Sprintf("/%d", len(pr.cards)))
		plines = append(plines, mark+ns.Render(name)+strings.Repeat(" ", nameW-ansi.StringWidth(name)+1)+
			dueCol+strings.Repeat(" ", max(6-lipgloss.Width(dueCol), 1))+memoryBar(st, pr.memory))
	}
	note := append([]string{""}, wrapLines(st.Faint, "memory: how likely you'd solve it today. Weakest come first.", pw-4)...)
	ptitle := "Patterns"
	if r.focus == 0 {
		ptitle = st.Accent.Render(ptitle)
	}

	// Cards box.
	cw := w - 2 - pw - 2
	ch := bodyH
	ph := bodyH
	if stacked {
		cw = w - 2
		ph = min(len(plines)+len(note)+2, max(bodyH/3, 6))
		ch = bodyH - ph
	}
	pr := rows[r.pat]
	titleW := max(cw-4-2-6-18-12, 10)
	clines := []string{st.Faint.Render(fmt.Sprintf("  %-5s %-*s %-18s %s", "#", titleW, "problem", "last felt", "next"))}
	cardOn := []int{-1} // the card on each line, -1 for none
	sel := -1
	for i, c := range pr.cards {
		cardOn = append(cardOn, i)
		p := m.problem(c.Slug)
		dot := st.Faint.Render("○")
		if c.DueBy(now) {
			dot = st.r.NewStyle().Foreground(st.T.Medium).Render("●")
		}
		title := ansi.Truncate(p.Title, titleW, "…")
		ts := st.Text
		if i == r.card && r.focus == 1 {
			ts = st.Bold
			sel = len(clines)
		}
		last := c.Last()
		felt := st.r.NewStyle().Foreground(st.ratingColor(last.Rating)).Bold(true).Render(fmt.Sprintf("%-5s", last.Rating)) +
			st.Muted.Render(" "+fmt.Sprintf("%-12s", ansi.Truncate(review.Ago(last.At, now), 12, "")))
		next := st.Muted.Render(review.Until(c.Due(), now))
		if c.DueBy(now) {
			next = st.r.NewStyle().Foreground(st.T.Medium).Bold(true).Render("due today")
		}
		num := fmt.Sprintf("%-5s", p.FrontendID)
		clines = append(clines, dot+" "+st.Muted.Render(num)+" "+ts.Render(title)+strings.Repeat(" ", titleW-ansi.StringWidth(title)+1)+felt+" "+next)
		if i == r.card && r.focus == 1 {
			var tags []string
			for _, t := range p.Tags {
				tags = append(tags, shortTag(t))
			}
			if len(tags) > 0 {
				clines = append(clines, "        "+st.Muted.Render(ansi.Truncate(strings.Join(tags, " · "), titleW, "…")))
				cardOn = append(cardOn, -1)
			}
		}
	}
	var hints []string
	hints = append(hints, "", st.Faint.Render(strings.Repeat("┄", max(cw-6, 4))), "")
	hints = append(hints, wrapLines(st.Muted, "enter practise it again: a fresh file, your old attempts one key away (A)", cw-4)...)
	if due > 0 {
		hints = append(hints, wrapLines(st.Muted, fmt.Sprintf("p starts a session of the %d due, weakest pattern first", due), cw-4)...)
	}
	// Short windows: the hints go first, then the rows scroll with the cursor.
	if room := ch - 2; len(clines)+len(hints) <= room {
		clines = append(clines, hints...)
	} else if len(clines) > room && room > 1 {
		start := 1
		if sel >= room {
			start = sel - room + 2
		}
		clines = append(clines[:1:1], clines[start:min(start+room-1, len(clines))]...)
		cardOn = append(cardOn[:1:1], cardOn[start:min(start+room-1, len(cardOn))]...)
	}
	ctitle := pr.label
	if pr.due > 0 {
		ctitle += fmt.Sprintf(" · %d due", pr.due)
	}
	if r.focus == 1 {
		ctitle = st.Accent.Render(ctitle)
	}
	if room := ph - 2; len(plines)+len(note) <= room {
		plines = append(plines, note...)
	} else if len(plines) > room && room > 1 {
		start := 1
		if r.pat+1 >= room {
			start = r.pat + 1 - room + 2
		}
		plines = append(plines[:1:1], plines[start:min(start+room-1, len(plines))]...)
		patOn = append(patOn[:1:1], patOn[start:min(start+room-1, len(patOn))]...)
	}
	pbox := titledBox(st, ptitle, plines, pw, ph)
	cbox := titledBox(st, ctitle, clines, cw, ch)
	// The boxes sit under the heading, a column in; their lines start
	// under the title, inside "▏ ".
	top := lipgloss.Height(head)
	px, py, cx, cy := 1, top, 1+pw+2, top
	if stacked {
		cx, cy = 1, top+ph
	}
	for k, i := range patOn {
		if i >= 0 && k < ph-2 {
			r.hits.click(px+2, py+1+k, pw-4, 1, func() tea.Cmd { return r.clickPattern(m, i) })
		}
	}
	for k, i := range cardOn {
		if i >= 0 && k < ch-2 {
			r.hits.click(cx+2, cy+1+k, cw-4, 1, func() tea.Cmd { return r.clickCard(m, i) })
		}
	}
	var body string
	if stacked {
		body = pbox + "\n" + cbox
	} else {
		body = lipgloss.JoinHorizontal(lipgloss.Top, pbox, "  ", cbox)
	}
	return head + "\n" + indentBy(body, 1)
}

// clickPattern picks pattern i as the arrow keys would, then does what
// enter does there: the focus goes to its cards.
func (r *reviewView) clickPattern(m *Model, i int) tea.Cmd {
	r.focus = 0
	if r.pat != i {
		r.pat, r.card = i, 0
	}
	return r.handleKey(m, tea.KeyMsg{Type: tea.KeyEnter})
}

// clickCard picks card i of the pattern and practises it, as enter does.
func (r *reviewView) clickCard(m *Model, i int) tea.Cmd {
	r.focus, r.card = 1, i
	return r.handleKey(m, tea.KeyMsg{Type: tea.KeyEnter})
}

func indentBy(s string, n int) string {
	pad := strings.Repeat(" ", n)
	ls := strings.Split(s, "\n")
	for i := range ls {
		ls[i] = pad + ls[i]
	}
	return strings.Join(ls, "\n")
}

// ---- practising ------------------------------------------------------------------

// practice opens slug with a fresh solution file (the old one kept as an
// attempt) once the question has loaded.
func (m *Model) practice(slug, crumb string) tea.Cmd {
	cmd := m.openProblem(slug, crumb)
	m.prob.fresh = true
	return cmd
}

// session is a run through everything due: p on the Review tab.
type session struct {
	slugs []string
	i     int
	rated bool // the current problem has been rated
}

func (s *session) current() string {
	if s == nil || s.i >= len(s.slugs) {
		return ""
	}
	return s.slugs[s.i]
}

type sessionNextMsg struct{}

func (m *Model) startSession() tea.Cmd {
	var slugs []string
	now := m.o.Now()
	for _, pr := range m.reviewPatterns(m.review.tags) {
		for _, c := range pr.cards {
			if c.DueBy(now) {
				slugs = append(slugs, c.Slug)
			}
		}
	}
	if len(slugs) == 0 {
		return m.setFlash("Nothing is due today", false)
	}
	m.session = &session{slugs: slugs}
	return m.practice(slugs[0], m.sessionCrumb())
}

func (m *Model) sessionCrumb() string {
	return fmt.Sprintf("Review session · %d of %d", m.session.i+1, len(m.session.slugs))
}

// sessionNext moves on a moment after a rating, so the saved line shows.
func (m *Model) sessionNext() tea.Cmd {
	return tea.Tick(1200*time.Millisecond, func(time.Time) tea.Msg { return sessionNextMsg{} })
}

func (m *Model) sessionAdvance() tea.Cmd {
	s := m.session
	if s == nil {
		return nil
	}
	s.i++
	s.rated = false
	if s.i >= len(s.slugs) {
		n := len(s.slugs)
		m.session = nil
		m.closeProblem()
		m.tab = tabReview
		return m.setFlash(fmt.Sprintf("Session done: %d reviewed", n), false)
	}
	return m.practice(s.slugs[s.i], m.sessionCrumb())
}

// confirmGiveUp is the "Rate it Again?" card when leaving a session
// problem unrated.
type confirmGiveUp struct{ slug string }

func (c *confirmGiveUp) view(m *Model) string {
	st := m.st
	p := m.problem(c.slug)
	lines := []string{
		st.Title.Render("Leave " + p.Title + "?"),
		"",
		st.Muted.Render("It isn't rated yet. Giving up usually means Again: it comes back tomorrow."),
		"",
		st.Key.Render("y") + st.KeyDesc.Render(" rate Again and go on") + st.Faint.Render(" · ") +
			st.Key.Render("n") + st.KeyDesc.Render(" leave the session") + st.Faint.Render(" · ") +
			st.Key.Render("esc") + st.KeyDesc.Render(" keep going"),
	}
	cw := min(m.w-4, 80)
	return st.Card.BorderForeground(st.T.Medium).Width(cw - 2).Render(ansi.Wordwrap(strings.Join(lines, "\n"), cw-6, " "))
}

func (c *confirmGiveUp) key(m *Model, msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "y":
		m.confirm = nil
		_, _ = m.o.Backend.Review().Rate(c.slug, review.Again, m.o.Now(), review.Log{Lang: m.o.Backend.Lang(c.slug)})
		return tea.Batch(m.setFlash("Rated Again: back tomorrow", false), m.sessionAdvance())
	case "n":
		m.confirm = nil
		m.session = nil
		m.closeProblem()
		m.tab = tabReview
		return nil
	case "esc", "q":
		m.confirm = nil
	}
	return nil
}

// wrapLines word-wraps text to w columns, one styled string per line.
func wrapLines(style lipgloss.Style, text string, w int) []string {
	var out []string
	for _, l := range strings.Split(ansi.Wordwrap(text, max(w, 8), " "), "\n") {
		out = append(out, style.Render(ansi.Truncate(l, max(w, 8), "…")))
	}
	return out
}
