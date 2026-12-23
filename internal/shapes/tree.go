package shapes

import (
	"fmt"

	"github.com/mattn/go-runewidth"
)

const (
	MaxLevels = 10 // deeper trees show their top levels
	MaxNodes  = 64
)

// tnode is a node placed for drawing.
type tnode struct {
	val   string
	kids  []*tnode
	left  bool // a binary node's only child on the left (or not)
	x, d  int  // centre column, depth
	hot   bool
	cur   bool
	ghost bool // present on the other side of a diff only
}

// Tree is a drawing of a tree with its caption.
type Tree struct {
	Canvas  *Canvas
	Caption string // "9 nodes · depth 4"
	Hidden  int    // levels left out to fit
}

// fromBinary turns a binary tree into drawing nodes, keeping which side a
// lone child is on (it is placed by in-order position, so sides show).
func fromBinary(t *TreeNode, d int) *tnode {
	if t == nil {
		return nil
	}
	n := &tnode{val: t.Val, d: d, cur: t.Cur}
	if l := fromBinary(t.Left, d+1); l != nil {
		l.left = true
		n.kids = append(n.kids, l)
	}
	if r := fromBinary(t.Right, d+1); r != nil {
		n.kids = append(n.kids, r)
	}
	return n
}

func fromNary(t *NaryNode, d int) *tnode {
	if t == nil {
		return nil
	}
	n := &tnode{val: t.Val, d: d}
	for _, c := range t.Children {
		n.kids = append(n.kids, fromNary(c, d+1))
	}
	return n
}

func count(n *tnode) (nodes, depth int) {
	if n == nil {
		return 0, 0
	}
	nodes = 1
	for _, k := range n.kids {
		c, d := count(k)
		nodes += c
		depth = max(depth, d)
	}
	return nodes, depth + 1
}

// cut keeps levels < keep (and at most MaxNodes nodes, breadth first).
func cut(n *tnode, keep int) *tnode {
	budget := MaxNodes
	var walk func(n *tnode) *tnode
	q := []*tnode{n}
	kept := map[*tnode]bool{}
	for len(q) > 0 && budget > 0 {
		x := q[0]
		q = q[1:]
		if x.d >= keep {
			continue
		}
		kept[x] = true
		budget--
		q = append(q, x.kids...)
	}
	walk = func(n *tnode) *tnode {
		c := *n
		c.kids = nil
		for _, k := range n.kids {
			if kept[k] {
				c.kids = append(c.kids, walk(k))
			}
		}
		return &c
	}
	return walk(n)
}

// place gives each node its centre column: binary trees by in-order
// position, N-ary trees with each parent over the middle of its children.
func place(n *tnode, binary bool, step, lw int) int {
	next := 0
	var walk func(n *tnode) (lo, hi int)
	walk = func(n *tnode) (lo, hi int) {
		if binary {
			var l, r *tnode
			for _, k := range n.kids {
				if k.left {
					l = k
				} else {
					r = k
				}
			}
			if l != nil {
				walk(l)
			}
			n.x = next*step + 1 + lw/2
			next++
			if r != nil {
				walk(r)
			}
			return n.x, n.x
		}
		if len(n.kids) == 0 {
			n.x = next*step + 1 + lw/2
			next++
			return n.x, n.x
		}
		lo, hi = 1<<30, -1
		for _, k := range n.kids {
			walk(k)
			lo, hi = min(lo, k.x), max(hi, k.x)
		}
		n.x = (lo + hi) / 2
		return lo, hi
	}
	walk(n)
	return next*step - (step - lw - 2)
}

// drawTree lays the tree out in at most w columns and h rows: it closes
// up the spacing first, then leaves out the deepest levels.
func drawTree(root *tnode, binary bool, w, h int, dim bool) *Tree {
	if root == nil {
		c := newCanvas(5, 1)
		c.put(0, 0, "empty", Faint, false)
		return &Tree{Canvas: c, Caption: "an empty tree"}
	}
	nodes, depth := count(root)
	lw := 1
	var widest func(n *tnode)
	widest = func(n *tnode) {
		lw = max(lw, runewidth.StringWidth(n.val))
		for _, k := range n.kids {
			widest(k)
		}
	}
	widest(root)
	caption := fmt.Sprintf("%d nodes · depth %d", nodes, depth)
	if nodes == 1 {
		caption = "1 node"
	}
	for keep := min(depth, MaxLevels); keep >= 1; keep-- {
		if 2*keep-1 > h && keep > 1 {
			continue
		}
		t := cut(root, keep)
		for _, gap := range []int{1, 0} {
			step := lw + 2 + gap
			width := place(t, binary, step, lw)
			if width <= w || keep == 1 && gap == 0 {
				tr := &Tree{Canvas: render(t, width, 2*keep-1, lw, dim).trim(), Caption: caption}
				if n, _ := count(t); n < nodes {
					tr.Hidden = depth - keep
					if tr.Hidden == 0 {
						tr.Caption += fmt.Sprintf(" · showing %d", n)
					}
				}
				return tr
			}
		}
	}
	return nil
}

func render(root *tnode, w, h, lw int, dim bool) *Canvas {
	c := newCanvas(w+1, h)
	edge := Edge
	if dim {
		edge = EdgeDim
	}
	var walk func(n *tnode)
	walk = func(n *tnode) {
		k := Node
		switch {
		case dim:
			k = NodeDim
		case n.hot:
			k = NodeHot
		case n.cur:
			k = NodeCur
		}
		label := n.val
		pad := lw - runewidth.StringWidth(label)
		label = spaces(pad-pad/2) + label + spaces(pad/2)
		c.pill(n.x-1-lw/2, 2*n.d, label, k)
		if len(n.kids) > 0 {
			y := 2*n.d + 1
			lo, hi := n.x, n.x
			for _, kid := range n.kids {
				lo, hi = min(lo, kid.x), max(hi, kid.x)
			}
			for x := lo; x <= hi; x++ {
				c.put(x, y, "─", edge, false)
			}
			for _, kid := range n.kids {
				switch {
				case kid.x == lo && kid.x == hi:
				case kid.x == lo:
					c.put(kid.x, y, "╭", edge, false)
				case kid.x == hi:
					c.put(kid.x, y, "╮", edge, false)
				default:
					c.put(kid.x, y, "┬", edge, false)
				}
			}
			var j string
			child := false
			for _, kid := range n.kids {
				child = child || kid.x == n.x
			}
			switch {
			case lo == hi: // one child straight below
				j = "│"
			case n.x == lo:
				j = "├"
				if !child {
					j = "╰"
				}
			case n.x == hi:
				j = "┤"
				if !child {
					j = "╯"
				}
			case child:
				j = "┼"
			default:
				j = "┴"
			}
			c.put(n.x, y, j, edge, false)
			for _, kid := range n.kids {
				walk(kid)
			}
		}
	}
	walk(root)
	return c
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}

// BinaryTree draws a TreeNode within w×h cells.
func BinaryTree(t *TreeNode, w, h int, dim bool) *Tree {
	return drawTree(fromBinary(t, 0), true, w, h, dim)
}

// NaryTree draws an N-ary tree within w×h cells.
func NaryTree(t *NaryNode, w, h int, dim bool) *Tree {
	return drawTree(fromNary(t, 0), false, w, h, dim)
}

// TreeDiff draws two binary trees side by side ("expected", "yours"),
// the nodes that differ (other value, or missing on the other side)
// highlighted. ok is false when they don't fit in w.
func TreeDiff(want, got *TreeNode, w, h int) (a, b *Tree, ok bool) {
	ta, tb := fromBinary(want, 0), fromBinary(got, 0)
	mark(ta, tb)
	half := (w - 4) / 2
	if half < 8 {
		return nil, nil, false
	}
	a, b = drawTree(ta, true, half, h, false), drawTree(tb, true, half, h, false)
	if a == nil || b == nil || a.Canvas.W > half+1 || b.Canvas.W > half+1 {
		return nil, nil, false
	}
	return a, b, true
}

// mark flags nodes that differ between two trees, position by position.
func mark(a, b *tnode) {
	side := func(n *tnode, left bool) *tnode {
		if n == nil {
			return nil
		}
		for _, k := range n.kids {
			if k.left == left {
				return k
			}
		}
		return nil
	}
	var walk func(a, b *tnode)
	walk = func(a, b *tnode) {
		switch {
		case a == nil && b == nil:
			return
		case a == nil:
			flagAll(b)
			return
		case b == nil:
			flagAll(a)
			return
		}
		if a.val != b.val {
			a.hot, b.hot = true, true
		}
		walk(side(a, true), side(b, true))
		walk(side(a, false), side(b, false))
	}
	walk(a, b)
}

func flagAll(n *tnode) {
	n.hot = true
	for _, k := range n.kids {
		flagAll(k)
	}
}
