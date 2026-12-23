package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// syncLeetCode is a signed-in LeetCode with a 10-problem list where p-1 is
// solved; the website has since accepted p-3 and rejected p-4. allStatus is
// what a full list fetch says for p-7.
type syncSite struct {
	allStatus  atomic.Value // string
	listFetch  atomic.Int32
	subsByLang map[string]string
}

func newSyncService(t *testing.T) (*Service, *syncSite) {
	t.Helper()
	site := &syncSite{}
	site.allStatus.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		q := req.Query
		switch {
		case strings.Contains(q, "questionList("):
			site.listFetch.Add(1)
			var qs []string
			for i := 1; i <= 10; i++ {
				st := "null"
				if i == 1 {
					st = `"ac"`
				}
				if s := site.allStatus.Load().(string); i == 7 && s != "" {
					st = `"` + s + `"`
				}
				qs = append(qs, fmt.Sprintf(`{"acRate":50,"difficulty":"Easy","frontendQuestionId":"%d","paidOnly":false,"status":%s,"title":"P%d","titleSlug":"p-%d","topicTags":[]}`, i, st, i, i))
			}
			fmt.Fprintf(w, `{"data":{"problemsetQuestionList":{"total":10,"questions":[%s]}}}`, strings.Join(qs, ","))
		case strings.Contains(q, "userStatus"):
			fmt.Fprint(w, `{"data":{"userStatus":{"username":"rohit","isSignedIn":true,"isPremium":true}}}`)
		case strings.Contains(q, "recentAcSubmissionList(username: $username, limit: $limit)"):
			fmt.Fprint(w, `{"data":{"recentAcSubmissionList":[{"id":"900","titleSlug":"p-3","timestamp":"1766500000"}]}}`)
		case strings.Contains(q, "submissionList(offset"):
			fmt.Fprint(w, `{"data":{"submissionList":{"submissions":[
				{"id":"901","titleSlug":"p-4","lang":"python3","statusDisplay":"Wrong Answer","timestamp":"1766500100"},
				{"id":"900","titleSlug":"p-3","lang":"python3","statusDisplay":"Accepted","timestamp":"1766500000"},
				{"id":"800","titleSlug":"p-1","lang":"python3","statusDisplay":"Time Limit Exceeded","timestamp":"1766400000"}]}}}`)
		case strings.Contains(q, "questionSubmissionList"):
			fmt.Fprint(w, `{"data":{"questionSubmissionList":{"submissions":[
				{"id":"902","lang":"cpp","statusDisplay":"Accepted","timestamp":"1766500200"},
				{"id":"903","lang":"python3","statusDisplay":"Wrong Answer","timestamp":"1766500100"}]}}}`)
		case strings.Contains(q, "submissionDetails"):
			id := fmt.Sprint(req.Variables["submissionId"])
			fmt.Fprintf(w, `{"data":{"submissionDetails":{"code":%q,"lang":{"name":"x"}}}}`, "code of "+id)
		case strings.Contains(q, "userProgress"), strings.Contains(q, "streakCounter"):
			fmt.Fprint(w, `{"data":{"matchedUser":{"username":"rohit","submitStatsGlobal":{"acSubmissionNum":[]}},"allQuestionsCount":[],"recentAcSubmissionList":[]}}`)
		default:
			http.Error(w, "unexpected query: "+q, 500)
		}
	}))
	t.Cleanup(srv.Close)
	p := config.PathsFor(t.TempDir())
	if err := os.MkdirAll(p.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.ConfigFile, []byte("cookie_source = \"manual\"\nleetcode_session = \"s\"\ncsrftoken = \"c\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(p)
	if err != nil {
		t.Fatal(err)
	}
	s.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		c.BaseURL = srv.URL
		return c
	}
	return s, site
}

func statusOf(ps []leetcode.Problem, slug string) string {
	for _, p := range ps {
		if p.Slug == slug {
			return p.Status
		}
	}
	return "?"
}

func TestSyncMarksWebsiteSolves(t *testing.T) {
	s, site := newSyncService(t)
	ctx := context.Background()
	if _, err := s.Problems(ctx, false, nil); err != nil {
		t.Fatal(err)
	}
	res, err := s.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Statuses["p-3"] != "ac" || res.Statuses["p-4"] != "notac" || res.Statuses["p-1"] != "ac" && res.Statuses["p-1"] != "notac" {
		t.Errorf("statuses %v", res.Statuses)
	}
	if fmt.Sprint(res.Solved) != "[p-3]" {
		t.Errorf("newly solved %v", res.Solved)
	}
	// p-1 stays solved: an old TLE never undoes an Accepted.
	ps, _ := s.Problems(ctx, false, nil)
	if statusOf(ps, "p-3") != "ac" || statusOf(ps, "p-4") != "notac" || statusOf(ps, "p-1") != "ac" {
		t.Errorf("cached list: p-1 %s p-3 %s p-4 %s", statusOf(ps, "p-1"), statusOf(ps, "p-3"), statusOf(ps, "p-4"))
	}
	// A second sync finds nothing new.
	if res, _ := s.Sync(ctx); len(res.Solved) != 0 {
		t.Errorf("solved again: %v", res.Solved)
	}
	// The list came from the site once; syncing doesn't refetch it.
	if n := site.listFetch.Load(); n != 1 {
		t.Errorf("%d list fetches", n)
	}
}

// Statuses learned before the list loads still apply when it does.
func TestSyncBeforeTheList(t *testing.T) {
	s, _ := newSyncService(t)
	ctx := context.Background()
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	ps, _ := s.Problems(ctx, false, nil)
	if statusOf(ps, "p-3") != "ac" {
		t.Errorf("p-3 is %q", statusOf(ps, "p-3"))
	}
}

func TestDailyFullSync(t *testing.T) {
	s, site := newSyncService(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.Local)
	s.Now = func() time.Time { return now }
	s.Cache.Now = s.Now
	_, _ = s.Problems(ctx, false, nil)
	_, _ = s.Sync(ctx) // starts the clock
	site.allStatus.Store("ac")
	now = now.Add(FullSyncEvery + time.Minute)
	_, _ = s.Sync(ctx) // starts the background fetch
	var res SyncResult
	for i := 0; i < 200; i++ {
		time.Sleep(10 * time.Millisecond)
		s.mu.Lock()
		done := s.fullStatuses != nil
		s.mu.Unlock()
		if done {
			res, _ = s.Sync(ctx)
			break
		}
	}
	if !res.Full || res.Statuses["p-7"] != "ac" {
		t.Fatalf("full sync: %+v", res)
	}
	if n := site.listFetch.Load(); n != 2 {
		t.Errorf("%d list fetches, want 2", n)
	}
	// Not again the same day.
	_, _ = s.Sync(ctx)
	time.Sleep(50 * time.Millisecond)
	if n := site.listFetch.Load(); n != 2 {
		t.Errorf("%d list fetches after another sync", n)
	}
}

func TestLastSubmissionPrefill(t *testing.T) {
	s, _ := newSyncService(t)
	ctx := context.Background()
	code, ok, err := s.LastSubmission(ctx, "p-3", "python3")
	if err != nil || !ok || code != "code of 903" {
		t.Fatalf("python3: %q %v %v", code, ok, err)
	}
	if _, ok, _ := s.LastSubmission(ctx, "p-3", "golang"); ok {
		t.Error("found a Go submission")
	}
	q := &leetcode.Question{Slug: "p-3", FrontendID: "3", Title: "P3"}
	path, written, err := s.PrefillSolution(q, "python3", code)
	if err != nil || !written {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "code of 903") || !strings.Contains(string(b), "last submission on LeetCode") {
		t.Errorf("file: %s", b)
	}
	// Never over a file that is there.
	_ = os.WriteFile(path, []byte("mine"), 0o644)
	if _, written, _ := s.PrefillSolution(q, "python3", "theirs"); written {
		t.Error("overwrote")
	}
	if b, _ := os.ReadFile(path); string(b) != "mine" {
		t.Errorf("file is %q", b)
	}
}
