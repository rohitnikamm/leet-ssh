package images

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/creack/pty"
)

// treePNG draws a small binary tree diagram like LeetCode's: white
// background, three circles with dark outlines, two thin edges.
func treeImage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 240, 160))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	dark := color.RGBA{40, 40, 40, 255}
	green := color.RGBA{120, 200, 120, 255}
	circle := func(cx, cy, r int) {
		for y := cy - r - 2; y <= cy+r+2; y++ {
			for x := cx - r - 2; x <= cx+r+2; x++ {
				d := math.Hypot(float64(x-cx), float64(y-cy))
				switch {
				case d <= float64(r)-2:
					img.SetRGBA(x, y, green)
				case d <= float64(r):
					img.SetRGBA(x, y, dark)
				}
			}
		}
	}
	line := func(x0, y0, x1, y1 int) {
		n := max(abs(x1-x0), abs(y1-y0))
		for i := 0; i <= n; i++ {
			x := x0 + (x1-x0)*i/n
			y := y0 + (y1-y0)*i/n
			img.SetRGBA(x, y, dark)
			img.SetRGBA(x+1, y, dark)
		}
	}
	line(120, 40, 60, 120)
	line(120, 40, 180, 120)
	circle(120, 40, 22)
	circle(60, 120, 22)
	circle(180, 120, 22)
	return img
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func encode(t *testing.T, img image.Image, kind string) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch kind {
	case "png":
		err = png.Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	case "gif":
		err = gif.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRefs(t *testing.T) {
	h := `<p>Example 1:</p><img alt="tree &amp; more" src="https://assets.leetcode.com/uploads/2021/01/08/tree1.jpg" style="width: 304px; height: 182px;" />
		<IMG src='/static/x.png' width="120"><img src="data:image/png;base64,AAAA"><img alt="none">`
	refs := Refs(h)
	if len(refs) != 2 {
		t.Fatalf("refs = %+v", refs)
	}
	if r := refs[0]; r.URL != "https://assets.leetcode.com/uploads/2021/01/08/tree1.jpg" || r.Alt != "tree & more" || r.WidthPx != 304 || r.HeightPx != 182 {
		t.Errorf("first = %+v", r)
	}
	if r := refs[1]; r.URL != "https://leetcode.com/static/x.png" || r.WidthPx != 120 {
		t.Errorf("relative = %+v", r)
	}
}

func TestDecodeFormats(t *testing.T) {
	dir := t.TempDir()
	tree := treeImage()
	for _, kind := range []string{"png", "jpeg", "gif"} {
		p := filepath.Join(dir, "tree."+kind)
		if err := os.WriteFile(p, encode(t, tree, kind), 0o600); err != nil {
			t.Fatal(err)
		}
		img, svg, err := DecodeFile(p)
		if err != nil || svg || img.Bounds().Dx() != 240 || img.Bounds().Dy() != 160 {
			t.Errorf("%s: %v svg=%v", kind, err, svg)
		}
	}
	svgPath := filepath.Join(dir, "d.svg")
	_ = os.WriteFile(svgPath, []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`), 0o600)
	if img, svg, err := DecodeFile(svgPath); err != nil || !svg || img != nil {
		t.Errorf("svg: %v %v", svg, err)
	}
	junk := filepath.Join(dir, "junk.png")
	_ = os.WriteFile(junk, []byte("not an image"), 0o600)
	if _, _, err := DecodeFile(junk); err == nil {
		t.Error("junk decoded")
	}
}

func TestStoreCaches(t *testing.T) {
	data := encode(t, treeImage(), "png")
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/missing.png" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	defer srv.Close()
	s := NewStore(filepath.Join(t.TempDir(), "img"))
	now := time.Now()
	s.Now = func() time.Time { return now }
	refs := []Ref{{URL: srv.URL + "/tree.png", Alt: "tree"}, {URL: srv.URL + "/missing.png"}}
	got := s.Load(context.Background(), refs)
	if got[0].Err != nil || got[0].Img == nil || got[0].Label(1) != "tree" {
		t.Fatalf("first: %+v", got[0])
	}
	if got[1].Err == nil || got[1].Label(2) != "image 2" {
		t.Errorf("missing image should fail: %+v", got[1])
	}
	if fi, err := os.Stat(got[0].Path); err != nil || fi.Mode().Perm() != 0o600 || filepath.Ext(got[0].Path) != ".png" {
		t.Errorf("cached file: %v", err)
	}
	h := hits.Load()
	if p, err := s.Fetch(context.Background(), refs[0].URL); err != nil || p != got[0].Path || hits.Load() != h {
		t.Error("second fetch should come from the cache")
	}
	now = now.Add(MaxAge + time.Hour)
	if _, err := s.Fetch(context.Background(), refs[0].URL); err != nil || hits.Load() != h+1 {
		t.Error("an old copy should be fetched again")
	}
	srv.Close() // offline: the old copy is still used
	now = now.Add(MaxAge + time.Hour)
	if _, err := s.Fetch(context.Background(), refs[0].URL); err != nil {
		t.Errorf("offline with a cached copy: %v", err)
	}
}

func TestFit(t *testing.T) {
	img := treeImage() // 240×160
	if c, r := Fit(img, Ref{}, 70, 20); c != 30 || r != 10 {
		t.Errorf("natural = %d×%d, want 30×10", c, r)
	}
	if c, r := Fit(img, Ref{WidthPx: 800}, 70, 40); c != 70 || r != 23 {
		t.Errorf("wide = %d×%d", c, r)
	}
	if c, r := Fit(img, Ref{WidthPx: 800}, 70, 12); r != 12 || c != 36 {
		t.Errorf("height-capped = %d×%d", c, r)
	}
}

func TestDownscaleKeepsThinLines(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := 0; y < 100; y++ {
		img.SetRGBA(50, y, color.RGBA{0, 0, 0, 255}) // a 1px line, 1% of the width
	}
	px := Downscale(img, 10, 10)
	if c := px.RGBAAt(5, 5); c.R > 150 {
		t.Errorf("thin line faded to %v", c)
	}
	if c := px.RGBAAt(1, 5); c.R < 240 {
		t.Errorf("background not white: %v", c)
	}
}

func TestHalfBlocksGolden(t *testing.T) {
	lines := HalfBlocks(treeImage(), 30, 10, false)
	if len(lines) != 10 {
		t.Fatalf("%d lines", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 30 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
	golden.RequireEqual(t, []byte(strings.Join(lines, "\n")+"\n"))
	tc := HalfBlocks(treeImage(), 30, 10, true)
	if !strings.Contains(tc[0], "\x1b[38;2;") {
		t.Error("truecolor output has no 24-bit colours")
	}
}

func TestColor256(t *testing.T) {
	for c, want := range map[color.RGBA]int{
		{0, 0, 0, 255}: 16, {255, 255, 255, 255}: 231, {255, 0, 0, 255}: 196, {128, 128, 128, 255}: 244,
	} {
		if got := Color256(c); got != want {
			t.Errorf("%v -> %d, want %d", c, got, want)
		}
	}
}

func TestKitty(t *testing.T) {
	lines := KittyPlaceholders(0x0a0b0c, 12, 3)
	if len(lines) != 3 {
		t.Fatal(len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 12 {
			t.Errorf("row %d is %d wide", i, w)
		}
		if !strings.HasPrefix(l, "\x1b[38;2;10;11;12m\U0010EEEE"+string(diacritics[i])+string(diacritics[0])) {
			t.Errorf("row %d = %q", i, l)
		}
	}
	tx := string(KittyTransmit(7, treeImage(), 30, 10))
	if !strings.HasPrefix(tx, "\x1b_Ga=T,U=1,f=100,q=2,i=7,c=30,r=10,") || !strings.HasSuffix(tx, "\x1b\\") {
		t.Errorf("transmit = %.80q", tx)
	}
	if n := strings.Count(tx, "\x1b_G"); n < 1 || strings.Count(tx, "m=0") != 1 {
		t.Errorf("chunks: %d, final markers %d", n, strings.Count(tx, "m=0"))
	}
}

func TestITerm2AndSixel(t *testing.T) {
	s := ITerm2Image(treeImage(), 30, 10)
	if !strings.HasPrefix(s, "\x1b]1337;File=inline=1;") || !strings.Contains(s, "width=30;height=10") || ansi.StringWidth(s) != 0 {
		t.Errorf("iterm2 = %.60q", s)
	}
	six := SixelImage(treeImage(), 60, 40)
	if !strings.HasPrefix(six, "\x1bP0;1q\"1;1;60;40") || !strings.HasSuffix(six, "\x1b\\") || strings.Count(six, "-") < 7 {
		t.Errorf("sixel = %.60q", six)
	}
	crop := Crop(treeImage(), 10, 5, 9)
	if crop.Bounds().Dy() != 80 {
		t.Errorf("crop height %d", crop.Bounds().Dy())
	}
}

func TestChoose(t *testing.T) {
	for _, c := range []struct {
		name string
		term string
		env  []string
		r    Reply
		want Protocol
	}{
		{"terminal.app", "xterm-256color", nil, Reply{Answered: true}, Blocks},
		{"terminal.app env", "xterm-256color", []string{"TERM_PROGRAM=Apple_Terminal"}, Reply{Answered: true, Sixel: true, CellW: 7, CellH: 16}, Blocks},
		{"ghostty", "xterm-ghostty", nil, Reply{}, Kitty},
		{"ghostty reply", "xterm-256color", nil, Reply{Version: "ghostty 1.2.0"}, Kitty},
		{"kitty", "xterm-256color", nil, Reply{Version: "kitty(0.39.1)"}, Kitty},
		{"iterm2 reply", "xterm-256color", nil, Reply{Version: "iTerm2 3.5.10"}, ITerm2},
		{"iterm2 LC_TERMINAL", "xterm-256color", []string{"LC_TERMINAL=iTerm2"}, Reply{}, ITerm2},
		{"wezterm", "xterm-256color", nil, Reply{Version: "WezTerm 20240203", Sixel: true}, ITerm2},
		{"sixel", "xterm-256color", nil, Reply{Answered: true, Sixel: true, CellW: 10, CellH: 20}, Sixel},
		{"sixel without cell size", "xterm-256color", nil, Reply{Answered: true, Sixel: true}, Blocks},
	} {
		if got := Choose(c.term, c.env, c.r); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if p, ok := ParseProtocol("iTerm2"); !ok || p != ITerm2 {
		t.Error("ParseProtocol iTerm2")
	}
	if _, ok := ParseProtocol("auto"); ok {
		t.Error("auto should not be decided")
	}
}

// fakeTerm answers Query like a terminal would.
func fakeTerm(t *testing.T, answer string) Reply {
	t.Helper()
	inR, inW, err := os.Pipe() // a file, so the reader can be cancelled like a tty
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { inR.Close(); inW.Close() })
	var asked bytes.Buffer
	out := writerFunc(func(p []byte) (int, error) {
		asked.Write(p)
		if answer != "" {
			go func() { _, _ = inW.Write([]byte(answer)) }()
		}
		return len(p), nil
	})
	r := Query(inR, out, 500*time.Millisecond)
	if !strings.Contains(asked.String(), "\x1b[c") {
		t.Error("no DA1 query sent")
	}
	return r
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestQuery(t *testing.T) {
	r := fakeTerm(t, "\x1bP>|ghostty 1.2.0\x1b\\"+"\x1b[6;20;10t"+"\x1b[?62;22;4c")
	if !r.Answered || r.Version != "ghostty 1.2.0" || !r.Sixel || r.CellW != 10 || r.CellH != 20 {
		t.Errorf("ghostty reply = %+v", r)
	}
	if Choose("xterm-256color", nil, r) != Kitty {
		t.Error("ghostty should get kitty")
	}
	r = fakeTerm(t, "\x1b[?1;2c") // Terminal.app answers only DA1
	if !r.Answered || r.Version != "" || r.Sixel {
		t.Errorf("terminal.app reply = %+v", r)
	}
	start := time.Now()
	r = fakeTerm(t, "") // says nothing: give up at the timeout
	if r.Answered || time.Since(start) > 3*time.Second {
		t.Errorf("silent terminal: %+v after %v", r, time.Since(start))
	}
}

// A terminal that answers nothing (and draws whatever it gets): Detect gives
// up at its timeout, picks blocks, and leaves nothing on the screen.
func TestDetectSilentTerminal(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skip("no pty:", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	emu := cvt.NewSafeEmulator(80, 24)
	defer emu.Close()
	go func() { _, _ = io.Copy(io.Discard, emu) }() // its own replies go nowhere
	go func() { _, _ = io.Copy(emu, ptmx) }()
	start := time.Now()
	s := Detect("auto", "xterm-256color", nil, tty)
	if s.Protocol != Blocks || time.Since(start) > 5*time.Second {
		t.Errorf("silent terminal: %+v after %v", s, time.Since(start))
	}
	time.Sleep(200 * time.Millisecond)
	if got := strings.TrimSpace(emu.String()); got != "" {
		t.Errorf("the queries left %q on the screen", got)
	}
	if strings.Contains(queries, "\x1b_") {
		t.Error("queries include an APC string")
	}
}
