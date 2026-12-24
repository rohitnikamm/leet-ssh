package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/neetcode"
	"github.com/rohitnikamm/leet/internal/neetcode/neetcodetest"
	"github.com/rohitnikamm/leet/internal/viz"
)

func TestIsOffline(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: connection refused")}, true},
		{&url.Error{Op: "Post", URL: "https://leetcode.com/graphql", Err: &net.DNSError{Err: "no such host", Name: "leetcode.com"}}, true},
		{fmt.Errorf("question: %w", ErrOffline), true},
		{&leetcode.HTTPError{Status: 503}, false},
		{&url.Error{Op: "Post", Err: context.Canceled}, false},
		{errors.New("the judge is still busy"), false},
	} {
		if got := IsOffline(c.err); got != c.want {
			t.Errorf("IsOffline(%v) = %v", c.err, got)
		}
	}
}

// ---- a LeetCode that serves any problem and judges submits ------------------

type judgeSite struct {
	mu        sync.Mutex
	submitted []string // slug:code, in order
	questions atomic.Int32
	down      atomic.Bool // the network is gone
	verdict   string      // check fixture: submit_accepted (default) or submit_wrong
	recent    string      // submissionList JSON
}

func newJudgeService(t *testing.T, paths ...config.Paths) (*Service, *judgeSite, *httptest.Server) {
	t.Helper()
	site := &judgeSite{verdict: "submit_accepted", recent: `[]`}
	raw, err := os.ReadFile("../leetcode/testdata/question_3sum.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		switch {
		case strings.Contains(req.Query, "question(titleSlug"):
			site.questions.Add(1)
			slug := fmt.Sprint(req.Variables["titleSlug"])
			var d map[string]map[string]map[string]any
			_ = json.Unmarshal(raw, &d)
			d["data"]["question"]["titleSlug"] = slug
			d["data"]["question"]["title"] = "Problem " + slug
			_ = json.NewEncoder(w).Encode(d)
		case strings.Contains(req.Query, "submissionList(offset"):
			site.mu.Lock()
			fmt.Fprintf(w, `{"data":{"submissionList":{"submissions":%s}}}`, site.recent)
			site.mu.Unlock()
		case strings.Contains(req.Query, "userStatus"):
			fmt.Fprint(w, `{"data":{"userStatus":{"username":"rohit","isSignedIn":true,"isPremium":false}}}`)
		default:
			http.Error(w, "unexpected query", 500)
		}
	})
	mux.HandleFunc("POST /problems/{slug}/submit/", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Code string `json:"typed_code"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		site.mu.Lock()
		site.submitted = append(site.submitted, r.PathValue("slug")+":"+body.Code)
		n := len(site.submitted)
		site.mu.Unlock()
		fmt.Fprintf(w, `{"submission_id": %d}`, 1000+n)
	})
	mux.HandleFunc("GET /submissions/detail/{id}/check/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile("../leetcode/testdata/check/" + site.verdict + ".json")
		_, _ = w.Write(b)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p := config.PathsFor(t.TempDir())
	if len(paths) > 0 {
		p = paths[0]
	}
	_ = os.MkdirAll(p.ConfigDir, 0o700)
	if _, err := os.Stat(p.ConfigFile); err != nil {
		cfg := "cookie_source = \"manual\"\nleetcode_session = \"s\"\ncsrftoken = \"c\"\noffline_lists = [\"recent\"]\n"
		if err := os.WriteFile(p.ConfigFile, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewService(p)
	if err != nil {
		t.Fatal(err)
	}
	s.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		c.BaseURL = srv.URL
		if site.down.Load() {
			c.BaseURL = "http://127.0.0.1:1" // nothing listens: connection refused
		}
		c.PollEvery = time.Millisecond
		return c
	}
	repo := neetcodetest.New("../neetcode/testdata/repo", "2bf88c95cfe757db46ceeb990c48aedc90416e94")
	t.Cleanup(repo.Close)
	src := neetcode.NewSource(filepath.Join(s.Paths.CacheDir, "neetcode"))
	src.API, src.Raw = repo.API(), repo.Raw()
	s.NeetCode = src
	return s, site, srv
}

func (j *judgeSite) sent() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.submitted)
}

func init() {
	QueueSpacing, offlineSpacing = time.Millisecond, 0
}

// ---- saving for offline ----------------------------------------------------

func TestSaveOffline(t *testing.T) {
	s, site, _ := newJudgeService(t)
	for _, slug := range []string{"two-sum", "3sum", "contains-duplicate"} {
		s.SetLang(slug, "python3") // "recent": problems leet remembers
	}
	var seen []int
	var mu sync.Mutex
	rep, err := s.SaveOffline(context.Background(), func(done, total int) {
		mu.Lock()
		seen = append(seen, done)
		mu.Unlock()
		if total != 3 {
			t.Errorf("total %d", total)
		}
	})
	if err != nil || rep.Total != 3 || rep.Saved != 3 || rep.Failed != 0 || rep.Bytes == 0 {
		t.Fatalf("first save %+v, %v", rep, err)
	}
	if len(seen) != 3 || !slices.Contains(seen, 3) {
		t.Fatalf("progress %v", seen)
	}
	if got := s.OfflineInfo(); got.Saved != 3 || got.At.IsZero() {
		t.Fatalf("info %+v", got)
	}
	if !strings.Contains(rep.Summary(), "3 of 3 problems open offline (3 fetched) · cache ") {
		t.Fatalf("summary %q", rep.Summary())
	}
	// Again: everything is saved, nothing is fetched.
	before := site.questions.Load()
	rep, err = s.SaveOffline(context.Background(), nil)
	if err != nil || rep.Fresh != 3 || rep.Saved != 0 || site.questions.Load() != before {
		t.Fatalf("second save %+v, %v (%d fetches)", rep, err, site.questions.Load()-before)
	}
	// With the network gone the saved problems still open.
	site.down.Store(true)
	q, err := s.Question(context.Background(), "contains-duplicate", false)
	if err != nil || q.Slug != "contains-duplicate" {
		t.Fatalf("offline question: %v", err)
	}
}

// A save with no network stops early and says why; older copies count.
func TestSaveOfflineWithoutNetwork(t *testing.T) {
	s, site, _ := newJudgeService(t)
	site.down.Store(true)
	for i := range 12 {
		s.SetLang(fmt.Sprintf("p-%d", i), "python3")
	}
	rep, err := s.SaveOffline(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "can't be reached") {
		t.Fatalf("err %v", err)
	}
	if rep.Saved != 0 || rep.Failed == 0 || rep.Failed+rep.Fresh >= 12 {
		t.Fatalf("it should stop early: %+v", rep)
	}
	if !s.OfflineInfo().At.IsZero() {
		t.Fatal("a failed save isn't recorded as the latest")
	}
	if _, err := s.SaveOffline(context.Background(), nil); err == nil {
		t.Fatal("still no network")
	}
}

func TestSaveOfflineOneAtATime(t *testing.T) {
	s, _, _ := newJudgeService(t)
	s.offlineMu.Lock()
	_, err := s.SaveOffline(context.Background(), nil)
	s.offlineMu.Unlock()
	if !errors.Is(err, ErrSaving) {
		t.Fatalf("err %v", err)
	}
}

// ---- local runs ------------------------------------------------------------

func TestRunLocal(t *testing.T) {
	if _, err := viz.Python(); err != nil {
		t.Skip(err)
	}
	s, _, _ := newJudgeService(t)
	q, err := s.Question(context.Background(), "3sum", false)
	if err != nil {
		t.Fatal(err)
	}
	right := `class Solution:
    def threeSum(self, nums: List[int]) -> List[List[int]]:
        nums.sort()
        out = set()
        for i in range(len(nums)):
            seen = set()
            for j in range(i + 1, len(nums)):
                need = -nums[i] - nums[j]
                if need in seen:
                    out.add(tuple(sorted((nums[i], nums[j], need))))
                seen.add(nums[j])
        print("found", len(out))
        return [list(t) for t in out]
`
	ctx := context.Background()
	v, err := s.RunLocal(ctx, q, "python3", right, q.TestInput())
	if err != nil || !v.Local || !v.Accepted || v.TotalCorrect != 3 || v.TotalTestcases != 3 {
		t.Fatalf("right: %+v, %v", v, err)
	}
	if v.Cases[0].Expected != "[[-1,-1,2],[-1,0,1]]" || !strings.Contains(v.Stdout, "found 2") {
		t.Fatalf("cases %+v stdout %q", v.Cases, v.Stdout)
	}
	v, err = s.RunLocal(ctx, q, "python3", "class Solution:\n    def threeSum(self, nums):\n        return []\n", q.TestInput())
	if err != nil || v.Accepted || v.Status != "Wrong Answer" || v.TotalCorrect != 1 || v.Cases[0].Pass || !v.Cases[1].Pass {
		t.Fatalf("wrong: %+v, %v", v, err)
	}
	v, err = s.RunLocal(ctx, q, "python3", "class Solution:\n    def threeSum(self, nums):\n        return nums[99]\n", q.TestInput())
	if err != nil || v.StatusCode != leetcode.StatusRuntimeError || !strings.Contains(v.Error, "IndexError") || !strings.Contains(v.Error, "Line 3") {
		t.Fatalf("error: %+v, %v", v, err)
	}
	// Custom input has no expected output: it just shows what came back.
	v, err = s.RunLocal(ctx, q, "python3", right, "[1,-1,0]\n")
	if err != nil || len(v.Cases) != 1 || v.Cases[0].Expected != "" || v.Cases[0].Output != "[[-1,0,1]]" {
		t.Fatalf("custom: %+v, %v", v, err)
	}
	if _, err := s.RunLocal(ctx, q, "java", "class Solution {}", q.TestInput()); !errors.Is(err, ErrLocalLang) {
		t.Fatalf("java: %v", err)
	} else if !strings.Contains(err.Error(), "Go") || !strings.Contains(err.Error(), "Swift") {
		t.Fatalf("java: the message should name the languages that do run: %v", err)
	}
}

// A design problem runs offline: the class is built and called in order.
func TestRunLocalDesign(t *testing.T) {
	if _, err := viz.Python(); err != nil {
		t.Skip(err)
	}
	s, _, _ := newJudgeService(t)
	q := &leetcode.Question{Slug: "lru-cache",
		MetaDataJSON: `{"classname":"LRUCache","constructor":{"params":[{"type":"integer","name":"capacity"}]},"methods":[{"name":"get","params":[{"type":"integer","name":"key"}],"return":{"type":"integer"}},{"name":"put","params":[{"type":"integer","name":"key"},{"type":"integer","name":"value"}],"return":{"type":"void"}}],"systemdesign":true}`,
		Examples:     []string{`["LRUCache","put","put","get","put","get","put","get","get","get"]` + "\n" + `[[2],[1,1],[2,2],[1],[3,3],[2],[4,4],[1],[3],[4]]`},
		Content:      "<pre><strong>Input</strong>\n[&quot;LRUCache&quot;, &quot;put&quot;]\n<strong>Output</strong>\n[null, null, null, 1, null, -1, null, -1, 3, 4]\n\n<strong>Explanation</strong>\n</pre>",
	}
	code := `class LRUCache:
    def __init__(self, capacity: int):
        self.c, self.d = capacity, OrderedDict()

    def get(self, key: int) -> int:
        if key not in self.d:
            return -1
        self.d.move_to_end(key)
        return self.d[key]

    def put(self, key: int, value: int) -> None:
        self.d[key] = value
        self.d.move_to_end(key)
        if len(self.d) > self.c:
            self.d.popitem(last=False)
`
	ctx := context.Background()
	v, err := s.RunLocal(ctx, q, "python3", code, q.TestInput())
	if err != nil || !v.Local || !v.Accepted || len(v.Cases) != 1 {
		t.Fatalf("lru: %+v, %v", v, err)
	}
	if c := v.Cases[0]; c.Output != "[null,null,null,1,null,-1,null,-1,3,4]" || c.Expected == "" {
		t.Fatalf("lru case: %+v", c)
	}
	// Forgetting to evict: wrong at the 6th call.
	v, err = s.RunLocal(ctx, q, "python3", strings.Replace(code, "self.d.popitem(last=False)", "pass", 1), q.TestInput())
	if err != nil || v.Accepted || v.Status != "Wrong Answer" {
		t.Fatalf("lru wrong: %+v, %v", v, err)
	}
}

// Other languages run offline with their own toolchain (skipped when it
// isn't installed): right, wrong, and one that doesn't build.
func TestRunLocalGo(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	s, _, _ := newJudgeService(t)
	q := &leetcode.Question{Slug: "two-sum",
		MetaDataJSON: `{"name":"twoSum","params":[{"name":"nums","type":"integer[]"},{"name":"target","type":"integer"}],"return":{"type":"integer[]","size":2}}`,
		Examples:     []string{"[2,7,11,15]\n9", "[3,2,4]\n6", "[3,3]\n6"},
		Content:      `<pre><strong>Output:</strong> [0,1]</pre><pre><strong>Output:</strong> [1,2]</pre><pre><strong>Output:</strong> [0,1]</pre>`,
	}
	right := `func twoSum(nums []int, target int) []int {
	fmt.Println("looking for", target)
	seen := map[int]int{}
	for i, n := range nums {
		if j, ok := seen[target-n]; ok {
			return []int{j, i}
		}
		seen[n] = i
	}
	return nil
}`
	ctx := context.Background()
	v, err := s.RunLocal(ctx, q, "golang", right, q.TestInput())
	if err != nil || !v.Local || !v.Accepted || v.TotalCorrect != 3 || v.Lang != "Go" {
		t.Fatalf("right: %+v, %v", v, err)
	}
	if v.Cases[0].Stdout != "looking for 9" || !strings.Contains(v.Stdout, "looking for 6") {
		t.Fatalf("stdout: %q / %q", v.Cases[0].Stdout, v.Stdout)
	}
	v, err = s.RunLocal(ctx, q, "golang", "func twoSum(nums []int, target int) []int {\n\treturn []int{0, 1}\n}", q.TestInput())
	if err != nil || v.Accepted || v.TotalCorrect != 2 || v.Cases[1].Pass {
		t.Fatalf("wrong: %+v, %v", v, err)
	}
	v, err = s.RunLocal(ctx, q, "golang", "func twoSum(nums []int, target int) []int {\n\treturn nums +\n}", q.TestInput())
	if err != nil || v.StatusCode != leetcode.StatusCompileError || !strings.Contains(v.Error, "solution.go:3") || strings.Contains(v.Error, "# leetrun") {
		t.Fatalf("compile: %+v, %v", v, err)
	}
	v, err = s.RunLocal(ctx, q, "golang", "func twoSum(nums []int, target int) []int {\n\tif target == 6 {\n\t\treturn []int{nums[9]}\n\t}\n\treturn []int{0, 1}\n}", q.TestInput())
	if err != nil || v.StatusCode != leetcode.StatusRuntimeError || !strings.Contains(v.Error, "index out of range") || !strings.Contains(v.Error, "Line 3") || v.Input != "[3,2,4]\n6" {
		t.Fatalf("crash: %+v, %v", v, err)
	}
}

// ---- the submit queue --------------------------------------------------------

func question(slug string) *leetcode.Question {
	return &leetcode.Question{QuestionID: "15", Slug: slug, Title: "Problem " + slug}
}

func TestQueuePersists(t *testing.T) {
	s, _, _ := newJudgeService(t)
	a, err := s.Enqueue(question("two-sum"), "python3", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enqueue(question("3sum"), "python3", "x"); err != nil {
		t.Fatal(err)
	}
	// The same problem and language again: the newer code, same place.
	if b, _ := s.Enqueue(question("two-sum"), "python3", "v2"); b.ID != a.ID {
		t.Fatal("replaced in place")
	}
	s2, err := NewService(s.Paths) // another leet, later
	if err != nil {
		t.Fatal(err)
	}
	q := s2.Queue()
	if len(q) != 2 || q[0].Slug != "two-sum" || q[0].Code != "v2" || q[1].Slug != "3sum" {
		t.Fatalf("queue %+v", q)
	}
	if fi, err := os.Stat(s.queuePath()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("queue.json mode %v, %v", fi.Mode(), err)
	}
	if err := s2.CancelQueued(q[1].ID); err != nil || len(s.Queue()) != 1 {
		t.Fatalf("cancel: %v", err)
	}
	if err := s2.CancelQueued("nope"); err == nil {
		t.Fatal("cancel of a missing item")
	}
}

func TestReplayInOrder(t *testing.T) {
	s, site, _ := newJudgeService(t)
	for _, slug := range []string{"a-one", "b-two", "c-three"} {
		if _, err := s.Enqueue(question(slug), "python3", "code "+slug); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.ReplayQueue(context.Background())
	if err != nil || n != 3 {
		t.Fatalf("replay %d, %v", n, err)
	}
	if got := site.sent(); !slices.Equal(got, []string{"a-one:code a-one", "b-two:code b-two", "c-three:code c-three"}) {
		t.Fatalf("sent %v", got)
	}
	if len(s.Queue()) != 0 {
		t.Fatal("queue empty after")
	}
	res := s.TakeQueueResults()
	if len(res) != 3 || res[0].Item.Slug != "a-one" || !res[0].Accepted || res[0].Status != "Accepted" || res[0].Item.Code != "" {
		t.Fatalf("results %+v", res)
	}
	if len(s.TakeQueueResults()) != 0 {
		t.Fatal("each result is shown once")
	}
	// Again: nothing to send, nothing sent twice.
	if n, _ := s.ReplayQueue(context.Background()); n != 0 || len(site.sent()) != 3 {
		t.Fatal("sent again")
	}
}

// Only LeetCode's Accepted counts: a wrong answer is a result, not a solve.
func TestReplayWrongAnswer(t *testing.T) {
	s, site, _ := newJudgeService(t)
	site.verdict = "submit_wrong"
	s.setProblems([]leetcode.Problem{{Slug: "a-one"}})
	_, _ = s.Enqueue(question("a-one"), "python3", "x")
	if n, err := s.ReplayQueue(context.Background()); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	res := s.TakeQueueResults()
	if len(res) != 1 || res[0].Accepted || res[0].Status != "Wrong Answer" || res[0].Passed == "" {
		t.Fatalf("%+v", res)
	}
	s.mu.Lock()
	st := s.problems[0].Status
	s.mu.Unlock()
	if st == "ac" {
		t.Fatal("marked solved")
	}
}

// With no network the queue waits, in order, and goes once it's back.
func TestReplayWaitsForTheNetwork(t *testing.T) {
	s, site, _ := newJudgeService(t)
	_, _ = s.Enqueue(question("a-one"), "python3", "1")
	_, _ = s.Enqueue(question("b-two"), "python3", "2")
	site.down.Store(true)
	n, err := s.ReplayQueue(context.Background())
	if n != 0 || !IsOffline(err) {
		t.Fatalf("offline replay %d, %v", n, err)
	}
	q := s.Queue()
	if len(q) != 2 || !q[0].SentAt.IsZero() {
		t.Fatalf("still queued, unmarked: %+v", q)
	}
	site.down.Store(false)
	if n, err := s.ReplayQueue(context.Background()); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if got := site.sent(); len(got) != 2 || got[0] != "a-one:1" {
		t.Fatalf("sent %v", got)
	}
}

// Two leets replaying at once (leet serve and a local leet) send each
// submit once.
func TestReplayNoDoubleSubmit(t *testing.T) {
	s1, site, _ := newJudgeService(t)
	s2, err := NewService(s1.Paths)
	if err != nil {
		t.Fatal(err)
	}
	s2.NewClient = s1.NewClient
	s2.NeetCode = s1.NeetCode
	for _, slug := range []string{"a-one", "b-two", "c-three", "d-four"} {
		_, _ = s1.Enqueue(question(slug), "python3", slug)
	}
	var wg sync.WaitGroup
	for _, s := range []*Service{s1, s2, s1, s2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if len(s.Queue()) == 0 {
					return
				}
				_, _ = s.ReplayQueue(context.Background())
				time.Sleep(5 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	got := site.sent()
	slices.Sort(got)
	if !slices.Equal(got, []string{"a-one:a-one", "b-two:b-two", "c-three:c-three", "d-four:d-four"}) {
		t.Fatalf("sent %v", got)
	}
}

// A submit marked as being sent by a leet that crashed is checked against
// LeetCode's latest submissions before it goes again.
func TestReplayAfterACrash(t *testing.T) {
	s, site, _ := newJudgeService(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	_, _ = s.Enqueue(question("a-one"), "python3", "1")
	_, _ = s.Enqueue(question("b-two"), "python3", "2")
	mark := func(slug string) {
		_ = s.withQueue(func(f *queueFile) bool {
			for i := range f.Items {
				if f.Items[i].Slug == slug {
					f.Items[i].SentAt = now.Add(-10 * time.Minute)
				}
			}
			return true
		})
	}
	// a-one reached LeetCode before the crash: not sent again.
	mark("a-one")
	site.recent = fmt.Sprintf(`[{"id":"9","titleSlug":"a-one","lang":"python3","statusDisplay":"Accepted","timestamp":"%d"}]`, now.Add(-9*time.Minute).Unix())
	if n, err := s.ReplayQueue(context.Background()); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if got := site.sent(); !slices.Equal(got, []string{"b-two:2"}) {
		t.Fatalf("sent %v", got)
	}
	// One that didn't reach it is sent.
	_, _ = s.Enqueue(question("c-three"), "python3", "3")
	mark("c-three")
	if n, _ := s.ReplayQueue(context.Background()); n != 1 || len(site.sent()) != 2 {
		t.Fatalf("sent %v", site.sent())
	}
	// One marked a moment ago belongs to another leet: left alone.
	_, _ = s.Enqueue(question("d-four"), "python3", "4")
	_ = s.withQueue(func(f *queueFile) bool { f.Items[0].SentAt = now; return true })
	if n, _ := s.ReplayQueue(context.Background()); n != 0 || len(s.Queue()) != 1 {
		t.Fatal("claimed by another")
	}
}

func TestSyncCommand(t *testing.T) {
	s, _, _ := newJudgeService(t)
	s.SetLang("3sum", "python3")
	_, _ = s.Enqueue(question("3sum"), "python3", "x")
	var out strings.Builder
	if err := SyncCommand(context.Background(), s, []string{"--offline"}, &out); err != nil {
		t.Fatal(err, out.String())
	}
	for _, want := range []string{"Saving problems for offline", "1 / 1", "Saved: 1 of 1 problems open offline", "Sending 1 queued submit to LeetCode", "✓ Problem 3sum (Python 3): Accepted"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := SyncCommand(context.Background(), s, nil, &out); err != nil || !strings.Contains(out.String(), "No submits waiting") {
		t.Fatal(err, out.String())
	}
	if err := SyncCommand(context.Background(), s, []string{"extra"}, &out); err == nil {
		t.Fatal("extra argument")
	}
}

// A queue waiting when leet starts goes at once, not on the first tick
// 30 seconds later.
func TestWatchQueueSendsAtStart(t *testing.T) {
	first, _, _ := newJudgeService(t)
	if _, err := first.Enqueue(question("a-one"), "python3", "x"); err != nil {
		t.Fatal(err)
	}
	s, site, _ := newJudgeService(t, first.Paths) // leet started again later
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.WatchQueue(ctx)
	for deadline := time.Now().Add(3 * time.Second); len(s.Queue()) > 0; {
		if time.Now().After(deadline) {
			t.Fatal("the queue waited for the first tick")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := site.sent(); len(got) != 1 {
		t.Fatalf("sent %v", got)
	}
}
