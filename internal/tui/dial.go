package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/rohitnikamm/leet/internal/lists"
)

// Progress dials. On Home, each of All problems, NeetCode 150 and Blind 75
// gets a 270° gauge drawn in quadrant blocks (four dots per cell): one arc
// per difficulty, its length the share of problems at that difficulty, lit
// as far as you have solved, with the count in big digits in the middle.
// Where there is no room for a gauge the same numbers make a split bar:
// one bar in three parts, Easy, Medium and Hard.

type diffCount struct {
	name          string
	solved, total int
	c             Color
}

// countsAll is the profile's solved and total counts.
func (m *Model) countsAll() []diffCount {
	p := m.progress()
	if p == nil {
		return nil
	}
	t := m.st.T
	return []diffCount{
		{"Easy", p.Solved["Easy"], p.Totals["Easy"], t.Easy},
		{"Medium", p.Solved["Medium"], p.Totals["Medium"], t.Medium},
		{"Hard", p.Solved["Hard"], p.Totals["Hard"], t.Hard},
	}
}

// countsOf counts the problems in slugs by difficulty.
func (m *Model) countsOf(slugs []string) []diffCount {
	t := m.st.T
	out := []diffCount{{name: "Easy", c: t.Easy}, {name: "Medium", c: t.Medium}, {name: "Hard", c: t.Hard}}
	for _, s := range slugs {
		p := m.problem(s)
		for i := range out {
			if out[i].name == p.Difficulty {
				out[i].total++
				if m.bySlug[s].Solved() {
					out[i].solved++
				}
			}
		}
	}
	return out
}

func (m *Model) countsList(l lists.List) []diffCount { return m.countsOf(l.Slugs()) }

func sums(cs []diffCount) (solved, total int) {
	for _, c := range cs {
		solved += c.solved
		total += c.total
	}
	return
}

// scaled is cs with the solved counts at fraction f of the way up (the
// opening animation).
func scaled(cs []diffCount, f float64) []diffCount {
	if f >= 1 {
		return cs
	}
	out := append([]diffCount(nil), cs...)
	for i := range out {
		out[i].solved = int(math.Round(float64(out[i].solved) * f))
	}
	return out
}

// dimmed is c faded toward the theme's background: the unlit part of an arc.
func dimmed(t Theme, c Color, f float64) Color {
	light, dark := t.Base, t.Base
	if t.Name == "leet" {
		light = "#FAF7F2"
	}
	return Color{Light: mix(light, c.Light, f), Dark: mix(dark, c.Dark, f)}
}

type dcell struct {
	ch   rune
	c    Color
	bold bool
}

const quads = " ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█"

type arcSeg struct {
	lo, hi float64 // radians, counter-clockwise from +x
	color  func(a float64) Color
}

// ring draws arcs of a circle of radius r (in cell widths; a cell is two
// widths tall) into a w×h grid, a quadrant block per cell.
func ring(grid [][]dcell, segs []arcSeg, r, thick float64) {
	h := len(grid)
	if h == 0 {
		return
	}
	w := len(grid[0])
	cx, cy := float64(w)/2, float64(h)/2
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			bits := 0
			votes := map[Color]int{}
			for q, d := range [4][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				fx := float64(col) + d[0]*0.5 + 0.25 - cx
				fy := (cy - (float64(row) + d[1]*0.5 + 0.25)) * 2
				if math.Abs(math.Hypot(fx, fy)-r) > thick/2 {
					continue
				}
				a := math.Atan2(fy, fx)
			seg:
				for _, s := range segs {
					for k := -2; k <= 2; k++ {
						aa := a + float64(k)*2*math.Pi
						if s.lo <= aa && aa <= s.hi {
							bits |= 1 << q
							votes[s.color(aa)]++
							break seg
						}
					}
				}
			}
			if bits == 0 {
				continue
			}
			best, n := Color{}, -1
			for c, v := range votes {
				if v > n || v == n && c.Dark < best.Dark {
					best, n = c, v
				}
			}
			grid[row][col] = dcell{ch: []rune(quads)[bits], c: best}
		}
	}
}

// gaugeSegs lays the difficulties along the arc from start, clockwise.
func gaugeSegs(t Theme, cs []diffCount, start, sweep, gap float64) []arcSeg {
	_, tot := sums(cs)
	if tot == 0 {
		return nil
	}
	usable := sweep - gap*float64(len(cs)-1)
	a := start
	var out []arcSeg
	for _, c := range cs {
		if c.total == 0 {
			continue
		}
		span := usable * float64(c.total) / float64(tot)
		a0, a1 := a, a-span
		cut := a0 - span*float64(c.solved)/float64(c.total)
		if c.solved > 0 && a0-cut < 4*math.Pi/180 { // always a sliver when > 0
			cut = a0 - 4*math.Pi/180
		}
		lit, dim := c.c, dimmed(t, c.c, 0.30)
		out = append(out, arcSeg{lo: a1, hi: a0, color: func(aa float64) Color {
			if aa >= cut {
				return lit
			}
			return dim
		}})
		a -= span + gap
	}
	return out
}

var bigDigits = map[rune][3]string{
	'0': {"█▀█", "█ █", "▀▀▀"}, '1': {"▀█ ", " █ ", "▀▀▀"}, '2': {"▀▀█", "█▀▀", "▀▀▀"},
	'3': {"▀▀█", " ▀█", "▀▀▀"}, '4': {"█ █", "▀▀█", "  ▀"}, '5': {"█▀▀", "▀▀█", "▀▀▀"},
	'6': {"█▀▀", "█▀█", "▀▀▀"}, '7': {"▀▀█", "  █", "  ▀"}, '8': {"█▀█", "█▀█", "▀▀▀"},
	'9': {"█▀█", "▀▀█", "▀▀▀"},
}

func put(grid [][]dcell, x, y int, s string, c Color, bold bool) {
	if y < 0 || y >= len(grid) {
		return
	}
	for i, r := range []rune(s) {
		if x+i >= 0 && x+i < len(grid[y]) {
			grid[y][x+i] = dcell{ch: r, c: c, bold: bold}
		}
	}
}

// gauge is the dial, w×h cells.
func gauge(st Styles, cs []diffCount, w, h int) []string {
	grid := make([][]dcell, h)
	for i := range grid {
		grid[i] = make([]dcell, w)
	}
	r := math.Min(float64(w)/2, float64(h)) - 0.8
	ring(grid, gaugeSegs(st.T, cs, 225*math.Pi/180, 270*math.Pi/180, 8*math.Pi/180), r, 1.8)
	solved, total := sums(cs)
	n := fmt.Sprint(solved)
	if len(n)*4-1 > w-6 { // too many digits for big ones
		put(grid, w/2-len(n)/2, h/2-1, n, st.T.Text, true)
	} else {
		x := w/2 - (len(n)*4-1)/2
		for i, d := range n {
			for row := 0; row < 3; row++ {
				put(grid, x+i*4, h/2-2+row, bigDigits[d][row], st.T.Text, true)
			}
		}
	}
	sub := fmt.Sprintf("/%d", total)
	put(grid, w/2-len(sub)/2, h/2+1, sub, st.T.Muted, false)
	put(grid, w/2-3, h/2+2, "Solved", st.T.Muted, false)
	return renderCells(st, grid)
}

// renderCells styles runs of same-coloured cells together.
func renderCells(st Styles, grid [][]dcell) []string {
	out := make([]string, len(grid))
	for y, row := range grid {
		var b strings.Builder
		for x := 0; x < len(row); {
			c := row[x]
			if c.ch == 0 {
				b.WriteByte(' ')
				x++
				continue
			}
			j := x
			var run []rune
			for j < len(row) && row[j].ch != 0 && row[j].c == c.c && row[j].bold == c.bold {
				run = append(run, row[j].ch)
				j++
			}
			s := st.r.NewStyle().Foreground(c.c)
			if c.bold {
				s = s.Bold(true)
			}
			b.WriteString(s.Render(string(run)))
			x = j
		}
		out[y] = b.String()
	}
	return out
}

// legend is the Easy/Medium/Hard counts beside a gauge.
func legend(st Styles, cs []diffCount) []string {
	nw := 0
	for _, c := range cs {
		nw = max(nw, len(fmt.Sprint(c.solved)))
	}
	var out []string
	for i, c := range cs {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, st.r.NewStyle().Foreground(c.c).Bold(true).Render(fmt.Sprintf("%-8s", c.name))+
			st.Bold.Render(fmt.Sprintf("%*d", nw+1, c.solved))+st.Muted.Render(fmt.Sprintf("/%d", c.total)))
	}
	return out
}

// splitBar is one bar in three parts sized by the totals, each lit as far as
// solved, with the names and counts under it when labels is set.
func splitBar(st Styles, cs []diffCount, w int, labels bool) []string {
	_, tot := sums(cs)
	if tot == 0 || w < 3*4+2 {
		return []string{st.Faint.Render(strings.Repeat("━", max(w, 0)))}
	}
	gaps := len(cs) - 1
	ws := make([]int, len(cs))
	rest := w - gaps
	for i, c := range cs {
		ws[i] = max(4, rest*c.total/tot)
	}
	sum := 0
	for _, x := range ws {
		sum += x
	}
	big := 0
	for i := range ws {
		if ws[i] > ws[big] {
			big = i
		}
	}
	ws[big] += rest - sum
	var bar, names, counts strings.Builder
	for i, c := range cs {
		if i > 0 {
			bar.WriteString(" ")
			names.WriteString(" ")
			counts.WriteString(" ")
		}
		fill := 0
		if c.total > 0 {
			fill = int(math.Round(float64(ws[i]) * float64(c.solved) / float64(c.total)))
			if c.solved > 0 && fill == 0 {
				fill = 1
			}
		}
		lit := st.r.NewStyle().Foreground(c.c)
		bar.WriteString(lit.Render(strings.Repeat("█", fill)) + st.r.NewStyle().Foreground(dimmed(st.T, c.c, 0.28)).Render(strings.Repeat("█", ws[i]-fill)))
		name := ansi.Truncate(c.name, ws[i], "")
		names.WriteString(lit.Bold(true).Render(name) + strings.Repeat(" ", ws[i]-lipgloss.Width(name)))
		cnt := ansi.Truncate(fmt.Sprintf("%d/%d", c.solved, c.total), ws[i], "")
		counts.WriteString(st.Text.Render(cnt) + strings.Repeat(" ", ws[i]-lipgloss.Width(cnt)))
	}
	if !labels {
		return []string{bar.String()}
	}
	return []string{bar.String(), names.String(), counts.String()}
}

// titledBox draws a rounded box w wide with the title set in its top edge
// and the lines inside, padded to h lines (0: as many as there are).
func titledBox(st Styles, title string, lines []string, w, h int) string {
	bc := st.r.NewStyle().Foreground(st.T.Border)
	title = ansi.Truncate(title, max(w-6, 1), "…")
	top := bc.Render("▁▁") + " " + st.Bold.Render(title) + " " + bc.Render(strings.Repeat("▁", max(w-4-lipgloss.Width(title), 0)))
	for len(lines) < h-2 {
		lines = append(lines, "")
	}
	if h > 2 && len(lines) > h-2 {
		lines = lines[:h-2]
	}
	out := []string{top}
	for _, l := range lines {
		l = ansi.Truncate(l, w-4, "")
		out = append(out, bc.Render("▏ ")+l+strings.Repeat(" ", max(w-4-lipgloss.Width(l), 0))+bc.Render(" ▕"))
	}
	out = append(out, bc.Render(strings.Repeat("▔", w)))
	return strings.Join(out, "\n")
}

func vcenter(lines []string, h int) []string {
	top := max(0, (h-len(lines))/2)
	out := make([]string, top, h)
	out = append(out, lines...)
	for len(out) < h {
		out = append(out, "")
	}
	return out
}

func besideLines(a, b []string, gap int) []string {
	wa := 0
	for _, l := range a {
		wa = max(wa, lipgloss.Width(l))
	}
	n := max(len(a), len(b))
	out := make([]string, n)
	for i := 0; i < n; i++ {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		out[i] = x + strings.Repeat(" ", wa-lipgloss.Width(x)+gap) + y
	}
	return out
}

// gaugeCard is a titled box with the legend and the gauge (the slot'th
// on screen: pixel art in kitty terminals).
func (m *Model) gaugeCard(slot int, title string, cs []diffCount, w, gw, gh int) string {
	st := m.st
	g, ok := m.dialArt(slot, cs, gw, gh)
	if !ok {
		g = gauge(st, cs, gw, gh)
	}
	lg := legend(st, cs)
	lw := 0
	for _, l := range lg {
		lw = max(lw, lipgloss.Width(l))
	}
	gap := max(2, w-4-lw-gw-1)
	return titledBox(st, title, besideLines(vcenter(lg, gh), g, gap), w, gh+2)
}

// splitCard is a titled box with "N / T solved" and a split bar.
func splitCard(st Styles, title string, cs []diffCount, w, h int) string {
	solved, total := sums(cs)
	head := st.Bold.Render(fmt.Sprint(solved)) + st.Muted.Render(fmt.Sprintf(" / %d solved", total))
	lines := []string{head}
	if h-2 >= 6 {
		lines = append(lines, "")
	}
	lines = append(lines, splitBar(st, cs, w-4, true)...)
	return titledBox(st, title, lines, w, h)
}

// The opening animation: the arcs sweep up from nothing and the numbers
// count up, over about 400 ms, the first time Home shows your progress.

const dialFrames = 12

type dialTickMsg struct{}

func dialTick() tea.Cmd {
	return tea.Tick(time.Second/30, func(time.Time) tea.Msg { return dialTickMsg{} })
}

// dialF is how far along the opening animation is, eased.
func (h *homeView) dialF() float64 { return easeDial(h.dialFrame) }

func easeDial(frame int) float64 {
	if frame >= dialFrames {
		return 1
	}
	t := float64(frame) / dialFrames
	return 1 - math.Pow(1-t, 3)
}

// startDials begins the animation the first time progress arrives.
func (m *Model) startDials() tea.Cmd {
	h := &m.home
	if h.dialStarted || m.progress() == nil {
		return nil
	}
	h.dialStarted = true
	if !m.anim {
		h.dialFrame = dialFrames
		return nil
	}
	h.dialFrame = 0
	return dialTick()
}

func (m *Model) dialTickUpdate() tea.Cmd {
	h := &m.home
	if h.dialFrame >= dialFrames {
		return nil
	}
	h.dialFrame++
	if h.dialFrame >= dialFrames {
		return nil
	}
	return dialTick()
}

// dials lays out the progress cards for the room there is (inner columns,
// at most rows lines): three gauges in a row; the All gauge with split
// bars for the lists beside it; or split bars only. "" when there is no
// progress to show yet (signed out, loading).
func (h *homeView) dials(m *Model, inner, rows int) string {
	if m.progress() == nil || len(m.problems) == 0 || m.loading {
		return ""
	}
	st := m.st
	f := h.dialF()
	if m.kittyArt() {
		// Pixel dials are pictures: a new look every third frame keeps
		// the opening to five images a dial.
		f = easeDial(h.dialFrame / 3 * 3)
	}
	type card struct {
		title string
		cs    []diffCount
	}
	cards := []card{{"All problems", scaled(m.countsAll(), f)}}
	for _, l := range lists.All() {
		cards = append(cards, card{l.Name, scaled(m.countsList(l), f)})
	}
	if sl, ok := m.starredList(); ok {
		cards = append(cards, card{"★ Starred", scaled(m.countsList(sl), f)})
	}
	n := len(cards)
	join := func(parts ...string) string { return lipgloss.JoinHorizontal(lipgloss.Top, parts...) }
	// row joins the cards side by side, each opening its tab.
	row := func(cs ...string) string {
		x := 0
		var parts []string
		for i, c := range cs {
			if i > 0 {
				parts = append(parts, "  ")
				x += 2
			}
			h.noteCard(m, i, x, 0, lipgloss.Width(c), lipgloss.Height(c))
			x += lipgloss.Width(c)
			parts = append(parts, c)
		}
		return join(parts...)
	}

	// Lists: a name and count, then its split bar under it (or beside
	// it when the card is one line per list). Drawn at (x, y), each
	// list's lines open its tab.
	listsCard := func(x, y, w, hgt int) string {
		var lines []string
		for i, c := range cards[1:] {
			per := 1
			if hgt-2 >= 2*len(cards[1:]) {
				per = 2
			}
			if 1+len(lines)+per <= hgt-1 {
				h.noteCard(m, i+1, x, y+1+len(lines), w, per)
			}
			solved, total := sums(c.cs)
			cnt := st.Bold.Render(fmt.Sprint(solved)) + st.Muted.Render(fmt.Sprintf(" / %d", total))
			name := st.Text.Render(ansi.Truncate(c.title, w-4-lipgloss.Width(cnt)-1, "…"))
			lines = append(lines, name+strings.Repeat(" ", max(w-4-lipgloss.Width(name)-lipgloss.Width(cnt), 1))+cnt)
			if hgt-2 >= 2*len(cards[1:]) {
				lines = append(lines, splitBar(st, c.cs, w-4, false)[0])
			}
		}
		return titledBox(st, "Lists", lines, w, hgt)
	}
	sizes := []struct{ w, gw, gh int }{{54, 22, 11}, {46, 18, 9}}
	// Every dial in a row, at the largest size that fits; four cards try
	// the smaller dials before folding the lists into one card.
	for i, sz := range sizes {
		if i > 0 && n <= 3 {
			break // three cards keep the large dial beside split bars
		}
		if rows >= sz.gh+2 && inner >= n*sz.w+2*(n-1) {
			w := min((inner-2*(n-1))/n, sz.w+12)
			var parts []string
			for i, c := range cards {
				parts = append(parts, m.gaugeCard(i, c.title, c.cs, w, sz.gw, sz.gh))
			}
			return row(parts...)
		}
	}
	for _, sz := range sizes {
		ch := sz.gh + 2
		if rows < ch {
			continue
		}
		if inner >= n*sz.w+2*(n-1) {
			w := min((inner-2*(n-1))/n, sz.w+12)
			var parts []string
			for i, c := range cards {
				parts = append(parts, m.gaugeCard(i, c.title, c.cs, w, sz.gw, sz.gh))
			}
			return row(parts...)
		}
		if rw := inner - sz.w - 2; rw >= 40 && n > 3 {
			// The gauge beside a Lists card: one row per list.
			g := m.gaugeCard(0, cards[0].title, cards[0].cs, sz.w, sz.gw, sz.gh)
			gw := lipgloss.Width(g)
			h.noteCard(m, 0, 0, 0, gw, lipgloss.Height(g))
			return join(g, "  ", listsCard(gw+2, 0, min(rw, 2*sz.w), ch))
		}
		if rw := inner - sz.w - 2; rw >= 40 {
			rw = min(rw, 2*sz.w)
			top := ch / 2
			c1, c2 := splitCard(st, cards[1].title, cards[1].cs, rw, top), splitCard(st, cards[2].title, cards[2].cs, rw, ch-top)
			g := m.gaugeCard(0, cards[0].title, cards[0].cs, sz.w, sz.gw, sz.gh)
			gw := lipgloss.Width(g)
			h.noteCard(m, 0, 0, 0, gw, lipgloss.Height(g))
			h.noteCard(m, 1, gw+2, 0, lipgloss.Width(c1), lipgloss.Height(c1))
			h.noteCard(m, 2, gw+2, lipgloss.Height(c1), lipgloss.Width(c2), lipgloss.Height(c2))
			return join(g, "  ", c1+"\n"+c2)
		}
	}
	// Split bars only.
	if inner >= n*30+2*(n-1) && rows >= 6 {
		w := (inner - 2*(n-1)) / n
		var parts []string
		for i, c := range cards {
			cw := w
			if i == n-1 {
				cw = inner - 2*(n-1) - (n-1)*w
			}
			parts = append(parts, splitCard(st, c.title, c.cs, cw, 6))
		}
		return row(parts...)
	}
	if inner >= 76 && rows >= 6 {
		w := (inner - 2) / 2
		c0 := splitCard(st, cards[0].title, cards[0].cs, w, 6)
		h.noteCard(m, 0, 0, 0, lipgloss.Width(c0), lipgloss.Height(c0))
		return join(c0, "  ", listsCard(lipgloss.Width(c0)+2, 0, inner-2-w, 6))
	}
	if rows >= 6+4 {
		c0 := splitCard(st, cards[0].title, cards[0].cs, inner, 6)
		h.noteCard(m, 0, 0, 0, lipgloss.Width(c0), lipgloss.Height(c0))
		return c0 + "\n" + listsCard(0, lipgloss.Height(c0), inner, max(4, min(rows-6, 2+(n-1))))
	}
	c0 := splitCard(st, cards[0].title, cards[0].cs, inner, min(max(rows, 5), 6))
	h.noteCard(m, 0, 0, 0, lipgloss.Width(c0), lipgloss.Height(c0))
	return c0
}

// splitHeader is a list's split bar with its counts after it, one line.
func (m *Model) splitHeader(cs []diffCount, w int) string {
	st := m.st
	var parts []string
	for _, c := range cs {
		parts = append(parts, st.r.NewStyle().Foreground(c.c).Render(fmt.Sprintf("%d/%d", c.solved, c.total)))
	}
	counts := strings.Join(parts, st.Faint.Render(" · "))
	if w-lipgloss.Width(counts)-1 < 14 {
		// Narrow: the bar alone, or the counts alone.
		if w >= 14 {
			return splitBar(st, cs, w, false)[0]
		}
		return ansi.Truncate(counts, w, "")
	}
	return splitBar(st, cs, w-lipgloss.Width(counts)-1, false)[0] + " " + counts
}
