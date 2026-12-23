package app

import (
	"os"
	"strings"
	"testing"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// Attempts: KeepAttempt numbers copies, skips an unchanged one, and
// FreshSolution keeps real work before writing the starter code again
// (but not a file that is still the starter code).
func TestAttempts(t *testing.T) {
	s, _ := newTestService(t)
	q := &leetcode.Question{Slug: "two-sum", Title: "Two Sum", Snippets: []leetcode.Snippet{{LangSlug: "python3", Code: "class Solution:\n    pass\n"}}}
	path, _, err := s.EnsureSolution(q, "python3")
	if err != nil {
		t.Fatal(err)
	}
	if _, n, err := s.FreshSolution(q, "python3"); err != nil || n != 0 {
		t.Fatalf("starter code kept as attempt %d (%v)", n, err)
	}
	os.WriteFile(path, []byte("class Solution:\n    def twoSum(self): return [0, 1]  # v1\n"), 0o644)
	if n, err := s.KeepAttempt("two-sum", "python3"); err != nil || n != 1 {
		t.Fatalf("first attempt %d (%v)", n, err)
	}
	if n, _ := s.KeepAttempt("two-sum", "python3"); n != 1 {
		t.Errorf("unchanged code made attempt %d", n)
	}
	os.WriteFile(path, []byte("class Solution:\n    pass  # v2, a real try\n    # more\n"+strings.Repeat("#\n", 120)), 0o644)
	p, n, err := s.FreshSolution(q, "python3")
	if err != nil || n != 2 || p != path {
		t.Fatalf("fresh: %s %d %v", p, n, err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "v2") {
		t.Error("the file was not started over")
	}
	as := s.Attempts("two-sum")
	if len(as) != 2 || as[0].N != 1 || as[1].Lang != "python3" {
		t.Errorf("attempts %+v", as)
	}
	if b, _ := os.ReadFile(as[1].Path); !strings.Contains(string(b), "v2") {
		t.Error("attempt 2 lost the code")
	}
	if c, ok := s.Review().Card("two-sum"); ok && c.Attempts != 2 {
		t.Errorf("deck attempts %d", c.Attempts)
	}
}
