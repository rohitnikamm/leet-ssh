package leetcode

import (
	"slices"
	"testing"
)

func TestExampleOutputs(t *testing.T) {
	design := "<pre><strong>Input</strong>\n[&quot;LRUCache&quot;, &quot;get&quot;]\n[[2], [1]]\n<strong>Output</strong>\n[null, -1]\n\n<strong>Explanation</strong>\nLRUCache c = new LRUCache(2);\n</pre>"
	if got := ExampleOutputs(design); !slices.Equal(got, []string{"[null, -1]"}) {
		t.Fatalf("design: the output is on the line after Output: %q", got)
	}
	q := threeSum(t)
	if got := ExampleOutputs(q.Content); !slices.Equal(got, []string{"[[-1,-1,2],[-1,0,1]]", "[]", "[[0,0,0]]"}) {
		t.Fatalf("3sum %q", got)
	}
	newer := `<div class="example-block"><p><strong>Input:</strong> <span class="example-io">s = "babad"</span></p><p><strong>Output:</strong> <span class="example-io">&quot;bab&quot;</span></p></div>`
	if got := ExampleOutputs(newer); !slices.Equal(got, []string{`"bab"`}) {
		t.Fatalf("example-block %q", got)
	}
}

func TestSameOutput(t *testing.T) {
	for _, c := range []struct {
		got, want   string
		ok, inOrder bool
	}{
		{"[1,2]", "[1,2]", true, true},
		{"[1, 2]", "[1,2]", true, true},
		{"2.0", "2.00000", true, true},
		{"2.1", "2.00000", false, true},
		{"[[-1,0,1],[-1,-1,2]]", "[[-1,-1,2],[-1,0,1]]", true, false},
		{"[[0,1,-1],[2,-1,-1]]", "[[-1,-1,2],[-1,0,1]]", true, false},
		{"[1,2,3]", "[1,2]", false, true},
		{"true", "true", true, true},
		{`"bab"`, `"aba"`, false, true},
		{"[4,7,2,9,null,3,1]", "[4,7,2,9,null,3,1]", true, true},
	} {
		ok, order := SameOutput(c.got, c.want)
		if ok != c.ok || (ok && order != c.inOrder) {
			t.Errorf("SameOutput(%s, %s) = %v, %v", c.got, c.want, ok, order)
		}
	}
}
