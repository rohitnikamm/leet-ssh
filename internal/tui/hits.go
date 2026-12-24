package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Mouse clicks. Each view notes where its clickable things are as it draws
// them, in its own lines and columns; the frame then places those regions
// on the screen. A click runs the topmost region under it, the wheel the
// topmost wheel region. Regions are redrawn with every frame, so a resize
// or a scroll moves them with what they cover.

type region struct {
	x0, y0, x1, y1 int // [x0, x1) × [y0, y1)
	click          func() tea.Cmd
	wheel          func(dir int) tea.Cmd // dir is -1 up, 1 down

	// drag takes the press, the moves and the release itself (the
	// editor's text), in cells from (ox, oy); id finds it again in the
	// next frame, so a drag follows the region if it moved.
	drag   func(ev dragEv) tea.Cmd
	id     string
	ox, oy int
}

// dragEv is the mouse over a drag region.
type dragEv struct {
	kind  dragKind
	x, y  int // from the region's origin; outside it while dragging
	shift bool
}

type dragKind int

const (
	dragPress dragKind = iota
	dragMove
	dragRelease
	dragCancel // the layout changed under it (a resize)
)

// rect is [x0, x1) × [y0, y1).
type rect struct{ x0, y0, x1, y1 int }

type hits []region

// click notes a w×h area at (x, y) that runs f when clicked.
func (h *hits) click(x, y, w, ht int, f func() tea.Cmd) {
	if w > 0 && ht > 0 && f != nil {
		*h = append(*h, region{x0: x, y0: y, x1: x + w, y1: y + ht, click: f})
	}
}

// wheel notes a w×h area at (x, y) that f scrolls.
func (h *hits) wheel(x, y, w, ht int, f func(int) tea.Cmd) {
	if w > 0 && ht > 0 && f != nil {
		*h = append(*h, region{x0: x, y0: y, x1: x + w, y1: y + ht, wheel: f})
	}
}

// dragArea notes a w×h area at (x, y) that takes the mouse itself.
func (h *hits) dragArea(x, y, w, ht int, id string, f func(dragEv) tea.Cmd) {
	if w > 0 && ht > 0 && f != nil {
		*h = append(*h, region{x0: x, y0: y, x1: x + w, y1: y + ht, drag: f, id: id, ox: x, oy: y})
	}
}

// pointAt is the topmost region at (x, y) a press goes to: a click or a
// drag region.
func (h hits) pointAt(x, y int) (region, bool) {
	for i := len(h) - 1; i >= 0; i-- {
		if (h[i].click != nil || h[i].drag != nil) && h[i].has(x, y) {
			return h[i], true
		}
	}
	return region{}, false
}

// byID is the drag region named id in this frame.
func (h hits) byID(id string) (region, bool) {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].drag != nil && h[i].id == id {
			return h[i], true
		}
	}
	return region{}, false
}

func (r region) has(x, y int) bool { return x >= r.x0 && x < r.x1 && y >= r.y0 && y < r.y1 }

// clickAt is what a click at (x, y) runs, nil for nothing.
func (h hits) clickAt(x, y int) func() tea.Cmd {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].click != nil && h[i].has(x, y) {
			return h[i].click
		}
	}
	return nil
}

// clickRegion is the topmost clickable region at (x, y).
func (h hits) clickRegion(x, y int) (region, bool) {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].click != nil && h[i].has(x, y) {
			return h[i], true
		}
	}
	return region{}, false
}

// same reports whether r and o cover the same cells: the same control in
// two frames of one layout.
func (r region) same(o region) bool {
	return r.x0 == o.x0 && r.y0 == o.y0 && r.x1 == o.x1 && r.y1 == o.y1 && o.x1 > o.x0
}

// wheelAt is what the wheel at (x, y) scrolls, nil for nothing.
func (h hits) wheelAt(x, y int) func(int) tea.Cmd {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].wheel != nil && h[i].has(x, y) {
			return h[i].wheel
		}
	}
	return nil
}

// place adds rs moved by (dx, dy) and cut to clip; regions wholly outside
// it are dropped.
func (h *hits) place(rs hits, dx, dy int, clip rect) {
	for _, r := range rs {
		r.ox, r.oy = r.ox+dx, r.oy+dy
		r.x0, r.x1 = max(r.x0+dx, clip.x0), min(r.x1+dx, clip.x1)
		r.y0, r.y1 = max(r.y0+dy, clip.y0), min(r.y1+dy, clip.y1)
		if r.x0 < r.x1 && r.y0 < r.y1 {
			*h = append(*h, r)
		}
	}
}

// onCard moves rs, noted in card's lines and columns, to where overlay
// puts card over a w×h area, and cuts them to it.
func onCard(rs hits, card string, w, h int) hits {
	x, y := cardAt(card, w, h)
	var out hits
	out.place(rs, x, y, rect{0, 0, w, h})
	return out
}

// moved is hs shifted by (dx, dy).
func (h hits) moved(dx, dy int) hits {
	out := make(hits, 0, len(h))
	for _, r := range h {
		r.x0, r.x1, r.y0, r.y1 = r.x0+dx, r.x1+dx, r.y0+dy, r.y1+dy
		r.ox, r.oy = r.ox+dx, r.oy+dy
		out = append(out, r)
	}
	return out
}

// keyOf is the key message a click stands in for: "enter", "esc", "up",
// "down", or a single key like "s".
func keyOf(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

// hintKey is one "key what it does" pair of a card's last line. Clicking
// it presses press (none: it only tells).
type hintKey struct {
	key, desc, press string
}

// hintLine joins ks with " · ", cut to w columns. Its hits, on line 0
// from column 0, send the pressed keys to send.
func hintLine(st Styles, ks []hintKey, w int, send func(tea.KeyMsg) tea.Cmd) (string, hits) {
	var b strings.Builder
	var hs hits
	col := 0
	for i, k := range ks {
		if i > 0 {
			b.WriteString(st.Faint.Render(" · "))
			col += 3
		}
		s := st.Key.Render(k.key) + st.KeyDesc.Render(" "+k.desc)
		kw := lipgloss.Width(s)
		if k.press != "" && send != nil && col+kw <= w {
			press := k.press
			hs.click(col, 0, kw, 1, func() tea.Cmd { return send(keyOf(press)) })
		}
		b.WriteString(s)
		col += kw
	}
	return ansi.Truncate(b.String(), w, "…"), hs
}
