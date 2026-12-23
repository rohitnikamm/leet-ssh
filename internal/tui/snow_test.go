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
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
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
		for _, d := range m.snow.drifts {
			if !m.snow.fits(d) {
				t.Errorf("%s: drift %+v is not on an edge", screen, *d)
			}
		}
	}
}

func TestSnowSettlesAndSweeps(t *testing.T) {
	m, _ := snowModel(t, termenv.Ascii, 100, 30)
	ticks(m, 600)
	if len(m.snow.drifts) == 0 {
		t.Fatal("nothing settled after a minute")
	}
	at := *m.snow.drifts[0]
	puffs := 0
	m.Update(tea.MouseMsg{X: at.x0 + at.l/2, Y: at.y, Action: tea.MouseActionMotion})
	for _, d := range m.snow.drifts {
		if *d == at {
			t.Error("the mouse did not sweep the snow")
		}
	}
	for _, f := range m.snow.flakes {
		if f.puff > 0 {
			puffs++
		}
	}
	if puffs == 0 {
		t.Error("no puff")
	}
	// A resize moves the boxes: snow that is no longer on an edge falls.
	n := len(m.snow.drifts)
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	ticks(m, 2)
	for _, d := range m.snow.drifts {
		if !m.snow.fits(d) {
			t.Errorf("snow left hanging at %+v after a resize", *d)
		}
	}
	t.Logf("drifts: %d before the resize, %d after", n, len(m.snow.drifts))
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
	send(tm, "2")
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
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("5")}) // the All list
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
	m.Update(tea.MouseMsg{X: 117, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.snow.on {
		t.Error("a click on the tree should stop the snow")
	}
	// Without colour: ▲• / △.
	a, _ := snowModel(t, termenv.Ascii, 100, 30)
	if r := strings.Split(a.View(), "\n")[0]; !strings.Contains(r, "▲•") {
		t.Errorf("no plain tree: %q", r)
	}
}

// One drift on a box's top edge, drawn: tips are ▁, columns rise and fall
// by at most two eighths, no cell is ▀, and it rests on the edge row.
func TestDriftOnBox(t *testing.T) {
	st := NewStyles(colourRenderer(termenv.TrueColor), themes[0])
	box := strings.Split(titledBox(st, "Solved", []string{"a", "b"}, 40, 4), "\n")
	lines := append([]string{"", "", ""}, box...)
	lines = append(lines, "", "")
	s := newSnow(1)
	s.scan(lines, 60, len(lines))
	y := 3 // the box's top edge
	if !s.ground(20, y) || s.ground(20, y+1) {
		t.Fatal("the top edge should be ground and the inside not")
	}
	for i := 0; i < 400; i++ {
		s.settle(20+i%3, y)
	}
	if len(s.drifts) != 1 {
		t.Fatalf("%d drifts, want 1", len(s.drifts))
	}
	d := s.drifts[0]
	hs := d.heights()
	t.Logf("drift x0=%d l=%d peak=%.1f heights %v", d.x0, d.l, d.peak, hs)
	if d.peak < 12 {
		t.Errorf("peak %.1f: the drift should grow tall", d.peak)
	}
	prev := 0
	for i, h := range append(hs, 0) {
		if abs(h-prev) > 2 {
			t.Errorf("column %d steps %d -> %d", i, prev, h)
		}
		prev = h
	}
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
	first, last := cells[[2]int{d.x0, y}], cells[[2]int{d.x0 + d.l - 1, y}]
	if hs[0] > 0 && first != "▁" || hs[len(hs)-1] > 0 && last != "▁" {
		t.Errorf("tips %q %q, want ▁", first, last)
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
	for _, d := range m.snow.drifts {
		if d.y != 0 {
			continue
		}
		found = true
		for x := d.x0 - 1; x <= d.x0+d.l; x++ {
			if x >= 0 && x < len(row0) && row0[x] != ' ' {
				t.Errorf("header drift %+v touches %q at %d", *d, row0[x], x)
			}
		}
		if d.peak > 6 {
			t.Errorf("header drift peak %.1f rises into the text", d.peak)
		}
	}
	if !found {
		t.Log("no header drift formed (random); the rule still holds")
	}
	if r := []rune(plain[1]); r[0] != '▔' {
		t.Errorf("header rule %q, want ▔", string(r[:5]))
	}
}
