package tui

import (
	"fmt"
	"image"
	"image/draw"
)

// The advent tree in kitty terminals: the v3 tree, 76×104 art pixels,
// drawn once with every bauble lit and the star gold and once with all
// of them dim and the star pewter. A day's 3×3 bauble (with its socket and
// the needles it lights) comes from the lit drawing when that day is done.

// treeBaubles is the top-left pixel of each day's bauble, days 1 to 24.
var treeBaubles = [24][2]int{
	{36, 14}, {40, 20}, {30, 21},
	{27, 30}, {44, 30}, {36, 34}, {23, 38}, {48, 38},
	{24, 45}, {35, 45}, {46, 45}, {18, 51}, {29, 51}, {40, 51}, {51, 51},
	{20, 59}, {31, 59}, {42, 59}, {53, 59}, {13, 65}, {25, 65}, {36, 65}, {47, 65}, {58, 65},
}

const treeArtW, treeArtH = 76, 104

// treeStarBox is the star's sprite on the art.
var treeStarBox = image.Rect(33, 0, 42, 10)

// treeImage composites the tree for the lit days and the star.
func treeImage(lit map[int]bool, star bool) *image.NRGBA {
	on, off := artPNG("tree_lit.png"), artPNG("tree_unlit.png")
	im := nrgba(treeArtW, treeArtH)
	draw.Draw(im, im.Rect, off, image.Point{}, draw.Src)
	for d, p := range treeBaubles {
		if lit[d+1] {
			r := image.Rect(p[0]-1, p[1]-1, p[0]+4, p[1]+4)
			draw.Draw(im, r, on, r.Min, draw.Src)
		}
	}
	if star {
		draw.Draw(im, treeStarBox, on, treeStarBox.Min, draw.Src)
	}
	return im
}

// treeArt is the tree as placeholder cells in its box (38×26 cells, or
// 28×19 for the smaller card); false outside kitty terminals.
func (m *Model) treeArt(lit map[int]bool, star bool, s float64) ([]string, bool) {
	if !m.kittyArt() {
		return nil, false
	}
	cols, rows := 38, 26
	if s != 1 {
		cols, rows = 28, 19
	}
	mask := 0
	for d := 1; d <= 24; d++ {
		if lit[d] {
			mask |= 1 << d
		}
	}
	key := fmt.Sprintf("tree:%x:%v", mask, star)
	m.sendArt(artTreeID, key, treeArtW, treeArtH, func() image.Image { return treeImage(lit, star) }, cols, rows)
	return artLines(artTreeID, cols, rows), true
}

// presentsArt is beat n of the presents opening (the last beat is the
// open tree that stays) as placeholder cells. Each beat is its own image,
// sent once; a beat shown again only names it.
func (m *Model) presentsArt(n int, lit map[int]bool, s float64) ([]string, bool) {
	if !m.kittyArt() {
		return nil, false
	}
	n = max(0, min(n, len(xmasBeats)-1))
	cols, rows := 38, 26
	if s != 1 {
		cols, rows = 28, 19
	}
	mask := 0
	for d := 1; d <= 25; d++ {
		if lit[d] {
			mask |= 1 << d
		}
	}
	id := artPresentsID + uint32(n)
	key := fmt.Sprintf("presents:%d:%x", n, mask)
	m.sendArt(id, key, treeArtW, treeArtH, func() image.Image { return xmasImage(n, lit, lit[25]) }, cols, rows)
	return artLines(id, cols, rows), true
}
