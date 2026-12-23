package tui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"
	"github.com/rohitnikamm/leet/internal/images"
)

// pass runs the plow over a box top to the end, with the particles it
// throws, checking each tick: snow conserved, the mound no taller than
// the plow, the edge clean behind it.
func pass(t *testing.T, s *snowState, want int) (ticks int) {
	t.Helper()
	p := s.plow
	if p == nil {
		t.Fatal("no plow")
	}
	for ; ticks < 400 && (s.plow != nil || len(s.parts) > 0); ticks++ {
		s.t += 0.1
		s.plowStep(0.1)
		s.flyParticles(0.1)
		if got := s.total(); got != want {
			t.Fatalf("tick %d: %d eighths, want %d", ticks, got, want)
		}
		if s.plow == nil {
			continue
		}
		if h := s.piles[[2]int{p.blade() + 1, p.y}]; h > plowMound {
			t.Fatalf("tick %d: the mound is %d eighths, taller than the plow", ticks, h)
		}
		for x := p.a; x < p.left(); x++ {
			if h := s.piles[[2]int{x, p.y}]; h != 0 {
				t.Fatalf("tick %d: %d eighths left at column %d behind the plow", ticks, h, x)
			}
		}
	}
	if s.plow != nil || len(s.parts) > 0 {
		t.Fatal("the pass did not finish")
	}
	return ticks
}

func TestPlowPass(t *testing.T) {
	for seed := int64(1); seed <= 4; seed++ {
		s, y := twoBoxes(t, seed)
		fill(s, 8, 30, y, 10)
		fill(s, 46, 68, y, 2)
		right := onRow(s, y, 45, 69)
		want := s.total()
		if !s.callPlow() {
			t.Fatal("P: no plow")
		}
		if s.plow.y != y || s.plow.a != 7 || s.plow.b != 31 {
			t.Fatalf("the plow took %+v, want the left box", *s.plow)
		}
		n := pass(t, s, want)
		if left := onRow(s, y, 7, 31); left != 0 {
			t.Errorf("%d eighths left on the plowed box", left)
		}
		t.Logf("seed %d: %d ticks; right box %d → %d, fallen %d", seed, n, right, onRow(s, y, 45, 69), s.fallen)
		if sec := float64(n) / 10; sec > 6 {
			t.Errorf("a 25-column pass took %.1f s", sec)
		}
	}
}

func TestPlowTriggerAndCooldown(t *testing.T) {
	s, y := twoBoxes(t, 1)
	fill(s, 8, 30, y, 4) // shallow: about 4 eighths
	for i := 0; i < 30; i++ {
		s.t += 0.1
		s.plowStep(0.1)
	}
	if s.plow != nil {
		t.Fatal("the plow came for shallow snow")
	}
	fill(s, 8, 30, y, 6)
	for i := 0; i < 30 && s.plow == nil; i++ {
		s.t += 0.1
		s.plowStep(0.1)
	}
	if s.plow == nil {
		t.Fatal("no plow for deep snow")
	}
	pass(t, s, s.total())
	fill(s, 8, 30, y, 12)
	for i := 0; i < 600; i++ { // a minute: still cooling down
		s.t += 0.1
		s.plowStep(0.1)
	}
	if s.plow != nil {
		t.Fatal("the plow came back within its cooldown")
	}
	s.t += plowCooldown
	s.plowStep(0.1)
	s.t += plowCheck
	s.plowStep(0.1)
	if s.plow == nil {
		t.Error("no plow after the cooldown")
	}
}

func TestPlowReducedMotionMelts(t *testing.T) {
	s, y := twoBoxes(t, 1)
	s.still = true
	fill(s, 8, 30, y, 10)
	before := onRow(s, y, 7, 31)
	for i := 0; i < 300; i++ {
		s.t += 0.1
		s.plowStep(0.1)
		if s.plow != nil {
			t.Fatal("a plow with reduced motion")
		}
	}
	if after := onRow(s, y, 7, 31); after >= before {
		t.Errorf("deep snow did not melt: %d → %d", before, after)
	}
	checkRepose(t, s, y)
}

// plowModel is Home with deep snow on its boxes and the plow called.
func plowModel(t *testing.T, proto images.Protocol, sent *bytes.Buffer) *Model {
	t.Helper()
	f := newFake(t, true)
	f.snow = "auto"
	o := Options{Backend: f, Renderer: colourRenderer(termenv.TrueColor), Now: func() time.Time { return now }, NoFetch: true, Seed: 7, Images: proto, TrueColor: true}
	if proto == images.Kitty {
		o.Send = func(b []byte) { sent.Write(b) }
	}
	m := New(o)
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.home.dialFrame = dialFrames
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	ticks(m, 800)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	if m.snow.plow == nil {
		t.Fatal("P: no plow")
	}
	return m
}

func TestPlowFrames(t *testing.T) {
	for _, c := range []struct {
		name  string
		proto images.Protocol
	}{{"blocks", images.Blocks}, {"kitty", images.Kitty}} {
		t.Run(c.name, func(t *testing.T) {
			var sent bytes.Buffer
			m := plowModel(t, c.proto, &sent)
			var frames []string
			for i := 1; i <= 8; i++ {
				m.Update(snowTickMsg{})
				v := m.View()
				checkFrame(t, v, 100, 30)
				if i%3 == 1 {
					frames = append(frames, ansi.Strip(v))
				}
			}
			golden.RequireEqual(t, []byte(strings.Join(frames, "\n\n")))
			kitty := strings.Contains(strings.Join(frames, ""), "\U0010EEEE")
			if c.proto == images.Kitty {
				if !kitty || !bytes.Contains(sent.Bytes(), []byte("\x1b_Ga=T")) {
					t.Error("kitty: the plow should be an image in placeholder cells")
				}
			} else if kitty || !strings.Contains(strings.Join(frames, ""), "▀") {
				t.Error("blocks: the plow should be half blocks")
			}
		})
	}
}

func TestPlowNeverOnTheProblemScreen(t *testing.T) {
	m := plowModel(t, images.Blocks, nil)
	m.Update(snowTickMsg{})
	for _, k := range open3sum {
		msg := tea.Msg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{k}})
		if k == '\r' {
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		}
		_, cmd := m.Update(msg)
		for _, r := range collect(cmd) {
			if _, tick := r.(snowTickMsg); !tick {
				m.Update(r)
			}
		}
	}
	if m.prob == nil {
		t.Fatal("no problem open")
	}
	m.View()
	m.Update(snowTickMsg{})
	if m.snow.plow != nil {
		t.Error("the plow stayed on the problem screen")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	for i := 0; i < 50; i++ {
		m.Update(snowTickMsg{})
		if m.snow.plow != nil || strings.Contains(ansi.Strip(m.View()), "▀▀") && m.snow.plow != nil {
			t.Fatal("a plow on the problem screen")
		}
	}
}

func TestPlowResize(t *testing.T) {
	m := plowModel(t, images.Blocks, nil)
	m.Update(snowTickMsg{})
	checkResizes(t, m)
	for _, sz := range ruleSizes {
		m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		for i := 0; i < 3; i++ {
			m.Update(snowTickMsg{})
			checkFrame(t, m.View(), sz.w, sz.h)
		}
		if p := m.snow.plow; p != nil && (p.left()+plowW-1 >= sz.w || !m.snow.sameRun(p)) {
			t.Errorf("%dx%d: the plow is off its box: %+v", sz.w, sz.h, *p)
		}
	}
}
