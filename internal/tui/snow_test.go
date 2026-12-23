package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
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
				if a[x] == b[x] {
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
	m, _ := snowModel(t, termenv.Ascii, 100, 30)
	m.Init()
	if !m.mouseOn {
		t.Fatal("no mouse reporting while it snows")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("*")})
	if m.mouseOn {
		t.Error("mouse reporting left on with the snow off")
	}
	f := newFake(t, true) // out of season: no mouse at all
	m = New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true})
	m.Init()
	if m.mouseOn || m.snow.on {
		t.Error("snow or mouse with snow = off")
	}
}
