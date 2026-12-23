package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/neetcode"
	"github.com/rohitnikamm/leet/internal/neetcode/neetcodetest"
)

// growingLeetCode serves a problem list of total.Load() problems.
func growingLeetCode(t *testing.T, total *atomic.Int32, fail *atomic.Bool) *httptest.Server {
	t.Helper()
	q3sum, err := os.ReadFile("../leetcode/testdata/question_3sum.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "down", 503)
			return
		}
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		switch {
		case strings.Contains(req.Query, "questionList("):
			n := int(total.Load())
			skip := int(req.Variables["skip"].(float64))
			var qs []string
			for i := skip; i < min(skip+100, n); i++ {
				qs = append(qs, fmt.Sprintf(`{"acRate":50,"difficulty":"Easy","frontendQuestionId":"%d","paidOnly":false,"status":null,"title":"P%d","titleSlug":"p-%d","topicTags":[]}`, i+1, i+1, i+1))
			}
			fmt.Fprintf(w, `{"data":{"problemsetQuestionList":{"total":%d,"questions":[%s]}}}`, n, strings.Join(qs, ","))
		case strings.Contains(req.Query, "question(titleSlug"):
			_, _ = w.Write(q3sum)
		default:
			http.Error(w, "unexpected query", 500)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// copyRepo copies the NeetCode fixture to a temp dir the test can change.
func copyRepo(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := "../neetcode/testdata/repo"
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func editSiteData(t *testing.T, dir string, f func([]map[string]any) []map[string]any) {
	t.Helper()
	p := filepath.Join(dir, ".problemSiteData.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var es []map[string]any
	if err := json.Unmarshal(b, &es); err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(f(es))
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

type newsRig struct {
	s     *Service
	total *atomic.Int32
	lcErr *atomic.Bool
	repo  *neetcodetest.Server
	dir   string
	now   *time.Time
}

func newsService(t *testing.T) newsRig {
	t.Helper()
	t.Cleanup(func() { lists.Apply(nil) })
	r := newsRig{total: &atomic.Int32{}, lcErr: &atomic.Bool{}}
	r.total.Store(250)
	lc := growingLeetCode(t, r.total, r.lcErr)
	s, err := NewService(config.PathsFor(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	s.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New("", "")
		c.BaseURL = lc.URL
		return c
	}
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	r.now = &now
	s.Now = func() time.Time { return *r.now }
	s.Cache.Now = s.Now
	r.dir = copyRepo(t)
	r.repo = neetcodetest.New(r.dir, strings.Repeat("a", 40))
	t.Cleanup(r.repo.Close)
	src := neetcode.NewSource(filepath.Join(s.Paths.CacheDir, "neetcode"))
	src.API, src.Raw, src.Now = r.repo.API(), r.repo.Raw(), s.Now
	s.NeetCode = src
	r.s = s
	return r
}

func TestCheckNewFirstLookLearns(t *testing.T) {
	r := newsService(t)
	rep, err := r.s.CheckNew(context.Background(), false)
	if err != nil || !rep.Empty() {
		t.Fatalf("the first look finds nothing new: %+v %v", rep, err)
	}
	if _, ok := r.s.TakeNews(); ok {
		t.Fatal("no news to show")
	}
	if len(r.s.NewProblems()) != 0 {
		t.Fatal("nothing is new")
	}
}

func TestCheckNewFindsProblems(t *testing.T) {
	r := newsService(t)
	ctx := context.Background()
	r.s.CheckNew(ctx, false)

	r.total.Store(253) // three new on LeetCode
	*r.now = r.now.Add(2 * time.Hour)
	if rep, _ := r.s.CheckNew(ctx, false); !rep.Empty() {
		t.Fatal("not a day yet: no look")
	}
	rep, err := r.s.CheckNew(ctx, true) // R
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 3 || rep.Problems[0].Slug != "p-251" || rep.Problems[0].From != "LeetCode" {
		t.Fatalf("report %+v", rep)
	}
	if got := rep.Summary(func(s string) string { return s }); got != "3 new problems" {
		t.Fatalf("summary %q", got)
	}
	// Pulled into the cache: the list, and each new problem's statement.
	ps, _ := r.s.Problems(ctx, false, nil)
	if len(ps) != 253 {
		t.Fatalf("the cached list has %d", len(ps))
	}
	if found, _, _ := r.s.Cache.Get(r.s.cacheKey("question_p-252"), time.Hour, &leetcode.Question{}); !found {
		t.Fatal("the new problem's statement is cached")
	}
	news := r.s.NewProblems()
	if len(news) != 3 {
		t.Fatalf("new %v", news)
	}
	// The report shows once, in one session.
	if got, ok := r.s.TakeNews(); !ok || len(got.Problems) != 3 {
		t.Fatal("the news shows")
	}
	if _, ok := r.s.TakeNews(); ok {
		t.Fatal("once")
	}
	// New for a week.
	*r.now = r.now.Add(NewFor + time.Minute)
	if len(r.s.NewProblems()) != 0 {
		t.Fatal("not new after a week")
	}
}

func TestCheckNewNeetCode(t *testing.T) {
	r := newsService(t)
	ctx := context.Background()
	r.s.CheckNew(ctx, false)

	// A new commit: an entry joins (with a write-up), one problem joins the
	// Blind 75 and one leaves the NeetCode 150.
	editSiteData(t, r.dir, func(es []map[string]any) []map[string]any {
		for _, e := range es {
			if e["link"] == "contains-duplicate/" {
				e["neetcode150"] = false
			}
			if _, ok := e["blind75"]; !ok {
				e["blind75"] = true
				break
			}
		}
		return append(es, map[string]any{"problem": "Brand New", "pattern": "Graphs", "link": "brand-new/", "neetcode150": true,
			"difficulty": "Medium", "code": "9999-brand-new", "python": true})
	})
	if err := os.WriteFile(filepath.Join(r.dir, "articles", "brand-new.md"), []byte("## 1. Brute Force\n\nTry them all.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.repo.SHA = strings.Repeat("b", 40)
	*r.now = r.now.Add(25 * time.Hour)
	rep, err := r.s.CheckNew(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 1 || rep.Problems[0].Slug != "brand-new" || rep.Problems[0].From != "NeetCode" {
		t.Fatalf("problems %+v", rep.Problems)
	}
	if !slices.Contains(rep.Solutions, "brand-new") {
		t.Fatalf("solutions %v", rep.Solutions)
	}
	if len(rep.Lists) != 3 {
		t.Fatalf("list changes %+v", rep.Lists)
	}
	nc := lists.NeetCode150()
	if slices.Contains(nc.Slugs(), "contains-duplicate") || !slices.Contains(nc.Slugs(), "brand-new") {
		t.Fatal("the NeetCode 150 changed")
	}
	if nc.Groups[10].Name != "Graphs" || nc.Groups[10].Slugs[len(nc.Groups[10].Slugs)-1] != "brand-new" {
		t.Fatalf("brand-new joins Graphs at its end: %v", nc.Groups[10])
	}
	// The changes last: a new service (leet restarted) applies them.
	lists.Apply(nil)
	s2, err := NewService(r.s.Paths)
	if err != nil {
		t.Fatal(err)
	}
	_ = s2
	if slices.Contains(lists.NeetCode150().Slugs(), "contains-duplicate") {
		t.Fatal("the changes are kept")
	}
}

func TestCheckNewWhenSourcesFail(t *testing.T) {
	r := newsService(t)
	ctx := context.Background()
	r.s.CheckNew(ctx, false)
	r.lcErr.Store(true)
	r.repo.Fail.Store(true)
	*r.now = r.now.Add(25 * time.Hour)
	rep, err := r.s.CheckNew(ctx, false)
	if !rep.Empty() {
		t.Fatalf("nothing new when both fail: %+v", rep)
	}
	_ = err // the cached list and index stand in; no error needed
	// Back up: three new ones are found then.
	r.lcErr.Store(false)
	r.repo.Fail.Store(false)
	r.total.Store(253)
	rep, err = r.s.CheckNew(ctx, true)
	if err != nil || len(rep.Problems) != 3 {
		t.Fatalf("after: %+v %v", rep, err)
	}
}

// Right after R fetched the list, the look uses it instead of fetching again.
func TestCheckNewUsesAFreshList(t *testing.T) {
	r := newsService(t)
	ctx := context.Background()
	r.s.CheckNew(ctx, false)
	*r.now = r.now.Add(time.Hour)
	r.total.Store(251)
	r.s.Problems(ctx, true, nil) // R
	r.lcErr.Store(true)          // a second fetch would fail
	rep, err := r.s.CheckNew(ctx, true)
	if len(rep.Problems) != 1 {
		t.Fatalf("from the fresh list: %+v %v", rep, err)
	}
}
