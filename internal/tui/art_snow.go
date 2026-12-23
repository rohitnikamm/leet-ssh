package tui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"strings"

	"github.com/rohitnikamm/leet/internal/images"
)

// Snow in kitty terminals, on a grid of small square pixels (one or a few
// screen pixels each, about eight to a column). A drift is drawn the v3
// way: a warm cream crest on the lit (windward, left) face, a violet line
// on the steep lee edge and along the base, light judged in chunky 2×2
// clusters. Below the crest it is lit as one body: a bright windward face,
// one shadow on the lee side that starts just past the crest and thickens
// down the slope, its edge breaking unevenly, and a deeper pool low on the
// lee flank. Flakes and swept spray are one-cell sprites sent once.
//
// Each box top with snow on it is one picture, its run of columns and the
// three rows above the edge, sent again when its snow changes: at once
// when snow was taken away (a sweep, the plow), at most once a second
// while it only grows from falling flakes. Placeholder cells go only where
// the picture has snow and the screen has room, so text is never covered.

var (
	snowCream  = hexPix("fff8ec")
	snowLight  = hexPix("e6e8f6")
	snowMid    = hexPix("b9bde3")
	snowShadow = hexPix("8781bb")
	snowLine   = hexPix("4f4884")
	snowEdge   = hexPix("aeb4e0")
	snowFar    = hexPix("7f7bab")
)

const (
	driftRows     = 3   // a drift picture: the ground row and two above
	driftGrowWait = 1.0 // seconds between pictures of snow that only grew
	snowSpriteID  = 0x7e2500
	snowDriftID   = 0x7e2600 // + a slot (up to 256)
)

// snowPx is the art pixel grid in screen pixels: cw×ch to a cell, ps
// screen pixels to an art pixel.
type snowPx struct{ cw, ch, ps int }

func (m *Model) snowGrid() snowPx {
	cw, ch := m.o.CellW, m.o.CellH
	if cw <= 0 || ch <= 0 {
		cw, ch = 16, 34
	}
	return snowPx{cw, ch, max(1, int(math.Round(float64(cw)/8)))}
}

// snowHash and snowNoise are the mockup's value noise.
func snowHash(i, j, s int64) float64 {
	v := uint32(i*374761393 + j*668265263 + s*2246822519)
	v = (v ^ v>>13) * 1274126177
	return float64((v^v>>16)&0xffff) / 65535
}

func snowNoise(x, y float64, s int64) float64 {
	xi, yi := math.Floor(x), math.Floor(y)
	fx, fy := x-xi, y-yi
	fx = fx * fx * (3 - 2*fx)
	fy = fy * fy * (3 - 2*fy)
	i, j := int64(xi), int64(yi)
	a, b := snowHash(i, j, s), snowHash(i+1, j, s)
	c, d := snowHash(i, j+1, s), snowHash(i+1, j+1, s)
	return (a*(1-fx)+b*fx)*(1-fy) + (c*(1-fx)+d*fx)*fy
}

func smooth(a, b, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-a)/(b-a)))
	return t * t * (3 - 2*t)
}

// driftPic is one box top's snow: art pixels by colour, and which cells
// they reach (row 0 is the top of the three).
type driftPic struct {
	aw, ah int
	px     map[[2]int]pix
	cells  map[[2]int]bool // {column in the run, row 0..2}
}

// drawDrift draws heights (eighths per column) on a run whose first column
// is at screen column x0. lined: the run is a box's top edge (▁), so the
// snow rests on the line, which the picture draws too.
func drawDrift(heights []int, x0 int, lined bool, g snowPx) driftPic {
	n := len(heights)
	dw, dh := n*g.cw, driftRows*g.ch
	aw, ah := (dw+g.ps-1)/g.ps, (dh+g.ps-1)/g.ps
	lineH := 0
	if lined {
		lineH = max(1, int(math.Round(float64(g.ch)/8)))
	}
	gy := float64(dh-lineH) / float64(g.ps) // the ground, in art pixels
	bottom := int(math.Ceil(gy)) - 1
	rowPx := float64(g.ch) / float64(g.ps) // art pixels to a row
	aspect := float64(g.ch) / float64(g.cw)
	H := func(x float64) float64 { // rows of snow at x cells into the run
		u := x - 0.5
		i := int(math.Floor(u))
		t := u - float64(i)
		at := func(k int) float64 {
			if k < 0 || k >= n {
				return 0
			}
			return float64(heights[k]) / 8
		}
		return at(i)*(1-t) + at(i+1)*t
	}
	type col struct {
		x, f, fs float64
		top, d   int
	}
	cols := map[int]*col{}
	ax0 := int(math.Round(float64(x0*g.cw) / float64(g.ps))) // the run's art column on screen
	for px := 0; px < aw; px++ {
		x := (float64(px) + 0.5) * float64(g.ps) / float64(g.cw)
		h := H(x)
		if h*rowPx < 0.5 {
			continue
		}
		hp := (H(x+0.15) - H(x-0.15)) / 0.3 * aspect
		f := smooth(0.3, 0.86, (0.62*hp+0.78)/math.Sqrt(hp*hp+1))
		hs := 0.0
		for _, w := range []float64{0.6, 1.3, 2.2} {
			hs += (H(x+w) - H(x-w)) / (2 * w)
		}
		hs = hs / 3 * aspect
		fs := smooth(0.2, 0.95, (0.62*hs+0.78)/math.Sqrt(hs*hs+1))
		top := min(bottom, int(math.Floor(gy-h*rowPx+0.5)))
		cols[px] = &col{x: x, f: f, fs: fs, top: top, d: -1}
	}
	// Drifts: runs of art columns with snow; each has its crest (apex).
	type drift struct {
		apex       int
		xa, x0, x1 float64
	}
	var drifts []*drift
	for px := 0; px < aw; px++ {
		c := cols[px]
		if c == nil {
			continue
		}
		if cols[px-1] == nil {
			drifts = append(drifts, &drift{apex: 1 << 30, x0: c.x, x1: c.x})
		}
		d := drifts[len(drifts)-1]
		c.d = len(drifts) - 1
		d.x1 = c.x
		if c.top <= d.apex { // the crest: the lee end of the top (the wind blows left to right)
			d.apex, d.xa = c.top, c.x
		}
	}
	D := map[[2]int]pix{}
	for px, c := range cols {
		dr := drifts[c.d]
		lee := dr.x1 - dr.xa
		for py := c.top; py <= bottom; py++ {
			// light is judged per 2×2 cluster (v3's chunky steps) ...
			bx, by := px/2*2, py/2*2
			xb := (float64(bx) + 0.5) * float64(g.ps) / float64(g.cw)
			v := float64(by-dr.apex) / float64(max(1, bottom-dr.apex))
			// ... the blend's lighting: lit windward face, one lee shadow
			// that starts just past the crest and leans out as it goes
			// down, its edge wobbling; a deeper pool low on the lee flank.
			xt := dr.xa + (0.12+0.12*v)*lee + (snowNoise(float64(by)/5, float64(c.d), 7)-0.5)*0.9
			p := snowLight
			if xb > xt {
				p = snowMid
				cx, cy := dr.xa+0.7*lee, 0.74
				rx, ry := 0.27*lee, 0.34
				e := math.Pow((xb-cx)/rx, 2) + math.Pow((v-cy)/ry, 2) +
					(snowNoise(float64(bx+ax0)/4, float64(by)/4, 5)-0.5)*0.8
				if e < 1 && py-c.top >= 1 && lee > 2.5 {
					p = snowShadow
				}
			}
			D[[2]int{px, py}] = p
		}
	}
	D = cleanPix(D, 2)
	for px, c := range cols {
		top := c.top
		switch {
		case c.f > 0.5: // the warm crest on the lit face, 2-4 px
			k := 2
			if c.f >= 0.75 {
				k = 4
			}
			for i := 0; i < k; i++ {
				if _, ok := D[[2]int{px, top + i}]; ok {
					D[[2]int{px, top + i}] = snowCream
				}
			}
		case c.f < 0.2: // the steep lee edge, outlined
			D[[2]int{px, top}] = snowLine
			if nx := cols[px+1]; nx != nil {
				for yy := top + 1; yy < min(nx.top, bottom+1); yy++ {
					D[[2]int{px, yy}] = snowLine
				}
			}
		default:
			D[[2]int{px, top}] = snowLight
		}
		if D[[2]int{px, bottom}] != snowCream { // the outlined base
			D[[2]int{px, bottom}] = snowLine
		}
	}
	pic := driftPic{aw: aw, ah: ah, px: D, cells: map[[2]int]bool{}}
	for p := range D {
		for _, ex := range [2]int{0, g.ps - 1} {
			for _, ey := range [2]int{0, g.ps - 1} {
				if sx, sy := p[0]*g.ps+ex, p[1]*g.ps+ey; sx < dw && sy < dh {
					pic.cells[[2]int{sx / g.cw, sy / g.ch}] = true
				}
			}
		}
	}
	return pic
}

// cleanPix folds stray pixels into their neighbours (the mockup's clean):
// a pixel unlike all its neighbours takes the commonest of them, and a
// one-pixel spur in a cluster of three or four joins it.
func cleanPix(D map[[2]int]pix, passes int) map[[2]int]pix {
	dirs := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for ; passes > 0; passes-- {
		nd := make(map[[2]int]pix, len(D))
		for p, c := range D {
			nd[p] = c
			var nb []pix
			for _, d := range dirs {
				if n, ok := D[[2]int{p[0] + d[0], p[1] + d[1]}]; ok {
					nb = append(nb, n)
				}
			}
			if len(nb) == 0 {
				continue
			}
			best, bn, same := nb[0], 0, 0
			for _, a := range nb {
				k := 0
				for _, b := range nb {
					if a == b {
						k++
					}
				}
				if k > bn {
					best, bn = a, k
				}
				if a == c {
					same++
				}
			}
			switch {
			case same == 0:
				nd[p] = best
			case len(nb) == 4 && same == 1 && bn >= 3:
				nd[p] = best
			}
		}
		D = nd
	}
	return D
}

// image is the picture at screen size: art pixels enlarged, the box's
// edge line under the snow.
func (d driftPic) image(n int, g snowPx, line pix, lined bool) *image.NRGBA {
	dw, dh := n*g.cw, driftRows*g.ch
	im := nrgba(dw, dh)
	for p, c := range d.px {
		for y := p[1] * g.ps; y < min((p[1]+1)*g.ps, dh); y++ {
			for x := p[0] * g.ps; x < min((p[0]+1)*g.ps, dw); x++ {
				im.SetNRGBA(x, y, color.NRGBA{c.r, c.g, c.b, 255})
			}
		}
	}
	if lined {
		lineH := max(1, int(math.Round(float64(g.ch)/8)))
		for y := dh - lineH; y < dh; y++ {
			for x := 0; x < dw; x++ {
				im.SetNRGBA(x, y, color.NRGBA{line.r, line.g, line.b, 255})
			}
		}
	}
	return im
}

// ---- the model's side ----------------------------------------------------------

type driftArt struct {
	id      uint32
	heights string  // what the terminal shows
	sentAt  float64 // snow time it was sent
	cells   map[[2]int]bool
	seen    bool
}

type snowArtState struct {
	runs   map[[3]int]*driftArt // by ground row and the run's columns
	slot   int
	sprite map[int]string // sprites the terminal has, by kind: their look
	bytes  int            // image bytes sent (for measuring)
}

// snowArt is whether snow is drawn in pixels: kitty, a dark theme.
func (m *Model) snowArt() bool { return m.kittyArt() && !m.st.T.Light }

// kittyPiles puts the drift pictures' cells (the pixel twin of edgePiles).
func (m *Model) kittyPiles(s *snowState, put func(x, y int, cell string)) {
	a := &m.snowPix
	if a.runs == nil {
		a.runs = map[[3]int]*driftArt{}
	}
	g := m.snowGrid()
	line := hexPix(m.st.Hex(m.st.T.Border))
	for _, r := range a.runs {
		r.seen = false
	}
	// Each ground run with snow on it.
	var keys [][2]int
	for k, h := range s.piles {
		if h > 0 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][1] < keys[j][1] || keys[i][1] == keys[j][1] && keys[i][0] < keys[j][0]
	})
	done := map[[2]int]bool{}
	for _, k := range keys {
		if done[k] || !s.edge(k[0], k[1]) {
			continue
		}
		y := k[1]
		ra, rb := k[0], k[0]
		for s.edge(ra-1, y) {
			ra--
		}
		for s.edge(rb+1, y) {
			rb++
		}
		heights := make([]int, rb-ra+1)
		var hb strings.Builder
		for x := ra; x <= rb; x++ {
			done[[2]int{x, y}] = true
			heights[x-ra] = s.piles[[2]int{x, y}]
			hb.WriteByte(byte('A' + heights[x-ra]))
		}
		lined := y < len(s.grid) && ra < len(s.grid[y]) && s.grid[y][ra] == '▁'
		key := [3]int{y, ra, rb}
		r := a.runs[key]
		if r == nil {
			r = &driftArt{id: snowDriftID + uint32(a.slot%256)}
			a.slot++
			a.runs[key] = r
		}
		r.seen = true
		hs := hb.String()
		if hs != r.heights && (r.heights == "" || s.t-r.sentAt >= driftGrowWait || lower(hs, r.heights) || m.snow.still) {
			pic := drawDrift(heights, ra, lined, g)
			b := images.KittyTransmitSprite(r.id, pic.image(len(heights), g, line, lined), len(heights), driftRows, 1)
			m.o.Send(b)
			a.bytes += len(b)
			r.heights, r.sentAt, r.cells = hs, s.t, pic.cells
		}
		for c := range r.cells {
			x, row := ra+c[0], y-driftRows+1+c[1]
			if c[1] == driftRows-1 {
				if !s.ground(x, y) {
					continue
				}
			} else if !s.blank(x, row) || s.blocked(x, row) {
				continue
			}
			put(x, row, images.KittyCell(r.id, c[1], c[0]))
		}
	}
	// Box tops that went (a resize, another screen): free their pictures.
	for k, r := range a.runs {
		if !r.seen {
			m.o.Send(images.KittyDelete(r.id))
			delete(a.runs, k)
		}
	}
}

// lower: some column of now is lower than in was (snow was taken away).
func lower(now, was string) bool {
	if len(now) != len(was) {
		return true
	}
	for i := range now {
		if now[i] < was[i] {
			return true
		}
	}
	return false
}

// ---- sprites: flakes and spray ----------------------------------------------

const (
	spriteSixA = iota // a near flake, two drawings
	spriteSixB
	spritePlusMid // a middle flake
	spritePlusFar
	spriteDotLight // a far flake, or spray thinning out
	spriteDotMid
	spriteDotFar
	spriteClump // a clump of swept snow, fresh
	spritePlusSpray
	spriteCount
)

var snowSix = []string{
	".+...+.",
	".##.##.",
	"..###..",
	"+##o##+",
	"..###..",
	".##.##.",
	".+...+.",
}

func rotSprite(rows []string) []string {
	out := make([]string, len(rows[0]))
	for x := range out {
		var b strings.Builder
		for y := range rows {
			b.WriteByte(rows[y][x])
		}
		out[x] = b.String()
	}
	return out
}

// spriteImage draws sprite kind centred in one cell at screen size.
func spriteImage(kind int, g snowPx) *image.NRGBA {
	aw, ah := (g.cw+g.ps-1)/g.ps, (g.ch+g.ps-1)/g.ps
	art := nrgba(aw, ah)
	stamp := func(rows []string, pal map[byte]pix, scale int) {
		w, h := len(rows[0])*scale, len(rows)*scale
		ox, oy := (aw-w)/2, (ah-h)/2
		for y, r := range rows {
			for x := 0; x < len(r); x++ {
				c, ok := pal[r[x]]
				if !ok {
					continue
				}
				for i := 0; i < scale; i++ {
					for j := 0; j < scale; j++ {
						setPix(art, ox+x*scale+i, oy+y*scale+j, c)
					}
				}
			}
		}
	}
	plus := []string{".#.", "#o#", ".#."}
	dot := func(c pix) { stamp([]string{"#"}, map[byte]pix{'#': c}, 2) }
	switch kind {
	case spriteSixA:
		stamp(snowSix, map[byte]pix{'#': snowLight, '+': snowEdge, 'o': snowCream}, 1)
	case spriteSixB:
		stamp(rotSprite(snowSix), map[byte]pix{'#': snowLight, '+': snowEdge, 'o': snowCream}, 1)
	case spritePlusMid:
		stamp(plus, map[byte]pix{'#': snowEdge, 'o': snowLight}, 2)
	case spritePlusFar:
		stamp(plus, map[byte]pix{'#': snowMid, 'o': snowLight}, 2)
	case spriteDotLight:
		dot(snowLight)
	case spriteDotMid:
		dot(snowMid)
	case spriteDotFar:
		dot(snowFar)
	case spriteClump:
		stamp([]string{"CL", "MS"}, map[byte]pix{'C': snowCream, 'L': snowLight, 'M': snowMid, 'S': snowShadow}, 2)
	case spritePlusSpray:
		stamp(plus, map[byte]pix{'#': snowLight, 'o': snowCream}, 2)
	}
	if g.ps == 1 {
		return art
	}
	big := images.Enlarge(art, g.ps)
	return big.SubImage(image.Rect(0, 0, g.cw, g.ch)).(*image.NRGBA)
}

// spriteCell is the placeholder cell for sprite kind, sending it first if
// the terminal does not have it at this cell size.
func (m *Model) spriteCell(kind int) string {
	a := &m.snowPix
	if a.sprite == nil {
		a.sprite = map[int]string{}
	}
	g := m.snowGrid()
	id := uint32(snowSpriteID + kind)
	if sig := fmt.Sprint(g); a.sprite[kind] != sig {
		b := images.KittyTransmitSprite(id, spriteImage(kind, g), 1, 1, 1)
		m.o.Send(b)
		a.bytes += len(b)
		a.sprite[kind] = sig
	}
	return images.KittyCell(id, 0, 0)
}

// flakeSprite: near flakes are six-armed (one of two drawings, fixed per
// flake), middle ones a plus, far ones a dot.
func flakeSprite(f flake) int {
	odd := math.Float64bits(f.amp)>>20&1 == 1
	switch f.depth {
	case 2:
		if odd {
			return spriteSixB
		}
		return spriteSixA
	case 1:
		if odd {
			return spritePlusFar
		}
		return spritePlusMid
	}
	if odd {
		return spriteDotFar
	}
	return spriteDotMid
}

// partSprite: swept snow is a clump while it flies fast and fresh, then a
// plus, then a dot that dims as it slows.
func partSprite(p particle) int {
	sp := math.Hypot(p.vx, p.vy)
	switch {
	case p.age < 0.35 && sp > 14:
		return spriteClump
	case p.age < 0.8 && sp > 6:
		return spritePlusSpray
	case p.age < 1.6:
		return spriteDotLight
	case p.age < 2.2:
		return spriteDotMid
	}
	return spriteDotFar
}
