package images

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
)

// Fit picks the size in terminal cells for an image: about its natural size
// (8 pixels to a column), no wider than maxCols and no taller than maxRows.
// A cell is about twice as tall as it is wide.
func Fit(img image.Image, r Ref, maxCols, maxRows int) (cols, rows int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || maxCols < 1 || maxRows < 1 {
		return 0, 0
	}
	natural := w
	if r.WidthPx > 0 {
		natural = r.WidthPx
	}
	cols = min(max(natural/8, 12), maxCols)
	rows = int(math.Round(float64(cols) * float64(h) / float64(w) / 2))
	if rows > maxRows {
		rows = maxRows
		cols = max(int(math.Round(float64(rows)*2*float64(w)/float64(h))), 1)
	}
	return max(cols, 1), max(rows, 1)
}

// Downscale shrinks img to w×h pixels. Each output pixel mixes the average of
// the pixels it covers with the darkest of them, so the thin dark lines of
// tree and graph diagrams survive shrinking instead of fading to grey.
func Downscale(img image.Image, w, h int) *image.RGBA {
	src := Flatten(img)
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, max((y+1)*sh/h, y*sh/h+1)
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, max((x+1)*sw/w, x*sw/w+1)
			var sum [3]float64
			darkest, dl := [3]float64{255, 255, 255}, math.Inf(1)
			n := 0.0
			for yy := y0; yy < y1 && yy < sh; yy++ {
				for xx := x0; xx < x1 && xx < sw; xx++ {
					i := src.PixOffset(xx, yy)
					r, g, b := float64(src.Pix[i]), float64(src.Pix[i+1]), float64(src.Pix[i+2])
					sum[0], sum[1], sum[2] = sum[0]+r, sum[1]+g, sum[2]+b
					if l := 0.299*r + 0.587*g + 0.114*b; l < dl {
						dl, darkest = l, [3]float64{r, g, b}
					}
					n++
				}
			}
			if n == 0 {
				continue
			}
			o := out.PixOffset(x, y)
			for c := 0; c < 3; c++ {
				v := 0.55*sum[c]/n + 0.45*darkest[c]
				out.Pix[o+c] = clamp8(v)
			}
			out.Pix[o+3] = 255
		}
	}
	return sharpen(out)
}

// sharpen is a light unsharp mask, which crisps edges at block resolution.
func sharpen(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(b)
	copy(out.Pix, img.Pix)
	const amount = 0.35
	for y := 1; y < b.Dy()-1; y++ {
		for x := 1; x < b.Dx()-1; x++ {
			o := img.PixOffset(x, y)
			for c := 0; c < 3; c++ {
				blur := 0.0
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						blur += float64(img.Pix[img.PixOffset(x+dx, y+dy)+c])
					}
				}
				blur /= 9
				v := float64(img.Pix[o+c])
				out.Pix[o+c] = clamp8(v + amount*(v-blur))
			}
		}
	}
	return out
}

func clamp8(v float64) uint8 {
	switch {
	case v < 0:
		return 0
	case v > 255:
		return 255
	}
	return uint8(v + 0.5)
}

// HalfBlocks draws img in cols×rows cells with "▀": the top pixel is the
// foreground and the bottom one the background. With trueColor false it uses
// the 256-colour palette (Terminal.app). Each line ends with a reset.
func HalfBlocks(img image.Image, cols, rows int, trueColor bool) []string {
	px := Downscale(img, cols, rows*2)
	lines := make([]string, rows)
	for r := 0; r < rows; r++ {
		var sb strings.Builder
		lastFG, lastBG := "", ""
		for c := 0; c < cols; c++ {
			top := px.RGBAAt(c, 2*r)
			bot := px.RGBAAt(c, 2*r+1)
			fg, bg := sgr(top, trueColor, 38), sgr(bot, trueColor, 48)
			if fg != lastFG {
				sb.WriteString(fg)
				lastFG = fg
			}
			if bg != lastBG {
				sb.WriteString(bg)
				lastBG = bg
			}
			sb.WriteString("▀")
		}
		sb.WriteString("\x1b[0m")
		lines[r] = sb.String()
	}
	return lines
}

func sgr(c color.RGBA, trueColor bool, base int) string {
	if trueColor {
		return fmt.Sprintf("\x1b[%d;2;%d;%d;%dm", base, c.R, c.G, c.B)
	}
	return fmt.Sprintf("\x1b[%d;5;%dm", base, Color256(c))
}

// Color256 is the nearest xterm-256 colour: the 6×6×6 cube or the grey ramp.
func Color256(c color.RGBA) int {
	levels := []int{0, 95, 135, 175, 215, 255}
	near := func(v uint8) int {
		best, bd := 0, 1<<30
		for i, l := range levels {
			if d := (int(v) - l) * (int(v) - l); d < bd {
				best, bd = i, d
			}
		}
		return best
	}
	ri, gi, bi := near(c.R), near(c.G), near(c.B)
	cube := 16 + 36*ri + 6*gi + bi
	cd := sq(int(c.R)-levels[ri]) + sq(int(c.G)-levels[gi]) + sq(int(c.B)-levels[bi])
	avg := (int(c.R) + int(c.G) + int(c.B)) / 3
	gi2 := min(max((avg-8+5)/10, 0), 23)
	gv := 8 + 10*gi2
	gd := sq(int(c.R)-gv) + sq(int(c.G)-gv) + sq(int(c.B)-gv)
	if gd < cd {
		return 232 + gi2
	}
	return cube
}

func sq(x int) int { return x * x }

// PNG encodes img (flattened onto white) as PNG.
func PNG(img image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, Flatten(img))
	return b.Bytes()
}

// Crop returns the part of img that rows r0..r1 (inclusive) of a rows-tall
// cell grid show.
func Crop(img image.Image, rows, r0, r1 int) image.Image {
	b := img.Bounds()
	if r0 <= 0 && r1 >= rows-1 {
		return img
	}
	y0 := b.Min.Y + r0*b.Dy()/rows
	y1 := b.Min.Y + (r1+1)*b.Dy()/rows
	type sub interface {
		SubImage(image.Rectangle) image.Image
	}
	if s, ok := img.(sub); ok {
		return s.SubImage(image.Rect(b.Min.X, y0, b.Max.X, y1))
	}
	f := Flatten(img)
	return f.SubImage(image.Rect(0, y0-b.Min.Y, b.Dx(), y1-b.Min.Y))
}

// ---- kitty graphics protocol, Unicode placeholders ---------------------------

// The kitty protocol draws an image wherever the terminal finds placeholder
// cells for it (U+10EEEE, its id in the foreground colour, the row and column
// in combining marks). They are text, so they scroll, clip and clear with the
// rest of the screen; the image itself is sent once.

// KittyTransmit sends img as image id and makes a virtual placement of
// cols×rows cells. q=2 keeps the terminal from answering.
func KittyTransmit(id uint32, img image.Image, cols, rows int) []byte {
	return kittySend(id, PNG(img), cols, rows)
}

// KittyTransmitSprite sends pixel art over the kitty protocol. Unlike
// KittyTransmit it keeps transparency, so the page shows around the art, and
// it enlarges each pixel to a scale×scale block first, so the terminal's own
// smooth scaling cannot blur the pixels.
func KittyTransmitSprite(id uint32, img image.Image, cols, rows, scale int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, Enlarge(img, scale))
	return kittySend(id, b.Bytes(), cols, rows)
}

// Enlarge makes each pixel of img a scale×scale block, keeping alpha.
func Enlarge(img image.Image, scale int) *image.NRGBA {
	scale = max(scale, 1)
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx()*scale, b.Dy()*scale))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y))
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					out.Set(x*scale+dx, y*scale+dy, c)
				}
			}
		}
	}
	return out
}

func kittySend(id uint32, pngData []byte, cols, rows int) []byte {
	data := base64.StdEncoding.EncodeToString(pngData)
	var b bytes.Buffer
	first := true
	for len(data) > 0 {
		chunk := data[:min(4096, len(data))]
		data = data[len(chunk):]
		more := 0
		if len(data) > 0 {
			more = 1
		}
		if first {
			fmt.Fprintf(&b, "\x1b_Ga=T,U=1,f=100,q=2,i=%d,c=%d,r=%d,m=%d;%s\x1b\\", id, cols, rows, more, chunk)
			first = false
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	return b.Bytes()
}

// KittyDelete frees an image in the terminal.
func KittyDelete(id uint32) []byte { return []byte(fmt.Sprintf("\x1b_Ga=d,d=I,q=2,i=%d\x1b\\", id)) }

// KittyMaxRows is how many rows the placeholder diacritics can number.
var KittyMaxRows = len(diacritics)

// KittyPlaceholders are the cells for image id: one line per row. The first
// cell of a row names the row and column 0; the rest follow on by themselves.
func KittyPlaceholders(id uint32, cols, rows int) []string {
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", (id>>16)&0xff, (id>>8)&0xff, id&0xff)
	rest := strings.Repeat("\U0010EEEE", max(cols-1, 0))
	lines := make([]string, rows)
	for r := 0; r < rows && r < len(diacritics); r++ {
		lines[r] = fg + "\U0010EEEE" + string(diacritics[r]) + string(diacritics[0]) + rest + "\x1b[39m"
	}
	return lines
}

// diacritics number rows and columns (kitty's rowcolumn-diacritics.txt, all
// 297 of them).
var diacritics = []rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F, 0x0346, 0x034A,
	0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357, 0x035B, 0x0363, 0x0364, 0x0365,
	0x0366, 0x0367, 0x0368, 0x0369, 0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F,
	0x0483, 0x0484, 0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
	0x0598, 0x0599, 0x059C, 0x059D, 0x059E, 0x059F, 0x05A0, 0x05A1, 0x05A8, 0x05A9,
	0x05AB, 0x05AC, 0x05AF, 0x05C4, 0x0610, 0x0611, 0x0612, 0x0613, 0x0614, 0x0615,
	0x0616, 0x0617, 0x0657, 0x0658, 0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6,
	0x06D7, 0x06D8, 0x06D9, 0x06DA, 0x06DB, 0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2,
	0x06E4, 0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733, 0x0735, 0x0736,
	0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743, 0x0745, 0x0747, 0x0749, 0x074A,
	0x07EB, 0x07EC, 0x07ED, 0x07EE, 0x07EF, 0x07F0, 0x07F1, 0x07F3, 0x0816, 0x0817,
	0x0818, 0x0819, 0x081B, 0x081C, 0x081D, 0x081E, 0x081F, 0x0820, 0x0821, 0x0822,
	0x0823, 0x0825, 0x0826, 0x0827, 0x0829, 0x082A, 0x082B, 0x082C, 0x082D, 0x0951,
	0x0953, 0x0954, 0x0F82, 0x0F83, 0x0F86, 0x0F87, 0x135D, 0x135E, 0x135F, 0x17DD,
	0x193A, 0x1A17, 0x1A75, 0x1A76, 0x1A77, 0x1A78, 0x1A79, 0x1A7A, 0x1A7B, 0x1A7C,
	0x1B6B, 0x1B6D, 0x1B6E, 0x1B6F, 0x1B70, 0x1B71, 0x1B72, 0x1B73, 0x1CD0, 0x1CD1,
	0x1CD2, 0x1CDA, 0x1CDB, 0x1CE0, 0x1DC0, 0x1DC1, 0x1DC3, 0x1DC4, 0x1DC5, 0x1DC6,
	0x1DC7, 0x1DC8, 0x1DC9, 0x1DCB, 0x1DCC, 0x1DD1, 0x1DD2, 0x1DD3, 0x1DD4, 0x1DD5,
	0x1DD6, 0x1DD7, 0x1DD8, 0x1DD9, 0x1DDA, 0x1DDB, 0x1DDC, 0x1DDD, 0x1DDE, 0x1DDF,
	0x1DE0, 0x1DE1, 0x1DE2, 0x1DE3, 0x1DE4, 0x1DE5, 0x1DE6, 0x1DFE, 0x20D0, 0x20D1,
	0x20D4, 0x20D5, 0x20D6, 0x20D7, 0x20DB, 0x20DC, 0x20E1, 0x20E7, 0x20E9, 0x20F0,
	0x2CEF, 0x2CF0, 0x2CF1, 0x2DE0, 0x2DE1, 0x2DE2, 0x2DE3, 0x2DE4, 0x2DE5, 0x2DE6,
	0x2DE7, 0x2DE8, 0x2DE9, 0x2DEA, 0x2DEB, 0x2DEC, 0x2DED, 0x2DEE, 0x2DEF, 0x2DF0,
	0x2DF1, 0x2DF2, 0x2DF3, 0x2DF4, 0x2DF5, 0x2DF6, 0x2DF7, 0x2DF8, 0x2DF9, 0x2DFA,
	0x2DFB, 0x2DFC, 0x2DFD, 0x2DFE, 0x2DFF, 0xA66F, 0xA67C, 0xA67D, 0xA6F0, 0xA6F1,
	0xA8E0, 0xA8E1, 0xA8E2, 0xA8E3, 0xA8E4, 0xA8E5, 0xA8E6, 0xA8E7, 0xA8E8, 0xA8E9,
	0xA8EA, 0xA8EB, 0xA8EC, 0xA8ED, 0xA8EE, 0xA8EF, 0xA8F0, 0xA8F1, 0xAAB0, 0xAAB2,
	0xAAB3, 0xAAB7, 0xAAB8, 0xAABE, 0xAABF, 0xAAC1, 0xFE20, 0xFE21, 0xFE22, 0xFE23,
	0xFE24, 0xFE25, 0xFE26, 0x10A0F, 0x10A38, 0x1D185, 0x1D186, 0x1D187, 0x1D188, 0x1D189,
	0x1D1AA, 0x1D1AB, 0x1D1AC, 0x1D1AD, 0x1D242, 0x1D243, 0x1D244,
}

// ---- iTerm2 and sixel: drawn over cells after the frame -----------------------

// ITerm2Image is an inline image of cols×rows cells at the cursor.
func ITerm2Image(img image.Image, cols, rows int) string {
	data := PNG(img)
	return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=%d;preserveAspectRatio=0:%s\x07",
		len(data), cols, rows, base64.StdEncoding.EncodeToString(data))
}

// SixelImage encodes img at w×h pixels with the 216-colour cube.
func SixelImage(img image.Image, w, h int) string {
	px := scaleNearest(Flatten(img), w, h)
	var b strings.Builder
	b.WriteString("\x1bP0;1q")
	fmt.Fprintf(&b, "\"1;1;%d;%d", w, h)
	idx := make([]uint8, w*h)
	used := [216]bool{}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := px.RGBAAt(x, y)
			i := uint8((int(c.R)*5+127)/255*36 + (int(c.G)*5+127)/255*6 + (int(c.B)*5+127)/255)
			idx[y*w+x] = i
			used[i] = true
		}
	}
	for i := 0; i < 216; i++ {
		if used[i] {
			r, g, bl := i/36, i/6%6, i%6
			fmt.Fprintf(&b, "#%d;2;%d;%d;%d", i, r*20, g*20, bl*20)
		}
	}
	for y0 := 0; y0 < h; y0 += 6 {
		var inBand [216]bool
		for y := y0; y < min(y0+6, h); y++ {
			for x := 0; x < w; x++ {
				inBand[idx[y*w+x]] = true
			}
		}
		firstColor := true
		for ci := 0; ci < 216; ci++ {
			if !inBand[ci] {
				continue
			}
			if !firstColor {
				b.WriteByte('$')
			}
			firstColor = false
			fmt.Fprintf(&b, "#%d", ci)
			run, last := 0, byte(0)
			flush := func() {
				switch {
				case run == 0:
				case run > 3:
					fmt.Fprintf(&b, "!%d%c", run, last)
				default:
					b.WriteString(strings.Repeat(string(last), run))
				}
			}
			for x := 0; x < w; x++ {
				bits := 0
				for k := 0; k < 6 && y0+k < h; k++ {
					if idx[(y0+k)*w+x] == uint8(ci) {
						bits |= 1 << k
					}
				}
				ch := byte(63 + bits)
				if ch == last {
					run++
					continue
				}
				flush()
				run, last = 1, ch
			}
			flush()
		}
		b.WriteByte('-')
	}
	b.WriteString("\x1b\\")
	return b.String()
}

func scaleNearest(src *image.RGBA, w, h int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out.SetRGBA(x, y, src.RGBAAt(x*sw/w, y*sh/h))
		}
	}
	return out
}

// KittyCell is the one placeholder cell at row r, column c of image id.
func KittyCell(id uint32, r, c int) string {
	if r >= len(diacritics) || c >= len(diacritics) {
		return " "
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm\U0010EEEE%c%c\x1b[39m", (id>>16)&0xff, (id>>8)&0xff, id&0xff, diacritics[r], diacritics[c])
}

// KittyRun is n placeholder cells of image id in a row: row r, columns
// c..c+n-1, each naming its own row and column, so the run can be cut or
// spliced anywhere (an overlay, snow) and the cells left still show the
// right part of the image.
func KittyRun(id uint32, r, c, n int) string {
	if n < 1 {
		return ""
	}
	if r >= len(diacritics) || c+n > len(diacritics) {
		return strings.Repeat(" ", n)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", (id>>16)&0xff, (id>>8)&0xff, id&0xff)
	for i := 0; i < n; i++ {
		b.WriteRune(0x10EEEE)
		b.WriteRune(diacritics[r])
		b.WriteRune(diacritics[c+i])
	}
	b.WriteString("\x1b[39m")
	return b.String()
}
