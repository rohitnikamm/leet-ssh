package tui

import (
	"image"
	"image/color"
	"math"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rohitnikamm/leet/internal/images"
)

// The snowplow clears a box top when its snow gets deep: it drives in at
// one end, pushes the snow ahead of its blade into a mound no taller than
// itself (the excess sprays over the blade), and the mound tips off the
// far end as falling snow. Behind it the edge is clean. Every eighth goes
// somewhere: into the mound, onto a lower surface, or off the bottom.

const (
	plowW        = 6    // columns
	plowH        = 2    // rows
	plowSpeed    = 16.0 // columns a second
	plowMound    = 16   // eighths: the mound never stands taller than the plow
	plowDeep     = 6    // eighths of snow on average that call the plow
	plowMinRun   = 12   // box tops narrower than this are left alone
	plowCooldown = 180.0
	plowCheck    = 1.0 // seconds between looks for deep snow
	meltEvery    = 2.0 // reduced motion: seconds per eighth melted off a deep box
)

type plowState struct {
	y    int     // the ground row it drives on
	a, b int     // the box top it clears
	x    float64 // its left column (it faces right)
	roof int     // flakes that landed on it
}

func (p *plowState) left() int { return int(math.Floor(p.x)) }

// blade is the column of its blade; the mound sits just ahead of it.
func (p *plowState) blade() int { return p.left() + plowW - 1 }

// level is how snowed-on it looks, 0 to 3.
func (p *plowState) level() int { return min(p.roof/2, 3) }

// blocked: the plow stands on (x, y).
func (s *snowState) blocked(x, y int) bool {
	p := s.plow
	return p != nil && y == p.y && x >= p.left() && x < p.left()+plowW
}

// deepest is the box top with the most snow on average: its row, its
// columns and that average in eighths.
func (s *snowState) deepest() (y, a, b int, avg float64) {
	for gy := 3; gy < s.h-1 && gy < len(s.grid); gy++ {
		for x := 0; x < s.w-1; x++ {
			if !s.edge(x, gy) {
				continue
			}
			ra, rb := x, x
			for s.edge(rb+1, gy) {
				rb++
			}
			x = rb
			if rb-ra+1 < plowMinRun {
				continue
			}
			sum := 0
			for c := ra; c <= rb; c++ {
				sum += s.piles[[2]int{c, gy}]
			}
			if v := float64(sum) / float64(rb-ra+1); v > avg {
				y, a, b, avg = gy, ra, rb, v
			}
		}
	}
	return
}

// callPlow starts a pass over the deepest box top (P, or deep snow);
// false when there is nothing to clear or it can't run.
func (s *snowState) callPlow() bool {
	if s.plow != nil || s.noPlow || s.still || s.grid == nil {
		return false
	}
	y, a, b, avg := s.deepest()
	if avg <= 0 {
		return false
	}
	s.plow = &plowState{y: y, a: a, b: b, x: float64(a - plowW + 1)}
	s.plowNext = s.t + plowCooldown
	s.scoop(a-plowW+1, a)
	return true
}

// plowStep drives the plow dt seconds on, calls it when a box top is
// deep, and with reduced motion melts deep snow instead.
func (s *snowState) plowStep(dt float64) {
	if s.grid == nil {
		return
	}
	if p := s.plow; p != nil {
		// A resize or a screen change that moved its box: it leaves.
		if s.noPlow || s.still || !s.sameRun(p) {
			s.plow = nil
			return
		}
		old := p.left()
		p.x += plowSpeed * dt
		s.scoop(old+plowW, p.left()+plowW-1)
		// Snow ahead that stands taller than the plow spills over it.
		if k := [2]int{p.blade() + 1, p.y}; s.piles[k] > plowMound && p.blade()+1 <= p.b {
			s.spray(float64(k[0]), float64(p.y-plowH)+0.2, s.piles[k]-plowMound, 1)
			s.piles[k] = plowMound
		}
		if p.left() > p.b {
			s.plow = nil // through the far end
		}
		return
	}
	if s.t < s.lastLook+plowCheck {
		return
	}
	s.lastLook = s.t
	if s.still {
		s.melt()
		return
	}
	if s.t >= s.plowNext && !s.noPlow {
		if _, _, _, avg := s.deepest(); avg >= plowDeep {
			s.callPlow()
		}
	}
}

// sameRun: the plow's box top is still where it was.
func (s *snowState) sameRun(p *plowState) bool {
	if !s.edge(p.a, p.y) || !s.edge(p.b, p.y) || s.edge(p.a-1, p.y) || s.edge(p.b+1, p.y) {
		return false
	}
	for x := p.a; x <= p.b; x++ {
		if !s.edge(x, p.y) {
			return false
		}
	}
	return true
}

// scoop takes the snow off columns a..b (now under the plow) and pushes
// it ahead of the blade.
func (s *snowState) scoop(a, b int) {
	p := s.plow
	for x := max(a, p.a); x <= min(b, p.b); x++ {
		k := [2]int{x, p.y}
		n := s.piles[k]
		delete(s.piles, k)
		for ; n > 0; n-- {
			s.push()
		}
	}
}

// push puts one eighth at the front of the mound: on the column ahead of
// the blade up to the plow's height (rolling on ahead when the mound's
// slope would be too steep), sprayed over the blade above that, and off
// the end of the box once the blade gets there.
func (s *snowState) push() {
	p := s.plow
	front := p.blade() + 1
	if front > p.b || !s.ground(front, p.y) {
		s.spray(float64(min(front, p.b+1)), float64(p.y)-0.5, 1, 0.5) // tips off the end
		return
	}
	k := [2]int{front, p.y}
	h := s.piles[k]
	if h >= min(plowMound, s.peakCap(front, p.y)) {
		s.spray(float64(front), float64(p.y-plowH)+0.2, 1, 1)
		return
	}
	if ahead := s.piles[[2]int{front + 1, p.y}]; s.ground(front+1, p.y) && h+1-ahead > settleRepose {
		if out, ok := s.roll(front+1, p.y); !ok {
			s.spray(float64(out), float64(p.y)-0.5, 1, 0.5)
		}
		return
	}
	s.piles[k] = h + 1
}

// spray throws n eighths forward from (x, y) at about the plow's speed
// times f, with a little lift.
func (s *snowState) spray(x, y float64, n int, f float64) {
	if s.still || len(s.parts) >= partCapAll {
		s.fallen += n
		return
	}
	s.parts = append(s.parts, particle{
		x: x + s.rng.Float64()*0.8, y: y,
		vx:  plowSpeed * f * (0.6 + 0.8*s.rng.Float64()),
		vy:  -2 - 4*s.rng.Float64()*f,
		amt: n,
	})
}

// melt takes an eighth off the top of the deepest box's snow (reduced
// motion, where no plow comes) and lets the rest settle.
func (s *snowState) melt() {
	if s.t < s.lastMelt+meltEvery {
		return
	}
	y, a, b, avg := s.deepest()
	if avg < plowDeep {
		return
	}
	s.lastMelt = s.t
	top, at := 0, a
	for x := a; x <= b; x++ {
		if h := s.piles[[2]int{x, y}]; h > top {
			top, at = h, x
		}
	}
	for x := a; x <= b; x++ { // every column at the top loses one
		if k := [2]int{x, y}; s.piles[k] >= top-1 && s.piles[k] > 0 {
			s.piles[k]--
			if s.piles[k] == 0 {
				delete(s.piles, k)
			}
		}
	}
	s.slump(max(at-1, a), min(at+1, b), y)
}

// ---- drawing --------------------------------------------------------------

// The plow in Terminal.app: 6×4 pixels in half blocks. W is snow, which
// rises with its level.
var plowPal = map[byte]string{
	'W': "#f5f7fd", 'Y': "#f0c030", 'B': "#7ec8e3", 'S': "#c8d0dc", 's': "#96a0af", 'R': "#e04848", 'G': "#6e6e7c",
}

func plowPixels(level int) [4]string {
	rows := [4]string{"......", "..YB.S", "RYYYYS", ".G.G.s"}
	b := []byte(rows[0])
	if level >= 1 {
		b[2] = 'W'
	}
	if level >= 2 {
		b[3] = 'W'
	}
	rows[0] = string(b)
	if level >= 3 {
		rows[2] = "RYYYWS"
	}
	return rows
}

// plowCells draws the plow in half blocks: cells[row][col], "" for a
// cell it leaves alone.
func plowCells(st Styles, level int) [plowH][plowW]string {
	px := plowPixels(level)
	var out [plowH][plowW]string
	for r := 0; r < plowH; r++ {
		for c := 0; c < plowW; c++ {
			top, bot := px[2*r][c], px[2*r+1][c]
			switch {
			case top != '.' && bot != '.':
				out[r][c] = st.r.NewStyle().Foreground(lipgloss.Color(plowPal[top])).Background(lipgloss.Color(plowPal[bot])).Render("▀")
			case top != '.':
				out[r][c] = st.r.NewStyle().Foreground(lipgloss.Color(plowPal[top])).Render("▀")
			case bot != '.':
				out[r][c] = st.r.NewStyle().Foreground(lipgloss.Color(plowPal[bot])).Render("▄")
			}
		}
	}
	return out
}

// The plow in Ghostty and other kitty terminals: a 24×16 picture.
var plowHiPal = map[byte]string{
	'K': "#2a1f1a", 'Y': "#f2c12e", 'L': "#ffe27e", 'y': "#c48f18", 'O': "#ff8c1a", 'o': "#ffd27a", 'B': "#7ec8e3", 'b': "#4f8fb3", 'H': "#eaf8ff",
	'S': "#e3e8f0", 's': "#a9b4c2", 'd': "#6c7684", 'R': "#e04848", 'r': "#ff9d9d", 'G': "#34343e", 'g': "#565664", 'h': "#c9ced8", 'W': "#f5f7fd", 'w': "#c9d0e4",
	'X': "#22222a", 'e': "#8a8f9c", 'm': "#e9a21c",
}

// plowArt is the 24×16 plow with its beacon lit (glow) or not and snow
// on it to level 0-3.
func plowArt(glow bool, level int) [16][24]byte {
	var c [16][24]byte
	for y := range c {
		for x := range c[y] {
			c[y][x] = '.'
		}
	}
	px := func(x, y int, k byte) {
		if x >= 0 && x < 24 && y >= 0 && y < 16 {
			c[y][x] = k
		}
	}
	rect := func(x0, y0, x1, y1 int, k byte) {
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				px(x, y, k)
			}
		}
	}
	wheel := func(cx, cy, r float64) {
		for y := 0; y < 16; y++ {
			for x := 0; x < 24; x++ {
				d := math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy)
				if d <= r {
					c[y][x] = 'G'
				}
				if d <= r*0.42 {
					c[y][x] = 'h'
				}
			}
		}
		px(int(cx)-1, int(cy)-2, 'g')
		px(int(cx), int(cy)-2, 'g')
	}
	rect(1, 9, 19, 11, 'Y')
	rect(1, 9, 19, 9, 'L')
	rect(1, 11, 19, 11, 'y')
	px(0, 9, 'r')
	rect(0, 10, 0, 11, 'R')
	rect(2, 7, 7, 8, 'Y')
	rect(2, 7, 7, 7, 'L')
	rect(8, 3, 15, 8, 'Y')
	rect(8, 3, 15, 3, 'L')
	rect(15, 3, 15, 8, 'y')
	rect(9, 4, 10, 7, 'B')
	rect(12, 4, 14, 7, 'B')
	rect(14, 4, 14, 7, 'b')
	px(9, 4, 'H')
	px(12, 4, 'H')
	px(13, 4, 'H')
	rect(16, 6, 19, 8, 'Y')
	rect(16, 6, 19, 6, 'L')
	px(19, 7, 'o')
	px(19, 8, 'y')
	rect(6, 1, 6, 6, 'e')
	px(6, 0, 'd')
	if level >= 1 { // roof snow
		rect(9, 2, 14, 2, 'W')
		px(8, 2, 'w')
		px(15, 2, 'w')
	}
	if level >= 2 {
		px(10, 1, 'W')
		px(13, 1, 'W')
		rect(16, 5, 18, 5, 'W') // hood
		px(19, 5, 'w')
	}
	if glow { // the beacon
		rect(11, 0, 12, 1, 'o')
		px(11, 0, 'W')
		px(10, 0, 'm')
		px(13, 0, 'm')
	} else {
		rect(11, 0, 12, 1, 'O')
		px(11, 0, 'o')
	}
	if level >= 3 { // a load on the deck
		rect(2, 5, 7, 6, 'W')
		rect(3, 4, 5, 4, 'W')
		px(7, 5, 'w')
		px(2, 6, 'w')
	}
	rect(2, 12, 8, 12, 'X')
	rect(12, 12, 18, 12, 'X')
	wheel(5, 13.4, 2.6)
	wheel(15, 13.4, 2.6)
	rect(19, 10, 21, 10, 'd')
	rect(19, 11, 20, 11, 's')
	for y := 5; y < 16; y++ { // the curved blade
		lip := y <= 6 || y >= 14
		f := 22
		if lip {
			f = 23
		}
		c[y][f] = 'S'
		c[y][f-1] = 's'
		if !lip {
			c[y][23] = '.'
			if y >= 7 && y <= 13 {
				c[y][f-2] = 'd'
			}
		}
	}
	px(23, 5, 'S')
	px(22, 5, 'S')
	px(23, 6, 'S')
	rect(21, 15, 23, 15, 'd')
	if level >= 3 {
		rect(21, 4, 22, 4, 'W')
	}
	return c
}

func plowImage(glow bool, level int) *image.RGBA {
	art := plowArt(glow, level)
	img := image.NewRGBA(image.Rect(0, 0, 24, 16))
	for y := range art {
		for x, k := range art[y] {
			if k == '.' {
				continue
			}
			v, _ := strconv.ParseUint(plowHiPal[k][1:], 16, 32)
			img.Set(x, y, color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff})
		}
	}
	return img
}

// plowKittyID is the image id for one look of the plow.
func plowKittyID(glow bool, level int) uint32 {
	id := uint32(0x7e1000 + level*2)
	if glow {
		id++
	}
	return id
}

// drawPlow puts the plow on the frame, clipped to its box top (it drives
// in at one end and out at the other) and to the window.
func (m *Model) drawPlow(put func(x, y int, cell string)) {
	p := m.snow.plow
	if p == nil || m.prob != nil || !m.snow.sameRun(p) {
		return // (a resize moved its box: it leaves at the next tick)
	}
	glow := int(m.snow.t*3)%2 == 1
	level := p.level()
	var cells [plowH][plowW]string
	if m.o.Images == images.Kitty && m.o.Send != nil {
		id := plowKittyID(glow, level)
		if !m.plowSent[id] {
			m.o.Send(images.KittyTransmitSprite(id, plowImage(glow, level), plowW, plowH, 8))
			m.plowSent[id] = true
		}
		for r := 0; r < plowH; r++ {
			for c := 0; c < plowW; c++ {
				cells[r][c] = images.KittyCell(id, r, c)
			}
		}
	} else {
		cells = plowCells(m.st, level)
	}
	for r := 0; r < plowH; r++ {
		y := p.y - plowH + 1 + r
		for c := 0; c < plowW; c++ {
			x := p.left() + c
			if x < p.a || x > p.b || cells[r][c] == "" {
				continue
			}
			put(x, y, cells[r][c])
		}
	}
}

// callPlow is P: the plow now, whatever the snow's depth.
func (m *Model) callPlow() tea.Cmd {
	switch {
	case !m.snow.on:
		return m.setFlash("No snow to clear · * brings it back", false)
	case !m.anim:
		return m.setFlash("The plow stays parked with animations off", false)
	case m.snow.plow != nil:
		return nil
	case !m.snow.callPlow():
		return m.setFlash("No snow on the boxes to clear yet", false)
	}
	return nil
}
