package tui

import (
	"image"
	"image/color"
)

// Christmas in kitty terminals: the four presents under the v3 tree open.
// The ground under the tree (trunk, drift, presents, the lumps of snow in
// front) is drawn here the way the v3 mockup drew it, so a closed present
// comes out pixel for pixel as it is in tree_lit.png and an open one sits in
// exactly the same snow.

var xpal = map[string]pix{
	"fo": hexPix("0e2c33"),
	"s1": hexPix("fff9ec"), "s2": hexPix("dfe0f0"), "s3": hexPix("a6aed6"), "so": hexPix("6a73a8"),
	"g1": hexPix("ffe08a"), "g2": hexPix("f0a640"), "g3": hexPix("a85d2c"),
	"sa": hexPix("fff2a8"), "sb": hexPix("ffc94a"), "sc": hexPix("e0862e"), "so_": hexPix("8a4a1e"),
	"wh": hexPix("fffdf4"),
	"k1": hexPix("8a5a3c"), "k2": hexPix("5e3a2a"), "ko": hexPix("2e1a16"),
	"r1": hexPix("e8636a"), "r2": hexPix("c8394b"), "r3": hexPix("8a2342"), "ro": hexPix("4f1430"),
	"c1": hexPix("5fbfa0"), "c2": hexPix("2f8f7a"), "c3": hexPix("1f6260"), "co": hexPix("103a3c"),
	"u1": hexPix("6aa2e6"), "u2": hexPix("3c6fbf"), "u3": hexPix("2a4a8f"), "uo2": hexPix("18234f"),
	"v1": hexPix("b48ae2"), "v2": hexPix("8a5cc4"), "v3": hexPix("5f3a99"), "vo": hexPix("2c1a52"),
	"m1": hexPix("fff1d6"), "m2": hexPix("e0c3a0"), "m3": hexPix("9a7458"),
	"rb": hexPix("ee4f5f"), "bb": hexPix("72cdea"),
}

const xCX = 37 // the tree's centre column

type gcanvas struct {
	px      [treeArtH][treeArtW]pix
	present [treeArtH][treeArtW]bool
	drift   [treeArtH][treeArtW]bool
}

func (c *gcanvas) set(x, y int, name string) {
	c.setp(x, y, xpal[name])
}

func (c *gcanvas) setp(x, y int, p pix) {
	if x >= 0 && x < treeArtW && y >= 0 && y < treeArtH {
		c.px[y][x] = p
	}
}

func (c *gcanvas) get(x, y int) pix {
	if x >= 0 && x < treeArtW && y >= 0 && y < treeArtH {
		return c.px[y][x]
	}
	return pix{}
}

// sprite stamps rows at (x0, y0); key maps a character to a colour name and
// any other character is left alone. clip, when set, keeps only rows above
// it.
func (c *gcanvas) sprite(x0, y0 int, rows []string, key map[byte]string, clip int) {
	for j, row := range rows {
		if clip > 0 && y0+j >= clip {
			break
		}
		for i := 0; i < len(row); i++ {
			if n, ok := key[row[i]]; ok {
				c.set(x0+i, y0+j, n)
			}
		}
	}
}

func driftTop(x int) int {
	d := float64(x-xCX) / 38
	return 91 + int(roundHalfEven(5*d*d))
}

// roundHalfEven is Python's round.
func roundHalfEven(v float64) float64 {
	f := float64(int(v))
	r := v - f
	switch {
	case r > 0.5:
		return f + 1
	case r < 0.5:
		return f
	case int(f)%2 == 0:
		return f
	}
	return f + 1
}

func (c *gcanvas) trunk() {
	for y := 70; y < 94; y++ {
		for x := xCX - 3; x < xCX+4; x++ {
			n := "k2"
			if x < xCX {
				n = "k1"
			}
			switch {
			case x == xCX-3 || x == xCX+3:
				n = "ko"
			case x == xCX && (y%5 == 1 || y%5 == 2):
				n = "k2"
			case x == xCX-2 && y%7 == 3:
				n = "k2"
			}
			if y < 74 && x != xCX-3 && x != xCX+3 {
				n = "k2"
				if y < 72 {
					n = "ko"
				}
			}
			c.set(x, y, n)
		}
	}
}

func (c *gcanvas) paintDrift() {
	for x := 0; x < treeArtW; x++ {
		top := driftTop(x)
		dist := min(x, treeArtW-1-x)
		for y := top; y < treeArtH; y++ {
			depth := y - top
			if dist < 6 && depth > dist+3 {
				continue
			}
			n := "s3"
			switch {
			case depth <= 1:
				n = "s2"
				if x < 54 {
					n = "s1"
				}
			case depth <= 4:
				n = "s2"
			}
			c.set(x, y, n)
			c.drift[y][x] = true
		}
		if !c.get(x, top-1).ok {
			if x < 30 {
				c.set(x, top-1, "s2")
			} else {
				c.set(x, top-1, "so")
			}
		}
	}
	for x := 0; x < treeArtW; x++ {
		dist := min(x, treeArtW-1-x)
		for y := treeArtH - 1; y > 0; y-- {
			if c.drift[y][x] {
				if dist < 6 {
					c.set(x, y, "so")
				}
				break
			}
		}
	}
	for x := xCX - 8; x < xCX+10; x++ {
		y := driftTop(x)
		c.set(x, y, "s3")
		if abs(x-xCX) < 5 {
			c.set(x, y+1, "s3")
		}
	}
}

func (c *gcanvas) frontSnow() {
	for _, l := range [][2]int{{2, 9}, {12, 8}, {19, 11}, {42, 9}, {52, 8}, {60, 12}} {
		x0, w := l[0], l[1]
		top := driftTop(x0 + w/2)
		for i := 0; i < w; i++ {
			hcol := 1
			if 1 < i && i < w-2 {
				hcol = 2
			}
			lit := x0+i < 54
			for k := 0; k < hcol; k++ {
				y := top + 1 - k
				n := "s2"
				if k == hcol-1 && lit {
					n = "s1"
				}
				c.set(x0+i, y, n)
				c.present[y][x0+i] = false
				c.drift[y][x0+i] = true
			}
			above := top + 1 - hcol
			if above >= 0 && c.present[above][x0+i] {
				c.set(x0+i, above, "s3")
			}
		}
	}
}

// ---- the presents ----------------------------------------------------------

type xbox struct {
	x0, x1, yb, h int
	tones         [4]string // light, mid, dark, outline
	ribbon        [3]string
	pattern       string
}

var xboxes = [4]xbox{
	{4, 17, 94, 14, [4]string{"r1", "r2", "r3", "ro"}, [3]string{"g1", "g2", "g3"}, "plain"},
	{20, 28, 95, 8, [4]string{"c1", "c2", "c3", "co"}, [3]string{"m1", "m2", "m3"}, "dot"},
	{45, 59, 94, 15, [4]string{"u1", "u2", "u3", "uo2"}, [3]string{"m1", "m2", "m3"}, "plain"},
	{62, 70, 95, 9, [4]string{"v1", "v2", "v3", "vo"}, [3]string{"g1", "g2", "g3"}, "check"},
}

var xbowRows = []string{
	".oo...oo.",
	"oAAo.oBBo",
	"oAAAKBBCo",
	".oooKooo.",
	"..oA.Co..",
}

func (b xbox) yt() int { return b.yb - b.h }
func (b xbox) xm() int { return (b.x0 + b.x1) / 2 }

func (c *gcanvas) pset(x, y int, n string) {
	c.set(x, y, n)
	if x >= 0 && x < treeArtW && y >= 0 && y < treeArtH {
		c.present[y][x] = true
	}
}

// boxBody draws the box below its lid (from row from down); ribbons says
// whether the ribbon still wraps it.
func (c *gcanvas) boxBody(b xbox, from int, ribbons bool) {
	c1, c2, c3, co := b.tones[0], b.tones[1], b.tones[2], b.tones[3]
	yt, lid := b.yt(), 2
	for y := max(yt, from); y <= b.yb; y++ {
		for x := b.x0 - 1; x <= b.x1+1; x++ {
			inLid := y < yt+lid
			if !inLid && (x == b.x0-1 || x == b.x1+1) {
				c.pset(x, y, co)
				continue
			}
			var n string
			if inLid {
				n = c2
				if y == yt {
					n = c1
				}
				if x == b.x1+1 || x == b.x1 {
					n = c3
				}
			} else {
				n = c2
				if x == b.x0 {
					n = c1
				}
				if x >= b.x1-1 {
					n = c3
				}
				switch b.pattern {
				case "dot":
					if (x-b.x0)%4 == 2 && (y-yt)%4 == 1 && x < b.x1-1 {
						n = c1
					}
				case "check":
					if ((x-b.x0)/2+(y-yt)/2)%2 == 0 && x < b.x1-1 && x > b.x0 {
						n = c3
					}
				}
				if y == yt+lid {
					n = c3
				}
			}
			c.pset(x, y, n)
		}
	}
	if !ribbons {
		return
	}
	r1, r2, r3 := b.ribbon[0], b.ribbon[1], b.ribbon[2]
	xm := b.xm()
	hy := yt + lid + (b.h-lid)/2
	for y := max(yt, from); y <= b.yb; y++ {
		c.pset(xm, y, r1)
		c.pset(xm+1, y, r2)
	}
	for x := b.x0; x <= b.x1; x++ {
		if x == xm || x == xm+1 {
			continue
		}
		if x < b.x1-1 {
			c.pset(x, hy, r1)
			c.pset(x, hy+1, r2)
		} else {
			c.pset(x, hy, r2)
			c.pset(x, hy+1, r3)
		}
	}
}

// closedBox is the present as the mockup drew it.
func (c *gcanvas) closedBox(b xbox) {
	c.boxBody(b, 0, true)
	co, c1, c2 := b.tones[3], b.tones[0], b.tones[1]
	yt := b.yt()
	for x := b.x0 - 1; x <= b.x1+1; x++ {
		c.pset(x, yt-1, co)
	}
	c.pset(b.x0-2, yt, co)
	c.pset(b.x0-2, yt+1, co)
	c.pset(b.x1+2, yt, co)
	c.pset(b.x1+2, yt+1, co)
	c.pset(b.x0-1, yt, c1)
	c.pset(b.x0-1, yt+1, c2)
	key := map[byte]string{'o': b.ribbon[2], 'A': b.ribbon[0], 'B': b.ribbon[1], 'C': b.ribbon[2], 'K': b.ribbon[2]}
	for j, row := range xbowRows {
		for i := 0; i < len(row); i++ {
			if n, ok := key[row[i]]; ok {
				c.pset(b.xm()-3+i, yt-5+j, n)
			}
		}
	}
}

// lidSprite is box b's lid with its bow, as an image 5+3 rows tall and
// x1-x0+5 wide, its top-left at (x0-2, yt-5).
func lidSprite(b xbox) *image.NRGBA {
	var c gcanvas
	c.closedBox(b)
	x0, y0 := b.x0-2, b.yt()-5
	w, h := b.x1-b.x0+5, 8
	im := nrgba(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if p := c.get(x0+x, y0+y); p.ok && c.present[y0+y][x0+x] {
				// Keep only the lid rows of the box (the body starts at yt+2).
				if y0+y <= b.yt()+1 {
					setPix(im, x, y, p)
				}
			}
		}
	}
	return im
}

// stampLid draws a lid sprite with its top-left at (x, y), each column
// dropped by drop(column) pixels (a tilt), from sprite row rowsFrom down.
func (c *gcanvas) stampLid(im *image.NRGBA, x, y int, drop func(int) int, rowsFrom int) {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	for i := 0; i < w; i++ {
		d := 0
		if drop != nil {
			d = drop(i)
		}
		for j := rowsFrom; j < h; j++ {
			p := im.NRGBAAt(i, j)
			if p.A == 0 {
				continue
			}
			c.setp(x+i, y+j+d, c3(int(p.R), int(p.G), int(p.B)))
		}
	}
}

// openBox draws box b with its lid off: the back rim where the lid's top
// edge was, the dark inside, and the front rim. gift is drawn inside
// before the front rim covers its foot.
func (c *gcanvas) openBox(b xbox, ribbons bool, gift func(c *gcanvas)) {
	c1, c2, c3, co := b.tones[0], b.tones[1], b.tones[2], b.tones[3]
	yt := b.yt()
	// The back rim.
	for x := b.x0 - 1; x <= b.x1+1; x++ {
		c.pset(x, yt-1, co)
	}
	// Inside: the back wall in shadow, then the dark floor.
	for x := b.x0; x <= b.x1; x++ {
		c.pset(x, yt, c3)
		c.pset(x, yt+1, co)
	}
	c.pset(b.x0-1, yt, co)
	c.pset(b.x0-1, yt+1, co)
	c.pset(b.x1+1, yt, co)
	c.pset(b.x1+1, yt+1, co)
	if gift != nil {
		gift(c)
	}
	// Front rim and the box below it.
	c.boxBody(b, yt+2, ribbons)
	for x := b.x0; x <= b.x1+1; x++ {
		n := c1
		if x >= b.x1 {
			n = c2
		}
		if x == b.x1+1 {
			n = co
		}
		c.pset(x, yt+2, n)
	}
}

// ground draws the ground under the tree; box draws each present (nil:
// closed).
func ground(box func(c *gcanvas, i int, b xbox)) *gcanvas {
	var c gcanvas
	c.trunk()
	c.paintDrift()
	for i, b := range xboxes {
		if box == nil {
			c.closedBox(b)
		} else {
			box(&c, i, b)
		}
	}
	c.frontSnow()
	return &c
}

// onto copies the ground's pixels that differ from the closed ground onto
// the tree picture (clearing where the ground is now empty).
func (c *gcanvas) onto(im *image.NRGBA, closed *gcanvas) {
	for y := 0; y < treeArtH; y++ {
		for x := 0; x < treeArtW; x++ {
			if c.px[y][x] == closed.px[y][x] {
				continue
			}
			if p := c.px[y][x]; p.ok {
				setPix(im, x, y, p)
			} else {
				im.SetNRGBA(x, y, color.NRGBA{})
			}
		}
	}
}
