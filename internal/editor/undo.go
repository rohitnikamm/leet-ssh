package editor

import "time"

// change is one replacement: at from, old was replaced by new.
type change struct {
	from     Pos
	old, new string
}

// step is one undo step: the changes it made, in order, and where the
// cursor and selection were before and after.
type step struct {
	id                        int
	changes                   []change
	kind                      string // "type", "delete", "" (never merged)
	beforeCur, afterCur       Pos
	beforeAnchor, afterAnchor *Pos
	at                        time.Time
}

type history struct {
	undo, redo []*step
	next       int // ids, so the saved state can be named
	open       *step
}

func (h *history) top() int {
	if len(h.undo) == 0 {
		return 0
	}
	return h.undo[len(h.undo)-1].id
}

func clonePos(p *Pos) *Pos {
	if p == nil {
		return nil
	}
	q := *p
	return &q
}

// begin starts a step of kind, or carries on the last one when it is the
// same kind of typing and nothing else happened in between.
func (e *Editor) begin(kind string, merge bool) *step {
	h := &e.hist
	if merge && kind != "" && len(h.undo) > 0 && len(h.redo) == 0 {
		last := h.undo[len(h.undo)-1]
		if last.kind == kind && last.afterCur == e.cur && e.anchor == nil && last.afterAnchor == nil &&
			last.id != e.savedID && e.now().Sub(last.at) < 3*time.Second {
			h.open = last
			return last
		}
	}
	h.next++
	s := &step{id: h.next, kind: kind, beforeCur: e.cur, beforeAnchor: clonePos(e.anchor), at: e.now()}
	h.open = s
	h.undo = append(h.undo, s)
	h.redo = nil
	if len(h.undo) > 2000 {
		h.undo = h.undo[len(h.undo)-2000:]
	}
	return s
}

// edit replaces [from, to) with s inside the open step.
func (e *Editor) edit(from, to Pos, s string) Pos {
	from, to = order(e.buf.clamp(from), e.buf.clamp(to))
	old := e.buf.text(from, to)
	if old == s {
		return endOf(from, s)
	}
	end := e.buf.replace(from, to, s)
	if st := e.hist.open; st != nil {
		st.changes = append(st.changes, change{from: from, old: old, new: s})
	}
	e.changed(from.Line, to.Line, end.Line)
	return end
}

// commit closes the open step, noting where the cursor ended.
func (e *Editor) commit() {
	h := &e.hist
	s := h.open
	h.open = nil
	if s == nil {
		return
	}
	if len(s.changes) == 0 {
		// Nothing happened: drop the step.
		if n := len(h.undo); n > 0 && h.undo[n-1] == s {
			h.undo = h.undo[:n-1]
		}
		return
	}
	s.afterCur, s.afterAnchor, s.at = e.cur, clonePos(e.anchor), e.now()
}

// Undo takes back the last step.
func (e *Editor) undo() bool {
	h := &e.hist
	if len(h.undo) == 0 {
		return false
	}
	s := h.undo[len(h.undo)-1]
	h.undo = h.undo[:len(h.undo)-1]
	for i := len(s.changes) - 1; i >= 0; i-- {
		c := s.changes[i]
		end := endOf(c.from, c.new)
		ne := e.buf.replace(c.from, end, c.old)
		e.changed(c.from.Line, end.Line, ne.Line)
	}
	h.redo = append(h.redo, s)
	e.cur, e.anchor = e.buf.clamp(s.beforeCur), clonePos(s.beforeAnchor)
	e.afterMove(true)
	return true
}

func (e *Editor) redo() bool {
	h := &e.hist
	if len(h.redo) == 0 {
		return false
	}
	s := h.redo[len(h.redo)-1]
	h.redo = h.redo[:len(h.redo)-1]
	for _, c := range s.changes {
		end := endOf(c.from, c.old)
		ne := e.buf.replace(c.from, end, c.new)
		e.changed(c.from.Line, end.Line, ne.Line)
	}
	h.undo = append(h.undo, s)
	e.cur, e.anchor = e.buf.clamp(s.afterCur), clonePos(s.afterAnchor)
	e.afterMove(true)
	return true
}
