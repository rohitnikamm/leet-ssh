package tui

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/neetcode"
)

// neetFixture is NeetCode's Contains Duplicate, from the neetcode package's
// fixture repository (MIT, neetcode-gh/leetcode).
func neetFixture(t *testing.T) (*neetcode.Solution, []neetcode.Hint) {
	t.Helper()
	read := func(p string) string {
		b, err := os.ReadFile("../neetcode/testdata/repo/" + p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	py, _ := neetcode.LangFor("python3")
	e := neetcode.Entry{Problem: "Contains Duplicate", Pattern: "Arrays & Hashing", Link: "contains-duplicate/",
		Video: "3OamzN90kPg", NeetCode150: true, Blind75: true, Code: "0217-contains-duplicate", Langs: map[string]bool{"python": true}}
	sol := &neetcode.Solution{Entry: e, HasEntry: true, Article: neetcode.ParseArticle(read("articles/duplicate-integer.md")),
		Code: read("python/0217-contains-duplicate.py.txt"), CodeLang: py}
	return sol, neetcode.ParseHints(read("hints/duplicate-integer.md"))
}

func thumbFixture() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 480, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 480; x++ {
			img.Set(x, y, color.RGBA{uint8(40 + x/4), uint8(30 + y/4), 90, 255})
		}
	}
	return img
}

// sideModel is a model on 3Sum with NeetCode's fixture behind it.
func sideModel(t *testing.T, p termenv.Profile, proto images.Protocol, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	f.nc, f.ncHints = neetFixture(t)
	f.video = "Contains Duplicate - Leetcode 217 - Python"
	f.imgs = []*images.Image{{Img: thumbFixture()}}
	o := Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true,
		ReduceMotion: true, Images: proto, TrueColor: p == termenv.TrueColor}
	if proto == images.Kitty {
		o.Send = func([]byte) {}
	}
	m := New(o)
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	press(m, open3sum)
	if m.prob == nil {
		t.Fatal("no problem open")
	}
	return m, f
}

func pressKey(m *Model, t tea.KeyType) { feed(m, tea.KeyMsg{Type: t}) }

func TestSideTabsGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}, {60, 20}} {
		shots := []struct{ name, keys string }{
			{"solutions", "S"},
			{"video", "Sj"},
			{"reader", "S\r"},
			{"reader_first", "S\r"},
			{"hints", "H  "},
		}
		for _, s := range shots {
			t.Run(fmt.Sprintf("%s_%dx%d", s.name, sz.w, sz.h), func(t *testing.T) {
				m, _ := sideModel(t, termenv.Ascii, images.Blocks, sz.w, sz.h)
				press(m, s.keys)
				if s.name == "reader_first" {
					pressKey(m, tea.KeyRight) // past the last: the first
				}
				checkFrame(t, m.View(), sz.w, sz.h)
				golden.RequireEqual(t, []byte(m.View()))
			})
		}
	}
}

func TestSideTabKeys(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 40)
	p := m.prob
	if p.side.tab != tabDesc || !strings.Contains(m.View(), "Description") {
		t.Fatal("a problem opens on its description, with the tab row")
	}
	press(m, "H")
	if p.side.tab != tabHints {
		t.Fatal("H shows hints")
	}
	press(m, "H")
	if p.side.tab != tabDesc {
		t.Fatal("H again goes back")
	}
	pressKey(m, tea.KeyCtrlRight)
	pressKey(m, tea.KeyCtrlRight)
	if p.side.tab != tabSols || !p.helped {
		t.Fatalf("ctrl+→ twice is Solutions, which counts as help (tab %d)", p.side.tab)
	}
	pressKey(m, tea.KeyCtrlRight)
	if p.side.tab != tabDisc {
		t.Fatal("ctrl+→ then Discussion")
	}
	pressKey(m, tea.KeyCtrlRight)
	if p.side.tab != tabDesc {
		t.Fatal("ctrl+→ wraps")
	}
	pressKey(m, tea.KeyCtrlLeft)
	pressKey(m, tea.KeyCtrlLeft)
	if p.side.tab != tabSols {
		t.Fatal("ctrl+← wraps back")
	}
	press(m, "\r")
	if !p.side.reading {
		t.Fatal("enter reads NeetCode's write-up")
	}
	press(m, "\x1b")
	if p.side.reading || p.side.tab != tabSols {
		t.Fatal("esc leaves the reader for the list")
	}
	press(m, "\x1b")
	if p.side.tab != tabDesc {
		t.Fatal("esc leaves the list for the description")
	}
	if f.ncCalls != 1 {
		t.Errorf("NeetCode asked %d times; once is cached", f.ncCalls)
	}
	press(m, "S")
	press(m, "R")
	if f.ncCalls != 2 {
		t.Errorf("R on Solutions asks NeetCode again (%d)", f.ncCalls)
	}
}

// The hints come one at a time.
func TestHintsOneAtATime(t *testing.T) {
	m, _ := sideModel(t, termenv.Ascii, images.Blocks, 120, 40)
	press(m, "H")
	v := m.View()
	if !strings.Contains(v, "Hints 0/4") || strings.Contains(v, "brute force solution") {
		t.Fatalf("no hint shows until asked:\n%s", v)
	}
	press(m, " ")
	press(m, " ")
	v = m.View()
	if !strings.Contains(v, "Hints 2/4") || !strings.Contains(v, "brute force solution") || !m.prob.helped {
		t.Fatalf("two hints:\n%s", v)
	}
	press(m, "    ")
	if m.prob.side.shown != 4 || !strings.Contains(m.View(), "That's every hint") {
		t.Fatal("space stops at the last hint")
	}
}

// With no NeetCode hints, LeetCode's own come one at a time instead.
func TestHintsFromLeetCode(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 40)
	f.ncHints = nil
	q := *f.q
	q.Hints = []string{"Sort the array first.", "Fix one number, then use <b>two pointers</b>."}
	f.q = &q
	press(m, "q\r") // reopen with the new hints
	press(m, "H ")
	v := m.View()
	if !strings.Contains(v, "from LeetCode") || !strings.Contains(v, "Sort the array first.") || strings.Contains(v, "two pointers") {
		t.Fatalf("LeetCode's hints:\n%s", v)
	}
	if strings.Contains(ansi.Strip(m.prob.vp.View()), "Fix one number") {
		t.Fatal("the hints don't spoil the description")
	}
}

// w (or enter on the video) opens the video; W plays it in mpv; v stays the
// visualizer.
func TestWatchVideo(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 40)
	press(m, "Sw")
	press(m, "j\r")
	if strings.Join(f.videos, ",") != "3OamzN90kPg,3OamzN90kPg" {
		t.Fatalf("videos %v", f.videos)
	}
	if !strings.Contains(m.View(), "youtube.com/watch?v=3OamzN90kPg") {
		t.Error("the link isn't shown")
	}
	press(m, "W")
	if len(f.videos) != 2 || !strings.Contains(m.View(), "brew install mpv") {
		t.Fatalf("W without mpv says how to get it: %v", f.videos)
	}
	f.mpv = true
	press(m, "W")
	if f.videos[len(f.videos)-1] != "mpv:3OamzN90kPg" {
		t.Fatalf("W plays in mpv: %v", f.videos)
	}
	press(m, "v")
	if len(f.videos) != 3 {
		t.Fatal("v opened the video")
	}
	if m.prob.viz == nil {
		t.Fatal("v is the visualizer everywhere")
	}
}

// y copies NeetCode's code straight in over the starter, and asks first
// over code of yours.
func TestCopyNeetCode(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 40)
	press(m, "Sy")
	if len(f.replaced) != 1 || !strings.Contains(f.replaced[0], "python3:") || !strings.Contains(m.View(), "Copied NeetCode's Python 3 solution") {
		t.Fatalf("copied %v", f.replaced)
	}
	os.WriteFile(f.SolutionPath("3sum", "python3"), []byte("class Solution:\n    def threeSum(self, nums):\n        return mine\n"), 0o644)
	press(m, "y")
	if len(f.replaced) != 1 || !strings.Contains(m.View(), "Replace your Python 3 file with NeetCode's?") {
		t.Fatal("y over your code asks first")
	}
	press(m, "n")
	if len(f.replaced) != 1 || !strings.Contains(m.View(), "Left your file as it is") {
		t.Fatal("n keeps it")
	}
	press(m, "yy")
	if len(f.replaced) != 2 {
		t.Fatal("y, y replaces it")
	}
}

// Loading, missing and failing NeetCode.
func TestSolutionStates(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 100, 30)
	f.nc = nil
	press(m, "S")
	if !strings.Contains(m.View(), "No NeetCode solution for this one.") {
		t.Fatalf("empty:\n%s", m.View())
	}
	m, f = sideModel(t, termenv.Ascii, images.Blocks, 100, 30)
	f.nc, f.ncErr = nil, fmt.Errorf("GitHub's rate limit; try in 10 minutes")
	press(m, "S")
	if v := m.View(); !strings.Contains(v, "Could not reach NeetCode's repository: GitHub's rate limit") || !strings.Contains(v, "R tries again") {
		t.Fatalf("error:\n%s", v)
	}
	m, _ = sideModel(t, termenv.Ascii, images.Blocks, 100, 30)
	m.prob.side.tab = tabSols
	m.prob.side.ncLoading = true
	m.prob.render()
	if !strings.Contains(m.View(), "Fetching NeetCode's solution…") {
		t.Fatal("loading")
	}
}

// The thumbnail is kitty placeholders in Ghostty, blocks elsewhere; the
// rest reads the same.
func TestSideTabsBothTerminals(t *testing.T) {
	a, _ := sideModel(t, termenv.TrueColor, images.Blocks, 120, 40)
	b, _ := sideModel(t, termenv.TrueColor, images.Kitty, 120, 40)
	press(a, "Sj")
	press(b, "Sj")
	va, vb := a.View(), b.View()
	if !strings.Contains(va, "▀") || strings.Contains(va, "\U0010EEEE") {
		t.Error("Terminal.app draws the thumbnail in half blocks")
	}
	if !strings.Contains(vb, "\U0010EEEE") {
		t.Error("Ghostty draws the thumbnail with kitty placeholders")
	}
	for _, v := range []string{va, vb} {
		if !strings.Contains(ansi.Strip(v), "watch NeetCode's explanation") {
			t.Errorf("video card:\n%s", ansi.Strip(v))
		}
	}
}

func TestSideTabsResize(t *testing.T) {
	for _, keys := range []string{"S", "Sj", "S\r", "H  "} {
		m, _ := sideModel(t, termenv.TrueColor, images.Blocks, 120, 36)
		press(m, keys)
		checkResizes(t, m)
	}
}

// The tabs work in the split view's statement pane, and y there closes vim
// (saving), replaces the file and opens it again.
func TestSideTabsSplit(t *testing.T) {
	f := splitFake(t)
	f.nc, f.ncHints = neetFixture(t)
	d := drive(t, newTestModel(f), 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("hello 3sum.py")
	d.leader("\t")
	d.wait("focus: statement")
	d.keys("S")
	d.wait("NeetCode · recommended")
	d.keys("y")
	d.wait("Copied NeetCode's")
	m := d.done()
	if len(f.replaced) != 1 {
		t.Fatalf("replaced %v", f.replaced)
	}
	if m.prob.side.tab != tabSols || !m.prob.splitShown() || m.prob.split.pane == nil {
		t.Fatal("still on Solutions beside the editor")
	}
	checkFrame(t, m.View(), 120, 40)
}
