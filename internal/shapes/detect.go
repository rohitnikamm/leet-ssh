package shapes

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Shape is how a parameter is drawn.
type Shape uint8

const (
	None      Shape = iota
	Binary          // TreeNode
	Nary            // N-ary tree in level order with null separators
	List            // ListNode (a pos parameter beside it makes a cycle)
	Lists           // ListNode[]
	Grid2D          // any 2-D array: land and water, or a table
	Spans           // intervals
	AdjGraph        // adjacency list
	EdgeGraph       // edge list
	Row             // 1-D array
	Chars           // a string, letter by letter
	Heap            // a 1-D array that may be shown as a heap
	Pos             // a linked list's cycle position (drawn with the list)
)

// Param is one parameter of a question.
type Param struct {
	Name, Type string
	Shape      Shape
}

var (
	reSpans = regexp.MustCompile(`(?i)interval|meeting|range|firstlist|secondlist`)
	reEdges = regexp.MustCompile(`(?i)^(edges|prerequisites|connections|roads|flights|times|pairs|edgelist|trust|dislikes|paths)$`)
)

// Detect reads a question's metaData and says how each parameter is
// drawn. slug and tags decide what the types alone can't (an N-ary tree
// is typed "integer"; clone-graph's adjacency list is "integer[][]").
func Detect(metaData, slug string, tags []string) []Param {
	var md struct {
		Params []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"params"`
	}
	if json.Unmarshal([]byte(metaData), &md) != nil {
		return nil
	}
	heap := false
	for _, t := range tags {
		heap = heap || strings.HasPrefix(t, "Heap")
	}
	var out []Param
	sawList := false
	for _, p := range md.Params {
		t := strings.ToLower(strings.ReplaceAll(p.Type, " ", ""))
		s := None
		switch {
		case t == "treenode":
			s = Binary
		case t == "listnode":
			s, sawList = List, true
		case t == "listnode[]" || t == "list<listnode>":
			s = Lists
		case strings.Contains(slug, "n-ary") && (t == "integer" || t == "node" || t == "integer[]"):
			s = Nary
		case sawList && p.Name == "pos" && t == "integer":
			s = Pos
		case strings.HasSuffix(t, "[][]") || strings.HasPrefix(t, "list<list<"):
			switch {
			case slug == "clone-graph" || p.Name == "graph" || p.Name == "adjList" || p.Name == "rooms":
				s = AdjGraph
			case reSpans.MatchString(p.Name):
				s = Spans
			case reEdges.MatchString(p.Name):
				s = EdgeGraph
			default:
				s = Grid2D
			}
		case strings.HasSuffix(t, "[]") || strings.HasPrefix(t, "list<"):
			s = Row
			if heap && (strings.HasPrefix(t, "integer") || strings.HasPrefix(t, "list<integer")) {
				s = Heap
			}
		case t == "string":
			s = Chars
		}
		out = append(out, Param{Name: p.Name, Type: p.Type, Shape: s})
	}
	return out
}

// Options are the drawing's switches.
type Options struct {
	Pos     int  // the list's cycle position (-1: none)
	AsTree  bool // a Heap array drawn as a tree
	Partial bool // the value is still being typed
	Dim     bool // the last good drawing behind an error
}

// Draw parses val as p and draws it in w×h cells. A nil drawing and nil
// error mean the value isn't drawn (a number, a word that's too long).
func Draw(p Param, val string, w, h int, o Options) (*Drawing, error) {
	val = strings.TrimSpace(val)
	switch p.Shape {
	case Binary:
		t, err := ParseTree(val, o.Partial)
		if err != nil {
			return nil, err
		}
		return treeDrawing(BinaryTree(t, w, h, o.Dim)), nil
	case Nary:
		t, err := ParseNary(val, o.Partial)
		if err != nil {
			return nil, err
		}
		return treeDrawing(NaryTree(t, w, h, o.Dim)), nil
	case List:
		v, err := ParseList(val, o.Partial)
		if err != nil {
			return nil, err
		}
		return LinkedList(v, o.Pos, w, o.Dim), nil
	case Heap:
		if o.AsTree {
			t, err := ParseTree(val, o.Partial)
			if err != nil {
				return nil, err
			}
			d := treeDrawing(BinaryTree(t, w, h, o.Dim))
			d.Caption += " · as a heap"
			return d, nil
		}
		fallthrough
	case Row, Chars, Lists, Grid2D, Spans, AdjGraph, EdgeGraph:
	default:
		return nil, nil
	}
	if o.Partial && !complete(val) {
		return nil, nil // nested values are drawn once they close
	}
	v, err := ParseJSON(val)
	if err != nil {
		return nil, err
	}
	switch p.Shape {
	case Chars:
		s, ok := v.(string)
		if !ok {
			return nil, &ParseError{0, len(val), "a string goes in double quotes"}
		}
		if s == "" || len([]rune(s)) > 64 {
			return nil, nil
		}
		var cs []string
		for _, r := range s {
			cs = append(cs, string(r))
		}
		d := Array(cs, w, o.Dim)
		d.Caption = fmt.Sprintf("%d characters", len(cs))
		return d, nil
	case Row, Heap:
		xs, ok := v.([]any)
		if !ok {
			return nil, &ParseError{0, 1, "a list starts with ["}
		}
		return Array(strs(xs), w, o.Dim), nil
	}
	rows, err := rows2D(v)
	if err != nil {
		return nil, err
	}
	switch p.Shape {
	case Lists:
		return chains(rows, w, h, o.Dim), nil
	case Spans:
		var iv [][2]float64
		var labels []string
		for _, r := range rows {
			if len(r) != 2 {
				return Grid(rows, w, h, o.Dim), nil
			}
			a, e1 := strconv.ParseFloat(r[0], 64)
			b, e2 := strconv.ParseFloat(r[1], 64)
			if e1 != nil || e2 != nil {
				return Grid(rows, w, h, o.Dim), nil
			}
			iv = append(iv, [2]float64{a, b})
			labels = append(labels, "["+r[0]+","+r[1]+"]")
		}
		return Intervals(iv, labels, w, o.Dim), nil
	case AdjGraph:
		base := 1
		if p.Name == "graph" || p.Name == "rooms" {
			base = 0
		}
		var labels []string
		var edges [][2]string
		for i, r := range rows {
			me := strconv.Itoa(i + base)
			labels = append(labels, me)
			for _, x := range r {
				edges = append(edges, [2]string{me, x})
			}
		}
		return Graph(labels, edges, w, h, o.Dim), nil
	case EdgeGraph:
		seen := map[string]bool{}
		var labels []string
		var edges [][2]string
		for _, r := range rows {
			if len(r) < 2 {
				return Grid(rows, w, h, o.Dim), nil
			}
			for _, x := range r[:2] {
				if !seen[x] {
					seen[x] = true
					labels = append(labels, x)
				}
			}
			edges = append(edges, [2]string{r[0], r[1]})
		}
		sort.SliceStable(labels, func(i, j int) bool { return numLess(labels[i], labels[j]) })
		return Graph(labels, edges, w, h, o.Dim), nil
	}
	return Grid(rows, w, h, o.Dim), nil
}

func treeDrawing(t *Tree) *Drawing {
	cap := t.Caption
	if t.Hidden > 0 {
		cap += fmt.Sprintf(" · %d deeper level%s not shown", t.Hidden, map[bool]string{true: "s"}[t.Hidden > 1])
	}
	return &Drawing{Canvas: t.Canvas, Caption: cap}
}

// complete says whether brackets and quotes balance.
func complete(s string) bool {
	depth, quote, esc := 0, false, false
	for _, r := range s {
		switch {
		case esc:
			esc = false
		case quote && r == '\\':
			esc = true
		case r == '"':
			quote = !quote
		case quote:
		case r == '[' || r == '{':
			depth++
		case r == ']' || r == '}':
			depth--
		}
	}
	return depth == 0 && !quote && s != ""
}

func strs(xs []any) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = str(x)
	}
	return out
}

func rows2D(v any) ([][]string, error) {
	xs, ok := v.([]any)
	if !ok {
		return nil, &ParseError{0, 1, "a list of lists starts with [["}
	}
	out := make([][]string, len(xs))
	for i, x := range xs {
		r, ok := x.([]any)
		if !ok {
			return nil, &ParseError{0, 1, fmt.Sprintf("row %d is not a list", i+1)}
		}
		out[i] = strs(r)
	}
	return out, nil
}

func numLess(a, b string) bool {
	x, e1 := strconv.ParseFloat(a, 64)
	y, e2 := strconv.ParseFloat(b, 64)
	if e1 == nil && e2 == nil {
		return x < y
	}
	return a < b
}

// chains draws ListNode[] as one chain per row.
func chains(rows [][]string, w, h int, dim bool) *Drawing {
	var parts []*Canvas
	total := 0
	for i, r := range rows {
		if total >= h {
			break
		}
		d := LinkedList(r, -1, w-4, dim)
		c := newCanvas(d.Canvas.W+4, d.Canvas.H+1)
		c.put(0, 0, strconv.Itoa(i), Faint, false)
		for y := 0; y < d.Canvas.H; y++ {
			copy(c.C[y][4:], d.Canvas.C[y])
		}
		parts = append(parts, c)
		total += c.H
	}
	wd := 1
	for _, p := range parts {
		wd = max(wd, p.W)
	}
	out := newCanvas(wd, max(total, 1))
	y := 0
	for _, p := range parts {
		for r := 0; r < p.H; r++ {
			copy(out.C[y+r], p.C[r])
		}
		y += p.H
	}
	cap := fmt.Sprintf("%d lists", len(rows))
	if len(parts) < len(rows) {
		cap += fmt.Sprintf(" · showing %d", len(parts))
	}
	return &Drawing{out.trim(), cap}
}
