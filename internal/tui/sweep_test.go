package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"
)

// twoBoxes is a 100×22 scene: a box at columns 2-31 and one at 40-69,
// both with their top edge on row 8 (ground from 7 and 45 on, after the
// titles), blank above and below.
func twoBoxes(t *testing.T, seed int64) (*snowState, int) {
	t.Helper()
	st := NewStyles(colourRenderer(termenv.Ascii), themes[0])
	a := strings.Split(titledBox(st, "A", []string{"a", "b"}, 30, 4), "\n")
	b := strings.Split(titledBox(st, "B", []string{"c", "d"}, 30, 4), "\n")
	lines := make([]string, 22)
	for i := range a {
		lines[8+i] = "  " + a[i] + strings.Repeat(" ", 8) + b[i]
	}
	s := newSnow(seed)
	s.scan(lines, 100, len(lines))
	if !s.ground(10, 8) || !s.ground(50, 8) || s.ground(35, 8) {
		t.Fatal("scene: the boxes' top edges should be ground, the gap not")
	}
	return s, 8
}

// fill drops n eighths on each column a..b of row y and lets them settle
// (what slides off the box's ends is not counted).
func fill(s *snowState, a, b, y, n int) {
	still := s.still
	s.still = true
	for i := 0; i < n; i++ {
		for x := a; x <= b; x++ {
			s.settle(x, y, 1)
		}
	}
	s.still, s.fallen = still, 0
}

func onRow(s *snowState, y, a, b int) int {
	n := 0
	for x := a; x <= b; x++ {
		n += s.piles[[2]int{x, y}]
	}
	return n
}

// fly runs particles until none are left (or 20 s), checking the total.
func fly(t *testing.T, s *snowState, want int) {
	t.Helper()
	for i := 0; i < 200 && len(s.parts) > 0; i++ {
		s.flyParticles(1.0 / snowFPS)
		if got := s.total(); got != want {
			t.Fatalf("tick %d: %d eighths, want %d (snow appeared or vanished)", i, got, want)
		}
	}
	if len(s.parts) > 0 {
		t.Errorf("%d particles still flying after 20 s", len(s.parts))
	}
}

func TestSweepConservesSnow(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		s, y := twoBoxes(t, seed)
		fill(s, 8, 28, y, 10)
		want := s.total()
		t0 := time.Unix(0, 0)
		for i, x := range []int{9, 12, 17, 23, 27} {
			s.sweep(x, y-1, t0.Add(time.Duration(i)*25*time.Millisecond))
			if got := s.total(); got != want {
				t.Fatalf("seed %d: %d eighths after sweeping %d, want %d", seed, got, x, want)
			}
		}
		if len(s.parts) == 0 {
			t.Fatal("the sweep threw no particles")
		}
		fly(t, s, want)
		checkRepose(t, s, y)
	}
}

func TestSweepCarvesOnlyTheStrip(t *testing.T) {
	s, y := twoBoxes(t, 1)
	fill(s, 8, 28, y, 12)
	before := map[int]int{}
	for x := 0; x < 100; x++ {
		before[x] = s.piles[[2]int{x, y}]
	}
	s.sweep(15, y, time.Unix(0, 0))
	for x := 0; x < 100; x++ {
		h := s.piles[[2]int{x, y}]
		in := x >= 14 && x <= 16
		if in && h >= before[x] && before[x] > 0 {
			t.Errorf("column %d under the pointer kept %d", x, h)
		}
		// Next to the strip its walls slump into a slope; further off
		// nothing is taken.
		if (x < 10 || x > 20) && h < before[x] {
			t.Errorf("column %d away from the strip lost snow: %d -> %d", x, before[x], h)
		}
	}
}

// A fast drag reports far-apart positions: every column between them is
// carved, so it leaves no stripes of untouched snow.
func TestSweepFastDragLeavesNoGaps(t *testing.T) {
	s, y := twoBoxes(t, 2)
	fill(s, 8, 29, y, 4)
	t0 := time.Unix(0, 0)
	s.sweep(9, y-1, t0)
	s.sweep(22, y-1, t0.Add(20*time.Millisecond))
	for x := 8; x <= 14; x++ { // behind the heap pushed ahead past 23
		if h := s.piles[[2]int{x, y}]; h != 0 {
			t.Errorf("column %d skipped by the drag: %d left", x, h)
		}
	}
}

// Thrown right at speed from the left box's end, snow reaches the right
// box: its drift grows.
func TestSweepThrowsOntoTheNextBox(t *testing.T) {
	grew := 0
	for seed := int64(1); seed <= 5; seed++ {
		s, y := twoBoxes(t, seed)
		fill(s, 20, 30, y, 14)
		right := onRow(s, y, 45, 69)
		want := s.total()
		t0 := time.Unix(0, 0)
		s.sweep(22, y-1, t0)
		s.sweep(29, y-1, t0.Add(150*time.Millisecond)) // ~47 columns/s
		fly(t, s, want)
		if onRow(s, y, 45, 69) > right {
			grew++
		}
	}
	if grew < 3 {
		t.Errorf("the right box's snow grew in %d of 5 throws", grew)
	}
}

func TestSweepReducedMotion(t *testing.T) {
	s, y := twoBoxes(t, 3)
	s.still = true
	fill(s, 8, 28, y, 10)
	want := s.total()
	s.sweep(12, y-1, time.Unix(0, 0))
	s.sweep(16, y-1, time.Unix(0, 0).Add(30*time.Millisecond))
	if len(s.parts) != 0 {
		t.Errorf("%d particles with reduced motion", len(s.parts))
	}
	if s.total() != want {
		t.Errorf("total %d, want %d", s.total(), want)
	}
	if onRow(s, y, 11, 13) >= 30 {
		t.Error("the carve did not lower the snow")
	}
	checkRepose(t, s, y)
}

// Through the model: moves are queued and swept at the next tick (no
// redraw per move), particles fly, and a resize mid-flight is safe.
func TestSweepFramesAndResize(t *testing.T) {
	m, f := snowModel(t, termenv.Ascii, 100, 30)
	_ = f
	ticks(m, 300)
	// The deepest snow below the header.
	var at [2]int
	top := 0
	for k, h := range m.snow.piles {
		if k[1] > 1 && (h > top || h == top && (k[1] < at[1] || k[1] == at[1] && k[0] < at[0])) {
			at, top = k, h
		}
	}
	if top == 0 {
		t.Fatal("no snow on a box")
	}
	clock := now
	m.wheelClock = func() time.Time { return clock }
	before := m.View()
	for dx := -3; dx <= 3; dx++ {
		m.Update(tea.MouseMsg{X: at[0] + dx, Y: at[1] - 1, Action: tea.MouseActionMotion})
		clock = clock.Add(15 * time.Millisecond)
	}
	if len(m.snow.moves) != 7 || m.View() != before {
		t.Fatalf("moves should wait for the tick without a redraw (%d queued)", len(m.snow.moves))
	}
	var frames []string
	for i := 1; i <= 6; i++ {
		m.Update(snowTickMsg{})
		v := m.View()
		if i == 1 || i == 3 || i == 6 {
			frames = append(frames, ansi.Strip(v))
		}
	}
	if len(m.snow.moves) != 0 {
		t.Error("the queued moves were not swept")
	}
	golden.RequireEqual(t, []byte(strings.Join(frames, "\n\n")))
	m.Update(snowTickMsg{})
	if len(m.snow.parts) == 0 {
		// more snow, a faster sweep: there should be something in the air
		for dx := -6; dx <= 6; dx += 3 {
			m.Update(tea.MouseMsg{X: at[0] + dx, Y: at[1] - 1, Action: tea.MouseActionMotion})
		}
		m.Update(snowTickMsg{})
	}
	for _, sz := range [][2]int{{60, 20}, {200, 60}, {80, 24}} {
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		for i := 0; i < 3; i++ {
			m.Update(snowTickMsg{})
			checkFrame(t, m.View(), sz[0], sz[1])
		}
		for _, p := range m.snow.parts {
			if p.x < 0 || p.x >= float64(sz[0]) {
				t.Errorf("particle at x %.1f past the %d-column window", p.x, sz[0])
			}
		}
	}
}
