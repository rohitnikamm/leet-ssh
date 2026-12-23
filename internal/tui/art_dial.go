package tui

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/rohitnikamm/leet/internal/images"
)

// The progress dial in kitty terminals: a 270° ring traced with the
// midpoint circle algorithm (a disc minus a disc), so every octant steps
// evenly and the stroke is a constant width. Each difficulty's arc is lit
// as far as you have solved in two flat tones (body and a 1-px lit rim)
// and the rest is a dim track with a lighter outer and darker inner edge.
// The count is in plain pixel numerals; "/4152" and "Solved" under it stay
// terminal text.

// dialGeom is the dial's pixel size for a gw×gh-cell gauge.
type dialGeom struct {
	gw, gh                      int // cells
	pw, ph, cx, cy, ro, ri, top int // art pixels
}

func dialGeomFor(gw, gh int) dialGeom {
	if gw == 22 && gh == 11 { // the mockup's own
		return dialGeom{gw, gh, 110, 125, 55, 66, 54, 45, 34}
	}
	pw := 5 * gw
	ph := int(math.Round(float64(gh) * 125 / 11))
	ro := min(pw/2, int(float64(ph)*66/125)) - 1
	ri := ro - max(int(math.Round(float64(ro)*9/54)), 5)
	cy := int(math.Round(float64(ph) * 66 / 125))
	return dialGeom{gw, gh, pw, ph, pw / 2, cy, ro, ri, cy - 32}
}

// midpointHalfWidths is, for each row offset 0..R, the half width of a
// midpoint-circle disc of radius R.
func midpointHalfWidths(R int) []int {
	hw := make([]int, R+1)
	for i := range hw {
		hw[i] = -1
	}
	x, y, e := R, 0, 1-R
	for x >= y {
		hw[y] = max(hw[y], x)
		if x <= R {
			hw[x] = max(hw[x], y)
		}
		y++
		if e < 0 {
			e += 2*y + 1
		} else {
			x--
			e += 2*(y-x) + 1
		}
	}
	return hw
}

type dialSeg struct {
	lo, hi, cut float64
	col         pix
}

// dialSegs is gaugeSegs in radians: 225° clockwise through 270°, 8° gaps.
func dialSegs(cs []diffCount, cols []pix) []dialSeg {
	_, tot := sums(cs)
	if tot == 0 {
		return nil
	}
	start, sweep, gap := 225*math.Pi/180, 270*math.Pi/180, 8*math.Pi/180
	usable := sweep - gap*float64(len(cs)-1)
	a := start
	var out []dialSeg
	for i, c := range cs {
		if c.total == 0 {
			continue
		}
		span := usable * float64(c.total) / float64(tot)
		a0, a1 := a, a-span
		cut := a0 - span*float64(c.solved)/float64(c.total)
		if c.solved > 0 && a0-cut < 4*math.Pi/180 {
			cut = a0 - 4*math.Pi/180
		}
		out = append(out, dialSeg{a1, a0, cut, cols[i]})
		a -= span + gap
	}
	return out
}

func whichSeg(segs []dialSeg, ang float64) (int, float64) {
	for i, s := range segs {
		for k := -1; k <= 1; k++ {
			if aa := ang + float64(k)*2*math.Pi; s.lo <= aa && aa <= s.hi {
				return i, aa
			}
		}
	}
	return -1, 0
}

// dialColours are what the dial is painted with.
type dialColours struct {
	arcs       []pix // per difficulty, as in cs
	base, text pix
}

func (m *Model) dialColours(cs []diffCount) dialColours {
	st := m.st
	lightBase := st.T.Base
	if st.T.Name == "leet" {
		lightBase = "#FAF7F2"
	}
	dc := dialColours{base: hexPix(st.Hex(Color{Light: lightBase, Dark: st.T.Base})), text: hexPix(st.Hex(st.T.Text))}
	for _, c := range cs {
		dc.arcs = append(dc.arcs, hexPix(st.Hex(c.c)))
	}
	return dc
}

// dialImage draws the dial for cs at geometry g.
func dialImage(cs []diffCount, dc dialColours, g dialGeom) *image.NRGBA {
	im := nrgba(g.pw, g.ph)
	white, black := c3(255, 255, 255), c3(0, 0, 0)
	ho, hi := midpointHalfWidths(g.ro), midpointHalfWidths(g.ri)
	segs := dialSegs(cs, dc.arcs)
	mid := float64(g.ro+g.ri) / 2
	type cell struct {
		i     int
		aa, d float64
	}
	size := 2*g.ro + 1
	ring := make([]cell, size*size)
	for i := range ring {
		ring[i].i = -1
	}
	at := func(dx, dy int) int {
		if dx < -g.ro || dx > g.ro || dy < -g.ro || dy > g.ro {
			return -1
		}
		return ring[(dy+g.ro)*size+dx+g.ro].i
	}
	for dy := -g.ro; dy <= g.ro; dy++ {
		wo, wi := ho[abs(dy)], -1
		if abs(dy) <= g.ri {
			wi = hi[abs(dy)]
		}
		for dx := -wo; dx <= wo; dx++ {
			if abs(dx) <= wi {
				continue
			}
			if i, aa := whichSeg(segs, math.Atan2(float64(-dy), float64(dx))); i >= 0 {
				ring[(dy+g.ro)*size+dx+g.ro] = cell{i, aa, math.Hypot(float64(dx), float64(dy))}
			}
		}
	}
	for dy := -g.ro; dy <= g.ro; dy++ {
		for dx := -g.ro; dx <= g.ro; dx++ {
			c := ring[(dy+g.ro)*size+dx+g.ro]
			if c.i < 0 {
				continue
			}
			s := segs[c.i]
			edge := at(dx+1, dy) != c.i || at(dx-1, dy) != c.i || at(dx, dy+1) != c.i || at(dx, dy-1) != c.i
			outer, inner := edge && c.d > mid, edge && c.d < mid
			var col pix
			if c.aa >= s.cut {
				col = s.col
				if outer {
					col = s.col.mix(white, 0.35)
				}
			} else {
				dim := dc.base.mix(s.col, 0.30)
				switch {
				case outer:
					col = dim.mix(s.col, 0.12)
				case inner:
					col = dim.mix(black, 0.22)
				default:
					col = dim
				}
			}
			setPix(im, g.cx+dx, g.cy+dy, col)
		}
	}
	solved, _ := sums(cs)
	if n, ok := dialNumber(fmt.Sprint(solved), g, hi); ok {
		for _, p := range n {
			setPix(im, p.X, p.Y, dc.text)
		}
	}
	return im
}

// dialDigits are v2's numerals: 5×7, rounded with Scale2x.
var dialDigits = map[rune][7]string{
	'0': {".###.", "#...#", "#..##", "#.#.#", "##..#", "#...#", ".###."},
	'1': {"..#..", ".##..", "..#..", "..#..", "..#..", "..#..", ".###."},
	'2': {".###.", "#...#", "....#", "...#.", "..#..", ".#...", "#####"},
	'3': {"####.", "....#", "....#", ".###.", "....#", "....#", "####."},
	'4': {"...#.", "..##.", ".#.#.", "#..#.", "#####", "...#.", "...#."},
	'5': {"#####", "#....", "####.", "....#", "....#", "#...#", ".###."},
	'6': {"..##.", ".#...", "#....", "####.", "#...#", "#...#", ".###."},
	'7': {"#####", "....#", "...#.", "..#..", ".#...", ".#...", ".#..."},
	'8': {".###.", "#...#", "#...#", ".###.", "#...#", "#...#", ".###."},
	'9': {".###.", "#...#", "#...#", ".####", "....#", "...#.", ".##.."},
}

// scale2x is EPX: each pixel becomes four, rounding diagonals.
func scale2x(rows []string) [][]bool {
	h, w := len(rows), len(rows[0])
	g := func(x, y int) bool { return x >= 0 && x < w && y >= 0 && y < h && rows[y][x] == '#' }
	out := make([][]bool, 2*h)
	for i := range out {
		out[i] = make([]bool, 2*w)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			P := g(x, y)
			A, B, C, D := g(x, y-1), g(x+1, y), g(x-1, y), g(x, y+1)
			e := [4]bool{P, P, P, P}
			if C == A && C != D && A != B {
				e[0] = A
			}
			if A == B && A != C && B != D {
				e[1] = B
			}
			if D == C && D != B && C != A {
				e[2] = C
			}
			if B == D && B != A && D != C {
				e[3] = D
			}
			out[2*y][2*x], out[2*y][2*x+1], out[2*y+1][2*x], out[2*y+1][2*x+1] = e[0], e[1], e[2], e[3]
		}
	}
	return out
}

// numeral is digit ch at zoom 2 (20×28, the mockup's) or 1 (10×14).
func numeral(ch rune, zoom int) [][]bool {
	d := dialDigits[ch]
	g := scale2x(d[:])
	out := make([][]bool, 0, len(g)*zoom)
	for _, row := range g {
		r := make([]bool, 0, len(row)*zoom)
		for _, v := range row {
			for k := 0; k < zoom; k++ {
				r = append(r, v)
			}
		}
		for k := 0; k < zoom; k++ {
			out = append(out, r)
		}
	}
	return out
}

// dialNumber places the count's pixels: v2's big numerals where the
// mockup has them, moved down a little or set closer or smaller when a
// long count would touch the ring. The text rows under it stay clear.
func dialNumber(n string, g dialGeom, hi []int) ([]image.Point, bool) {
	textTop := g.ph * (g.gh/2 + 1) / g.gh // the top of the "/4152" row
	for _, style := range []struct{ zoom, gap int }{{2, 4}, {2, 2}, {1, 2}} {
		gw, gh := 10*style.zoom, 14*style.zoom
		width := len(n)*gw + (len(n)-1)*style.gap
		x0 := int(math.RoundToEven(float64(g.cx) + 0.5 - float64(width)/2))
		top := g.top
		if style.zoom == 1 {
			top = g.top + 7
		}
		for ; top+gh <= textTop; top++ {
			var pts []image.Point
			fits := true
			for i, ch := range n {
				for y, row := range numeral(ch, style.zoom) {
					for x, on := range row {
						if !on {
							continue
						}
						px, py := x0+i*(gw+style.gap)+x, top+y
						dx, dy := abs(px-g.cx), abs(py-g.cy)
						if dy > g.ri || dx > hi[dy]-2 {
							fits = false
						}
						pts = append(pts, image.Pt(px, py))
					}
				}
			}
			if fits {
				return pts, true
			}
		}
	}
	return nil, false
}

// dialArt is the gauge as pixel art, gw×gh cells, with the total and
// "Solved" as text in the middle; false when this session keeps the
// character dial.
func (m *Model) dialArt(slot int, cs []diffCount, gw, gh int) ([]string, bool) {
	if !m.kittyArt() || gw < 12 || gh < 6 {
		return nil, false
	}
	g := dialGeomFor(gw, gh)
	dc := m.dialColours(cs)
	solved, total := sums(cs)
	if _, ok := dialNumber(fmt.Sprint(solved), g, midpointHalfWidths(g.ri)); !ok {
		return nil, false
	}
	key := fmt.Sprintf("dial:%v:%v:%dx%d", cs, dc, gw, gh)
	id := artDialID + uint32(slot)
	m.sendArt(id, key, g.pw, g.ph, func() image.Image { return dialImage(cs, dc, g) }, gw, gh)
	// The text cells: the total and "Solved", where gauge() puts them.
	st := m.st
	text := map[int]map[int]string{}
	place := func(x, y int, s string, style func(...string) string) {
		if text[y] == nil {
			text[y] = map[int]string{}
		}
		for i, r := range s {
			text[y][x+i] = style(string(r))
		}
	}
	sub := fmt.Sprintf("/%d", total)
	place(gw/2-len(sub)/2, gh/2+1, sub, st.Muted.Render)
	place(gw/2-3, gh/2+2, "Solved", st.Muted.Render)
	lines := make([]string, gh)
	for r := 0; r < gh; r++ {
		var b strings.Builder
		for c := 0; c < gw; {
			if s, ok := text[r][c]; ok {
				b.WriteString(s)
				c++
				continue
			}
			n := 0
			for c+n < gw && text[r][c+n] == "" {
				n++
			}
			b.WriteString(images.KittyRun(id, r, c, n))
			c += n
		}
		lines[r] = b.String()
	}
	return lines, true
}
