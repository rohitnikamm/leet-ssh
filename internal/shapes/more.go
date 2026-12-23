package shapes

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"
)

// Drawing is any shape's picture and its caption.
type Drawing struct {
	Canvas  *Canvas
	Caption string
}

// LinkedList draws "1 → 2 → 3 → ∅" (wrapping onto more rows in w), or
// with pos ≥ 0 the last node's next pointing back to index pos: a gold
// arc under the chain, "▲ cycle back to index 1".
func LinkedList(vals []string, pos int, w int, dim bool) *Drawing {
	k := Node
	if dim {
		k = NodeDim
	}
	if len(vals) == 0 {
		c := newCanvas(1, 1)
		c.put(0, 0, "∅", Faint, false)
		return &Drawing{c, "an empty list"}
	}
	cycle := pos >= 0 && pos < len(vals)
	// Lay out rows of nodes that fit in w.
	type at struct{ x, y, wd int }
	var place []at
	x, y := 0, 0
	rowH := 2
	for i, v := range vals {
		wd := runewidth.StringWidth(v) + 2
		tail := 3
		if i == len(vals)-1 {
			tail = 3
			if cycle {
				tail = 2
			}
		}
		if x > 0 && x+wd+tail > w {
			x, y = 0, y+rowH
		}
		place = append(place, at{x, y, wd})
		x += wd + 3
	}
	last := place[len(place)-1]
	c := newCanvas(max(w, last.x+last.wd+3), last.y+4)
	for i, v := range vals {
		p := place[i]
		c.pill(p.x, p.y, v, k)
		end := p.x + p.wd
		if i < len(vals)-1 {
			if place[i+1].y == p.y {
				c.put(end, p.y, " → ", Faint, false)
			} else {
				c.put(end, p.y, " ↵", Faint, false)
			}
		} else if !cycle {
			c.put(end, p.y, " → ∅", Faint, false)
		}
	}
	caption := fmt.Sprintf("%d nodes", len(vals))
	if cycle {
		t := place[pos]
		tx := t.x + t.wd/2
		lx := last.x + last.wd
		if t.y == last.y {
			c.put(lx, last.y, "─╮", Gold, false)
			ay := last.y + 1
			c.put(tx, ay, "╰", Gold, false)
			for x := tx + 1; x < lx+1; x++ {
				c.put(x, ay, "─", Gold, false)
			}
			c.put(lx+1, ay, "╯", Gold, false)
			c.put(tx, ay+1, "▲ cycle back to index "+strconv.Itoa(pos), Gold, false)
		} else {
			c.put(lx, last.y, " ↺", Gold, false)
			c.put(0, last.y+1, fmt.Sprintf("↺ back to index %d (%s)", pos, vals[pos]), Gold, false)
		}
		caption += " · a cycle"
	}
	return &Drawing{c.trim(), caption}
}

// Grid draws a 2-D grid: "1"/"0" (or land/water letters) as land and
// water, anything else as a table with alternating tones; row and column
// indices round it. Past w×h it shows the top-left corner.
func Grid(rows [][]string, w, h int, dim bool) *Drawing {
	if len(rows) == 0 {
		c := newCanvas(2, 1)
		c.put(0, 0, "[]", Faint, false)
		return &Drawing{c, "empty"}
	}
	nr, nc := len(rows), 0
	cellW := 1
	island := true
	for _, r := range rows {
		nc = max(nc, len(r))
		for _, v := range r {
			cellW = max(cellW, runewidth.StringWidth(v))
			if v != "1" && v != "0" && v != "L" && v != "W" {
				island = false
			}
		}
	}
	cw := cellW + 3
	idxW := len(strconv.Itoa(nr-1)) + 1
	showC := min(nc, max((w-idxW)/cw, 1))
	showR := min(nr, max(h-1, 1))
	c := newCanvas(idxW+showC*cw+1, showR+1)
	for j := 0; j < showC; j++ {
		c.put(idxW+j*cw+1, 0, strconv.Itoa(j), Faint, false)
	}
	for i := 0; i < showR; i++ {
		c.put(0, i+1, strconv.Itoa(i), Faint, false)
		for j := 0; j < showC && j < len(rows[i]); j++ {
			v := rows[i][j]
			k := ToneA
			if (i+j)%2 == 1 {
				k = ToneB
			}
			bold := false
			if island {
				k, bold = Water, false
				if v == "1" || v == "L" {
					k, bold = Land, true
				}
			}
			pad := cellW - runewidth.StringWidth(v)
			c.put(idxW+j*cw, i+1, " "+v+spaces(pad)+"  ", k, bold)
		}
	}
	caption := fmt.Sprintf("%d × %d", nr, nc)
	if island {
		caption += " · 1 = land, 0 = water"
	}
	if showR < nr || showC < nc {
		caption += fmt.Sprintf(" · showing %d × %d", showR, showC)
	}
	return dimmed(&Drawing{c.trim(), caption}, dim)
}

// Intervals draws [a,b] pairs as bars on a number line.
func Intervals(iv [][2]float64, labels []string, w int, dim bool) *Drawing {
	if len(iv) == 0 {
		c := newCanvas(2, 1)
		c.put(0, 0, "[]", Faint, false)
		return &Drawing{c, "no intervals"}
	}
	lo, hi := iv[0][0], iv[0][1]
	labelW := 0
	for i, p := range iv {
		lo, hi = math.Min(lo, p[0]), math.Max(hi, p[1])
		labelW = max(labelW, runewidth.StringWidth(labels[i]))
	}
	tick := niceStep((hi - lo) / 4)
	lo = math.Floor(lo/tick) * tick
	hi = math.Ceil(hi/tick) * tick
	if hi == lo {
		hi = lo + tick
	}
	span := max(w-labelW-4, 10)
	scale := float64(span) / (hi - lo)
	col := func(v float64) int { return int(math.Round((v - lo) * scale)) }
	rows := min(len(iv), 12)
	c := newCanvas(span+labelW+4, rows+2)
	for i := 0; i < rows; i++ {
		a, b := col(iv[i][0]), col(iv[i][1])
		c.put(a, i, strings.Repeat("█", max(b-a+1, 1)), Bar0+Kind(i%4), false)
		c.put(max(b, a)+2, i, labels[i], Faint, false)
	}
	for x := 0; x <= span; x++ {
		c.put(x, rows, "─", Faint, false)
	}
	for t := lo; t <= hi+tick/2; t += tick {
		x := col(t)
		c.put(x, rows, "┬", Faint, false)
		s := strconv.FormatFloat(t, 'f', -1, 64)
		c.put(max(x-len(s)/2, 0), rows+1, s, Faint, false)
	}
	caption := fmt.Sprintf("%d intervals", len(iv))
	if rows < len(iv) {
		caption += fmt.Sprintf(" · showing %d", rows)
	}
	return dimmed(&Drawing{c.trim(), caption}, dim)
}

func niceStep(x float64) float64 {
	if x <= 0 {
		return 1
	}
	p := math.Pow(10, math.Floor(math.Log10(x)))
	for _, m := range []float64{1, 2, 5, 10} {
		if m*p >= x {
			return math.Max(m*p, 1)
		}
	}
	return 10 * p
}

// Array draws values in a row with their indices under them; a long one
// wraps to more rows.
func Array(vals []string, w int, dim bool) *Drawing {
	if len(vals) == 0 {
		c := newCanvas(2, 1)
		c.put(0, 0, "[]", Faint, false)
		return &Drawing{c, "empty"}
	}
	cellW := 1
	for i, v := range vals {
		cellW = max(cellW, runewidth.StringWidth(v), len(strconv.Itoa(i)))
	}
	cw := cellW + 2
	per := max(w/cw, 1)
	rows := (len(vals) + per - 1) / per
	rows = min(rows, 6)
	c := newCanvas(min(per, len(vals))*cw, rows*3)
	shown := 0
	for i, v := range vals {
		r := i / per
		if r >= rows {
			break
		}
		x := (i % per) * cw
		k := ToneA
		if i%2 == 1 {
			k = ToneB
		}
		pad := cellW - runewidth.StringWidth(v)
		c.put(x, r*3, " "+spaces(pad/2)+v+spaces(pad-pad/2)+" ", k, false)
		is := strconv.Itoa(i)
		c.put(x+1+(cellW-len(is))/2, r*3+1, is, Faint, false)
		shown++
	}
	caption := fmt.Sprintf("length %d", len(vals))
	if shown < len(vals) {
		caption += fmt.Sprintf(" · showing %d", shown)
	}
	return dimmed(&Drawing{c.trim(), caption}, dim)
}

// Graph draws nodes and edges: breadth first from each unreached node
// in order, each node under the one it was reached from, the edges that
// drawing can't show listed below. Past 20 nodes, or too wide, it is a
// table of neighbours.
func Graph(labels []string, edges [][2]string, w, h int, dim bool) *Drawing {
	n := len(labels)
	adj := map[string][]string{}
	pair := map[[2]string]bool{}
	ne := 0
	for _, e := range edges {
		a, b := e[0], e[1]
		k := [2]string{min(a, b), max(a, b)}
		if pair[k] {
			continue
		}
		pair[k] = true
		ne++
		adj[a] = append(adj[a], b)
		if a != b {
			adj[b] = append(adj[b], a)
		}
		for _, x := range []string{a, b} {
			found := false
			for _, l := range labels {
				found = found || l == x
			}
			if !found {
				labels = append(labels, x)
				n++
			}
		}
	}
	caption := fmt.Sprintf("%d nodes · %d edges", n, ne)
	if n == 0 {
		c := newCanvas(5, 1)
		c.put(0, 0, "empty", Faint, false)
		return &Drawing{c, "no nodes"}
	}
	if n <= 20 {
		seen := map[string]bool{}
		tree := map[[2]string]bool{}
		var roots []*tnode
		for _, s := range labels {
			if seen[s] {
				continue
			}
			seen[s] = true
			root := &tnode{val: s}
			q := []*tnode{root}
			for len(q) > 0 {
				x := q[0]
				q = q[1:]
				ns := append([]string(nil), adj[x.val]...)
				sort.SliceStable(ns, func(i, j int) bool { return numLess(ns[i], ns[j]) })
				for _, y := range ns {
					if seen[y] {
						continue
					}
					seen[y] = true
					tree[[2]string{min(x.val, y), max(x.val, y)}] = true
					k := &tnode{val: y, d: x.d + 1}
					x.kids = append(x.kids, k)
					q = append(q, k)
				}
			}
			roots = append(roots, root)
		}
		var extra []string
		for k := range pair {
			if !tree[k] {
				extra = append(extra, k[0]+"—"+k[1])
			}
		}
		sort.Strings(extra)
		var parts []*Canvas
		total := 0
		for _, r := range roots {
			t := drawTree(r, false, w, h-2, dim)
			parts = append(parts, t.Canvas)
			total += t.Canvas.W + 3
		}
		if total-3 <= w {
			hh := 0
			for _, p := range parts {
				hh = max(hh, p.H)
			}
			c := newCanvas(total, hh+2)
			x := 0
			for _, p := range parts {
				for y := 0; y < p.H; y++ {
					copy(c.C[y][x:], p.C[y])
				}
				x += p.W + 3
			}
			if len(extra) > 0 {
				c.W = max(c.W, w)
				for y := range c.C {
					c.C[y] = append(c.C[y], make([]Cell, c.W-len(c.C[y]))...)
				}
				c.put(0, hh+1, "also joined: "+strings.Join(extra, "  "), Faint, false)
			}
			if len(roots) > 1 {
				caption += fmt.Sprintf(" · %d parts", len(roots))
			}
			return &Drawing{c.trim(), caption}
		}
	}
	// A table: "1 → 2, 4".
	rows := min(n, max(h, 1))
	c := newCanvas(w, rows)
	iw := 1
	for _, l := range labels {
		iw = max(iw, len(l))
	}
	for i := 0; i < rows; i++ {
		x := c.put(0, i, fmt.Sprintf("%*s", iw, labels[i]), Text, true)
		x = c.put(x, i, " → ", Faint, false)
		c.put(x, i, strings.Join(adj[labels[i]], ", "), Text, false)
	}
	if rows < n {
		caption += fmt.Sprintf(" · showing %d", rows)
	}
	d := &Drawing{c.trim(), caption}
	if dim {
		d.Canvas.dim()
	}
	return d
}

func dimmed(d *Drawing, dim bool) *Drawing {
	if dim {
		d.Canvas.dim()
	}
	return d
}
