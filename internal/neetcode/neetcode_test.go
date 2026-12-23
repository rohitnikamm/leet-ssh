package neetcode_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rohitnikamm/leet/internal/neetcode"
	"github.com/rohitnikamm/leet/internal/neetcode/neetcodetest"
)

const sha = "2bf88c95cfe757db46ceeb990c48aedc90416e94"

func source(t *testing.T) (*neetcode.Source, *neetcodetest.Server, *time.Time) {
	t.Helper()
	srv := neetcodetest.New("testdata/repo", sha)
	t.Cleanup(srv.Close)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	s := neetcode.NewSource(t.TempDir())
	s.API, s.Raw, s.Now = srv.API(), srv.Raw(), func() time.Time { return now }
	return s, srv, &now
}

func TestIndexAndSolution(t *testing.T) {
	s, srv, _ := source(t)
	ctx := context.Background()
	ix, err := s.Index(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if ix.SHA != sha || len(ix.Problems) != 3 || len(ix.Articles) != 1 || len(ix.Hints) != 1 {
		t.Fatalf("index %s %d %v %v", ix.SHA, len(ix.Problems), ix.Articles, ix.Hints)
	}
	e, ok := ix.Lookup("contains-duplicate")
	if !ok || e.Video != "3OamzN90kPg" || !e.NeetCode150 || !e.Blind75 || e.Pattern != "Arrays & Hashing" || !e.Langs["python"] || !e.Langs["go"] {
		t.Errorf("entry %+v", e)
	}
	// NeetCode calls it duplicate-integer.
	if ix.ArticleName("contains-duplicate") != "duplicate-integer" || ix.HintsName("contains-duplicate") != "duplicate-integer" || ix.ArticleName("two-sum") != "" {
		t.Error("aliases")
	}
	sol, err := s.Solution(ctx, ix, "contains-duplicate", "golang")
	if err != nil || !sol.Has() {
		t.Fatalf("solution %v %v", sol, err)
	}
	if !strings.Contains(sol.Code, "func containsDuplicate") || sol.CodeLang.Fence() != "go" {
		t.Errorf("code in %v:\n%s", sol.CodeLang, sol.Code)
	}
	a := sol.Article
	var titles []string
	for _, ap := range a.Approaches {
		titles = append(titles, ap.Title+" "+ap.Time+" "+ap.Space)
	}
	if got := strings.Join(titles, " | "); got != "Brute Force O(n²) O(1) | Sorting O(n log n) O(1) or O(n) depending on the sorting algorithm. | Hash Set O(n) O(n) | Hash Set Length O(n) O(n)" {
		t.Errorf("approaches: %s", got)
	}
	if !strings.Contains(a.Approaches[2].Code["python"], "seen = set()") || a.Approaches[2].Code["java"] != "" {
		t.Errorf("code: %v", a.Approaches[2].Code)
	}
	if strings.Contains(a.Approaches[0].Algorithm, "::tabs") || strings.Contains(a.Approaches[0].Algorithm, "```") {
		t.Errorf("algorithm keeps the code tabs:\n%s", a.Approaches[0].Algorithm)
	}
	if !strings.Contains(a.Prerequisites, "Hash Sets") || !strings.Contains(a.Pitfalls, "Wrong Comparison") {
		t.Error("prerequisites or pitfalls missing")
	}
	// A language NeetCode doesn't have falls back to Python.
	sol, _ = s.Solution(ctx, ix, "contains-duplicate", "erlang")
	if sol.CodeLang.Fence() != "python" || !strings.Contains(sol.Code, "def containsDuplicate") {
		t.Errorf("fallback %v", sol.CodeLang)
	}
	// Two Sum: in the site data, but no files here; a problem it doesn't know: nil.
	if sol, err := s.Solution(ctx, ix, "two-sum", "python3"); err != nil || sol == nil || sol.Has() || !sol.HasEntry {
		t.Errorf("two-sum: %+v %v", sol, err)
	}
	if sol, err := s.Solution(ctx, ix, "no-such-problem", "python3"); sol != nil || err != nil {
		t.Errorf("unknown: %v %v", sol, err)
	}
	hints, err := s.Hints(ctx, ix, "contains-duplicate")
	if err != nil || len(hints) != 4 || hints[0].Title != "Recommended Time & Space Complexity" || hints[1].Title != "Hint 1" ||
		!strings.Contains(hints[0].Text, "`O(n)` time") || strings.Contains(hints[1].Text, "<") {
		t.Errorf("hints %+v %v", hints, err)
	}
	// Everything is cached by commit: asking again costs nothing.
	n := srv.Hits.Load()
	s.Solution(ctx, ix, "contains-duplicate", "golang")
	s.Hints(ctx, ix, "contains-duplicate")
	s.Index(ctx, false)
	if srv.Hits.Load() != n {
		t.Errorf("%d more requests", srv.Hits.Load()-n)
	}
}

// The index is refreshed after a day or on request; a new commit drops the
// old commit's files; a broken network keeps the cached index.
func TestIndexRefresh(t *testing.T) {
	s, srv, now := source(t)
	ctx := context.Background()
	ix, _ := s.Index(ctx, false)
	s.Solution(ctx, ix, "contains-duplicate", "python3")
	if _, err := os.Stat(filepath.Join(s.Dir, sha, "articles", "duplicate-integer.md")); err != nil {
		t.Fatal("the article wasn't kept")
	}
	*now = now.Add(25 * time.Hour)
	srv.Fail.Store(true)
	ix2, err := s.Index(ctx, false)
	if err != nil || ix2.SHA != sha {
		t.Errorf("offline: %v %v", ix2, err)
	}
	srv.Fail.Store(false)
	srv.SHA = strings.Repeat("a", 40)
	ix3, err := s.Index(ctx, true)
	if err != nil || ix3.SHA != srv.SHA {
		t.Fatalf("new commit: %v %v", ix3, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, sha)); !os.IsNotExist(err) {
		t.Error("the old commit's files are still there")
	}
	// A fresh Source reads the index from disk.
	s2 := neetcode.NewSource(s.Dir)
	s2.API, s2.Raw = "http://127.0.0.1:1", "http://127.0.0.1:1"
	if c := s2.Cached(); c == nil || c.SHA != srv.SHA {
		t.Errorf("cached %v", c)
	}
}

func TestMath(t *testing.T) {
	for in, want := range map[string]string{
		"$O(n ^ 2)$":               "O(n²)",
		"$O(n^2)$":                 "O(n²)",
		"$O(n \\log n)$":           "O(n log n)",
		"$O(2^n)$":                 "O(2ⁿ)",
		"$O(m \\times n)$":         "O(m × n)",
		"$O(n + m)$, plus sorting": "O(n + m), plus sorting",
		"$O(\\sqrt n)$":            "O(√ n)",
		"$1 \\leq n \\leq 10^5$":   "1 ≤ n ≤ 10⁵",
		"$O(n^{1.5})$":             "O(n^1.5)",
	} {
		if got := neetcode.Math(in); got != want {
			t.Errorf("Math(%q) = %q, want %q", in, got, want)
		}
	}
	if got := neetcode.Clean("Use $O(n)$ space.\n```python\nx = \"$a$\"\n```"); got != "Use O(n) space.\n```python\nx = \"$a$\"\n```" {
		t.Errorf("Clean touched code: %q", got)
	}
}

func TestLangsAndVideo(t *testing.T) {
	for lc, fence := range map[string]string{"python3": "python", "python": "python", "golang": "go", "cpp": "cpp", "csharp": "csharp"} {
		if l, ok := neetcode.LangFor(lc); !ok || l.Fence() != fence {
			t.Errorf("%s → %v", lc, l)
		}
	}
	if _, ok := neetcode.LangFor("mysql"); ok {
		t.Error("mysql")
	}
	if !neetcode.ValidVideo("3OamzN90kPg") || neetcode.ValidVideo("x\" onerror") || neetcode.ValidVideo("") {
		t.Error("ValidVideo")
	}
}
