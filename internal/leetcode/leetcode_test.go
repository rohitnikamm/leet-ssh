package leetcode

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decodeFixture(t *testing.T, name string, out any) {
	t.Helper()
	var resp gqlResponse
	if err := json.Unmarshal(fixture(t, name), &resp); err != nil {
		t.Fatal(err)
	}
	if err := decodeGraphQL(resp, out); err != nil {
		t.Fatal(err)
	}
}

func TestQuestionListFixture(t *testing.T) {
	var d questionListData
	decodeFixture(t, "question_list.json", &d)
	if d.List.Total < 4000 {
		t.Errorf("total = %d, want > 4000", d.List.Total)
	}
	if len(d.List.Questions) != 5 {
		t.Fatalf("got %d questions, want 5", len(d.List.Questions))
	}
	p := d.List.Questions[0].problem()
	if p.Slug != "two-sum" || p.FrontendID != "1" || p.Difficulty != "Easy" || p.Num() != 1 {
		t.Errorf("first problem = %+v", p)
	}
	if len(p.Tags) == 0 || p.Tags[0] != "Array" {
		t.Errorf("tags = %v", p.Tags)
	}
	if p.AcRate < 1 || p.AcRate > 100 {
		t.Errorf("acRate = %v, want a percentage", p.AcRate)
	}
	if p.Status != "" || p.Solved() {
		t.Errorf("anonymous status = %q", p.Status)
	}
}

func TestQuestionFixture(t *testing.T) {
	var d struct {
		Question *Question `json:"question"`
	}
	decodeFixture(t, "question_3sum.json", &d)
	q := d.Question
	if q.QuestionID != "15" || q.Title != "3Sum" || q.Difficulty != "Medium" {
		t.Fatalf("question = %+v", q)
	}
	if !strings.Contains(q.Content, "triplets") {
		t.Error("content missing")
	}
	if len(q.Examples) != 3 {
		t.Errorf("examples = %v", q.Examples)
	}
	if got := q.TestInput(); got != "[-1,0,1,2,-1,-4]\n[0,1,1]\n[0,0,0]" {
		t.Errorf("TestInput = %q", got)
	}
	if q.ParamCount() != 1 || q.CaseCount(q.TestInput()) != 3 {
		t.Errorf("params=%d cases=%d", q.ParamCount(), q.CaseCount(q.TestInput()))
	}
	if s, ok := q.Snippet("python3"); !ok || !strings.Contains(s.Code, "def threeSum") {
		t.Errorf("python3 snippet = %q", s.Code)
	}
	if got := strings.Join(q.TagNames(), ","); got != "Array,Two Pointers,Sorting" {
		t.Errorf("tags = %s", got)
	}
	if q.ParsedStats().AcRate == "" {
		t.Error("stats not parsed")
	}
	if q.URL() != "https://leetcode.com/problems/3sum/" {
		t.Error(q.URL())
	}
}

func TestQuestionTwoParams(t *testing.T) {
	var d struct {
		Question *Question `json:"question"`
	}
	decodeFixture(t, "question_two-sum.json", &d)
	q := d.Question
	if q.ParamCount() != 2 {
		t.Errorf("two-sum params = %d", q.ParamCount())
	}
	if n := q.CaseCount(q.TestInput()); n != 3 {
		t.Errorf("two-sum cases = %d (input %q)", n, q.TestInput())
	}
}

func TestDesignQuestion(t *testing.T) {
	var d struct {
		Question *Question `json:"question"`
	}
	decodeFixture(t, "question_min-stack.json", &d)
	q := d.Question
	if q.ParamCount() != 2 || q.CaseCount(q.TestInput()) != 1 {
		t.Errorf("min-stack params=%d cases=%d", q.ParamCount(), q.CaseCount(q.TestInput()))
	}
}

func TestPremiumQuestionFixture(t *testing.T) {
	var d struct {
		Question *Question `json:"question"`
	}
	decodeFixture(t, "question_meeting-rooms.json", &d)
	q := d.Question
	if !q.PaidOnly || q.Content != "" || len(q.Snippets) != 0 {
		t.Errorf("premium question = paid %v content %q snippets %d", q.PaidOnly, q.Content, len(q.Snippets))
	}
}

func TestUserFixtures(t *testing.T) {
	var us struct {
		UserStatus UserStatus `json:"userStatus"`
	}
	decodeFixture(t, "user_status_anon.json", &us)
	if us.UserStatus.IsSignedIn || us.UserStatus.Username != "" {
		t.Errorf("anon status = %+v", us.UserStatus)
	}

	var pd progressData
	decodeFixture(t, "matched_user.json", &pd)
	p, err := pd.progress()
	if err != nil {
		t.Fatal(err)
	}
	if p.Username != "neal_wu" || p.Solved["All"] == 0 || p.Totals["Hard"] == 0 {
		t.Errorf("progress = %+v", p)
	}
	if p.Solved["Easy"]+p.Solved["Medium"]+p.Solved["Hard"] != p.Solved["All"] {
		t.Errorf("solved counts do not add up: %v", p.Solved)
	}
}

func TestCompanyFixtures(t *testing.T) {
	var d struct {
		CompanyTags []Company `json:"companyTags"`
	}
	decodeFixture(t, "company_tags.json", &d)
	if len(d.CompanyTags) == 0 || d.CompanyTags[0].Slug == "" || d.CompanyTags[0].QuestionCount == 0 {
		t.Errorf("companies = %+v", d.CompanyTags)
	}
	var f favoriteListData
	decodeFixture(t, "favorite_list_anon.json", &f)
	if len(f.problems()) != 0 || f.List.HasMore {
		t.Errorf("anonymous company list should be empty: %+v", f)
	}
}

func TestFavoriteNormalisation(t *testing.T) {
	solved := "SOLVED"
	freq := 87.5
	d := favoriteListData{}
	d.List.Questions = []favoriteQuestion{{Difficulty: "MEDIUM", TitleSlug: "3sum", Status: &solved, AcRate: 0.4, Frequency: &freq}}
	p := d.problems()[0]
	if p.Difficulty != "Medium" || p.Status != "ac" || p.AcRate != 40 || p.Frequency != 87.5 {
		t.Errorf("normalised = %+v", p)
	}
}

func TestGraphQLErrors(t *testing.T) {
	err := decodeGraphQL(gqlResponse{Data: json.RawMessage("null"), Errors: []gqlError{{Message: "boom"}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

// ---- verdicts -------------------------------------------------------------

func check(t *testing.T, name string) CheckResponse {
	t.Helper()
	var r CheckResponse
	if err := json.Unmarshal(fixture(t, "check/"+name), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestVerdictPending(t *testing.T) {
	if check(t, "pending.json").Done() || check(t, "started.json").Done() {
		t.Error("pending/started should not be done")
	}
}

const threeSumInput = "[-1,0,1,2,-1,-4]\n[0,1,1]\n[0,0,0]"

func TestVerdictRunAccepted(t *testing.T) {
	r := check(t, "run_accepted.json")
	v := ParseVerdict(KindRun, r, threeSumInput, 3)
	if !v.Accepted || v.Status != "Accepted" || len(v.Cases) != 3 {
		t.Fatalf("verdict = %+v", v)
	}
	for i, c := range v.Cases {
		if !c.Pass {
			t.Errorf("case %d failed", i)
		}
	}
	if v.Cases[0].Input != "[-1,0,1,2,-1,-4]" || v.Cases[0].Output != "[[-1,-1,2],[-1,0,1]]" {
		t.Errorf("case 0 = %+v", v.Cases[0])
	}
	if v.Runtime != "0 ms" || v.Memory != "17.6 MB" || v.Lang != "Python3" {
		t.Errorf("runtime/memory/lang = %q %q %q", v.Runtime, v.Memory, v.Lang)
	}
}

func TestVerdictRunWrong(t *testing.T) {
	v := ParseVerdict(KindRun, check(t, "run_wrong.json"), threeSumInput, 3)
	if v.Accepted || v.Status != "Wrong Answer" || v.StatusCode != StatusWrongAnswer {
		t.Fatalf("verdict = %+v", v)
	}
	if v.Cases[0].Pass || !v.Cases[1].Pass || !v.Cases[2].Pass {
		t.Errorf("pass flags = %v %v %v", v.Cases[0].Pass, v.Cases[1].Pass, v.Cases[2].Pass)
	}
	if v.Cases[0].Expected != "[[-1,-1,2],[-1,0,1]]" || v.Cases[0].Output != "[[-1,-1,2]]" {
		t.Errorf("case 0 = %+v", v.Cases[0])
	}
	if !strings.Contains(v.Cases[0].Stdout, "debug") {
		t.Errorf("stdout = %q", v.Cases[0].Stdout)
	}
	if v.TotalCorrect != 2 || v.TotalTestcases != 3 {
		t.Errorf("totals = %d/%d", v.TotalCorrect, v.TotalTestcases)
	}
}

func TestVerdictRunCompileError(t *testing.T) {
	v := ParseVerdict(KindRun, check(t, "run_compile_error.json"), threeSumInput, 3)
	if v.Accepted || v.Status != "Compile Error" || !strings.Contains(v.Error, "1 error generated") {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestVerdictSubmitAccepted(t *testing.T) {
	v := ParseVerdict(KindSubmit, check(t, "submit_accepted.json"), "", 0)
	if !v.Accepted || v.TotalCorrect != 315 || v.TotalTestcases != 315 {
		t.Fatalf("verdict = %+v", v)
	}
	if v.RuntimePercentile == nil || *v.RuntimePercentile < 85 || v.MemoryPercentile == nil || *v.MemoryPercentile < 45 {
		t.Errorf("percentiles = %v %v", v.RuntimePercentile, v.MemoryPercentile)
	}
	if v.Runtime != "559 ms" || v.Memory != "20.7 MB" {
		t.Errorf("runtime/memory = %q %q", v.Runtime, v.Memory)
	}
}

func TestVerdictSubmitWrong(t *testing.T) {
	v := ParseVerdict(KindSubmit, check(t, "submit_wrong.json"), "", 0)
	if v.Accepted || v.Status != "Wrong Answer" || v.Input != "[-2,0,1,1,2]" || v.Output != "[[-2,0,2]]" || v.Expected != "[[-2,0,2],[-2,1,1]]" {
		t.Fatalf("verdict = %+v", v)
	}
	if v.TotalCorrect != 12 || v.TotalTestcases != 315 {
		t.Errorf("totals = %d/%d", v.TotalCorrect, v.TotalTestcases)
	}
}

func TestVerdictSubmitRuntimeError(t *testing.T) {
	v := ParseVerdict(KindSubmit, check(t, "submit_runtime_error.json"), "", 0)
	if v.Status != "Runtime Error" || !strings.Contains(v.Error, "Line 7") || v.Input != "[0,0,0]" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestVerdictSubmitTLE(t *testing.T) {
	v := ParseVerdict(KindSubmit, check(t, "submit_tle.json"), "", 0)
	if v.StatusCode != StatusTimeLimit || v.Status != "Time Limit Exceeded" || v.Input == "" || v.TotalCorrect != 308 {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestVerdictSubmitCompileError(t *testing.T) {
	v := ParseVerdict(KindSubmit, check(t, "submit_compile_error.json"), "", 0)
	if v.StatusCode != StatusCompileError || !strings.Contains(v.Error, "';' expected") || v.Lang != "Java" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestStatusNameFallback(t *testing.T) {
	v := ParseVerdict(KindSubmit, CheckResponse{State: "SUCCESS", StatusCode: StatusMemoryLimit}, "", 0)
	if v.Status != "Memory Limit Exceeded" {
		t.Errorf("status = %q", v.Status)
	}
}

// ---- endpoints against a fake LeetCode ------------------------------------

type fakeJudge struct {
	t       *testing.T
	polls   atomic.Int32
	lastReq map[string]any
	headers http.Header
	final   string // fixture name for the finished check
}

func (f *fakeJudge) handler() http.Handler {
	mux := http.NewServeMux()
	record := func(r *http.Request) {
		f.headers = r.Header.Clone()
		b, _ := io.ReadAll(r.Body)
		f.lastReq = map[string]any{}
		_ = json.Unmarshal(b, &f.lastReq)
	}
	mux.HandleFunc("POST /problems/3sum/interpret_solution/", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		_, _ = io.WriteString(w, `{"interpret_id": "runcode_1766500000.1_abc", "test_case": "[-1,0,1,2,-1,-4]"}`)
	})
	mux.HandleFunc("POST /problems/3sum/submit/", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		_, _ = io.WriteString(w, `{"submission_id": 1866500003}`)
	})
	mux.HandleFunc("GET /submissions/detail/{id}/check/", func(w http.ResponseWriter, r *http.Request) {
		n := f.polls.Add(1)
		switch n {
		case 1:
			_, _ = io.WriteString(w, `{"state": "PENDING"}`)
		case 2:
			_, _ = io.WriteString(w, `{"state": "STARTED"}`)
		default:
			_, _ = w.Write(fixture(f.t, "check/"+f.final))
		}
	})
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(fixture(f.t, "question_3sum.json"))
	})
	return mux
}

func threeSum(t *testing.T) *Question {
	var d struct {
		Question *Question `json:"question"`
	}
	decodeFixture(t, "question_3sum.json", &d)
	return d.Question
}

func testClient(url string) *Client {
	c := New("session-value", "csrf-value")
	c.BaseURL = url
	c.PollEvery = 5 * time.Millisecond
	c.PollLimit = 5 * time.Second
	return c
}

func TestRunAgainstFakeJudge(t *testing.T) {
	f := &fakeJudge{t: t, final: "run_accepted.json"}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := testClient(srv.URL)
	q := threeSum(t)
	v, err := c.Run(context.Background(), q, "python3", "class Solution: pass", q.TestInput())
	if err != nil {
		t.Fatal(err)
	}
	if !v.Accepted || len(v.Cases) != 3 {
		t.Errorf("verdict = %+v", v)
	}
	if f.polls.Load() != 3 {
		t.Errorf("polled %d times, want 3", f.polls.Load())
	}
	if f.lastReq["question_id"] != "15" || f.lastReq["lang"] != "python3" || f.lastReq["data_input"] != q.TestInput() || f.lastReq["typed_code"] == "" {
		t.Errorf("request body = %v", f.lastReq)
	}
	h := f.headers
	if !strings.Contains(h.Get("Cookie"), "LEETCODE_SESSION=session-value") || !strings.Contains(h.Get("Cookie"), "csrftoken=csrf-value") {
		t.Errorf("cookie header = %q", h.Get("Cookie"))
	}
	if h.Get("X-Csrftoken") != "csrf-value" || h.Get("Referer") != "https://leetcode.com/problems/3sum/" ||
		h.Get("Origin") != "https://leetcode.com" || !strings.Contains(h.Get("User-Agent"), "Mozilla") {
		t.Errorf("headers = %v", h)
	}
}

func TestSubmitAgainstFakeJudge(t *testing.T) {
	f := &fakeJudge{t: t, final: "submit_wrong.json"}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := testClient(srv.URL)
	v, err := c.Submit(context.Background(), threeSum(t), "python3", "code")
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != "Wrong Answer" || v.Expected == "" {
		t.Errorf("verdict = %+v", v)
	}
	if _, has := f.lastReq["data_input"]; has {
		t.Error("submit should not send data_input")
	}
}

func TestSignedOutAndRejected(t *testing.T) {
	q := threeSum(t)
	if _, err := New("", "").Run(context.Background(), q, "python3", "x", "y"); err != ErrSignedOut {
		t.Errorf("Run without cookies: %v", err)
	}
	if _, err := New("", "").Submit(context.Background(), q, "python3", "x"); err != ErrSignedOut {
		t.Errorf("Submit without cookies: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<html>forbidden</html>")
	}))
	defer srv.Close()
	if _, err := testClient(srv.URL).Submit(context.Background(), q, "python3", "x"); err != ErrRejected {
		t.Errorf("403: %v", err)
	}
}

func TestQuestionOverHTTP(t *testing.T) {
	f := &fakeJudge{t: t}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	q, err := testClient(srv.URL).Question(context.Background(), "3sum")
	if err != nil || q.Title != "3Sum" {
		t.Fatalf("q=%v err=%v", q, err)
	}
}
