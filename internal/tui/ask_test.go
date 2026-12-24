package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/ask"
	"github.com/rohitnikamm/leet/internal/images"
)

func askModel(t *testing.T, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	m, f := sideModel(t, termenv.Ascii, images.Blocks, w, h)
	f.askModel = "claude-opus-5-5"
	f.askReply = []string{"What changes ", "once the array is **sorted**?"}
	return m, f
}

func typeText(m *Model, s string) {
	for _, r := range s {
		if r == ' ' {
			feed(m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			continue
		}
		feed(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func TestAskGolden(t *testing.T) {
	solution := "Here it is:\n```python\nclass Solution:\n    def threeSum(self, nums):\n        nums.sort()\n        return []\n```\nTry it."
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}, {60, 20}} {
		shots := []struct {
			name string
			prep func(m *Model, f *fakeBackend)
		}{
			{"empty", func(m *Model, f *fakeBackend) { press(m, "a") }},
			{"answer", func(m *Model, f *fakeBackend) { press(m, "a"); typeText(m, "why sort first"); press(m, "\r") }},
			{"streaming", func(m *Model, f *fakeBackend) {
				press(m, "a")
				p := m.prob
				p.ask.turns = []ask.Turn{{Role: "you", Text: "give me a hint"}}
				p.ask.streaming, p.ask.answer, p.ask.model = true, "Think about what you", "claude-opus-5-5"
				p.renderAsk()
			}},
			{"thinking", func(m *Model, f *fakeBackend) {
				press(m, "a")
				p := m.prob
				p.ask.turns = []ask.Turn{{Role: "you", Text: "give me a hint"}}
				p.ask.streaming = true
				p.renderAsk()
			}},
			{"hidden", func(m *Model, f *fakeBackend) { f.askReply = []string{solution}; press(m, "a"); press(m, "1") }},
			{"signed_out", func(m *Model, f *fakeBackend) { f.askReply, f.askErr = nil, ask.ErrSignedOut; press(m, "a2") }},
			{"none", func(m *Model, f *fakeBackend) {
				f.askProviders = []app.AskProvider{{Provider: ask.Providers[0]}, {Provider: ask.Providers[1]}}
				press(m, "a")
			}},
			{"seen", func(m *Model, f *fakeBackend) { press(m, "a"); pressKey(m, tea.KeyTab) }},
		}
		for _, s := range shots {
			t.Run(fmt.Sprintf("%s_%dx%d", s.name, sz.w, sz.h), func(t *testing.T) {
				m, f := askModel(t, sz.w, sz.h)
				s.prep(m, f)
				v := m.View()
				checkFrame(t, v, sz.w, sz.h)
				golden.RequireEqual(t, []byte(v))
			})
		}
	}
}

func TestAskFlow(t *testing.T) {
	m, f := askModel(t, 120, 40)
	p := m.prob
	press(m, "a")
	if !p.ask.open || !m.typing() {
		t.Fatal("a opens the sidebar, which takes the keys")
	}
	// Keys type: q, ?, L, r and s don't do their usual things.
	typeText(m, "is q? L r s ok")
	if m.prob == nil || m.showHelp || m.panel != nil || string(p.ask.input) != "is q? L r s ok" {
		t.Fatalf("typed %q", string(p.ask.input))
	}
	pressKey(m, tea.KeyCtrlU)
	press(m, "p")
	if p.ask.provider != "chatgpt" || f.saves[len(f.saves)-1] != "ask_provider=chatgpt" {
		t.Fatalf("p on an empty box switches (saves %v)", f.saves)
	}
	if v := m.View(); !strings.Contains(v, "ChatGPT isn't installed") || !strings.Contains(v, "brew install codex") {
		t.Fatalf("codex missing:\n%s", v)
	}
	press(m, "p")
	if p.ask.provider != "claude" {
		t.Fatal("p back to Claude")
	}
	// A starter, by number.
	press(m, "3")
	if len(f.asked) != 1 || f.asked[0] != "claude: What pattern fits here?" {
		t.Fatalf("asked %v", f.asked)
	}
	c := f.askCtx
	if c.Title != "3Sum" || c.Number != "15" || c.Lang != "Python 3" || !strings.Contains(c.Statement, "triplets") || c.List == "" || !strings.Contains(c.List, "NeetCode 150") {
		t.Fatalf("context %+v", c)
	}
	if strings.Contains(c.Statement, "NeetCode") || strings.Contains(c.Statement, "Solution from") {
		t.Fatal("no solutions in its context")
	}
	if len(p.ask.turns) != 2 || p.ask.turns[1].Text != "What changes once the array is **sorted**?" || p.ask.model != "claude-opus-5-5" {
		t.Fatalf("turns %+v", p.ask.turns)
	}
	if !p.helped {
		t.Fatal("a question counts as help")
	}
	// A follow-up carries the conversation; the code is read fresh.
	os.MkdirAll(filepath.Dir(f.SolutionPath("3sum", "python3")), 0o755)
	os.WriteFile(f.SolutionPath("3sum", "python3"), []byte("class Solution:\n    def threeSum(self, nums):\n        return [[0, 0, 0]]\n"), 0o644)
	typeText(m, "and now")
	press(m, "\r")
	if len(f.askHist) != 2 || !strings.Contains(f.askCtx.Code, "[[0, 0, 0]]") {
		t.Fatalf("history %d, code %q", len(f.askHist), f.askCtx.Code)
	}
	if got := f.askSaved["3sum"]; len(got) != 4 {
		t.Fatalf("saved %d turns", len(got))
	}
	// esc closes; a opens it again with the conversation.
	pressKey(m, tea.KeyEsc)
	if p.ask.open || m.typing() {
		t.Fatal("esc closes")
	}
	press(m, "a")
	if len(p.ask.turns) != 4 {
		t.Fatal("the conversation is still there")
	}
	// ctrl+l clears it, here and on disk.
	pressKey(m, tea.KeyCtrlL)
	if len(p.ask.turns) != 0 || f.askSaved["3sum"] != nil {
		t.Fatal("cleared")
	}
}

// A conversation is kept per problem and comes back next time.
func TestAskRemembers(t *testing.T) {
	m, f := askModel(t, 120, 40)
	f.askSaved = map[string][]ask.Turn{"3sum": {{Role: "you", Text: "hint?"}, {Role: "tutor", Text: "Sort it."}}}
	press(m, "a")
	if v := m.View(); !strings.Contains(v, "Sort it.") || !strings.Contains(v, "hint?") {
		t.Fatalf("history:\n%s", v)
	}
}

// ctrl+c stops an answer (it doesn't quit), keeping what came.
func TestAskStop(t *testing.T) {
	m, f := askModel(t, 120, 40)
	f.askBlock = make(chan struct{})
	defer close(f.askBlock)
	p := m.prob
	press(m, "a")
	typeText(m, "long one")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = cmd // the stream blocks; don't run it
	if !p.ask.streaming {
		t.Fatal("streaming")
	}
	if v := m.View(); !strings.Contains(v, "Claude is thinking") || !strings.Contains(v, "ctrl+c stop") {
		t.Fatalf("typing indicator:\n%s", v)
	}
	p.ask.answer = "Half an"
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("ctrl+c while it answers stops it, not leet")
		}
	}
	if p.ask.streaming || len(p.ask.turns) != 2 || !strings.Contains(p.ask.turns[1].Text, "(stopped)") {
		t.Fatalf("stopped: %+v", p.ask.turns)
	}
	// A late piece of the stopped answer is dropped.
	feed(m, askEventMsg{gen: p.ask.gen, ev: ask.Event{Text: "late"}})
	if strings.Contains(m.View(), "late") {
		t.Fatal("late text")
	}
}

// An error puts the question back in the box; codex says when it's signed out.
func TestAskErrors(t *testing.T) {
	m, f := askModel(t, 120, 40)
	f.askReply, f.askErr = nil, errors.New("rate limited")
	p := m.prob
	press(m, "a")
	typeText(m, "hello")
	press(m, "\r")
	if string(p.ask.input) != "hello" || len(p.ask.turns) != 0 || !strings.Contains(m.View(), "Claude couldn't answer: rate limited") {
		t.Fatalf("error:\n%s", m.View())
	}
	f.askProviders = []app.AskProvider{{Provider: ask.Providers[0], Installed: true}, {Provider: ask.Providers[1], Installed: true}}
	f.askSigned = [2]bool{true, false}
	pressKey(m, tea.KeyCtrlU)
	pressKey(m, tea.KeyEsc)
	press(m, "a")
	press(m, "p")
	if v := m.View(); !strings.Contains(v, "ChatGPT isn't signed in") || !p.ask.codexOut {
		t.Fatalf("codex signed out:\n%s", v)
	}
}

// In the split view the sidebar is a third column when wide and takes the
// statement's place when narrow; ctrl+\ a opens it from vim.
func TestAskSplit(t *testing.T) {
	for _, w := range []int{170, 120} {
		f := splitFake(t)
		d := drive(t, newTestModel(f), w, 40)
		d.keys(open3sum)
		d.wait("run: examples")
		d.keys("e")
		d.wait("hello 3sum.py")
		d.leader("a")
		d.wait("Ask Claude")
		m := d.done()
		p := m.prob
		if !p.ask.open || !p.splitShown() || p.editorFocused() {
			t.Fatalf("%d: the sidebar has focus beside the editor", w)
		}
		if (w == 170) != (p.askColumn() > 0) {
			t.Fatalf("%d: column %d", w, p.askColumn())
		}
		v := m.View()
		checkFrame(t, v, w, 40)
		if w == 170 && !strings.Contains(v, "hello 3sum.py") {
			t.Fatal("the editor still shows")
		}
	}
}

func TestAskResize(t *testing.T) {
	m, _ := askModel(t, 120, 36)
	press(m, "a1")
	checkResizes(t, m)
	m, _ = askModel(t, 120, 36)
	press(m, "a")
	pressKey(m, tea.KeyTab)
	checkResizes(t, m)
}

func TestAskMouse(t *testing.T) {
	m, f := sideModel(t, termenv.TrueColor, images.Blocks, 120, 40)
	f.askReply = []string{"Sort first?"}
	m.mouse = true
	m.syncMouse()
	press(m, "a")
	click(t, m, "Give me a hint")
	if len(f.asked) != 1 || !strings.HasSuffix(f.asked[0], "Give me a hint") {
		t.Fatalf("a starter click asks it: %v", f.asked)
	}
	click(t, m, "What I can see")
	if !m.prob.ask.seeOpen {
		t.Fatal("the line opens")
	}
	click(t, m, "ChatGPT")
	if m.prob.ask.provider != "chatgpt" {
		t.Fatal("the provider switch")
	}
	click(t, m, "close")
	if m.prob.ask.open {
		t.Fatal("close")
	}
}

func TestAskBothTerminals(t *testing.T) {
	for _, proto := range []images.Protocol{images.Blocks, images.Kitty} {
		m, f := sideModel(t, termenv.TrueColor, proto, 140, 40)
		f.askReply = []string{"Try `l < r`."}
		press(m, "a1")
		v := m.View()
		checkFrame(t, v, 140, 40)
		for _, r := range v {
			if r >= 0x1FB00 && r <= 0x1FBFF {
				t.Fatalf("%v: a Legacy Computing glyph", proto)
			}
		}
	}
}

// In the split view the sidebar's clicks land too, as a third column and
// in the statement's place.
func TestAskSplitMouse(t *testing.T) {
	for _, w := range []int{170, 120} {
		f := splitFake(t)
		f.askReply = []string{"Hmm?"}
		m := newTestModel(f)
		m.mouse = true
		d := drive(t, m, w, 40)
		d.keys(open3sum)
		d.wait("run: examples")
		d.keys("e")
		d.wait("hello 3sum.py")
		d.leader("a")
		d.wait("Ask Claude")
		m = d.done()
		m.syncMouse()
		click(t, m, "Give me a hint")
		if len(f.asked) != 1 {
			t.Fatalf("%d: asked %v", w, f.asked)
		}
	}
}
