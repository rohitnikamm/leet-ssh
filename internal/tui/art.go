package tui

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"sync"

	"github.com/rohitnikamm/leet/internal/images"
)

// Pixel art for kitty terminals (Ghostty, kitty). Each piece is a small
// image drawn into the same cell box its character art fills elsewhere,
// placed with Unicode placeholder cells so it scrolls, clips and clears
// like text. Terminal.app, blocks and no-image sessions keep the
// character art exactly as it was.

//go:embed art/*.png
var artFS embed.FS

var (
	artMu    sync.Mutex
	artCache = map[string]image.Image{}
)

// artPNG is an embedded picture, decoded once.
func artPNG(name string) image.Image {
	artMu.Lock()
	defer artMu.Unlock()
	if im, ok := artCache[name]; ok {
		return im
	}
	b, err := artFS.ReadFile("art/" + name)
	if err != nil {
		panic(err)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	artCache[name] = im
	return im
}

// kittyArt is whether pixel art goes to this terminal as kitty images.
func (m *Model) kittyArt() bool { return m.o.Images == images.Kitty && m.o.Send != nil }

// artScale is how many times each art pixel is enlarged before sending:
// enough that the image is at least as big as its cell box on screen, so
// the terminal only ever shrinks it a little and never blurs it up.
func (m *Model) artScale(img image.Rectangle, cols, rows int) int {
	cw, ch := m.o.CellW, m.o.CellH
	if cw <= 0 || ch <= 0 {
		cw, ch = 10, 22
	}
	sx := (cols*cw + img.Dx() - 1) / max(img.Dx(), 1)
	sy := (rows*ch + img.Dy() - 1) / max(img.Dy(), 1)
	return min(max(min(sx, sy), 1), 16)
}

// sendArt makes sure the terminal has the picture named key as image id,
// placed over cols×rows cells; draw makes it (w×h art pixels) and is
// called only when the terminal does not have it yet. It returns the
// bytes it sent.
func (m *Model) sendArt(id uint32, key string, w, h int, draw func() image.Image, cols, rows int) int {
	if m.artSent == nil {
		m.artSent = map[uint32]string{}
	}
	scale := m.artScale(image.Rect(0, 0, w, h), cols, rows)
	sig := fmt.Sprintf("%s|%dx%d|%d", key, cols, rows, scale)
	if m.artSent[id] == sig {
		return 0
	}
	b := images.KittyTransmitSprite(id, draw(), cols, rows, scale)
	m.o.Send(b)
	m.artSent[id] = sig
	return len(b)
}

// artLines are the placeholder lines for image id over cols×rows cells.
func artLines(id uint32, cols, rows int) []string {
	out := make([]string, rows)
	for r := range out {
		out[r] = images.KittyRun(id, r, 0, cols)
	}
	return out
}

// Image ids for the art: one per slot, so a new look replaces the old.
const (
	artBadgeID uint32 = 0x7e2000 // + result state
	artHeatID  uint32 = 0x7e2100
	artDialID  uint32 = 0x7e2200 // + the card's place on Home
	artTreeID  uint32 = 0x7e2300
	// The presents opening on the tree: + the beat.
	artPresentsID uint32 = 0x7e2400
)

// nrgba is a blank picture to draw art into.
func nrgba(w, h int) *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, w, h)) }

func setPix(im *image.NRGBA, x, y int, c pix) {
	if image.Pt(x, y).In(im.Rect) {
		im.SetNRGBA(x, y, color.NRGBA{c.r, c.g, c.b, 255})
	}
}

// hexPix reads "#rrggbb" or "rrggbb".
func hexPix(s string) pix {
	c := rgb(s)
	return c3(c[0], c[1], c[2])
}
