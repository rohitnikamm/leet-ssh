package tui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// kittyImage is one image sent with the kitty protocol.
type kittyImage struct {
	id         uint32
	cols, rows int
	img        image.Image
	size       int // bytes on the wire
}

var reKittyHead = regexp.MustCompile(`^a=T,U=1,f=100,q=2,i=(\d+),c=(\d+),r=(\d+),m=\d$`)

// decodeKitty reads every image transmission in b.
func decodeKitty(t *testing.T, b []byte) []kittyImage {
	t.Helper()
	var out []kittyImage
	var cur *kittyImage
	var data strings.Builder
	finish := func() {
		if cur == nil {
			return
		}
		raw, err := base64.StdEncoding.DecodeString(data.String())
		if err != nil {
			t.Fatalf("image %d: base64: %v", cur.id, err)
		}
		im, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("image %d: png: %v", cur.id, err)
		}
		cur.img = im
		out = append(out, *cur)
		cur = nil
		data.Reset()
	}
	for _, part := range strings.Split(string(b), "\x1b_G")[1:] {
		body, _, _ := strings.Cut(part, "\x1b\\")
		ctl, payload, _ := strings.Cut(body, ";")
		if m := reKittyHead.FindStringSubmatch(ctl); m != nil {
			finish()
			cur = &kittyImage{id: uint32(atoiT(m[1])), cols: atoiT(m[2]), rows: atoiT(m[3])}
		}
		if cur == nil {
			continue // a delete
		}
		cur.size += len("\x1b_G") + len(body) + len("\x1b\\")
		data.WriteString(payload)
		if strings.HasSuffix(ctl, "m=0") {
			finish()
		}
	}
	finish()
	return out
}

func atoiT(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

type sentLog struct{ b bytes.Buffer }

func (s *sentLog) send(b []byte) { s.b.Write(b) }
func (s *sentLog) take() []byte {
	out := append([]byte(nil), s.b.Bytes()...)
	s.b.Reset()
	return out
}

// artModel is a signed-in model in a kitty terminal whose images land in sent.
func artModel(t *testing.T, proto images.Protocol, sent *sentLog) *Model {
	t.Helper()
	f := newFake(t, true)
	o := Options{Backend: f, Renderer: colourRenderer(termenv.TrueColor), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Images: proto, TrueColor: true, CellW: 10, CellH: 22}
	if sent != nil {
		o.Send = sent.send
	}
	m := New(o)
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	return m
}

// unscale undoes images.Enlarge, checking every block is one colour.
func unscale(t *testing.T, im image.Image, w, h int) *image.NRGBA {
	t.Helper()
	b := im.Bounds()
	if b.Dx()%w != 0 || b.Dy()%h != 0 || b.Dx()/w != b.Dy()/h {
		t.Fatalf("image %v is not a whole multiple of %dx%d", b, w, h)
	}
	s := b.Dx() / w
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(im.At(x*s, y*s)).(color.NRGBA)
			for dy := 0; dy < s; dy++ {
				for dx := 0; dx < s; dx++ {
					if d := color.NRGBAModel.Convert(im.At(x*s+dx, y*s+dy)).(color.NRGBA); d != c {
						t.Fatalf("pixel (%d,%d) is not one colour: %v vs %v (not nearest-neighbour)", x, y, c, d)
					}
				}
			}
			out.SetNRGBA(x, y, c)
		}
	}
	return out
}

// sameNRGBA: a and b have the same pixels (fully clear pixels match whatever their colour).
func sameNRGBA(t *testing.T, name string, got image.Image, want image.Image) {
	t.Helper()
	if got.Bounds().Size() != want.Bounds().Size() {
		t.Fatalf("%s: size %v, want %v", name, got.Bounds().Size(), want.Bounds().Size())
	}
	gb, wb := got.Bounds(), want.Bounds()
	bad := 0
	for y := 0; y < gb.Dy(); y++ {
		for x := 0; x < gb.Dx(); x++ {
			g := color.NRGBAModel.Convert(got.At(gb.Min.X+x, gb.Min.Y+y)).(color.NRGBA)
			w := color.NRGBAModel.Convert(want.At(wb.Min.X+x, wb.Min.Y+y)).(color.NRGBA)
			if g.A == 0 && w.A == 0 {
				continue
			}
			if g != w {
				if bad < 5 {
					t.Errorf("%s: pixel (%d,%d) = %v, want %v", name, x, y, g, w)
				}
				bad++
			}
		}
	}
	if bad > 0 {
		t.Errorf("%s: %d pixels differ", name, bad)
	}
}

func resultCard(m *Model, st resultState) *verdictView {
	v := newVerdictView(m, leetcode.KindSubmit)
	v.judging, v.state, v.frame = false, st, tickFrames
	return v
}

// In a kitty terminal the Accepted, Wrong Answer and Time Limit badges are
// the hand-drawn coins, sent once with their alpha, enlarged without
// smoothing, in the same 18×9 cells.
func TestBadgeKitty(t *testing.T) {
	sent := &sentLog{}
	m := artModel(t, images.Kitty, sent)
	for st, name := range badgeArt {
		v := resultCard(m, st)
		ls := v.badge()
		if len(ls) != 9 {
			t.Fatalf("%s: %d rows", name, len(ls))
		}
		for _, l := range ls {
			if w := ansi.StringWidth(l); w != 18 {
				t.Errorf("%s: row %d wide", name, w)
			}
			if !strings.Contains(l, "\U0010EEEE") {
				t.Errorf("%s: row is not placeholders: %q", name, l)
			}
		}
		imgs := decodeKitty(t, sent.take())
		if len(imgs) != 1 {
			t.Fatalf("%s: %d images sent", name, len(imgs))
		}
		k := imgs[0]
		if k.id != artBadgeID+uint32(st) || k.cols != 18 || k.rows != 9 {
			t.Errorf("%s: id %x %dx%d", name, k.id, k.cols, k.rows)
		}
		px := unscale(t, k.img, 28, 32)
		sameNRGBA(t, name, px, artPNG(name))
		if px.NRGBAAt(0, 0).A != 0 || px.NRGBAAt(14, 18).A != 255 {
			t.Errorf("%s: corner alpha %d, centre alpha %d", name, px.NRGBAAt(0, 0).A, px.NRGBAAt(14, 18).A)
		}
		v.badge()
		if b := sent.take(); len(b) != 0 {
			t.Errorf("%s: sent again (%d bytes)", name, len(b))
		}
	}
	// The other states keep the drawn coin.
	v := resultCard(m, rsOffline)
	if strings.Contains(strings.Join(v.badge(), ""), "\U0010EEEE") {
		t.Error("the offline badge should stay character art")
	}
}

// No kitty (Terminal.app), or kitty with no way to send: the badge is
// exactly the character coin.
func TestBadgeBlocksUnchanged(t *testing.T) {
	for _, proto := range []images.Protocol{images.Blocks, images.Off, images.Kitty} {
		m := artModel(t, proto, nil) // kitty without Send falls back too
		for _, st := range []resultState{rsAccepted, rsWrong, rsLimit, rsError} {
			for _, fr := range []int{0, 1, 2, 4, tickFrames} {
				v := resultCard(m, st)
				v.frame = fr
				got := strings.Join(v.badge(), "\n")
				v.m.o.Images = images.Off
				want := strings.Join(oldBadge(v), "\n")
				v.m.o.Images = proto
				if got != want {
					t.Errorf("%v state %d frame %d: badge changed", proto, st, fr)
				}
			}
		}
	}
}

// oldBadge is the badge as drawn before the pixel art.
func oldBadge(v *verdictView) []string {
	c := rgb(v.m.st.Hex(v.stateColor()))
	base := c3(c[0], c[1], c[2])
	size, bright := 18, 0.0
	switch {
	case v.frame == 0:
		size = 10
	case v.frame == 1:
		size = 14
	case v.frame == 2:
		bright = 0.3
	case v.frame == 3:
		bright = 0.12
	}
	sparkle := v.state == rsAccepted && (v.frame >= 11 || v.frame == 4 || v.frame == 5 || v.frame == 8 || v.frame == 9)
	return badgeLines(medallion(base, stateGlyph[v.state], size, bright, sparkle), 18, 9, v.m.o.Renderer.ColorProfile())
}

// The Accepted card in kitty survives resizing; narrow cards drop the
// badge for the one-character mark and send nothing.
func TestBadgeKittyResize(t *testing.T) {
	m, _ := acceptedCard(t, termenv.TrueColor, images.Kitty, 120, 44, nil)
	sent := &sentLog{}
	m.o.Send = sent.send
	m.artSent = nil
	if !strings.Contains(m.View(), "\U0010EEEE") {
		t.Fatal("no badge placeholders on the Accepted card")
	}
	if n := len(decodeKitty(t, sent.take())); n != 1 {
		t.Errorf("%d images sent for the badge", n)
	}
	checkResizes(t, m)
	sent.take()
	m.Update(tea.WindowSizeMsg{Width: 58, Height: 30})
	if v := m.View(); strings.Contains(v, "\U0010EEEE") {
		t.Error("a narrow card still has the badge image")
	}
	if b := sent.take(); len(b) != 0 {
		t.Errorf("a narrow card sent %d bytes", len(b))
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 44})
	if !strings.Contains(m.View(), "\U0010EEEE") {
		t.Error("the badge did not come back")
	}
	if b := sent.take(); len(b) != 0 {
		t.Errorf("the badge was sent again on the way back (%d bytes)", len(b))
	}
}

func loadPNG(t *testing.T, path string) image.Image {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return im
}

// The Go grid draws the mockup's pixels (ghd_sv heat_v3, ramp B) for
// the same data: a busy demo year and a nearly empty one.
func TestHeatImageMatchesMockup(t *testing.T) {
	today := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"busy", "real"} {
		raw, err := os.ReadFile("testdata/art/heat_" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var counts map[string]int
		if err := json.Unmarshal(raw, &counts); err != nil {
			t.Fatal(err)
		}
		offset := (int(today.Weekday()) + 6) % 7
		start := today.AddDate(0, 0, -offset-7*51)
		levels := make([][7]int, 52)
		for wk := range levels {
			for d := 0; d < 7; d++ {
				day := start.AddDate(0, 0, wk*7+d)
				if day.After(today) {
					levels[wk][d] = -1
					continue
				}
				levels[wk][d] = heatLevel(counts[day.Format("2006-01-02")])
			}
		}
		sameNRGBA(t, name, heatImage(levels), loadPNG(t, "testdata/art/heat_"+name+".png"))
	}
}

// Home in kitty: the grid is one picture in the same 2-cells-a-week box,
// sent once, again only when the window changes how many weeks fit, and
// gone (character squares) with a light theme.
func TestHeatKitty(t *testing.T) {
	sent := &sentLog{}
	m := artModel(t, images.Kitty, sent)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	v := m.View()
	heat := 0
	for _, l := range plainLines(v) {
		if strings.HasPrefix(strings.TrimSpace(l), "Mon") || strings.HasPrefix(strings.TrimSpace(l), "Wed") {
			if !strings.Contains(l, "\U0010EEEE") {
				t.Errorf("activity row without the picture: %q", l)
			}
			heat++
		}
	}
	if heat == 0 {
		t.Fatalf("no activity grid on Home:\n%s", ansi.Strip(v))
	}
	var grid *kittyImage
	for _, k := range decodeKitty(t, sent.take()) {
		if k.id == artHeatID {
			k := k
			grid = &k
		}
	}
	if grid == nil || grid.rows != 7 || grid.cols%2 != 0 {
		t.Fatalf("grid image: %+v", grid)
	}
	px := unscale(t, grid.img, 3*grid.cols, heatPH)
	if px.NRGBAAt(0, 0).A != 0 || px.NRGBAAt(2, 3).A != 255 {
		t.Error("the grid lost its transparency between tiles")
	}
	m.View()
	if b := sent.take(); len(decodeKitty(t, b)) != 0 {
		t.Error("an unchanged grid was sent again")
	}
	checkResizes(t, m)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 40})
	m.View()
	sent.take()
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if !strings.Contains(m.View(), "\U0010EEEE") {
		t.Error("the grid did not come back at 120 columns")
	}
	found := false
	for _, k := range decodeKitty(t, sent.take()) {
		found = found || k.id == artHeatID && k.cols != 0
	}
	if !found {
		t.Error("a resize that changes the weeks did not send the grid again")
	}
}

// Without kitty the grid is exactly the old squares; light themes keep
// them in kitty too.
func TestHeatBlocksUnchanged(t *testing.T) {
	a := artModel(t, images.Blocks, nil)
	b := artModel(t, images.Kitty, nil) // kitty with no way to send
	for _, m := range []*Model{a, b} {
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	}
	if a.View() != b.View() {
		t.Error("kitty without Send differs from blocks")
	}
	sent := &sentLog{}
	c := artModel(t, images.Kitty, sent)
	dawn, _ := LookupTheme("rose-pine-dawn")
	c.applyTheme(dawn)
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	_ = c.View()
	for _, k := range decodeKitty(t, sent.take()) {
		if k.id == artHeatID {
			t.Error("a light theme got the dark pixel grid")
		}
	}
}

// The Go dial draws the mockup's pixels (ghd_blend ui_final, v2 polished)
// in Rosé Pine Moon's colours, for the mockup's counts and a few more.
func TestDialImageMatchesMockup(t *testing.T) {
	raw, err := os.ReadFile("testdata/art/dial_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string][][3]any
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	dc := dialColours{arcs: []pix{hexPix("9ccfd8"), hexPix("f6c177"), hexPix("eb6f92")}, base: hexPix("232136"), text: hexPix("e0def4")}
	for name, rows := range cases {
		var cs []diffCount
		for _, r := range rows {
			cs = append(cs, diffCount{name: r[0].(string), solved: int(r[1].(float64)), total: int(r[2].(float64))})
		}
		got := dialImage(cs, dc, dialGeomFor(22, 11))
		want := loadPNG(t, "testdata/art/dial_"+name+".png")
		solved, _ := sums(cs)
		if solved >= 100 {
			// Three digits do not fit where the mockup's two sit; only the
			// ring has to match.
			text := color.NRGBA{0xe0, 0xde, 0xf4, 255}
			ring := image.NewNRGBA(want.Bounds())
			for y := 0; y < 125; y++ {
				for x := 0; x < 110; x++ {
					w := color.NRGBAModel.Convert(want.At(x, y)).(color.NRGBA)
					if w == text || got.NRGBAAt(x, y) == text {
						got.SetNRGBA(x, y, color.NRGBA{})
						continue
					}
					ring.SetNRGBA(x, y, w)
				}
			}
			want = ring
		}
		sameNRGBA(t, name, got, want)
	}
}

// Every count from 0 to 4 digits finds a place inside the ring at both
// gauge sizes, clear of the ring and of the text rows under it.
func TestDialNumberFits(t *testing.T) {
	for _, sz := range [][2]int{{22, 11}, {18, 9}} {
		g := dialGeomFor(sz[0], sz[1])
		hi := midpointHalfWidths(g.ri)
		for _, n := range []string{"0", "7", "26", "88", "150", "888", "1000", "4152", "8888"} {
			pts, ok := dialNumber(n, g, hi)
			if !ok {
				t.Errorf("%dx%d: %s does not fit", sz[0], sz[1], n)
				continue
			}
			textTop := g.ph * (g.gh/2 + 1) / g.gh
			for _, p := range pts {
				if p.Y >= textTop {
					t.Errorf("%dx%d: %s runs into the text rows", sz[0], sz[1], n)
					break
				}
			}
		}
	}
}

// Home in kitty: each gauge is a picture with the total and "Solved" as
// text cells in it, sent once per look; the opening animation and a
// resize send new looks; Terminal.app keeps the character dial.
func TestDialKitty(t *testing.T) {
	sent := &sentLog{}
	m := artModel(t, images.Kitty, sent)
	m.Update(tea.WindowSizeMsg{Width: 180, Height: 50})
	v := m.View()
	ids := map[uint32]kittyImage{}
	for _, k := range decodeKitty(t, sent.take()) {
		if k.id >= artDialID && k.id < artDialID+3 {
			ids[k.id] = k
		}
	}
	if len(ids) != 3 {
		t.Fatalf("%d dial images at 180 columns, want 3", len(ids))
	}
	for id, k := range ids {
		if k.cols != 22 || k.rows != 11 {
			t.Errorf("dial %x: %dx%d cells", id, k.cols, k.rows)
		}
		px := unscale(t, k.img, 110, 125)
		if px.NRGBAAt(0, 0).A != 0 {
			t.Error("the dial lost its transparency")
		}
	}
	plain := ansi.Strip(v)
	if !strings.Contains(plain, "/4152") || strings.Count(plain, "Solved") < 3 {
		t.Errorf("the totals are not text on the dials:\n%s", plain)
	}
	m.View()
	if n := len(decodeKitty(t, sent.take())); n != 0 {
		t.Errorf("%d images sent again for an unchanged screen", n)
	}
	checkResizes(t, m)
	// 94 columns: one 18×9 gauge beside the split bars.
	sent.take()
	m.Update(tea.WindowSizeMsg{Width: 94, Height: 30})
	m.View()
	small := false
	for _, k := range decodeKitty(t, sent.take()) {
		small = small || k.id == artDialID && k.cols == 18 && k.rows == 9
	}
	if !small {
		t.Error("the small gauge was not sent at 94 columns")
	}
	// Too short for a gauge: no dial image placeholders at all.
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	if strings.Count(m.View(), "\U0010EEEE") > 0 && strings.Contains(ansi.Strip(m.View()), "Solved\n") {
		t.Error("a dial image in a window too small for one")
	}

	b := artModel(t, images.Blocks, nil)
	c := artModel(t, images.Kitty, nil)
	for _, x := range []*Model{b, c} {
		x.Update(tea.WindowSizeMsg{Width: 180, Height: 50})
	}
	if b.View() != c.View() {
		t.Error("kitty with no way to send differs from Terminal.app")
	}
}

// The opening sweep sends at most five looks of each pixel dial.
func TestDialKittyOpening(t *testing.T) {
	sent := &sentLog{}
	m := artModel(t, images.Kitty, sent)
	m.Update(tea.WindowSizeMsg{Width: 180, Height: 50})
	m.anim = true
	m.home.dialStarted = false
	m.startDials()
	m.View()
	for i := 0; i < dialFrames+2; i++ {
		m.dialTickUpdate()
		m.View()
	}
	n := 0
	for _, k := range decodeKitty(t, sent.take()) {
		if k.id >= artDialID && k.id < artDialID+3 {
			n++
		}
	}
	if n == 0 || n > 15 {
		t.Errorf("%d dial images for the opening, want 1..15", n)
	}
}
