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
		"christmas":  treePresentsHB(presentsHBBeats-1, map[int]bool{1: true, 25: true}, true, 1, bg),
	}
	for i := 0; i < dailyFrames; i++ {
		scenes[fmt.Sprint("daily", i)] = treeDaily(i, 23, lit, 1, bg)
	}
	for i := 0; i < presentsHBBeats; i++ {
		scenes[fmt.Sprint("presents", i)] = treePresentsHB(i, lit, false, 1, bg)
		scenes[fmt.Sprint("presents_small", i)] = treePresentsHB(i, lit, false, 0.74, bg)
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

// Christmas Day: the tree comes up over Home and the presents open, once.
func TestChristmasDay(t *testing.T) {
	m, f := adventModel(t, dec25, "on", termenv.Ascii, 120, 40, decDays(1, 24)...)
	if !m.advent.overlay || m.advent.anim != animPresents || f.presentsOpened != 2026 {
		t.Fatalf("overlay %v anim %v opened %d", m.advent.overlay, m.advent.anim, f.presentsOpened)
	}
	if f.treeShown != "" {
		t.Errorf("Christmas set the daily date %q", f.treeShown)
	}
	for i := 0; i < presentsHBBeats; i++ {
		m.Update(adventTickMsg{})
	}
	out := ansi.Strip(m.View())
	if m.advent.anim != animNone || !strings.Contains(out, "Merry Christmas!") || !strings.Contains(out, "presents are open") {
		t.Errorf("no open presents at rest:\n%s", out)
	}
	if !strings.Contains(out, "2 of 24 days lit") {
		t.Error("the count should be the days earned")
	}
	// r plays it again.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if m.advent.anim != animPresents || m.advent.frame != 0 {
		t.Error("r did not replay")
	}
	// Not again this Christmas, on Home or after a restart.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	if m.advent.anim != animNone || m.advent.overlay {
		t.Errorf("played again on coming back to Home: anim %v overlay %v", m.advent.anim, m.advent.overlay)
	}
	m2 := New(Options{Backend: f, Renderer: colourRenderer(termenv.Ascii), Now: func() time.Time { return dec25.Add(5 * time.Hour) }, NoFetch: true, Seed: 1})
	m2.SetProblems(fixtureProblems())
	m2.SetProfile(fixtureProfile(f))
	m2.Update(tea.WindowSizeMsg{Width: 180, Height: 50})
	if m2.advent.anim != animNone || !m2.presentsOpen() {
		t.Error("a new session opened them again")
	}
}

// Once a year: last year's opening does not count, and nothing opens
// before the 25th in local time.
func TestPresentsOncePerYear(t *testing.T) {
	eve := time.Date(2026, 12, 24, 23, 59, 59, 0, time.Local)
	m, f := adventModel(t, eve, "on", termenv.Ascii, 180, 50, decDays(1, 24)...)
	if m.advent.anim == animPresents || f.presentsOpened != 0 || m.presentsOpen() || m.christmas() {
		t.Fatalf("Christmas Eve: anim %v opened %d", m.advent.anim, f.presentsOpened)
	}
	midnight := time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local)
	m, f = adventModel(t, midnight, "on", termenv.Ascii, 180, 50, decDays(1, 24)...)
	if m.advent.anim != animPresents || f.presentsOpened != 2026 {
		t.Fatalf("midnight: anim %v opened %d", m.advent.anim, f.presentsOpened)
	}

	f2 := newFake(t, true)
	f2.anim, f2.snow, f2.advent = "on", "off", "auto"
	f2.presentsOpened = 2025
	m = New(Options{Backend: f2, Renderer: colourRenderer(termenv.Ascii), Now: func() time.Time { return dec25 }, NoFetch: true, Seed: 1})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f2))
	m.Update(tea.WindowSizeMsg{Width: 180, Height: 50})
	if m.advent.anim != animPresents || f2.presentsOpened != 2026 {
		t.Errorf("last year's opening stopped this year's: anim %v opened %d", m.advent.anim, f2.presentsOpened)
	}
}

// After Christmas the presents stay open while the tree is up (to January
// 6, for last December's tree), and are gone on the 7th.
func TestPresentsUntilJanuary6(t *testing.T) {
	jan6 := time.Date(2027, 1, 6, 23, 0, 0, 0, time.Local)
	m, f := adventModel(t, jan6, "on", termenv.Ascii, 180, 50, decDays(1, 24)...)
	f.presentsOpened = 2026
	m.advent.anim = animNone
	if !m.christmas() || !m.presentsOpen() || m.adventYear() != 2026 {
		t.Fatal("presents not open on January 6")
	}
	if !strings.Contains(ansi.Strip(m.View()), "presents are open") {
		t.Error("no Christmas text on January 6")
	}
	jan7 := time.Date(2027, 1, 7, 0, 0, 0, 0, time.Local)
	m, f = adventModel(t, jan7, "on", termenv.Ascii, 180, 50, decDays(1, 24)...)
	if m.adventOn() || m.christmas() || f.presentsOpened != 0 || strings.Contains(m.View(), "Advent tree") {
		t.Error("the tree is still up on January 7")
	}
	// Opened in the days after Christmas, the first time leet is seen then.
	dec28 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)
	m, f = adventModel(t, dec28, "on", termenv.Ascii, 180, 50, decDays(3)...)
	if m.advent.anim != animPresents || f.presentsOpened != 2026 {
		t.Errorf("first look on the 28th: anim %v opened %d", m.advent.anim, f.presentsOpened)
	}
}

// Animations off: the presents are open from the first frame.
func TestAdventAnimationsOff(t *testing.T) {
	m, f := adventModel(t, dec25, "off", termenv.TrueColor, 180, 50, decDays(1, 25)...)
	if m.advent.anim != animNone || f.presentsOpened != 2026 {
		t.Errorf("anim %v opened %d", m.advent.anim, f.presentsOpened)
	}
	if _, cmd := m.Update(adventTickMsg{}); cmd != nil {
		t.Error("ticks with animations off")
	}
	want := treePresentsHB(presentsHBBeats-1, m.adventLit(), true, 1, m.treeBg()).lines(termenv.TrueColor)
	got := m.treeLines(1)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Error("the tree is not the open one")
	}
	if cmd := m.replayTree(); cmd != nil || m.advent.anim != animNone {
		t.Error("r replays with animations off")
	}
	// Open before leet has saved it, too.
	f.presentsOpened = 0
	if !m.presentsOpen() {
		t.Error("not open with animations off")
	}
}

// The half-block opening: four beats, the last the open tree that stays,
// each different; no kitty cells.
func TestPresentsHalfBlocks(t *testing.T) {
	m, _ := adventModel(t, dec25, "on", termenv.TrueColor, 180, 50, decDays(1, 2, 24)...)
	if m.presentsBeats() != presentsHBBeats {
		t.Fatalf("%d beats", m.presentsBeats())
	}
	var seen []string
	for m.advent.anim == animPresents {
		v := m.View()
		if strings.Contains(v, "\U0010EEEE") {
			t.Fatal("kitty cells in Terminal.app")
		}
		seen = append(seen, strings.Join(m.treeLines(1), "\n"))
		if d := m.presentsBeatMs(m.advent.frame); d <= 0 || d > 500 {
			t.Errorf("beat %d lasts %dms", m.advent.frame, d)
		}
		m.Update(adventTickMsg{})
	}
	seen = append(seen, strings.Join(m.treeLines(1), "\n"))
	if len(seen) != presentsHBBeats {
		t.Fatalf("%d beats shown", len(seen))
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] == seen[i-1] {
			t.Errorf("beat %d looks like beat %d", i, i-1)
		}
	}
	if seen[len(seen)-1] != strings.Join(treePresentsHB(presentsHBBeats-1, m.adventLit(), true, 1, m.treeBg()).lines(termenv.TrueColor), "\n") {
		t.Error("the end is not the open tree")
	}
}

// The text beside the tree wraps to its column and is never cut off; a
// window too narrow for both puts it under the tree.
func TestAdventTextWraps(t *testing.T) {
	for _, at := range []time.Time{dec23, dec25} {
		m, _ := adventModel(t, at, "off", termenv.Ascii, 180, 50, decDays(1, 23)...)
		for w := 10; w <= 30; w++ {
			for _, l := range m.adventInfo(w) {
				if lw := ansi.StringWidth(l); lw > w {
					t.Errorf("%s at %d: %q is %d wide", at.Format("Jan 2"), w, ansi.Strip(l), lw)
				}
			}
		}
		for _, w := range []int{120, 75, 60, 50, 44, 36} {
			m.Update(tea.WindowSizeMsg{Width: w, Height: 50})
			m.advent.overlay = true
			card := m.treeCard(m.bodyHeight())
			flat := ""
			for _, l := range strings.Split(card, "\n") {
				if lw := ansi.StringWidth(l); lw > w {
					t.Errorf("%s at %d columns: card line %d wide", at.Format("Jan 2"), w, lw)
				}
				flat += " " + strings.Map(func(r rune) rune {
					if strings.ContainsRune("▀▄█▏▕", r) {
						return ' '
					}
					return r
				}, ansi.Strip(l))
			}
			flat = strings.Join(strings.Fields(flat), " ")
			want := "Christmas Day lights the star."
			if at == dec25 {
				want = "★ Merry Christmas! Your presents are open"
			}
			if !strings.Contains(flat, want) {
				t.Errorf("%s at %d columns: %q not whole in\n%s", at.Format("Jan 2"), w, want, ansi.Strip(card))
			}
		}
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
