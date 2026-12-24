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
	return m.picker != nil || m.panel != nil || m.rater != nil || m.confirm != nil || m.queue != nil || m.themes != nil || m.showHelp ||
		(m.advent.overlay && m.prob == nil && m.tab == tabHome && m.adventOn()) ||
		(m.prob != nil && m.prob.modal != modalNone && !m.settingsShown())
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
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		m.pressed = nil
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
