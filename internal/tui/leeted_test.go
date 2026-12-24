package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/editor"
	"github.com/rohitnikamm/leet/internal/editor/editortest"
)

func leetFake(t *testing.T) *fakeBackend {
	t.Helper()
	f := newFake(t, true)
	f.editor = app.LeetEditor
	return f
}

// openLeet opens 3sum in leet's editor (e) and returns it.
func openLeet(t *testing.T, f *fakeBackend, w, h int) (*Model, *editor.Editor) {
	t.Helper()
	m := newTestModel(f)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.Update(openProblemMsg{slug: "3sum"})
	for _, msg := range collect(m.prob.load(false)) {
		m.Update(msg)
	}
	m.View()
	press(m, "e")
	if m.prob.split == nil || m.prob.split.ed == nil {
		t.Fatal("e did not open leet's editor")
	}
	m.View()
	return m, m.prob.split.ed
}

func typeIn(m *Model, s string) {
	for _, r := range s {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func leader(m *Model, k string) {
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlBackslash})
	if k == "tab" {
		feed(m, tea.KeyMsg{Type: tea.KeyTab})
		return
	}
	press(m, k)
}

func edFrame(t *testing.T, out string, w, h int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Errorf("%d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("line %d is %d wide (window %d)", i, lw, w)
		}
	}
}

// The cursor's cell is on screen: its line number shows in the gutter.
func cursorShown(t *testing.T, m *Model, ed *editor.Editor) {
	t.Helper()
	out := ansi.Strip(m.View())
	c := ed.Cursor()
	if !strings.Contains(out, fmt.Sprintf("Ln %d, Col", c.Line+1)) {
		t.Errorf("the bar does not say where the cursor is (line %d)", c.Line+1)
	}
}

func TestLeetEditorGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}, {60, 20}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m, ed := openLeet(t, leetFake(t), sz.w, sz.h)
			out := ansi.Strip(m.View())
			edFrame(t, out, sz.w, sz.h)
			if !strings.Contains(out, "ctrl+s save") {
				t.Errorf("no key hints:\n%s", out)
			}
			if !strings.Contains(out, "class Solution") {
				t.Errorf("the file is not shown:\n%s", out)
			}
			cursorShown(t, m, ed)
			golden.RequireEqual(t, []byte(out))
		})
	}
}

// Typing goes to the editor, and ctrl+\ r saves before it runs.
func TestLeetEditorSavesBeforeRun(t *testing.T) {
	f := leetFake(t)
	d := drive(t, newTestModel(f), 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("ctrl+s save")
	d.keys("q# mine") // q is typed, not "back"
	d.wait("q# mine")
	d.leader("r")
	d.wait("Wrong Answer")
	path := f.SolutionPath("3sum", "python3")
	if b, _ := os.ReadFile(path); !strings.HasPrefix(string(b), "q# mine") {
		t.Errorf("not saved before the run: %q", b)
	}
	d.keys("x")
	d.leader("s")
	d.wait("How hard was it")
	if b, _ := os.ReadFile(path); !strings.HasPrefix(string(b), "q# minex") {
		t.Errorf("not saved before the submit: %q", b)
	}
	d.done()
}

// From the statement, r saves leet's editor first too.
func TestLeetEditorSavesFromStatement(t *testing.T) {
	f := leetFake(t)
	m, _ := openLeet(t, f, 120, 40)
	typeIn(m, "z")
	leader(m, "tab")
	if m.prob.split.focus != focusStatement {
		t.Fatal("ctrl+\\ tab did not go to the statement")
	}
	m.prob.saveThen(0)
	if b, _ := os.ReadFile(f.SolutionPath("3sum", "python3")); !strings.HasPrefix(string(b), "z") {
		t.Errorf("%q", b)
	}
}

// ctrl+\ q hides and saves; closing the problem, quitting and a dropped
// session save too.
func TestLeetEditorSavesOnHideQuitAndDrop(t *testing.T) {
	f := leetFake(t)
	path := f.SolutionPath("3sum", "python3")
	m, ed := openLeet(t, f, 120, 40)
	typeIn(m, "a")
	leader(m, "q")
	if m.prob.splitShown() {
		t.Fatal("not hidden")
	}
	if b, _ := os.ReadFile(path); !strings.HasPrefix(string(b), "a") {
		t.Errorf("hide: %q", b)
	}
	press(m, "e")
	if m.prob.split.ed != ed {
		t.Error("e should bring back the same editor")
	}
	typeIn(m, "b")
	m.closeProblem()
	if b, _ := os.ReadFile(path); !strings.HasPrefix(string(b), "ab") {
		t.Errorf("close: %q", b)
	}

	// ctrl+c in the editor copies; leet quits once the editor is hidden.
	m2, _ := openLeet(t, f, 120, 40)
	typeIn(m2, "c")
	_, cmd := m2.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if isQuit(cmd) {
		t.Fatal("ctrl+c in the editor quit leet")
	}
	leader(m2, "q")
	_, cmd = m2.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !isQuit(cmd) {
		t.Fatal("ctrl+c did not quit")
	}
	if b, _ := os.ReadFile(path); !strings.HasPrefix(string(b), "cab") {
		t.Errorf("quit: %q", b)
	}

	// The SSH session drops with changes in the editor.
	ctx, cancel := context.WithCancel(context.Background())
	m3 := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Context: ctx})
	m3.SetProblems(fixtureProblems())
	m3.SetProfile(fixtureProfile(f))
	m3.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m3.Update(openProblemMsg{slug: "3sum"})
	for _, msg := range collect(m3.prob.load(false)) {
		m3.Update(msg)
	}
	press(m3, "e")
	typeIn(m3, "d")
	cancel()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, _ := os.ReadFile(path); strings.HasPrefix(string(b), "dcab") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b, _ := os.ReadFile(path)
	t.Errorf("a dropped session did not save: %q", b)
}

func isQuit(cmd tea.Cmd) bool {
	for _, msg := range collect(cmd) {
		if _, ok := msg.(tea.QuitMsg); ok {
			return true
		}
	}
	return false
}

// E is leet's editor over the whole screen; ctrl+\ tab shows the
// statement there, tab comes back.
func TestLeetEditorFullScreen(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			f := leetFake(t)
			m := newTestModel(f)
			m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
			m.Update(openProblemMsg{slug: "3sum"})
			for _, msg := range collect(m.prob.load(false)) {
				m.Update(msg)
			}
			press(m, "E")
			s := m.prob.split
			if s == nil || s.ed == nil || !s.full {
				t.Fatal("E did not open leet's editor full screen")
			}
			out := ansi.Strip(m.View())
			edFrame(t, out, sz.w, sz.h)
			if s.edCols != sz.w-2 {
				t.Errorf("the editor is %d wide in a %d window", s.edCols, sz.w)
			}
			if strings.Contains(out, "Given an integer array") {
				t.Error("the statement shows beside the full-screen editor")
			}
			if sz.w == 120 {
				golden.RequireEqual(t, []byte(out))
			}
			leader(m, "tab")
			if !strings.Contains(ansi.Strip(m.View()), "Given an integer array") {
				t.Error("ctrl+\\ tab did not show the statement")
			}
			feed(m, tea.KeyMsg{Type: tea.KeyTab})
			if s.focus != focusEditor || !strings.Contains(ansi.Strip(m.View()), "ctrl+s save") {
				t.Error("tab did not come back to the editor")
			}
			leader(m, "q")
			press(m, "e") // e after E: beside the statement again
			if s.full || (sz.w >= splitMinWidth && s.stacked) {
				t.Errorf("e after E: full %v stacked %v", s.full, s.stacked)
			}
		})
	}
}

// The window resizes with the editor open: every frame fits, and the
// cursor stays in view.
func TestLeetEditorResize(t *testing.T) {
	m, _ := openLeet(t, leetFake(t), 120, 40)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlEnd})
	for i := 0; i < 30; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		typeIn(m, fmt.Sprintf("x%d = %d", i, i))
	}
	for _, sz := range []struct{ w, h int }{{80, 24}, {60, 20}, {120, 40}, {100, 30}, {60, 20}} {
		m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		out := ansi.Strip(m.View())
		edFrame(t, out, sz.w, sz.h)
		if !strings.Contains(out, "x29 = 29") {
			t.Errorf("%dx%d: the cursor's line is not in view:\n%s", sz.w, sz.h, out)
		}
		if sz.w < splitMinWidth && strings.Contains(out, "Given an integer array") {
			t.Errorf("%dx%d: narrow, the focused editor should fill the screen", sz.w, sz.h)
		}
	}
}

// Narrow windows open leet's editor in the split (filling the screen),
// not a full-screen program.
func TestLeetEditorNarrow(t *testing.T) {
	m, _ := openLeet(t, leetFake(t), 80, 24)
	if !m.prob.split.stacked || !m.prob.splitShown() {
		t.Error("narrow: the editor should fill the screen in the split")
	}
}

// With the mouse on, leet keeps it while its own editor is open: a click
// places the cursor, a drag selects, the wheel scrolls.
func TestLeetEditorMouse(t *testing.T) {
	f := leetFake(t)
	f.mouse = true
	m, ed := openLeet(t, f, 120, 40)
	m.syncMouse()
	if !m.mouseOn {
		t.Fatal("leet let go of the mouse for its own editor")
	}
	s := m.prob.split
	// The editor's text starts 2 rows into the problem view and one
	// column into its pane; the gutter is 4 wide; the header is above.
	headH := strings.Count(m.headerView(), "\n") + 1
	x0, y0 := s.lw+1+4, headH+2
	pressAt(m, x0+2, y0+1)
	releaseAt(m, x0+2, y0+1)
	if c := ed.Cursor(); c != (editor.Pos{Line: 1, Col: 2}) {
		t.Fatalf("click: cursor %v", c)
	}
	m.View()
	pressAt(m, x0, y0)
	feed(m, tea.MouseMsg{X: x0 + 5, Y: y0, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	m.View()
	feed(m, tea.MouseMsg{X: x0 + 5, Y: y0, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
	if got := ed.Selection(); got != "class" {
		t.Errorf("drag selected %q", got)
	}
	// The wheel scrolls the text, two lines a notch, not the statement.
	var long strings.Builder
	for i := range 80 {
		fmt.Fprintf(&long, "\nrow%d = %d", i, i)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(long.String()), Paste: true})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
	m.View()
	stmt := m.prob.vp.YOffset
	feed(m, tea.MouseMsg{X: x0 + 3, Y: y0 + 3, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	out := ansi.Strip(m.View())
	if strings.Contains(out, "  1 class Solution") || !strings.Contains(out, "  3 ") || m.prob.vp.YOffset != stmt {
		t.Errorf("the wheel over the editor did not scroll it two lines:\n%s", out)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
	m.View()
	// A resize in the middle of a drag ends it; the next move does nothing.
	m.View()
	pressAt(m, x0, y0+2)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, tea.MouseMsg{X: x0 + 9, Y: y0 + 4, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
	if m.grab != nil || ed.Dragging() {
		t.Error("the drag outlived the resize")
	}
	// A click in the statement moves the focus there.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.View()
	pressAt(m, 10, y0+10)
	releaseAt(m, 10, y0+10)
	if s.focus != focusStatement {
		t.Error("a click on the statement did not focus it")
	}
	m.View()
	pressAt(m, x0+1, y0)
	releaseAt(m, x0+1, y0)
	if s.focus != focusEditor {
		t.Error("a click on the editor did not focus it")
	}
}

// Keys a kitty or modifyOtherKeys terminal sends reach the editor:
// Bubble Tea v1 passes them on as unknown CSI sequences.
func TestLeetEditorKittyKeys(t *testing.T) {
	m, ed := openLeet(t, leetFake(t), 120, 40)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
	typeIn(m, "abc def")
	msgs := editortest.Messages("\x1b[122;5u", "\x1b[122;6u", "\x1b[27;6;90~", "\x1b[92;5u", "\x1b[9u")
	for _, msg := range msgs[:2] { // ctrl+z, then ctrl+shift+z
		m.Update(msg)
	}
	if !strings.HasPrefix(ed.Text(), "abc def") {
		t.Errorf("ctrl+z then ctrl+shift+z: %q", strings.SplitN(ed.Text(), "\n", 2)[0])
	}
	m.Update(msgs[0])
	m.Update(msgs[2]) // modifyOtherKeys ctrl+shift+Z
	if !strings.HasPrefix(ed.Text(), "abc def") {
		t.Errorf("modifyOtherKeys redo: %q", strings.SplitN(ed.Text(), "\n", 2)[0])
	}
	// ctrl+\ as CSI 92;5u is still leet's leader.
	m.Update(msgs[3])
	feed(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.prob.split.focus != focusStatement {
		t.Error("kitty ctrl+\\ tab did not reach the statement")
	}
}

func TestVimColoursWithoutAVimrc(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home}
	got := strings.Join(vimColours("/usr/bin/vim", env), " ")
	if got != "--cmd filetype on --cmd syntax on" {
		t.Errorf("vim, no vimrc: %q", got)
	}
	if vimColours("/opt/homebrew/bin/nvim", env) != nil {
		t.Error("neovim has colours already")
	}
	if err := os.WriteFile(filepath.Join(home, ".vimrc"), []byte("set nu\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if vimColours("/usr/bin/vim", env) != nil {
		t.Error("a vimrc of their own is left alone")
	}
	if vimColours("/usr/bin/vim", []string{"HOME=" + t.TempDir(), "VIMINIT=set nu"}) != nil {
		t.Error("VIMINIT is a vimrc too")
	}
}

// The vim path is as it was: vim in the pane, keys forwarded, leet lets
// go of the mouse.
func TestVimPathUnchanged(t *testing.T) {
	f := splitFake(t)
	f.mouse = true
	d := drive(t, newTestModel(f), 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("hello 3sum.py")
	d.keys("ab")
	d.wait(`got "b"`)
	m := d.done()
	if m.prob.split.ed != nil || m.prob.split.pane == nil {
		t.Fatal("editor = vim should run vim in the pane")
	}
	if m.mouseOn {
		t.Error("leet should let go of the mouse for vim")
	}
}

// With background = "theme" leet paints the theme's base colour under the
// frame; the editor's colours keep it, so no cell shows the terminal's.
func TestLeetEditorPaintedBackground(t *testing.T) {
	f := leetFake(t)
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(termenv.TrueColor)
	r.SetHasDarkBackground(true)
	m := New(Options{Backend: f, Renderer: r, Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Theme: "catppuccin-latte"})
	m.background = "theme"
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(openProblemMsg{slug: "3sum"})
	for _, msg := range collect(m.prob.load(false)) {
		m.Update(msg)
	}
	press(m, "e")
	if !m.paintsBase() || m.editorPalette().Bg == "" {
		t.Fatal("the theme's background is not painted")
	}
	base := termenv.TrueColor.Color(m.st.T.Base).Sequence(true)
	out := m.prob.split.ed.View(60, 10, true)
	for _, q := range regexp.MustCompile(`\x1b\[0;[0-9;]*m`).FindAllString(out, -1) {
		if !strings.Contains(q, ";48;") {
			t.Errorf("%q drops the painted background (%s)", q, base)
			break
		}
	}
}

// In a terminal that speaks the kitty keyboard protocol (Ghostty) leet
// turns it on while its editor has focus: a real ctrl+a (CSI 97;5u) then
// selects all, while ⌘← (Ghostty sends ^A) goes to the line's start.
func TestLeetEditorKittyMode(t *testing.T) {
	f := leetFake(t)
	var sent []string
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true,
		Send: func(b []byte) { sent = append(sent, string(b)) }})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(openProblemMsg{slug: "3sum"})
	for _, msg := range collect(m.prob.load(false)) {
		m.Update(msg)
	}
	press(m, "e")
	ed := m.prob.split.ed
	if strings.Join(sent, "") != "\x1b[?u" {
		t.Fatalf("sent %q, want the query", sent)
	}
	msgs := editortest.Messages("\x1b[?1u", "\x1b[97;5u", "\x1b[92;5u")
	m.Update(msgs[0]) // the answer
	if strings.Join(sent, "") != "\x1b[?u\x1b[>1u" {
		t.Fatalf("sent %q, want the push", sent)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlA}) // ⌘←
	if c := ed.Cursor(); c.Col != 4 || ed.Selection() != "" {
		t.Errorf("⌘← (^A): cursor %v, selection %q", c, ed.Selection())
	}
	m.Update(msgs[1]) // ctrl+a
	if ed.Selection() != ed.Text() {
		t.Errorf("ctrl+a did not select all: %q", ed.Selection())
	}
	m.Update(msgs[2]) // ctrl+\ as CSI u, then tab
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.prob.split.focus != focusStatement {
		t.Fatal("ctrl+\\ tab")
	}
	if got := sent[len(sent)-1]; got != "\x1b[<u" {
		t.Errorf("leaving the editor sent %q, want the pop", got)
	}
	// Back in the editor it is pushed again, without asking.
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := sent[len(sent)-1]; got != "\x1b[>1u" || len(sent) != 4 {
		t.Errorf("sent %q", sent)
	}
}

// A terminal that does not answer (Terminal.app) is never switched.
func TestLeetEditorNoKitty(t *testing.T) {
	f := leetFake(t)
	var sent []string
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true,
		Send: func(b []byte) { sent = append(sent, string(b)) }})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(openProblemMsg{slug: "3sum"})
	for _, msg := range collect(m.prob.load(false)) {
		m.Update(msg)
	}
	press(m, "e")
	typeIn(m, "x")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlA})
	if strings.Join(sent, "") != "\x1b[?u" {
		t.Errorf("sent %q", sent)
	}
	if ed := m.prob.split.ed; ed.Selection() != ed.Text() {
		t.Error("ctrl+a should select all in a legacy terminal")
	}
}

// Ask sees the code in leet's editor as it is, saved or not.
func TestLeetEditorAskSeesUnsavedCode(t *testing.T) {
	m, _ := openLeet(t, leetFake(t), 120, 40)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
	typeIn(m, "# not saved yet")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if c := m.prob.askContext(); !strings.Contains(c.Code, "# not saved yet") {
		t.Errorf("the tutor sees %q", c.Code)
	}
}
