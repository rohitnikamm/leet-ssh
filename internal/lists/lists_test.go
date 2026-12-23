package lists

import (
	"slices"
	"testing"
)

func TestCounts(t *testing.T) {
	nc := NeetCode150()
	if got := len(nc.Slugs()); got != 150 {
		t.Errorf("NeetCode 150 has %d unique slugs, want 150", got)
	}
	if got := len(nc.Groups); got != 18 {
		t.Errorf("NeetCode 150 has %d patterns, want 18", got)
	}
	wantPatterns := []string{"Arrays & Hashing", "Two Pointers", "Sliding Window", "Stack", "Binary Search", "Linked List",
		"Trees", "Tries", "Heap / Priority Queue", "Backtracking", "Graphs", "Advanced Graphs", "1-D DP", "2-D DP",
		"Greedy", "Intervals", "Math & Geometry", "Bit Manipulation"}
	for i, g := range nc.Groups {
		if g.Name != wantPatterns[i] {
			t.Errorf("pattern %d = %q, want %q", i, g.Name, wantPatterns[i])
		}
	}
	total := 0
	for _, g := range nc.Groups {
		total += len(g.Slugs)
	}
	if total != 150 {
		t.Errorf("NeetCode 150 lists %d entries (duplicates?), want 150", total)
	}

	b := Blind75()
	if got := len(b.Slugs()); got != 75 {
		t.Errorf("Blind 75 has %d unique slugs, want 75", got)
	}
	if got := len(b.Groups); got != 10 {
		t.Errorf("Blind 75 has %d categories, want 10", got)
	}
}

func TestTwoPointersHas3Sum(t *testing.T) {
	for _, g := range NeetCode150().Groups {
		if g.Name == "Two Pointers" {
			for _, s := range g.Slugs {
				if s == "3sum" {
					return
				}
			}
		}
	}
	t.Fatal("3sum not in Two Pointers")
}

func TestApplyChanges(t *testing.T) {
	t.Cleanup(func() { Apply(nil) })
	Apply([]Change{
		{List: "neetcode150", Slug: "new-problem", Pattern: "1-D Dynamic Programming", Join: true},
		{List: "neetcode150", Slug: "3sum", Join: false},
		{List: "neetcode150", Slug: "contains-duplicate", Join: true}, // already in: nothing
		{List: "blind75", Slug: "fresh", Pattern: "Trees", Join: true},
		{List: "blind75", Slug: "odd-one", Pattern: "Greedy", Join: true},
	})
	nc := NeetCode150()
	if n := len(nc.Slugs()); n != 150 {
		t.Fatalf("one in, one out: %d", n)
	}
	for _, g := range nc.Groups {
		if g.Name == "1-D DP" && g.Slugs[len(g.Slugs)-1] != "new-problem" {
			t.Error("the new one is at the end of its pattern")
		}
		if slices.Contains(g.Slugs, "3sum") {
			t.Error("3sum left")
		}
	}
	b := Blind75()
	if len(b.Slugs()) != 77 || b.Groups[len(b.Groups)-1].Name != "Greedy" {
		t.Fatalf("blind: %d, last group %q", len(b.Slugs()), b.Groups[len(b.Groups)-1].Name)
	}
	for _, g := range b.Groups {
		if g.Name == "Tree" && !slices.Contains(g.Slugs, "fresh") {
			t.Error("Trees join Tree")
		}
	}
	Apply(nil)
	if len(NeetCode150().Slugs()) != 150 || len(Blind75().Slugs()) != 75 {
		t.Fatal("no changes: the built-in lists")
	}
}
