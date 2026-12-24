package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Every screen follows live window resizes: no line wider than the window,
// never more lines than it has, no panics, and a friendly note when the
// window is too small.
func TestResizeEveryScreen(t *testing.T) {
	sizes := []struct{ w, h int }{{200, 60}, {80, 24}, {60, 20}, {120, 36}, {131, 58}, {100, 30}, {60, 16}, {40, 10}, {101, 30}, {99, 30}}
	screens := []struct {
		name  string
		split bool
		imgs  int
		steps []step
	}{
		{name: "home"},
		{name: "neetcode", steps: []step{{keys: "3", wait: "Arrays"}}},
		{name: "neetcode-open", steps: []step{{keys: "3", wait: "Arrays"}, {keys: "\r"}}},
		{name: "blind", steps: []step{{keys: "4", wait: "Blind 75"}}},
		{name: "companies", steps: []step{{keys: "6", wait: "Compan"}}},
		{name: "all", steps: []step{{keys: "7", wait: "problems"}}},
		{name: "tag-picker", steps: []step{{keys: "7t", wait: "Clear all tags"}}},
		{name: "review", steps: []step{{keys: "2", wait: "in your deck"}}},
		{name: "help", steps: []step{{keys: "?", wait: "Keys"}}},
		{name: "problem", steps: []step{{keys: open3sum, wait: "run: examples"}}},
		{name: "problem-images", imgs: 2, steps: []step{{keys: open3sum, wait: "2 images"}}},
		{name: "split", split: true, steps: []step{{keys: open3sum, wait: "run: examples"}, {keys: "e", wait: "size "}}},
	}
	for _, sc := range screens {
		t.Run(sc.name, func(t *testing.T) {
			f := newFake(t, true)
			if sc.split {
				f = splitFake(t)
			}
			if sc.imgs > 0 {
				withImages(t, f, sc.imgs)
			}
			d := drive(t, newTestModel(f), 120, 40)
			for _, s := range sc.steps {
				d.keys(s.keys)
				d.wait(s.wait)
			}
			for _, sz := range sizes { // live, while the program runs
				d.tm.Send(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
			}
			m := d.done()
			for _, sz := range sizes {
				m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
				view := m.View()
				lines := strings.Split(view, "\n")
				if len(lines) != sz.h {
					t.Errorf("%d×%d: %d lines", sz.w, sz.h, len(lines))
				}
				for i, l := range lines {
					if w := ansi.StringWidth(l); w > sz.w {
						t.Errorf("%d×%d: line %d is %d wide: %q", sz.w, sz.h, i, w, ansi.Strip(l))
						break
					}
				}
				small := sz.w < minWidth || sz.h < minHeight
				if got := strings.Contains(ansi.Strip(view), "Make the window a little bigger"); got != small {
					t.Errorf("%d×%d: too-small note shown = %v", sz.w, sz.h, got)
				}
			}
			// Big → small → big draws the same frame, and a size seen twice
			// (bursts of WindowSizeMsg) changes nothing.
			m.Update(tea.WindowSizeMsg{Width: 131, Height: 58})
			first := m.View()
			m.Update(tea.WindowSizeMsg{Width: 131, Height: 58})
			if again := m.View(); again != first {
				t.Error("the same size twice drew a different frame")
			}
			m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
			m.View()
			m.Update(tea.WindowSizeMsg{Width: 131, Height: 58})
			if second := m.View(); second != first && !sc.split {
				t.Error("131×58 → 60×20 → 131×58 drew a different frame")
			}
			if sc.split {
				s := m.prob.split
				if c, r := s.pane.Size(); c != s.edCols || r != s.edRows {
					t.Errorf("vim's pty is %d×%d, the pane %d×%d", c, r, s.edCols, s.edRows)
				}
			}
		})
	}
}
