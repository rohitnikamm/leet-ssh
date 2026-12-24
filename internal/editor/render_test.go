package editor

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"
)

func longFile() string {
	var b strings.Builder
	b.WriteString("class Solution:\n    def f(self, nums):\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&b, "        x%d = nums[%d] + %d  # %s\n", i, i, i, strings.Repeat("note ", i%30))
	}
	return b.String()
}

// Every row is exactly as wide as asked, and the cursor stays on screen
// through resizes.
func TestViewSizes(t *testing.T) {
	e, _ := ed(t, "python3", longFile())
	e.SetCursor(Pos{90, 60})
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}, {60, 20}, {30, 6}, {120, 40}} {
		out := e.View(sz.w, sz.h, true)
		lines := strings.Split(out, "\n")
		if len(lines) != sz.h {
			t.Fatalf("%dx%d: %d rows", sz.w, sz.h, len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w != sz.w {
				t.Errorf("%dx%d: row %d is %d wide", sz.w, sz.h, i, w)
			}
		}
		row := e.cur.Line - e.top
		if row < 0 || row >= sz.h-1 {
			t.Errorf("%dx%d: cursor's line %d not in view (top %d)", sz.w, sz.h, e.cur.Line, e.top)
		}
		x := displayCol(e.buf.lines[e.cur.Line], e.cur.Col) - e.left
		if x < 0 || x >= e.textCols() {
			t.Errorf("%dx%d: cursor column %d not in view", sz.w, sz.h, x)
		}
	}
}

func TestViewGolden(t *testing.T) {
	e, _ := ed(t, "python3", "class Solution:\n    def twoSum(self, nums, target):\n        seen = {}  # value -> index\n        for i, n in enumerate(nums):\n            if target - n in seen:\n                return [seen[target - n], |i]\n        return []\n")
	e.SetLook(testPalette, termenv.Ascii)
	golden.RequireEqual(t, []byte(e.View(60, 10, true)))
}

func TestViewColours(t *testing.T) {
	e, _ := ed(t, "python3", "def f(): return 1|")
	e.SetLook(testPalette, termenv.TrueColor)
	out := e.View(40, 3, true)
	// def in the keyword colour, 1 in the number colour.
	if !strings.Contains(out, "167;231;48;2;38;35;58mdef") {
		t.Errorf("def is not a keyword:\n%q", out)
	}
	if !strings.Contains(out, "38;2;235;111;146;48;2;38;35;58m1") {
		t.Errorf("1 is not a number:\n%q", out)
	}
	// The bar shows the keys and where the cursor is.
	bar := ansi.Strip(strings.Split(out, "\n")[2])
	if !strings.Contains(bar, "ctrl+s save") || !strings.Contains(bar, "Ln 1, Col 18") {
		t.Errorf("bar %q", bar)
	}
}

func TestBarModes(t *testing.T) {
	e, _ := ed(t, "python3", "abc abc|")
	bar := func() string {
		lines := strings.Split(ansi.Strip(e.View(80, 4, true)), "\n")
		return lines[len(lines)-1]
	}
	keys(e, "ctrl+f")
	typ(e, "abc")
	if b := bar(); !strings.Contains(b, "⌕ abc") || !strings.Contains(b, "of 2") {
		t.Errorf("find bar %q", b)
	}
	keys(e, "esc", "ctrl+g")
	typ(e, "1")
	if b := bar(); !strings.Contains(b, "Go to line 1") {
		t.Errorf("goto bar %q", b)
	}
	keys(e, "esc")
	typ(e, "x")
	if b := bar(); !strings.Contains(b, "●") {
		t.Errorf("no modified mark: %q", b)
	}
	// Narrow: hints drop off, the position stays.
	lines := strings.Split(ansi.Strip(e.View(34, 4, true)), "\n")
	if b := lines[3]; !strings.Contains(b, "Ln 1") || ansi.StringWidth(b) != 34 {
		t.Errorf("narrow bar %q", b)
	}
}

// A session that drops saves from another goroutine while keys arrive.
func TestRace(t *testing.T) {
	e, _ := openFile(t, "x = 1\n")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			typ(e, "a")
			e.View(40, 10, true)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = e.Save()
		}
	}()
	wg.Wait()
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
}
