// Package viz runs a Python solution on one test case under a tracer and
// returns what happened line by line: the line about to run, the call
// stack, the variables, the linked-list and tree nodes they reach. It
// runs on this machine only, in a sandbox without network access, and
// sends the code and the trace nowhere.
package viz

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed harness.py
var harness []byte

const (
	MaxSteps = 2000
	MaxBytes = 64 << 10 // state per step
	Timeout  = 10 * time.Second
)

// ErrLanguage: only Python is traced.
var ErrLanguage = errors.New("the visualizer supports Python for now")

// Value is a traced value.
type Value struct {
	Kind  string // none bool int float str list tuple set dict node obj more
	Text  string // the scalar as Python prints it (str: the string itself)
	Items []Value
	Pairs [][2]Value
	Len   int // the container's real length (Items may be cut at 200)
	ID    int // node
}

// UnmarshalJSON reads the harness's tagged arrays: ["int","3"],
// ["list",[...],n], ["node",7].
func (v *Value) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) == 0 {
		return fmt.Errorf("bad value %s", b)
	}
	if err := json.Unmarshal(raw[0], &v.Kind); err != nil {
		return err
	}
	arg := func(i int, into any) error {
		if i >= len(raw) {
			return nil
		}
		return json.Unmarshal(raw[i], into)
	}
	switch v.Kind {
	case "none":
		v.Text = "None"
	case "bool":
		var b bool
		if err := arg(1, &b); err != nil {
			return err
		}
		v.Text = map[bool]string{true: "True", false: "False"}[b]
	case "int", "float", "str", "obj", "more":
		return arg(1, &v.Text)
	case "node":
		return arg(1, &v.ID)
	case "list", "tuple", "set":
		if err := arg(1, &v.Items); err != nil {
			return err
		}
		return arg(2, &v.Len)
	case "dict":
		var ps [][]Value
		if err := arg(1, &ps); err != nil {
			return err
		}
		for _, p := range ps {
			if len(p) == 2 {
				v.Pairs = append(v.Pairs, [2]Value{p[0], p[1]})
			}
		}
		return arg(2, &v.Len)
	}
	return nil
}

// String is the value as Python would print it (short).
func (v Value) String() string {
	switch v.Kind {
	case "str":
		return strconv.Quote(v.Text)
	case "list", "tuple", "set":
		open, close := "[", "]"
		if v.Kind == "tuple" {
			open, close = "(", ")"
		} else if v.Kind == "set" {
			open, close = "{", "}"
		}
		var parts []string
		for _, x := range v.Items {
			parts = append(parts, x.String())
		}
		if v.Len > len(v.Items) {
			parts = append(parts, "…")
		}
		return open + strings.Join(parts, ", ") + close
	case "dict":
		var parts []string
		for _, p := range v.Pairs {
			parts = append(parts, p[0].String()+": "+p[1].String())
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case "node":
		return "node#" + strconv.Itoa(v.ID)
	case "more":
		return v.Text + "(…)"
	}
	return v.Text
}

// Equal says whether two values look the same.
func (v Value) Equal(o Value) bool { return v.Kind == o.Kind && v.String() == o.String() }

// Var is a named variable.
type Var struct {
	Name string
	V    Value
}

func (v *Var) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) != 2 {
		return fmt.Errorf("bad variable %s", b)
	}
	if err := json.Unmarshal(raw[0], &v.Name); err != nil {
		return err
	}
	return json.Unmarshal(raw[1], &v.V)
}

// Frame is one call on the stack.
type Frame struct {
	Fn   string `json:"fn"`
	Line int    `json:"line"`
	Args string `json:"args"`
}

// Node is a ListNode or TreeNode.
type Node struct {
	T     string `json:"t"` // "list" or "tree"
	Val   Value  `json:"val"`
	Next  *int   `json:"next"`
	Left  *int   `json:"left"`
	Right *int   `json:"right"`
}

// Step is the state just before a line runs (Event "line"), or as a call
// returns (Event "return", with Ret).
type Step struct {
	Line   int           `json:"line"`
	Event  string        `json:"event"`
	Stack  []Frame       `json:"stack"`
	Locals []Var         `json:"locals"`
	Heap   map[int]*Node `json:"-"`
	Ret    *Value        `json:"ret"`
	Big    bool          `json:"big"` // the state was over MaxBytes and is left out
}

func (s *Step) UnmarshalJSON(b []byte) error {
	type plain Step
	var aux struct {
		plain
		Heap map[string]*Node `json:"heap"`
	}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*s = Step(aux.plain)
	s.Heap = map[int]*Node{}
	for k, n := range aux.Heap {
		if id, err := strconv.Atoi(k); err == nil {
			s.Heap[id] = n
		}
	}
	return nil
}

// Var finds a local by name.
func (s *Step) Var(name string) (Value, bool) {
	for _, v := range s.Locals {
		if v.Name == name {
			return v.V, true
		}
	}
	return Value{}, false
}

// Trace is a whole run.
type Trace struct {
	Steps     []Step `json:"steps"`
	Stopped   bool   `json:"stopped"` // hit MaxSteps
	Error     string `json:"error"`   // the exception, if the code raised one
	ErrorLine int    `json:"errorLine"`
	Result    *Value `json:"result"`
	Stdout    string `json:"stdout"`
	// JSON is the result the way LeetCode prints it ([1,2], a list for a
	// ListNode, level order for a TreeNode); Arg0 the first argument after
	// the call, for in-place problems.
	JSON string `json:"json"`
	Arg0 string `json:"arg0"`
}

// Param is a parameter of the method: its name and LeetCode type.
type Param struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Job is one run.
type Job struct {
	Code   string   `json:"code"`
	Method string   `json:"method"`
	Params []Param  `json:"params"`
	Args   []string `json:"args"` // one test case, a JSON value per parameter
	Steps  int      `json:"maxSteps"`
	Bytes  int      `json:"maxBytes"`
	// NoTrace runs the code without recording steps (leet's offline runs).
	NoTrace bool `json:"noTrace,omitempty"`
}

// Python finds a Python 3: $LEET_PYTHON, Homebrew's, then the PATH's.
func Python() (string, error) {
	if p := os.Getenv("LEET_PYTHON"); p != "" {
		return p, nil
	}
	cands := []string{"/opt/homebrew/bin/python3", "/usr/local/bin/python3"}
	more, _ := filepath.Glob("/opt/homebrew/bin/python3.[0-9]*")
	sort.Sort(sort.Reverse(sort.StringSlice(more)))
	for _, m := range more {
		if !strings.HasSuffix(m, "-config") {
			cands = append(cands, m)
		}
	}
	for _, c := range cands {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c, nil
		}
	}
	if p, err := exec.LookPath("python3"); err == nil {
		return p, nil
	}
	if _, err := os.Stat("/usr/bin/python3"); err == nil {
		return "/usr/bin/python3", nil
	}
	return "", errors.New("the visualizer needs Python 3: brew install python")
}

// Run traces the job. The code runs in a temporary directory with a
// minimal environment, no network and no writes outside that directory
// (macOS sandbox), and is stopped after timeout.
func Run(ctx context.Context, j Job, timeout time.Duration) (*Trace, error) {
	out, err := run(ctx, j, timeout)
	if err != nil {
		return nil, err
	}
	return Parse(out)
}

// Parse reads the harness's JSON.
func Parse(b []byte) (*Trace, error) {
	var t Trace
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func runRaw(ctx context.Context, j Job) ([]byte, error) { return run(ctx, j, 0) }

func run(ctx context.Context, j Job, timeout time.Duration) ([]byte, error) {
	py, err := Python()
	if err != nil {
		return nil, err
	}
	if j.Steps == 0 {
		j.Steps = MaxSteps
	}
	if j.Bytes == 0 {
		j.Bytes = MaxBytes
	}
	if timeout == 0 {
		timeout = Timeout
	}
	dir, err := os.MkdirTemp("", "leet-viz-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "harness.py")
	if err := os.WriteFile(script, harness, 0o600); err != nil {
		return nil, err
	}
	in, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	argv := []string{py, "-I", "-B", script}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/usr/bin/sandbox-exec"); err == nil {
			real, _ := filepath.EvalSymlinks(dir)
			argv = append([]string{"/usr/bin/sandbox-exec", "-p", profile(real)}, argv...)
		}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "PYTHONHASHSEED=0", "PYTHONIOENCODING=utf-8", "LANG=en_US.UTF-8"}
	cmd.Stdin = bytes.NewReader(in)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("your code ran for more than %s", timeout)
	}
	if !json.Valid(out.Bytes()) {
		msg := strings.TrimSpace(errb.String())
		if err != nil && msg == "" {
			msg = err.Error()
		}
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}
		if msg == "" {
			msg = "no trace came back"
		}
		return nil, errors.New("the tracer failed: " + msg)
	}
	return out.Bytes(), nil
}

// profile is the macOS sandbox: everything a Python run needs to read,
// but no network and no writes outside its own directory.
func profile(dir string) string {
	q := strconv.Quote(dir)
	return `(version 1)
(allow default)
(deny network*)
(deny file-write*)
(allow file-write* (subpath ` + q + `))
(allow file-write-data (literal "/dev/null"))
(deny process-fork)
`
}
