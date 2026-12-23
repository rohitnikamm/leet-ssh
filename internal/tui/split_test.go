package tui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/rohitnikamm/leet/internal/editor/editortest"
)

// The test binary doubles as the editor in these tests (editortest).
func TestMain(m *testing.M) {
	editortest.MaybeRun()
	os.Exit(m.Run())
}

func splitFake(t *testing.T) *fakeBackend {
	t.Helper()
	t.Setenv("LEET_FAKE_EDITOR", "1")
	f := newFake(t, true)
	// Named vim, so leet treats it as vim (asks it to save and quit).
	vim := filepath.Join(t.TempDir(), "vim")
	if err := os.Symlink(os.Args[0], vim); err != nil {
		t.Fatal(err)
	}
	f.editor = vim
	return f
}

type driver struct {
	t  *testing.T
	tm *teatest.TestModel
}

func drive(t *testing.T, m *Model, w, h int) *driver {
	return &driver{t, teatest.NewTestModel(t, m, teatest.WithInitialTermSize(w, h))}
}

func (d *driver) key(k tea.KeyMsg) { d.tm.Send(k) }
func (d *driver) keys(s string)    { send(d.tm, s) }
func (d *driver) leader(s string) {
	d.tm.Send(tea.KeyMsg{Type: tea.KeyCtrlBackslash})
	send(d.tm, s)
}

func (d *driver) wait(want string) {
	d.t.Helper()
	w := []byte(want)
	teatest.WaitFor(d.t, d.tm.Output(), func(b []byte) bool { return bytes.Contains(ansiStrip(b), w) },
		teatest.WithDuration(15*time.Second), teatest.WithCheckInterval(20*time.Millisecond))
}

func ansiStrip(b []byte) []byte { return []byte(ansi.Strip(string(b))) }

// done quits and returns the final model; the editor is closed when the test ends.
func (d *driver) done() *Model {
	d.t.Helper()
	time.Sleep(80 * time.Millisecond)
	if err := d.tm.Quit(); err != nil {
		d.t.Fatal(err)
	}
	m := d.tm.FinalModel(d.t, teatest.WithFinalTimeout(5*time.Second)).(*Model)
	d.t.Cleanup(func() {
		if m.prob != nil {
			m.prob.closeEditor(true)
		}
	})
	return m
}

const open3sum = "2j\rjj\r"

func TestSplitGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {100, 30}} {
		t.Run(fmt.Sprintf("split_%dx%d", sz.w, sz.h), func(t *testing.T) {
			d := drive(t, newTestModel(splitFake(t)), sz.w, sz.h)
			d.keys(open3sum)
			d.wait("run: examples")
			d.keys("e")
			d.wait("size ")
			m := d.done()
			out := ansi.Strip(m.View())
			for i, l := range strings.Split(out, "\n") {
				if w := ansi.StringWidth(l); w > sz.w {
					t.Errorf("line %d is %d wide", i, w)
				}
			}
			if n := strings.Count(out, "\n") + 1; n != sz.h {
				t.Errorf("%d lines", n)
			}
			s := m.prob.split
			if want := fmt.Sprintf("size %dx%d", s.edCols, s.edRows); !strings.Contains(out, want) {
				t.Errorf("the editor's pty is not the pane's size (%s):\n%s", want, out)
			}
			golden.RequireEqual(t, []byte(out))
		})
	}
}

func TestSplitFocusAndLeader(t *testing.T) {
	f := splitFake(t)
	d := drive(t, newTestModel(f), 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("hello 3sum.py")
	d.keys("ab") // two key presses: the fake shows the last
	d.wait(`got "b"`)
	d.key(tea.KeyMsg{Type: tea.KeyCtrlC}) // vim's, not leet's
	d.wait(`got "\x03"`)
	d.keys("q") // a q for vim, too
	d.wait(`got "q"`)
	d.leader("n") // not a leet command: vim gets ctrl+\ n
	d.wait(`n"`)
	d.leader("\t")
	d.wait("focus: statement")
	d.keys("j") // scrolls the statement; vim does not see it
	d.keys(">")
	d.keys("\t")
	d.wait("focus: editor")
	d.leader("r") // save (vim is asked to), then run
	d.wait("Wrong Answer")
	if b, _ := os.ReadFile(f.SolutionPath("3sum", "python3")); string(b) != "saved\n" {
		t.Errorf("file before the run = %q", b)
	}
	d.leader("x")
	d.leader("q")
	d.wait("o link")
	m := d.done()
	if m.prob.splitShown() || m.prob.split.pane == nil {
		t.Error("hiding the split should keep vim running")
	}
	if m.prob.split.ratio != splitDefault+5 {
		t.Errorf("ratio %d", m.prob.split.ratio)
	}
	if strings.Contains(ansi.Strip(strings.Join(m.prob.split.pane.Lines(false), "\n")), `got "j"`) {
		t.Error("the statement's j went to vim")
	}
}

func TestSplitResize(t *testing.T) {
	d := drive(t, newTestModel(splitFake(t)), 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("size ")
	d.tm.Send(tea.WindowSizeMsg{Width: 140, Height: 44})
	// 140 wide: statement 63, editor 77 (75 inside); 44 high: 41 for the
	// problem view, 39 between its title and status lines, 37 inside.
	d.wait("size 75x37")
	d.tm.Send(tea.WindowSizeMsg{Width: 90, Height: 30}) // stacked: the editor fills the width
	d.wait("size 88x23")
	d.done()
}

func TestSplitClosesWithTheSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := splitFake(t)
	m := New(Options{Backend: f, Renderer: testRenderer(), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Context: ctx})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	d := drive(t, m, 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("hello 3sum.py")
	fm := d.done()
	pn := fm.prob.split.pane
	cancel() // the SSH session ends
	select {
	case <-pn.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("the editor outlived the session")
	}
	if b, _ := os.ReadFile(pn.Path); string(b) != "saved\n" {
		t.Errorf("vim was not asked to save and quit: %q", b)
	}
}

func TestSplitClosesWithTheProblem(t *testing.T) {
	d := drive(t, newTestModel(splitFake(t)), 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("hello 3sum.py")
	d.leader("\t")
	d.wait("focus: statement")
	d.keys("q") // hides the split
	d.wait("o link")
	m := d.done()
	pn := m.prob.split.pane
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}) // back to the list
	select {
	case <-pn.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("closing the problem left the editor running")
	}
}

func TestNarrowEditsFullScreen(t *testing.T) {
	f := newFake(t, true) // editor: true(1)
	d := drive(t, newTestModel(f), 90, 30)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("Saved")
	m := d.done()
	if m.prob.split != nil && m.prob.split.pane != nil {
		t.Error("a narrow terminal should edit full screen")
	}
}
