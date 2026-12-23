package tui

import tea "github.com/charmbracelet/bubbletea"

// Mouse clicks. Each view notes where its clickable things are as it draws
// them, in its own lines and columns; the frame then places those regions
// on the screen. A click runs the topmost region under it, the wheel the
// topmost wheel region. Regions are redrawn with every frame, so a resize
// or a scroll moves them with what they cover.

type region struct {
	x0, y0, x1, y1 int // [x0, x1) × [y0, y1)
	click          func() tea.Cmd
	wheel          func(dir int) tea.Cmd // dir is -1 up, 1 down
}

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
		r.x0, r.x1 = max(r.x0+dx, clip.x0), min(r.x1+dx, clip.x1)
		r.y0, r.y1 = max(r.y0+dy, clip.y0), min(r.y1+dy, clip.y1)
		if r.x0 < r.x1 && r.y0 < r.y1 {
			*h = append(*h, r)
		}
	}
}
