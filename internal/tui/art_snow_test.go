package tui

import (
	"image/color"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/images"
)

// snowArtModel: snow falling (with sweeping) in a terminal with Ghostty's
// cell size, images landing in sent.
func snowArtModel(t *testing.T, proto images.Protocol, sent *sentLog, w, h int, theme string) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	f.snow, f.sweep, f.theme = "auto", true, theme
	o := Options{Backend: f, Renderer: colourRenderer(termenv.TrueColor), Now: func() time.Time { return now }, NoFetch: true, Seed: 7,
		Images: proto, TrueColor: true, CellW: 7, CellH: 16}
	if sent != nil {
		o.Send = sent.send
	}
	m := New(o)
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.home.dialFrame = dialFrames
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	if !m.snow.on {
		t.Fatal("no snow on December 23")
	}
	return m, f
}

type screenCell struct {
	r  rune
	id uint32 // a kitty placeholder's image id (0: text)
}

// screenCells reads a rendered line into cells, telling placeholder cells
// by the foreground colour they carry.
func screenCells(line string) []screenCell {
	var out []screenCell
	var fg uint32
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			j := escEnd(line, i)
			seq := line[i:j]
			if strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m") {
				ps := strings.Split(seq[2:len(seq)-1], ";")
				for k := 0; k < len(ps); k++ {
					switch {
					case ps[k] == "" || ps[k] == "0" || ps[k] == "39":
						fg = 0
					case ps[k] == "38" && k+4 < len(ps) && ps[k+1] == "2":
						r, _ := strconv.Atoi(ps[k+2])
						g, _ := strconv.Atoi(ps[k+3])
						b, _ := strconv.Atoi(ps[k+4])
						fg = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
						k += 4
					}
				}
			}
			i = j
			continue
		}
		r, n := []rune(line[i:])[0], len(string([]rune(line[i:])[0]))
		i += n
		switch {
		case r == 0x10EEEE:
			out = append(out, screenCell{r, fg})
		case unicode.Is(unicode.Mn, r) || runewidth.RuneWidth(r) == 0:
		default:
			for k := 0; k < runewidth.RuneWidth(r); k++ {
				out = append(out, screenCell{r: r})
			}
		}
	}
	return out
}

func isSnowID(id uint32) bool {
	return id >= snowSpriteID && id < snowSpriteID+spriteCount || id >= snowDriftID && id < snowDriftID+256
}

// checkSnowCells: every snow picture cell is on a cell the frame left
// blank (or a box's top edge), outside every box, and the lines fit.
func checkSnowCells(t *testing.T, m *Model, view string) (drift, sprite int) {
	t.Helper()
	for y, l := range strings.Split(view, "\n") {
		if w := ansi.StringWidth(l); w > m.w {
			t.Errorf("line %d is %d wide in %d", y, w, m.w)
		}
		for x, c := range screenCells(l) {
			if !isSnowID(c.id) {
				continue
			}
			if c.id >= snowDriftID {
				drift++
			} else {
				sprite++
			}
			g := m.snow.grid
			if y >= len(g) || x >= len(g[y]) || g[y][x] != ' ' && g[y][x] != '▁' || m.snow.inside[y][x] {
				t.Errorf("snow picture over %q at %d,%d", string(g[y][x]), x, y)
			}
		}
	}
	return
}

func TestSnowKitty(t *testing.T) {
	var sent sentLog
	m, _ := snowArtModel(t, images.Kitty, &sent, 120, 40, "")
	v := ticks(m, 600)
	drift, sprite := checkSnowCells(t, m, v)
	if drift < 20 || sprite == 0 {
		t.Fatalf("%d drift cells and %d flake cells after a minute", drift, sprite)
	}
	if strings.ContainsAny(v, "❄•∙▂▃▄▅▆▇") {
		t.Error("character snow in a kitty terminal")
	}
	runs := 0
	for _, im := range decodeKitty(t, sent.take()) {
		b := im.img.Bounds()
		switch {
		case im.id >= snowDriftID && im.id < snowDriftID+256:
			runs++
			if b.Dx()%7 != 0 || b.Dy() != driftRows*16 || im.cols != b.Dx()/7 || im.rows != driftRows {
				t.Errorf("drift picture %v in %dx%d cells", b, im.cols, im.rows)
			}
		case im.id >= snowSpriteID && im.id < snowSpriteID+spriteCount:
			if b.Dx() != 7 || b.Dy() != 16 || im.cols != 1 || im.rows != 1 {
				t.Errorf("sprite %v in %dx%d cells", b, im.cols, im.rows)
			}
		default:
			continue
		}
		// Pixel art with the page showing through: clear corners, and
		// every pixel either clear or solid (no soft edges).
		if _, _, _, a := im.img.At(0, 0).RGBA(); a != 0 {
			t.Errorf("image %x has an opaque corner", im.id)
		}
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if a := color.NRGBAModel.Convert(im.img.At(x, y)).(color.NRGBA).A; a != 0 && a != 255 {
					t.Fatalf("image %x: alpha %d at %d,%d", im.id, a, x, y)
				}
			}
		}
	}
	if runs == 0 {
		t.Error("no drift pictures sent")
	}
}

// The lit windward face, one lee shadow, a deep pool low on the lee side:
// three inner tones, the crest and the line, and nothing else.
func TestDriftLighting(t *testing.T) {
	var hs []int
	for i := 0; i < 22; i++ {
		hs = append(hs, int(16*pow15(float64(i)+0.5, 22)))
	}
	pic := drawDrift(hs, 3, true, snowPx{7, 16, 1})
	tones := map[pix]int{}
	for _, c := range pic.px {
		tones[c]++
	}
	for _, c := range []pix{snowLight, snowMid, snowShadow, snowCream, snowLine} {
		if tones[c] == 0 {
			t.Errorf("no %v in the drift", c)
		}
	}
	if len(tones) != 5 {
		t.Errorf("%d colours in a drift", len(tones))
	}
	// The windward (left) half is lit; most of the lee (right) half is not.
	lit := [2]int{}
	all := [2]int{}
	for p, c := range pic.px {
		half := min(p[0]*2/(22*7), 1)
		all[half]++
		if c == snowLight || c == snowCream {
			lit[half]++
		}
	}
	if lit[0]*10 < all[0]*9 || lit[1]*10 > all[1]*6 {
		t.Errorf("lit %v of %v pixels (windward, lee)", lit, all)
	}
}

func pow15(x, l float64) float64 {
	return math.Pow(math.Sin(math.Pi*x/l), 1.5)
}

func TestSnowKittyResize(t *testing.T) {
	var sent sentLog
	m, _ := snowArtModel(t, images.Kitty, &sent, 120, 40, "")
	ticks(m, 600)
	for _, sz := range [][2]int{{80, 24}, {150, 44}, {30, 10}, {12, 5}, {120, 40}} {
		sent.take()
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		v := ticks(m, 30)
		checkSnowCells(t, m, v)
		// The pictures on screen are ones the terminal has.
		live := map[uint32]bool{}
		for _, r := range m.snowPix.runs {
			live[r.id] = true
		}
		for _, l := range strings.Split(v, "\n") {
			for _, c := range screenCells(l) {
				if c.id >= snowDriftID && c.id < snowDriftID+256 && !live[c.id] {
					t.Errorf("%dx%d: placeholder for a freed picture %x", sz[0], sz[1], c.id)
				}
			}
		}
	}
}

// The character snow (Terminal.app, light themes) is the snow there was:
// nothing sent, no placeholders, the same frames as with no images at all.
func TestSnowBlocksUnchanged(t *testing.T) {
	var sent sentLog
	a, _ := snowArtModel(t, images.Blocks, &sent, 120, 40, "")
	b, _ := snowArtModel(t, images.Off, nil, 120, 40, "")
	for i := 0; i < 5; i++ {
		va, vb := ticks(a, 100), ticks(b, 100)
		if va != vb {
			t.Fatal("blocks snow differs from no-image snow")
		}
		if strings.ContainsRune(va, 0x10EEEE) {
			t.Fatal("placeholders in a blocks terminal")
		}
	}
	if sent.b.Len() != 0 {
		t.Errorf("%d bytes of images sent to a blocks terminal", sent.b.Len())
	}
	var ks sentLog
	l, _ := snowArtModel(t, images.Kitty, &ks, 120, 40, "rose-pine-dawn")
	v := ticks(l, 400)
	for _, line := range strings.Split(v, "\n") {
		for _, c := range screenCells(line) {
			if isSnowID(c.id) {
				t.Fatal("pixel snow on a light theme")
			}
		}
	}
}

// Snow goes over SSH: measure what it costs a second in a kitty terminal,
// the lines that change plus the pictures, while it falls and while the
// mouse sweeps a box top back and forth.
func TestSnowKittyBandwidth(t *testing.T) {
	var sent sentLog
	m, _ := snowArtModel(t, images.Kitty, &sent, 120, 40, "")
	clock := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	m.wheelClock = func() time.Time { return clock }
	prev := strings.Split(ticks(m, 600), "\n")
	top := -1
	for y, row := range m.snow.grid {
		if strings.Contains(string(row), "▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁") {
			top = y
			break
		}
	}
	if top < 1 {
		t.Fatal("no box top")
	}
	measure := func(sweep bool) (lines, pics int) {
		sent.take()
		x, dx := 20, 3
		for i := 0; i < 100; i++ {
			clock = clock.Add(snowTick)
			if sweep {
				m.Update(tea.MouseMsg{X: x, Y: top - 1, Action: tea.MouseActionMotion})
				if x += dx; x > 60 || x < 20 {
					dx = -dx
				}
			}
			m.Update(snowTickMsg{})
			cur := strings.Split(m.View(), "\n")
			for y := range cur {
				if y >= len(prev) || cur[y] != prev[y] {
					lines += len(cur[y]) + 8
				}
			}
			prev = cur
		}
		return lines * snowFPS / 100, sent.b.Len() * snowFPS / 100
	}
	ql, qp := measure(false)
	sl, sp := measure(true)
	t.Logf("kitty snow at 120x40, %d fps: falling %d B/s of lines + %d B/s of pictures; sweeping %d + %d B/s", snowFPS, ql, qp, sl, sp)
	if ql+qp > 40_000 || sl+sp > 120_000 {
		t.Errorf("snow sends %d B/s falling, %d sweeping", ql+qp, sl+sp)
	}
}
