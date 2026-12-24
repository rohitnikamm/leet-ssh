package editor

import (
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"
)

// Pos is a place in the text: a line and a rune offset in it.
type Pos struct{ Line, Col int }

func (p Pos) before(o Pos) bool { return p.Line < o.Line || p.Line == o.Line && p.Col < o.Col }

func order(a, b Pos) (Pos, Pos) {
	if b.before(a) {
		return b, a
	}
	return a, b
}

// buffer is the text as lines of runes. It always has at least one line.
type buffer struct {
	lines [][]rune
}

func newBuffer(text string) *buffer {
	parts := strings.Split(text, "\n")
	b := &buffer{lines: make([][]rune, len(parts))}
	for i, p := range parts {
		b.lines[i] = []rune(p)
	}
	return b
}

func (b *buffer) String() string {
	var sb strings.Builder
	for i, l := range b.lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(string(l))
	}
	return sb.String()
}

func (b *buffer) clamp(p Pos) Pos {
	p.Line = min(max(p.Line, 0), len(b.lines)-1)
	p.Col = min(max(p.Col, 0), len(b.lines[p.Line]))
	return p
}

func (b *buffer) end() Pos {
	n := len(b.lines) - 1
	return Pos{n, len(b.lines[n])}
}

// text is the text in [from, to).
func (b *buffer) text(from, to Pos) string {
	from, to = order(b.clamp(from), b.clamp(to))
	if from.Line == to.Line {
		return string(b.lines[from.Line][from.Col:to.Col])
	}
	var sb strings.Builder
	sb.WriteString(string(b.lines[from.Line][from.Col:]))
	for l := from.Line + 1; l < to.Line; l++ {
		sb.WriteByte('\n')
		sb.WriteString(string(b.lines[l]))
	}
	sb.WriteByte('\n')
	sb.WriteString(string(b.lines[to.Line][:to.Col]))
	return sb.String()
}

// replace puts s in place of [from, to) and returns where s ends.
func (b *buffer) replace(from, to Pos, s string) Pos {
	from, to = order(b.clamp(from), b.clamp(to))
	head := b.lines[from.Line][:from.Col]
	tail := b.lines[to.Line][to.Col:]
	parts := strings.Split(s, "\n")
	repl := make([][]rune, len(parts))
	for i, p := range parts {
		repl[i] = []rune(p)
	}
	last := len(repl) - 1
	end := Pos{from.Line + last, len(repl[last])}
	if last == 0 {
		end.Col += len(head)
	}
	first := make([]rune, 0, len(head)+len(repl[0]))
	first = append(append(first, head...), repl[0]...)
	repl[0] = first
	repl[last] = append(repl[last], tail...)
	nl := make([][]rune, 0, len(b.lines)-(to.Line-from.Line)+last)
	nl = append(nl, b.lines[:from.Line]...)
	nl = append(nl, repl...)
	nl = append(nl, b.lines[to.Line+1:]...)
	b.lines = nl
	return end
}

// endOf is where s ends when put at p.
func endOf(p Pos, s string) Pos {
	n := strings.Count(s, "\n")
	if n == 0 {
		return Pos{p.Line, p.Col + len([]rune(s))}
	}
	return Pos{p.Line + n, len([]rune(s[strings.LastIndexByte(s, '\n')+1:]))}
}

// Characters, for word jumps and double clicks.
type class int

const (
	clSpace class = iota
	clWord
	clPunct
)

func classOf(r rune) class {
	switch {
	case r == ' ' || r == '\t':
		return clSpace
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return clWord
	}
	return clPunct
}

func isWord(r rune) bool { return classOf(r) == clWord }

// Display columns: a tab goes to the next stop, wide runes take two.

const tabStop = 4

func runeWidth(r rune, col int) int {
	if r == '\t' {
		return tabStop - col%tabStop
	}
	w := runewidth.RuneWidth(r)
	if w < 1 {
		return 1 // control characters show as one cell
	}
	return w
}

// displayCol is the screen column of rune offset col in l.
func displayCol(l []rune, col int) int {
	x := 0
	for i := 0; i < col && i < len(l); i++ {
		x += runeWidth(l[i], x)
	}
	return x
}

// colAt is the rune offset at screen column x in l (the rune covering x;
// past the end, the end).
func colAt(l []rune, x int) int {
	c := 0
	for i, r := range l {
		w := runeWidth(r, c)
		if x < c+w {
			if x-c >= (w+1)/2 && r != '\t' {
				return i + 1 // the right half of a wide rune: after it
			}
			return i
		}
		c += w
	}
	return len(l)
}

func lineWidth(l []rune) int { return displayCol(l, len(l)) }

func leadingIndent(l []rune) []rune {
	n := 0
	for n < len(l) && (l[n] == ' ' || l[n] == '\t') {
		n++
	}
	return l[:n]
}
