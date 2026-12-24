package editor

import (
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"
)

// Editor is leet's own editor: modeless, drawn by leet (no pty), for one
// file. Its methods are safe to call from several goroutines (a dropped
// session saves it from another one).
type Editor struct {
	mu sync.Mutex

	path string
	lang string
	spec langSpec
	unit string // one level of indent

	buf    *buffer
	cur    Pos
	anchor *Pos // the other end of the selection; nil: none
	want   int  // the display column up/down aim for; -1: the cursor's

	top, left int // first line and display column shown
	w, h      int // the last size drawn
	sized     bool

	hist    history
	savedID int
	disk    disk
	crlf    bool
	closed  bool

	hl  *highlighter
	ver int // bumps with every change to the text

	find   *finder
	gotoIn *lineInput
	ask    bool // the file changed on disk: keep mine or load it?

	note      string
	noteGood  bool
	noteUntil time.Time

	o     Options
	mouse mouseState
	kitty bool // the terminal speaks the kitty keyboard protocol to us

	cache struct {
		key string
		out string
	}
	sgrs map[style]string
}

// Options are the editor's surroundings.
type Options struct {
	Lang      string          // LeetCode language slug: python3, cpp, golang …
	Palette   Palette         // colours
	Profile   termenv.Profile // the terminal's colours
	Clipboard *Clipboard      // shared by the session's editors; nil: the editor's own
	Copy      func(string)    // also copy to the system clipboard (OSC 52); may be nil
	Now       func() time.Time
	Hints     []Hint // the bar's keys; nil: the usual ones
}

// Hint is one key in the bar: "ctrl+s" "save".
type Hint struct{ Key, Desc string }

// DefaultHints are the bar's keys.
var DefaultHints = []Hint{
	{"ctrl+s", "save"}, {"ctrl+z", "undo"}, {"ctrl+f", "find"},
	{`ctrl+\ r`, "run"}, {`ctrl+\ s`, "submit"}, {`ctrl+\ ?`, "keys"},
}

// Clipboard is what ctrl+c and ctrl+x copied. Lines is set when whole
// lines were copied (no selection): they paste as lines.
type Clipboard struct {
	Text  string
	Lines bool
}

// New is an editor on text, not tied to a file (Open reads one).
func New(text string, o Options) *Editor {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Clipboard == nil {
		o.Clipboard = &Clipboard{}
	}
	e := &Editor{lang: o.Lang, spec: specFor(o.Lang), o: o, want: -1}
	e.setText(text)
	return e
}

func (e *Editor) now() time.Time { return e.o.Now() }

func (e *Editor) setText(text string) {
	e.crlf = strings.Contains(text, "\r\n")
	if e.crlf {
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	e.buf = newBuffer(text)
	e.unit = detectIndent(e.buf.lines, e.spec.indent)
	e.hl = newHighlighter(e.spec)
	e.hl.reset(len(e.buf.lines))
	e.ver++
}

// Text is the editor's text.
func (e *Editor) Text() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.contents()
}

func (e *Editor) contents() string {
	s := e.buf.String()
	if e.crlf {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	return s
}

// Cursor is where the cursor is (line and rune offset, from 0).
func (e *Editor) Cursor() Pos {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cur
}

// SetCursor moves the cursor (tests, and leet putting you on a line).
func (e *Editor) SetCursor(p Pos) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cur, e.anchor = e.buf.clamp(p), nil
	e.afterMove(true)
}

// Selection is the selected text ("" for none).
func (e *Editor) Selection() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a, b, ok := e.sel(); ok {
		return e.buf.text(a, b)
	}
	return ""
}

// Indent is one level of indent in this file.
func (e *Editor) Indent() string { return e.unit }

// SetKitty says whether keys come in the kitty keyboard protocol: then a
// legacy ^A, ^E or ^U can only be Ghostty's ⌘← ⌘→ ⌘⌫, not ctrl.
func (e *Editor) SetKitty(on bool) {
	e.mu.Lock()
	e.kitty = on
	e.mu.Unlock()
}

// Modified reports whether there are changes not saved.
func (e *Editor) Modified() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.modified()
}

func (e *Editor) modified() bool { return e.hist.top() != e.savedID }

// Asking reports whether the editor is asking what to do about the file
// having changed on disk.
func (e *Editor) Asking() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ask
}

// changed notes that lines [from, oldTo] became [from, newTo].
func (e *Editor) changed(from, oldTo, newTo int) {
	e.ver++
	e.hl.splice(from, oldTo, newTo)
}

// sel is the selection in order; ok is false when there is none.
func (e *Editor) sel() (Pos, Pos, bool) {
	if e.anchor == nil || *e.anchor == e.cur {
		return e.cur, e.cur, false
	}
	a, b := order(*e.anchor, e.cur)
	return a, b, true
}

func (e *Editor) setNote(s string, good bool) tea.Cmd {
	e.note, e.noteGood = s, good
	e.noteUntil = e.now().Add(2 * time.Second)
	return tea.Tick(2*time.Second+50*time.Millisecond, func(time.Time) tea.Msg { return noteMsg{} })
}

// noteMsg redraws the bar once a note has had its time.
type noteMsg struct{}

// Key handles a key press.
func (e *Editor) Key(k Key) tea.Cmd {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch {
	case e.ask:
		return e.askKey(k)
	case e.gotoIn != nil:
		return e.gotoKey(k)
	case e.find != nil:
		if cmd, ok := e.findKey(k); ok {
			return cmd
		}
	}
	return e.key(k)
}

func (e *Editor) key(k Key) tea.Cmd {
	if e.kitty && k.Legacy && k.Ctrl && !k.Alt {
		// Ghostty's ⌘← ⌘→ ⌘⌫ send ^A ^E ^U as text, even under the
		// kitty protocol, where a real ctrl+a comes as CSI 97;5u.
		switch k.Rune {
		case 'a':
			k = Key{Code: CodeHome}
		case 'e':
			k = Key{Code: CodeEnd}
		case 'u':
			e.deleteTo(Pos{e.cur.Line, 0})
			return nil
		}
	}
	switch k.Code {
	case CodePaste:
		e.paste(k.Text, false)
		return nil
	case CodeText:
		if k.Alt || k.Ctrl {
			return nil
		}
		e.typeText(k.Text)
		return nil
	case CodeRune:
		switch {
		case k.Ctrl:
			return e.ctrlKey(k)
		case k.Alt:
			return e.altKey(k)
		case k.Super:
			return nil
		}
		e.typeRune(k.Rune)
		return nil
	case CodeEnter:
		e.newline()
	case CodeTab:
		if k.Shift {
			e.dedent()
		} else {
			e.tab()
		}
	case CodeBackspace:
		if k.Ctrl || k.Alt {
			e.deleteWord(-1)
		} else {
			e.backspace()
		}
	case CodeDelete:
		if k.Ctrl || k.Alt {
			e.deleteWord(1)
		} else {
			e.deleteForward()
		}
	case CodeEsc:
		e.anchor = nil
	case CodeLeft, CodeRight, CodeUp, CodeDown, CodeHome, CodeEnd, CodePgUp, CodePgDown:
		e.move(k)
	}
	return nil
}

func (e *Editor) ctrlKey(k Key) tea.Cmd {
	switch k.Rune {
	case 'a':
		e.selectAll()
	case 'c':
		return e.copy(false)
	case 'x':
		return e.copy(true)
	case 'v':
		c := e.o.Clipboard
		if c.Text == "" {
			return e.setNote("Nothing copied yet", false)
		}
		if c.Lines && e.anchor == nil {
			e.pasteLines(c.Text)
		} else {
			e.paste(c.Text, false)
		}
	case 'z':
		if k.Shift {
			e.redoNote()
		} else if !e.undo() {
			return e.setNote("Nothing to undo", false)
		}
	case 'y':
		return e.redoNote()
	case 's':
		return e.saveNote()
	case 'f':
		e.openFind()
	case 'g':
		e.gotoIn = &lineInput{}
	case '/', '_', '7':
		e.toggleComment()
	case 'e':
		e.move(Key{Code: CodeEnd, Shift: k.Shift})
	case 'd':
		e.duplicate()
	case 'k':
		e.deleteLines()
	}
	return nil
}

func (e *Editor) redoNote() tea.Cmd {
	if !e.redo() {
		return e.setNote("Nothing to redo", false)
	}
	return nil
}

func (e *Editor) altKey(k Key) tea.Cmd {
	// Terminal.app and Ghostty send ⌥← ⌥→ as esc b, esc f.
	switch k.Rune {
	case 'b', 'B':
		e.move(Key{Code: CodeLeft, Ctrl: true, Shift: k.Shift || k.Rune == 'B'})
	case 'f', 'F':
		e.move(Key{Code: CodeRight, Ctrl: true, Shift: k.Shift || k.Rune == 'F'})
	case 'd':
		e.deleteWord(1)
	}
	return nil
}

// ---- moving ---------------------------------------------------------------

func (e *Editor) move(k Key) {
	from := e.cur
	if a, b, ok := e.sel(); ok && !k.Shift {
		// An arrow with a selection lands on its edge.
		switch k.Code {
		case CodeLeft:
			e.cur, e.anchor, e.want = a, nil, -1
			e.afterMove(true)
			return
		case CodeRight:
			e.cur, e.anchor, e.want = b, nil, -1
			e.afterMove(true)
			return
		}
	}
	rows := max(e.textRows()-1, 1)
	keepWant := false
	switch k.Code {
	case CodeLeft:
		if k.Ctrl || k.Alt {
			e.cur = e.wordLeft(e.cur)
		} else {
			e.cur = e.left1(e.cur)
		}
	case CodeRight:
		if k.Ctrl || k.Alt {
			e.cur = e.wordRight(e.cur)
		} else {
			e.cur = e.right1(e.cur)
		}
	case CodeUp, CodeDown, CodePgUp, CodePgDown:
		if k.Ctrl && (k.Code == CodeUp || k.Code == CodeDown) && !k.Shift {
			// ctrl+↑↓ scroll the view, the cursor stays.
			d := 1
			if k.Code == CodeUp {
				d = -1
			}
			e.scrollBy(d)
			e.keepCursorInView()
			return
		}
		n := 1
		if k.Code == CodePgUp || k.Code == CodePgDown {
			n = rows
		}
		if k.Code == CodeUp || k.Code == CodePgUp {
			n = -n
		}
		if e.want < 0 {
			e.want = displayCol(e.buf.lines[e.cur.Line], e.cur.Col)
		}
		line := e.cur.Line + n
		switch {
		case line < 0:
			e.cur = Pos{0, 0}
		case line >= len(e.buf.lines):
			e.cur = e.buf.end()
		default:
			e.cur = Pos{line, colAt(e.buf.lines[line], e.want)}
			keepWant = true
		}
		if k.Code == CodePgUp || k.Code == CodePgDown {
			e.scrollBy(n)
		}
	case CodeHome:
		if k.Ctrl {
			e.cur = Pos{0, 0}
		} else {
			// First the line's text, then its very start.
			ind := len(leadingIndent(e.buf.lines[e.cur.Line]))
			if e.cur.Col == ind {
				ind = 0
			}
			e.cur.Col = ind
		}
	case CodeEnd:
		if k.Ctrl {
			e.cur = e.buf.end()
		} else {
			e.cur.Col = len(e.buf.lines[e.cur.Line])
		}
	}
	if k.Shift {
		if e.anchor == nil {
			a := from
			e.anchor = &a
		}
	} else {
		e.anchor = nil
	}
	if !keepWant {
		e.want = -1
	}
	e.afterMove(false)
}

func (e *Editor) left1(p Pos) Pos {
	if p.Col > 0 {
		return Pos{p.Line, p.Col - 1}
	}
	if p.Line > 0 {
		return Pos{p.Line - 1, len(e.buf.lines[p.Line-1])}
	}
	return p
}

func (e *Editor) right1(p Pos) Pos {
	if p.Col < len(e.buf.lines[p.Line]) {
		return Pos{p.Line, p.Col + 1}
	}
	if p.Line+1 < len(e.buf.lines) {
		return Pos{p.Line + 1, 0}
	}
	return p
}

// wordLeft is the start of the word before p (over spaces first).
func (e *Editor) wordLeft(p Pos) Pos {
	l := e.buf.lines[p.Line]
	if p.Col == 0 {
		return e.left1(p)
	}
	c := p.Col
	for c > 0 && classOf(l[c-1]) == clSpace {
		c--
	}
	if c == 0 {
		return Pos{p.Line, 0}
	}
	k := classOf(l[c-1])
	for c > 0 && classOf(l[c-1]) == k {
		c--
	}
	return Pos{p.Line, c}
}

// wordRight is the end of the word after p.
func (e *Editor) wordRight(p Pos) Pos {
	l := e.buf.lines[p.Line]
	if p.Col >= len(l) {
		return e.right1(p)
	}
	c := p.Col
	for c < len(l) && classOf(l[c]) == clSpace {
		c++
	}
	if c == len(l) {
		return Pos{p.Line, c}
	}
	k := classOf(l[c])
	for c < len(l) && classOf(l[c]) == k {
		c++
	}
	return Pos{p.Line, c}
}

func (e *Editor) selectAll() {
	a := Pos{0, 0}
	e.anchor = &a
	e.cur = e.buf.end()
	e.afterMove(false)
}

// afterMove keeps the cursor in view; undo also lands the view on it.
func (e *Editor) afterMove(center bool) {
	e.cur = e.buf.clamp(e.cur)
	if e.anchor != nil {
		a := e.buf.clamp(*e.anchor)
		e.anchor = &a
	}
	e.ensureVisible(center)
}

func (e *Editor) textRows() int {
	if !e.sized {
		return 20
	}
	return max(e.h-1, 1)
}

func (e *Editor) textCols() int {
	if !e.sized {
		return 80
	}
	return max(e.w-e.gutterWidth(), 1)
}

// scrollOff is how many lines are kept above and below the cursor.
func (e *Editor) scrollOff() int { return min(3, max(e.textRows()/5, 0)) }

func (e *Editor) ensureVisible(center bool) {
	rows := e.textRows()
	off := e.scrollOff()
	n := len(e.buf.lines)
	if center && (e.cur.Line < e.top || e.cur.Line >= e.top+rows) {
		e.top = e.cur.Line - rows/3
	}
	if e.cur.Line < e.top+off {
		e.top = e.cur.Line - off
	}
	if e.cur.Line > e.top+rows-1-off {
		e.top = e.cur.Line - rows + 1 + off
	}
	e.top = min(max(e.top, 0), max(n-1, 0))
	if n > rows && e.top > n-rows {
		// Do not scroll past the end unless the cursor needs it.
		e.top = max(min(e.top, n-rows), 0)
	}
	cols := e.textCols()
	x := displayCol(e.buf.lines[e.cur.Line], e.cur.Col)
	margin := min(4, cols/4)
	if x < e.left+margin {
		e.left = max(x-margin, 0)
	}
	if x > e.left+cols-1-margin {
		e.left = x - cols + 1 + margin
	}
	if x < cols-margin {
		e.left = 0 // lines that fit are never scrolled
	}
	e.left = max(e.left, 0)
}

// keepCursorInView moves the cursor onto the view after it scrolled.
func (e *Editor) keepCursorInView() {
	rows := e.textRows()
	if e.cur.Line < e.top {
		e.cur.Line = e.top
	} else if e.cur.Line >= e.top+rows {
		e.cur.Line = e.top + rows - 1
	}
	e.cur = e.buf.clamp(e.cur)
}

func (e *Editor) scrollBy(d int) {
	n := len(e.buf.lines)
	e.top = min(max(e.top+d, 0), max(n-e.textRows(), 0))
}

// Scroll moves the view by d lines (the wheel); the cursor stays put.
func (e *Editor) Scroll(d int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scrollBy(d)
}

// ---- typing ---------------------------------------------------------------

// replaceSel deletes the selection (if any) inside the open step.
func (e *Editor) replaceSel() {
	if a, b, ok := e.sel(); ok {
		e.cur = e.edit(a, b, "")
	}
	e.anchor = nil
}

func (e *Editor) typeRune(r rune) {
	l := e.buf.lines[e.cur.Line]
	_, _, hasSel := e.sel()
	var next, prev rune
	if e.cur.Col < len(l) {
		next = l[e.cur.Col]
	}
	if e.cur.Col > 0 {
		prev = l[e.cur.Col-1]
	}
	// Typing over a closer that is already there.
	if !hasSel && next == r && (isCloser(r) || r == '"' || r == '\'' || r == '`') && e.ownCloser(r) {
		e.cur.Col++
		e.want = -1
		e.ensureVisible(false)
		return
	}
	// Typing is undone a word at a time: a space after a word starts a step.
	merge := !(r == ' ' || r == '\t') || prev == ' ' || prev == '\t'
	e.begin("type", merge)
	if hasSel && pairs[r] != 0 && (isOpener(r) || e.quotes(r)) {
		// Wrap the selection.
		a, b, _ := e.sel()
		inner := e.buf.text(a, b)
		e.edit(a, b, string(r)+inner+string(pairs[r]))
		e.anchor = &Pos{a.Line, a.Col + 1}
		e.cur = endOf(Pos{a.Line, a.Col + 1}, inner)
		e.commit()
		e.afterMove(false)
		return
	}
	e.replaceSel()
	l = e.buf.lines[e.cur.Line]
	if isCloser(r) && allSpace(l[:e.cur.Col]) && e.cur.Col > 0 {
		// A closer on a blank line goes back a level.
		ind := dedentOnce(l[:e.cur.Col], e.unit)
		e.edit(Pos{e.cur.Line, 0}, e.cur, ind)
		e.cur = Pos{e.cur.Line, len([]rune(ind))}
	}
	s := string(r)
	after := 0
	if closer, ok := pairs[r]; ok && e.shouldPair(r) {
		s += string(closer)
		after = 1
	}
	end := e.edit(e.cur, e.cur, s)
	e.cur = Pos{end.Line, end.Col - after}
	e.want = -1
	e.commit()
	e.afterMove(false)
}

// ownCloser: the closer at the cursor is one to type over (light touch:
// any matching closer straight after the cursor; quotes only when the
// string would otherwise be left open).
func (e *Editor) ownCloser(r rune) bool {
	if isCloser(r) {
		return true
	}
	l := e.buf.lines[e.cur.Line]
	n := 0
	for _, c := range l {
		if c == r {
			n++
		}
	}
	return n%2 == 0
}

func (e *Editor) quotes(r rune) bool {
	if r == '\'' && e.spec.noSingle {
		return false
	}
	return strings.ContainsRune(e.spec.quotes, r)
}

// shouldPair: auto-close only where nothing would be swallowed.
func (e *Editor) shouldPair(r rune) bool {
	l := e.buf.lines[e.cur.Line]
	var next, prev rune
	if e.cur.Col < len(l) {
		next = l[e.cur.Col]
	}
	if e.cur.Col > 0 {
		prev = l[e.cur.Col-1]
	}
	if next != 0 && !(next == ' ' || next == '\t' || isCloser(next) || next == ',' || next == ';' || next == ':') {
		return false
	}
	if isOpener(r) {
		return true
	}
	if !e.quotes(r) {
		return false
	}
	// No pair after a word (don't, it's) or inside a string or comment.
	if isWord(prev) || prev == r || prev == '\\' {
		return false
	}
	return !e.inStringOrComment(e.cur)
}

// inStringOrComment uses the highlighting to tell.
func (e *Editor) inStringOrComment(p Pos) bool {
	toks := e.hl.tokens(e.buf.lines, p.Line)
	if p.Col > 0 && p.Col-1 < len(toks) {
		t := toks[p.Col-1]
		return t == tComment || t == tString && !e.closesString(p)
	}
	return false
}

// closesString: the rune before p ends a string ("abc"|).
func (e *Editor) closesString(p Pos) bool {
	l := e.buf.lines[p.Line]
	if p.Col == 0 {
		return false
	}
	return strings.ContainsRune(e.spec.quotes+"`", l[p.Col-1])
}

func (e *Editor) typeText(s string) {
	e.begin("type", false)
	e.replaceSel()
	e.cur = e.edit(e.cur, e.cur, s)
	e.want = -1
	e.commit()
	e.afterMove(false)
}

// paste puts text in as one step, as it is: no indent, no pairs.
func (e *Editor) paste(s string, _ bool) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if s == "" {
		return
	}
	e.begin("", false)
	e.replaceSel()
	e.cur = e.edit(e.cur, e.cur, s)
	e.want = -1
	e.commit()
	e.afterMove(false)
}

// pasteLines puts copied lines above the cursor's line.
func (e *Editor) pasteLines(s string) {
	e.begin("", false)
	at := Pos{e.cur.Line, 0}
	e.edit(at, at, s)
	e.cur = Pos{e.cur.Line + strings.Count(s, "\n"), e.cur.Col}
	e.commit()
	e.afterMove(false)
}

func (e *Editor) newline() {
	e.begin("", false)
	e.replaceSel()
	l := e.buf.lines[e.cur.Line]
	ind := string(leadingIndent(l))
	if e.cur.Col < len([]rune(ind)) {
		ind = string(l[:e.cur.Col])
	}
	before := strings.TrimRight(string(l[:e.cur.Col]), " \t")
	var last rune
	if r := []rune(before); len(r) > 0 {
		last = r[len(r)-1]
	}
	var next rune
	if e.cur.Col < len(l) {
		next = l[e.cur.Col]
	}
	open := isOpener(last) || (e.spec.colon && last == ':' && !e.inStringOrComment(Pos{e.cur.Line, len([]rune(before))}))
	// Spaces left at the end of the line go.
	trimFrom := Pos{e.cur.Line, len([]rune(before))}
	if allSpace(l[:e.cur.Col]) {
		trimFrom = Pos{e.cur.Line, 0}
	}
	rest := strings.TrimLeft(string(l[e.cur.Col:]), " \t")
	restStart := Pos{e.cur.Line, len(l) - len([]rune(rest))}
	switch {
	case open && isOpener(last) && next == pairs[last]:
		// {|} becomes three lines with the cursor in the middle.
		s := "\n" + ind + e.unit + "\n" + ind
		e.edit(trimFrom, restStart, s)
		e.cur = Pos{trimFrom.Line + 1, len([]rune(ind + e.unit))}
	case open:
		e.edit(trimFrom, restStart, "\n"+ind+e.unit)
		e.cur = Pos{trimFrom.Line + 1, len([]rune(ind + e.unit))}
	default:
		e.edit(trimFrom, restStart, "\n"+ind)
		e.cur = Pos{trimFrom.Line + 1, len([]rune(ind))}
	}
	e.want = -1
	e.commit()
	e.afterMove(false)
}

// tab indents the selected lines, or puts one level of indent at the
// cursor (to the next stop, for spaces).
func (e *Editor) tab() {
	if a, b, ok := e.sel(); ok && (a.Line != b.Line || a.Col == 0 && b.Col == len(e.buf.lines[b.Line])) {
		e.indentLines(1)
		return
	}
	e.begin("", false)
	e.replaceSel()
	s := e.unit
	if s != "\t" {
		x := displayCol(e.buf.lines[e.cur.Line], e.cur.Col)
		w := len(s)
		s = strings.Repeat(" ", w-x%w)
	}
	e.cur = e.edit(e.cur, e.cur, s)
	e.want = -1
	e.commit()
	e.afterMove(false)
}

func (e *Editor) dedent() { e.indentLines(-1) }

// selLines is the lines the selection touches (the cursor's line with
// none); a selection ending at a line's start leaves that line out.
func (e *Editor) selLines() (int, int) {
	a, b, ok := e.sel()
	if !ok {
		return e.cur.Line, e.cur.Line
	}
	last := b.Line
	if b.Col == 0 && b.Line > a.Line {
		last--
	}
	return a.Line, last
}

func (e *Editor) indentLines(d int) {
	first, last := e.selLines()
	e.begin("", false)
	shift := map[int]int{}
	for i := first; i <= last; i++ {
		l := e.buf.lines[i]
		if d > 0 {
			if len(l) == 0 {
				continue
			}
			e.edit(Pos{i, 0}, Pos{i, 0}, e.unit)
			shift[i] = len([]rune(e.unit))
			continue
		}
		ind := leadingIndent(l)
		nw := dedentOnce(ind, e.unit)
		if len([]rune(nw)) != len(ind) {
			e.edit(Pos{i, 0}, Pos{i, len(ind)}, nw)
			shift[i] = len([]rune(nw)) - len(ind)
		}
	}
	move := func(p Pos) Pos {
		if s, ok := shift[p.Line]; ok && (s < 0 || p.Col > 0) {
			p.Col = max(p.Col+s, 0)
		}
		return p
	}
	if e.anchor != nil {
		a := move(*e.anchor)
		e.anchor = &a
	}
	e.cur = move(e.cur)
	e.commit()
	e.afterMove(false)
}

// dedentOnce is ind with one level taken off.
func dedentOnce(ind []rune, unit string) string {
	s := string(ind)
	switch {
	case strings.HasSuffix(s, "\t"):
		return s[:len(s)-1]
	case strings.HasSuffix(s, unit):
		return s[:len(s)-len(unit)]
	}
	// Spaces short of a level: back to the previous stop.
	w := max(len(unit), 1)
	n := len(s) - len(strings.TrimRight(s, " "))
	cut := n % w
	if cut == 0 {
		cut = min(w, n)
	}
	return s[:len(s)-cut]
}

func (e *Editor) backspace() {
	if _, _, ok := e.sel(); ok {
		e.begin("", false)
		e.replaceSel()
		e.commit()
		e.afterMove(false)
		return
	}
	if e.cur == (Pos{}) {
		return
	}
	e.begin("delete", true)
	l := e.buf.lines[e.cur.Line]
	c := e.cur.Col
	switch {
	case c > 0 && c < len(l) && pairs[l[c-1]] == l[c] && pairs[l[c-1]] != 0:
		// An empty pair goes as one.
		e.edit(Pos{e.cur.Line, c - 1}, Pos{e.cur.Line, c + 1}, "")
		e.cur.Col--
	case c > 0 && allSpace(l[:c]) && e.unit != "\t" && l[c-1] == ' ':
		// In the indent, back a whole level.
		nw := dedentOnce(l[:c], e.unit)
		e.edit(Pos{e.cur.Line, 0}, e.cur, nw)
		e.cur.Col = len([]rune(nw))
	default:
		from := e.left1(e.cur)
		e.edit(from, e.cur, "")
		e.cur = from
	}
	e.want = -1
	e.commit()
	e.afterMove(false)
}

func (e *Editor) deleteForward() {
	if _, _, ok := e.sel(); ok {
		e.begin("", false)
		e.replaceSel()
		e.commit()
		e.afterMove(false)
		return
	}
	to := e.right1(e.cur)
	if to == e.cur {
		return
	}
	e.begin("", false)
	e.edit(e.cur, to, "")
	e.commit()
	e.afterMove(false)
}

func (e *Editor) deleteWord(dir int) {
	if _, _, ok := e.sel(); ok {
		e.backspace()
		return
	}
	to := e.wordLeft(e.cur)
	if dir > 0 {
		to = e.wordRight(e.cur)
	}
	e.deleteTo(to)
}

func (e *Editor) deleteTo(to Pos) {
	if to == e.cur {
		return
	}
	e.begin("", false)
	a, _ := order(to, e.cur)
	e.edit(to, e.cur, "")
	e.cur, e.anchor = a, nil
	e.commit()
	e.afterMove(false)
}

// duplicate copies the cursor's line (or the selected lines) below.
func (e *Editor) duplicate() {
	first, last := e.selLines()
	text := e.buf.text(Pos{first, 0}, Pos{last, len(e.buf.lines[last])})
	e.begin("", false)
	end := Pos{last, len(e.buf.lines[last])}
	e.edit(end, end, "\n"+text)
	n := last - first + 1
	e.cur.Line += n
	if e.anchor != nil {
		e.anchor.Line += n
	}
	e.commit()
	e.afterMove(false)
}

// deleteLines takes out the cursor's line (or the selected lines).
func (e *Editor) deleteLines() {
	first, last := e.selLines()
	e.begin("", false)
	switch {
	case last+1 < len(e.buf.lines):
		e.edit(Pos{first, 0}, Pos{last + 1, 0}, "")
	case first > 0:
		e.edit(Pos{first - 1, len(e.buf.lines[first-1])}, Pos{last, len(e.buf.lines[last])}, "")
		first--
	default:
		e.edit(Pos{first, 0}, Pos{last, len(e.buf.lines[last])}, "")
	}
	e.cur, e.anchor = Pos{first, e.cur.Col}, nil
	e.commit()
	e.afterMove(false)
}

// toggleComment comments the lines out, or back in when all are.
func (e *Editor) toggleComment() {
	first, last := e.selLines()
	pre := e.spec.commentPrefix()
	all, minInd := true, -1
	for i := first; i <= last; i++ {
		l := e.buf.lines[i]
		if allSpace(l) {
			continue
		}
		ind := len(leadingIndent(l))
		if minInd < 0 || ind < minInd {
			minInd = ind
		}
		if !strings.HasPrefix(string(l[ind:]), pre) {
			all = false
		}
	}
	if minInd < 0 {
		return
	}
	e.begin("", false)
	shift := map[int]int{}
	for i := first; i <= last; i++ {
		l := e.buf.lines[i]
		if allSpace(l) {
			continue
		}
		if all {
			ind := len(leadingIndent(l))
			n := len([]rune(pre))
			if ind+n < len(l) && l[ind+n] == ' ' {
				n++
			}
			e.edit(Pos{i, ind}, Pos{i, ind + n}, "")
			shift[i] = -n
		} else {
			e.edit(Pos{i, minInd}, Pos{i, minInd}, pre+" ")
			shift[i] = len([]rune(pre)) + 1
		}
	}
	move := func(p Pos) Pos {
		if s, ok := shift[p.Line]; ok && p.Col >= minInd {
			p.Col = max(p.Col+s, minInd)
		}
		return p
	}
	if e.anchor != nil {
		a := move(*e.anchor)
		e.anchor = &a
	}
	e.cur = move(e.cur)
	e.commit()
	e.afterMove(false)
}

// ---- clipboard ------------------------------------------------------------

func (e *Editor) copy(cut bool) tea.Cmd {
	c := e.o.Clipboard
	a, b, ok := e.sel()
	if ok {
		c.Text, c.Lines = e.buf.text(a, b), false
	} else {
		// No selection: the whole line.
		l := e.cur.Line
		c.Text, c.Lines = string(e.buf.lines[l])+"\n", true
	}
	if e.o.Copy != nil {
		e.o.Copy(c.Text)
	}
	n := strings.Count(strings.TrimSuffix(c.Text, "\n"), "\n") + 1
	what := "Copied"
	if cut {
		what = "Cut"
		e.begin("", false)
		if ok {
			e.replaceSel()
		} else {
			e.deleteLinesNoStep(e.cur.Line)
		}
		e.commit()
		e.afterMove(false)
	}
	if n == 1 {
		return e.setNote(what+" 1 line", true)
	}
	return e.setNote(what+" "+strconv.Itoa(n)+" lines", true)
}

func (e *Editor) deleteLinesNoStep(line int) {
	switch {
	case line+1 < len(e.buf.lines):
		e.edit(Pos{line, 0}, Pos{line + 1, 0}, "")
	case line > 0:
		e.edit(Pos{line - 1, len(e.buf.lines[line-1])}, Pos{line, len(e.buf.lines[line])}, "")
		line--
	default:
		e.edit(Pos{0, 0}, Pos{0, len(e.buf.lines[0])}, "")
	}
	e.cur = e.buf.clamp(Pos{line, e.cur.Col})
}

// ---- brackets -------------------------------------------------------------

// matchBracket is the bracket matching the one at or just before the
// cursor, skipping brackets in strings and comments.
func (e *Editor) matchBracket() (Pos, Pos, bool) {
	l := e.buf.lines[e.cur.Line]
	try := []int{e.cur.Col, e.cur.Col - 1}
	for _, c := range try {
		if c < 0 || c >= len(l) {
			continue
		}
		r := l[c]
		if !isOpener(r) && !isCloser(r) {
			continue
		}
		at := Pos{e.cur.Line, c}
		if e.quiet(at) {
			continue
		}
		if m, ok := e.findMate(at, r); ok {
			return at, m, true
		}
	}
	return Pos{}, Pos{}, false
}

// quiet: inside a string or comment.
func (e *Editor) quiet(p Pos) bool {
	toks := e.hl.tokens(e.buf.lines, p.Line)
	return p.Col < len(toks) && (toks[p.Col] == tString || toks[p.Col] == tComment)
}

func (e *Editor) findMate(at Pos, r rune) (Pos, bool) {
	const limit = 4000 // lines looked through
	if isOpener(r) {
		want, depth := pairs[r], 0
		for li := at.Line; li < len(e.buf.lines) && li < at.Line+limit; li++ {
			l := e.buf.lines[li]
			c0 := 0
			if li == at.Line {
				c0 = at.Col
			}
			for c := c0; c < len(l); c++ {
				switch l[c] {
				case r:
					if !e.quiet(Pos{li, c}) {
						depth++
					}
				case want:
					if !e.quiet(Pos{li, c}) {
						depth--
						if depth == 0 {
							return Pos{li, c}, true
						}
					}
				}
			}
		}
		return Pos{}, false
	}
	want, depth := opener(r), 0
	for li := at.Line; li >= 0 && li > at.Line-limit; li-- {
		l := e.buf.lines[li]
		c0 := len(l) - 1
		if li == at.Line {
			c0 = at.Col
		}
		for c := c0; c >= 0; c-- {
			switch l[c] {
			case r:
				if !e.quiet(Pos{li, c}) {
					depth++
				}
			case want:
				if !e.quiet(Pos{li, c}) {
					depth--
					if depth == 0 {
						return Pos{li, c}, true
					}
				}
			}
		}
	}
	return Pos{}, false
}

// ---- go to line -----------------------------------------------------------

type lineInput struct{ text []rune }

func (e *Editor) gotoKey(k Key) tea.Cmd {
	in := e.gotoIn
	switch {
	case k.Code == CodeEsc, k.Code == CodeRune && k.Ctrl && (k.Rune == 'g' || k.Rune == 'c'):
		e.gotoIn = nil
	case k.Code == CodeEnter:
		e.gotoIn = nil
		s := strings.TrimSpace(string(in.text))
		line, col, _ := strings.Cut(s, ":")
		n, err := strconv.Atoi(line)
		if err != nil {
			return e.setNote("Type a line number", false)
		}
		p := Pos{Line: min(max(n-1, 0), len(e.buf.lines)-1)}
		if c, err := strconv.Atoi(col); err == nil {
			p.Col = c - 1
		} else {
			p.Col = len(leadingIndent(e.buf.lines[p.Line]))
		}
		e.cur, e.anchor, e.want = e.buf.clamp(p), nil, -1
		e.afterMove(true)
	case k.Code == CodeBackspace:
		if len(in.text) > 0 {
			in.text = in.text[:len(in.text)-1]
		}
	case k.Code == CodeRune && !k.Ctrl && !k.Alt && (k.Rune >= '0' && k.Rune <= '9' || k.Rune == ':'):
		if len(in.text) < 12 {
			in.text = append(in.text, k.Rune)
		}
	case k.Code == CodePaste || k.Code == CodeText:
		for _, r := range k.Text {
			if r >= '0' && r <= '9' || r == ':' {
				in.text = append(in.text, r)
			}
		}
	}
	return nil
}

// ---- find -----------------------------------------------------------------

type finder struct {
	query   []rune
	origin  Pos
	matches []Pos // starts, in order
	ver     int   // the text version matches were found in
	cur     int   // the current match; -1 none
}

func (e *Editor) openFind() {
	if e.find != nil {
		e.findStep(1)
		return
	}
	f := &finder{origin: e.cur, cur: -1, ver: -1}
	if a, b, ok := e.sel(); ok && a.Line == b.Line {
		f.query = []rune(e.buf.text(a, b))
		f.origin = a
	}
	e.find = f
	e.refind(true)
}

// findKey handles a key while find is open; ok is false for keys the
// editor handles as usual (they close find first).
func (e *Editor) findKey(k Key) (tea.Cmd, bool) {
	f := e.find
	switch {
	case k.Code == CodeEsc:
		e.find = nil
		return nil, true
	case k.Code == CodeEnter && k.Shift, k.Code == CodeUp, k.Code == CodeTab && k.Shift:
		e.findStep(-1)
		return nil, true
	case k.Code == CodeEnter, k.Code == CodeDown, k.Code == CodeTab:
		e.findStep(1)
		return nil, true
	case k.Code == CodeRune && k.Ctrl && k.Rune == 'f':
		e.findStep(1)
		return nil, true
	case k.Code == CodeBackspace:
		if len(f.query) > 0 {
			if k.Ctrl || k.Alt {
				f.query = nil
			} else {
				f.query = f.query[:len(f.query)-1]
			}
		}
		e.refind(true)
		return nil, true
	case k.Code == CodeRune && !k.Ctrl && !k.Alt:
		f.query = append(f.query, k.Rune)
		e.refind(true)
		return nil, true
	case k.Code == CodeText || k.Code == CodePaste:
		t := strings.SplitN(strings.ReplaceAll(k.Text, "\r", "\n"), "\n", 2)[0]
		f.query = append(f.query, []rune(t)...)
		e.refind(true)
		return nil, true
	case k.Code == CodeRune && k.Ctrl && k.Rune == 'u':
		f.query = nil
		e.refind(true)
		return nil, true
	}
	// Anything else: back to the text, find closed.
	e.find = nil
	return nil, false
}

// refind finds the query's matches again; with jump, the cursor goes to
// the first at or after where find started.
func (e *Editor) refind(jump bool) {
	f := e.find
	f.matches, f.ver = nil, e.ver
	q := f.query
	if len(q) == 0 {
		f.cur = -1
		if jump {
			e.cur, e.anchor = f.origin, nil
		}
		return
	}
	fold := strings.ToLower(string(q)) == string(q) // smart case
	needle := []rune(string(q))
	if fold {
		needle = []rune(strings.ToLower(string(q)))
	}
	for li, l := range e.buf.lines {
		hay := l
		if fold {
			hay = []rune(strings.ToLower(string(l)))
			if len(hay) != len(l) {
				hay = l // a rune changed length; match as is
			}
		}
		for c := 0; c+len(needle) <= len(hay); c++ {
			if hay[c] == needle[0] && runesEq(hay[c:c+len(needle)], needle) {
				f.matches = append(f.matches, Pos{li, c})
				c += len(needle) - 1
			}
		}
	}
	if !jump {
		return
	}
	f.cur = -1
	if len(f.matches) == 0 {
		return
	}
	i := sort.Search(len(f.matches), func(i int) bool { return !f.matches[i].before(f.origin) })
	if i == len(f.matches) {
		i = 0
	}
	e.selectMatch(i)
}

func runesEq(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (e *Editor) selectMatch(i int) {
	f := e.find
	f.cur = i
	m := f.matches[i]
	a := m
	e.anchor = &a
	e.cur = Pos{m.Line, m.Col + len(f.query)}
	e.want = -1
	e.afterMove(true)
}

func (e *Editor) findStep(d int) {
	f := e.find
	if f.ver != e.ver {
		e.refind(false)
	}
	if len(f.matches) == 0 {
		return
	}
	at := e.cur
	if a, _, ok := e.sel(); ok {
		at = a
	}
	var i int
	if d > 0 {
		i = sort.Search(len(f.matches), func(i int) bool { return at.before(f.matches[i]) })
		if i == len(f.matches) {
			i = 0
		}
	} else {
		i = sort.Search(len(f.matches), func(i int) bool { return !f.matches[i].before(at) }) - 1
		if i < 0 {
			i = len(f.matches) - 1
		}
	}
	e.selectMatch(i)
}

// Find opens find with a query typed in (tests).
func (e *Editor) Find(q string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.find = nil
	e.openFind()
	e.find.query = []rune(q)
	e.refind(true)
}

// Matches is how many matches find has.
func (e *Editor) Matches() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.find == nil {
		return 0
	}
	if e.find.ver != e.ver {
		e.refind(false)
	}
	return len(e.find.matches)
}

// SetLook changes the colours (a new theme).
func (e *Editor) SetLook(p Palette, prof termenv.Profile) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.o.Palette, e.o.Profile = p, prof
	e.cache.key, e.sgrs = "", nil
}

// SetHints changes the keys the bar shows.
func (e *Editor) SetHints(h []Hint) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.o.Hints = h
	e.cache.key = ""
}
