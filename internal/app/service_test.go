package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// fakeLeetCode answers the GraphQL queries the service makes.
func fakeLeetCode(t *testing.T, calls *atomic.Int32) *httptest.Server {
	q3sum, err := os.ReadFile("../leetcode/testdata/question_3sum.json")
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		switch {
		case strings.Contains(req.Query, "questionList("):
			skip := int(req.Variables["skip"].(float64))
			var qs []string
			for i := skip; i < min(skip+100, 250); i++ {
				qs = append(qs, fmt.Sprintf(`{"acRate":50,"difficulty":"Easy","frontendQuestionId":"%d","paidOnly":false,"status":null,"title":"P%d","titleSlug":"p-%d","topicTags":[]}`, i+1, i+1, i+1))
			}
			fmt.Fprintf(w, `{"data":{"problemsetQuestionList":{"total":250,"questions":[%s]}}}`, strings.Join(qs, ","))
		case strings.Contains(req.Query, "question(titleSlug"):
			_, _ = w.Write(q3sum)
		case strings.Contains(req.Query, "runtimeDistribution"):
			if req.Variables["submissionId"] != float64(1234) {
				http.Error(w, "no such submission", 404)
				return
			}
			b, _ := os.ReadFile("../leetcode/testdata/submission_details.json")
			_, _ = w.Write(b)
		default:
			http.Error(w, "unexpected query", 500)
		}
	}))
}

func newTestService(t *testing.T) (*Service, *atomic.Int32) {
	t.Helper()
	calls := &atomic.Int32{}
	srv := fakeLeetCode(t, calls)
	t.Cleanup(srv.Close)
	s, err := NewService(config.PathsFor(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	s.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		c.BaseURL = srv.URL
		return c
	}
	return s, calls
}

func TestProblemsPagedAndCached(t *testing.T) {
	s, calls := newTestService(t)
	var lastDone, lastTotal int
	ps, err := s.Problems(context.Background(), false, func(d, tot int) { lastDone, lastTotal = d, tot })
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 250 || ps[0].FrontendID != "1" || ps[249].FrontendID != "250" {
		t.Fatalf("got %d problems (first %v)", len(ps), ps[0])
	}
	if lastDone != 3 || lastTotal != 3 {
		t.Errorf("progress = %d/%d, want 3/3", lastDone, lastTotal)
	}
	before := calls.Load()
	if _, err := s.Problems(context.Background(), false, nil); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != before {
		t.Error("second call should come from the cache")
	}
	if _, err := s.Problems(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	if calls.Load() == before {
		t.Error("force should fetch again")
	}
}

func TestQuestionCachedAndSolutionFile(t *testing.T) {
	s, calls := newTestService(t)
	q, err := s.Question(context.Background(), "3sum", false)
	if err != nil {
		t.Fatal(err)
	}
	n := calls.Load()
	if _, err := s.Question(context.Background(), "3sum", false); err != nil || calls.Load() != n {
		t.Errorf("question not cached (err %v)", err)
	}
	if s.Lang("3sum") != "python3" {
		t.Errorf("default lang = %s", s.Lang("3sum"))
	}
	path, created, err := s.EnsureSolution(q, "python3")
	if err != nil || !created {
		t.Fatalf("EnsureSolution: %v created=%v", err, created)
	}
	if path != filepath.Join(s.Paths.Home, "leet", "solutions", "3sum.py") {
		t.Errorf("path = %s", path)
	}
	code, err := s.ReadSolution("3sum", "python3")
	if err != nil || !strings.HasPrefix(code, "# 15. 3Sum\n# https://leetcode.com/problems/3sum/") || !strings.Contains(code, "def threeSum") {
		t.Errorf("solution file = %q (%v)", code, err)
	}
	if _, created, _ := s.EnsureSolution(q, "python3"); created {
		t.Error("existing file rewritten")
	}
	s.SetLang("3sum", "cpp")
	if s.Lang("3sum") != "cpp" || !strings.HasSuffix(s.SolutionPath("3sum", "cpp"), "3sum.cpp") {
		t.Error("language not remembered")
	}
	if _, err := s.ReadSolution("3sum", "cpp"); err == nil || !strings.Contains(err.Error(), "press e") {
		t.Errorf("missing file error = %v", err)
	}
	if _, _, err := s.EnsureSolution(q, "cobol"); err == nil {
		t.Error("unknown language should fail")
	}
	s.SetCustomInput("3sum", "[1,2,-3]")
	if s.CustomInput("3sum") != "[1,2,-3]" {
		t.Error("custom input not saved")
	}
	if got := s.DisplayPath(path); got != "~/leet/solutions/3sum.py" {
		t.Errorf("DisplayPath = %s", got)
	}
}

func TestSignedOutRunAndProfile(t *testing.T) {
	s, _ := newTestService(t)
	if s.SignedIn() {
		t.Fatal("fresh config should be signed out")
	}
	q, _ := s.Question(context.Background(), "3sum", false)
	if _, err := s.Run(context.Background(), q, "python3", "x", "y"); !errors.Is(err, leetcode.ErrSignedOut) {
		t.Errorf("Run: %v", err)
	}
	p, err := s.Profile(context.Background(), false)
	if err != nil || p.SignedIn {
		t.Errorf("profile = %+v err=%v", p, err)
	}
}

func TestEditorChoice(t *testing.T) {
	s, _ := newTestService(t)
	t.Setenv("EDITOR", "nano")
	setEditor := func(v string) {
		t.Helper()
		cfg := strings.Replace(config.Template, `editor = ""`, `editor = "`+v+`"`, 1)
		if err := os.WriteFile(s.Paths.ConfigFile, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Editor([]string{"EDITOR=hx"}); got != LeetEditor {
		t.Errorf("empty editor should be leet's own: %s", got)
	}
	setEditor("$EDITOR")
	if got := s.Editor([]string{"EDITOR=hx"}); got != "hx" {
		t.Errorf("session EDITOR ignored: %s", got)
	}
	if got := s.Editor(nil); got != "nano" {
		t.Errorf("server EDITOR ignored: %s", got)
	}
	t.Setenv("EDITOR", "")
	if got := s.Editor(nil); got != "vim" {
		t.Errorf("$EDITOR with none set = %s", got)
	}
	setEditor("nvim -p")
	if got := s.Editor([]string{"EDITOR=hx"}); got != "nvim -p" {
		t.Errorf("config editor should win: %s", got)
	}
	setEditor("leet")
	if got := s.Editor([]string{"EDITOR=hx"}); got != LeetEditor {
		t.Errorf("leet: %s", got)
	}
}
