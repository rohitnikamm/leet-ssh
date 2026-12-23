package tui

import (
	"math"
	"math/rand"
	"sort"
	"strings"

	"github.com/muesli/termenv"
)

// The advent tree, as pixel art: a four-tier spruce with snow on its boughs,
// a gold garland, 24 bulbs (one per December day you solve something), a
// star for Christmas Day, a trunk, four presents and a drift of snow. Each
// cell is two pixels stacked (▀ with a foreground and a background), so a
// 38-pixel-wide, 52-pixel-tall scene takes 38×26 cells. Scale 0.74 draws a
// 28-column version for smaller windows.

type pix struct {
	r, g, b uint8
	ok      bool
}

func c3(r, g, b int) pix { return pix{uint8(r), uint8(g), uint8(b), true} }

func (c pix) mix(d pix, t float64) pix {
	t = math.Max(0, math.Min(1, t))
	f := func(a, b uint8) int { return int(float64(a) + (float64(b)-float64(a))*t) }
	return c3(f(c.r, d.r), f(c.g, d.g), f(c.b, d.b))
}

func (c pix) hex() string {
	const digits = "0123456789abcdef"
	b := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i, v := range []uint8{c.r, c.g, c.b} {
		b[1+2*i], b[2+2*i] = digits[v>>4], digits[v&15]
	}
	return string(b)
}

var (
	treeGreens = []pix{c3(12, 38, 28), c3(18, 56, 38), c3(26, 76, 48), c3(38, 98, 58), c3(60, 126, 70), c3(96, 158, 86)}
	bulbColors = []pix{c3(255, 82, 82), c3(255, 190, 60), c3(96, 170, 255), c3(40, 214, 190), c3(236, 120, 236), c3(255, 140, 70)}
	gold       = c3(255, 206, 92)
	white      = c3(255, 255, 255)
	black      = c3(0, 0, 0)
)

type present struct {
	dx, w, h  float64
	box, ribn pix
}

// The presents in front of the trunk: red, green, blue, purple.
var presents = []present{
	{-15, 8, 6, c3(184, 44, 52), c3(246, 206, 104)},
	{-6, 5, 4, c3(58, 146, 96), c3(252, 210, 100)},
	{1, 9, 7, c3(46, 100, 162), c3(238, 238, 242)},
	{12, 6, 5, c3(150, 88, 176), c3(250, 230, 150)},
}

// treeScene is one frame of the tree.
type treeScene struct {
	w, h  int
	px    [][]pix
	cx    float64
	spots [][2]int // the bulbs, day 1 first (top) to day 24
	bg    pix      // the screen behind, for glows
	s     float64
	base  int // the ground line (presents stand on it)
}

func (t *treeScene) at(x, y int) pix {
	if y < 0 || y >= t.h || x < 0 || x >= t.w {
		return pix{}
	}
	return t.px[y][x]
}

func (t *treeScene) set(x, y int, c pix) {
	if y >= 0 && y < t.h && x >= 0 && x < t.w {
		t.px[y][x] = c
	}
}

func (t *treeScene) glow(x, y float64, c pix, r, a float64) {
	for yy := int(y - r); yy <= int(y+r); yy++ {
		for xx := int(x - r); xx <= int(x+r); xx++ {
			if yy < 0 || yy >= t.h || xx < 0 || xx >= t.w {
				continue
			}
			d := math.Hypot(float64(xx)-x, float64(yy)-y)
			if d < r {
				base := t.px[yy][xx]
				if !base.ok {
					base = t.bg
				}
				t.px[yy][xx] = base.mix(c, a*(1-d/r))
			}
		}
	}
}

// newTree draws the tree with the bulbs for lit days on and the star lit or
// not, at scale s (1: 38×52 pixels).
func newTree(lit map[int]bool, star bool, s float64, bg pix) *treeScene {
	W := int(math.Round(38 * s))
	H := int(math.Round(52 * s))
	t := &treeScene{w: W, h: H, s: s, bg: bg, cx: float64(W)/2 - 0.5, base: int(math.Round(47 * s))}
	t.px = make([][]pix, H)
	for i := range t.px {
		t.px[i] = make([]pix, W)
	}
	rnd := rand.New(rand.NewSource(3))
	mask := make([][]int, H)
	for i := range mask {
		mask[i] = make([]int, W)
	}
	sc := func(v float64) int { return int(math.Round(v * s)) }
	top := sc(5)
	treeBottom := sc(37) // rows below are trunk and ground
	type tier struct {
		y0, y1 int
		hw     float64
	}
	tiers := []tier{{top, sc(13), 5.5 * s}, {sc(9), sc(20), 9 * s}, {sc(15), sc(28), 12.5 * s}, {sc(22), sc(36), 16.5 * s}}
	for ti, tr := range tiers {
		for y := tr.y0; y <= tr.y1; y++ {
			f := float64(y-tr.y0) / float64(tr.y1-tr.y0)
			half := tr.hw*math.Pow(f, 0.85) + 0.5
			for x := 0; x < W; x++ {
				dx := float64(x) - t.cx
				droop := 0.0
				if f > 0.6 { // drooping bough tips
					droop = 1.8 * s * (0.5 + 0.5*math.Cos(dx*math.Pi/(3*s)))
				}
				if math.Abs(dx) <= half && float64(y) <= float64(tr.y1)-droop*(f-0.6)/0.4 {
					mask[y][x] = ti + 1
					lt := 0.62 - 0.42*dx/(half+1) + 0.18*f
					if f < 0.3 && ti > 0 { // shadow under the tier above
						lt -= 0.55 * (1 - f/0.3)
					}
					if math.Abs(dx)/(half+0.01) > 0.88 {
						lt -= 0.2
					}
					lt += rnd.Float64()*0.3 - 0.15
					lt = math.Max(0, math.Min(0.999, lt))
					t.px[y][x] = treeGreens[int(lt*float64(len(treeGreens)))]
				}
			}
		}
	}
	// Snow resting on the upper-left boughs.
	for ti, tr := range tiers {
		for x := 0; x < W; x++ {
			for y := tr.y0; y <= tr.y1; y++ {
				if mask[y][x] != ti+1 {
					continue
				}
				if y > tr.y0+2 && float64(x)-t.cx < tr.hw*0.6 && rnd.Float64() < 0.55 && y+1 < H && mask[y+1][x] != 0 && y >= tr.y1-3 {
					t.px[y][x] = c3(236, 242, 248).mix(c3(180, 196, 210), rnd.Float64()*0.4)
				}
				break
			}
		}
	}
	// A dark line under each tier.
	for ti, tr := range tiers {
		for x := 0; x < W; x++ {
			last := -1
			for y := tr.y0; y <= tr.y1; y++ {
				if mask[y][x] == ti+1 {
					last = y
				}
			}
			if last >= 0 && last+1 < H && mask[last+1][x] != 0 {
				t.px[last+1][x] = treeGreens[0]
			}
		}
	}
	// Garland swoops.
	for _, g := range [][3]float64{{12, 5, 1.5}, {19, 8.5, 2.2}, {27, 12, 2.8}, {35, 15.5, 3}} {
		yy, hw, sag := g[0]*s, g[1]*s, g[2]*s
		n := int(hw * 2)
		for i := 0; i <= n; i++ {
			x := t.cx - hw + float64(i)
			tt := float64(i) / float64(max(n, 1))
			y := yy - 4*s + tt*4*s + sag*math.Sin(tt*math.Pi)
			X, Y := int(math.Round(x)), int(math.Round(y))
			if Y >= 0 && Y < H && X >= 0 && X < W && mask[Y][X] != 0 {
				if i%3 != 0 {
					t.px[Y][X] = c3(236, 200, 120)
				} else {
					t.px[Y][X] = c3(255, 236, 180)
				}
			}
		}
	}
	// Bulb spots: inside the tree with a margin, spread out, top to bottom.
	inside := func(x, y int) bool {
		for _, d := range [][2]int{{-1, 0}, {0, 0}, {1, 0}, {2, 0}, {-1, 1}, {0, 1}, {1, 1}, {2, 1}} {
			X, Y := x+d[0], y+d[1]
			if Y < 0 || Y >= H || X < 0 || X >= W || mask[Y][X] == 0 {
				return false
			}
		}
		return true
	}
	var cands [][2]int
	for y := top + sc(5); y < sc(36); y++ {
		for x := 1; x < W-2; x++ {
			if inside(x, y) {
				cands = append(cands, [2]int{x, y})
			}
		}
	}
	rnd.Shuffle(len(cands), func(i, j int) { cands[i], cands[j] = cands[j], cands[i] })
	sort.SliceStable(cands, func(i, j int) bool { return cands[i][1] < cands[j][1] })
	var spots [][2]int
	for sp := 3.6 * s; sp > 1.4; sp -= 0.2 {
		spots = spots[:0]
		for _, c := range cands {
			ok := true
			for _, p := range spots {
				if math.Hypot(float64(c[0]-p[0]), float64(c[1]-p[1])) < sp {
					ok = false
					break
				}
			}
			if ok {
				spots = append(spots, c)
			}
		}
		if len(spots) >= 24 {
			break
		}
	}
	sort.SliceStable(spots, func(i, j int) bool {
		if spots[i][1] != spots[j][1] {
			return spots[i][1] < spots[j][1]
		}
		return spots[i][0] < spots[j][0]
	})
	if len(spots) > 24 {
		picked := make([][2]int, 24)
		for i := range picked {
			picked[i] = spots[int(math.Round(float64(i)*float64(len(spots)-1)/23))]
		}
		spots = picked
	}
	t.spots = spots
	big := s >= 0.9
	for i, p := range spots {
		day := i + 1
		x, y := p[0], p[1]
		if lit[day] {
			c := bulbColors[day%len(bulbColors)]
			for yy := y - 2; yy < y+4; yy++ {
				for xx := x - 2; xx < x+4; xx++ {
					if yy >= 0 && yy < H && xx >= 0 && xx < W && mask[yy][xx] != 0 {
						d := math.Hypot(float64(xx-x)-0.5, float64(yy-y)-0.5)
						t.px[yy][xx] = t.px[yy][xx].mix(c, math.Max(0, 0.38-d*0.12))
					}
				}
			}
			t.bulb(x, y, c, big)
			t.set(x, y, c.mix(white, 0.65))
		} else {
			t.bulb(x, y, c3(50, 52, 62), big)
			t.set(x, y, c3(96, 100, 114))
		}
	}
	// The star, with a halo when lit.
	sx, sy := int(t.cx), top-2
	sc0 := c3(104, 102, 98)
	if star {
		sc0 = gold
		for yy := 0; yy <= sy+4; yy++ {
			for xx := sx - 6; xx <= sx+6; xx++ {
				if !t.at(xx, yy).ok {
					if d := math.Hypot(float64(xx-sx), float64(yy-sy)); d < 5.5 {
						t.set(xx, yy, bg.mix(c3(130, 98, 32), math.Max(0, 0.85-d*0.16)))
					}
				}
			}
		}
	}
	for _, d := range [][2]int{{0, -2}, {0, -1}, {-2, 0}, {-1, 0}, {0, 0}, {1, 0}, {2, 0}, {0, 1}, {-1, 1}, {1, 1}, {-1, 2}, {1, 2}} {
		t.set(sx+d[0], sy+d[1], sc0)
	}
	if star {
		t.set(sx, sy, c3(255, 248, 220))
	} else {
		t.set(sx, sy, c3(140, 138, 132))
	}
	// Nothing of the tree below its last row (the drooping tips stop there).
	for y := treeBottom; y < H; y++ {
		for x := range t.px[y] {
			t.px[y][x] = pix{}
		}
	}
	// Trunk.
	tw := 1
	if !big {
		tw = 0
	}
	for y := treeBottom; y < t.base; y++ {
		for x := int(t.cx) - tw; x <= int(t.cx)+1; x++ {
			if float64(x) <= t.cx {
				t.set(x, y, c3(118, 78, 46))
			} else {
				t.set(x, y, c3(88, 56, 34))
			}
		}
	}
	// The snow drift.
	depth := max(H-t.base, 1)
	for y := t.base; y < H; y++ {
		for x := 0; x < W; x++ {
			d := math.Abs(float64(x)-t.cx) / (float64(W) / 2)
			k := float64(y-t.base) / float64(depth)
			if d < 1-k*0.6 {
				t.set(x, y, c3(232, 238, 246).mix(c3(168, 180, 200), k*0.7+d*0.3))
			}
		}
	}
	return t
}

func (t *treeScene) bulb(x, y int, c pix, big bool) {
	t.set(x, y, c)
	if big {
		t.set(x+1, y, c)
		t.set(x, y+1, c)
		t.set(x+1, y+1, c)
	}
}

// present draws present i: state 0 closed, 1 lid popping off, 2 open with
// light coming out (and sparks when sparks is set).
func (t *treeScene) present(i, state int, sparks bool, rnd *rand.Rand) {
	p := presents[i]
	s := t.s
	w := max(int(math.Round(p.w*s)), 3)
	h := max(int(math.Round(p.h*s)), 3)
	x0 := int(t.cx) + int(math.Round(p.dx*s))
	top := t.base - h
	dark, lite := p.box.mix(black, 0.35), p.box.mix(white, 0.25)
	bodyTop := top
	if state > 0 {
		bodyTop = top + 1
	}
	for y := bodyTop; y < t.base; y++ {
		for x := x0; x < x0+w; x++ {
			c := p.box
			switch x {
			case x0:
				c = lite
			case x0 + w - 1:
				c = dark
			}
			if x == x0+w/2 {
				c = p.ribn
			}
			t.set(x, y, c)
		}
	}
	if state == 0 {
		for x := x0 - 1; x < x0+w+1; x++ {
			if x < x0+w {
				t.set(x, top, lite)
			} else {
				t.set(x, top, p.box)
			}
		}
		t.set(x0+w/2, top, p.ribn)
		t.set(x0+w/2-1, top-1, p.ribn)
		t.set(x0+w/2+1, top-1, p.ribn)
		return
	}
	// The open mouth: a dark rim with warm light inside.
	for x := x0; x < x0+w; x++ {
		t.set(x, bodyTop, p.box.mix(black, 0.6))
	}
	inner := c3(210, 160, 90)
	if state == 2 {
		inner = c3(255, 224, 140)
	}
	for x := x0 + 1; x < x0+w-1; x++ {
		t.set(x, bodyTop, inner)
	}
	// The lid: popped up (1), then flipped up and tilted (2), bow on top.
	lift, tilt := 3, 0
	if state == 2 {
		lift, tilt = 6, 1
	}
	ly := bodyTop - int(math.Round(float64(lift)*math.Max(s, 0.75)))
	for i, x := 0, x0-1; x < x0+w+1; i, x = i+1, x+1 {
		yy := ly
		if i < (w+2)/2 {
			yy += tilt
		}
		t.set(x, yy, lite)
		t.set(x, yy+1, dark)
		if x == x0+w/2 {
			t.set(x, yy, p.ribn)
			t.set(x, yy+1, p.ribn)
		}
	}
	bx := x0 + w/2
	t.set(bx-1, ly-1, p.ribn)
	t.set(bx+1, ly-1, p.ribn)
	a := 0.35
	if state == 2 {
		a = 0.55
	}
	t.glow(float64(x0)+float64(w)/2, float64(bodyTop), c3(255, 230, 150), float64(w)*0.55+1.5, a)
	if state == 2 && sparks {
		pal := append(append([]pix(nil), bulbColors...), c3(255, 240, 190), white)
		for k := 0; k < w; k++ {
			t.set(x0+rnd.Intn(w), bodyTop-2-rnd.Intn(5), pal[rnd.Intn(len(pal))])
		}
	}
}

// presentsClosed draws all four presents shut.
func (t *treeScene) presentsAt(state []int, sparks bool, seed int64) {
	rnd := rand.New(rand.NewSource(seed))
	for i := range presents {
		t.present(i, state[i], sparks, rnd)
	}
}

// ---- frames -----------------------------------------------------------------

// treeRest is the tree on a normal day: lit bulbs, presents shut; the star
// and open presents once Christmas Day is solved.
func treeRest(lit map[int]bool, star bool, s float64, bg pix) *treeScene {
	t := newTree(lit, star, s, bg)
	if star {
		t.presentsAt([]int{2, 2, 2, 2}, false, 0)
	} else {
		t.presentsAt([]int{0, 0, 0, 0}, false, 0)
	}
	return t
}

const dailyFrames = 4

// treeDaily is frame n of a day's bulb lighting up: off, a white flash
// with a sparkle, a glow in its colour, then lit.
func treeDaily(n, day int, lit map[int]bool, s float64, bg pix) *treeScene {
	now := map[int]bool{}
	for d, v := range lit {
		now[d] = v
	}
	if n == 0 {
		delete(now, day)
	}
	t := newTree(now, false, s, bg)
	t.presentsAt([]int{0, 0, 0, 0}, false, 0)
	if day < 1 || day > len(t.spots) {
		return t
	}
	x, y := float64(t.spots[day-1][0]), float64(t.spots[day-1][1])
	c := bulbColors[day%len(bulbColors)]
	switch n {
	case 1:
		t.glow(x+0.5, y+0.5, c3(255, 250, 220), 6*t.s, 0.75)
		k := int(math.Round(3 * t.s))
		for i := -k; i <= k; i++ {
			t.set(int(x)+i, int(y), c3(255, 250, 220))
			t.set(int(x), int(y)+i, c3(255, 250, 220))
		}
		t.set(int(x), int(y), white)
	case 2:
		t.glow(x+0.5, y+0.5, c, 4*t.s, 0.45)
	}
	return t
}

const xmasFrames = 4

// treeChristmas is frame n of Christmas Day: 0 every bulb lit, star dark;
// 1 the star bursts alight; 2 a wave of light down the tree, gifts popping
// open one after another; 3 all open, sparks rising.
func treeChristmas(n int, s float64, bg pix) *treeScene {
	all := map[int]bool{}
	for d := 1; d <= 24; d++ {
		all[d] = true
	}
	t := newTree(all, n >= 1, s, bg)
	rnd := rand.New(rand.NewSource(int64(n * 11)))
	sx, sy := float64(int(t.cx)), float64(int(math.Round(5*s))-2)
	switch n {
	case 1:
		burst := c3(255, 206, 92).mix(c3(255, 255, 240), 0.4)
		for a := 0; a < 360; a += 45 {
			reach := 6
			if a%90 == 0 {
				reach = 9
			}
			for r := 3; r < int(math.Round(float64(reach)*math.Max(s, 0.8))); r++ {
				rad := float64(a) * math.Pi / 180
				t.set(int(math.Round(sx+float64(r)*math.Cos(rad))), int(math.Round(sy+float64(r)*math.Sin(rad)*0.9)), burst)
			}
		}
		t.glow(sx, sy, c3(255, 230, 150), 7*s, 0.5)
	case 2:
		lo, hi := 22*s, 32*s
		for _, p := range t.spots {
			if float64(p[1]) >= lo && float64(p[1]) <= hi {
				t.glow(float64(p[0])+0.5, float64(p[1])+0.5, c3(255, 245, 215), 2.6*s, 0.5)
			}
		}
	}
	state := []int{0, 0, 0, 0}
	switch n {
	case 2:
		state = []int{1, 0, 1, 0} // they pop open one after another
	case 3:
		state = []int{2, 2, 2, 2}
	}
	t.presentsAt(state, n == 3, int64(n*11))
	if n == 3 { // glitter in the air
		for i := 0; i < 18; i++ {
			x, y := rnd.Intn(t.w), rnd.Intn(int(30*s))
			if !t.at(x, y).ok {
				if rnd.Intn(2) == 0 {
					t.set(x, y, c3(255, 236, 170))
				} else {
					t.set(x, y, c3(236, 242, 250))
				}
			}
		}
	}
	return t
}

// twinkle brightens a few lit bulbs (frame k of a slow shimmer).
func (t *treeScene) twinkle(lit map[int]bool, k int) {
	rnd := rand.New(rand.NewSource(int64(k)))
	for i := 0; i < 3; i++ {
		day := 1 + rnd.Intn(24)
		if !lit[day] || day > len(t.spots) {
			continue
		}
		p := t.spots[day-1]
		c := bulbColors[day%len(bulbColors)].mix(white, 0.45)
		t.bulb(p[0], p[1], c, t.s >= 0.9)
		t.set(p[0], p[1], white)
	}
}

// lines draws the scene in half blocks: ▀ with the top pixel as
// foreground and the bottom one as background.
func (t *treeScene) lines(p termenv.Profile) []string {
	out := make([]string, 0, (t.h+1)/2)
	fg := func(c pix) string {
		if s := p.Color(c.hex()).Sequence(false); s != "" {
			return "\x1b[" + s + "m"
		}
		return ""
	}
	bgs := func(c pix) string {
		if s := p.Color(c.hex()).Sequence(true); s != "" {
			return "\x1b[" + s + "m"
		}
		return ""
	}
	reset := "\x1b[0m"
	if p == termenv.Ascii {
		reset = ""
	}
	for y := 0; y < t.h; y += 2 {
		var b strings.Builder
		for x := 0; x < t.w; x++ {
			top := t.px[y][x]
			bot := pix{}
			if y+1 < t.h {
				bot = t.px[y+1][x]
			}
			switch {
			case !top.ok && !bot.ok:
				b.WriteByte(' ')
			case !top.ok:
				b.WriteString(fg(bot) + "▄" + reset)
			case !bot.ok:
				b.WriteString(fg(top) + "▀" + reset)
			case top == bot:
				b.WriteString(fg(top) + "█" + reset)
			default:
				b.WriteString(fg(top) + bgs(bot) + "▀" + reset)
			}
		}
		out = append(out, b.String())
	}
	return out
}
