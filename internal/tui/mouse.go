package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// mouseMsg routes the mouse: a click to the region under it, the wheel to
// the pane under it, and the rest (sweeping, the wheel elsewhere) to snow.
func (m *Model) mouseMsg(msg tea.MouseMsg) tea.Cmd {
	clock := m.wheelClock
	if clock == nil {
		clock = time.Now
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		if f := m.hits.wheelAt(msg.X, msg.Y); f != nil {
			dir := 1
			if msg.Button == tea.MouseButtonWheelUp {
				dir = -1
			}
			if !m.wheel.step(clock(), dir) {
				return nil
			}
			return f(dir)
		}
	case tea.MouseButtonLeft:
		if msg.Action == tea.MouseActionPress {
			if f := m.hits.clickAt(msg.X, msg.Y); f != nil {
				return f()
			}
		}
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
	if icon := m.treeIcon(); icon != "" {
		end := m.w - 1 // the header leaves the last column free
		w := ansi.StringWidth(icon)
		m.hits.click(end-w, 0, w, 1, m.toggleSnow)
	}
}
