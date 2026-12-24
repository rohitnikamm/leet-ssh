package tui

import (
	"image"
	"image/draw"
)

// The gifts, drawn inside their boxes. Each is stamped with its foot on the
// box floor; the front rim then hides what is below it.

var (
	// A little gold cup, handles out, light from the left.
	giftTrophy = []string{
		".oAAABo.",
		"o.AwABB.o",
		"o.AAABB.o",
		".ooAABoo.",
		"...oAo...",
		"...oBo...",
		"..oABBo..",
	}
	giftTrophyKey = map[byte]string{'o': "g3", 'A': "g1", 'B': "g2", 'w': "wh"}

	// A rubber duck for debugging, looking left.
	giftDuck = []string{
		"..yyy...",
		".yyky...",
		"bbyyy..y",
		"..yyyyyY",
		".yYYYYY.",
	}
	giftDuckKey = map[byte]string{'y': "sb", 'Y': "g2", 'k': "fo", 'b': "sc"}

	// A little screen of code, tipped up out of the box.
	giftScreen = []string{
		"oooooooooooo",
		"oddddddddddo",
		"odggrddddddo",
		"oddduuuddddo",
		"odddbbbbddo.",
		"oddgggddddo.",
		"oddddddddddo",
		"oooooooooooo",
	}
	giftScreenKey = map[byte]string{'o': "s3", 'd': "fo", 'g': "c1", 'r': "g2", 'u': "u1", 'b': "v1"}

	// A little desk cactus in flower.
	giftCactus = []string{
		"...rh....",
		"...AAB...",
		"...AAB.A.",
		".A.AAB.AB",
		".AAAAB.AB",
		"...AABBB.",
		"...AAB...",
	}
	giftCactusKey = map[byte]string{'A': "c1", 'B': "c2", 'r': "rb", 'h': "r1"}
)

type giftArt struct {
	rows []string
	key  map[byte]string
	dx   int // left edge from the box's x0
}

var xgifts = [4]giftArt{
	{giftTrophy, giftTrophyKey, 4},
	{giftDuck, giftDuckKey, 0},
	{giftScreen, giftScreenKey, 2},
	{giftCactus, giftCactusKey, 0},
}

// drawGift stands gift i in box b, risen rise pixels (its foot at the
// floor when rise is its full height).
func (c *gcanvas) drawGift(i int, b xbox, rise int) {
	g := xgifts[i]
	rim := b.yt() + 2 // the front rim hides the rest
	c.sprite(b.x0+g.dx, rim-rise, g.rows, g.key, rim)
}

// presentState is one present in one frame.
type presentState struct {
	open   bool
	rise   int // how far the gift has come up
	lid    int // 0 on, 1 hopping, 4 slipping, 2 popped up, 3 landed
	ribbon bool
	puff   int // 0 none, 1 burst, 2 thinning
}

// lidBack is box b's lid tipped back on the box, its inside towards us.
func lidBack(b xbox) *image.NRGBA {
	c2, c3, co := xpal[b.tones[1]], xpal[b.tones[2]], xpal[b.tones[3]]
	w := b.x1 - b.x0 + 5
	h := 3
	im := nrgba(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := c3
			switch {
			case y == 0 || x == 0 || x == w-1:
				p = co
			case y == 1 && x > 1 && x < w-3:
				p = c2
			}
			setPix(im, x, y, p)
		}
	}
	return im
}

// The ribbon, untied, lying loose in the snow: A light, B mid, C dark.
var looseRibbon = [4][]string{
	{
		"..AB....",
		".A..B..A",
		"..B..BB.",
	},
	{
		".AAB..",
		"A...BB",
	},
	{
		"....AB.",
		"AB.A..B",
		"..B...C",
	},
	{
		".AB..",
		"A..BB",
		".C...",
	},
}

// Where each loose ribbon lies (its top-left).
var looseAt = [4][2]int{{9, 96}, {24, 97}, {47, 96}, {64, 96}}

// How a popped lid flies: offset from where it sat, and its tilt.
var lidPopped = [4]lidPlace{
	{-1, -8, 0.15},
	{1, -7, -0.18},
	{0, -8, 0.1},
	{1, -7, -0.2},
}

// The puff when a lid pops: a few warm pixels, then fewer, higher.
var puffRows = [2][]string{
	{
		"..a.t..",
		".atbb..",
		"..tbbt.",
	},
	{
		".aa....",
		"....t..",
		"..b....",
	},
}

type lidPlace struct {
	x, y  int
	slope float64
}

// Where the lids end up, tipped back on their boxes: the top-left of the
// lid, and its tilt.
var lidLanded = [4]lidPlace{
	{2, 76, 0.18},
	{18, 83, -0.2},
	{43, 75, -0.12},
	{60, 82, 0.25},
}

func shear(slope float64, w int) func(int) int {
	return func(i int) int {
		return int(roundHalfEven(slope * float64(i-w/2)))
	}
}

// presentsFrame is the tree picture with the presents in states st.
func presentsFrame(base *image.NRGBA, st [4]presentState) *image.NRGBA {
	im := nrgba(treeArtW, treeArtH)
	draw.Draw(im, im.Rect, base, image.Point{}, draw.Src)
	closed := ground(nil)
	g := ground(func(c *gcanvas, i int, b xbox) {
		s := st[i]
		if !s.open {
			c.closedBox(b)
			return
		}
		if s.lid == 3 { // behind the gift
			p, f := lidLanded[i], lidBack(b)
			c.stampLid(f, p.x, p.y, shear(p.slope, f.Rect.Dx()), 0)
		}
		c.openBox(b, s.ribbon, func(c *gcanvas) {
			if s.rise > 0 {
				c.drawGift(i, b, s.rise)
			}
		})
	})
	// Lids, puffs and loose ribbons go over the snow.
	for i, b := range xboxes {
		s := st[i]
		lid := lidSprite(b)
		x, y := b.x0-2, b.yt()-5
		if !s.open {
			switch s.lid {
			case 1, 4: // a wiggle: the lid hops or slips a pixel
				for yy := y; yy <= b.yt()+1; yy++ {
					for xx := x; xx < x+lid.Rect.Dx(); xx++ {
						if g.present[yy][xx] {
							g.setp(xx, yy, pix{})
						}
					}
				}
				co := b.tones[3]
				for xx := b.x0 - 1; xx <= b.x1+1; xx++ {
					g.set(xx, b.yt()+1, co)
				}
				if s.lid == 1 {
					g.stampLid(lid, x, y-1, shear(0.12, lid.Rect.Dx()), 0)
				} else {
					g.stampLid(lid, x+1, y, shear(-0.12, lid.Rect.Dx()), 0)
				}
			}
			continue
		}
		switch {
		case s.lid == 2:
			pp := lidPopped[i]
			g.stampLid(lid, x+pp.x, y+pp.y, shear(pp.slope, lid.Rect.Dx()), 0)
		case s.lid == 3 && !s.ribbon:
			r := b.ribbon
			g.sprite(looseAt[i][0], looseAt[i][1], looseRibbon[i], map[byte]string{'A': r[0], 'B': r[1], 'C': r[2]}, 0)
		}
		if s.puff > 0 {
			px := b.xm() - 3 + i%2
			g.sprite(px, b.yt()-4-3*(s.puff-1), puffRows[s.puff-1], map[byte]string{'a': "s1", 't': "m1", 'b': "g1"}, 0)
		}
	}
	g.onto(im, closed)
	return im
}

// starTwinkle brightens the lit star by one step for a frame.
func starTwinkle(im *image.NRGBA) {
	up := map[pix]pix{xpal["so_"]: xpal["sc"], xpal["sc"]: xpal["sb"], xpal["sb"]: xpal["sa"], xpal["sa"]: xpal["wh"]}
	for y := treeStarBox.Min.Y; y < treeStarBox.Max.Y; y++ {
		for x := treeStarBox.Min.X; x < treeStarBox.Max.X; x++ {
			c := im.NRGBAAt(x, y)
			if n, ok := up[c3(int(c.R), int(c.G), int(c.B))]; ok && c.A == 255 {
				setPix(im, x, y, n)
			}
		}
	}
}

// xmasFrame is one beat of the presents opening.
type xmasFrame struct {
	lights int // 0 as earned, 1 days 1–12 on too, 2 all on
	star   int // 0 as earned, 1 gold, 2 twinkling
	st     [4]presentState
	ms     int
}

var (
	pShut   = presentState{}
	pHop    = presentState{lid: 1}
	pNudge  = presentState{lid: 4}
	pPop    = presentState{open: true, lid: 2, ribbon: true, rise: 2, puff: 1}
	pLanded = func(rise int) presentState { return presentState{open: true, lid: 3, rise: rise, puff: 2} }
	pOpen   = func(rise int) presentState { return presentState{open: true, lid: 3, rise: rise} }
)

var giftRise = [4]int{6, 5, 6, 6}

var xmasBeats = []xmasFrame{
	{0, 0, [4]presentState{pShut, pShut, pShut, pShut}, 400},
	{0, 0, [4]presentState{pHop, pShut, pShut, pNudge}, 180},
	{0, 0, [4]presentState{pShut, pHop, pHop, pShut}, 180},
	{0, 0, [4]presentState{pPop, pShut, pShut, pHop}, 280},
	{0, 0, [4]presentState{pLanded(giftRise[0]), pPop, pShut, pShut}, 280},
	{0, 0, [4]presentState{pOpen(giftRise[0]), pLanded(giftRise[1]), pPop, pShut}, 280},
	{0, 0, [4]presentState{pOpen(giftRise[0]), pOpen(giftRise[1]), pLanded(giftRise[2]), pPop}, 280},
	{1, 1, [4]presentState{pOpen(giftRise[0]), pOpen(giftRise[1]), pOpen(giftRise[2]), pLanded(giftRise[3])}, 280},
	{2, 2, [4]presentState{pOpen(giftRise[0]), pOpen(giftRise[1]), pOpen(giftRise[2]), pOpen(giftRise[3])}, 340},
	{2, 1, [4]presentState{pOpen(giftRise[0]), pOpen(giftRise[1]), pOpen(giftRise[2]), pOpen(giftRise[3])}, 0},
}

// xmasImage is beat n for the days lit (and the star when earned).
func xmasImage(n int, lit map[int]bool, star bool) *image.NRGBA {
	f := xmasBeats[n]
	on := map[int]bool{}
	for d := 1; d <= 24; d++ {
		on[d] = lit[d] || f.lights == 2 || (f.lights == 1 && d <= 12)
	}
	im := presentsFrame(treeImage(on, star || f.star > 0), f.st)
	if f.star == 2 {
		starTwinkle(im)
	}
	return im
}
