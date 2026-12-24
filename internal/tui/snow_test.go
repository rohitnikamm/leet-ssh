package tui

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/muesli/termenv"
)

func snowModel(t *testing.T, p termenv.Profile, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	f.snow = "auto" // December 23: in season
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, Seed: 7})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.home.dialFrame = dialFrames
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	if !m.snow.on {
		t.Fatal("no snow on December 23")
	}
	return m, f
}

// ticks runs n snow frames, drawing each (the snow reads the last frame).
func ticks(m *Model, n int) string {
	v := m.View()
	for i := 0; i < n; i++ {
		m.Update(snowTickMsg{})
		v = m.View()
	}
	return v
}

func TestSnowSeason(t *testing.T) {
	for d, want := range map[string]bool{"2026-12-01": true, "2026-12-25": true, "2027-01-06": true, "2027-01-07": false, "2026-11-30": false, "2026-07-04": false} {
		day, _ := time.ParseInLocation("2006-01-02", d, time.Local)
		if snowWanted("auto", day, false) != want {
			t.Errorf("%s: %v", d, !want)
		}
	}
	if !snowWanted("on", time.Date(2026, 7, 4, 0, 0, 0, 0, time.Local), false) || snowWanted("off", now, false) || snowWanted("auto", now, true) {
		t.Error("on/off/animations off")
	}
}

func TestSnowGolden(t *testing.T) {
	m, _ := snowModel(t, termenv.Ascii, 100, 30)
	golden.RequireEqual(t, []byte(ansi.Strip(ticks(m, 400))))
}

// Flakes and settled snow only ever take blank cells outside boxes, and
// settled snow only sits on a box's top edge or the header rule.
func TestSnowStaysOffText(t *testing.T) {
	for _, screen := range []string{"home", "problem"} {
		m, _ := snowModel(t, termenv.Ascii, 100, 30)
		if screen == "problem" {
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
			m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		}
		ticks(m, 300)
		m.snow.on = false
		plain := strings.Split(ansi.Strip(m.View()), "\n")
		m.snow.on = true
		snowy := strings.Split(ansi.Strip(m.View()), "\n")
		m.snow.scan(m.View0(), m.w, m.h)
		changed := 0
		for y := range plain {
			a, b := []rune(plain[y]), []rune(snowy[y])
			for x := 0; x < len(a) && x < len(b); x++ {
				if a[x] == b[x] || y == 0 && x >= len(a)-2 { // the header's tree shows the snow's state
					continue
				}
				changed++
				if a[x] == '▁' && !m.snow.inside[y][x] {
					continue // snow resting on a box's top edge covers the line
				}
				if a[x] != ' ' || m.snow.inside[y][x] {
					t.Errorf("%s: snow over %q at %d,%d", screen, a[x], x, y)
				}
			}
		}
		if changed == 0 {
			t.Errorf("%s: no snow at all", screen)
		}
		for k := range m.snow.piles {
			if !m.snow.ground(k[0], k[1]) {
				t.Errorf("%s: snow at %v is not on an edge", screen, k)
			}
		}
	}
}

func TestSnowSettlesAndFallsOnResize(t *testing.T) {
	m, _ := snowModel(t, termenv.Ascii, 100, 30)
	ticks(m, 600)
	if len(m.snow.piles) == 0 {
		t.Fatal("nothing settled after a minute")
	}
	// A resize moves the boxes: snow that is no longer on an edge falls.
	n := len(m.snow.piles)
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	ticks(m, 2)
	for k := range m.snow.piles {
		if !m.snow.ground(k[0], k[1]) {
			t.Errorf("snow left hanging at %v after a resize", k)
		}
	}
	t.Logf("snowy cells: %d before the resize, %d after", n, len(m.snow.piles))
}

func TestSnowToggle(t *testing.T) {
	m, _ := snowModel(t, termenv.Ascii, 100, 30)
	ticks(m, 50)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("*")})
	if m.snow.on || cmd == nil || len(m.snow.flakes) != 0 {
		t.Error("* did not stop the snow")
	}
	if _, c := m.Update(snowTickMsg{}); c != nil {
		t.Error("ticks keep coming with the snow off")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("*")})
	if !m.snow.on {
		t.Error("* did not start it again")
	}
}

// Keep SSH traffic modest: bytes of lines that change, per second.
func TestSnowBandwidth(t *testing.T) {
	m, _ := snowModel(t, termenv.TrueColor, 120, 40)
	prev := strings.Split(ticks(m, 200), "\n")
	total := 0
	const frames = 100
	for i := 0; i < frames; i++ {
		m.Update(snowTickMsg{})
		cur := strings.Split(m.View(), "\n")
		for y := range cur {
			if y >= len(prev) || cur[y] != prev[y] {
				total += len(cur[y]) + 8 // the line plus cursor moves
			}
		}
		prev = cur
	}
	perSec := total * snowFPS / frames
	t.Logf("about %d bytes/s at 120x40", perSec)
	if perSec > 40_000 {
		t.Errorf("snow sends %d bytes/s", perSec)
	}
}

func TestSnowMouseOnlyWhileSnowing(t *testing.T) {
	m, f := snowModel(t, termenv.Ascii, 100, 30)
	m.Init()
	if m.mouseOn {
		t.Fatal("mouse reporting with snow_sweep off: the terminal can't scroll by itself")
	}
	f.sweep = true
	m = New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true})
	m.Init()
	if !m.mouseOn {
		t.Fatal("no mouse reporting with snow_sweep on while it snows")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("*")})
	if m.mouseOn {
		t.Error("mouse reporting left on with the snow off")
	}
	f = newFake(t, true) // out of season: no mouse at all
	m = New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true})
	m.Init()
	if m.mouseOn || m.snow.on {
		t.Error("snow or mouse with snow = off")
	}
}

// Snow with snow_sweep off never asks the terminal for the mouse: no
// mouse-mode sequence goes out.
func TestSnowLeavesTheMouseAlone(t *testing.T) {
	f := newFake(t, true)
	f.snow = "on"
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true, Seed: 7})
	m.SetProblems(fixtureProblems())
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(100, 30))
	time.Sleep(300 * time.Millisecond)
	send(tm, "3")
	time.Sleep(200 * time.Millisecond)
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(tm.FinalOutput(t, teatest.WithFinalTimeout(5*time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"1000", "1001", "1002", "1003", "1004", "1005", "1006"} {
		if bytes.Contains(out, []byte("\x1b[?"+mode+"h")) {
			t.Errorf("mouse mode %s turned on with snow_sweep off", mode)
		}
	}
	if !m.snow.on {
		t.Error("it should be snowing")
	}
}

// A trackpad swipe: 30 wheel events 5 ms apart move at most 3 lines, and
// nothing moves once they stop.
func TestWheelBurstCoalesced(t *testing.T) {
	m, _ := snowModel(t, termenv.Ascii, 100, 30)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("7")}) // the All list
	clock := now
	m.wheelClock = func() time.Time { return clock }
	start := m.all.plist.Index()
	for i := 0; i < 30; i++ {
		m.Update(tea.MouseMsg{X: 10, Y: 10, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
		clock = clock.Add(5 * time.Millisecond)
	}
	if moved := m.all.plist.Index() - start; moved < 1 || moved > 3 {
		t.Errorf("a 30-event burst moved %d lines, want 1-3", moved)
	}
	// Separate notches, 200 ms apart, each move one line.
	at := m.all.plist.Index()
	for i := 0; i < 3; i++ {
		clock = clock.Add(200 * time.Millisecond)
		m.Update(tea.MouseMsg{X: 10, Y: 10, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	}
	if moved := m.all.plist.Index() - at; moved != 3 {
		t.Errorf("3 slow notches moved %d lines, want 3", moved)
	}
}

// The header's tree: 🎄 while it snows, a grey ▲ when not, the row the
// same width either way; * toggles and config.toml remembers.
func TestTreeToggle(t *testing.T) {
	m, f := snowModel(t, termenv.TrueColor, 120, 40)
	m.profile.Username = "rohit"
	row0 := func() string { return strings.Split(m.View(), "\n")[0] }
	on := row0()
	if !strings.Contains(ansi.Strip(on), "rohit 🎄") {
		t.Fatalf("no tree after the username:\n%q", ansi.Strip(on))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("*")})
	off := row0()
	if strings.Contains(off, "🎄") || !strings.Contains(ansi.Strip(off), "rohit ▲ ") {
		t.Fatalf("snow off should show a grey ▲:\n%q", ansi.Strip(off))
	}
	if w1, w2 := ansi.StringWidth(on), ansi.StringWidth(off); w1 != w2 || w1 != 119 {
		t.Errorf("row 0 is %d wide with snow on and %d off, want 119", w1, w2)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("*")})
	if got := strings.Join(f.snowSaved, ","); got != "off,auto" {
		t.Errorf("saved %q, want off,auto (on in season goes back to auto)", got)
	}
	// A click on the tree toggles too (when leet has the mouse).
	m.View()
	m.Update(tea.MouseMsg{X: 117, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: 117, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.snow.on {
		t.Error("a click on the tree should stop the snow")
	}
	// Without colour: ▲• / △.
	a, _ := snowModel(t, termenv.Ascii, 100, 30)
	if r := strings.Split(a.View(), "\n")[0]; !strings.Contains(r, "▲•") {
		t.Errorf("no plain tree: %q", r)
	}
}

// One drift on a box's top edge, drawn: tips are ▁, snowy neighbours
// differ by at most the angle of repose, no cell is ▀, it rests on the
// edge row, and every eighth dropped is on the box or fell off its ends.
func TestDriftOnBox(t *testing.T) {
	st := NewStyles(colourRenderer(termenv.TrueColor), themes[0])
	box := strings.Split(titledBox(st, "Solved", []string{"a", "b"}, 40, 4), "\n")
	lines := append([]string{"", "", ""}, box...)
	lines = append(lines, "", "")
	s := newSnow(1)
	s.still = true // spills count as fallen, so the sum is exact
	s.scan(lines, 60, len(lines))
	y := 3 // the box's top edge
	if !s.ground(20, y) || s.ground(20, y+1) {
		t.Fatal("the top edge should be ground and the inside not")
	}
	for i := 0; i < 400; i++ {
		s.settle(20+i%3, y, 1)
	}
	if s.total() != 400 {
		t.Errorf("total %d after 400 eighths", s.total())
	}
	hs := make([]int, 60)
	top := 0
	for k, h := range s.piles {
		hs[k[0]] = h
		top = max(top, h)
	}
	t.Logf("heights %v", hs)
	if top < 12 {
		t.Errorf("peak %d: the drift should grow tall", top)
	}
	checkRepose(t, s, y)
	cells := map[[2]int]string{}
	edgePiles(st, s, func(x, y int, c string) { cells[[2]int{x, y}] = ansi.Strip(c) })
	for k, c := range cells {
		if c == "▀" {
			t.Errorf("▀ at %v", k)
		}
		if k[1] > y || k[1] < y-2 {
			t.Errorf("snow at row %d, off the edge", k[1])
		}
	}
	var row []string
	for k := 0; k < 3; k++ {
		r := ""
		for x := 0; x < 60; x++ {
			if c, ok := cells[[2]int{x, y - 2 + k}]; ok {
				r += c
			} else {
				r += " "
			}
		}
		row = append(row, r)
	}
	golden.RequireEqual(t, []byte(strings.Join(row, "\n")))
}

// checkRepose: on row y, snow next to bare ground is one eighth, next to
// snow at most repose eighths different; at a box's end at most cliff.
func checkRepose(t *testing.T, s *snowState, y int) {
	t.Helper()
	for x := 0; x < s.w; x++ {
		h := s.piles[[2]int{x, y}]
		if h == 0 {
			continue
		}
		for _, d := range []int{-1, 1} {
			nh := s.piles[[2]int{x + d, y}]
			switch {
			case !s.ground(x+d, y):
				if h > cliff {
					t.Errorf("column %d holds %d at the box's end", x, h)
				}
			case nh == 0 && h > 1:
				t.Errorf("column %d is %d next to bare ground", x, h)
			case nh > 0 && h-nh > repose:
				t.Errorf("column %d steps %d -> %d", x, h, nh)
			}
		}
	}
}

// The frame: the top-left corner is ▁ and the cell under it ▏, so the
// corner closes; the bottom is ▔.
func TestEdgeFrame(t *testing.T) {
	st := NewStyles(colourRenderer(termenv.Ascii), themes[0])
	for _, box := range []string{
		titledBox(st, "Solved", []string{"a"}, 20, 4),
		st.Pane.Width(18).Render("a\nb"),
		st.Card.Width(18).Render("a"),
	} {
		ls := strings.Split(ansi.Strip(box), "\n")
		top, side, bot := []rune(ls[0]), []rune(ls[1]), []rune(ls[len(ls)-1])
		if top[0] != '▁' || side[0] != '▏' || side[len(side)-1] != '▕' || bot[0] != '▔' || top[len(top)-1] != '▁' {
			t.Errorf("frame corners:\n%s", strings.Join(ls, "\n"))
		}
		if strings.ContainsAny(box, "╭╮╰╯│─") {
			t.Errorf("old box characters:\n%s", box)
		}
	}
}

// Header drifts sit in row 0's free gaps: never on tab or username text.
func TestHeaderDriftsClearOfText(t *testing.T) {
	m, _ := snowModel(t, termenv.Ascii, 120, 40)
	ticks(m, 900)
	plain := strings.Split(ansi.Strip(strings.Join(m.View0(), "\n")), "\n")
	row0 := []rune(plain[0])
	found := false
	for k, h := range m.snow.piles {
		if k[1] != 0 {
			continue
		}
		found = true
		for x := k[0] - 1; x <= k[0]+1; x++ {
			if x >= 0 && x < len(row0) && row0[x] != ' ' {
				t.Errorf("header snow at %v touches %q at %d", k, row0[x], x)
			}
		}
		if h > 6 {
			t.Errorf("header snow %d high rises into the text", h)
		}
	}
	if !found {
		t.Log("no header drift formed (random); the rule still holds")
	}
	if r := []rune(plain[1]); r[0] != '▔' {
		t.Errorf("header rule %q, want ▔", string(r[:5]))
	}
}
