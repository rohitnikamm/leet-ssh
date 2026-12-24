package editor

import (
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// tok is what a rune of code is, for its colour.
type tok uint8

const (
	tText tok = iota
	tKeyword
	tType
	tFunc
	tString
	tNumber
	tComment
	tOp
	tPunct
	tConst
	tSelf
	tDeco
	tPreproc
	nToks
)

var tokNames = [nToks]string{"text", "keyword", "type", "func", "string", "number", "comment", "op", "punct", "const", "self", "deco", "preproc"}

// A line's state where it starts and ends: in code, in a block comment
// or in a string that spans lines, and what closes it.
type hlState struct {
	in    tok // tText, tComment or tString
	close string
}

type lineHL struct {
	entry, exit hlState
	exitOK      bool
	toks        []tok
	toksEntry   hlState
	toksOK      bool
}

// highlighter colours lines one at a time. Chroma lexes a line only when
// it is drawn and has changed (or what it starts inside has); a small
// scanner of its own carries comments and strings that span lines from
// one line to the next, so lines above the view are never lexed.
type highlighter struct {
	spec  langSpec
	lexer chroma.Lexer
	lines []lineHL
	upTo  int // lines[:upTo] have a known exit for the text as it is
}

func newHighlighter(s langSpec) *highlighter {
	h := &highlighter{spec: s}
	if s.lexer != "" {
		if l := lexers.Get(s.lexer); l != nil {
			h.lexer = chroma.Coalesce(l)
		}
	}
	return h
}

func (h *highlighter) reset(n int) { h.lines, h.upTo = make([]lineHL, n), 0 }

// splice notes that lines [from, oldTo] were replaced by [from, newTo].
func (h *highlighter) splice(from, oldTo, newTo int) {
	h.upTo = min(h.upTo, max(from, 0))
	if from < 0 || from > len(h.lines) {
		h.lines = nil
		return
	}
	oldTo = min(oldTo, len(h.lines)-1)
	fresh := make([]lineHL, newTo-from+1)
	nl := make([]lineHL, 0, len(h.lines)-(oldTo-from+1)+len(fresh))
	nl = append(nl, h.lines[:from]...)
	nl = append(nl, fresh...)
	if oldTo+1 <= len(h.lines) {
		nl = append(nl, h.lines[oldTo+1:]...)
	}
	h.lines = nl
}

func (h *highlighter) ensure(n int) {
	if len(h.lines) != n {
		h.lines, h.upTo = make([]lineHL, n), 0
	}
}

// entry is the state line i starts in.
func (h *highlighter) entry(lines [][]rune, i int) hlState {
	h.ensure(len(lines))
	if i == 0 {
		return hlState{}
	}
	// Carry the state down from the last line known for this text; lines
	// whose entry did not change keep their scan.
	for j := h.upTo; j < i; j++ {
		st := hlState{}
		if j > 0 {
			st = h.lines[j-1].exit
		}
		h.exitOf(lines, j, st)
	}
	h.upTo = max(h.upTo, i)
	return h.lines[i-1].exit
}

func (h *highlighter) exitOf(lines [][]rune, i int, entry hlState) hlState {
	l := &h.lines[i]
	if l.exitOK && l.entry == entry {
		return l.exit
	}
	_, ex := h.scan(lines[i], entry)
	l.entry, l.exit, l.exitOK = entry, ex, true
	// The lines after may now start differently; they check their entry.
	return ex
}

// tokens is line i's kinds, one per rune.
func (h *highlighter) tokens(lines [][]rune, i int) []tok {
	if i < 0 || i >= len(lines) {
		return nil
	}
	en := h.entry(lines, i)
	l := &h.lines[i]
	if l.toksOK && l.toksEntry == en && len(l.toks) == len(lines[i]) {
		return l.toks
	}
	segs, ex := h.scan(lines[i], en)
	l.entry, l.exit, l.exitOK = en, ex, true
	out := make([]tok, len(lines[i]))
	for _, s := range segs {
		if s.kind != tText {
			for c := s.from; c < s.to; c++ {
				out[c] = s.kind
			}
			continue
		}
		h.lex(lines[i][s.from:s.to], out[s.from:s.to])
	}
	l.toks, l.toksEntry, l.toksOK = out, en, true
	return out
}

type seg struct {
	from, to int
	kind     tok // tText: lex it; else the whole segment is this
}

// scan splits a line into code and the parts of comments and strings
// that span lines, and says what the line ends inside.
func (h *highlighter) scan(l []rune, st hlState) ([]seg, hlState) {
	var segs []seg
	s := h.spec
	i := 0
	codeFrom := 0
	at := func(i int, pre string) bool {
		if pre == "" || i+len([]rune(pre)) > len(l) {
			return false
		}
		for k, r := range []rune(pre) {
			if l[i+k] != r {
				return false
			}
		}
		return true
	}
	if st.in != tText {
		// Inside: up to the closer (or the whole line).
		j := i
		for j < len(l) {
			if st.in == tString && l[j] == '\\' && st.close != "`" {
				j += 2
				continue
			}
			if at(j, st.close) {
				break
			}
			j++
		}
		if j >= len(l) {
			return []seg{{0, len(l), st.in}}, st
		}
		end := j + len([]rune(st.close))
		segs = append(segs, seg{0, end, st.in})
		i, codeFrom = end, end
		st = hlState{}
	}
	for i < len(l) {
		r := l[i]
		// A line comment: the rest is the lexer's.
		lc := false
		for _, p := range s.line {
			if at(i, p) {
				lc = true
			}
		}
		if lc {
			break
		}
		opened := false
		for _, b := range s.block {
			if at(i, b[0]) {
				if k := indexFrom(l, i+len([]rune(b[0])), b[1]); k >= 0 {
					i = k + len([]rune(b[1]))
				} else {
					segs = append(segs, seg{codeFrom, i, tText}, seg{i, len(l), tComment})
					return trimSegs(segs), hlState{tComment, b[1]}
				}
				opened = true
				break
			}
		}
		if opened {
			continue
		}
		for _, m := range s.multi {
			if at(i, m) {
				if k := indexEsc(l, i+len([]rune(m)), m); k >= 0 {
					i = k + len([]rune(m))
				} else {
					segs = append(segs, seg{codeFrom, i, tText}, seg{i, len(l), tString})
					return trimSegs(segs), hlState{tString, m}
				}
				opened = true
				break
			}
		}
		if opened {
			continue
		}
		if strings.ContainsRune(s.quotes, r) && !(r == '\'' && s.noSingle) {
			// A one-line string: skip to its end.
			j := i + 1
			for j < len(l) && l[j] != r {
				if l[j] == '\\' {
					j++
				}
				j++
			}
			i = j + 1
			continue
		}
		i++
	}
	segs = append(segs, seg{codeFrom, len(l), tText})
	return trimSegs(segs), hlState{}
}

func trimSegs(s []seg) []seg {
	out := s[:0]
	for _, x := range s {
		if x.to > x.from {
			out = append(out, x)
		}
	}
	return out
}

func indexFrom(l []rune, from int, pat string) int {
	p := []rune(pat)
	for i := from; i+len(p) <= len(l); i++ {
		if runesEq(l[i:i+len(p)], p) {
			return i
		}
	}
	return -1
}

// indexEsc is indexFrom skipping backslash escapes.
func indexEsc(l []rune, from int, pat string) int {
	p := []rune(pat)
	for i := from; i+len(p) <= len(l); i++ {
		if l[i] == '\\' && pat != "`" {
			i++
			continue
		}
		if runesEq(l[i:i+len(p)], p) {
			return i
		}
	}
	return -1
}

// lex colours code with chroma.
func (h *highlighter) lex(code []rune, out []tok) {
	if h.lexer == nil || len(code) == 0 {
		return
	}
	// Lexers end line comments at a newline: give them one.
	it, err := h.lexer.Tokenise(nil, string(code)+"\n")
	if err != nil {
		return
	}
	c := 0
	for t := it(); t != chroma.EOF; t = it() {
		k := kindOf(t.Type)
		if k == tText && numberRe.MatchString(t.Value) {
			k = tNumber // chroma's Java lexer calls 0 a name
		}
		for range t.Value {
			if c >= len(out) {
				return
			}
			out[c] = k
			c++
		}
	}
}

var numberRe = regexp.MustCompile(`^(0[xXbB][0-9a-fA-F_]+|[0-9][0-9_]*(\.[0-9_]+)?([eE][+-]?[0-9]+)?)[lLuUfFdD]*$`)

func kindOf(t chroma.TokenType) tok {
	switch {
	case t == chroma.KeywordType:
		return tType
	case t == chroma.KeywordConstant:
		return tConst
	case t == chroma.OperatorWord:
		return tKeyword
	case t.InCategory(chroma.Keyword):
		return tKeyword
	case t == chroma.NameFunction || t == chroma.NameFunctionMagic:
		return tFunc
	case t == chroma.NameClass || t == chroma.NameBuiltin || t == chroma.NameException:
		return tType
	case t == chroma.NameBuiltinPseudo:
		return tSelf
	case t == chroma.NameDecorator:
		return tDeco
	case t == chroma.NameConstant:
		return tConst
	case t == chroma.CommentPreproc || t == chroma.CommentPreprocFile:
		return tPreproc
	case t.InCategory(chroma.Comment):
		return tComment
	case t.InSubCategory(chroma.LiteralString):
		return tString
	case t.InSubCategory(chroma.LiteralNumber):
		return tNumber
	case t == chroma.Operator:
		return tOp
	case t == chroma.Punctuation:
		return tPunct
	}
	return tText
}
