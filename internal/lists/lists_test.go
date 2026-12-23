package lists

import "testing"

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
