package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/state"
)

// A playlist is the list a problem was opened from, as it was filtered
// and sorted then ("Depth-First Search · Easy"): the header shows where in
// it you are, [ and ] walk it, n after an Accepted goes to its next
// unsolved problem, and L opens it in a side panel. It is kept in
// state.json, so ] still works after a restart.

// Sort orders for the panel's ⇅.
var playlistSorts = []string{"", "number", "difficulty", "acceptance"}

func sortLabel(s string) string {
	if s == "" {
		return "list order"
	}
	return s
}

// chipLabel is how a filter shows: Easy, Solved, Depth-First Search, "tree".
func chipLabel(c state.Chip) string {
	if c.Kind == "q" {
		return "“" + c.Value + "”"
	}
	return c.Value
}

// fromList makes the playlist for what a list shows now: its visible
// rows in order, its name and its filters.
func fromList(name, source string, chips []state.Chip, from []string, l list.Model) *state.Playlist {
	p := &state.Playlist{Name: name, Source: source, Chips: chips}
	if source == "company" {
		p.From = from
	}
	if q := strings.TrimSpace(l.FilterValue()); q != "" && l.IsFiltered() {
		p.Chips = append(p.Chips, state.Chip{Kind: "q", Value: q})
	}
	for _, it := range l.VisibleItems() {
		if pi, ok := it.(problemItem); ok {
			p.Slugs = append(p.Slugs, pi.p.Slug)
		}
	}
	return p
}

func tagFilters(tags []string) []state.Chip {
	var out []state.Chip
	for _, t := range tags {
		out = append(out, state.Chip{Kind: "tag", Value: t})
	}
	return out
}

// playlist of the All tab: named for its tags ("Depth-First Search"),
// with difficulty, status and search as chips.
func (a *allView) playlist() *state.Playlist {
	name := "All problems"
	var chips []state.Chip
	if len(a.tags) > 0 {
		name = strings.Join(a.tags, " + ")
	}
	if a.diff > 0 {
		chips = append(chips, state.Chip{Kind: "diff", Value: difficultyFilters[a.diff]})
	}
	if a.status > 0 {
		chips = append(chips, state.Chip{Kind: "status", Value: statusFilters[a.status]})
	}
	p := fromList(name, "all", chips, nil, a.plist)
	if len(a.tags) > 0 { // the name says them, but removing one rebuilds the list
		p.Chips = append(tagFilters(a.tags), p.Chips...)
	}
	return p
}

func (c *curatedView) playlist() *state.Playlist {
	g := c.list.Groups[c.group].Name
	return fromList(c.list.Name+" › "+g, "list:"+c.list.Key+":"+g, tagFilters(c.tags), nil, c.plist)
}

func (c *companiesView) playlist() *state.Playlist {
	var from []string
	for _, p := range c.raw {
		from = append(from, p.Slug)
	}
	return fromList(c.company.Name+" · "+leetcode.Periods[c.period].Label, "company", tagFilters(c.tags), from, c.plist)
}

// visibleChips are the chips the header and panel show (tags that are
// already the playlist's name are not repeated).
func visibleChips(p *state.Playlist) []state.Chip {
	var out []state.Chip
	for _, c := range p.Chips {
		if c.Kind == "tag" && p.Source == "all" {
			continue
		}
		out = append(out, c)
	}
	return out
}

// setPlaylist makes p the current playlist and remembers it.
func (m *Model) setPlaylist(p *state.Playlist) {
	m.playlist = p
	m.o.Backend.SetPlaylist(p)
}

// playlistIndex is slug's place in the playlist (-1: not in it).
func (m *Model) playlistIndex(slug string) int {
	if m.playlist == nil {
		return -1
	}
	for i, s := range m.playlist.Slugs {
		if s == slug {
			return i
		}
	}
	return -1
}

// listGroup finds a curated list's group from a playlist source.
func listGroup(source string) (lists.List, int, bool) {
	rest, ok := strings.CutPrefix(source, "list:")
	if !ok {
		return lists.List{}, 0, false
	}
	key, group, _ := strings.Cut(rest, ":")
	for _, l := range lists.All() {
		if l.Key != key {
			continue
		}
		for i, g := range l.Groups {
			if g.Name == group {
				return l, i, true
			}
		}
	}
	return lists.List{}, 0, false
}

// sourceSlugs is the playlist's list before its filters.
func (m *Model) sourceSlugs(p *state.Playlist) []string {
	switch {
	case p.Source == "all":
		out := make([]string, 0, len(m.problems))
		for _, q := range m.problems {
			out = append(out, q.Slug)
		}
		return out
	case strings.HasPrefix(p.Source, "list:"):
		if l, g, ok := listGroup(p.Source); ok {
			return l.Groups[g].Slugs
		}
	}
	if len(p.From) > 0 {
		return p.From
	}
	return p.Slugs
}

// keepChip reports whether problem q passes filter c.
func keepChip(q leetcode.Problem, c state.Chip) bool {
	switch c.Kind {
	case "diff":
		return q.Difficulty == c.Value
	case "status":
		switch c.Value {
		case "Solved":
			return q.Status == "ac"
		case "Attempted":
			return q.Status == "notac"
		case "To do":
			return q.Status == ""
		}
	case "tag":
		return hasAllTags(q, []string{c.Value})
	case "q":
		return len(substringFilter(c.Value, []string{problemItem{q}.FilterValue()})) == 1
	}
	return true
}

// refilter rebuilds the playlist's problems from its source, chips and
// sort (after a chip is removed or the sort changes).
func (m *Model) refilter(p *state.Playlist) {
	var out []string
	for _, s := range m.sourceSlugs(p) {
		q := m.problem(s)
		keep := true
		for _, c := range p.Chips {
			if !keepChip(q, c) {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, s)
		}
	}
	m.sortSlugs(out, p.Sort)
	p.Slugs = out
}

var diffRank = map[string]int{"Easy": 0, "Medium": 1, "Hard": 2}

func (m *Model) sortSlugs(slugs []string, by string) {
	num := func(s string) int {
		n, err := strconv.Atoi(m.problem(s).FrontendID)
		if err != nil {
			return 1 << 30
		}
		return n
	}
	switch by {
	case "number":
		sort.SliceStable(slugs, func(i, j int) bool { return num(slugs[i]) < num(slugs[j]) })
	case "difficulty":
		sort.SliceStable(slugs, func(i, j int) bool {
			a, b := diffRank[m.problem(slugs[i]).Difficulty], diffRank[m.problem(slugs[j]).Difficulty]
			return a < b || a == b && num(slugs[i]) < num(slugs[j])
		})
	case "acceptance":
		sort.SliceStable(slugs, func(i, j int) bool { return m.problem(slugs[i]).AcRate > m.problem(slugs[j]).AcRate })
	}
}

// stepPlaylist is [ and ]: the problem before or after this one. A
// curated list's section runs on into the next section (and back).
func (m *Model) stepPlaylist(d int) tea.Cmd {
	p := m.playlist
	if m.prob == nil || p == nil {
		return m.setFlash("Open a problem from a list and [ ] walk through it", false)
	}
	i := m.playlistIndex(m.prob.slug)
	if i < 0 {
		return m.setFlash("This problem isn't in "+p.Name+" · L shows that list", false)
	}
	j := i + d
	if j >= 0 && j < len(p.Slugs) {
		return m.openFromPlaylist(p.Slugs[j])
	}
	if l, g, ok := listGroup(p.Source); ok && len(p.Chips) == 0 {
		for g += d; g >= 0 && g < len(l.Groups); g += d {
			if len(l.Groups[g].Slugs) == 0 {
				continue
			}
			np := &state.Playlist{Name: l.Name + " › " + l.Groups[g].Name, Source: "list:" + l.Key + ":" + l.Groups[g].Name, Slugs: append([]string(nil), l.Groups[g].Slugs...)}
			m.setPlaylist(np)
			at := 0
			if d < 0 {
				at = len(np.Slugs) - 1
			}
			return m.openFromPlaylist(np.Slugs[at])
		}
	}
	if d > 0 {
		return m.setFlash("That was the last problem in "+p.Name, false)
	}
	return m.setFlash("That is the first problem in "+p.Name, false)
}

// shuffle is ~ (and ⤨): a random unsolved problem from the playlist.
func (m *Model) shuffle() tea.Cmd {
	p := m.playlist
	if p == nil || len(p.Slugs) == 0 {
		return nil
	}
	var pool []string
	for _, s := range p.Slugs {
		if !m.problem(s).Solved() && (m.prob == nil || s != m.prob.slug) {
			pool = append(pool, s)
		}
	}
	if len(pool) == 0 {
		return m.setFlash("Everything in "+p.Name+" is solved", false)
	}
	return m.openFromPlaylist(pool[m.snow.rng.Intn(len(pool))])
}

// openFromPlaylist opens slug with the playlist's name as its crumb.
func (m *Model) openFromPlaylist(slug string) tea.Cmd {
	crumb := m.playlist.Name
	return func() tea.Msg { return openProblemMsg{slug: slug, crumb: crumb} }
}

// playlistNext is for n after an Accepted when the problem came from a
// playlist that isn't a curated list: solved so far, and the next
// unsolved problem after this one.
func (m *Model) playlistNext(slug string) (done, total int, name, next string) {
	i := m.playlistIndex(slug)
	if i < 0 {
		return 0, 0, "", ""
	}
	p := m.playlist
	for _, s := range p.Slugs {
		if s == slug || m.problem(s).Solved() {
			done++
		}
	}
	for k := 1; k < len(p.Slugs); k++ {
		if s := p.Slugs[(i+k)%len(p.Slugs)]; !m.problem(s).Solved() && s != slug {
			return done, len(p.Slugs), p.Name, s
		}
	}
	return done, len(p.Slugs), p.Name, ""
}

// hit is a clickable span of the header.
type hit struct {
	x0, x1 int
	act    string // "panel", "prev", "next", "shuffle"
}

// playlistCrumb is the header's left side on a problem from a playlist:
//
//	▦ Depth-First Search · Easy ▾   ‹   ›   ⤨   2 / 39
//
// It gives up the position, then ⤨, then cuts the name to fit width.
func (m *Model) playlistCrumb(x0, width int) (string, []hit) {
	p := m.playlist
	i := m.playlistIndex(m.prob.slug)
	st := m.st
	chipBg := lipgloss.Color(mix(m.panelBase(), st.Hex(st.T.Text), 0.10))
	on := func(s lipgloss.Style) lipgloss.Style { return s.Background(chipBg) }
	if m.o.Renderer.ColorProfile() == termenv.Ascii { // no backgrounds
		on = func(s lipgloss.Style) lipgloss.Style { return s }
	}
	label := p.Name
	for _, c := range visibleChips(p) {
		label += " · " + chipLabel(c)
	}
	btn := func(s string) string { return on(st.r.NewStyle().Foreground(st.T.Accent)).Render(" " + s + " ") }
	pos := st.Faint.Render(fmt.Sprintf("%d / %d", i+1, len(p.Slugs)))
	for _, parts := range []int{3, 2, 1, 0} {
		navW := []int{0, 8, 12, 12 + 1 + lipgloss.Width(pos)}[parts]
		room := width - navW - 6 // "▦ " " ▾ " and spaces
		if room < 6 && parts > 0 {
			continue
		}
		name := ansi.Truncate(label, max(room, 1), "…")
		chip := on(st.r.NewStyle().Foreground(st.T.Accent2)).Render(" ▦ ") + on(st.Bold).Render(name) + on(st.Muted).Render(" ▾ ")
		out := chip
		hits := []hit{{x0, x0 + lipgloss.Width(chip), "panel"}}
		x := x0 + lipgloss.Width(chip)
		add := func(s, act string) {
			out += " " + s
			hits = append(hits, hit{x + 1, x + 1 + lipgloss.Width(s), act})
			x += 1 + lipgloss.Width(s)
		}
		if parts >= 1 {
			add(btn("‹"), "prev")
			add(btn("›"), "next")
		}
		if parts >= 2 {
			add(btn("⤨"), "shuffle")
		}
		if parts >= 3 {
			out += " " + pos
		}
		if lipgloss.Width(out) <= width || parts == 0 {
			return ansi.Truncate(out, width, "…"), hits
		}
	}
	return "", nil
}

// panelBase is the theme's raised surface (or a dark grey without one).
func (m *Model) panelBase() string {
	if m.st.T.Panel != "" {
		return m.st.T.Panel
	}
	if m.st.Dark() {
		return "#26221f"
	}
	return "#f2eee9"
}

func (m *Model) pageBase() string {
	if m.st.T.Base != "" {
		return m.st.T.Base
	}
	if m.st.Dark() {
		return "#1b1816"
	}
	return "#fbf8f4"
}

// headerClick handles a click on the header's playlist buttons.
func (m *Model) headerClick(x, y int) (tea.Cmd, bool) {
	if y != 0 {
		return nil, false
	}
	for _, h := range m.hdrHits {
		if x >= h.x0 && x < h.x1 {
			switch h.act {
			case "panel":
				return m.openPanel(), true
			case "prev":
				return m.stepPlaylist(-1), true
			case "next":
				return m.stepPlaylist(1), true
			case "shuffle":
				return m.shuffle(), true
			}
		}
	}
	return nil, false
}
