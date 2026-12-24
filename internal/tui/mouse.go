package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// doubleClick is how close two clicks on one region must be to count as a
// double click, which runs it once: a toggle clicked twice stays toggled.
const doubleClick = 400 * time.Millisecond

// covered reports whether something drawn over the page (a panel, a card,
// help) hides its regions: then only that thing takes the mouse.
func (m *Model) covered() bool {
	return m.picker != nil || m.panel != nil || m.rater != nil || m.saver != nil || m.confirm != nil || m.queue != nil || m.themes != nil || m.showHelp ||
		(m.advent.overlay && m.prob == nil && m.tab == tabHome && m.adventOn()) ||
		(m.prob != nil && m.prob.modal != modalNone && !m.settingsShown())
}

// cardHits are the regions of what is drawn on top of the body, relative
// to it: the themes, the queue, the list panel, the tag picker, the
// rating card, and the problem's cards (the language picker, the result
// with its rating, the attempts). Nothing under it clicks. Help, the
// confirm card and the tree take no clicks.
func (m *Model) cardHits() hits {
	switch {
	case m.showHelp:
		return nil
	case m.themes != nil:
		return m.themes.hits
	case m.queue != nil:
		return m.queue.hits
	case m.confirm != nil:
		return nil
	case m.rater != nil:
		return m.rater.hits
	case m.saver != nil:
		return m.saver.hits
	case m.panel != nil:
		if m.prob != nil && m.playlist != nil && !m.settingsShown() {
			return m.panel.hits
		}
		return nil
	case m.advent.overlay && m.prob == nil && m.tab == tabHome && m.adventOn():
		return nil
	case m.picker != nil:
		return m.picker.hits
	case m.prob != nil && m.prob.modal != modalNone && !m.settingsShown():
		return m.prob.modalHits
	}
	return nil
}

// mouseMsg routes the mouse. A click runs the region it went down and came
// up in (a drag off it does nothing); the wheel scrolls the pane under the
// pointer; the rest (sweeping, the wheel on lists) goes to snow as before.
func (m *Model) mouseMsg(msg tea.MouseMsg) tea.Cmd {
	clock := m.wheelClock
	if clock == nil {
		clock = time.Now
	}
	switch {
	case msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown:
		dir := 1
		if msg.Button == tea.MouseButtonWheelUp {
			dir = -1
		}
		if f := m.hits.wheelAt(msg.X, msg.Y); f != nil {
			if !m.wheel.step(clock(), dir) {
				return nil
			}
			cmd := f(dir)
			m.hits = nil // the frame moved
			return cmd
		}
		if m.covered() {
			return nil // nothing under a card scrolls
		}
	case m.grab != nil && msg.Action == tea.MouseActionMotion:
		return m.dragTo(dragMove, msg)
	case m.grab != nil && msg.Action == tea.MouseActionRelease:
		return m.dragTo(dragRelease, msg)
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		m.pressed, m.grab = nil, nil
		if r, ok := m.hits.pointAt(msg.X, msg.Y); ok && r.drag != nil {
			m.grab = &r
			return r.drag(dragEv{kind: dragPress, x: msg.X - r.ox, y: msg.Y - r.oy, shift: msg.Shift})
		}
		if r, ok := m.hits.clickRegion(msg.X, msg.Y); ok {
			m.pressed = &r
			return nil // it runs on release; no snow is thrown
		}
	case msg.Action == tea.MouseActionRelease:
		p := m.pressed
		m.pressed = nil
		if p == nil {
			break
		}
		r, ok := m.hits.clickRegion(msg.X, msg.Y)
		if !ok || !r.same(*p) {
			return nil // dragged off it
		}
		now := clock()
		if r.same(m.fired) && now.Sub(m.firedAt) < doubleClick {
			return nil
		}
		m.fired, m.firedAt = r, now
		cmd := r.click()
		m.hits = nil // the frame changed
		return cmd
	}
	return m.snowMouse(msg)
}

// dragTo carries a drag on to the region that took the press, where it
// is in this frame; if it is gone, the drag ends where it was.
func (m *Model) dragTo(kind dragKind, msg tea.MouseMsg) tea.Cmd {
	g := m.grab
	if kind == dragRelease {
		m.grab = nil
	}
	r, ok := m.hits.byID(g.id)
	if !ok {
		m.grab = nil
		return g.drag(dragEv{kind: dragCancel})
	}
	return r.drag(dragEv{kind: kind, x: msg.X - r.ox, y: msg.Y - r.oy, shift: msg.Shift})
}

// cancelDrag ends a drag whose regions are stale (the window resized).
func (m *Model) cancelDrag() {
	if g := m.grab; g != nil {
		m.grab = nil
		g.drag(dragEv{kind: dragCancel})
	}
}

// headerHits notes the header's buttons: the playlist's and the tree.
func (m *Model) headerHits() {
	for _, h := range m.hdrHits {
		act := h.act
		m.hits.click(h.x0, 0, h.x1-h.x0, 1, func() tea.Cmd {
			switch act {
			case "panel":
				return m.openPanel()
			case "prev":
				return m.stepPlaylist(-1)
			case "next":
				return m.stepPlaylist(1)
			case "shuffle":
				return m.shuffle()
			}
			return nil
		})
	}
	if m.off.pillW > 0 {
		m.hits.click(m.off.pillX, 0, m.off.pillW, 1, func() tea.Cmd { m.openQueue(); return nil })
	}
	if icon := m.treeIcon(); icon != "" {
		end := m.w - 1 // the header leaves the last column free
		w := ansi.StringWidth(icon)
		m.hits.click(end-w, 0, w, 1, m.toggleSnow)
	}
}
