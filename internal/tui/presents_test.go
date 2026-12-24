package tui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"
	"github.com/rohitnikamm/leet/internal/images"
)

// The ground drawn in Go is the ground in the shipped tree, pixel for
// pixel, so an open present sits in exactly the same snow.
func TestGroundMatchesArt(t *testing.T) {
	g := ground(nil)
	im := artPNG("tree_lit.png")
	bad := 0
	for y := 74; y < treeArtH; y++ { // above, the tree covers the trunk
		for x := 0; x < treeArtW; x++ {
			p := g.px[y][x]
			if !p.ok {
				continue
			}
			got := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			if got.R != p.r || got.G != p.g || got.B != p.b || got.A != 255 {
				if bad < 10 {
					t.Errorf("%d,%d: art %v ground %v", x, y, got, p)
				}
				bad++
			}
		}
	}
}

// The beats: about two and a half seconds, the last one held.
func TestPresentsBeats(t *testing.T) {
	total := 0
	for n, b := range xmasBeats {
		switch {
		case n == len(xmasBeats)-1:
			if b.ms != 0 {
				t.Errorf("the last beat lasts %dms; it should stay", b.ms)
			}
		case b.ms < 120 || b.ms > 450:
			t.Errorf("beat %d lasts %dms", n, b.ms)
		}
		total += b.ms
	}
	if total < 2000 || total > 3000 {
		t.Errorf("the opening takes %dms", total)
	}
	lit := map[int]bool{1: true, 2: true, 24: true}
	prev := xmasImage(0, lit, false)
	sameNRGBA(t, "beat 0", prev, treeImage(lit, false))
	for n := 1; n < len(xmasBeats); n++ {
		im := xmasImage(n, lit, false)
		if same(im, prev) {
			t.Errorf("beat %d looks like beat %d", n, n-1)
		}
		prev = im
	}
	// The end: every bauble and the star lit, the presents open.
	end, on := prev, artPNG("tree_lit.png")
	for d, p := range treeBaubles {
		if end.At(p[0]+1, p[1]+1) != on.At(p[0]+1, p[1]+1) {
			t.Errorf("day %d's bauble is not lit at the end", d+1)
		}
	}
	if end.At(37, 5) != on.At(37, 5) {
		t.Error("the star is not lit at the end")
	}
	closed := treeImage(allDays(), true)
	for i, b := range xboxes {
		if same(end.SubImage(image.Rect(b.x0, b.yt()-6, b.x1+1, b.yt()+2)), closed.SubImage(image.Rect(b.x0, b.yt()-6, b.x1+1, b.yt()+2))) {
			t.Errorf("present %d did not open", i)
		}
	}
}

func same(a, b image.Image) bool {
	r := a.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if color.NRGBAModel.Convert(a.At(x, y)) != color.NRGBAModel.Convert(b.At(x, y)) {
				return false
			}
		}
	}
	return true
}

func presentsKitty(t *testing.T, w, h int) (*Model, *sentLog) {
	t.Helper()
	m, _ := adventModel(t, dec25, "on", termenv.TrueColor, w, h, decDays(1, 2, 24)...)
	sent := &sentLog{}
	m.o.Images, m.o.Send, m.o.CellW, m.o.CellH = images.Kitty, sent.send, 10, 22
	return m, sent
}

// presentsSent is the beat pictures among those sent.
func presentsSent(t *testing.T, sent *sentLog) []kittyImage {
	t.Helper()
	var out []kittyImage
	for _, k := range decodeKitty(t, sent.take()) {
		if k.id >= artPresentsID && k.id < artPresentsID+uint32(len(xmasBeats)) {
			out = append(out, k)
		}
	}
	return out
}

func placeholderID(id uint32) string {
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", (id>>16)&0xff, (id>>8)&0xff, id&0xff)
}

// In kitty each beat is its own image, sent once; the last stays on
// screen, and a replay sends nothing.
func TestPresentsKitty(t *testing.T) {
	m, sent := presentsKitty(t, 160, 50)
	if m.advent.anim != animPresents {
		t.Fatal("not opening")
	}
	got := map[uint32]int{}
	for i := 0; m.advent.anim == animPresents; i++ {
		n := m.advent.frame
		v := m.View()
		if !strings.Contains(v, placeholderID(artPresentsID+uint32(n))) {
			t.Fatalf("beat %d is not on screen", n)
		}
		for _, k := range presentsSent(t, sent) {
			got[k.id]++
			if k.cols != 38 || k.rows != 26 {
				t.Errorf("beat image %x is %d×%d", k.id, k.cols, k.rows)
			}
		}
		m.Update(adventTickMsg{})
		if i > 20 {
			t.Fatal("never ends")
		}
	}
	v := m.View()
	for _, k := range presentsSent(t, sent) {
		got[k.id]++
	}
	last := artPresentsID + uint32(len(xmasBeats)-1)
	if !strings.Contains(v, placeholderID(last)) || strings.Contains(v, placeholderID(artTreeID)) {
		t.Error("the open tree is not what stays")
	}
	for n := range xmasBeats {
		if c := got[artPresentsID+uint32(n)]; c != 1 {
			t.Errorf("beat %d sent %d times", n, c)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("t")}) // inline: t replays
	if m.advent.anim != animPresents {
		t.Fatal("t did not replay")
	}
	for m.advent.anim == animPresents {
		m.View()
		m.Update(adventTickMsg{})
	}
	m.View()
	if ks := presentsSent(t, sent); len(ks) > 0 {
		t.Errorf("the replay sent %d pictures", len(ks))
	}
}

// A resize in the middle: the beat on screen is sent again for the new
// box, never left at the old size, and the opening goes on to the end.
func TestPresentsResizeMidway(t *testing.T) {
	m, sent := presentsKitty(t, 160, 50)
	for m.advent.frame < 4 {
		m.View()
		m.Update(adventTickMsg{})
	}
	sent.take()
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 44})
	m.View()
	ks := presentsSent(t, sent)
	if len(ks) == 0 || ks[len(ks)-1].id != artPresentsID+4 || ks[len(ks)-1].cols != 28 || ks[len(ks)-1].rows != 19 {
		t.Fatalf("beat 4 after the resize: %+v", ks)
	}
	checkResizes(t, m)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	for m.advent.anim == animPresents {
		m.View()
		for _, k := range presentsSent(t, sent) {
			if k.cols != 38 || k.rows != 26 {
				t.Errorf("beat image %x at %d×%d in the big box", k.id, k.cols, k.rows)
			}
		}
		m.Update(adventTickMsg{})
	}
	v := m.View()
	if !strings.Contains(v, placeholderID(artPresentsID+uint32(len(xmasBeats)-1))) {
		t.Error("the open tree is not on screen after the resizes")
	}
	// Half blocks too.
	hb, _ := adventModel(t, dec25, "on", termenv.TrueColor, 180, 50, decDays(1)...)
	hb.Update(adventTickMsg{})
	checkResizes(t, hb)
	for i := 0; i < 10 && hb.advent.anim == animPresents; i++ {
		hb.Update(adventTickMsg{})
	}
	if hb.advent.anim != animNone {
		t.Error("the half-block opening did not end after the resizes")
	}
}

// ---- mockups ---------------------------------------------------------------

// LEET_PRESENTS_OUT=dir writes every beat as PNGs (1×, 4×, 8×) for the
// contact sheets.
func TestPresentsMockFrames(t *testing.T) {
	dir := os.Getenv("LEET_PRESENTS_OUT")
	if dir == "" {
		t.Skip("LEET_PRESENTS_OUT not set")
	}
	lit := map[int]bool{}
	for d := 1; d <= 23; d++ {
		if d != 4 && d != 9 && d != 15 && d != 20 {
			lit[d] = true
		}
	}
	bg := c3(0x23, 0x21, 0x36)
	for n := range xmasBeats {
		im := xmasImage(n, lit, false)
		for _, k := range []int{1, 4, 8} {
			writeMock(t, dir, fmt.Sprintf("f%d_%dx.png", n, k), im, k)
		}
	}
	for _, s := range []float64{1, 0.74} {
		for n := 0; n < presentsHBBeats; n++ {
			sc := treePresentsHB(n, lit, false, s, bg)
			im := nrgba(sc.w, sc.h)
			for y := 0; y < sc.h; y++ {
				for x := 0; x < sc.w; x++ {
					if p := sc.px[y][x]; p.ok {
						setPix(im, x, y, p)
					}
				}
			}
			writeMock(t, dir, fmt.Sprintf("hb%v_f%d_1x.png", s, n), im, 1)
			writeMock(t, dir, fmt.Sprintf("hb%v_f%d_8x.png", s, n), im, 8)
		}
	}
}

func writeMock(t *testing.T, dir, name string, im *image.NRGBA, k int) {
	bg := image.NewNRGBA(im.Rect)
	draw.Draw(bg, bg.Rect, &image.Uniform{color.NRGBA{0x23, 0x21, 0x36, 255}}, image.Point{}, draw.Src)
	draw.Draw(bg, bg.Rect, im, image.Point{}, draw.Over)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, images.Enlarge(bg, k))
}

// LEET_PRESENTS_GHOSTTY=dir with LEET_PREVIEW_SIZE=WxH and
// LEET_PREVIEW_CELL=WxH writes what leet sends a kitty terminal through
// Christmas morning, beat by beat (view<n>.bin, with the pictures it
// sends), for playing in a real Ghostty.
func TestPresentsGhosttyPreview(t *testing.T) {
	dir := os.Getenv("LEET_PRESENTS_GHOSTTY")
	if dir == "" {
		t.Skip("LEET_PRESENTS_GHOSTTY not set")
	}
	w, h, cw, ch := 160, 50, 10, 22
	fmt.Sscanf(os.Getenv("LEET_PREVIEW_SIZE"), "%dx%d", &w, &h)
	fmt.Sscanf(os.Getenv("LEET_PREVIEW_CELL"), "%dx%d", &cw, &ch)
	days := []string{}
	for d := 1; d <= 23; d++ {
		if d != 4 && d != 9 && d != 15 && d != 20 {
			days = append(days, fmt.Sprintf("2026-12-%02d", d))
		}
	}
	morning := time.Date(2026, 12, 25, 8, 30, 0, 0, time.Local)
	m, _ := adventModel(t, morning, "on", termenv.TrueColor, w, h, days...)
	sent := &sentLog{}
	m.o.Images, m.o.Send, m.o.CellW, m.o.CellH = images.Kitty, sent.send, cw, ch
	m.artSent = nil
	var ms []string
	for n := 0; ; n++ {
		v := m.View()
		b := append([]byte("\x1b[H"), sent.take()...)
		b = append(b, strings.ReplaceAll(v, "\n", "\r\n")...)
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("view%d.bin", n)), b, 0o644)
		if m.advent.anim != animPresents {
			break
		}
		ms = append(ms, fmt.Sprint(m.presentsBeatMs(m.advent.frame)))
		m.Update(adventTickMsg{})
	}
	os.WriteFile(filepath.Join(dir, "ms.txt"), []byte(strings.Join(ms, " ")), 0o644)
}
