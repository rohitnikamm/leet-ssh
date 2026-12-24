package leetcode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Status codes the judge reports.
const (
	StatusAccepted      = 10
	StatusWrongAnswer   = 11
	StatusMemoryLimit   = 12
	StatusOutputLimit   = 13
	StatusTimeLimit     = 14
	StatusRuntimeError  = 15
	StatusInternalError = 16
	StatusCompileError  = 20
	StatusUnknownError  = 21
	StatusJudgeTimeout  = 30
	StatusRunning       = 0
)

// CheckResponse is the raw body of /submissions/detail/{id}/check/.
// Many fields change type between Run and Submit, so they stay raw.
type CheckResponse struct {
	State             string          `json:"state"` // PENDING, STARTED, SUCCESS
	StatusCode        int             `json:"status_code"`
	StatusMsg         string          `json:"status_msg"`
	Lang              string          `json:"lang"`
	PrettyLang        string          `json:"pretty_lang"`
	RunSuccess        bool            `json:"run_success"`
	StatusRuntime     string          `json:"status_runtime"`
	StatusMemory      string          `json:"status_memory"`
	RuntimePercentile *float64        `json:"runtime_percentile"`
	MemoryPercentile  *float64        `json:"memory_percentile"`
	TotalCorrect      *int            `json:"total_correct"`
	TotalTestcases    *int            `json:"total_testcases"`
	CompareResult     string          `json:"compare_result"`
	CorrectAnswer     *bool           `json:"correct_answer"`
	CodeAnswer        json.RawMessage `json:"code_answer"`
	ExpectedAnswer    json.RawMessage `json:"expected_code_answer"`
	CodeOutput        json.RawMessage `json:"code_output"`
	StdOutput         json.RawMessage `json:"std_output"`
	StdOutputList     json.RawMessage `json:"std_output_list"`
	ExpectedOutput    json.RawMessage `json:"expected_output"`
	LastTestcase      json.RawMessage `json:"last_testcase"`
	InputFormatted    json.RawMessage `json:"input_formatted"`
	Input             json.RawMessage `json:"input"`
	CompileError      string          `json:"compile_error"`
	FullCompileError  string          `json:"full_compile_error"`
	RuntimeError      string          `json:"runtime_error"`
	FullRuntimeError  string          `json:"full_runtime_error"`
	SubmissionID      string          `json:"submission_id"`
	TaskName          string          `json:"task_name"`
}

// Done reports whether the judge has finished.
func (r CheckResponse) Done() bool { return r.State == "SUCCESS" }

// strs reads a field that may be a string, a list of strings or null.
func strs(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	return []string{string(raw)}
}

func str(raw json.RawMessage) string { return strings.Join(strs(raw), "\n") }

// Kind says what the verdict is for.
type Kind int

// Run is sample cases; Submit is the full judge.
const (
	KindRun Kind = iota
	KindSubmit
)

// Case is one sample case in a Run.
type Case struct {
	Input    string
	Output   string
	Expected string
	Stdout   string
	Pass     bool
}

// Verdict is a judged result, ready to show.
type Verdict struct {
	Kind              Kind
	StatusCode        int
	Status            string // Accepted, Wrong Answer, ...
	Accepted          bool
	Lang              string
	Runtime           string
	Memory            string
	RuntimePercentile *float64
	MemoryPercentile  *float64
	TotalCorrect      int
	TotalTestcases    int
	Input             string // failing input (Submit)
	Output            string
	Expected          string
	Stdout            string
	Error             string // compile or runtime error text
	Cases             []Case // Run only
	SubmissionID      string // Submit only: for the runtime and memory charts
	// Local is a run on this Mac (offline), checked against the
	// statement's examples: not judged by LeetCode.
	Local bool
}

// ParseVerdict turns a finished check response into a Verdict. input is
// what was sent to Run (ignored for Submit); caseCount is how many cases it holds.
func ParseVerdict(kind Kind, r CheckResponse, input string, caseCount int) Verdict {
	v := Verdict{
		Kind:              kind,
		StatusCode:        r.StatusCode,
		Status:            r.StatusMsg,
		Lang:              r.PrettyLang,
		Runtime:           r.StatusRuntime,
		Memory:            r.StatusMemory,
		RuntimePercentile: r.RuntimePercentile,
		MemoryPercentile:  r.MemoryPercentile,
	}
	if v.Lang == "" {
		v.Lang = r.Lang
	}
	if kind == KindSubmit {
		v.SubmissionID = r.SubmissionID
	}
	if r.TotalCorrect != nil {
		v.TotalCorrect = *r.TotalCorrect
	}
	if r.TotalTestcases != nil {
		v.TotalTestcases = *r.TotalTestcases
	}
	if v.Status == "" {
		v.Status = statusName(r.StatusCode)
	}
	switch r.StatusCode {
	case StatusCompileError:
		v.Error = firstNonEmpty(r.FullCompileError, r.CompileError)
	case StatusRuntimeError:
		v.Error = firstNonEmpty(r.FullRuntimeError, r.RuntimeError)
	}

	if kind == KindSubmit {
		v.Accepted = r.StatusCode == StatusAccepted
		v.Input = firstNonEmpty(str(r.InputFormatted), str(r.LastTestcase), str(r.Input))
		v.Output = str(r.CodeOutput)
		v.Expected = str(r.ExpectedOutput)
		v.Stdout = str(r.StdOutput)
		return v
	}

	// Run: compare each sample's answer with the expected one.
	answers := trimTrailingEmpty(strs(r.CodeAnswer))
	expected := trimTrailingEmpty(strs(r.ExpectedAnswer))
	stdout := strs(r.StdOutputList)
	inputs := splitCases(input, caseCount)
	n := max(len(answers), len(expected), len(inputs))
	allPass := r.StatusCode == StatusAccepted
	for i := 0; i < n; i++ {
		c := Case{Input: at(inputs, i), Output: at(answers, i), Expected: at(expected, i), Stdout: at(stdout, i)}
		if i < len(r.CompareResult) {
			c.Pass = r.CompareResult[i] == '1'
		} else {
			c.Pass = r.StatusCode == StatusAccepted && c.Output == c.Expected
		}
		if !c.Pass {
			allPass = false
		}
		v.Cases = append(v.Cases, c)
	}
	if r.CorrectAnswer != nil && r.StatusCode == StatusAccepted {
		allPass = *r.CorrectAnswer
	}
	v.Accepted = allPass
	if r.StatusCode == StatusAccepted && !allPass {
		v.Status = "Wrong Answer"
		v.StatusCode = StatusWrongAnswer
	}
	if v.TotalTestcases == 0 {
		v.TotalTestcases = len(v.Cases)
		for _, c := range v.Cases {
			if c.Pass {
				v.TotalCorrect++
			}
		}
	}
	return v
}

func statusName(code int) string {
	switch code {
	case StatusAccepted:
		return "Accepted"
	case StatusWrongAnswer:
		return "Wrong Answer"
	case StatusMemoryLimit:
		return "Memory Limit Exceeded"
	case StatusOutputLimit:
		return "Output Limit Exceeded"
	case StatusTimeLimit:
		return "Time Limit Exceeded"
	case StatusRuntimeError:
		return "Runtime Error"
	case StatusInternalError:
		return "Internal Error"
	case StatusCompileError:
		return "Compile Error"
	case StatusJudgeTimeout:
		return "Timeout"
	}
	return "Unknown (" + strconv.Itoa(code) + ")"
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

func trimTrailingEmpty(s []string) []string {
	for len(s) > 0 && s[len(s)-1] == "" {
		s = s[:len(s)-1]
	}
	return s
}

func at(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return ""
}

// splitCases cuts the Run input into n cases of equal line counts.
func splitCases(input string, n int) []string {
	input = strings.TrimRight(input, "\n")
	if input == "" {
		return nil
	}
	lines := strings.Split(input, "\n")
	if n <= 0 || len(lines)%n != 0 {
		return []string{input}
	}
	per := len(lines) / n
	out := make([]string, 0, n)
	for i := 0; i < len(lines); i += per {
		out = append(out, strings.Join(lines[i:i+per], "\n"))
	}
	return out
}

// ParamCount is how many input lines one case of this question has.
func (q *Question) ParamCount() int {
	var md struct {
		Params       []json.RawMessage `json:"params"`
		SystemDesign bool              `json:"systemdesign"`
		ClassName    string            `json:"classname"`
	}
	if json.Unmarshal([]byte(q.MetaDataJSON), &md) != nil {
		return 1
	}
	if md.SystemDesign || md.ClassName != "" {
		return 2
	}
	if len(md.Params) == 0 {
		return 1
	}
	return len(md.Params)
}

// CaseCount is how many cases a Run input holds for this question.
func (q *Question) CaseCount(input string) int {
	input = strings.TrimRight(input, "\n")
	if input == "" {
		return 0
	}
	lines := strings.Count(input, "\n") + 1
	per := q.ParamCount()
	if lines%per != 0 {
		return 1
	}
	return lines / per
}

// ---- endpoints ------------------------------------------------------------

type runRequest struct {
	Lang       string `json:"lang"`
	QuestionID string `json:"question_id"`
	TypedCode  string `json:"typed_code"`
	DataInput  string `json:"data_input,omitempty"`
}

// Run sends code to be run against input (sample cases) and waits for the result.
func (c *Client) Run(ctx context.Context, q *Question, lang, code, input string) (Verdict, error) {
	if !c.SignedIn() {
		return Verdict{}, ErrSignedOut
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/problems/"+q.Slug+"/interpret_solution/", q.URL(),
		runRequest{Lang: lang, QuestionID: q.QuestionID, TypedCode: code, DataInput: input})
	if err != nil {
		return Verdict{}, err
	}
	var resp struct {
		InterpretID string `json:"interpret_id"`
		Error       string `json:"error"`
	}
	if err := c.do(req, &resp); err != nil {
		return Verdict{}, err
	}
	if resp.InterpretID == "" {
		return Verdict{}, fmt.Errorf("LeetCode did not start the run: %s", firstNonEmpty(resp.Error, "no run id"))
	}
	r, err := c.Poll(ctx, resp.InterpretID, q.URL())
	if err != nil {
		return Verdict{}, err
	}
	return ParseVerdict(KindRun, r, input, q.CaseCount(input)), nil
}

// Submit sends code to the full judge and waits for the verdict.
func (c *Client) Submit(ctx context.Context, q *Question, lang, code string) (Verdict, error) {
	if !c.SignedIn() {
		return Verdict{}, ErrSignedOut
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/problems/"+q.Slug+"/submit/", q.URL(),
		runRequest{Lang: lang, QuestionID: q.QuestionID, TypedCode: code})
	if err != nil {
		return Verdict{}, err
	}
	var resp struct {
		SubmissionID json.Number `json:"submission_id"`
		Error        string      `json:"error"`
	}
	if err := c.do(req, &resp); err != nil {
		return Verdict{}, err
	}
	if resp.SubmissionID == "" {
		return Verdict{}, fmt.Errorf("LeetCode did not take the submission: %s", firstNonEmpty(resp.Error, "no submission id"))
	}
	r, err := c.Poll(ctx, resp.SubmissionID.String(), q.URL())
	if err != nil {
		return Verdict{}, err
	}
	v := ParseVerdict(KindSubmit, r, "", 0)
	v.SubmissionID = resp.SubmissionID.String()
	return v, nil
}

// Poll checks a run or submission until the judge is done.
func (c *Client) Poll(ctx context.Context, id, referer string) (CheckResponse, error) {
	deadline := time.Now().Add(c.PollLimit)
	for {
		req, err := c.newRequest(ctx, http.MethodGet, "/submissions/detail/"+id+"/check/", referer, nil)
		if err != nil {
			return CheckResponse{}, err
		}
		var r CheckResponse
		if err := c.do(req, &r); err != nil {
			return CheckResponse{}, err
		}
		if r.Done() {
			return r, nil
		}
		if time.Now().After(deadline) {
			return CheckResponse{}, fmt.Errorf("the judge is still busy after %s; try again", c.PollLimit)
		}
		select {
		case <-ctx.Done():
			return CheckResponse{}, ctx.Err()
		case <-time.After(c.PollEvery):
		}
	}
}

// ReturnType is the type the solution returns ("TreeNode", "integer[]"),
// or "" when the question doesn't say.
func (q *Question) ReturnType() string {
	var md struct {
		Return struct {
			Type string `json:"type"`
		} `json:"return"`
	}
	if json.Unmarshal([]byte(q.MetaDataJSON), &md) != nil {
		return ""
	}
	return md.Return.Type
}

// MethodName is the method the solution defines ("twoSum"), or "".
func (q *Question) MethodName() string {
	var md struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(q.MetaDataJSON), &md) != nil {
		return ""
	}
	return md.Name
}
