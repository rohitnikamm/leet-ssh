package tui

import (
	"math"
	"strings"

	"github.com/muesli/termenv"
)

// Result badges: an 18×18-pixel coin in half blocks (18 columns, 9 rows),
// lit from the upper left, with a dark rim, a highlight inside the rim and a
// white 12×12 glyph: a check, an X, a bolt, an hourglass, a cloud or a
// padlock. Accepted gets a little sparkle at the corner.

var badgeGlyphs = map[string]string{
	"check": `
............
............
..........##
.........###
........###.
.##....###..
.###..###...
..######....
...####.....
....##......
............
............`,
	"x": `
............
.##......##.
.###....###.
..###..###..
...######...
....####....
....####....
...######...
..###..###..
.###....###.
.##......##.
............`,
	"bolt": `
.......##...
......##....
.....##.....
....##......
...#######..
.......##...
......##....
.....##.....
....##......
...##.......
..#.........
............`,
	"glass": `
.##########.
..#......#..
..#......#..
...#.##.#...
....#..#....
.....##.....
.....##.....
....#..#....
...#....#...
..#..##..#..
..#.####.#..
.##########.`,
	"cloud": `
............
.....####...
....#....#..
..###.....#.
.#.........#
.#.........#
..#########.
............
.##..##..##.
............
............
............`,
	"lock": `
....####....
...#....#...
...#....#...
...#....#...
..########..
..########..
..###..###..
..###..###..
..####.###..
..########..
..########..
............`,
}

// medallion draws the coin at size s (pixels) in base colour. bright > 0
// lightens it (the pop's overshoot); sparkle adds the corner glint.
func medallion(base pix, glyph string, s int, bright float64, sparkle bool) [][]pix {
	px := make([][]pix, s)
	for i := range px {
		px[i] = make([]pix, s)
	}
	c := float64(s-1) / 2
	r := float64(s)/2 - 1.2
	if bright > 0 {
		base = base.mix(white, bright)
	}
	for y := 0; y < s; y++ {
		for x := 0; x < s; x++ {
			fx, fy := float64(x)-c, float64(y)-c
			d := math.Hypot(fx, fy)
			if d > r+0.3 {
				continue
			}
			lt := 0.5 - 0.35*(fx+fy)/r/1.4 // light from the upper left
			col := base.mix(black, 0.45).mix(base.mix(white, 0.25), math.Max(0, math.Min(1, lt+0.25)))
			if d > r-1.1 {
				col = base.mix(black, 0.55) // rim
			}
			if d > r-2.2 && d <= r-1.1 && fx+fy < -2 {
				col = base.mix(white, 0.5) // rim highlight
			}
			px[y][x] = col
		}
	}
	rows := strings.Split(strings.Trim(badgeGlyphs[glyph], "\n"), "\n")
	gs := len(rows)
	scale := 1.0
	if s < 16 { // the small coin of the pop: shrink the glyph to fit
		scale = float64(s-4) / float64(gs)
	}
	off := (float64(s) - float64(gs)*scale) / 2
	for y, row := range rows {
		for x, ch := range row {
			if ch != '#' {
				continue
			}
			X := int(off + float64(x)*scale)
			Y := int(off + float64(y)*scale)
			if X >= 0 && X < s && Y >= 0 && Y < s {
				px[Y][X] = c3(250, 250, 246)
			}
		}
	}
	if sparkle {
		for _, p := range [][2]int{{s - 2, 1}, {s - 1, 1}, {s - 2, 0}, {s - 3, 1}, {s - 2, 2}, {1, s - 4}} {
			if !px[p[1]][p[0]].ok {
				px[p[1]][p[0]] = c3(255, 240, 190)
			}
		}
	}
	return px
}

// badgeLines draws the coin centred in a w×h-cell block (w columns, h rows).
func badgeLines(px [][]pix, w, h int, p termenv.Profile) []string {
	s := len(px)
	scene := &treeScene{w: w, h: h * 2}
	scene.px = make([][]pix, h*2)
	for i := range scene.px {
		scene.px[i] = make([]pix, w)
	}
	ox, oy := (w-s)/2, (h*2-s)/2
	for y := 0; y < s; y++ {
		for x := 0; x < s; x++ {
			if px[y][x].ok {
				scene.set(ox+x, oy+y, px[y][x])
			}
		}
	}
	return scene.lines(p)
}

// spinnerRing is the judging spinner: a ring of dots in quadrant blocks
// with a bright arc going round (frame k).
func spinnerRing(st Styles, k int) []string {
	grid := make([][]dcell, 3)
	for i := range grid {
		grid[i] = make([]dcell, 6)
	}
	head := -float64(k) * math.Pi / 4
	dim := dimmed(st.T, st.T.Accent, 0.35)
	ring(grid, []arcSeg{{lo: -math.Pi, hi: math.Pi, color: func(a float64) Color {
		d := math.Mod(head-a+4*math.Pi, 2*math.Pi)
		if d < math.Pi/2 {
			return st.T.Accent
		}
		return dim
	}}}, 2.2, 1.1)
	return renderCells(st, grid)
}
