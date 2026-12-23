package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/neetcode"
	"github.com/rohitnikamm/leet/internal/neetcode/neetcodetest"
)

func neetService(t *testing.T) *Service {
	t.Helper()
	s, _ := newTestService(t)
	repo := neetcodetest.New("../neetcode/testdata/repo", "2bf88c95cfe757db46ceeb990c48aedc90416e94")
	t.Cleanup(repo.Close)
	src := neetcode.NewSource(filepath.Join(s.Paths.CacheDir, "neetcode"))
	src.API, src.Raw = repo.API(), repo.Raw()
	s.NeetCode = src
	return s
}

func TestNeetCodeService(t *testing.T) {
	s := neetService(t)
	ctx := context.Background()
	sol, err := s.NeetCodeSolution(ctx, "contains-duplicate", "golang", false)
	if err != nil || !sol.Has() || sol.CodeLang.LeetCode != "golang" || len(sol.Article.Approaches) != 4 {
		t.Fatalf("solution %+v, %v", sol, err)
	}
	if sol, err := s.NeetCodeSolution(ctx, "min-cost-climbing-stairs", "python3", false); err != nil || sol.Has() {
		t.Fatalf("no article or code for it: %+v %v", sol, err)
	}
	if sol, err := s.NeetCodeSolution(ctx, "not-on-neetcode", "python3", false); err != nil || sol != nil {
		t.Fatalf("uncovered: %+v %v", sol, err)
	}
	hints, err := s.NeetCodeHints(ctx, "contains-duplicate")
	if err != nil || len(hints) == 0 {
		t.Fatalf("hints %v %v", hints, err)
	}
}

func TestVideoTitleCached(t *testing.T) {
	s, _ := newTestService(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !strings.Contains(r.URL.Query().Get("url"), "3OamzN90kPg") {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"title":"Contains Duplicate - Leetcode 217 - Python"}`))
	}))
	defer srv.Close()
	s.OEmbed = srv.URL
	for i := 0; i < 2; i++ {
		if got := s.VideoTitle(context.Background(), "3OamzN90kPg"); got != "Contains Duplicate - Leetcode 217 - Python" {
			t.Fatalf("title %q", got)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("%d requests; the second is cached", hits.Load())
	}
	if s.VideoTitle(context.Background(), "../etc") != "" || hits.Load() != 1 {
		t.Error("a bad id is never asked for")
	}
}

func TestOpenVideo(t *testing.T) {
	s, _ := newTestService(t)
	var opened []string
	s.OpenURL = func(u string) error { opened = append(opened, u); return nil }
	if err := s.OpenVideo("3OamzN90kPg", false); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenVideo("3OamzN90kPg", true); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenVideo("x; rm -rf", false); err == nil {
		t.Error("a bad id opened")
	}
	want := "https://www.youtube.com/watch?v=3OamzN90kPg mpv:https://www.youtube.com/watch?v=3OamzN90kPg"
	if got := strings.Join(opened, " "); got != want {
		t.Errorf("opened %s", got)
	}
}

// Replacing keeps your code as an attempt; the starter is just replaced.
func TestReplaceSolution(t *testing.T) {
	s, _ := newTestService(t)
	q := &leetcode.Question{Slug: "two-sum", Snippets: []leetcode.Snippet{{LangSlug: "python3", Code: "class Solution:\n    def twoSum(self, nums, target):\n        "}}}
	path, kept, err := s.ReplaceSolution(q, "python3", "class Solution:\n    pass\n", "Solution from NeetCode.")
	if err != nil || kept != 0 {
		t.Fatalf("%v %d", err, kept)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "Solution from NeetCode.") || !strings.Contains(string(b), "pass") {
		t.Fatalf("file:\n%s", b)
	}
	os.WriteFile(path, []byte("class Solution:\n    def twoSum(self, nums, target): return mine\n"), 0o644)
	_, kept, err = s.ReplaceSolution(q, "python3", "class Solution:\n    pass\n", "Solution from NeetCode.")
	if err != nil || kept != 1 {
		t.Fatalf("%v kept %d", err, kept)
	}
	if a := s.Attempts("two-sum"); len(a) != 1 {
		t.Fatalf("attempts %v", a)
	}
}
