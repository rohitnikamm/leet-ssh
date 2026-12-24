package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/state"
)

// The list panel (L) slides over the left of the problem view: the
// playlist the problem came from, to search, filter, sort and jump to the
// next one. Its empty cells let the page beneath show through, faintly;
// its text is solid. Below 100 columns it takes the whole screen.

const (
	panelW     = 44
	panelWideW = 100 // windows at least this wide get the side panel
)

type panelState struct {
	cursor, off int
	query       string
	searching   bool
	hits        hits // the rows, as last drawn
}

func (m *Model) openPanel() tea.Cmd {
	if m.playlist == nil || m.prob == nil {
		return m.setFlash("Open a problem from a list and L shows that list here", false)
	}
	ps := &panelState{}
	m.panel = ps
	if i := m.panelIndex(m.prob.slug); i >= 0 {
		ps.cursor = i
	}
	return nil
}

// panelRows is the playlist as the panel shows it (its search applied).
func (m *Model) panelRows() []string {
	if m.playlist == nil {
		return nil
	}
	q := strings.TrimSpace(m.panel.query)
	if q == "" {
		return m.playlist.Slugs
	}
	var out []string
	for _, s := range m.playlist.Slugs {
		if keepChip(m.problem(s), state.Chip{Kind: "q", Value: q}) {
			out = append(out, s)
		}
	}
	return out
}

func (m *Model) panelIndex(slug string) int {
	for i, s := range m.panelRows() {
		if s == slug {
			return i
		}
	}
	return -1
}

// panelKey handles a key while the panel is open.
func (m *Model) panelKey(msg tea.KeyMsg) tea.Cmd {
	ps := m.panel
	rows := m.panelRows()
	if ps.searching {
		switch msg.Type {
		case tea.KeyEsc, tea.KeyEnter:
			ps.searching = false
		case tea.KeyBackspace:
			if r := []rune(ps.query); len(r) > 0 {
				ps.query = string(r[:len(r)-1])
			}
			ps.cursor, ps.off = 0, 0
		case tea.KeyRunes, tea.KeySpace:
			ps.query += string(msg.Runes)
			if msg.Type == tea.KeySpace {
				ps.query += " "
			}
			ps.cursor, ps.off = 0, 0
		case tea.KeyUp, tea.KeyDown:
			ps.searching = false
			return m.panelKey(msg)
		}
		return nil
	}
	switch msg.String() {
	case "esc", "L", "q":
		if msg.String() == "esc" && ps.query != "" {
			ps.query, ps.cursor, ps.off = "", max(m.playlistIndex(m.prob.slug), 0), 0
			return nil
		}
		m.panel = nil
	case "up", "k":
		ps.cursor = max(ps.cursor-1, 0)
	case "down", "j":
		ps.cursor = min(ps.cursor+1, max(len(rows)-1, 0))
	case "pgup":
		ps.cursor = max(ps.cursor-10, 0)
	case "pgdown":
		ps.cursor = min(ps.cursor+10, max(len(rows)-1, 0))
	case "home", "g":
		ps.cursor = 0
	case "end", "G":
		ps.cursor = max(len(rows)-1, 0)
	case "/":
		ps.searching = true
	case "enter", "right":
		if ps.cursor < len(rows) {
			m.panel = nil
			return m.openFromPlaylist(rows[ps.cursor])
		}
	case "[", "]":
		m.panel = nil
		if msg.String() == "[" {
			return m.stepPlaylist(-1)
		}
		return m.stepPlaylist(1)
	case "~":
		m.panel = nil
		return m.shuffle()
	case "s":
		p := m.playlist
		for i, s := range playlistSorts {
			if s == p.Sort {
				p.Sort = playlistSorts[(i+1)%len(playlistSorts)]
				break
			}
		}
		m.refilter(p)
		m.setPlaylist(p)
		ps.cursor = max(m.panelIndex(m.prob.slug), 0)
		return m.setFlash("Sorted by "+sortLabel(p.Sort), false)
	case "backspace", "x":
		p := m.playlist
		if len(p.Chips) == 0 {
			return nil
		}
		gone := p.Chips[len(p.Chips)-1]
		p.Chips = p.Chips[:len(p.Chips)-1]
		if gone.Kind == "tag" && p.Source == "all" {
			p.Name = "All problems"
			var tags []string
			for _, c := range p.Chips {
				if c.Kind == "tag" {
					tags = append(tags, c.Value)
				}
			}
			if len(tags) > 0 {
				p.Name = strings.Join(tags, " + ")
			}
		}
		m.refilter(p)
		m.setPlaylist(p)
		ps.cursor = max(m.panelIndex(m.prob.slug), 0)
	}
	return nil
}

// clickPanelRow opens row i, as enter does there; a search being typed is
// accepted first, so the click is one action.
func (m *Model) clickPanelRow(i int) tea.Cmd {
	if m.panel.searching {
		m.panelKey(tea.KeyMsg{Type: tea.KeyEnter})
	}
	m.panel.cursor = i
	return m.panelKey(tea.KeyMsg{Type: tea.KeyEnter})
}

// pcell is one cell of the panel: r 0 is empty (the page shows through).
type pcell struct {
	r    rune
	fg   string // #rrggbb, "" the text colour
	bold bool
	bg   string // "" the panel's
}

// panelView draws the panel as w×h cells.
func (m *Model) panelView(w, h int) [][]pcell {
	st := m.st
	grid := make([][]pcell, h)
	for y := range grid {
		grid[y] = make([]pcell, w)
	}
	hex := st.Hex
	text, muted, faint := hex(st.T.Text), hex(st.T.Muted), hex(st.T.Faint)
	accent, accent2 := hex(st.T.Accent), hex(st.T.Accent2)
	raised := mix(m.panelBg(), text, 0.08)
	put := func(x, y int, s, fg string, bold bool, bg string) int {
		if y < 0 || y >= h {
			return x
		}
		for _, r := range s {
			rw := runewidth.RuneWidth(r)
			if x+rw > w || rw == 0 {
				break
			}
			grid[y][x] = pcell{r: r, fg: fg, bold: bold, bg: bg}
			for k := 1; k < rw; k++ {
				grid[y][x+k] = pcell{r: -1, bg: bg} // a wide character's right half
			}
			x += rw
		}
		return x
	}
	fill := func(x0, x1, y int, bg string) {
		for x := max(x0, 0); x < min(x1, w); x++ {
			if grid[y][x].r == 0 {
				grid[y][x] = pcell{r: ' ', bg: bg}
			}
		}
	}
	edge := 0
	if w < m.w {
		edge = 1 // the right edge line
		for y := 0; y < h; y++ {
			grid[y][w-1] = pcell{r: '▕', fg: faint}
		}
	}
	inner := w - edge
	p := m.playlist
	rows := m.panelRows()
	ps := m.panel

	// The list's name and size.
	count := fmt.Sprintf("%d questions", len(p.Slugs))
	if len(p.Slugs) == 1 {
		count = "1 question"
	}
	x := put(2, 1, "▦ ", accent2, false, "")
	put(x, 1, ansi.Truncate(p.Name, max(inner-6-len(count)-2, 4), "…"), text, true, "")
	put(inner-2-len(count), 1, count, faint, false, "")

	// The search box, the filter chips and the sort.
	var chips []string
	for _, c := range visibleChips(p) {
		chips = append(chips, " "+chipLabel(c)+" ✕ ")
	}
	sortS := "⇅"
	if p.Sort != "" {
		sortS = "⇅ " + p.Sort
	}
	right := inner - 2 - lipgloss.Width(sortS)
	put(right, 3, sortS, muted, false, "")
	cx := right - 1
	for i := len(chips) - 1; i >= 0; i-- {
		cw := lipgloss.Width(chips[i])
		if cx-cw < 2+14 {
			put(cx-3, 3, "+"+strconv.Itoa(i+1), muted, false, raised)
			cx -= 4
			break
		}
		cx -= cw
		put(cx, 3, chips[i], hex(st.T.Easy), false, raised)
		cx--
	}
	boxW := cx - 2
	box := " / search questions"
	fg := faint
	if ps.query != "" || ps.searching {
		box = " / " + ps.query
		fg = text
		if ps.searching {
			box += "▏"
		}
	}
	put(2, 3, ansi.Truncate(box, boxW, "…"), fg, false, raised)
	fill(2, 2+boxW, 3, raised)

	// The problems.
	top, foot := 5, h-4
	room := max(foot-top, 1)
	if ps.cursor < ps.off {
		ps.off = ps.cursor
	}
	if ps.cursor >= ps.off+room {
		ps.off = ps.cursor - room + 1
	}
	ps.off = max(min(ps.off, max(len(rows)-room, 0)), 0)
	more := len(rows) - ps.off - room
	shown := room
	if more > 0 {
		shown = room - 1
		if ps.cursor >= ps.off+shown {
			ps.off++
			more = len(rows) - ps.off - room
			if more <= 0 {
				shown = room
			}
		}
	}
	premium := m.profile != nil && m.profile.Premium
	cur := ""
	if m.prob != nil {
		cur = m.prob.slug
	}
	due := map[string]bool{}
	now := m.o.Now()
	for _, c := range m.o.Backend.Review().Cards() {
		if c.DueBy(now) {
			due[c.Slug] = true
		}
	}
	numW := 4
	ps.hits = nil
	for k := 0; k < shown && ps.off+k < len(rows); k++ {
		y := top + k
		s := rows[ps.off+k]
		i := ps.off + k
		ps.hits.click(1, y, inner-2, 1, func() tea.Cmd { return m.clickPanelRow(i) })
		q := m.problem(s)
		selected := ps.off+k == ps.cursor
		bg := ""
		if selected {
			bg = mix(m.panelBg(), text, 0.10)
			fill(1, inner-1, y, bg)
			put(1, y, "▎", accent, false, bg)
		}
		mark, mc := " ", faint
		locked := q.PaidOnly && !premium
		switch {
		case s == cur:
			mark, mc = "▶", accent
		case q.Solved():
			mark, mc = "✓", hex(st.T.Good)
		case due[s]:
			mark, mc = "↻", accent2
		case locked:
			mark, mc = "⚿", hex(st.T.Medium)
		}
		put(2, y, mark, mc, true, bg)
		tc := text
		switch {
		case locked:
			tc = faint
		case q.Solved() && s != cur:
			tc = muted
		}
		num := fmt.Sprintf("%*s.", numW, q.FrontendID)
		x := put(4, y, num, muted, false, bg)
		diffW := 9 // "● Medium" and a space
		title := q.Title
		if title == "" {
			title = s
		}
		put(x+1, y, ansi.Truncate(title, max(inner-2-diffW-x-1, 4), "…"), tc, s == cur || selected, bg)
		if q.Difficulty != "" {
			dc := hex(map[string]lipgloss.AdaptiveColor{"Easy": st.T.Easy, "Medium": st.T.Medium, "Hard": st.T.Hard}[q.Difficulty])
			dx := put(inner-1-diffW, y, "●", mix(dc, m.panelBg(), 0.35), false, bg)
			put(dx+1, y, q.Difficulty, muted, false, bg)
		}
	}
	if more > 0 {
		put(4, top+shown, fmt.Sprintf("⋮ %d more", more), faint, false, "")
	}
	if len(rows) == 0 {
		put(4, top, "nothing matches “"+strings.TrimSpace(ps.query)+"”", muted, false, "")
	}

	// The legend and the keys.
	put(2, h-3, ansi.Truncate("✓ solved  ↻ due for review  ⚿ Premium", inner-3, ""), faint, false, "")
	keys := [][2]string{{"enter", "open"}, {"[ ]", "prev/next"}, {"L", "close"}, {"/", "search"}, {"s", "sort"}}
	if len(visibleChips(p)) > 0 {
		keys = append(keys, [2]string{"x", "drop filter"})
	}
	kx := 2
	for _, k := range keys {
		need := lipgloss.Width(k[0]) + 1 + lipgloss.Width(k[1]) + 2
		if kx+need > inner {
			break
		}
		kx = put(kx, h-2, k[0], accent, true, "")
		kx = put(kx+1, h-2, k[1], muted, false, "") + 2
	}
	return grid
}

// panelBg is the panel's surface: the raised colour, a little toward the
// page.
func (m *Model) panelBg() string { return mix(m.panelBase(), m.pageBase(), 0.15) }

// ucell is a cell of the page under the panel: its character and colour.
type ucell struct {
	r  rune // ' ' blank (or a cell that can't show through)
	fg string
}

// pageCells reads w cells of an ANSI line: each character and its
// foreground colour (true colour and 256-colour codes; "" otherwise).
func pageCells(line string, w int) []ucell {
	out := make([]ucell, w)
	for i := range out {
		out[i].r = ' '
	}
	fg := ""
	col := 0
	for i := 0; i < len(line) && col < w; {
		if line[i] == 0x1b && i+1 < len(line) {
			j := escEnd(line, i)
			seq := line[i:j]
			if strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m") {
				fg = sgrForeground(seq[2:len(seq)-1], fg)
			}
			i = j
			continue
		}
		r, n := utf8.DecodeRuneInString(line[i:])
		i += n
		rw := runewidth.RuneWidth(r)
		if rw == 0 {
			continue
		}
		if rw == 1 && unicode.IsPrint(r) && !unicode.Is(unicode.Co, r) && r < 0xF0000 {
			out[col] = ucell{r, fg}
		}
		col += rw
	}
	return out
}

// sgrForeground follows the foreground colour through SGR parameters.
func sgrForeground(params, fg string) string {
	ps := strings.Split(params, ";")
	for k := 0; k < len(ps); k++ {
		switch ps[k] {
		case "", "0", "39":
			fg = ""
		case "38":
			if k+4 < len(ps) && ps[k+1] == "2" {
				r, _ := strconv.Atoi(ps[k+2])
				g, _ := strconv.Atoi(ps[k+3])
				b, _ := strconv.Atoi(ps[k+4])
				fg = fmt.Sprintf("#%02x%02x%02x", r, g, b)
				k += 4
			} else if k+2 < len(ps) && ps[k+1] == "5" {
				n, _ := strconv.Atoi(ps[k+2])
				fg = xterm256(n)
				k += 2
			}
		}
	}
	return fg
}

// xterm256 is the colour of a 256-colour palette entry (the 16 system
// colours as xterm draws them).
func xterm256(n int) string {
	sys := []string{"#000000", "#cd0000", "#00cd00", "#cdcd00", "#0000ee", "#cd00cd", "#00cdcd", "#e5e5e5",
		"#7f7f7f", "#ff0000", "#00ff00", "#ffff00", "#5c5cff", "#ff00ff", "#00ffff", "#ffffff"}
	switch {
	case n < 16:
		return sys[max(n, 0)]
	case n < 232:
		n -= 16
		lv := func(v int) int {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		return fmt.Sprintf("#%02x%02x%02x", lv(n/36), lv(n/6%6), lv(n%6))
	case n < 256:
		v := 8 + (n-232)*10
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
	return ""
}

// frostStrength is how far the blurred page tints the frosted panel where
// the page is densest.
const frostStrength = 0.22

// panelOverlay lays the panel over the body's left side (or all of it). The
// panel is solid: no page text shows through it. With panel_backdrop =
// "frosted" the page's colours glow faintly through its empty cells,
// blurred over a few cells each way, so the page reads as soft patches of
// colour and never as text.
// panelRowUsed says whether a panel row holds anything: a character or a
// background of its own (the cursor row, the search box). The edge line
// down its right side doesn't count.
func panelRowUsed(row []pcell) bool {
	for x, c := range row {
		if x == len(row)-1 && c.r == '▕' {
			continue
		}
		if c.r != 0 || c.bg != "" {
			return true
		}
	}
	return false
}

func (m *Model) panelOverlay(body string, w, h int) string {
	pw := panelW
	if w < panelWideW {
		pw = w
	}
	grid := m.panelView(pw, h)
	lines := strings.Split(body, "\n")
	plain := m.o.Renderer.ColorProfile() == termenv.Ascii
	bgHex := m.panelBg()
	text := m.st.Hex(m.st.T.Text)
	var frost [][]string
	if m.frosted && !plain {
		frost = frostCells(lines, pw, h, bgHex, text)
	}
	for y := 0; y < h && y < len(lines); y++ {
		var b strings.Builder
		var run []rune
		var runStyle lipgloss.Style
		runKey := ""
		flush := func() {
			if len(run) > 0 {
				b.WriteString(runStyle.Render(string(run)))
				run = run[:0]
			}
		}
		for x := 0; x < pw; x++ {
			c := grid[y][x]
			if c.r == -1 {
				continue
			}
			bg := c.bg
			if bg == "" {
				bg = bgHex
				if frost != nil && x < pw-1 {
					bg = frost[y][x]
				}
			}
			r, fg, bold := c.r, c.fg, c.bold
			if r == 0 {
				r, fg = ' ', ""
			}
			if fg == "" {
				fg = text
			}
			key := fg + bg + strconv.FormatBool(bold)
			if key != runKey {
				flush()
				runKey = key
				runStyle = m.st.r.NewStyle().Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(bg)).Bold(bold)
				if plain {
					runStyle = m.st.r.NewStyle().Bold(bold)
				}
			}
			run = append(run, r)
		}
		flush()
		rest := ""
		if pw < w {
			rest = ansi.TruncateLeft(lines[y], pw, "")
			if !plain {
				rest = "\x1b[0m" + rest
			}
		}
		lines[y] = b.String() + rest
	}
	return strings.Join(lines, "\n")
}

// frostCells blurs the page under the panel into a background colour for
// each cell: the average colour of the text within 3 columns and 1 row,
// tinting the panel in proportion to how much text is there.
func frostCells(lines []string, pw, h int, bgHex, text string) [][]string {
	const rx, ry = 3, 1
	ink := make([][][3]int, h)
	has := make([][]bool, h)
	for y := 0; y < h; y++ {
		ink[y] = make([][3]int, pw)
		has[y] = make([]bool, pw)
		if y >= len(lines) {
			continue
		}
		for x, c := range pageCells(lines[y], pw) {
			if c.r == ' ' {
				continue
			}
			fg := c.fg
			if fg == "" {
				fg = text
			}
			ink[y][x], has[y][x] = rgb(fg), true
		}
	}
	out := make([][]string, h)
	for y := 0; y < h; y++ {
		out[y] = make([]string, pw)
		for x := 0; x < pw; x++ {
			var sum [3]int
			n, total := 0, 0
			for dy := -ry; dy <= ry; dy++ {
				for dx := -rx; dx <= rx; dx++ {
					yy, xx := y+dy, x+dx
					if yy < 0 || yy >= h || xx < 0 || xx >= pw {
						continue
					}
					total++
					if has[yy][xx] {
						n++
						for i := range sum {
							sum[i] += ink[yy][xx][i]
						}
					}
				}
			}
			if n == 0 {
				out[y][x] = bgHex
				continue
			}
			avg := fmt.Sprintf("#%02x%02x%02x", sum[0]/n, sum[1]/n, sum[2]/n)
			out[y][x] = mix(bgHex, avg, frostStrength*float64(n)/float64(total))
		}
	}
	return out
}
