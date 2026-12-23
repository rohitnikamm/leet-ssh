package shapes

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func golden(t *testing.T, got string) {
	t.Helper()
	p := filepath.Join("testdata", strings.ReplaceAll(t.Name(), "/", "_")+".golden")
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (run with -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs:\n--- got\n%s\n--- want\n%s", p, got, want)
	}
}

func pic(d *Drawing) string { return strings.Join(d.Canvas.Plain(), "\n") + "\n-- " + d.Caption + "\n" }

func draw(t *testing.T, p Param, val string, w, h int, o Options) *Drawing {
	t.Helper()
	d, err := Draw(p, val, w, h, o)
	if err != nil || d == nil {
		t.Fatalf("Draw(%s, %q) = %v, %v", p.Name, val, d, err)
	}
	if d.Canvas.W > w {
		t.Errorf("%q is %d wide in %d", val, d.Canvas.W, w)
	}
	return d
}

var (
	tree  = Param{"root", "TreeNode", Binary}
	nary  = Param{"root", "integer", Nary}
	list  = Param{"head", "ListNode", List}
	grid  = Param{"grid", "character[][]", Grid2D}
	spans = Param{"intervals", "integer[][]", Spans}
	adj   = Param{"edges", "integer[][]", AdjGraph}
	edges = Param{"prerequisites", "integer[][]", EdgeGraph}
	heap  = Param{"nums", "integer[]", Heap}
	chars = Param{"s", "string", Chars}
	lists = Param{"lists", "ListNode[]", Lists}
)

// Each shape against the picture it should be.
func TestShapes(t *testing.T) {
	for _, c := range []struct {
		name string
		p    Param
		val  string
		w, h int
		o    Options
	}{
		{"tree", tree, "[1,2,3,4,5,null,8,null,null,6,7,9]", 60, 20, Options{Pos: -1}},
		{"tree_narrow", tree, "[1,2,3,4,5,null,8,null,null,6,7,9]", 24, 20, Options{Pos: -1}},
		{"tree_deep", tree, "[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30,31]", 40, 20, Options{Pos: -1}},
		{"tree_short", tree, "[1,2,3,4,5,6,7,8]", 60, 3, Options{Pos: -1}},
		{"tree_lefty", tree, "[1,2,null,3,null,4]", 60, 20, Options{Pos: -1}},
		{"tree_empty", tree, "[]", 60, 20, Options{Pos: -1}},
		{"nary", nary, "[1,null,3,2,4,null,5,6]", 60, 20, Options{Pos: -1}},
		{"list", list, "[1,2,3,4,5]", 60, 20, Options{Pos: -1}},
		{"list_cycle", list, "[3,2,0,-4]", 60, 20, Options{Pos: 1}},
		{"list_wrapped_cycle", list, "[1,2,3,4,5,6,7,8,9,10,11,12,13]", 30, 20, Options{Pos: 2}},
		{"grid", grid, `[["1","1","0","0"],["1","0","0","1"],["0","0","1","1"]]`, 60, 20, Options{}},
		{"matrix", Param{"matrix", "integer[][]", Grid2D}, `[[1,2,3],[4,5,6],[7,8,9]]`, 60, 20, Options{}},
		{"grid_big", grid, `[["1","0","1","0","1","0","1","0","1","0","1","0","1","0","1","0"],["0","1","0","1","0","1","0","1","0","1","0","1","0","1","0","1"],["1","1","1","1","1","1","1","1","1","1","1","1","1","1","1","1"]]`, 30, 3, Options{}},
		{"intervals", spans, `[[1,3],[2,6],[8,10],[15,18]]`, 50, 20, Options{}},
		{"adjacency", adj, `[[2,4],[1,3],[2,4],[1,3]]`, 50, 20, Options{}},
		{"edges", edges, `[[1,0],[2,1],[3,1],[3,2]]`, 50, 20, Options{}},
		{"edges_parts", edges, `[[0,1],[2,3],[4,4]]`, 50, 20, Options{}},
		{"heap_array", heap, `[3,2,1,5,6,4]`, 50, 20, Options{}},
		{"heap_tree", heap, `[3,2,1,5,6,4]`, 50, 20, Options{AsTree: true}},
		{"string", chars, `"abcabcbb"`, 50, 20, Options{}},
		{"string_wraps", chars, `"the quick brown fox"`, 24, 20, Options{}},
		{"lists", lists, `[[1,4,5],[1,3,4],[2,6]]`, 50, 20, Options{}},
	} {
		t.Run(c.name, func(t *testing.T) { golden(t, pic(draw(t, c.p, c.val, c.w, c.h, c.o))) })
	}
}

// While typing, the tree shows what is complete; a real mistake says
// where it is.
func TestPartialAndErrors(t *testing.T) {
	for _, c := range []struct {
		val   string
		nodes int // drawn, when there is no error
		col   int // the error's column, -1 for none
		msg   string
	}{
		{"[1,2,3,4,5,nul", 5, -1, ""},
		{"[1,2,", 2, -1, ""},
		{"[1,-", 1, -1, ""},
		{"[", 0, -1, ""},
		{"[1,2,3,,5]", 0, 7, "empty value at position 4"},
		{"[1,a,3]", 0, 3, `"a" is not a number or null (position 2)`},
		{"1,2,3]", 0, 0, "a list starts with ["},
		{"[1,2,3],,5", 0, 6, "the list ends at this ] but more follows"},
	} {
		tr, err := ParseTree(c.val, true)
		if c.col < 0 {
			if err != nil {
				t.Errorf("%q: %v", c.val, err)
				continue
			}
			n, _ := count(fromBinary(tr, 0))
			if n != c.nodes {
				t.Errorf("%q: %d nodes, want %d", c.val, n, c.nodes)
			}
			continue
		}
		pe, ok := err.(*ParseError)
		if !ok || pe.Col != c.col || pe.Msg != c.msg {
			t.Errorf("%q: %#v, want col %d %q", c.val, err, c.col, c.msg)
		}
	}
	// Not typing: an unclosed list is a mistake.
	if _, err := ParseTree("[1,2", false); err == nil || err.Error() != "the list needs a closing ]" {
		t.Errorf("closed: %v", err)
	}
	// Nested values draw once their brackets close.
	if d, err := Draw(grid, `[["1","0"],["0"`, 40, 10, Options{Partial: true}); d != nil || err != nil {
		t.Errorf("half a grid: %v, %v", d, err)
	}
	if _, err := Draw(grid, `[["1","0"],["0","1"]]x`, 40, 10, Options{}); err == nil {
		t.Error("trailing text should be an error")
	}
	if _, err := Draw(chars, `abc`, 40, 10, Options{}); err == nil {
		t.Error("a string without quotes should be an error")
	}
}

// A tree always fits the width it's given (when a single node does),
// closing up first and then dropping levels.
func TestTreeFits(t *testing.T) {
	val := "[10,20,30,40,50,60,70,80,90,100,110,120,130,140,150,160,170,180,190,200,210,220,230,240,250,260,270,280,290,300,310]"
	for w := 8; w <= 140; w++ {
		for _, h := range []int{1, 3, 5, 9, 20} {
			d := draw(t, tree, val, w, h, Options{})
			if d.Canvas.H > max(h, 1) {
				t.Fatalf("%d×%d: %d rows", w, h, d.Canvas.H)
			}
		}
	}
}

// Level order for N-ary trees: children follow their parent's null.
func TestParseNary(t *testing.T) {
	r, err := ParseNary("[1,null,2,3,4,5,null,null,6,7,null,8,null,9,10,null,null,11,null,12,null,13,null,null,14]", false)
	if err != nil {
		t.Fatal(err)
	}
	var walk func(n *NaryNode) string
	walk = func(n *NaryNode) string {
		s := n.Val
		if len(n.Children) > 0 {
			var cs []string
			for _, c := range n.Children {
				cs = append(cs, walk(c))
			}
			s += "(" + strings.Join(cs, " ") + ")"
		}
		return s
	}
	if got, want := walk(r), "1(2 3(6 7(11(14))) 4(8(12)) 5(9(13) 10))"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// metaData as LeetCode sends it decides the shapes.
func TestDetect(t *testing.T) {
	for _, c := range []struct {
		slug, md string
		tags     []string
		want     []Shape
	}{
		{"same-tree", `{"params":[{"name":"p","type":"TreeNode"},{"name":"q","type":"TreeNode"}],"return":{"type":"boolean"}}`, nil, []Shape{Binary, Binary}},
		{"n-ary-tree-preorder-traversal", `{"params":[{"name":"root","type":"integer"}]}`, nil, []Shape{Nary}},
		{"linked-list-cycle", `{"params":[{"name":"head","type":"ListNode"},{"name":"pos","type":"integer"}]}`, nil, []Shape{List, Pos}},
		{"number-of-islands", `{"params":[{"name":"grid","type":"character[][]"}]}`, nil, []Shape{Grid2D}},
		{"clone-graph", `{"params":[{"name":"edges","type":"integer[][]"}]}`, nil, []Shape{AdjGraph}},
		{"merge-intervals", `{"params":[{"name":"intervals","type":"integer[][]"}]}`, nil, []Shape{Spans}},
		{"course-schedule", `{"params":[{"name":"numCourses","type":"integer"},{"name":"prerequisites","type":"integer[][]"}]}`, nil, []Shape{None, EdgeGraph}},
		{"kth-largest-element-in-an-array", `{"params":[{"name":"nums","type":"integer[]"},{"name":"k","type":"integer"}]}`, []string{"Array", "Heap (Priority Queue)"}, []Shape{Heap, None}},
		{"two-sum", `{"params":[{"name":"nums","type":"integer[]"},{"name":"target","type":"integer"}]}`, []string{"Array"}, []Shape{Row, None}},
		{"word-search", `{"params":[{"name":"board","type":"character[][]"},{"name":"word","type":"string"}]}`, nil, []Shape{Grid2D, Chars}},
		{"merge-k-sorted-lists", `{"params":[{"name":"lists","type":"ListNode[]"}]}`, nil, []Shape{Lists}},
		{"lru-cache", `{"classname":"LRUCache","systemdesign":true}`, nil, nil},
	} {
		got := Detect(c.md, c.slug, c.tags)
		var shapes []Shape
		for _, p := range got {
			shapes = append(shapes, p.Shape)
		}
		if len(shapes) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.slug, shapes, c.want)
			continue
		}
		for i := range shapes {
			if shapes[i] != c.want[i] {
				t.Errorf("%s: %v, want %v", c.slug, shapes, c.want)
				break
			}
		}
	}
}

// A wrong tree beside the right one: the nodes that differ are hot.
func TestTreeDiff(t *testing.T) {
	want, _ := ParseTree("[4,2,7,1,3,6,9]", false)
	got, _ := ParseTree("[4,7,2,9,6,3,1]", false)
	a, b, ok := TreeDiff(want, got, 80, 9)
	if !ok {
		t.Fatal("should fit in 80")
	}
	hot := func(tr *Tree) (n int) {
		for _, row := range tr.Canvas.C {
			for _, cl := range row {
				if cl.K == NodeHot && cl.R > '0' && cl.R <= '9' {
					n++
				}
			}
		}
		return
	}
	if hot(a) != 6 || hot(b) != 6 {
		t.Errorf("hot nodes: %d and %d, want 6 and 6 (all but the root)", hot(a), hot(b))
	}
	same, _ := ParseTree("[1,2]", false)
	more, _ := ParseTree("[1,2,3]", false)
	a, b, _ = TreeDiff(same, more, 80, 9)
	if hot(a) != 0 || hot(b) != 1 {
		t.Errorf("a missing node: %d and %d hot, want 0 and 1", hot(a), hot(b))
	}
	if _, _, ok := TreeDiff(want, got, 12, 9); ok {
		t.Error("12 columns can't hold two trees")
	}
}
