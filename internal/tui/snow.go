package tui

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"
	"unicode/utf8"
)

// Snow: flakes drift down over the screen on blank cells only (never over
// text, never inside a box: they pass behind the panels), and settle on the
// top edges of boxes and the header rule as drifts up to a row and a bit,
// eighth by eighth (each column's height is in piles). With snow_sweep on,
// the mouse carves the snow under it and throws it as particles that land
// elsewhere or fall off the bottom: snow is conserved. Seasonal (December 1
// to January 6) unless config.toml says otherwise; * toggles it.

const (
	snowFPS     = 10
	snowTick    = time.Second / snowFPS
	pileMax     = 18 // eighths: the ground row and more than a row above it
	carveDepth  = 12 // eighths one pass of the mouse takes off a column
	heapShare   = 0.35
	partCapEvt  = 40   // particles one sweep may throw
	partCapAll  = 300  // particles in the air at once
	gravity     = 22.0 // rows/s² (a cell is about twice as tall as wide)
	cellsPerFlk = 110  // one flake per this many cells
)

type snowTickMsg struct{ at time.Time }

type flake struct {
	x, y   float64
	vy, vx float64
	phase  float64
	amp    float64
	depth  int // 0 far, 1 mid, 2 near
}

// particle is swept snow in flight: amt eighths thrown by the mouse, under
// gravity and a little air drag, landing on whatever surface it meets.
type particle struct {
	x, y, vx, vy float64
	amt          int
	age          float64 // seconds
	bounced      bool
}

type snowState struct {
	on       bool
	rng      *rand.Rand
	flakes   []flake
	parts    []particle
	piles    map[[2]int]int // settled snow: eighths on each ground cell
	fallen   int            // eighths that fell off the bottom (the only way snow leaves)
	still    bool           // reduced motion: sweeping throws no particles
	moves    []move         // mouse moves since the last tick
	plow     *plowState
	plowNext float64 // when the plow may come again (s.t)
	lastLook float64
	lastMelt float64
	noPlow   bool // the problem screen: no plow
	lastX    int  // the last swept column (-1: none)
	lastT    time.Time
	t        float64
	grid     [][]rune // the last frame without snow, cell by cell
	inside   [][]bool // cells inside a box
	w, h     int
}

func newSnow(seed int64) *snowState {
	return &snowState{rng: rand.New(rand.NewSource(seed)), piles: map[[2]int]int{}, lastX: -1}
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
	m.snow.flakes, m.snow.parts = nil, nil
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

// syncMouse asks the terminal for the mouse when the user wants leet to
// have it (mouse = "on", or sweeping while it snows), never while the split
// editor is open (so selecting text there works as before).
func (m *Model) syncMouse() tea.Cmd {
	// Mouse reporting takes scrolling away from the terminal (every
	// trackpad tick comes to leet instead), so it is asked for only when
	// the user said so: mouse = "on", or snow_sweep = "on" while it snows.
	// vim in the split view gets the mouse (leet lets go); leet's own editor
	// works with leet's.
	free := m.prob == nil || !m.prob.splitShown() || m.prob.split.pane == nil
	sweeping := m.sweep && m.snow.on && free
	want := (m.mouse || sweeping) && free
	if want == m.mouseOn && sweeping == m.mouseAll {
		return nil
	}
	was := m.mouseOn
	m.mouseOn, m.mouseAll = want, sweeping
	enable := tea.EnableMouseCellMotion // clicks, the wheel, drags
	if sweeping {
		enable = tea.EnableMouseAllMotion
	}
	switch {
	case !want:
		m.pressed = nil
		return tea.DisableMouse
	case was:
		// From one mode to the other: the old one off first, or the
		// terminal keeps sending every motion.
		return tea.Sequence(tea.DisableMouse, enable)
	}
	return enable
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

// ground reports whether snow can rest on cell (x, y): a box's top edge
// (▁, the bottom of its cell), or an open blank cell just above the header
// rule (▔, the top of the cell below). Never the last column or row.
func (s *snowState) ground(x, y int) bool {
	return s.edge(x, y) && !s.blocked(x, y)
}

// edge is ground whether or not the plow stands on it.
func (s *snowState) edge(x, y int) bool {
	if y < 0 || y >= len(s.grid) || x < 0 || x >= len(s.grid[y]) || x >= s.w-1 || y >= s.h-1 || s.inside[y][x] {
		return false
	}
	switch s.grid[y][x] {
	case '▁':
		return true
	case ' ':
		below := y + 1
		return below < len(s.grid) && x < len(s.grid[below]) && s.grid[below][x] == '▔' && !s.inside[below][x] && s.open(x, y)
	}
	return false
}

// run is the stretch of ground around (x, y): columns a..b.
func (s *snowState) run(x, y int) (a, b int) {
	a, b = x, x
	for s.ground(a-1, y) {
		a--
	}
	for s.ground(b+1, y) {
		b++
	}
	return a, b
}

// peakCap is how high snow on (x, y) may grow, in eighths: the rows above
// it that are blank (the header's row 0 keeps below the text).
func (s *snowState) peakCap(x, y int) int {
	if p := s.plow; p != nil && y == p.y && x == p.blade()+1 {
		return min(plowMound, s.peakCap0(x, y)) // the mound: no taller than the plow
	}
	return s.peakCap0(x, y)
}

func (s *snowState) peakCap0(x, y int) int {
	if y == 0 || s.grid[y][x] == ' ' {
		return 6
	}
	rows := 1
	for k := 1; k <= 2 && s.blank(x, y-k); k++ {
		rows++
	}
	return min(pileMax, rows*8-2)
}

// total is every eighth of snow leet has settled or thrown: on the ground,
// in the air, and fallen off the bottom (tests check it never changes
// while sweeping).
func (s *snowState) total() int {
	n := s.fallen
	for _, h := range s.piles {
		n += h
	}
	for _, p := range s.parts {
		n += p.amt
	}
	return n
}

// step advances the snow by one tick.
func (s *snowState) step() {
	if s.w < 1 || s.h < 1 || s.grid == nil {
		return
	}
	s.t += 1.0 / snowFPS
	s.plowStep(1.0 / snowFPS)
	// Snow on boxes that moved or went away falls again.
	var gone [][2]int
	for k := range s.piles {
		if !s.ground(k[0], k[1]) {
			gone = append(gone, k)
		}
	}
	sort.Slice(gone, func(i, j int) bool {
		return gone[i][1] < gone[j][1] || gone[i][1] == gone[j][1] && gone[i][0] < gone[j][0]
	})
	for _, k := range gone {
		h := s.piles[k]
		delete(s.piles, k)
		s.drop(float64(k[0]), float64(k[1])-0.5, h)
	}
	want := max(s.w*s.h/cellsPerFlk, 6)
	for len(s.flakes) < want && s.rng.Float64() < 0.6 {
		s.flakes = append(s.flakes, s.newFlake(s.rng.Float64()*float64(s.w), -1-s.rng.Float64()*3))
	}
	keep := s.flakes[:0]
	for _, f := range s.flakes {
		oy := int(math.Floor(f.y))
		f.y += f.vy / snowFPS
		f.x += (f.vx + f.amp*math.Sin(s.t*1.3+f.phase)) / snowFPS
		x, y := int(math.Floor(f.x)), int(math.Floor(f.y))
		if y >= s.h || x < -1 || x > s.w {
			continue
		}
		if p := s.plow; p != nil && f.depth > 0 && x >= p.left() && x < p.left()+plowW && y == p.y-plowH+1 {
			p.roof++ // it settles on the roof and hood
			continue
		}
		if y > oy && y >= 0 && f.depth > 0 && s.landsAt(x, y) && s.rng.Float64() < 0.45 {
			for i := -1; i <= 1; i++ { // a flake's snow spreads a little
				if s.ground(x+i, y) {
					s.settle(x+i, y, 1)
				} else {
					s.settle(x, y, 1)
				}
			}
			continue
		}
		keep = append(keep, f)
	}
	s.flakes = keep
	s.flyParticles(1.0 / snowFPS)
}

// landsAt: a flake reaching (x, y) stops there if it is ground.
func (s *snowState) landsAt(x, y int) bool { return s.ground(x, y) }

// settle adds n eighths of snow at (x, y), one at a time. Each rolls down
// to where it can rest: neighbouring columns differ by at most two eighths
// (one, next to bare ground, so a drift's tips are a single ▁), and no
// column passes the cap. Snow rolling off the end of a box falls from its
// edge. Nothing is lost.
func (s *snowState) settle(x, y, n int) {
	if s.piles == nil {
		s.piles = map[[2]int]int{}
	}
	spilled := 0
	sx := 0.0
	for ; n > 0; n-- {
		if out, ok := s.roll(x, y); !ok {
			spilled++
			sx = float64(out)
		}
	}
	if spilled > 0 {
		s.drop(sx, float64(y)-0.5, spilled)
	}
}

const (
	repose       = 3 // eighths neighbouring snowy columns may differ by
	settleRepose = 2 // ... as fresh snow lands (it settles smoother)
	cliff        = 1 // eighths a column at a box's end holds before it spills
)

// roll places one eighth starting at (x, y); ok is false when it fell off
// the end of the ground at column out. It slides to the lowest neighbour
// it would be too steep for (heights strictly fall, so it stops), and a
// column at its cap sends it to the nearest one with room.
func (s *snowState) roll(x, y int) (out int, ok bool) {
	for guard := 0; guard < 4*s.w+8; guard++ {
		if !s.ground(x, y) {
			return x, false
		}
		h := s.piles[[2]int{x, y}]
		if h+1 > s.peakCap(x, y) {
			nx, ok := s.room(x, y)
			if !ok {
				return nx, false
			}
			x = nx
			continue
		}
		best := s.downhill(x, y, h+1, settleRepose)
		if best == 0 {
			s.piles[[2]int{x, y}] = h + 1
			return x, true
		}
		x += best
	}
	return x, false
}

// downhill is the side a column h eighths high on (x, y) is too steep
// for (the lower one), or 0 when it is stable: next to bare ground a
// column holds one eighth, next to snow it may stand repose eighths above
// (one near the cap, which rounds the crest), at a box's end cliff.
func (s *snowState) downhill(x, y, h, repose int) int {
	best, bestH := 0, 1<<30
	for _, d := range []int{-1, 1} {
		nx := x + d
		if s.blocked(nx, y) {
			continue // the plow is a wall
		}
		nh, limit := 0, 1
		switch {
		case !s.ground(nx, y):
			limit = cliff
		case s.piles[[2]int{nx, y}] > 0:
			nh, limit = s.piles[[2]int{nx, y}], repose
			if h > s.peakCap(x, y)-6 {
				limit = 1
			}
		}
		if h-nh > limit && (nh < bestH || nh == bestH && s.rng.Intn(2) == 0) {
			best, bestH = d, nh
		}
	}
	return best
}

// slump lets the snow on columns a..b of row y slide until every column
// is stable: walls left by a carve fall into slopes. Snow that slides off
// a box's end falls.
func (s *snowState) slump(a, b, y int) {
	for pass := 0; pass < 64; pass++ {
		moved := false
		for x := a; x <= b; x++ {
			k := [2]int{x, y}
			h := s.piles[k]
			if h == 0 {
				continue
			}
			d := s.downhill(x, y, h, repose)
			if d == 0 {
				continue
			}
			if h == 1 {
				delete(s.piles, k)
			} else {
				s.piles[k] = h - 1
			}
			if out, ok := s.roll(x+d, y); !ok {
				s.drop(float64(out), float64(y)-0.5, 1)
			}
			moved = true
			a, b = min(a, x-1), max(b, x+1)
		}
		if !moved {
			return
		}
	}
}

// room is the nearest column on (x, y)'s stretch of ground below its cap;
// none: the end of the stretch it spills off.
func (s *snowState) room(x, y int) (int, bool) {
	a, b := s.run(x, y)
	for d := 1; x-d >= a || x+d <= b; d++ {
		l, r := x-d, x+d
		lok := l >= a && s.piles[[2]int{l, y}] < s.peakCap(l, y)
		rok := r <= b && s.piles[[2]int{r, y}] < s.peakCap(r, y)
		switch {
		case lok && rok:
			if s.rng.Intn(2) == 0 {
				return l, true
			}
			return r, true
		case lok:
			return l, true
		case rok:
			return r, true
		}
	}
	if x-a < b-x && !s.blocked(a-1, y) || s.blocked(b+1, y) {
		return a - 1, false
	}
	return b + 1, false
}

// drop is n eighths falling from (x, y): particles, or with reduced motion
// gone at once off the bottom.
func (s *snowState) drop(x, y float64, n int) {
	if n <= 0 {
		return
	}
	if s.still || len(s.parts) >= partCapAll {
		s.fallen += n
		return
	}
	for n > 0 {
		a := min(n, 2)
		s.parts = append(s.parts, particle{x: x + 0.5, y: y, vx: (s.rng.Float64() - 0.5) * 2, vy: 1, amt: a})
		n -= a
	}
}

// flyParticles moves the thrown snow dt seconds on, in small steps so a
// fast particle cannot skip over a surface.
func (s *snowState) flyParticles(dt float64) {
	parts := s.parts
	s.parts = nil // snow that lands and spills is thrown into here
	keep := make([]particle, 0, len(parts))
	for _, p := range parts {
		p.age += dt
		steps := int(math.Ceil(math.Max(math.Abs(p.vx), math.Abs(p.vy)) * dt / 0.5))
		steps = max(steps, 1)
		h := dt / float64(steps)
		alive := true
		for i := 0; i < steps && alive; i++ {
			oy := int(math.Floor(p.y))
			p.vy += gravity * h
			drag := 1 - 0.6*h
			p.vx *= drag
			p.vy *= drag
			p.vx += (s.rng.Float64() - 0.5) * 0.6 * h * 10
			ox := int(math.Floor(p.x))
			p.x += p.vx * h
			p.y += p.vy * h
			// A box's side wall turns it back.
			if nx, ny := int(math.Floor(p.x)), int(math.Floor(p.y)); nx != ox && s.walled(nx, ny) && !s.walled(ox, ny) {
				p.x -= p.vx * h
				p.vx = -p.vx * 0.3
			}
			if p.x < 0 {
				p.x, p.vx = 0, -p.vx*0.3
			}
			if p.x >= float64(s.w-1) {
				p.x, p.vx = float64(s.w-1)-0.01, -p.vx*0.3
			}
			x, y := int(math.Floor(p.x)), int(math.Floor(p.y))
			if y >= s.h-1 && y >= oy {
				if y >= s.h {
					s.fallen += p.amt // off the bottom: the only way out
					alive = false
				}
				continue
			}
			if p.vy > 0 && y > oy && y >= 0 {
				if gy, ok := s.surface(x, y); ok {
					if !p.bounced && p.vy > 8 && s.rng.Float64() < 0.3 {
						p.bounced = true
						p.vy, p.vx = -p.vy*0.3, p.vx*0.5
						p.y = float64(y) - 0.01
						continue
					}
					s.settle(x, gy, p.amt)
					alive = false
				}
			}
		}
		if alive {
			keep = append(keep, p)
		}
	}
	s.parts = append(keep, s.parts...)
}

// walled: (x, y) is inside a box or on its side wall.
func (s *snowState) walled(x, y int) bool {
	if y < 0 || y >= len(s.grid) || x < 0 || x >= len(s.grid[y]) {
		return false
	}
	switch s.grid[y][x] {
	case '│', '┃', '║', '▏', '▕', '├', '┤':
		return true
	}
	return s.inside[y][x]
}

// surface reports whether a particle entering (x, y) meets snow or a box
// top there, and the ground row it settles on.
func (s *snowState) surface(x, y int) (int, bool) {
	if s.ground(x, y) {
		return y, true
	}
	for k := 1; k <= 2; k++ {
		if s.ground(x, y+k) && s.piles[[2]int{x, y + k}] > 8*k {
			return y + k, true
		}
	}
	return 0, false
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

// sweep is the mouse passing (x, y) at time t: it carves the strip of
// snow under its path (the columns within one of the pointer, and every
// column between the last position and this one), pushes part of what it
// carved ahead as a heap that slumps into a slope, and throws the rest as
// particles in the direction and at the speed of the drag. Reports
// whether it touched snow.
func (s *snowState) sweep(x, y int, t time.Time) bool {
	from := x
	dir, speed := 0, 6.0
	if s.lastX >= 0 && t.Sub(s.lastT) < 300*time.Millisecond {
		from = s.lastX
		dir = sign(x - s.lastX)
		if dt := t.Sub(s.lastT).Seconds(); dt > 0 {
			speed = math.Min(math.Max(math.Abs(float64(x-s.lastX))/dt, 3), 50)
		}
	}
	s.lastX, s.lastT = x, t
	lo, hi := min(from, x)-1, max(from, x)+1
	carved, top, gyHit := 0, 0, -1
	for gy := y; gy <= y+2; gy++ {
		for cx := lo; cx <= hi; cx++ {
			k := [2]int{cx, gy}
			h := s.piles[k]
			if h == 0 || y < gy-(h-1)/8-1 {
				continue
			}
			c := min(h, carveDepth)
			if h-c == 0 {
				delete(s.piles, k)
			} else {
				s.piles[k] = h - c
			}
			carved += c
			top = max(top, h)
			gyHit = gy
		}
	}
	if carved == 0 {
		return false
	}
	if a, b := s.run(x, gyHit); a <= b {
		s.slump(max(lo-1, a), min(hi+1, b), gyHit)
	}
	heap := int(math.Round(float64(carved) * heapShare))
	if s.still {
		heap = carved
	}
	// The heap goes just ahead of the strip, both ways when standing still.
	side := dir
	if side == 0 {
		side = s.rng.Intn(2)*2 - 1
	}
	hx := hi + 1
	if side < 0 {
		hx = lo - 1
	}
	if s.ground(hx, gyHit) {
		s.settle(hx, gyHit, heap)
	} else {
		s.drop(float64(hx), float64(gyHit)-0.5, heap)
	}
	s.throw(float64(x), float64(gyHit)-float64(top-1)/8-0.5, side, speed, carved-heap)
	return true
}

// queue remembers a mouse move until the next tick (the latest 64).
func (s *snowState) queue(x, y int, t time.Time) {
	if len(s.moves) >= 64 {
		s.moves = append(s.moves[:0], s.moves[len(s.moves)-32:]...)
	}
	s.moves = append(s.moves, move{x, y, t})
}

// sweepQueued sweeps the moves since the last tick, in order.
func (s *snowState) sweepQueued() {
	for _, mv := range s.moves {
		s.sweep(mv.x, mv.y, mv.t)
	}
	s.moves = s.moves[:0]
}

type move struct {
	x, y int
	t    time.Time
}

// throw launches n eighths as particles from (x, y): about one particle
// per two eighths (fewer, heavier ones past the caps).
func (s *snowState) throw(x, y float64, dir int, speed float64, n int) {
	if n <= 0 {
		return
	}
	if s.still {
		s.fallen += n // no particles: it falls straight off
		return
	}
	count := min((n+1)/2, partCapEvt, partCapAll-len(s.parts))
	if count <= 0 {
		s.fallen += n
		return
	}
	for i := 0; i < count; i++ {
		a := n / count
		if i < n%count {
			a++
		}
		if a == 0 {
			continue
		}
		s.parts = append(s.parts, particle{
			x:   x + (s.rng.Float64()-0.5)*2,
			y:   y,
			vx:  float64(dir)*speed*(0.4+0.6*s.rng.Float64()) + (s.rng.Float64()-0.5)*6,
			vy:  -3 - s.rng.Float64()*7,
			amt: a,
		})
	}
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
			case '│', '├', '┃', '║', '▏', '▕':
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
		if x < 0 || y < 0 || x >= m.w-1 || y >= len(lines)-1 {
			return // never the last column or row
		}
		if cells[y] == nil {
			cells[y] = map[int]string{}
		}
		cells[y][x] = v
	}
	pixels := m.snowArt() // kitty: snow is pictures
	draw := m.pileRenderer
	switch {
	case draw != nil:
	case pixels:
		draw = func(_ Styles, s *snowState, put func(x, y int, cell string)) { m.kittyPiles(s, put) }
	default:
		draw = edgePiles
	}
	draw(st, s, put)
	m.drawPlow(put)
	for _, f := range s.flakes {
		x, y := int(math.Floor(f.x)), int(math.Floor(f.y))
		if !s.open(x, y) {
			continue
		}
		if _, taken := cells[y][x]; taken {
			continue
		}
		if pixels {
			put(x, y, m.spriteCell(flakeSprite(f)))
			continue
		}
		var g string
		switch {
		case f.depth == 0:
			g = far.Render("·")
		case f.depth == 1:
			g = mid.Render([]string{"∙", "•"}[int(f.phase*10)%2])
		default:
			g = near.Render([]string{"*", "❄", "*"}[int(f.phase*10)%3])
		}
		put(x, y, g)
	}
	for _, p := range s.parts {
		x, y := int(math.Floor(p.x)), int(math.Floor(p.y))
		if !s.open(x, y) {
			continue
		}
		if pixels {
			put(x, y, m.spriteCell(partSprite(p)))
			continue
		}
		sp := math.Hypot(p.vx, p.vy)
		g := "·"
		switch {
		case p.age < 0.35 && sp > 14:
			g = "❄"
		case p.age < 0.8 && sp > 6:
			g = "*"
		case p.age < 1.6:
			g = "•"
		}
		fade := math.Max(0.25, 1-p.age/2.5)
		col := Color{Light: mix(st.T.Faint.Light, st.T.Snow.Light, fade), Dark: mix(st.T.Faint.Dark, st.T.Snow.Dark, fade)}
		put(x, y, st.r.NewStyle().Foreground(col).Render(g))
	}
	for y, row := range cells {
		if y >= 0 && y < len(lines) {
			lines[y] = spliceCells(lines[y], row)
			if ansi.StringWidth(lines[y]) > m.w {
				lines[y] = ansi.Truncate(lines[y], m.w, "")
			}
		}
	}
	return lines
}

// A pileRenderer draws the settled snow (s.drifts) by calling put for
// each cell it covers.
type pileRenderer func(st Styles, s *snowState, put func(x, y int, cell string))

const eighths = "▁▂▃▄▅▆▇█"

// edgePiles draws drifts rising from the ground: the bottom of the ground
// row is the box edge (▁) or the top of the header rule (▔), so a column h
// eighths high is the h-th eighth block in the ground row (snow covering
// the line), then h-8 and h-16 in the rows above. Lower snow is a cooler
// grey-blue, the crest the brightest; the first eighths blend out of the
// line's colour, so a drift's tips read as the line turning white.
func edgePiles(st Styles, s *snowState, put func(x, y int, cell string)) {
	snow := st.Hex(st.T.Snow)
	slope := mix(st.Hex(st.T.Muted), snow, 0.6)
	cache := map[string]lipgloss.Style{}
	style := func(hex string) lipgloss.Style {
		if c, ok := cache[hex]; ok {
			return c
		}
		c := st.r.NewStyle().Foreground(lipgloss.Color(hex))
		cache[hex] = c
		return c
	}
	// Each run of snowy cells on a row is one drift; its colour scales to
	// its own crest.
	peak := map[[2]int]int{}
	for k, h := range s.piles {
		if _, done := peak[k]; done || h <= 0 {
			continue
		}
		a, b := k[0], k[0]
		for s.piles[[2]int{a - 1, k[1]}] > 0 {
			a--
		}
		for s.piles[[2]int{b + 1, k[1]}] > 0 {
			b++
		}
		top := 0
		for x := a; x <= b; x++ {
			top = max(top, s.piles[[2]int{x, k[1]}])
		}
		for x := a; x <= b; x++ {
			peak[[2]int{x, k[1]}] = top
		}
	}
	for k, h := range s.piles {
		if h <= 0 {
			continue
		}
		x, gy := k[0], k[1]
		line := st.Hex(st.T.Border)
		if gy < len(s.grid) && x < len(s.grid[gy]) && s.grid[gy][x] == ' ' {
			line = st.Hex(st.T.Faint) // the header rule
		}
		c := mix(slope, snow, math.Pow(math.Min(1, float64(h)/float64(max(peak[k], 1))), 0.6))
		if h <= 2 {
			c = mix(line, c, 0.55+0.2*float64(h))
		}
		for r := 0; r < 3; r++ {
			part := h - 8*r
			y := gy - r
			if part <= 0 || y < 0 {
				break
			}
			if r == 0 && !s.ground(x, y) || r > 0 && !s.blank(x, y) {
				break
			}
			put(x, y, style(c).Render(string([]rune(eighths)[min(part, 8)-1])))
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
	if m.snow.on && msg.Action == tea.MouseActionMotion {
		// Moves are swept at the next tick: a fast drag over SSH sends
		// hundreds a second, and each would otherwise redraw the screen.
		m.lastMouseX = msg.X
		m.snow.queue(msg.X, msg.Y, clock())
		m.quiet = true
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
