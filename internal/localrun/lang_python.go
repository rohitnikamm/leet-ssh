package localrun

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/rohitnikamm/leet/internal/viz"
)

// Python reads the cases as JSON itself; the solution runs with what
// LeetCode imports for it (typing, collections, heapq, ...) as
// solution.py, so its line numbers are its own.

func genPython(s *Spec, cases []Case, code string) (*program, error) {
	py, err := viz.Python()
	if err != nil {
		return nil, errors.New("offline runs need Python 3 on this Mac: brew install python")
	}
	type pyCase struct {
		Args  []any    `json:"args,omitempty"`
		Ops   []string `json:"ops,omitempty"`
		OpArg [][]any  `json:"opArgs,omitempty"`
		Pos   int      `json:"pos"`
	}
	type pySig struct {
		Name   string   `json:"name"`
		Types  []string `json:"types"`
		Return string   `json:"ret"`
	}
	sig := func(sg Sig) pySig {
		p := pySig{Name: sg.Name, Return: sg.Return}
		for _, x := range sg.Params {
			p.Types = append(p.Types, x.Type)
		}
		return p
	}
	job := struct {
		Fn      *pySig           `json:"fn,omitempty"`
		Call    []int            `json:"call,omitempty"`
		Out     int              `json:"out"`
		Class   string           `json:"class,omitempty"`
		Ctor    []string         `json:"ctor"`
		Methods map[string]pySig `json:"methods,omitempty"`
		Cases   []pyCase         `json:"cases"`
	}{Class: s.Class}
	if s.Fn != nil {
		f := sig(*s.Fn)
		job.Fn, job.Call, job.Out = &f, callArgs(s), -1
		if k, ok := voidArg(s); ok {
			job.Out = k
		}
	} else {
		for _, p := range s.Ctor {
			job.Ctor = append(job.Ctor, p.Type)
		}
		job.Methods = map[string]pySig{}
		for k, m := range s.Methods {
			job.Methods[k] = sig(m)
		}
	}
	for _, c := range cases {
		job.Cases = append(job.Cases, pyCase{Args: c.Args, Ops: c.Ops, OpArg: c.OpArg, Pos: posOf(s, c)})
	}
	raw, err := json.Marshal(job)
	if err != nil {
		return nil, err
	}
	return &program{
		files:   map[string]string{"solution.py": code, "cases.json": string(raw), "main.py": pyMain},
		build:   [][]string{{py, "-I", "-c", "import sys; compile(open('solution.py').read(), 'solution.py', 'exec')"}},
		run:     []string{py, "-I", "main.py"},
		srcName: "solution.py",
		tidy: func(msg string) string {
			// From the solution's own line on: not leet's wrapper.
			if i := strings.Index(msg, `File "solution.py"`); i >= 0 {
				return strings.TrimSpace(msg[i:])
			}
			return msg
		},
		crash: func(stderr string) (string, int) {
			msg := firstLine(lastLines(stderr, 3), func(l string) bool { return strings.Contains(l, "Error") })
			line := 0
			for _, m := range pyLine.FindAllStringSubmatch(stderr, -1) {
				line, _ = strconv.Atoi(m[1])
			}
			return msg, line
		},
	}, nil
}

var pyLine = regexp.MustCompile(`solution\.py", line (\d+)`)

// lastLines is the end of s.
func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(l[max(0, len(l)-n):], "\n")
}

const pyMain = `import json, os, sys, traceback
sys.setrecursionlimit(100000)
here = os.path.dirname(os.path.abspath(__file__))
job = json.load(open(os.path.join(here, "cases.json")))

class ListNode:
    def __init__(self, val=0, next=None):
        self.val = val
        self.next = next

class TreeNode:
    def __init__(self, val=0, left=None, right=None):
        self.val = val
        self.left = left
        self.right = right

ns = {"__name__": "solution", "ListNode": ListNode, "TreeNode": TreeNode}
exec("from typing import *\nimport collections, heapq, math, bisect, itertools, functools, string, re, random, operator\nfrom collections import *\nfrom heapq import *\nfrom math import *\nfrom bisect import *\nfrom itertools import *\nfrom functools import *\n", ns)
src = open(os.path.join(here, "solution.py")).read()
out = sys.stdout
def mark(s):
    out.write(s)
    out.flush()

def elem(t):
    if t.endswith("[]"):
        return t[:-2]
    if t.startswith("list<") and t.endswith(">"):
        return t[5:-1]
    return None

def build_list(vals, pos=-1):
    L = ns.get("ListNode", ListNode)
    nodes = [L(v) for v in vals]
    for a, b in zip(nodes, nodes[1:]):
        a.next = b
    if 0 <= pos < len(nodes):
        nodes[-1].next = nodes[pos]
    return nodes[0] if nodes else None

def build_tree(vals):
    T = ns.get("TreeNode", TreeNode)
    if not vals or vals[0] is None:
        return None
    root = T(vals[0]); q = [root]; i = 1; h = 0
    while h < len(q) and i < len(vals):
        n = q[h]; h += 1
        if i < len(vals) and vals[i] is not None:
            n.left = T(vals[i]); q.append(n.left)
        i += 1
        if i < len(vals) and vals[i] is not None:
            n.right = T(vals[i]); q.append(n.right)
        i += 1
    return root

def build(t, v, pos=-1):
    if t == "listnode":
        return build_list(v or [], pos)
    if t == "treenode":
        return build_tree(v or [])
    e = elem(t)
    if e is not None and v is not None:
        return [build(e, x) for x in v]
    return v

def ser(x, t):
    if t == "void":
        return "null"
    if x is None:
        return "[]" if t in ("listnode", "treenode") else "null"
    if t == "listnode":
        vals, seen = [], set()
        while x is not None and id(x) not in seen:
            seen.add(id(x)); vals.append(ser(x.val, "integer")); x = x.next
        return "[" + ",".join(vals) + "]"
    if t == "treenode":
        vals, q, h = [], [x], 0
        while h < len(q):
            n = q[h]; h += 1
            if n is None:
                vals.append("null"); continue
            vals.append(ser(n.val, "integer")); q.append(n.left); q.append(n.right)
        while vals and vals[-1] == "null":
            vals.pop()
        return "[" + ",".join(vals) + "]"
    e = elem(t)
    if e is not None:
        return "[" + ",".join(ser(v, e) for v in x) + "]"
    if t in ("double", "float"):
        return "%.5f" % float(x)
    if t in ("string", "character"):
        return json.dumps(str(x), ensure_ascii=False)
    if t == "boolean":
        return "true" if x else "false"
    return str(x)

try:
    exec(compile(src, "solution.py", "exec"), ns)
except SyntaxError as e:
    sys.stderr.write('  File "solution.py", line %d\n%s: %s\n' % (e.lineno or 0, type(e).__name__, e.msg))
    sys.exit(3)

def fail(i, e):
    line = 0
    for fr in traceback.extract_tb(e.__traceback__):
        if fr.filename == "solution.py":
            line = fr.lineno
    msg = "%s: %s" % (type(e).__name__, e) if str(e) else type(e).__name__
    mark("\x1eE%d\t%d\t%s\n" % (i, line, msg.replace("\n", "\x1f")))
    sys.exit(0)

for i, c in enumerate(job["cases"]):
    mark("\x1eB%d\n" % i)
    try:
        if job.get("fn"):
            fn = job["fn"]
            if "Solution" in ns:
                f = getattr(ns["Solution"](), fn["name"])
            else:
                f = ns[fn["name"]]
            args = [build(fn["types"][k], c["args"][k], c["pos"]) for k in job["call"]]
            r = f(*args)
            if fn["ret"] == "void" and job["out"] >= 0:
                res = ser(args[job["call"].index(job["out"])], fn["types"][job["out"]])
            elif fn["ret"] == "void":
                res = "null"
            else:
                res = ser(r, fn["ret"])
        else:
            cls = ns[job["class"]]
            ops, opargs = c["ops"], c["opArgs"]
            obj = cls(*[build(t, v) for t, v in zip(job.get("ctor") or [], opargs[0])])
            outs = ["null"]
            for name, a in zip(ops[1:], opargs[1:]):
                m = job["methods"][name]
                r = getattr(obj, name)(*[build(t, v) for t, v in zip(m["types"], a)])
                outs.append(ser(r, m["ret"]))
            res = "[" + ",".join(outs) + "]"
    except Exception as e:
        fail(i, e)
    mark("\x1eR%d\t%s\n" % (i, res))
`
