package editor

import (
	"io"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// collector is a Bubble Tea program that keeps every message it gets.
type collector struct{ got chan tea.Msg }

func (c collector) Init() tea.Cmd { return nil }
func (c collector) Update(m tea.Msg) (tea.Model, tea.Cmd) {
	switch m.(type) {
	case tea.WindowSizeMsg:
		return c, nil
	}
	c.got <- m
	return c, nil
}
func (c collector) View() string { return "" }

// parse feeds bytes to a real Bubble Tea v1 program, the way a terminal
// sends them, and reads back what it delivers as a Key.
func parse(t *testing.T, seqs []string) []Key {
	t.Helper()
	r, w := io.Pipe()
	c := collector{got: make(chan tea.Msg, 64)}
	p := tea.NewProgram(c, tea.WithInput(r), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	done := make(chan struct{})
	go func() { _, _ = p.Run(); close(done) }()
	var out []Key
	for _, s := range seqs {
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		select {
		case m := <-c.got:
			k, ok := KeyOf(m)
			if !ok {
				t.Errorf("%q: Bubble Tea gave %T %v, not a key", s, m, m)
			}
			out = append(out, k)
		case <-time.After(2 * time.Second):
			t.Fatalf("%q: nothing came", s)
		}
	}
	p.Quit()
	w.Close()
	<-done
	return out
}

type keyCase struct {
	name, seq string
	want      Key
}

func runKeyCases(t *testing.T, cases []keyCase) {
	t.Helper()
	var seqs []string
	for _, c := range cases {
		seqs = append(seqs, c.seq)
	}
	got := parse(t, seqs)
	for i, c := range cases {
		g := got[i]
		g.Legacy = false
		if g != c.want {
			t.Errorf("%s %q: got %+v (%s), want %+v (%s)", c.name, c.seq, g, g, c.want, c.want)
		}
	}
}

func r(c rune) Key { return Key{Code: CodeRune, Rune: c} }
func ctrl(c rune) Key {
	return Key{Code: CodeRune, Rune: c, Ctrl: true}
}

// What Terminal.app sends (and Ghostty with no keyboard protocol asked
// for): xterm's legacy bytes, ⌥← ⌥→ as esc b / esc f.
func TestKeysTerminalApp(t *testing.T) {
	runKeyCases(t, []keyCase{
		{"a", "a", r('a')},
		{"⌥←", "\x1bb", Key{Code: CodeRune, Rune: 'b', Alt: true}},
		{"⌥→", "\x1bf", Key{Code: CodeRune, Rune: 'f', Alt: true}},
		{"⇧←", "\x1b[1;2D", Key{Code: CodeLeft, Shift: true}},
		{"⇧→", "\x1b[1;2C", Key{Code: CodeRight, Shift: true}},
		{"⇧↑", "\x1b[1;2A", Key{Code: CodeUp, Shift: true}},
		{"⌃←", "\x1b[1;5D", Key{Code: CodeLeft, Ctrl: true}},
		{"⌃⇧→", "\x1b[1;6C", Key{Code: CodeRight, Ctrl: true, Shift: true}},
		{"⇧⌥←", "\x1b[1;10D", Key{Code: CodeLeft, Shift: true, Alt: true}},
		{"home", "\x1b[H", Key{Code: CodeHome}},
		{"end", "\x1b[F", Key{Code: CodeEnd}},
		{"⌃home", "\x1b[1;5H", Key{Code: CodeHome, Ctrl: true}},
		{"⌃end", "\x1b[1;5F", Key{Code: CodeEnd, Ctrl: true}},
		{"⇧home", "\x1b[1;2H", Key{Code: CodeHome, Shift: true}},
		{"pgup", "\x1b[5~", Key{Code: CodePgUp}},
		{"⇧pgdown", "\x1b[6;2~", Key{Code: CodePgDown, Shift: true}},
		{"⇧tab", "\x1b[Z", Key{Code: CodeTab, Shift: true}},
		{"tab", "\t", Key{Code: CodeTab}},
		{"enter", "\r", Key{Code: CodeEnter}},
		{"backspace", "\x7f", Key{Code: CodeBackspace}},
		{"⌥⌫", "\x1b\x7f", Key{Code: CodeBackspace, Alt: true}},
		{"delete", "\x1b[3~", Key{Code: CodeDelete}},
		{"⌃/", "\x1f", ctrl('/')},
		{"⌃z", "\x1a", ctrl('z')},
		{"⌃y", "\x19", ctrl('y')},
		{"⌃s", "\x13", ctrl('s')},
		{"⌃f", "\x06", ctrl('f')},
		{"⌃g", "\x07", ctrl('g')},
		{"⌃a", "\x01", ctrl('a')},
		{"⌃c", "\x03", ctrl('c')},
		{"⌃x", "\x18", ctrl('x')},
		{"⌃v", "\x16", ctrl('v')},
		{`⌃\`, "\x1c", ctrl('\\')},
		{"paste", "\x1b[200~a\rb\x1b[201~", Key{Code: CodePaste, Text: "a\rb"}},
	})
}

// Ghostty, with no protocol asked for: xterm's legacy keys, plus its
// default ⌥← ⌥→ (esc b, esc f) and ⌘← ⌘→ (^A, ^E) bindings.
func TestKeysGhosttyLegacy(t *testing.T) {
	runKeyCases(t, []keyCase{
		{"⌥←", "\x1bb", Key{Code: CodeRune, Rune: 'b', Alt: true}},
		{"⇧⌥←", "\x1b[1;4D", Key{Code: CodeLeft, Shift: true, Alt: true}},
		{"⌃⇧←", "\x1b[1;6D", Key{Code: CodeLeft, Shift: true, Ctrl: true}},
		{"⌃⇧home", "\x1b[1;6H", Key{Code: CodeHome, Shift: true, Ctrl: true}},
		{"⌘←", "\x01", ctrl('a')},
		{"⌘→", "\x05", ctrl('e')},
		{"esc", "\x1b", Key{Code: CodeEsc}},
	})
}

// The kitty keyboard protocol (Ghostty, kitty, WezTerm once asked):
// Bubble Tea v1 passes these on as unknown CSI sequences.
func TestKeysKitty(t *testing.T) {
	runKeyCases(t, []keyCase{
		{"esc", "\x1b[27u", Key{Code: CodeEsc}},
		{"⌃a", "\x1b[97;5u", ctrl('a')},
		{"⌃⇧z", "\x1b[122;6u", Key{Code: CodeRune, Rune: 'z', Ctrl: true, Shift: true}},
		{"⇧enter", "\x1b[13;2u", Key{Code: CodeEnter, Shift: true}},
		{"⌃/", "\x1b[47;5u", ctrl('/')},
		{"⌃c", "\x1b[99;5u", ctrl('c')},
		{`⌃\`, "\x1b[92;5u", ctrl('\\')},
		{"⌃⌫", "\x1b[127;5u", Key{Code: CodeBackspace, Ctrl: true}},
		{"⌥x", "\x1b[120;3u", Key{Code: CodeRune, Rune: 'x', Alt: true}},
		{"⇧←", "\x1b[1;2D", Key{Code: CodeLeft, Shift: true}},
		{"⌘←", "\x01", ctrl('a')}, // a binding: the legacy byte
	})
}

// xterm's modifyOtherKeys (and tmux's extended keys).
func TestKeysModifyOtherKeys(t *testing.T) {
	runKeyCases(t, []keyCase{
		{"⌃/", "\x1b[27;5;47~", ctrl('/')},
		{"⌃⇧z", "\x1b[27;6;90~", Key{Code: CodeRune, Rune: 'z', Ctrl: true, Shift: true}},
		{"⇧enter", "\x1b[27;2;13~", Key{Code: CodeEnter, Shift: true}},
		{"⌃enter", "\x1b[27;5;13~", Key{Code: CodeEnter, Ctrl: true}},
	})
}

func TestKeyReleaseIgnored(t *testing.T) {
	if _, ok := DecodeCSI([]byte("\x1b[97;5:3u")); ok {
		t.Error("a release is not a press")
	}
	if _, ok := DecodeCSI([]byte("\x1b[?1u")); ok {
		t.Error("a protocol reply is not a key")
	}
}

// Keys that have a legacy form go back to Bubble Tea's, so the rest of
// leet (ctrl+\, ctrl+c) sees them as usual.
func TestKeyTea(t *testing.T) {
	for _, c := range []struct {
		k    Key
		want string
	}{
		{ctrl('\\'), `ctrl+\`}, {ctrl('c'), "ctrl+c"}, {Key{Code: CodeEsc}, "esc"},
		{Key{Code: CodeLeft, Shift: true}, "shift+left"}, {r('x'), "x"}, {ctrl('/'), "ctrl+_"},
	} {
		m, ok := c.k.Tea()
		if !ok || m.String() != c.want {
			t.Errorf("%v: %q %v", c.k, m.String(), ok)
		}
	}
	if _, ok := (Key{Code: CodeEnter, Shift: true}).Tea(); ok {
		t.Error("shift+enter has no legacy form")
	}
}

// Under the kitty protocol a legacy ^A can only be Ghostty's ⌘←.
func TestKittyLegacyBindings(t *testing.T) {
	e, _ := ed(t, "python3", "    abc|")
	e.SetKitty(true)
	e.Key(Key{Code: CodeRune, Rune: 'a', Ctrl: true, Legacy: true})
	want(t, e, "    |abc")
	e.Key(Key{Code: CodeRune, Rune: 'e', Ctrl: true, Legacy: true})
	want(t, e, "    abc|")
	e.Key(ctrl('a')) // CSI 97;5u: select all
	want(t, e, "[    abc|]")
	e.SetKitty(false)
	keys(e, "end")
	e.Key(Key{Code: CodeRune, Rune: 'a', Ctrl: true, Legacy: true})
	want(t, e, "[    abc|]")
}
