package editor

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Palette is the editor's colours, as #rrggbb ("" leaves the terminal's).
type Palette struct {
	Text, Muted, Faint                  string
	Keyword, Type, Func, String, Number string
	Comment, Const, Op, Punct, Self     string
	Deco, Preproc                       string

	LineNo, LineNoCur string
	CurLine           string // the cursor's line, softly
	Selection         string
	Match, MatchCur   string // find's matches, and the one you are on
	MatchCurText      string
	Bracket           string // the bracket matching the one at the cursor
	Cursor, CursorOn  string // the cursor cell's background and text
	CursorIdle        string // the cursor while the statement has focus

	Key, Accent, Good, Warn string // the bar

	// Bg is the background under everything else when leet paints the
	// theme's own (background = "theme"); empty is the terminal's.
	Bg string
}

type style struct {
	fg, bg       string
	bold, italic bool
	reverse      bool
	underline    bool
}

func (e *Editor) fgOf(t tok) (string, bool, bool) {
	p := e.o.Palette
	switch t {
	case tKeyword:
		return p.Keyword, false, false
	case tType:
		return p.Type, false, false
	case tFunc:
		return p.Func, false, false
	case tString:
		return p.String, false, false
	case tNumber:
		return p.Number, false, false
	case tComment:
		return p.Comment, false, true
	case tOp:
		return p.Op, false, false
	case tPunct:
		return p.Punct, false, false
	case tConst:
		return p.Const, false, false
	case tSelf:
		return p.Self, false, true
	case tDeco:
		return p.Deco, false, false
	case tPreproc:
		return p.Preproc, false, false
	}
	return p.Text, false, false
}

// sgr is the escape sequence that starts style s.
func (e *Editor) sgr(s style) string {
	prof := e.o.Profile
	var parts []string
	if s.bold {
		parts = append(parts, "1")
	}
	if s.italic {
		parts = append(parts, "3")
	}
	if s.underline {
		parts = append(parts, "4")
	}
	if prof == termenv.Ascii {
		if s.reverse || s.bg != "" && (s.bg == e.o.Palette.Selection || s.bg == e.o.Palette.Cursor) {
			parts = append(parts, "7")
		}
	} else {
		if s.reverse {
			parts = append(parts, "7")
		}
		if s.fg != "" {
			if c := prof.Color(s.fg); c != nil {
				if q := c.Sequence(false); q != "" {
					parts = append(parts, q)
				}
			}
		}
		if bg := cmp.Or(s.bg, e.o.Palette.Bg); bg != "" {
			if c := prof.Color(bg); c != nil {
				if q := c.Sequence(true); q != "" {
					parts = append(parts, q)
				}
			}
		}
	}
	if len(parts) == 0 {
		return "\x1b[0m"
	}
	return "\x1b[0;" + strings.Join(parts, ";") + "m"
}

// line builds a row of the screen run by run.
type line struct {
	e    *Editor
	b    strings.Builder
	cur  style
	seq  string
	open bool
	w    int
}

func (l *line) put(s style, text string, w int) {
	if !l.open || s != l.cur {
		if q := l.e.sgrCached(s); !l.open || q != l.seq {
			l.b.WriteString(q)
			l.seq = q
		}
		l.cur, l.open = s, true
	}
	l.b.WriteString(text)
	l.w += w
}

// sgrCached is sgr, remembered per style (the profile and palette are
// fixed until SetLook, which clears it).
func (e *Editor) sgrCached(s style) string {
	if e.sgrs == nil {
		e.sgrs = map[style]string{}
	}
	q, ok := e.sgrs[s]
	if !ok {
		q = e.sgr(s)
		e.sgrs[s] = q
	}
	return q
}

func (l *line) String() string { return l.b.String() + "\x1b[0m" }

func (e *Editor) gutterWidth() int {
	if e.sized && e.w < 24 {
		return 0
	}
	return max(len(strconv.Itoa(len(e.buf.lines))), 2) + 2
}

// View draws the editor in w×h cells: the text and, on the last row, the
// bar (keys, find, go to line, questions). focused draws the cursor.
func (e *Editor) View(w, h int, focused bool) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	w, h = max(w, 1), max(h, 1)
	if !e.sized || w != e.w || h != e.h {
		e.w, e.h, e.sized = w, h, true
		e.ensureVisible(false)
	}
	if e.find != nil && e.find.ver != e.ver {
		e.refind(false)
	}
	key := fmt.Sprint(e.ver, w, h, focused, e.cur, e.anchor != nil, e.top, e.left, e.noteShown(), e.barKey(), e.modified())
	if e.anchor != nil {
		key += fmt.Sprint(*e.anchor)
	}
	if key == e.cache.key {
		return e.cache.out
	}
	rows := e.textRows()
	if h == 1 {
		rows = 1
	}
	out := make([]string, 0, h)
	for y := 0; y < rows; y++ {
		out = append(out, e.row(e.top+y, w, focused))
	}
	if h > 1 {
		out = append(out, e.bar(w, focused))
	}
	s := strings.Join(out, "\n")
	e.cache.key, e.cache.out = key, s
	return s
}

func (e *Editor) row(li, w int, focused bool) string {
	p := e.o.Palette
	l := &line{e: e}
	gw := e.gutterWidth()
	gw = min(gw, w)
	isCur := li == e.cur.Line
	var lineBg string
	if isCur && e.anchor == nil {
		lineBg = p.CurLine
	}
	if li >= len(e.buf.lines) {
		l.put(style{}, strings.Repeat(" ", w), w)
		return l.String()
	}
	if gw > 0 {
		num := strconv.Itoa(li + 1)
		st := style{fg: p.LineNo, bg: lineBg}
		if isCur {
			st.fg = p.LineNoCur
		}
		l.put(st, strings.Repeat(" ", max(gw-1-len(num), 0))+num+" ", gw)
	}
	cols := w - gw
	text := e.buf.lines[li]
	toks := e.hl.tokens(e.buf.lines, li)
	a, b, hasSel := e.sel()

	// What covers each rune, beyond its colour.
	var matches [][2]int // [from, to) on this line
	curMatch := -1
	if f := e.find; f != nil && len(f.query) > 0 {
		n := len(f.query)
		for i, m := range f.matches {
			if m.Line == li {
				if i == f.cur {
					curMatch = len(matches)
				}
				matches = append(matches, [2]int{m.Col, m.Col + n})
			}
		}
	}
	bra := [2]Pos{{-1, -1}, {-1, -1}}
	if x, y, ok := e.matchBracket(); ok && focused {
		bra = [2]Pos{x, y}
	}
	styleAt := func(c int) style {
		fg, bold, italic := p.Text, false, false
		if c < len(toks) {
			fg, bold, italic = e.fgOf(toks[c])
		}
		s := style{fg: fg, bg: lineBg, bold: bold, italic: italic}
		pos := Pos{li, c}
		for i, m := range matches {
			if c >= m[0] && c < m[1] {
				s.bg = p.Match
				if i == curMatch {
					s.bg, s.fg = p.MatchCur, p.MatchCurText
				}
			}
		}
		if (bra[0] == pos || bra[1] == pos) && c < len(text) {
			s.bg, s.bold = p.Bracket, true
		}
		if hasSel && !pos.before(a) && pos.before(b) {
			s.bg = p.Selection
			if curMatch >= 0 && c >= matches[curMatch][0] && c < matches[curMatch][1] {
				s.bg, s.fg = p.MatchCur, p.MatchCurText
			}
		}
		if pos == e.cur {
			if focused {
				s.bg, s.fg = p.Cursor, p.CursorOn
			} else {
				s.bg = p.CursorIdle
			}
		}
		return s
	}

	x := 0 // display column in the line
	for c, r := range text {
		rw := runeWidth(r, x)
		if x+rw <= e.left {
			x += rw
			continue
		}
		if x >= e.left+cols {
			break
		}
		s := styleAt(c)
		vis := rw
		glyph := string(r)
		switch {
		case r == '\t':
			glyph = strings.Repeat(" ", rw)
		case r < 32 || r == 127:
			glyph, s.fg = "·", p.Faint
		}
		if x < e.left {
			// A wide rune cut by the left edge.
			vis = x + rw - e.left
			glyph = strings.Repeat(" ", vis)
		}
		if l.w-gw+vis > cols {
			vis = cols - (l.w - gw)
			glyph = strings.Repeat(" ", vis)
		}
		if r == '\t' && x < e.left {
			glyph = strings.Repeat(" ", vis)
		}
		if r == '\t' && pos2(c, li) == e.cur && focused {
			// The cursor on a tab is one cell, the rest is the tab.
			l.put(s, " ", 1)
			s2 := styleAt(-1)
			s2.bg = lineBg
			if hasSel && !(Pos{li, c}).before(a) && (Pos{li, c}).before(b) {
				s2.bg = p.Selection
			}
			if vis > 1 {
				l.put(s2, strings.Repeat(" ", vis-1), vis-1)
			}
		} else {
			l.put(s, glyph, vis)
		}
		x += rw
	}
	// After the end of the line.
	rest := cols - (l.w - gw)
	if rest > 0 {
		end := Pos{li, len(text)}
		if displayCol(text, len(text)) >= e.left {
			s := style{bg: lineBg}
			if hasSel && !end.before(a) && end.before(b) {
				s.bg = p.Selection // the selection takes the line break
			}
			if end == e.cur {
				if focused {
					s.bg = p.Cursor
				} else {
					s.bg = p.CursorIdle
				}
			}
			l.put(s, " ", 1)
			rest--
		}
		if rest > 0 {
			l.put(style{bg: lineBg}, strings.Repeat(" ", rest), rest)
		}
	}
	return l.String()
}

func pos2(c, li int) Pos { return Pos{li, c} }

func (e *Editor) noteShown() bool { return e.note != "" && e.now().Before(e.noteUntil) }

// barKey changes when the bar would.
func (e *Editor) barKey() string {
	switch {
	case e.ask:
		return "ask"
	case e.gotoIn != nil:
		return "goto" + string(e.gotoIn.text)
	case e.find != nil:
		return fmt.Sprint("find", string(e.find.query), e.find.cur, len(e.find.matches))
	}
	return ""
}

// bar is the last row.
func (e *Editor) bar(w int, focused bool) string {
	p := e.o.Palette
	l := &line{e: e}
	key := style{fg: p.Key, bold: true}
	desc := style{fg: p.Muted}
	faint := style{fg: p.Faint}
	put := func(s style, t string) { l.put(s, t, ansi.StringWidth(t)) }
	var right []func()
	rw := 0
	addRight := func(s style, t string) {
		rw += ansi.StringWidth(t)
		right = append(right, func() { put(s, t) })
	}
	pos := fmt.Sprintf("Ln %d, Col %d", e.cur.Line+1, displayCol(e.buf.lines[e.cur.Line], e.cur.Col)+1)
	switch {
	case e.ask:
		put(style{fg: p.Warn, bold: true}, " ⚠ ")
		put(style{fg: p.Text}, "Changed on disk since you opened it. ")
		for i, h := range []Hint{{"y", "keep mine"}, {"r", "load the disk's"}, {"esc", "later"}} {
			if i > 0 {
				put(faint, " · ")
			}
			put(key, h.Key)
			put(desc, " "+h.Desc)
		}
	case e.gotoIn != nil:
		put(style{fg: p.Accent, bold: true}, " ↧ ")
		put(desc, "Go to line ")
		put(style{fg: p.Text, bold: true}, string(e.gotoIn.text))
		put(style{bg: p.Cursor}, " ")
		put(faint, fmt.Sprintf("   of %d · ", len(e.buf.lines)))
		put(key, "enter")
		put(desc, " go · ")
		put(key, "esc")
		put(desc, " cancel")
	case e.find != nil:
		f := e.find
		put(style{fg: p.Accent, bold: true}, " ⌕ ")
		put(style{fg: p.Text, bold: true}, string(f.query))
		put(style{bg: p.Cursor}, " ")
		switch {
		case len(f.query) == 0:
			put(faint, "  type to find")
		case len(f.matches) == 0:
			put(style{fg: p.Warn}, "  no match")
		default:
			n := f.cur + 1
			if f.cur < 0 {
				n = 0
			}
			put(desc, fmt.Sprintf("  %d of %d", n, len(f.matches)))
		}
		put(faint, "   ")
		for i, h := range []Hint{{"enter", "next"}, {"↑", "previous"}, {"esc", "close"}} {
			if i > 0 {
				put(faint, " · ")
			}
			put(key, h.Key)
			put(desc, " "+h.Desc)
		}
	default:
		if e.noteShown() {
			mark, st := " ✓ ", style{fg: p.Good, bold: true}
			if !e.noteGood {
				mark, st = " · ", style{fg: p.Warn, bold: true}
			}
			put(st, mark)
			put(style{fg: p.Text}, e.note)
			break
		}
		hints := e.o.Hints
		if hints == nil {
			hints = DefaultHints
		}
		put(desc, " ")
		room := w - 1 - ansi.StringWidth(pos) - 6
		for i, h := range hints {
			t := h.Key + " " + h.Desc
			sep := 0
			if i > 0 {
				sep = 3
			}
			if l.w+sep+ansi.StringWidth(t) > room {
				break
			}
			if i > 0 {
				put(faint, " · ")
			}
			put(key, h.Key)
			put(desc, " "+h.Desc)
		}
	}
	if e.modified() {
		addRight(style{fg: p.Warn}, "● ")
	}
	addRight(desc, pos+" ")
	gap := w - l.w - rw
	if gap < 1 {
		// No room for the position: cut the bar.
		s := ansi.Truncate(l.String(), w, "")
		if pad := w - ansi.StringWidth(s); pad > 0 {
			s += strings.Repeat(" ", pad)
		}
		return s
	}
	put(style{}, strings.Repeat(" ", gap))
	for _, f := range right {
		f()
	}
	return l.String()
}
