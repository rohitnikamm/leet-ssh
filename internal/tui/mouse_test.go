package tui

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/images"
)

// cell finds text on the screen: the column and row of its first cell.
func cell(t *testing.T, view, text string) (int, int) {
	t.Helper()
	for y, l := range strings.Split(ansi.Strip(view), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return ansi.StringWidth(l[:i]), y
		}
	}
	t.Fatalf("%q is not on the screen:\n%s", text, ansi.Strip(view))
	return 0, 0
}

// click clicks text's first cell, as the screen shows now.
func click(t *testing.T, m *Model, text string) {
	t.Helper()
	x, y := cell(t, m.View(), text)
	feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
}

func wheel(m *Model, x, y, dir int) {
	b := tea.MouseButtonWheelDown
	if dir < 0 {
		b = tea.MouseButtonWheelUp
	}
	feed(m, tea.MouseMsg{X: x, Y: y, Button: b, Action: tea.MouseActionPress})
}

// mouseModel is sideModel with mouse = "on" and a wheel clock that lets
// every event through.
func mouseModel(t *testing.T, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	m, f := sideModel(t, termenv.Ascii, images.Blocks, w, h)
	f.mouse = true
	m.mouse = true
	at := now
	m.wheelClock = func() time.Time { at = at.Add(time.Second); return at }
	return m, f
}

// The mouse is the terminal's unless mouse = "on": no mouse mode goes out.
func TestMouseOffByDefault(t *testing.T) {
	f := newFake(t, true)
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true})
	m.Init()
	if m.mouse || m.mouseOn || f.Settings()["mouse"] != "off" {
		t.Fatal("the mouse is taken by default")
	}
	m.SetProblems(fixtureProblems())
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(100, 30))
	time.Sleep(200 * time.Millisecond)
	send(tm, "3")
	time.Sleep(150 * time.Millisecond)
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(tm.FinalOutput(t, teatest.WithFinalTimeout(5*time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"1000", "1002", "1003", "1006"} {
		if bytes.Contains(out, []byte("\x1b[?"+mode+"h")) {
			t.Errorf("mouse mode %s turned on with mouse = off", mode)
		}
	}
}

// mouse = "on" asks for clicks only (no motion stream), and the Settings
// row turns it on and off live.
func TestMouseSetting(t *testing.T) {
	f := newFake(t, true)
	f.mouse = true
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true})
	m.Init()
	if !m.mouseOn || m.mouseAll {
		t.Fatalf("mouse = on: on %v, all motion %v", m.mouseOn, m.mouseAll)
	}
	m, f = settingsModel(t, termenv.Ascii, 120, 36)
	press(m, ",")
	click(t, m, "Mouse")
	if settingRows[m.settings.cursor].key != "mouse" {
		t.Fatal("a click on a row picks it")
	}
	if m.mouseOn {
		t.Fatal("picking the row changed nothing yet")
	}
	press(m, "l")
	if !m.mouse || !m.mouseOn || f.saves[len(f.saves)-1] != "mouse=on" {
		t.Fatalf("mouse on: %v %v %v", m.mouse, m.mouseOn, f.saves)
	}
	// Now a click on a choice picks it.
	_, y := cell(t, m.View(), "List panel")
	_, y2 := cell(t, m.View(), "Mouse")
	view := ansi.Strip(m.View())
	line := strings.Split(view, "\n")[y2]
	i := strings.Index(line, " off ")
	feed(m, tea.MouseMsg{X: ansi.StringWidth(line[:i]) + 1, Y: y2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.mouse || m.mouseOn || f.saves[len(f.saves)-1] != "mouse=off" {
		t.Fatalf("clicked off: %v %v %v", m.mouse, m.mouseOn, f.saves)
	}
	line = strings.Split(ansi.Strip(m.View()), "\n")[y]
	i = strings.Index(line, " frosted ")
	feed(m, tea.MouseMsg{X: ansi.StringWidth(line[:i]) + 2, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if !m.frosted {
		t.Error("a click on frosted picks it")
	}
}

// The tabs, at a few sizes and after a resize.
func TestClickTabs(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		m, _ := mouseModel(t, sz.w, sz.h)
		click(t, m, "Hints")
		if m.prob.side.tab != tabHints {
			t.Fatalf("%dx%d: Hints", sz.w, sz.h)
		}
		click(t, m, "Solutions")
		if m.prob.side.tab != tabSols {
			t.Fatalf("%dx%d: Solutions", sz.w, sz.h)
		}
		m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		click(t, m, "Description")
		if m.prob.side.tab != tabDesc {
			t.Fatalf("%dx%d then 100x30: Description", sz.w, sz.h)
		}
	}
}

// The next hidden hint, the solution cards, the video and the approaches.
func TestClickInsideTabs(t *testing.T) {
	m, f := mouseModel(t, 120, 40)
	press(m, "H")
	click(t, m, "space shows it")
	click(t, m, "space shows it")
	if m.prob.side.shown != 2 {
		t.Fatalf("shown %d", m.prob.side.shown)
	}
	click(t, m, "◌ Hint 3")
	if m.prob.side.shown != 2 {
		t.Fatal("only the next hint opens")
	}
	press(m, "S")
	click(t, m, "watch NeetCode's explanation")
	if len(f.videos) != 1 || m.prob.side.cur != 1 {
		t.Fatalf("the video card plays it: %v", f.videos)
	}
	click(t, m, "Hash Set Length")
	if !m.prob.side.reading {
		t.Fatal("the write-up card opens it")
	}
	click(t, m, "1 Brute Force")
	if m.prob.side.approach != 0 {
		t.Fatalf("approach %d", m.prob.side.approach)
	}
	click(t, m, "›  ← →")
	if m.prob.side.approach != 1 {
		t.Fatalf("› is the next approach: %d", m.prob.side.approach)
	}
	// Narrow: the picker shows one approach between ‹ and ›.
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	click(t, m, "‹  2")
	if m.prob.side.approach != 0 {
		t.Fatalf("‹ at 60 columns: %d", m.prob.side.approach)
	}
}

// The wheel scrolls the pane under the pointer, not the list's selection.
func TestWheelScrollsThePane(t *testing.T) {
	m, _ := mouseModel(t, 80, 24)
	_, y := cell(t, m.View(), "Given an integer")
	wheel(m, 10, y, 1)
	wheel(m, 10, y, 1)
	if m.prob.vp.YOffset != 2 {
		t.Fatalf("offset %d", m.prob.vp.YOffset)
	}
	wheel(m, 10, y, -1)
	if m.prob.vp.YOffset != 1 {
		t.Fatalf("offset %d", m.prob.vp.YOffset)
	}
	press(m, "S")
	cur := m.prob.side.cur
	wheel(m, 10, y, 1)
	if m.prob.side.cur != cur || m.prob.vp.YOffset != 1 {
		t.Fatalf("the wheel moved the selection (%d) or not the pane (%d)", m.prob.side.cur, m.prob.vp.YOffset)
	}
}

// Overlays cover the page's regions: a click under the list panel does
// nothing to the tabs beneath it.
func TestCoveredRegions(t *testing.T) {
	m, _ := mouseModel(t, 120, 40)
	x, y := cell(t, m.View(), "Solutions")
	press(m, "?")
	m.View()
	feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.prob.side.tab != tabDesc {
		t.Fatal("a click went through the help to the tabs")
	}
}

// The header's tree and playlist buttons go through the same regions.
func TestClickHeader(t *testing.T) {
	m, _ := mouseModel(t, 120, 40)
	before := m.playlistIndex(m.prob.slug)
	click(t, m, "›   ⤨")
	if after := m.playlistIndex(m.prob.slug); after != before+1 {
		t.Fatalf("› went from %d to %d", before, after)
	}
}

// With the mouse on, the keys still do everything the clicks do.
func TestKeysWithMouseOn(t *testing.T) {
	m, f := mouseModel(t, 120, 40)
	press(m, "H ")
	if m.prob.side.shown != 1 {
		t.Fatal("space")
	}
	press(m, "Sj\r")
	press(m, "k\r")
	pressKey(m, tea.KeyRight)
	if len(f.videos) != 1 || !m.prob.side.reading || m.prob.side.approach != 0 {
		t.Fatalf("enter/w/→ %v %v %d", f.videos, m.prob.side.reading, m.prob.side.approach)
	}
}
