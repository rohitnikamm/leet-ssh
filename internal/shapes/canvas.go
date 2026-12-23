// Package shapes draws test case values the way they are meant: a
// TreeNode array as a tree, a ListNode array as a chain (with its cycle),
// a grid of "1"/"0" as land and water, intervals on a number line, a
// matrix as a table, an array with its indices. It knows nothing about
// colours: every cell carries a Kind that the TUI styles.
package shapes

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// Kind is what a cell is, for styling.
type Kind uint8

const (
	Blank   Kind = iota
	Text         // values
	Muted        // labels
	Faint        // indices, axes, notes
	Edge         // tree and list connectors
	Node         // a node's pill (label on a soft background)
	NodeHot      // a node that differs (Wrong Answer)
	NodeDim      // the last good drawing behind an error
	Gold         // the cycle arc
	Bad          // error text and its underline
	Land         // grid cells
	Water
	ToneA // table cells, alternating
	ToneB
	Bar0 // interval bars
	Bar1
	Bar2
	Bar3
	EdgeDim
	NodeCur // a node a variable points at (the visualizer)
)

// Cell is one character cell.
type Cell struct {
	R    rune // 0: empty; -1: the right half of a wide character
	K    Kind
	Bold bool
}

// Canvas is a grid of cells.
type Canvas struct {
	W, H int
	C    [][]Cell
}

func newCanvas(w, h int) *Canvas {
	c := &Canvas{W: max(w, 0), H: max(h, 0)}
	c.C = make([][]Cell, c.H)
	for y := range c.C {
		c.C[y] = make([]Cell, c.W)
	}
	return c
}

// put writes s at (x, y), clipped to the canvas; it returns the column
// after it.
func (c *Canvas) put(x, y int, s string, k Kind, bold bool) int {
	if y < 0 || y >= c.H {
		return x + runewidth.StringWidth(s)
	}
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if rw == 0 {
			continue
		}
		if x >= 0 && x+rw <= c.W {
			c.C[y][x] = Cell{R: r, K: k, Bold: bold}
			for i := 1; i < rw; i++ {
				c.C[y][x+i] = Cell{R: -1, K: k}
			}
		}
		x += rw
	}
	return x
}

// at is the rune at (x, y) (0 outside or empty).
func (c *Canvas) at(x, y int) rune {
	if y < 0 || y >= c.H || x < 0 || x >= c.W {
		return 0
	}
	return c.C[y][x].R
}

// Plain is the canvas as text (for tests and colourless terminals).
func (c *Canvas) Plain() []string {
	out := make([]string, c.H)
	for y, row := range c.C {
		var b strings.Builder
		for _, cl := range row {
			switch {
			case cl.R == -1:
			case cl.R == 0:
				b.WriteByte(' ')
			default:
				b.WriteRune(cl.R)
			}
		}
		out[y] = strings.TrimRight(b.String(), " ")
	}
	return out
}

// trim drops empty rows at the bottom and empty columns at the right.
func (c *Canvas) trim() *Canvas {
	h, w := 0, 0
	for y, row := range c.C {
		for x, cl := range row {
			if cl.R != 0 {
				h = max(h, y+1)
				w = max(w, x+1)
			}
		}
	}
	out := newCanvas(w, h)
	for y := 0; y < h; y++ {
		copy(out.C[y], c.C[y][:w])
	}
	return out
}

// pill draws a node "▐ label ▌" at (x, y) and returns its width.
func (c *Canvas) pill(x, y int, label string, k Kind) int {
	c.put(x, y, "▐", k, false)
	end := c.put(x+1, y, label, k, true)
	c.put(end, y, "▌", k, false)
	return end + 1 - x
}

// dim turns the drawing into its faded form (the last good value shown
// behind an error).
func (c *Canvas) dim() {
	for _, row := range c.C {
		for i, cl := range row {
			switch cl.K {
			case Blank:
			case Node, NodeHot, NodeCur, Land, Water, ToneA, ToneB, Bar0, Bar1, Bar2, Bar3:
				row[i].K, row[i].Bold = NodeDim, false
			default:
				row[i].K, row[i].Bold = EdgeDim, false
			}
		}
	}
}
