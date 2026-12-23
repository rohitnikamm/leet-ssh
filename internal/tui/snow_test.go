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
				if a[x] != ' ' || m.snow.inside[y][x] {
					t.Errorf("%s: snow over %q at %d,%d", screen, a[x], x, y)
				}
			}
		}
		if changed == 0 {
			t.Errorf("%s: no snow at all", screen)
		}
		for k := range m.snow.piles {
			if !m.snow.platformBelow(k[0], k[1]) {
				t.Errorf("%s: snow at %v is not on an edge", screen, k)
			}
		}
	}
}

func TestSnowSettlesAndSweeps(t *testing.T) {
	m, _ := snowModel(t, termenv.Ascii, 100, 30)
	ticks(m, 600)
	if len(m.snow.piles) == 0 {
		t.Fatal("nothing settled after a minute")
	}
	var at [2]int
	for k := range m.snow.piles {
		at = k
		break
	}
	puffs := 0
	m.Update(tea.MouseMsg{X: at[0], Y: at[1], Action: tea.MouseActionMotion})
	if _, still := m.snow.piles[at]; still {
		t.Error("the mouse did not sweep the snow")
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
	n := len(m.snow.piles)
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	ticks(m, 2)
	for k := range m.snow.piles {
		if !m.snow.platformBelow(k[0], k[1]) {
			t.Errorf("snow left hanging at %v after a resize", k)
		}
	}
	t.Logf("piles: %d before the resize, %d after", n, len(m.snow.piles))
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
