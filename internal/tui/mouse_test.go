package tui

import (
	"bytes"
	"fmt"
	"io"
	"os"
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
	clickAt(m, x, y)
}

// clickAt presses and releases the left button at (x, y), drawing a frame
// after each as the program does.
func clickAt(m *Model, x, y int) {
	feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.View()
	feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m.View()
}

func wheel(m *Model, x, y, dir int) {
	b := tea.MouseButtonWheelDown
	if dir < 0 {
		b = tea.MouseButtonWheelUp
	}
	m.View()
	feed(m, tea.MouseMsg{X: x, Y: y, Button: b, Action: tea.MouseActionPress})
	m.View()
}

// mouseModel is sideModel with mouse = "on" and a wheel clock that lets
// every event through.
func mouseModel(t *testing.T, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	m, f := sideModel(t, termenv.Ascii, images.Blocks, w, h)
	f.mouse = true
	m.mouse = true
	m.syncMouse()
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
	clickAt(m, ansi.StringWidth(line[:i])+1, y2)
	if m.mouse || m.mouseOn || f.saves[len(f.saves)-1] != "mouse=off" {
		t.Fatalf("clicked off: %v %v %v", m.mouse, m.mouseOn, f.saves)
	}
	line = strings.Split(ansi.Strip(m.View()), "\n")[y]
	i = strings.Index(line, " frosted ")
	m.View()
	clickAt(m, ansi.StringWidth(line[:i])+2, y)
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
	clickAt(m, x, y)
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

// pressAt and releaseAt are half a click, each followed by a frame.
func pressAt(m *Model, x, y int) {
	feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.View()
}

func releaseAt(m *Model, x, y int) {
	feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m.View()
}

// Whatever is drawn on top takes the click: the list panel, the input
// card, the language picker, help and Settings hide the tabs beneath them.
func TestClicksUnderOverlays(t *testing.T) {
	for _, c := range []struct{ name, keys string }{
		{"list panel", "L"}, {"input card", "i"}, {"languages", "l"}, {"help", "?"}, {"settings", ","},
	} {
		m, f := mouseModel(t, 120, 40)
		x, y := cell(t, m.View(), "Solutions")
		hx, hy := cell(t, m.View(), "›   ⤨")
		before := m.playlistIndex(m.prob.slug)
		press(m, c.keys)
		m.View()
		clickAt(m, x, y)
		clickAt(m, hx, hy)
		if m.prob.side.tab != tabDesc || f.ncCalls != 0 {
			t.Errorf("%s: a click reached the tabs under it", c.name)
		}
		if c.name != "settings" && m.playlistIndex(m.prob.slug) != before {
			t.Errorf("%s: a click reached the header's buttons", c.name)
		}
		// The wheel over a card scrolls nothing under it and doesn't close it.
		off := m.prob.vp.YOffset
		wheel(m, x, y+5, 1)
		if m.prob.vp.YOffset != off {
			t.Errorf("%s: the wheel scrolled the hidden pane", c.name)
		}
		if c.name == "help" && !m.showHelp {
			t.Error("the wheel closed help")
		}
	}
}

// The result card over the statement covers it too.
func TestClicksUnderTheResult(t *testing.T) {
	m, f := mouseModel(t, 120, 40)
	os.WriteFile(f.SolutionPath("3sum", "python3"), []byte("class Solution:\n    def threeSum(self, nums): return []\n"), 0o644)
	x, y := cell(t, m.View(), "Hints")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")}) // the card shows while it runs
	if m.prob.modal != modalVerdict {
		t.Fatalf("no result card (modal %d)", m.prob.modal)
	}
	m.View()
	clickAt(m, x, y)
	if m.prob.side.tab != tabDesc {
		t.Fatal("a click went through the result card")
	}
}

// A press on one tab and a release on another (a drag) runs neither;
// a release with no press runs nothing; a click on blank space does nothing.
func TestClickSemantics(t *testing.T) {
	m, f := mouseModel(t, 120, 40)
	hx, hy := cell(t, m.View(), "Hints")
	sx, sy := cell(t, m.View(), "Solutions")
	pressAt(m, hx, hy)
	releaseAt(m, sx, sy)
	if m.prob.side.tab != tabDesc {
		t.Fatal("a drag from Hints to Solutions ran something")
	}
	releaseAt(m, hx, hy)
	if m.prob.side.tab != tabDesc {
		t.Fatal("a release with no press ran something")
	}
	pressAt(m, hx, hy)
	if m.prob.side.tab != tabDesc {
		t.Fatal("a press alone ran it: clicks run on release")
	}
	releaseAt(m, hx+1, hy) // inside the same tab
	if m.prob.side.tab != tabHints {
		t.Fatal("press and release on Hints")
	}
	// Blank space: the pane's empty rows, the footer's gap.
	before := ansi.Strip(m.View())
	clickAt(m, 60, 30)
	clickAt(m, m.w-2, m.h-1)
	if m.prob.side.tab != tabHints || ansi.Strip(m.View()) != before {
		t.Fatal("a click on nothing changed something")
	}
	// A double click on the video plays it once.
	press(m, "S")
	vx, vy := cell(t, m.View(), "watch NeetCode's explanation")
	at := now
	m.wheelClock = func() time.Time { at = at.Add(100 * time.Millisecond); return at }
	clickAt(m, vx, vy)
	clickAt(m, vx, vy)
	if len(f.videos) != 1 {
		t.Fatalf("a double click played %d times", len(f.videos))
	}
	at = at.Add(time.Second)
	clickAt(m, vx, vy)
	if len(f.videos) != 2 {
		t.Fatal("a later click plays it again")
	}
}

// A double click on the tree turns the snow off once, not off and on.
func TestDoubleClickTree(t *testing.T) {
	m, f := snowModel(t, termenv.TrueColor, 120, 40)
	f.mouse, m.mouse = true, true
	at := now
	m.wheelClock = func() time.Time { at = at.Add(80 * time.Millisecond); return at }
	m.View()
	clickAt(m, 117, 0)
	clickAt(m, 117, 0)
	if m.snow.on {
		t.Fatal("a double click toggled the snow back on")
	}
}

// Regions are the latest frame's: after a resize, a scroll or a tab
// switch, a click at an old place does nothing until the screen is drawn.
func TestNoStaleRegions(t *testing.T) {
	m, _ := mouseModel(t, 120, 40)
	sx, sy := cell(t, m.View(), "Solutions")
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 24})
	feed(m, tea.MouseMsg{X: sx, Y: sy, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	feed(m, tea.MouseMsg{X: sx, Y: sy, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.prob.side.tab != tabDesc {
		t.Fatal("a click used the 120-column layout after the resize")
	}
	// Drawn at 70 columns, Solutions is somewhere else and works there.
	click(t, m, "Solutions")
	if m.prob.side.tab != tabSols {
		t.Fatal("Solutions at 70 columns")
	}
	// The write-up card, then a scroll moves it: the old row is stale.
	wx, wy := cell(t, m.View(), "Hash Set Length")
	feed(m, tea.MouseMsg{X: 10, Y: wy, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	feed(m, tea.MouseMsg{X: wx, Y: wy, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	feed(m, tea.MouseMsg{X: wx, Y: wy, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.prob.side.reading {
		t.Fatal("a click after the scroll used the frame before it")
	}
	// A key switching tabs drops the regions too.
	m.View()
	hx, hy := cell(t, m.View(), "Hints")
	press(m, "H")
	press(m, "H")
	m.prob.side.tab = tabSols
	feed(m, tea.MouseMsg{X: hx, Y: hy, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	feed(m, tea.MouseMsg{X: hx, Y: hy, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.prob.side.tab != tabSols {
		t.Fatal("a click after keys used an old frame")
	}

	// A list's rows go with its tab: All's row does nothing once the key
	// for another tab is pressed, and that tab's own regions are there
	// once it is drawn.
	m, _ = listModel(t, 120, 40)
	press(m, "7")
	p := shown(m.all.plist, 2)
	x, y := cell(t, m.View(), p.Title)
	for _, tab := range []string{"3", "1", "2", "6"} {
		press(m, tab)
		feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		feed(m, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
		if m.prob != nil {
			t.Fatalf("after %s, a click used the All tab's rows: %s", tab, m.prob.slug)
		}
		m.View()
		clickAt(m, x, y)
		if m.prob != nil && m.prob.slug == p.Slug {
			t.Fatalf("drawn after %s, the All tab's row is still there", tab)
		}
		if m.prob != nil {
			press(m, "q")
		}
		press(m, "7")
		m.View()
	}
	// A resize drops them too.
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	feed(m, tea.MouseMsg{X: x, Y: y + 6, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	feed(m, tea.MouseMsg{X: x, Y: y + 6, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.prob != nil {
		t.Fatal("a click after a resize used the old rows")
	}
}

// A window wider than 223 columns (SGR's reach, X10's limit) and both
// image modes: clicks land on the right cells.
func TestClicksWideAndBothTerminals(t *testing.T) {
	for _, proto := range []images.Protocol{images.Blocks, images.Kitty} {
		m, f := sideModel(t, termenv.TrueColor, proto, 260, 60)
		m.mouse = true
		m.syncMouse()
		press(m, "S")
		click(t, m, "watch NeetCode's explanation")
		if len(f.videos) != 1 {
			t.Fatalf("%v: the video card at 260 columns", proto)
		}
		x, _ := cell(t, m.View(), "H S D ctrl+")
		if x < 224 {
			t.Fatalf("the tab keys are at %d, not past 223", x)
		}
		click(t, m, "Description")
		if m.prob.side.tab != tabDesc {
			t.Fatalf("%v: Description", proto)
		}
	}
}

// What goes to the terminal: SGR mouse with clicks only for mouse = on,
// every motion only while sweeping snow, nothing while the split editor
// is shown, back when it's hidden, and off when leet quits.
func TestMouseModesSent(t *testing.T) {
	f := splitFake(t)
	f.mouse = true
	m := newTestModel(f)
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(120, 40))
	pause := func() { time.Sleep(400 * time.Millisecond) }
	pause()
	send(tm, open3sum)
	pause()
	send(tm, "e")
	pause()
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlBackslash})
	send(tm, "q")
	pause()
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(tm.FinalOutput(t, teatest.WithFinalTimeout(5*time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if m.prob != nil {
			m.prob.closeEditor(true)
		}
	})
	on, off := []byte("\x1b[?1002h"), []byte("\x1b[?1002l")
	first := bytes.Index(out, on)
	if first < 0 || !bytes.Contains(out, []byte("\x1b[?1006h")) {
		t.Fatal("mouse = on didn't ask for SGR clicks")
	}
	if bytes.Contains(out, []byte("\x1b[?1003h")) {
		t.Error("every motion asked for without snow sweep")
	}
	rel := bytes.Index(out[first:], off)
	if rel < 0 {
		t.Fatal("the split editor didn't give the mouse back")
	}
	again := bytes.Index(out[first+rel:], on)
	if again < 0 {
		t.Fatal("the mouse wasn't taken back when the editor was hidden")
	}
	if last := bytes.LastIndex(out, off); last < first+rel+again {
		t.Fatal("quitting left the mouse on")
	}
	if !m.mouseOn || m.prob == nil || m.prob.splitShown() {
		t.Error("the editor should be hidden and the mouse leet's")
	}
}

// The full-screen editor (E) hands the terminal back without the mouse;
// leet asks for it again when it returns.
func TestMouseAfterFullScreenEditor(t *testing.T) {
	m, _ := mouseModel(t, 120, 40)
	if !m.mouseOn {
		t.Fatal("mouse not on")
	}
	_, cmd := m.Update(editorDoneMsg{})
	if !m.mouseOn {
		t.Fatal("not taken back after the editor")
	}
	found := false
	for _, msg := range collect(cmd) {
		if strings.Contains(strings.ToLower(fmt.Sprintf("%T", msg)), "enablemouse") {
			found = true
		}
	}
	if !found {
		t.Error("no enable-mouse command after the editor")
	}
}

// With snow sweep on, a click on a control runs it and throws no snow;
// moving still sweeps.
func TestClickWhileSweeping(t *testing.T) {
	m, f := snowModel(t, termenv.TrueColor, 120, 40)
	f.sweep, m.sweep = true, true
	m.syncMouse()
	if !m.mouseAll {
		t.Fatal("sweeping wants every motion")
	}
	m.View()
	pressAt(m, 117, 0)
	releaseAt(m, 117, 0)
	if m.snow.on || len(m.snow.moves) != 0 {
		t.Fatalf("the tree click: snow %v, moves %d", m.snow.on, len(m.snow.moves))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("*")}) // snow back on
	m.View()
	feed(m, tea.MouseMsg{X: 40, Y: 10, Action: tea.MouseActionMotion})
	if len(m.snow.moves) != 1 {
		t.Fatal("hovering no longer sweeps")
	}
}
