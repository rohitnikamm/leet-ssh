package tui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

func fixtureStats(t *testing.T) *leetcode.SubmissionStats {
	t.Helper()
	b, err := os.ReadFile("../leetcode/testdata/submission_details.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := leetcode.ParseSubmissionStats(b)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Merging keeps every submission: the bars still add up to 100%, run in
// order without gaps, and there are at most n.
func TestMergeBuckets(t *testing.T) {
	s := fixtureStats(t)
	for _, raw := range [][]leetcode.Bucket{s.RuntimeDist, s.MemoryDist} {
		for _, n := range []int{16, 10, 4, 1} {
			bs := mergeBuckets(buckets(raw, 1), n)
			if len(bs) > n {
				t.Errorf("%d bars, want ≤ %d", len(bs), n)
			}
			sum := 0.0
			for i, b := range bs {
				sum += b.pct
				if i > 0 && b.lo != bs[i-1].hi {
					t.Errorf("n=%d: bar %d starts at %v, the one before ends at %v", n, i, b.lo, bs[i-1].hi)
				}
			}
			if math.Abs(sum-100) > 0.1 {
				t.Errorf("n=%d: bars add up to %.3f", n, sum)
			}
			if last := bs[len(bs)-1].max; last != raw[len(raw)-1].Value {
				t.Errorf("the last bar's max is %v, want %v", last, raw[len(raw)-1].Value)
			}
		}
	}
}

// Your bar is the one holding your runtime, and the green bars (the ones
// you beat) add up to about your percentile.
func TestYouAndColourSplit(t *testing.T) {
	s := fixtureStats(t)
	d := &distState{stats: s}
	for k, p := range []float64{*s.RuntimePercentile, *s.MemoryPercentile} {
		for _, n := range []int{16, 10} {
			bs := mergeBuckets(d.raw(k), n)
			yi := youIndex(bs, d.you(k))
			b := bs[yi]
			if d.you(k) < b.lo || d.you(k) >= b.hi && yi < len(bs)-1 {
				t.Errorf("k=%d n=%d: you (%v) not in bar %d [%v, %v)", k, n, d.you(k), yi, b.lo, b.hi)
			}
			right := 0.0
			for _, b := range bs[yi+1:] {
				right += b.pct
			}
			if right > p+0.01 || right+bs[yi].pct < p-0.01 {
				t.Errorf("k=%d n=%d: green %.2f%% (+ yours %.2f%%) vs beats %.2f%%", k, n, right, bs[yi].pct, p)
			}
		}
	}
	if got := youIndex([]distBucket{{lo: 10, hi: 20}, {lo: 20, hi: 30}}, 5); got != 0 {
		t.Errorf("below the first bar: %d", got)
	}
	if got := youIndex([]distBucket{{lo: 10, hi: 20}, {lo: 20, hi: 30}}, 99); got != 1 {
		t.Errorf("past the last bar: %d", got)
	}
}

func TestMemoryScale(t *testing.T) {
	kb := []leetcode.Bucket{{Value: 7900}, {Value: 12000}}
	if s := memoryScale(kb, 8.3); s != 1000 {
		t.Errorf("kB buckets: scale %v", s)
	}
	if s := memoryScale([]leetcode.Bucket{{Value: 7.9}, {Value: 12}}, 8.3); s != 1 {
		t.Errorf("MB buckets: scale %v", s)
	}
	if s := memoryScale([]leetcode.Bucket{{Value: 7.9e6}, {Value: 12e6}}, 8.3); s != 1e6 {
		t.Errorf("byte buckets: scale %v", s)
	}
}

// acceptedCard opens 3Sum, submits it Accepted and lets the charts load.
func acceptedCard(t *testing.T, p termenv.Profile, proto images.Protocol, w, h int, statsErr error) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	f.statsErr = statsErr
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Images: proto, TrueColor: true, Send: func([]byte) {}})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.openProblem("3sum", "NeetCode 150 › Two Pointers")
	m.Update(questionMsg{slug: "3sum", q: f.q})
	f.EnsureSolution(f.q, m.prob.lang)
	m.prob.verdict = newVerdictView(m, leetcode.KindSubmit)
	m.prob.showVerdict()
	_, cmd := m.Update(verdictMsg{v: f.sub})
	for _, msg := range collect(cmd) {
		if _, ok := msg.(distMsg); ok {
			m.Update(msg)
		}
	}
	return m, f
}

func TestDistCard(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{140, 50}, {100, 44}, {80, 40}, {64, 24}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m, _ := acceptedCard(t, termenv.Ascii, images.Blocks, sz.w, sz.h, nil)
			if !m.prob.verdict.dist.ready() {
				t.Fatal("the charts did not load")
			}
			v := m.View()
			checkFrame(t, v, sz.w, sz.h)
			plain := ansi.Strip(v)
			if !strings.Contains(plain, "beats 2.36%") && !strings.Contains(plain, "2.36%") {
				t.Errorf("no runtime percentile:\n%s", plain)
			}
			golden.RequireEqual(t, []byte(plain))
		})
	}
}

// Block images or kitty: the card is the same but for the badge, which
// is a picture in kitty (the charts hold no image).
func TestDistCardProfiles(t *testing.T) {
	a, _ := acceptedCard(t, termenv.TrueColor, images.Blocks, 120, 44, nil)
	b, _ := acceptedCard(t, termenv.TrueColor, images.Kitty, 120, 44, nil)
	la, lb := strings.Split(a.View(), "\n"), strings.Split(b.View(), "\n")
	if len(la) != len(lb) {
		t.Fatalf("%d lines in blocks, %d in kitty", len(la), len(lb))
	}
	badge := 0
	for i := range la {
		if strings.Contains(lb[i], "\U0010EEEE") {
			badge++
			continue
		}
		if la[i] != lb[i] {
			t.Errorf("line %d differs between block images and kitty", i)
		}
	}
	if badge != 9 {
		t.Errorf("%d badge lines in kitty, want 9", badge)
	}
	checkResizes(t, a)
	checkResizes(t, b)
}

func TestDistInspect(t *testing.T) {
	m, _ := acceptedCard(t, termenv.Ascii, images.Blocks, 120, 50, nil)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")}) // skip the rating: ←→ go to the chart
	line := func() string {
		for _, l := range plainLines(m.View()) {
			if strings.Contains(l, "←→") {
				return strings.TrimSpace(strings.Trim(l, "▏▕ "))
			}
		}
		return ""
	}
	start := line()
	if !strings.Contains(start, "ran in") {
		t.Fatalf("inspect line %q", start)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if l := line(); l == start || !strings.Contains(l, "ran in") {
		t.Errorf("← did not move: %q", l)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if l := line(); !strings.Contains(l, "used") || !strings.Contains(l, "MB") {
		t.Errorf("tab did not switch to memory: %q", l)
	}
}

// Without the distributions the card keeps the plain numbers.
func TestDistFetchFails(t *testing.T) {
	m, _ := acceptedCard(t, termenv.Ascii, images.Blocks, 120, 44, errors.New("LeetCode said 500"))
	plain := ansi.Strip(m.View())
	for _, want := range []string{"beats 85.23%", "chart unavailable", "How hard was it for you?"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q:\n%s", want, plain)
		}
	}
}

// The split view's strip has one line per metric.
func TestDistOneLiners(t *testing.T) {
	m, f := acceptedCard(t, termenv.Ascii, images.Blocks, 120, 44, nil)
	v := m.prob.verdict
	v.split = true
	out := ansi.Strip(strings.Join(v.charts(50, 10), "\n"))
	if !strings.Contains(out, "Runtime") || !strings.Contains(out, "beats 2.36%") || strings.Contains(out, "you") {
		t.Errorf("one-liners:\n%s", out)
	}
	_ = f
}

// Two Sum's runtime buckets are labelled by their middles (16, 49, 82 ms,
// 33 apart): the first bar is 0–33 ms and holds a 1 ms run.
func TestBucketsLabelledByMiddle(t *testing.T) {
	in := []leetcode.Bucket{{Value: 16, Percent: 66.85}, {Value: 49, Percent: 0.03}, {Value: 82, Percent: 0.02}}
	bs := buckets(in, 1)
	if bs[0].lo != 0 || bs[0].hi != 33 || bs[1].lo != 33 || bs[2].lo != 66 {
		t.Fatalf("bars %+v, want 0–33, 33–66, 66–", bs)
	}
	if i := youIndex(bs, 1); i != 0 {
		t.Errorf("a 1 ms run is in bar %d, want 0", i)
	}
	// Labels that are starts (the first one at or past the gap) stay put.
	starts := buckets([]leetcode.Bucket{{Value: 28}, {Value: 32}, {Value: 36}}, 1)
	if starts[0].lo != 28 || starts[1].lo != 32 {
		t.Errorf("start-labelled bars moved: %+v", starts)
	}
}
