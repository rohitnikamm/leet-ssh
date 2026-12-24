// Package localrun runs a LeetCode solution on this Mac, offline, in the
// languages it has a toolchain for. leet writes each test case's arguments
// into a small program in the solution's own language (so no language needs
// a parser for LeetCode's input), builds it once and runs every case in it.
// The program prints each result the way LeetCode does ([1,2], a ListNode
// as its list, a TreeNode in level order, a design problem's calls as
// [null,1,...]) between markers, so the solution's own prints stay apart.
package localrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Param is one parameter: its name and LeetCode's type, normalised
// ("integer[]", "list<list<string>>", "treenode").
type Param struct {
	Name string
	Type string
}

// Sig is a function or a method.
type Sig struct {
	Name   string
	Params []Param
	Return string
}

// Spec is what metaData says the solution is: a function, or a class
// (a design problem) built with Ctor and called with Methods.
type Spec struct {
	Fn      *Sig
	Class   string
	Ctor    []Param
	Methods map[string]Sig
	// Pos is the index of a linked-list cycle's pos parameter (the list's
	// tail links to node pos; the function doesn't take it), or -1.
	Pos int
	// Manual is a problem LeetCode runs with its own driver: its metaData
	// may not be the solution's signature (a graph given as edges).
	Manual bool
	// Out is the parameter a function with no return value changes in
	// place, whose value is the output (metaData's output.paramindex), or -1.
	Out int
}

// Design reports a design problem.
func (s *Spec) Design() bool { return s.Class != "" }

// Case is one test case: its input lines and their values.
type Case struct {
	Input string
	Args  []any // a function's arguments, one per parameter
	Ops   []string
	OpArg [][]any // a design problem's calls and their arguments
}

// Out is one case's result.
type Out struct {
	Output string // as LeetCode prints it
	Stdout string
}

// Failure is a run that stopped: the case it stopped in, why and where.
type Failure struct {
	Case   int
	Status string // "Runtime Error", "Time Limit Exceeded"
	Msg    string
	Line   int    // in the solution, when known
	Stdout string // what the case printed before it stopped
}

// Result is a run: each finished case's output, then the compile error or
// the failure that stopped it, if any.
type Result struct {
	Cases   []Out
	Compile string
	Failed  *Failure
}

// norm is LeetCode's type, lower case, without spaces.
func norm(t string) string { return strings.ToLower(strings.ReplaceAll(t, " ", "")) }

// elem is the element type of an array or list type.
func elem(t string) (string, bool) {
	if strings.HasSuffix(t, "[]") {
		return t[:len(t)-2], true
	}
	if strings.HasPrefix(t, "list<") && strings.HasSuffix(t, ">") {
		return t[5 : len(t)-1], true
	}
	return "", false
}

var scalars = map[string]bool{"integer": true, "long": true, "double": true, "float": true,
	"boolean": true, "string": true, "character": true, "listnode": true, "treenode": true}

// supported reports whether a type can be written in every language here.
func supported(t string) bool {
	if e, ok := elem(t); ok {
		return supported(e)
	}
	return scalars[t]
}

// ErrUnsupported is a problem with a type the local runs don't build yet
// (a graph's Node, a random-pointer list).
type ErrUnsupported struct{ Type string }

func (e ErrUnsupported) Error() string {
	return "offline runs can't build a " + e.Type + " yet; s still queues the submit for LeetCode"
}

// mdParam is a parameter in metaData; one with a lang is for that
// language only (C's array sizes).
type mdParam struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Lang string `json:"lang"`
}

// manualOK are the problems with their own driver that the local runs
// build right: the cycle's pos is handled; the grid is as it says.
var manualOK = map[string]bool{"linked-list-cycle": true, "linked-list-cycle-ii": true, "number-of-islands": true}

// ErrManual is a problem LeetCode runs with its own driver that the
// local runs don't build yet.
var ErrManual = errors.New("offline runs can't build this problem's input yet (LeetCode runs it with its own driver); s still queues the submit")

// Check reports whether slug, with this spec, runs offline.
func (s *Spec) Check(slug string) error {
	if s.Manual && !manualOK[slug] {
		return ErrManual
	}
	return nil
}

// ParseSpec reads metaData.
func ParseSpec(meta string) (*Spec, error) {
	var md struct {
		Name   string    `json:"name"`
		Params []mdParam `json:"params"`
		Return struct {
			Type string `json:"type"`
		} `json:"return"`
		ClassName   string `json:"classname"`
		Constructor struct {
			Params []mdParam `json:"params"`
		} `json:"constructor"`
		Methods []struct {
			Name   string    `json:"name"`
			Params []mdParam `json:"params"`
			Return struct {
				Type string `json:"type"`
			} `json:"return"`
		} `json:"methods"`
		SystemDesign bool `json:"systemdesign"`
		Output       struct {
			ParamIndex *int `json:"paramindex"`
		} `json:"output"`
		Manual bool `json:"manual"`
	}
	if err := json.Unmarshal([]byte(meta), &md); err != nil {
		return nil, errors.New("this problem's details are missing; open it once online")
	}
	check := func(t string) (string, error) {
		n := norm(t)
		if n == "void" || supported(n) {
			return n, nil
		}
		return "", ErrUnsupported{Type: t}
	}
	s := &Spec{Pos: -1, Out: -1, Manual: md.Manual}
	if md.Output.ParamIndex != nil {
		s.Out = *md.Output.ParamIndex
	}
	if md.ClassName != "" {
		s.Class = md.ClassName
		s.Methods = map[string]Sig{}
		for _, p := range md.Constructor.Params {
			if p.Lang != "" {
				continue
			}
			t, err := check(p.Type)
			if err != nil {
				return nil, err
			}
			s.Ctor = append(s.Ctor, Param{p.Name, t})
		}
		for _, m := range md.Methods {
			sg := Sig{Name: m.Name}
			for _, p := range m.Params {
				if p.Lang != "" {
					continue
				}
				t, err := check(p.Type)
				if err != nil {
					return nil, err
				}
				sg.Params = append(sg.Params, Param{p.Name, t})
			}
			r, err := check(m.Return.Type)
			if err != nil {
				return nil, err
			}
			if r == "" {
				r = "void"
			}
			sg.Return = r
			s.Methods[m.Name] = sg
		}
		return s, nil
	}
	if md.Name == "" {
		return nil, errors.New("this problem's details are missing; open it once online")
	}
	fn := &Sig{Name: md.Name}
	sawList := false
	for _, p := range md.Params {
		if p.Lang != "" {
			continue
		}
		i := len(fn.Params)
		t, err := check(p.Type)
		if err != nil {
			return nil, err
		}
		if sawList && p.Name == "pos" && t == "integer" {
			s.Pos = i
		}
		sawList = sawList || t == "listnode"
		fn.Params = append(fn.Params, Param{p.Name, t})
	}
	r, err := check(md.Return.Type)
	if err != nil {
		return nil, err
	}
	fn.Return = r
	s.Fn = fn
	return s, nil
}

// decode reads one input line as JSON.
func decode(line string) (any, error) {
	d := json.NewDecoder(strings.NewReader(line))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// ParseCases splits the input into cases: a line per parameter, or two
// lines (the calls, their arguments) for a design problem.
func ParseCases(s *Spec, input string) ([]Case, error) {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	per := 2
	if s.Fn != nil {
		per = max(len(s.Fn.Params), 1)
	}
	if len(lines) == 0 || len(lines)%per != 0 {
		return nil, fmt.Errorf("the input needs %d line(s) per case; it has %d", per, len(lines))
	}
	var out []Case
	for i := 0; i < len(lines); i += per {
		c := Case{Input: strings.Join(lines[i:i+per], "\n")}
		if s.Fn != nil {
			if len(s.Fn.Params) == 0 {
				out = append(out, c)
				continue
			}
			for j := range per {
				v, err := decode(lines[i+j])
				if err != nil {
					return nil, fmt.Errorf("line %d isn't a value leet can read: %s", i+j+1, lines[i+j])
				}
				c.Args = append(c.Args, v)
			}
			out = append(out, c)
			continue
		}
		ops, err1 := decode(lines[i])
		args, err2 := decode(lines[i+1])
		ol, ok1 := ops.([]any)
		al, ok2 := args.([]any)
		if err1 != nil || err2 != nil || !ok1 || !ok2 || len(ol) != len(al) || len(ol) == 0 {
			return nil, fmt.Errorf("lines %d and %d should be the calls and their arguments, the same length", i+1, i+2)
		}
		for k, o := range ol {
			name, _ := o.(string)
			a, _ := al[k].([]any)
			if k == 0 {
				if name != s.Class {
					return nil, fmt.Errorf("the first call should be %s, not %v", s.Class, o)
				}
				if len(a) != len(s.Ctor) {
					return nil, fmt.Errorf("%s takes %d argument(s); the input gives %d", s.Class, len(s.Ctor), len(a))
				}
			} else {
				m, ok := s.Methods[name]
				if !ok {
					return nil, fmt.Errorf("%s has no method %v", s.Class, o)
				}
				if len(a) != len(m.Params) {
					return nil, fmt.Errorf("%s takes %d argument(s); call %d gives %d", name, len(m.Params), k+1, len(a))
				}
			}
			c.Ops = append(c.Ops, name)
			c.OpArg = append(c.OpArg, a)
		}
		out = append(out, c)
	}
	return out, nil
}

// ---- languages ----------------------------------------------------------------

// program is what a language writes: its files, how to build it (no
// steps for a script), how to run it, and where the solution's lines are
// in its messages.
type program struct {
	files   map[string]string
	build   [][]string
	run     []string
	env     []string
	srcName string // the solution's file name in messages ("solution.go")
	// crash reads a crash's stderr: its message and line.
	crash func(stderr string) (string, int)
	// retry may change the files after a failed build and ask for another
	// (Go: drop an import the code doesn't use).
	retry func(files map[string]string, msg string) bool
	// tidy may clean a compile error's text.
	tidy func(msg string) string
	// syntaxAtRun is a script whose syntax errors show only when it runs:
	// a run that fails before any case began with one is a compile error.
	syntaxAtRun *regexp.Regexp
}

type language struct {
	name string
	gen  func(s *Spec, cases []Case, code string) (*program, error)
}

var languages = map[string]language{
	"python3":    {"Python 3", genPython},
	"python":     {"Python", genPython},
	"javascript": {"JavaScript", genJS},
	"typescript": {"TypeScript", genTS},
	"golang":     {"Go", genGo},
	"cpp":        {"C++", genCpp},
	"swift":      {"Swift", genSwift},
}

// Supports reports whether lang (LeetCode's slug) runs offline here at all.
func Supports(lang string) bool { _, ok := languages[lang]; return ok }

// Names lists the languages offline runs know, for messages.
func Names() string {
	var ns []string
	seen := map[string]bool{}
	for _, slug := range []string{"python3", "javascript", "typescript", "golang", "cpp", "swift"} {
		if n := strings.TrimSuffix(languages[slug].name, " 3"); !seen[n] {
			seen[n] = true
			ns = append(ns, n)
		}
	}
	return strings.Join(ns[:len(ns)-1], ", ") + " and " + ns[len(ns)-1]
}

// ErrLang is a language offline runs don't know.
var ErrLang = errors.New("offline runs work in " + Names())

// Timeouts: building, and running every case.
var (
	BuildTimeout = 90 * time.Second
	RunTimeout   = 10 * time.Second
)

// Run builds the solution with the cases and runs it. dir holds the
// build (a fresh folder under it); cache is for a toolchain's cache.
func Run(ctx context.Context, lang, code string, s *Spec, cases []Case, dir string) (*Result, error) {
	l, ok := languages[lang]
	if !ok {
		return nil, ErrLang
	}
	p, err := l.gen(s, cases, code)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(dir, "run-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	write := func() error {
		for name, src := range p.files {
			if err := os.WriteFile(filepath.Join(work, name), []byte(src), 0o600); err != nil {
				return err
			}
		}
		return nil
	}
	if err := write(); err != nil {
		return nil, err
	}
	for i := 0; i < len(p.build); i++ {
		msg, err := runStep(ctx, work, p.build[i], p.env, BuildTimeout, nil)
		if err == nil {
			continue
		}
		if errors.Is(err, errTimeout) {
			return nil, errors.New("building it took too long")
		}
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return nil, err
		}
		if p.retry != nil && p.retry(p.files, msg) {
			if err := write(); err != nil {
				return nil, err
			}
			i--
			continue
		}
		msg = clean(msg, work)
		if p.tidy != nil {
			msg = p.tidy(msg)
		}
		return &Result{Compile: msg}, nil
	}
	outPath := filepath.Join(work, "stdout.txt")
	f, err := os.Create(outPath)
	if err != nil {
		return nil, err
	}
	stderr, runErr := runStep(ctx, work, p.run, p.env, RunTimeout, f)
	f.Close()
	raw, _ := os.ReadFile(outPath)
	res := parseOut(string(raw))
	timedOut := errors.Is(runErr, errTimeout)
	var ee *exec.ExitError
	if runErr != nil && !timedOut && !errors.As(runErr, &ee) {
		return nil, runErr
	}
	if p.syntaxAtRun != nil && runErr != nil && !timedOut && res.begun == 0 && p.syntaxAtRun.MatchString(stderr) {
		return &Result{Compile: clean(stderr, work)}, nil
	}
	if res.Failed == nil && (timedOut || runErr != nil) {
		at := len(res.Cases)
		if res.begun > at {
			at = res.begun - 1
		}
		f := &Failure{Case: at, Status: "Runtime Error", Stdout: res.stdout[at]}
		if timedOut {
			f.Status, f.Msg = "Time Limit Exceeded", "It ran for longer than "+RunTimeout.String()
		} else {
			f.Msg, f.Line = p.crash(clean(stderr, work))
			if f.Msg == "" {
				f.Msg = "It stopped: " + ee.String()
			}
		}
		res.Failed = f
	}
	if res.Failed == nil && len(res.Cases) < len(cases) {
		res.Failed = &Failure{Case: len(res.Cases), Status: "Runtime Error", Msg: "It stopped before every case ran"}
	}
	return &res.Result, nil
}

var errTimeout = errors.New("timed out")

// runStep runs one command in dir; its stderr (and stdout, unless out is
// set) comes back as text.
func runStep(ctx context.Context, dir string, argv, env []string, timeout time.Duration, out *os.File) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	// Its own process group, so a timeout stops what it started too (a
	// compiler's front end, the solution's children).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = append(os.Environ(), env...)
	var buf bytes.Buffer
	cmd.Stderr = &limited{&buf, 64 << 10}
	if out != nil {
		cmd.Stdout = out
	} else {
		cmd.Stdout = cmd.Stderr
	}
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return buf.String(), errTimeout
	}
	return buf.String(), err
}

type limited struct {
	b *bytes.Buffer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.n - l.b.Len(); room > 0 {
		l.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// clean drops the build folder from messages.
func clean(s, work string) string {
	s = strings.ReplaceAll(s, work+string(filepath.Separator), "")
	s = strings.ReplaceAll(s, work, "")
	return strings.TrimSpace(s)
}

type parsed struct {
	Result
	begun  int
	stdout map[int]string
}

// parseOut reads the program's stdout: \x1eB<i>\n starts case i; then
// the solution's prints; \x1eR<i>\t<output>\n is its result and
// \x1eE<i>\t<line>\t<message>\n the exception that stopped it.
func parseOut(raw string) parsed {
	var p parsed
	parts := strings.Split(raw, "\x1e")
	stdout := map[int]*strings.Builder{}
	cur := -1
	add := func(s string) {
		if cur < 0 || s == "" {
			return
		}
		if stdout[cur] == nil {
			stdout[cur] = &strings.Builder{}
		}
		stdout[cur].WriteString(s)
	}
	outputs := map[int]string{}
	for _, part := range parts[1:] {
		if part == "" {
			continue
		}
		head, rest, _ := strings.Cut(part, "\n")
		kind, body := head[0], head[1:]
		num, payload, _ := strings.Cut(body, "\t")
		i, err := strconv.Atoi(num)
		if err != nil {
			add("\x1e" + part)
			continue
		}
		switch kind {
		case 'B':
			cur = i
			p.begun = max(p.begun, i+1)
		case 'R':
			outputs[i] = payload
		case 'E':
			if p.Failed != nil {
				break // the first one stopped it
			}
			line, msg, _ := strings.Cut(payload, "\t")
			n, _ := strconv.Atoi(line)
			p.Failed = &Failure{Case: i, Status: "Runtime Error", Msg: strings.ReplaceAll(msg, "\x1f", "\n"), Line: n}
		}
		add(rest)
	}
	keys := make([]int, 0, len(outputs))
	for k := range outputs {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	p.stdout = map[int]string{}
	for k, b := range stdout {
		p.stdout[k] = strings.TrimRight(b.String(), "\n")
	}
	for i := 0; i < len(keys) && keys[i] == i; i++ {
		p.Cases = append(p.Cases, Out{Output: outputs[i], Stdout: p.stdout[i]})
	}
	if p.Failed != nil {
		p.Cases = p.Cases[:min(len(p.Cases), p.Failed.Case)]
		p.Failed.Stdout = p.stdout[p.Failed.Case]
	}
	return p
}

// ---- shared helpers for the generators ----------------------------------------

// definesType reports whether the code defines a type itself (most
// templates keep LeetCode's definition in a comment).
func definesType(code string, re *regexp.Regexp) bool { return re.MatchString(code) }

// treeVals is a TreeNode's level-order list as strings ("1", "null").
func treeVals(v any) []string {
	a, _ := v.([]any)
	out := make([]string, 0, len(a))
	for _, x := range a {
		if x == nil {
			out = append(out, "null")
		} else {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}

// listVals is a ListNode's values.
func listVals(v any) []string {
	a, _ := v.([]any)
	out := make([]string, 0, len(a))
	for _, x := range a {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// posOf is a case's cycle position, or -1.
func posOf(s *Spec, c Case) int {
	if s.Pos < 0 || s.Pos >= len(c.Args) {
		return -1
	}
	n, err := strconv.Atoi(fmt.Sprint(c.Args[s.Pos]))
	if err != nil {
		return -1
	}
	return n
}

// callArgs is which parameters the function takes (pos is the harness's).
func callArgs(s *Spec) []int {
	var out []int
	for i := range s.Fn.Params {
		if i != s.Pos {
			out = append(out, i)
		}
	}
	return out
}

// lineIn finds the first "name:N" in a message.
func lineIn(msg, name string) int {
	re := regexp.MustCompile(regexp.QuoteMeta(name) + `:(\d+)`)
	if m := re.FindStringSubmatch(msg); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// findTool looks for a program on the PATH and in Homebrew's and the
// usual places (leet serve runs with launchd's short PATH).
func findTool(name string, extra ...string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	for _, d := range append([]string{"/opt/homebrew/bin", "/usr/local/bin"}, extra...) {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, true
		}
	}
	return "", false
}

// xcodeTools reports whether Apple's command line tools are installed: the
// /usr/bin stubs for clang++ and swift would otherwise ask to install them
// in a window on this Mac.
func xcodeTools() bool {
	return exec.Command("/usr/bin/xcode-select", "-p").Run() == nil
}

// voidArg is the parameter a function with no return value changes in
// place (its first), which LeetCode prints as the output.
func voidArg(s *Spec) (int, bool) {
	if s.Out >= 0 && s.Out < len(s.Fn.Params) && s.Out != s.Pos {
		return s.Out, true
	}
	a := callArgs(s)
	if len(a) == 0 {
		return 0, false
	}
	return a[0], true
}
