package editor

import (
	"strings"
	"testing"
	"time"
)

// dumpLine shows a line's tokens: keyword(def) text( ) func(twoSum) …
func dumpLine(l []rune, toks []tok) string {
	var b strings.Builder
	for i := 0; i < len(l); {
		j := i
		for j < len(l) && toks[j] == toks[i] {
			j++
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(tokNames[toks[i]] + "(" + string(l[i:j]) + ")")
		i = j
	}
	return b.String()
}

// clock is a test clock that moves only when told.
type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock               { return &clock{time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)} }
func testOpts(lang string, c *clock) Options {
	return Options{Lang: lang, Now: c.now, Palette: testPalette}
}

var testPalette = Palette{
	Text: "#eeeeee", Muted: "#999999", Faint: "#555555",
	Keyword: "#c4a7e7", Type: "#9ccfd8", Func: "#ebbcba", String: "#f6c177", Number: "#eb6f92",
	Comment: "#908caa", Const: "#eb6f92", Op: "#bbbbbb", Punct: "#aaaaaa", Self: "#c4a7e7",
	LineNo: "#777777", LineNoCur: "#ebbcba", CurLine: "#26233a", Selection: "#403d52",
	Match: "#524f67", MatchCur: "#f6c177", MatchCurText: "#191724", Bracket: "#524f67",
	Cursor: "#ebbcba", CursorOn: "#191724", CursorIdle: "#524f67",
	Key: "#ebbcba", Accent: "#ebbcba", Good: "#9ccfd8", Warn: "#f6c177",
}

// ed is an editor on src with the cursor at the | in it (removed).
func ed(t *testing.T, lang, src string) (*Editor, *clock) {
	t.Helper()
	c := newClock()
	at := strings.Index(src, "|")
	text := src
	if at >= 0 {
		text = src[:at] + src[at+1:]
	}
	e := New(text, testOpts(lang, c))
	if at >= 0 {
		before := src[:at]
		line := strings.Count(before, "\n")
		col := len([]rune(before[strings.LastIndexByte(before, '\n')+1:]))
		e.SetCursor(Pos{line, col})
	}
	return e, c
}

// show is the text with the cursor as | and the selection in [ ].
func show(e *Editor) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var b strings.Builder
	a, z, has := e.sel()
	for li, l := range e.buf.lines {
		if li > 0 {
			b.WriteByte('\n')
		}
		for c := 0; c <= len(l); c++ {
			p := Pos{li, c}
			if has && p == a {
				b.WriteByte('[')
			}
			if p == e.cur {
				b.WriteByte('|')
			}
			if has && p == z {
				b.WriteByte(']')
			}
			if c < len(l) {
				b.WriteRune(l[c])
			}
		}
	}
	return b.String()
}

// keys presses keys named the way Bubble Tea names them ("ctrl+z",
// "shift+left", "enter").
func keys(e *Editor, names ...string) {
	for _, n := range names {
		k, ok := named(n)
		if !ok {
			panic("no key " + n)
		}
		e.Key(k)
	}
}

// typ types s a rune at a time ("\n" presses enter).
func typ(e *Editor, s string) {
	for _, r := range s {
		if r == '\n' {
			e.Key(Key{Code: CodeEnter})
			continue
		}
		e.Key(Key{Code: CodeRune, Rune: r})
	}
}

func named(n string) (Key, bool) {
	codes := map[string]Code{
		"enter": CodeEnter, "tab": CodeTab, "backspace": CodeBackspace, "delete": CodeDelete, "esc": CodeEsc,
		"up": CodeUp, "down": CodeDown, "left": CodeLeft, "right": CodeRight, "home": CodeHome, "end": CodeEnd,
		"pgup": CodePgUp, "pgdown": CodePgDown,
	}
	var k Key
	rest := n
	for {
		switch {
		case strings.HasPrefix(rest, "ctrl+") && len(rest) > 5:
			k.Ctrl, rest = true, rest[5:]
			continue
		case strings.HasPrefix(rest, "shift+") && len(rest) > 6:
			k.Shift, rest = true, rest[6:]
			continue
		case strings.HasPrefix(rest, "alt+") && len(rest) > 4:
			k.Alt, rest = true, rest[4:]
			continue
		}
		break
	}
	if c, ok := codes[rest]; ok {
		k.Code = c
		return k, true
	}
	if (k.Ctrl || k.Alt) && len([]rune(rest)) == 1 {
		k.Code, k.Rune = CodeRune, []rune(rest)[0]
		return k, true
	}
	return Key{}, false
}

func want(t *testing.T, e *Editor, w string) {
	t.Helper()
	if got := show(e); got != w {
		t.Errorf("got\n%s\nwant\n%s", got, w)
	}
}
