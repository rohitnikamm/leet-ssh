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
	"github.com/rohitnikamm/leet/internal/images"
)

const (
	sameTreeMD = `{"name":"isSameTree","params":[{"name":"p","type":"TreeNode"},{"name":"q","type":"TreeNode"}],"return":{"type":"boolean"}}`
	cycleMD    = `{"params":[{"name":"head","type":"ListNode"},{"name":"pos","type":"integer"}],"return":{"type":"boolean"}}`
	heapMD     = `{"params":[{"name":"nums","type":"integer[]"},{"name":"k","type":"integer"}],"return":{"type":"integer"}}`
	invertMD   = `{"params":[{"name":"root","type":"TreeNode"}],"return":{"type":"TreeNode"}}`
)

// shapeModel opens 3Sum dressed as another question (its metaData and
// examples) and the run input card on it.
func shapeModel(t *testing.T, p termenv.Profile, proto images.Protocol, w, h int, md string, examples ...string) *Model {
	t.Helper()
	f := newFake(t, true)
	q := *f.q
	q.MetaDataJSON = md
	q.Examples = examples
	f.q = &q
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Images: proto, TrueColor: p == termenv.TrueColor})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	press(m, open3sum+"i")
	if m.prob == nil || m.prob.modal != modalInput {
		t.Fatal("the run input card didn't open")
	}
	return m
}

func typeKeys(m *Model, s string) {
	for _, r := range s {
		feed(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

// The card draws the case the cursor is in: side by side when wide,
// stacked below, and only the parameter under the cursor when short.
func TestInputShapesGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{140, 40}, {100, 30}, {80, 24}, {60, 20}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m := shapeModel(t, termenv.Ascii, images.Blocks, sz.w, sz.h, sameTreeMD, "[1,2,3,4,5,null,8,null,null,6,7,9]\n[1,2,3]", "[1,2]\n[1,null,2]")
			v := m.View()
			checkFrame(t, v, sz.w, sz.h)
			if sz.h >= 24 && (!strings.Contains(v, "Case 2") || !strings.Contains(v, "q =")) {
				t.Errorf("no drawing:\n%s", v)
			}
			golden.RequireEqual(t, []byte(ansi.Strip(v)))
		})
	}
}

// Shapes are text: Terminal.app (blocks) and Ghostty (kitty) draw the
// same cells.
func TestInputShapesBothTerminals(t *testing.T) {
	a := shapeModel(t, termenv.TrueColor, images.Blocks, 120, 36, cycleMD, "[3,2,0,-4]\n1")
	b := shapeModel(t, termenv.TrueColor, images.Kitty, 120, 36, cycleMD, "[3,2,0,-4]\n1")
	va, vb := a.View(), b.View()
	if ansi.Strip(va) != ansi.Strip(vb) {
		t.Error("blocks and kitty draw the input card differently")
	}
	if !strings.Contains(va, "cycle back to index 1") || strings.Contains(ansi.Strip(va), "\U0010EEEE") {
		t.Errorf("the cycle should be text:\n%s", ansi.Strip(va))
	}
	// The pills: a background in colour, brackets without.
	if !strings.Contains(va, "▐") || !strings.Contains(va, "\x1b[") {
		t.Error("colour: nodes should be pills")
	}
	p := shapeModel(t, termenv.Ascii, images.Blocks, 120, 36, cycleMD, "[3,2,0,-4]\n1")
	if v := p.View(); !strings.Contains(v, "[3] → [2] → [0] → [-4]") {
		t.Errorf("no colour: nodes should be [n]:\n%s", v)
	}
}

// Typing redraws as you go; a mistake says where, and the last good
// tree stays behind it, dimmed; fixing it brings the tree back.
func TestInputShapesLive(t *testing.T) {
	m := shapeModel(t, termenv.Ascii, images.Blocks, 140, 40, `{"params":[{"name":"root","type":"TreeNode"}]}`, "[1,2,3]")
	feed(m, tea.KeyMsg{Type: tea.KeyEnd})
	feed(m, tea.KeyMsg{Type: tea.KeyBackspace})
	typeKeys(m, ",4,5,nul")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "5 nodes · depth 3") || strings.Contains(v, "✗") {
		t.Fatalf("while typing [1,2,3,4,5,nul it should draw 5 nodes:\n%s", v)
	}
	typeKeys(m, "l,,6]")
	v = ansi.Strip(m.View())
	for _, want := range []string{"✗ empty value at position 7", "▔", "the last good value, dimmed"} {
		if !strings.Contains(v, want) {
			t.Errorf("after a typo: no %q:\n%s", want, v)
		}
	}
	golden.RequireEqual(t, []byte(v))
	for range 3 {
		feed(m, tea.KeyMsg{Type: tea.KeyBackspace})
	}
	typeKeys(m, "6]")
	v = ansi.Strip(m.View())
	if strings.Contains(v, "✗") || !strings.Contains(v, "6 nodes · depth 3") {
		t.Errorf("fixed: the tree should be back:\n%s", v)
	}
}

// Moving to another case's lines draws that case.
func TestInputShapesFollowCursor(t *testing.T) {
	m := shapeModel(t, termenv.Ascii, images.Blocks, 140, 40, sameTreeMD, "[1,2,3]\n[1,2,3]", "[7,8]\n[9]")
	// The card opens at the end, ready for a new case: case 2.
	if v := ansi.Strip(m.View()); !strings.Contains(v, "[7]") || !strings.Contains(v, "1 node") {
		t.Fatalf("case 2:\n%s", v)
	}
	feed(m, tea.KeyMsg{Type: tea.KeyUp})
	feed(m, tea.KeyMsg{Type: tea.KeyUp})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "3 nodes · depth 2") || strings.Contains(v, "[7]") {
		t.Errorf("case 1 should be drawn:\n%s", v)
	}
}

// ctrl+t shows a heap question's array as a tree and back.
func TestInputHeapToggle(t *testing.T) {
	m := shapeModel(t, termenv.Ascii, images.Blocks, 140, 40, heapMD, "[3,2,1,5,6,4]\n2")
	m.prob.q.Tags = append(m.prob.q.Tags, m.prob.q.Tags[0])
	m.prob.q.Tags[len(m.prob.q.Tags)-1].Name = "Heap (Priority Queue)"
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "length 6") || !strings.Contains(v, "ctrl+t heap as a tree") {
		t.Fatalf("array first:\n%s", v)
	}
	feed(m, tea.KeyMsg{Type: tea.KeyCtrlT})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "as a heap") || !strings.Contains(v, "[3]") {
		t.Errorf("ctrl+t: a tree:\n%s", v)
	}
	feed(m, tea.KeyMsg{Type: tea.KeyCtrlT})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "length 6") {
		t.Errorf("ctrl+t again: the array:\n%s", v)
	}
}

// Every screen size with the card open keeps the frame, and going big →
// small → big draws the same.
func TestInputShapesResize(t *testing.T) {
	for _, md := range []string{sameTreeMD, cycleMD} {
		m := shapeModel(t, termenv.TrueColor, images.Blocks, 120, 36, md, "[1,2,3,4,5,null,8,null,null,6,7,9]\n[1,2,3]")
		checkResizes(t, m)
	}
}

// A Wrong Answer whose answer is a tree draws expected and yours side by
// side, the nodes that differ marked.
func TestWrongAnswerTreeDiff(t *testing.T) {
	f := newFake(t, true)
	q := *f.q
	q.MetaDataJSON = invertMD
	f.q = &q
	for i := range f.run.Cases {
		if !f.run.Cases[i].Pass {
			f.run.Cases[i].Output, f.run.Cases[i].Expected = "[4,2,7,1,3,6,9]", "[4,7,2,9,6,3,1]"
		}
	}
	out := ansi.Strip(screen(t, newTestModel(f), 120, 40,
		step{keys: "3j\rjj\r", wait: "triplets"},
		step{keys: "E", wait: "Saved"},
		step{keys: "r", wait: "Yours"}))
	if !strings.Contains(out, "Expected") || !strings.Contains(out, "Yours") || strings.Count(out, "[4]") < 2 {
		t.Errorf("no tree diff:\n%s", out)
	}
	// Not a tree answer: no drawing.
	g := newFake(t, true)
	out = ansi.Strip(screen(t, newTestModel(g), 120, 40,
		step{keys: "3j\rjj\r", wait: "triplets"},
		step{keys: "E", wait: "Saved"},
		step{keys: "r", wait: "Expected"}))
	if strings.Contains(out, "Yours") {
		t.Error("3Sum's answer isn't a tree")
	}
}
