package tui

import (
	"image"
	"strings"
)

// The activity grid in kitty terminals: a 5×5 tile per day, 6 art pixels
// to a week (its two cells) and seven rows in 48 pixels, each tile lit
// along its top and left edge and shaded along its bottom and right. The
// ramp is the theme blues, pine to foam, on a navy empty tile.

// heatRamp is each level's dark edge, body and light edge.
var heatRamp = [5][3]pix{
	{hexPix("1b1a2b"), hexPix("232136"), hexPix("282640")},
	{hexPix("222d5a"), hexPix("2c4f86"), hexPix("39649a")},
	{hexPix("2a5a92"), hexPix("3582b4"), hexPix("4d9ec4")},
	{hexPix("3a86ad"), hexPix("4fb2ca"), hexPix("7acad4")},
	{hexPix("52a8bd"), hexPix("86d8d2"), hexPix("c2efd6")},
}

const heatPH = 48 // art pixels for the seven day rows

// heatTileY is the top of day row d's tile.
var heatTileY = [7]int{1, 8, 15, 22, 28, 35, 42}

// heatImage draws levels[week][day] (-1: a day still to come) as tiles,
// 6·weeks × 48 art pixels.
func heatImage(levels [][7]int) *image.NRGBA {
	im := nrgba(6*len(levels), heatPH)
	for wk, days := range levels {
		for d, lv := range days {
			if lv < 0 {
				continue
			}
			dark, base, light := heatRamp[lv][0], heatRamp[lv][1], heatRamp[lv][2]
			for y := 0; y < 5; y++ {
				for x := 0; x < 5; x++ {
					c := base
					switch {
					case x == 4 || y == 4:
						c = dark
					case x == 0 || y == 0:
						c = light
					}
					setPix(im, wk*6+x, heatTileY[d]+y, c)
				}
			}
		}
	}
	return im
}

// heatKey names a grid's look, for sending it only when it changes.
func heatKey(levels [][7]int) string {
	var b strings.Builder
	b.WriteString("heat:")
	for _, days := range levels {
		for _, lv := range days {
			b.WriteByte(byte('0' + lv + 1))
		}
	}
	return b.String()
}

// heatArt is the grid's seven rows as placeholder cells, two to a week;
// false when the art does not suit this session (no kitty, a light theme).
func (m *Model) heatArt(levels [][7]int) ([]string, bool) {
	if !m.kittyArt() || m.st.T.Light || len(levels) == 0 {
		return nil, false
	}
	cols := 2 * len(levels)
	m.sendArt(artHeatID, heatKey(levels), 6*len(levels), heatPH, func() image.Image { return heatImage(levels) }, cols, 7)
	return artLines(artHeatID, cols, 7), true
}
