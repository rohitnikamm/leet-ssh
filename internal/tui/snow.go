package tui

import (
	"math"
	"math/rand"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"
	"unicode/utf8"
)

// Snow: flakes drift down over the screen on blank cells only (never over
// text, never inside a box: they pass behind the panels), and settle on the
// top edges of boxes and the header rule as a lumpy white line that grows to
// a row and a bit. Moving the mouse over settled snow sweeps it off in a
// small puff. Seasonal (December 1 to January 6) unless config.toml says
// otherwise; * toggles it.

const (
	snowFPS     = 10
	snowTick    = time.Second / snowFPS
	pileMax     = 10 // eighths: a full row and a quarter above it
	puffFrames  = 9
	cellsPerFlk = 110 // one flake per this many cells
)

type snowTickMsg struct{ at time.Time }

type flake struct {
	x, y   float64
	vy, vx float64
	phase  float64
	amp    float64
	depth  int // 0 far, 1 mid, 2 near
	puff   int // frames left for a swept-off puff flake; 0 for snow
}

type snowState struct {
	on     bool
	rng    *rand.Rand
	flakes []flake
	piles  map[[2]int]int // (x, y) → height in eighths of a cell
	t      float64
	grid   [][]rune // the last frame without snow, cell by cell
	inside [][]bool // cells inside a box
	w, h   int
}

func newSnow(seed int64) *snowState {
	return &snowState{rng: rand.New(rand.NewSource(seed)), piles: map[[2]int]int{}}
}

// snowSeason: December 1 to January 6, local date.
func snowSeason(now time.Time) bool {
	m, d := now.Month(), now.Day()
	return m == time.December || (m == time.January && d <= 6)
}

func snowWanted(setting string, now time.Time, reduce bool) bool {
	switch strings.ToLower(setting) {
	case "on", "yes", "true":
		return true
	case "off", "no", "false":
		return false
	}
	return snowSeason(now) && !reduce
}

func (m *Model) snowTickCmd() tea.Cmd {
	return tea.Tick(snowTick, func(t time.Time) tea.Msg { return snowTickMsg{t} })
}

// toggleSnow is the * key. Mouse motion is reported only while it snows.
// toggleSnow is * (and a click on the header's tree): snow on or off, and
// config.toml remembers. Turned on in season it goes back to "auto", so it
// stops after January 6; out of season "on" means all year.
func (m *Model) toggleSnow() tea.Cmd {
	m.snow.on = !m.snow.on
	value := "off"
	if m.snow.on {
		value = "on"
		if snowSeason(m.o.Now()) {
			value = "auto"
		}
	}
	saved := " · saved"
	if err := m.o.Backend.SetSnow(value); err != nil {
		saved = " · could not save it: " + err.Error()
	}
	if m.snow.on {
		return tea.Batch(m.snowTickCmd(), m.setFlash("Snow on · * to stop it"+saved, false))
	}
	m.snow.flakes = nil
	m.snow.piles = map[[2]int]int{}
	return m.setFlash("Snow off · * to bring it back"+saved, false)
}

// treeIcon is the snow toggle at the right of the header: 🎄 while it
// snows, a grey ▲ when it doesn't (two columns either way). Without colour
// it is ▲• on and △ off. It shows in the season, or when snow is on.
func (m *Model) treeIcon() string {
	if !m.snow.on && !snowSeason(m.o.Now()) {
		return ""
	}
	if m.o.Renderer.ColorProfile() == termenv.Ascii {
		if m.snow.on {
			return "▲•"
		}
		return "△ "
	}
	if m.snow.on {
		return "🎄"
	}
	return m.st.Muted.Render("▲") + " "
}

// treeIconHit reports whether a click at (x, y) is on the header's tree.
func (m *Model) treeIconHit(x, y int) bool {
	icon := m.treeIcon()
	if y != 0 || icon == "" {
		return false
	}
	end := m.w - 1 // the header leaves the last column free
	return x >= end-ansi.StringWidth(icon) && x < end
}

// syncMouse asks the terminal for mouse motion only while it snows, and not
// while the split editor is open (so selecting text there works as before).
func (m *Model) syncMouse() tea.Cmd {
	// Mouse reporting takes scrolling away from the terminal (every
	// trackpad tick comes to leet instead), so snow asks for it only when
	// the user wants to sweep: snow_sweep = "on".
	want := m.sweep && m.snow.on && (m.prob == nil || !m.prob.splitShown())
	if want == m.mouseOn {
		return nil
	}
	m.mouseOn = want
	if want {
		return tea.EnableMouseAllMotion
	}
	return tea.DisableMouse
}

func (s *snowState) blank(x, y int) bool {
	if y < 0 || y >= len(s.grid) || x < 0 || x >= len(s.grid[y]) {
		return false
	}
	return s.grid[y][x] == ' ' && !s.inside[y][x]
}

// open: a blank cell with blank neighbours, so a flake never sits in the
// gap between two words.
func (s *snowState) open(x, y int) bool {
	return s.blank(x, y) && (x == 0 || s.blank(x-1, y)) && (x+1 >= s.w || s.blank(x+1, y))
}

func isPlatform(r rune) bool {
	switch r {
	case '─', '━', '╭', '╮', '┬', '┌', '┐':
		return true
	}
	return false
}

func (s *snowState) platformBelow(x, y int) bool {
	y++
	if y < 0 || y >= len(s.grid) || x < 0 || x >= len(s.grid[y]) {
		return false
	}
	return isPlatform(s.grid[y][x]) && !s.inside[y][x]
}

// step advances the snow by one tick.
func (s *snowState) step() {
	if s.w < 1 || s.h < 1 || s.grid == nil {
		return
	}
	s.t += 1.0 / snowFPS
	// Snow on boxes that moved or went away falls again.
	for k, lv := range s.piles {
		if !s.blank(k[0], k[1]) || !s.platformBelow(k[0], k[1]) {
			delete(s.piles, k)
			for i := 0; i < (lv+3)/4; i++ {
				s.flakes = append(s.flakes, s.newFlake(float64(k[0]), float64(k[1])))
			}
		}
	}
	want := max(s.w*s.h/cellsPerFlk, 6)
	snowing := 0
	for _, f := range s.flakes {
		if f.puff == 0 {
			snowing++
		}
	}
	for snowing < want && s.rng.Float64() < 0.6 {
		s.flakes = append(s.flakes, s.newFlake(s.rng.Float64()*float64(s.w), -1-s.rng.Float64()*3))
		snowing++
	}
	keep := s.flakes[:0]
	for _, f := range s.flakes {
		oy := int(math.Floor(f.y))
		if f.puff > 0 {
			f.puff--
			f.vy += 0.6
			f.vx *= 0.8
			f.x += f.vx / snowFPS
			f.y += f.vy / snowFPS
			if f.puff > 0 && f.x >= 0 && f.x < float64(s.w) && f.y < float64(s.h) {
				keep = append(keep, f)
			}
			continue
		}
		f.y += f.vy / snowFPS
		f.x += (f.vx + f.amp*math.Sin(s.t*1.3+f.phase)) / snowFPS
		x, y := int(math.Floor(f.x)), int(math.Floor(f.y))
		if y >= s.h || x < -1 || x > s.w {
			continue
		}
		if y > oy && y >= 0 && f.depth > 0 && s.landsAt(x, y) && s.rng.Float64() < 0.45 {
			s.settle(x, y)
			continue
		}
		keep = append(keep, f)
	}
	s.flakes = keep
}

// landsAt: a flake reaching (x, y) stops there if it is a blank cell just
// above a box's top edge.
func (s *snowState) landsAt(x, y int) bool {
	return s.open(x, y) && s.platformBelow(x, y)
}

// settle adds an eighth of snow at (x, y), sliding off a peak to a lower
// neighbour so the line stays lumpy rather than spiky.
func (s *snowState) settle(x, y int) {
	k := [2]int{x, y}
	for _, dx := range []int{-1, 1} {
		n := [2]int{x + dx, y}
		if s.landsAt(n[0], n[1]) && s.piles[n]+2 < s.piles[k] && s.rng.Intn(2) == 0 {
			k = n
			break
		}
	}
	if s.piles[k] < pileMax {
		s.piles[k]++
	}
}

func (s *snowState) newFlake(x, y float64) flake {
	d := s.rng.Intn(10)
	depth := 0
	switch {
	case d >= 7:
		depth = 2
	case d >= 3:
		depth = 1
	}
	return flake{
		x: x, y: y,
		vy:    1.2 + float64(depth)*0.9 + s.rng.Float64()*0.6, // cells per second
		vx:    0.25,                                           // a light wind
		phase: s.rng.Float64() * 2 * math.Pi,
		amp:   0.4 + s.rng.Float64()*0.6,
		depth: depth,
	}
}

// sweep is the mouse passing (x, y): settled snow near it puffs away.
func (s *snowState) sweep(x, y, dir int) bool {
	hit := false
	for k, lv := range s.piles {
		if abs(k[0]-x) <= 1 && k[1] >= y-1 && k[1] <= y+1 {
			delete(s.piles, k)
			hit = true
			for i := 0; i < min(1+lv/4, 3); i++ {
				side := float64(dir)
				if side == 0 {
					side = float64(s.rng.Intn(2)*2 - 1)
				}
				s.flakes = append(s.flakes, flake{
					x: float64(k[0]), y: float64(k[1]),
					vx: side * (3 + s.rng.Float64()*4), vy: -2 - s.rng.Float64()*2,
					depth: s.rng.Intn(2), puff: puffFrames - s.rng.Intn(3),
				})
			}
		}
	}
	return hit
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// scan reads the frame (before snow) into cells and marks the cells inside
// boxes: between a left edge (│ ╭ ╰ ├) and the next right edge on a row.
func (s *snowState) scan(lines []string, w, h int) {
	s.w, s.h = w, h
	s.grid = make([][]rune, len(lines))
	s.inside = make([][]bool, len(lines))
	for y, l := range lines {
		row := make([]rune, 0, w)
		for _, r := range ansi.Strip(l) {
			rw := runewidth.RuneWidth(r)
			if rw == 0 {
				continue
			}
			row = append(row, r)
			for i := 1; i < rw; i++ {
				row = append(row, 0) // the right half of a wide character
			}
		}
		for len(row) < w {
			row = append(row, ' ')
		}
		in := make([]bool, len(row))
		open := -1
		for x, r := range row {
			// A box's top and bottom edges are not its inside (snow sits
			// on the top one); between side walls is.
			switch r {
			case '╭', '╰', '┌', '└', '╮', '╯', '┐', '┘':
				open = -1
			case '│', '├', '┃', '║':
				if open >= 0 && r != '├' {
					for i := open + 1; i < x; i++ {
						in[i] = true
					}
					open = -1
					continue
				}
				open = x
			case '┤':
				if open >= 0 {
					for i := open + 1; i < x; i++ {
						in[i] = true
					}
				}
				open = -1
			}
		}
		s.grid[y], s.inside[y] = row, in
	}
}

// draw puts flakes and settled snow on the frame.
func (m *Model) drawSnow(lines []string) []string {
	s := m.snow
	if !s.on {
		return lines
	}
	s.scan(lines, m.w, len(lines))
	if m.prob != nil { // never over the statement or the editor
		for y := 2; y < len(s.inside)-1; y++ {
			for x := range s.inside[y] {
				s.inside[y][x] = true
			}
		}
	}
	st := m.st
	far := st.r.NewStyle().Foreground(st.T.Faint)
	mid := st.r.NewStyle().Foreground(st.T.Muted)
	near := st.r.NewStyle().Foreground(st.T.Snow)
	cells := map[int]map[int]string{}
	put := func(x, y int, v string) {
		if cells[y] == nil {
			cells[y] = map[int]string{}
		}
		cells[y][x] = v
	}
	draw := m.pileRenderer
	if draw == nil {
		draw = columnPiles
	}
	draw(st, s, put)
	for _, f := range s.flakes {
		x, y := int(math.Floor(f.x)), int(math.Floor(f.y))
		if !s.open(x, y) {
			continue
		}
		if _, taken := cells[y][x]; taken {
			continue
		}
		var g string
		switch {
		case f.puff > 0:
			g = mid.Render([]string{"·", "∙", "•"}[f.puff%3])
		case f.depth == 0:
			g = far.Render("·")
		case f.depth == 1:
			g = mid.Render([]string{"∙", "•"}[int(f.phase*10)%2])
		default:
			g = near.Render([]string{"*", "❄", "*"}[int(f.phase*10)%3])
		}
		put(x, y, g)
	}
	for y, row := range cells {
		if y >= 0 && y < len(lines) {
			lines[y] = spliceCells(lines[y], row)
		}
	}
	return lines
}

// A pileRenderer draws the settled snow (s.piles: heights in eighths at
// cells just above a box edge or the header rule) by calling put for each
// cell it covers; it must only put on cells s.blank reports free.
type pileRenderer func(st Styles, s *snowState, put func(x, y int, cell string))

// columnPiles draws each pile cell as a column of eighth blocks.
func columnPiles(st Styles, s *snowState, put func(x, y int, cell string)) {
	pile := st.r.NewStyle().Foreground(st.T.Snow)
	for k, lv := range s.piles {
		if !s.blank(k[0], k[1]) {
			continue
		}
		if lv <= 8 {
			put(k[0], k[1], pile.Render(string([]rune("▁▂▃▄▅▆▇█")[lv-1])))
			continue
		}
		put(k[0], k[1], pile.Render("█"))
		if s.blank(k[0], k[1]-1) {
			put(k[0], k[1]-1, pile.Render(string([]rune("▁▂▃▄▅▆▇█")[lv-9])))
		}
	}
}

// spliceCells replaces single-width cells of an ANSI line: cells[x] is
// drawn at column x, and the styles in force there are restored after it.
func spliceCells(line string, cells map[int]string) string {
	var b strings.Builder
	sgr := "" // SGR sequences in force since the last reset
	col := 0
	skip := 0 // bytes of the next character to drop (replaced)
	for i := 0; i < len(line); {
		c := line[i]
		if c == 0x1b && i+1 < len(line) {
			j := escEnd(line, i)
			seq := line[i:j]
			if strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m") {
				if seq == "\x1b[0m" || seq == "\x1b[m" {
					sgr = ""
				} else {
					sgr += seq
				}
			}
			b.WriteString(seq)
			i = j
			continue
		}
		r, n := utf8.DecodeRuneInString(line[i:])
		w := runewidth.RuneWidth(r)
		if w == 0 {
			if skip == 0 {
				b.WriteString(line[i : i+n])
			}
			i += n
			continue
		}
		skip = 0
		if v, ok := cells[col]; ok && w == 1 {
			b.WriteString("\x1b[0m" + v + "\x1b[0m" + sgr)
			skip = 1
		} else {
			b.WriteString(line[i : i+n])
		}
		col += w
		i += n
	}
	// Past the end of the line: blank cells.
	last := -1
	for x := range cells {
		last = max(last, x)
	}
	if col <= last {
		b.WriteString("\x1b[0m")
	}
	for ; col <= last; col++ {
		if v, ok := cells[col]; ok {
			b.WriteString(v)
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// escEnd is the end of the escape sequence starting at line[i].
func escEnd(line string, i int) int {
	switch line[i+1] {
	case '[': // CSI: parameters, then a final byte @ to ~
		for j := i + 2; j < len(line); j++ {
			if line[j] >= 0x40 && line[j] <= 0x7e {
				return j + 1
			}
		}
	case ']', 'P', '_': // OSC, DCS, APC: to BEL or ST
		for j := i + 2; j < len(line); j++ {
			if line[j] == 0x07 {
				return j + 1
			}
			if line[j] == 0x1b && j+1 < len(line) && line[j+1] == '\\' {
				return j + 2
			}
		}
	default:
		return min(i+2, len(line))
	}
	return len(line)
}

// snowMouse handles mouse motion: sweeping, and the wheel as arrow keys.
// wheelState coalesces wheel events while leet has the mouse.
type wheelState struct {
	dir       int // the burst's direction
	lastEvent time.Time
	lastMove  time.Time
	events    int // events in the burst
	moved     int // lines moved in the burst
}

const (
	wheelGap      = 40 * time.Millisecond  // at most one line per gap
	wheelBurstGap = 100 * time.Millisecond // events closer than this are one burst
	wheelBurst    = 6                      // more events than this in a burst: momentum
	wheelBurstMax = 3                      // lines a momentum burst may move
)

// step reports whether a wheel event at t in dir moves a line. A trackpad
// swipe sends dozens of events with momentum; without this each became a
// key press and the page kept running on after the swipe stopped.
func (w *wheelState) step(t time.Time, dir int) bool {
	if dir != w.dir || t.Sub(w.lastEvent) > wheelBurstGap {
		*w = wheelState{dir: dir}
	}
	w.lastEvent = t
	w.events++
	if w.events > wheelBurst && w.moved >= wheelBurstMax {
		return false
	}
	if w.moved > 0 && t.Sub(w.lastMove) < wheelGap {
		return false
	}
	w.moved++
	w.lastMove = t
	return true
}

func (m *Model) snowMouse(msg tea.MouseMsg) tea.Cmd {
	clock := m.wheelClock
	if clock == nil {
		clock = time.Now
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if !m.wheel.step(clock(), -1) {
			return nil
		}
		return m.handleKey(tea.KeyMsg{Type: tea.KeyUp})
	case tea.MouseButtonWheelDown:
		if !m.wheel.step(clock(), 1) {
			return nil
		}
		return m.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	}
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.treeIconHit(msg.X, msg.Y) {
		return m.toggleSnow()
	}
	if m.snow.on && msg.Action == tea.MouseActionMotion {
		dir := 0
		if m.lastMouseX >= 0 {
			dir = sign(msg.X - m.lastMouseX)
		}
		m.lastMouseX = msg.X
		m.snow.sweep(msg.X, msg.Y, dir)
	}
	return nil
}

func sign(x int) int {
	switch {
	case x > 0:
		return 1
	case x < 0:
		return -1
	}
	return 0
}
