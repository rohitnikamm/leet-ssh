package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"
)

func animModel(t *testing.T, anim string) *Model {
	f := newFake(t, true)
	f.anim = anim
	m := New(Options{Backend: f, Renderer: colourRenderer(termenv.Ascii), Now: func() time.Time { return now }, NoFetch: true})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m
}

// The dials sweep up and the numbers count up over 12 frames; goldens at
// the first, a middle and the last frame.
func TestDialOpening(t *testing.T) {
	m := animModel(t, "on")
	frames := map[int]string{}
	for i := 0; i <= dialFrames; i++ {
		frames[i] = ansi.Strip(m.View())
		_, cmd := m.Update(dialTickMsg{})
		if i >= dialFrames-1 && cmd != nil {
			t.Fatalf("frame %d: still ticking", i)
		}
	}
	if !strings.Contains(frames[0], "/4152") || strings.Contains(frames[0], "92/982") {
		t.Error("frame 0 should start from nothing")
	}
	for _, i := range []int{0, 6, dialFrames} {
		t.Run(fmt.Sprint("frame", i), func(t *testing.T) { golden.RequireEqual(t, []byte(frames[i])) })
	}
	if frames[dialFrames] != ansi.Strip(animModel(t, "off").View()) {
		t.Error("the last frame differs from the resting frame")
	}
}

// animations = "off": the final frame on the first render, no ticks.
func TestAnimationsOffShowsFinalFrame(t *testing.T) {
	m := animModel(t, "off")
	if m.home.dialFrame != dialFrames || !strings.Contains(ansi.Strip(m.View()), "92/982") {
		t.Error("not the final frame")
	}
	if _, cmd := m.Update(dialTickMsg{}); cmd != nil {
		t.Error("ticks with animations off")
	}
}

func TestDialLayouts(t *testing.T) {
	for _, sz := range [][2]int{{180, 45}, {120, 40}, {100, 30}, {80, 24}, {60, 16}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m := signedIn(t)
			m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			out := ansi.Strip(m.View())
			for i, l := range strings.Split(out, "\n") {
				if w := ansi.StringWidth(l); w > sz[0] {
					t.Errorf("line %d is %d wide", i, w)
				}
			}
			golden.RequireEqual(t, []byte(out))
		})
	}
}

func TestSplitBar(t *testing.T) {
	st := NewStyles(testRenderer(), themes[0])
	cs := []diffCount{{"Easy", 10, 20, st.T.Easy}, {"Medium", 0, 50, st.T.Medium}, {"Hard", 1, 30, st.T.Hard}}
	for _, w := range []int{14, 30, 60} {
		lines := splitBar(st, cs, w, true)
		for _, l := range lines {
			if ansi.StringWidth(l) != w {
				t.Errorf("w=%d: %q is %d wide", w, l, ansi.StringWidth(l))
			}
		}
	}
	// A sliver for 1 solved; nothing lit for 0.
	bar := []rune(ansi.Strip(splitBar(st, cs, 60, false)[0]))
	if len(bar) != 60 {
		t.Fatal(len(bar))
	}
}
