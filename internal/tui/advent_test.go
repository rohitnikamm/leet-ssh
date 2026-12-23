package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"
)

func adventModel(t *testing.T, at time.Time, anim string, p termenv.Profile, w, h int, accepted ...string) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	f.anim = anim
	f.snow, f.advent = "off", "auto"
	f.acceptedSince = "2026-12-01"
	f.accepted = map[string]bool{}
	for _, d := range accepted {
		f.accepted[d] = true
	}
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return at }, NoFetch: true, Seed: 1})
	m.SetProblems(fixtureProblems())
	prof := fixtureProfile(f)
	prof.Progress.Calendar = nil // only the accepted days light bulbs
	prof.Progress.Recent = nil
	m.SetProfile(prof)
	m.home.dialFrame = dialFrames
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m, f
}

func decDays(days ...int) []string {
	var out []string
	for _, d := range days {
		out = append(out, fmt.Sprintf("2026-12-%02d", d))
	}
	return out
}

var dec23 = time.Date(2026, 12, 23, 20, 15, 0, 0, time.Local)
var dec25 = time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)

func TestAdventLitDays(t *testing.T) {
	m, f := adventModel(t, dec23, "off", termenv.Ascii, 120, 40, decDays(1, 2, 23)...)
	f.acceptedSince = "2026-12-20"
	p := m.progress()
	p.Calendar = map[int64]int{
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC).Unix():  2, // before leet kept days: counts
		time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC).Unix(): 1, // after: only accepted days count
		time.Date(2025, 12, 9, 0, 0, 0, 0, time.UTC).Unix():  1, // last year
	}
	lit := m.adventLit()
	for d, want := range map[int]bool{1: true, 2: true, 5: true, 21: false, 23: true, 9: false, 25: false} {
		if lit[d] != want {
			t.Errorf("day %d lit=%v", d, lit[d])
		}
	}
}

// The tree's art at fixed frames, in 24-bit colour.
func TestTreeArt(t *testing.T) {
	lit := map[int]bool{}
	for d := 1; d <= 23; d++ {
		if d%7 != 0 {
			lit[d] = true
		}
	}
	bg := c3(30, 25, 21)
	scenes := map[string]*treeScene{
		"rest":       treeRest(lit, false, 1, bg),
		"rest_small": treeRest(lit, false, 0.74, bg),
		"christmas":  treeRest(map[int]bool{1: true, 25: true}, true, 1, bg),
	}
	for i := 0; i < dailyFrames; i++ {
		scenes[fmt.Sprint("daily", i)] = treeDaily(i, 23, lit, 1, bg)
	}
	for i := 0; i < xmasFrames; i++ {
		scenes[fmt.Sprint("xmas", i)] = treeChristmas(i, 1, bg)
	}
	for name, s := range scenes {
		t.Run(name, func(t *testing.T) {
			if len(s.spots) != 24 {
				t.Errorf("%d bulbs", len(s.spots))
			}
			lines := s.lines(termenv.TrueColor)
			for _, l := range lines {
				if w := ansi.StringWidth(l); w != s.w {
					t.Fatalf("line %d wide, want %d", w, s.w)
				}
			}
			golden.RequireEqual(t, []byte(strings.Join(lines, "\n")))
		})
	}
}

func TestAdventHome(t *testing.T) {
	for _, sz := range [][2]int{{180, 50}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _ := adventModel(t, dec23, "off", termenv.Ascii, sz[0], sz[1], decDays(1, 2, 3, 5, 8, 13, 21, 23)...)
			golden.RequireEqual(t, []byte(ansi.Strip(m.View())))
		})
	}
	// 120x40 has no room beside the activity: t opens it as a card.
	m, _ := adventModel(t, dec23, "off", termenv.Ascii, 120, 40, decDays(1, 23)...)
	if m.advent.inline {
		t.Fatal("inline at 120x40")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("t")})
	out := ansi.Strip(m.View())
	if !strings.Contains(out, "Advent tree") || !strings.Contains(out, "2 of 24 days lit") {
		t.Fatalf("no tree card:\n%s", out)
	}
	golden.RequireEqual(t, []byte(out))
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.advent.overlay {
		t.Error("esc did not close it")
	}
}

// The day's bulb lights up once, the first time the tree is seen with it.
func TestAdventDailyAnimationOnce(t *testing.T) {
	m, f := adventModel(t, dec23, "on", termenv.Ascii, 180, 50, decDays(1, 23)...)
	if m.advent.anim != animDaily || m.advent.day != 23 || f.treeShown != "2026-12-23" {
		t.Fatalf("anim %v day %d shown %q", m.advent.anim, m.advent.day, f.treeShown)
	}
	for i := 0; i < dailyFrames+1; i++ {
		m.Update(adventTickMsg{})
	}
	if m.advent.anim != animNone {
		t.Error("still animating")
	}
	// Twinkling keeps going while the tree shows, and stops when it doesn't.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	if _, cmd := m.Update(adventTickMsg{}); cmd != nil {
		t.Error("ticks with the tree off screen")
	}
	// Not again today.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	if m.advent.anim != animNone {
		t.Error("played again on coming back to Home")
	}
}

func TestChristmasDay(t *testing.T) {
	m, f := adventModel(t, dec25, "on", termenv.Ascii, 120, 40, decDays(1, 24, 25)...)
	if !m.advent.overlay || m.advent.anim != animXmas || f.treeShown != "2026-12-25" {
		t.Fatalf("overlay %v anim %v shown %q", m.advent.overlay, m.advent.anim, f.treeShown)
	}
	for i := 0; i <= xmasFrames; i++ {
		m.Update(adventTickMsg{})
	}
	if m.advent.anim != animNone || !strings.Contains(ansi.Strip(m.View()), "Merry Christmas") {
		t.Error("no resting Christmas tree")
	}
	// r plays it again.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if m.advent.anim != animXmas {
		t.Error("r did not replay")
	}
}

func TestAdventAnimationsOff(t *testing.T) {
	m, f := adventModel(t, dec25, "off", termenv.Ascii, 180, 50, decDays(25)...)
	if m.advent.anim != animNone || f.treeShown != "2026-12-25" {
		t.Errorf("anim %v shown %q", m.advent.anim, f.treeShown)
	}
	if _, cmd := m.Update(adventTickMsg{}); cmd != nil {
		t.Error("ticks with animations off")
	}
}

func TestAdventVerdictNote(t *testing.T) {
	m, _ := adventModel(t, dec23, "off", termenv.Ascii, 120, 40, decDays(1)...)
	m.advent.litToday = false
	if n := m.adventAccepted(); n != "✶ Day 23's bulb is lit on your tree" {
		t.Errorf("note %q", n)
	}
	if n := m.adventAccepted(); n != "" {
		t.Errorf("second note %q", n)
	}
	m, _ = adventModel(t, time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local), "off", termenv.Ascii, 120, 40)
	if m.adventOn() || m.adventAccepted() != "" {
		t.Error("tree in November")
	}
}
