package tui

import "math"

// The presents opening in half blocks (Terminal.app): the same story in
// fewer, smaller pixels. Lids hop, pop off and land tipped back on their
// boxes, and each box shows the tip of its gift.

// Tiny gifts, one or two rows above the rim; key as in xpal.
var hbGifts = [4]struct {
	rows []string
	key  map[byte]string
}{
	{[]string{"ABA", ".B."}, map[byte]string{'A': "g1", 'B': "g2"}},                           // trophy
	{[]string{"by.", ".yY"}, map[byte]string{'b': "sc", 'y': "sb", 'Y': "g2"}},                // duck
	{[]string{"ooooo", "ogrbo"}, map[byte]string{'o': "s3", 'g': "c1", 'r': "g2", 'b': "u1"}}, // screen
	{[]string{".r..", ".AB."}, map[byte]string{'r': "rb", 'A': "c1", 'B': "c2"}},              // cactus
}

// presentHB draws present i: 0 shut, 1 lid hopping, 2 lid popped off with
// a puff, 3 open (lid tipped back, gift showing).
func (t *treeScene) presentHB(i, state int) {
	if state == 0 || state == 1 {
		t.present(i, 0, false, nil)
		if state == 1 { // lift the lid and bow a pixel
			p := presents[i]
			w := max(int(math.Round(p.w*t.s)), 3)
			h := max(int(math.Round(p.h*t.s)), 3)
			x0 := int(t.cx) + int(math.Round(p.dx*t.s))
			top := t.base - h
			for x := x0 - 1; x <= x0+w; x++ {
				for y := top - 2; y <= top; y++ {
					t.set(x, y-1, t.at(x, y))
				}
				if x >= x0 && x < x0+w {
					t.set(x, top, p.box.mix(black, 0.6))
				} else {
					t.set(x, top, pix{})
				}
			}
		}
		return
	}
	p := presents[i]
	s := t.s
	w := max(int(math.Round(p.w*s)), 3)
	h := max(int(math.Round(p.h*s)), 3)
	x0 := int(t.cx) + int(math.Round(p.dx*s))
	top := t.base - h
	dark, lite := p.box.mix(black, 0.35), p.box.mix(white, 0.25)
	inside := p.box.mix(black, 0.6)
	// The lid: popped up high (2), or tipped back on the box (3).
	if state == 3 {
		for x := x0 - 1; x <= x0+w; x++ {
			y := top - 1
			if (x-x0 < w/2) == (i%2 == 0) {
				y = top - 2
			}
			t.set(x, y, dark)
		}
	}
	// Body without the ribbon, the dark mouth, the gift.
	for y := top + 1; y < t.base; y++ {
		for x := x0; x < x0+w; x++ {
			c := p.box
			switch x {
			case x0:
				c = lite
			case x0 + w - 1:
				c = dark
			}
			t.set(x, y, c)
		}
	}
	for x := x0; x < x0+w; x++ {
		t.set(x, top, inside)
	}
	g := hbGifts[i]
	gw := len(g.rows[0])
	gx := x0 + (w-gw)/2
	for j, row := range g.rows {
		for k := 0; k < len(row); k++ {
			if n, ok := g.key[row[k]]; ok {
				t.set(gx+k, top-len(g.rows)+1+j, xpal[n])
			}
		}
	}
	for x := x0; x < x0+w; x++ { // the front rim over the gift's foot
		t.set(x, top+1, lite)
	}
	t.set(x0+w-1, top+1, dark)
	if state == 2 {
		ly := top - 5
		for x := x0 - 1; x <= x0+w; x++ {
			yy := ly
			if x < x0+w/2 {
				yy++
			}
			t.set(x, yy, lite)
		}
		t.set(x0+w/2, ly-1, p.ribn)
		t.set(x0+w/2-1, ly-1, p.ribn)
		// A little puff.
		t.set(x0+w/2-1, top-2, xpal["s1"])
		t.set(x0+w/2+1, top-3, xpal["m1"])
	}
}

// treePresentsHB is beat n (0 to 3) of the half-block Christmas.
func treePresentsHB(n int, lit map[int]bool, star bool, s float64, bg pix) *treeScene {
	on := lit
	if n >= 2 {
		on = map[int]bool{}
		for d := 1; d <= 24; d++ {
			on[d] = true
		}
	}
	t := newTree(on, star || n >= 2, s, bg)
	states := [][4]int{{0, 0, 0, 0}, {1, 0, 1, 0}, {2, 2, 2, 2}, {3, 3, 3, 3}}[n]
	for i := range presents {
		t.presentHB(i, states[i])
	}
	return t
}
