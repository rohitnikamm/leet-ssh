package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/viz"
)

type vizFixture struct {
	Job   viz.Job         `json:"job"`
	Trace json.RawMessage `json:"trace"`
}

func loadViz(t *testing.T, name string) vizFixture {
	t.Helper()
	b, err := os.ReadFile("testdata/viz/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var f vizFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// vizModel opens 3Sum dressed as the fixture's question, writes its code
// as the solution, and opens the visualizer on it.
func vizModel(t *testing.T, p termenv.Profile, proto images.Protocol, w, h int, name string) (*Model, *fakeBackend) {
	t.Helper()
	fx := loadViz(t, name)
	f := newFake(t, true)
	q := *f.q
	md := map[string]any{"name": fx.Job.Method, "params": fx.Job.Params}
	b, _ := json.Marshal(md)
	q.MetaDataJSON = string(b)
	q.Examples = []string{joinLines(fx.Job.Args)}
	f.q = &q
	f.visualize = func(j viz.Job) (*viz.Trace, error) { return viz.Parse(fx.Trace) }
	os.WriteFile(f.SolutionPath("3sum", "python3"), []byte(fx.Job.Code), 0o644)
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Images: proto, TrueColor: p == termenv.TrueColor})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	press(m, open3sum+"v")
	if m.prob == nil || m.prob.viz == nil || m.prob.viz.traces[0] == nil {
		t.Fatalf("the visualizer didn't open with a trace: %+v", m.prob.viz)
	}
	return m, f
}

func joinLines(xs []string) string {
	s := ""
	for i, x := range xs {
		if i > 0 {
			s += "\n"
		}
		s += x
	}
	return s
}

func stepTo(m *Model, n int) {
	m.prob.viz.step = n
}

// Golden frames: an array with two pointers, a linked list reversed by
// recursion (with its call stack), a tree's depth by recursion.
func TestVizGolden(t *testing.T) {
	for _, c := range []struct {
		name string
		step int
		w, h int
	}{{"twopointer", 6, 140, 40}, {"reverse", 15, 140, 40}, {"depth", 14, 140, 40}, {"twopointer", 6, 90, 30}, {"depth", 14, 80, 24}} {
		t.Run(fmt.Sprintf("%s_%dx%d", c.name, c.w, c.h), func(t *testing.T) {
			m, _ := vizModel(t, termenv.Ascii, images.Blocks, c.w, c.h, c.name)
			m.prob.viz.step = c.step
			v := m.View()
			checkFrame(t, v, c.w, c.h)
			golden.RequireEqual(t, []byte(ansi.Strip(v)))
		})
	}
}

// What each variable is drawn as.
func TestVizKinds(t *testing.T) {
	want := map[string]map[string]vizKind{
		"twopointer": {"numbers": vkArray, "target": vkScalar, "l": vkPointer, "r": vkPointer, "s": vkScalar},
		"reverse":    {"head": vkList, "newHead": vkList},
		"depth":      {"root": vkTree, "left": vkScalar, "right": vkScalar},
		"dups":       {"nums": vkArray, "seen": vkSet, "n": vkScalar},
	}
	for name, kinds := range want {
		fx := loadViz(t, name)
		tr, err := viz.Parse(fx.Trace)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, s := range tr.Steps {
			for _, lv := range s.Locals {
				k, ok := kinds[lv.Name]
				if !ok || lv.V.Kind == "none" {
					continue
				}
				seen[lv.Name] = true
				if got := kindOf(&s, lv.Name, lv.V); got != k {
					t.Errorf("%s: %s is %d, want %d", name, lv.Name, got, k)
				}
			}
		}
		for n := range kinds {
			if !seen[n] {
				t.Errorf("%s: %s never appeared", name, n)
			}
		}
	}
	s := &viz.Step{}
	grid := viz.Value{Kind: "list", Items: []viz.Value{{Kind: "list", Items: []viz.Value{{Kind: "int", Text: "1"}}}}}
	if k := kindOf(s, "grid", grid); k != vkGrid {
		t.Errorf("a list of lists is %d", k)
	}
	if k := kindOf(s, "count", viz.Value{Kind: "dict"}); k != vkMap {
		t.Errorf("a dict is %d", k)
	}
	if k := kindOf(s, "word", viz.Value{Kind: "str", Text: "abc"}); k != vkArray {
		t.Errorf("a short string is %d", k)
	}
}

var codeRow = regexp.MustCompile(`▶ +(\d+) `)

// The ▶ line in the code pane is the line the step recorded, at every
// step; the caption follows along.
func TestVizHighlightsTheLine(t *testing.T) {
	m, _ := vizModel(t, termenv.Ascii, images.Blocks, 140, 40, "twopointer")
	tr := m.prob.viz.traces[0]
	for i, s := range tr.Steps {
		m.prob.viz.step = i
		v := ansi.Strip(m.View())
		got := codeRow.FindAllStringSubmatch(v, -1)
		if len(got) != 1 {
			t.Fatalf("step %d: %d marked lines", i, len(got))
		}
		if n, _ := strconv.Atoi(got[0][1]); n != s.Line {
			t.Errorf("step %d: line %d is marked, the trace says %d", i, n, s.Line)
		}
	}
	m.prob.viz.step = len(tr.Steps) - 1
	if v := ansi.Strip(m.View()); !strings.Contains(v, "done: returns [3, 4]") {
		t.Errorf("the end should say what it returned:\n%s", v)
	}
}

// Keys: space plays (ticks advance), arrows step, home/end jump, + -
// change speed, esc closes.
func TestVizKeys(t *testing.T) {
	m, _ := vizModel(t, termenv.Ascii, images.Blocks, 140, 40, "twopointer")
	v := m.prob.viz
	key := func(k string) tea.Cmd {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "end":
			msg = tea.KeyMsg{Type: tea.KeyEnd}
		case "home":
			msg = tea.KeyMsg{Type: tea.KeyHome}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		}
		_, cmd := m.Update(msg)
		return cmd
	}
	key("right")
	key("right")
	key("left")
	if v.step != 1 {
		t.Errorf("→ → ←: step %d", v.step)
	}
	key("end")
	if v.step != len(v.traces[0].Steps)-1 {
		t.Errorf("end: step %d", v.step)
	}
	key("home")
	key("+")
	key("+")
	key("-")
	if v.step != 0 || v.speed != 2 {
		t.Errorf("home, + + -: step %d speed %d", v.step, v.speed)
	}
	if key(" ") == nil || !v.playing {
		t.Fatal("space should play")
	}
	m.Update(vizTickMsg{v.gen})
	m.Update(vizTickMsg{v.gen - 1}) // stale
	if v.step != 1 {
		t.Errorf("one tick: step %d", v.step)
	}
	key(" ")
	m.Update(vizTickMsg{v.gen})
	if v.playing || v.step != 1 {
		t.Errorf("paused: playing %v at %d", v.playing, v.step)
	}
	// Playing runs to the end and stops.
	key(" ")
	for i := 0; i < 100; i++ {
		m.Update(vizTickMsg{v.gen})
	}
	if v.playing || v.step != len(v.traces[0].Steps)-1 {
		t.Errorf("played out: playing %v at %d", v.playing, v.step)
	}
	key("esc")
	if m.prob.viz != nil {
		t.Error("esc should close the visualizer")
	}
}

// More than one case: 2 traces the second.
func TestVizCases(t *testing.T) {
	m, f := vizModel(t, termenv.Ascii, images.Blocks, 140, 40, "twopointer")
	f.q.Examples = append(f.q.Examples, "[1,2]\n3")
	var asked []string
	fx := loadViz(t, "twopointer")
	f.visualize = func(j viz.Job) (*viz.Trace, error) {
		asked = append(asked, strings.Join(j.Args, " "))
		return viz.Parse(fx.Trace)
	}
	press(m, "\x1bv")
	press(m, "2")
	if m.prob.viz.ci != 1 || len(asked) != 2 || asked[1] != "[1,2] 3" {
		t.Errorf("case %d, traced %q", m.prob.viz.ci, asked)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "case 2 of 2") {
		t.Errorf("no case label:\n%s", v)
	}
}

// The trace's end: the step cap, an exception (its line marked ✗), and
// a language other than Python.
func TestVizEnds(t *testing.T) {
	m, f := vizModel(t, termenv.Ascii, images.Blocks, 140, 40, "twopointer")
	step := `{"line":4,"event":"line","stack":[{"fn":"twoSum","line":4,"args":"numbers=[…]"}],"locals":[],"heap":{}}`
	f.visualize = func(viz.Job) (*viz.Trace, error) {
		return viz.Parse([]byte(`{"steps":[` + step + `,` + step + `],"stopped":true}`))
	}
	press(m, "r")
	press(m, "G")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "trace stopped at 2 steps") {
		t.Errorf("no step-cap note:\n%s", v)
	}
	f.visualize = func(viz.Job) (*viz.Trace, error) {
		return viz.Parse([]byte(`{"steps":[` + step + `],"error":"IndexError: list index out of range","errorLine":5}`))
	}
	press(m, "r")
	press(m, "G")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "✗ IndexError: list index out of range (line 5)") || !regexp.MustCompile(`✗ +5 `).MatchString(v) {
		t.Errorf("the error and its line:\n%s", v)
	}
	f.visualize = func(viz.Job) (*viz.Trace, error) {
		return nil, fmt.Errorf("the visualizer needs Python 3: brew install python")
	}
	press(m, "r")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "brew install python") {
		t.Errorf("a failed run should say why:\n%s", v)
	}
	press(m, "\x1b")
	f.langs["3sum"] = "java"
	m.prob.lang = "java"
	press(m, "v")
	if m.prob.viz != nil || !strings.Contains(m.flash, "supports Python for now") {
		t.Errorf("java: viz %v, flash %q", m.prob.viz, m.flash)
	}
}

// Text only: Terminal.app and Ghostty draw the same.
func TestVizBothTerminals(t *testing.T) {
	a, _ := vizModel(t, termenv.TrueColor, images.Blocks, 120, 36, "reverse")
	b, _ := vizModel(t, termenv.TrueColor, images.Kitty, 120, 36, "reverse")
	a.prob.viz.step, b.prob.viz.step = 15, 15
	if ansi.Strip(a.View()) != ansi.Strip(b.View()) {
		t.Error("blocks and kitty draw the visualizer differently")
	}
}

func TestVizResize(t *testing.T) {
	for _, name := range []string{"twopointer", "reverse", "depth", "dups"} {
		m, _ := vizModel(t, termenv.TrueColor, images.Blocks, 120, 36, name)
		m.prob.viz.step = 5
		checkResizes(t, m)
	}
}

// The caption's words.
func TestVizChanges(t *testing.T) {
	iv := func(n string) viz.Value { return viz.Value{Kind: "int", Text: n} }
	list := func(xs ...string) viz.Value {
		v := viz.Value{Kind: "list", Len: len(xs)}
		for _, x := range xs {
			v.Items = append(v.Items, iv(x))
		}
		return v
	}
	set := list
	prev := &viz.Step{Locals: []viz.Var{{Name: "i", V: iv("1")}, {Name: "res", V: list("1")}, {Name: "nums", V: list("3", "1")}, {Name: "seen", V: set("1")}, {Name: "total", V: iv("4")}}}
	prev.Locals[3].V.Kind = "set"
	now := &viz.Step{Locals: []viz.Var{{Name: "i", V: iv("2")}, {Name: "res", V: list("1", "7")}, {Name: "nums", V: list("3", "5")}, {Name: "seen", V: set("1", "7")}, {Name: "total", V: iv("9")}, {Name: "j", V: iv("0")}}}
	now.Locals[3].V.Kind = "set"
	got := strings.Join(changes(now, prev), "; ")
	want := "i moved to 2; res gained 7; nums[1] became 5; seen now holds 7; total is now 9; j = 0"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
