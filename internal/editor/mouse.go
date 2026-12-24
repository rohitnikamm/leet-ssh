package editor

import "time"

// MouseKind is what the mouse did.
type MouseKind int

const (
	MousePress MouseKind = iota
	MouseDrag
	MouseRelease
)

// doubleClick is how close clicks must come to count together.
const doubleClick = 400 * time.Millisecond

type mouseState struct {
	down     bool
	press    Pos
	dragging bool
	shift    bool

	last   Pos // the last click
	lastAt time.Time
	clicks int
}

// posAt is the text position under (x, y) in the editor's own cells.
func (e *Editor) posAt(x, y int) Pos {
	li := e.top + y
	if li < 0 {
		return Pos{0, 0}
	}
	if li >= len(e.buf.lines) {
		return e.buf.end()
	}
	dx := x - e.gutterWidth()
	if dx < 0 {
		return Pos{li, 0}
	}
	return Pos{li, colAt(e.buf.lines[li], e.left+dx)}
}

// Mouse handles the left button at (x, y), in cells from the editor's
// top-left corner (outside it while dragging). A click acts when it is
// released: one places the cursor, two select a word, three the line.
// A drag selects as it goes, and scrolls past the top or bottom.
func (e *Editor) Mouse(kind MouseKind, x, y int, shift bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := &e.mouse
	rows := e.textRows()
	switch kind {
	case MousePress:
		if y >= rows {
			m.down = false // the bar
			return
		}
		m.down, m.dragging, m.shift = true, false, shift
		m.press = e.posAt(x, y)
	case MouseDrag:
		if !m.down {
			return
		}
		switch {
		case y < 0:
			e.scrollBy(-1)
			y = 0
		case y >= rows:
			e.scrollBy(1)
			y = rows - 1
		}
		p := e.posAt(x, y)
		if !m.dragging && p == m.press {
			return
		}
		if !m.dragging {
			m.dragging = true
			a := m.press
			if m.shift && e.anchor != nil {
				a = *e.anchor
			} else if m.shift {
				a = e.cur
			}
			e.anchor = &a
			e.find = nil
		}
		e.cur, e.want = p, -1
		e.cur = e.buf.clamp(e.cur)
	case MouseRelease:
		if !m.down {
			return
		}
		m.down = false
		if m.dragging {
			m.dragging = false
			if y >= 0 && y < rows {
				e.cur = e.posAt(x, y)
			}
			if e.anchor != nil && *e.anchor == e.cur {
				e.anchor = nil
			}
			return
		}
		p := e.posAt(x, y)
		if y < 0 || y >= rows {
			p = m.press
		}
		now := e.now()
		if p == m.last && now.Sub(m.lastAt) < doubleClick && m.clicks < 3 {
			m.clicks++
		} else {
			m.clicks = 1
		}
		m.last, m.lastAt = p, now
		e.find, e.gotoIn = nil, nil
		switch m.clicks {
		case 1:
			if m.shift {
				if e.anchor == nil {
					a := e.cur
					e.anchor = &a
				}
			} else {
				e.anchor = nil
			}
			e.cur = p
		case 2:
			a, b := e.wordAt(p)
			e.anchor, e.cur = &a, b
		case 3:
			a := Pos{p.Line, 0}
			e.anchor = &a
			if p.Line+1 < len(e.buf.lines) {
				e.cur = Pos{p.Line + 1, 0}
			} else {
				e.cur = Pos{p.Line, len(e.buf.lines[p.Line])}
			}
		}
		e.want = -1
		e.cur = e.buf.clamp(e.cur)
	}
}

// wordAt is the word (or run of spaces, or of punctuation) at p.
func (e *Editor) wordAt(p Pos) (Pos, Pos) {
	l := e.buf.lines[p.Line]
	if len(l) == 0 {
		return p, p
	}
	c := min(p.Col, len(l)-1)
	k := classOf(l[c])
	if k != clWord && c > 0 && classOf(l[c-1]) == clWord {
		c--
		k = clWord
	}
	a, b := c, c+1
	for a > 0 && classOf(l[a-1]) == k {
		a--
	}
	for b < len(l) && classOf(l[b]) == k {
		b++
	}
	return Pos{p.Line, a}, Pos{p.Line, b}
}

// Dragging reports whether the button is down in the editor.
func (e *Editor) Dragging() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mouse.down
}

// CancelMouse forgets a press or drag (the layout changed under it); a
// selection made so far stays.
func (e *Editor) CancelMouse() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.mouse.down, e.mouse.dragging = false, false
}
