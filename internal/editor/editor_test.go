package editor

import (
	"strings"
	"testing"
	"time"
)

func TestBufferReplace(t *testing.T) {
	b := newBuffer("ab\ncd\nef")
	end := b.replace(Pos{0, 1}, Pos{2, 1}, "X\nY")
	if got := b.String(); got != "aX\nYf" {
		t.Fatalf("got %q", got)
	}
	if end != (Pos{1, 1}) {
		t.Errorf("end %v", end)
	}
	if got := b.text(Pos{0, 1}, Pos{1, 1}); got != "X\nY" {
		t.Errorf("text %q", got)
	}
	if got := endOf(Pos{3, 2}, "ab\ncde"); got != (Pos{4, 3}) {
		t.Errorf("endOf %v", got)
	}
	b.replace(Pos{0, 0}, b.end(), "")
	if len(b.lines) != 1 || b.String() != "" {
		t.Errorf("emptied: %q", b.String())
	}
}

func TestTypingAndMoving(t *testing.T) {
	e, _ := ed(t, "python3", "|")
	typ(e, "abc")
	want(t, e, "abc|")
	keys(e, "left", "left")
	typ(e, "X")
	want(t, e, "aX|bc")
	keys(e, "end", "enter")
	typ(e, "line2")
	keys(e, "up")
	want(t, e, "aXbc|\nline2") // the column is kept where it fits
	keys(e, "ctrl+end")
	want(t, e, "aXbc\nline2|")
	keys(e, "ctrl+home")
	want(t, e, "|aXbc\nline2")
	keys(e, "backspace") // nothing before
	keys(e, "delete")
	want(t, e, "|Xbc\nline2")
}

func TestWordJumps(t *testing.T) {
	e, _ := ed(t, "python3", "|foo_bar(baz, 42)  qux")
	keys(e, "ctrl+right")
	want(t, e, "foo_bar|(baz, 42)  qux")
	keys(e, "alt+right", "alt+right")
	want(t, e, "foo_bar(baz|, 42)  qux")
	// Terminal.app and Ghostty send ⌥→ as esc f, ⌥← as esc b.
	e.Key(Key{Code: CodeRune, Rune: 'f', Alt: true})
	want(t, e, "foo_bar(baz,| 42)  qux")
	e.Key(Key{Code: CodeRune, Rune: 'b', Alt: true})
	want(t, e, "foo_bar(baz|, 42)  qux")
	keys(e, "end", "ctrl+left")
	want(t, e, "foo_bar(baz, 42)  |qux")
	keys(e, "ctrl+shift+left")
	want(t, e, "foo_bar(baz, 42[|)  ]qux")
}

func TestHomeGoesToTextThenStart(t *testing.T) {
	e, _ := ed(t, "python3", "    return x|")
	keys(e, "home")
	want(t, e, "    |return x")
	keys(e, "home")
	want(t, e, "|    return x")
	keys(e, "home")
	want(t, e, "    |return x")
}

func TestUndoGroupsWords(t *testing.T) {
	e, c := ed(t, "python3", "|")
	typ(e, "hello world again")
	keys(e, "ctrl+z")
	want(t, e, "hello world|")
	keys(e, "ctrl+z")
	want(t, e, "hello|")
	keys(e, "ctrl+y")
	want(t, e, "hello world|")
	// ctrl+shift+z redoes too (kitty / modifyOtherKeys terminals send it).
	e.Key(Key{Code: CodeRune, Rune: 'z', Ctrl: true, Shift: true})
	want(t, e, "hello world again|")
	keys(e, "ctrl+z", "ctrl+z", "ctrl+z")
	want(t, e, "|")

	// A pause, a move or another kind of edit starts a new step.
	typ(e, "ab")
	c.add(5 * time.Second)
	typ(e, "cd")
	keys(e, "ctrl+z")
	want(t, e, "ab|")
	typ(e, "xy")
	keys(e, "left")
	typ(e, "z")
	keys(e, "ctrl+z")
	want(t, e, "abx|y")

	// Backspaces in a row are one step.
	e2, _ := ed(t, "python3", "one two|")
	keys(e2, "backspace", "backspace", "backspace")
	want(t, e2, "one |")
	keys(e2, "ctrl+z")
	want(t, e2, "one two|")
}

func TestUndoRestoresSelection(t *testing.T) {
	e, _ := ed(t, "python3", "|abc def")
	keys(e, "shift+right", "shift+right", "shift+right")
	typ(e, "X")
	want(t, e, "X| def")
	keys(e, "ctrl+z")
	want(t, e, "[abc|] def")
}

func TestSelection(t *testing.T) {
	e, _ := ed(t, "python3", "ab|cd\nefgh")
	keys(e, "shift+right", "shift+down")
	want(t, e, "ab[cd\nefg|]h")
	keys(e, "left") // an arrow lands on the selection's edge
	want(t, e, "ab|cd\nefgh")
	keys(e, "shift+end")
	want(t, e, "ab[cd|]\nefgh")
	keys(e, "esc")
	want(t, e, "abcd|\nefgh")
	keys(e, "ctrl+a")
	want(t, e, "[abcd\nefgh|]")
	typ(e, "z")
	want(t, e, "z|")
	keys(e, "ctrl+z")
	want(t, e, "[abcd\nefgh|]")
}

func TestClipboard(t *testing.T) {
	var osc []string
	c := newClock()
	o := testOpts("python3", c)
	o.Copy = func(s string) { osc = append(osc, s) }
	e := New("alpha beta\ngamma", o)
	keys(e, "shift+ctrl+right")
	keys(e, "ctrl+c")
	if o.Clipboard != nil || e.o.Clipboard.Text != "alpha" {
		t.Fatalf("clipboard %+v", e.o.Clipboard)
	}
	if len(osc) != 1 || osc[0] != "alpha" {
		t.Errorf("OSC 52 copy %q", osc)
	}
	keys(e, "end")
	keys(e, "ctrl+v")
	want(t, e, "alpha betaalpha|\ngamma")
	keys(e, "ctrl+home", "shift+ctrl+right", "ctrl+x")
	want(t, e, "| betaalpha\ngamma")

	// No selection: ctrl+c copies the line, and it pastes as a line above.
	keys(e, "down", "ctrl+c")
	if e.o.Clipboard.Text != "gamma\n" || !e.o.Clipboard.Lines {
		t.Fatalf("line copy %+v", e.o.Clipboard)
	}
	keys(e, "ctrl+home", "ctrl+v")
	want(t, e, "gamma\n| betaalpha\ngamma")
	keys(e, "ctrl+end", "ctrl+x")
	want(t, e, "gamma\n beta|alpha") // the column is kept

	// The session's clipboard is shared by its editors.
	shared := &Clipboard{}
	a := New("one", Options{Clipboard: shared})
	b := New("", Options{Clipboard: shared})
	keys(a, "ctrl+a", "ctrl+c")
	keys(b, "ctrl+v")
	if b.Text() != "one" {
		t.Errorf("shared clipboard: %q", b.Text())
	}
}

func TestBracketedPaste(t *testing.T) {
	e, _ := ed(t, "python3", "def f():\n    |")
	// Terminals send pasted newlines as \r; no auto-indent, no pairs.
	e.Key(Key{Code: CodePaste, Text: "if x:\r    return (1\r"})
	want(t, e, "def f():\n    if x:\n    return (1\n|")
	keys(e, "ctrl+z")
	want(t, e, "def f():\n    |")
	keys(e, "ctrl+y")
	want(t, e, "def f():\n    if x:\n    return (1\n|")
}

func TestIndentPython(t *testing.T) {
	e, _ := ed(t, "python3", "class S:|")
	if e.Indent() != "    " {
		t.Fatalf("indent %q", e.Indent())
	}
	typ(e, "\ndef f(self):\nreturn 1")
	want(t, e, "class S:\n    def f(self):\n        return 1|")
	keys(e, "enter")
	want(t, e, "class S:\n    def f(self):\n        return 1\n        |")
	keys(e, "backspace") // back a whole level in the indent
	want(t, e, "class S:\n    def f(self):\n        return 1\n    |")
	// A colon in a string or comment opens nothing.
	e2, _ := ed(t, "python3", `x = "a:"|`)
	keys(e2, "enter")
	want(t, e2, "x = \"a:\"\n|")
	// The line left behind loses its trailing spaces.
	e3, _ := ed(t, "python3", "if x:\n    y = 1|")
	keys(e3, "enter", "enter")
	want(t, e3, "if x:\n    y = 1\n\n    |")
}

func TestIndentGoUsesTabs(t *testing.T) {
	e, _ := ed(t, "golang", "func f() {|}")
	if e.Indent() != "\t" {
		t.Fatalf("indent %q", e.Indent())
	}
	keys(e, "enter")
	want(t, e, "func f() {\n\t|\n}")
	typ(e, "if x {\nreturn")
	want(t, e, "func f() {\n\tif x {\n\t\treturn|\n\t}\n}")
	// A closer typed on a blank indented line goes back a level.
	g, _ := ed(t, "golang", "func f() {\n\tx\n\t\t|")
	typ(g, "}")
	want(t, g, "func f() {\n\tx\n\t}|")
}

func TestIndentCLike(t *testing.T) {
	for _, lang := range []string{"java", "cpp", "javascript", "typescript", "csharp", "kotlin", "swift", "rust"} {
		t.Run(lang, func(t *testing.T) {
			e, _ := ed(t, lang, "int f() {|")
			keys(e, "enter")
			want(t, e, "int f() {\n    |")
			typ(e, "g(")
			want(t, e, "int f() {\n    g(|)")
			keys(e, "enter")
			want(t, e, "int f() {\n    g(\n        |\n    )")
			keys(e, "down", "end", "enter")
			typ(e, "}")
			want(t, e, "int f() {\n    g(\n        \n    )\n}|")
		})
	}
}

func TestIndentFromTheFile(t *testing.T) {
	e, _ := ed(t, "python3", "def f():\n  x = 1\n  if x:\n    y = 2|")
	if e.Indent() != "  " {
		t.Fatalf("a 2-space file: indent %q", e.Indent())
	}
	keys(e, "enter")
	want(t, e, "def f():\n  x = 1\n  if x:\n    y = 2\n    |")
	g, _ := ed(t, "golang", "package main\n\nfunc main() {\n}\n")
	if g.Indent() != "\t" {
		t.Errorf("go: %q", g.Indent())
	}
	r, _ := ed(t, "ruby", "")
	if r.Indent() != "  " {
		t.Errorf("ruby: %q", r.Indent())
	}
}

func TestTabAndShiftTab(t *testing.T) {
	e, _ := ed(t, "python3", "a|b")
	keys(e, "tab")
	want(t, e, "a   |b") // to the next stop
	keys(e, "shift+tab")
	want(t, e, "a   |b") // nothing to take off at the line start
	e2, _ := ed(t, "python3", "|x = 1\ny = 2\nz = 3")
	keys(e2, "shift+down", "shift+down", "tab")
	want(t, e2, "[    x = 1\n    y = 2\n|]z = 3")
	keys(e2, "tab")
	want(t, e2, "[        x = 1\n        y = 2\n|]z = 3")
	keys(e2, "shift+tab", "shift+tab", "shift+tab")
	want(t, e2, "[x = 1\ny = 2\n|]z = 3")
	keys(e2, "ctrl+z")
	want(t, e2, "[    x = 1\n    y = 2\n|]z = 3")
	g, _ := ed(t, "golang", "\t\tx|")
	keys(g, "shift+tab")
	want(t, g, "\tx|")
	keys(g, "home", "tab")
	want(t, g, "\t\t|x")
}

func TestBrackets(t *testing.T) {
	e, _ := ed(t, "python3", "x = |")
	typ(e, "f(")
	want(t, e, "x = f(|)")
	typ(e, "a[")
	want(t, e, "x = f(a[|])")
	typ(e, "1]") // types over the closer
	want(t, e, "x = f(a[1]|)")
	typ(e, ")")
	want(t, e, "x = f(a[1])|")
	typ(e, ` + "`)
	want(t, e, `x = f(a[1]) + "|"`)
	typ(e, `hi"`)
	want(t, e, `x = f(a[1]) + "hi"|`)
	// Backspace in an empty pair takes both.
	typ(e, " {")
	want(t, e, `x = f(a[1]) + "hi" {|}`)
	keys(e, "backspace")
	want(t, e, `x = f(a[1]) + "hi" |`)
	// No pair before a word, and no quote pair after one.
	e2, _ := ed(t, "python3", "|abc")
	typ(e2, "(")
	want(t, e2, "(|abc")
	e3, _ := ed(t, "python3", "# don|")
	typ(e3, "'t")
	want(t, e3, "# don't|")
	// Rust's ' is a lifetime, not a quote.
	r, _ := ed(t, "rust", "fn f(x: &|")
	typ(r, "'")
	want(t, r, "fn f(x: &'|")
	// A selection is wrapped.
	w, _ := ed(t, "python3", "|abc")
	keys(w, "shift+end")
	typ(w, "(")
	want(t, w, "([abc|])")
}

func TestComment(t *testing.T) {
	e, _ := ed(t, "python3", "def f():\n    |x = 1\n    y = 2")
	keys(e, "ctrl+/")
	want(t, e, "def f():\n    # |x = 1\n    y = 2")
	keys(e, "ctrl+/")
	want(t, e, "def f():\n    |x = 1\n    y = 2")
	keys(e, "shift+down", "shift+end", "ctrl+/")
	want(t, e, "def f():\n    # [x = 1\n    # y = 2|]")
	keys(e, "ctrl+/")
	want(t, e, "def f():\n    [x = 1\n    y = 2|]")
	// ctrl+/ arrives as ctrl+_ (0x1f) in Terminal.app and Ghostty.
	c, _ := ed(t, "cpp", "int x;|")
	keys(c, "ctrl+_")
	want(t, c, "// int x;|")
}

func TestFind(t *testing.T) {
	e, _ := ed(t, "python3", "|foo = 1\nbar = foo\nFoo = foo + 1")
	keys(e, "ctrl+f")
	typ(e, "foo")
	if n := e.Matches(); n != 4 {
		t.Errorf("smart case: %d matches", n) // lower case finds Foo too
	}
	want(t, e, "[foo|] = 1\nbar = foo\nFoo = foo + 1")
	keys(e, "enter")
	want(t, e, "foo = 1\nbar = [foo|]\nFoo = foo + 1")
	keys(e, "enter", "enter", "enter") // wraps around
	want(t, e, "[foo|] = 1\nbar = foo\nFoo = foo + 1")
	e.Key(Key{Code: CodeEnter, Shift: true}) // shift+enter: back (wraps)
	want(t, e, "foo = 1\nbar = foo\nFoo = [foo|] + 1")
	keys(e, "up")
	want(t, e, "foo = 1\nbar = foo\n[Foo|] = foo + 1")
	typ(e, "X")
	if n := e.Matches(); n != 0 {
		t.Errorf("fooX: %d", n)
	}
	keys(e, "backspace", "esc")
	if e.find != nil {
		t.Fatal("esc should close find")
	}
	keys(e, "esc")
	if e.Selection() != "" {
		t.Error("esc again clears the selection")
	}
	// Upper case in the query matches case.
	e.Find("Foo")
	if n := e.Matches(); n != 1 {
		t.Errorf("Foo: %d", n)
	}
	// Edits update the matches.
	keys(e, "esc", "ctrl+home")
	typ(e, "Foo")
	e.Find("Foo")
	if n := e.Matches(); n != 2 {
		t.Errorf("after an edit: %d", n)
	}
}

func TestGotoLine(t *testing.T) {
	e, _ := ed(t, "python3", "|a\n  b\nc")
	keys(e, "ctrl+g")
	typ(e, "2")
	keys(e, "enter")
	want(t, e, "a\n  |b\nc")
	keys(e, "ctrl+g")
	typ(e, "99")
	keys(e, "enter")
	want(t, e, "a\n  b\n|c")
	keys(e, "ctrl+g")
	typ(e, "1:2")
	keys(e, "enter")
	want(t, e, "a|\n  b\nc")
	keys(e, "ctrl+g")
	typ(e, "3")
	keys(e, "esc")
	want(t, e, "a|\n  b\nc")
}

func TestDuplicateAndDeleteLine(t *testing.T) {
	e, _ := ed(t, "python3", "a|\nb")
	keys(e, "ctrl+d")
	want(t, e, "a\na|\nb")
	keys(e, "ctrl+k")
	want(t, e, "a\nb|")
	keys(e, "ctrl+k")
	want(t, e, "a|")
}

func TestBracketMatch(t *testing.T) {
	e, _ := ed(t, "python3", "f(a, \"(\", [b]|)")
	a, b, ok := e.matchBracket()
	if !ok || a != (Pos{0, 13}) || b != (Pos{0, 1}) {
		t.Errorf("match %v %v %v", a, b, ok)
	}
	keys(e, "left")
	a, b, ok = e.matchBracket()
	if !ok || a != (Pos{0, 12}) || b != (Pos{0, 10}) {
		t.Errorf("inner %v %v %v", a, b, ok)
	}
}

func TestLongLineScrollsSideways(t *testing.T) {
	long := "x = " + strings.Repeat("a", 200)
	e, _ := ed(t, "python3", long+"|")
	e.View(40, 6, true)
	if e.left == 0 {
		t.Fatal("not scrolled")
	}
	x := displayCol(e.buf.lines[0], e.cur.Col) - e.left
	if x < 0 || x >= e.textCols() {
		t.Errorf("cursor at %d of %d", x, e.textCols())
	}
	keys(e, "home")
	e.View(40, 6, true)
	if e.left != 0 {
		t.Errorf("back home: left %d", e.left)
	}
}
