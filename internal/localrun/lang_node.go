package localrun

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// JavaScript and TypeScript run with Node (TypeScript needs Node 22.7 or
// newer, which strips the types itself).

var (
	jsDefinesList = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:class|function|var|let|const)\s+ListNode\b`)
	jsDefinesTree = regexp.MustCompile(`(?m)^\s*(?:export\s+)?(?:class|function|var|let|const)\s+TreeNode\b`)
	nodeVersion   = regexp.MustCompile(`^v(\d+)\.(\d+)`)
)

func findNode() (string, int, int, error) {
	node, ok := findTool("node")
	if !ok {
		return "", 0, 0, errors.New("offline JavaScript runs need Node on this Mac: brew install node")
	}
	out, err := exec.Command(node, "--version").Output()
	if err != nil {
		return "", 0, 0, errors.New("node didn't start: " + err.Error())
	}
	m := nodeVersion.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return node, 0, 0, nil
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return node, major, minor, nil
}

func genJS(s *Spec, cases []Case, code string) (*program, error) {
	node, _, _, err := findNode()
	if err != nil {
		return nil, err
	}
	p, err := jsProgram(s, cases, code, node, "solution.js", []string{node, "--stack-size=7000", "solution.js"}, false)
	if err == nil {
		p.build = [][]string{{node, "--check", "solution.js"}}
	}
	return p, err
}

func genTS(s *Spec, cases []Case, code string) (*program, error) {
	node, major, minor, err := findNode()
	if err != nil {
		return nil, errors.New("offline TypeScript runs need Node 22.7 or newer on this Mac: brew install node")
	}
	if major < 22 || major == 22 && minor < 7 {
		return nil, fmt.Errorf("offline TypeScript runs need Node 22.7 or newer; this Mac has %d.%d: brew upgrade node", major, minor)
	}
	p, err := jsProgram(s, cases, code, node, "solution.ts",
		[]string{node, "--experimental-transform-types", "--no-warnings", "--stack-size=7000", "solution.ts"}, true)
	if err == nil {
		p.syntaxAtRun = regexp.MustCompile(`SyntaxError|TypeScript|ERR_INVALID_TYPESCRIPT_SYNTAX|ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX`)
	}
	return p, err
}

func jsProgram(s *Spec, cases []Case, code, node, name string, run []string, ts bool) (*program, error) {
	var b strings.Builder
	b.WriteString(code)
	b.WriteString("\n;\n")
	if !definesType(code, jsDefinesList) {
		if ts {
			b.WriteString("class ListNode { val: any; next: any; constructor(val?: any, next?: any) { this.val = (val===undefined ? 0 : val); this.next = (next===undefined ? null : next) } }\n")
		} else {
			b.WriteString("function ListNode(val, next) { this.val = (val===undefined ? 0 : val); this.next = (next===undefined ? null : next) }\n")
		}
	}
	if !definesType(code, jsDefinesTree) {
		if ts {
			b.WriteString("class TreeNode { val: any; left: any; right: any; constructor(val?: any, left?: any, right?: any) { this.val = (val===undefined ? 0 : val); this.left = (left===undefined ? null : left); this.right = (right===undefined ? null : right) } }\n")
		} else {
			b.WriteString("function TreeNode(val, left, right) { this.val = (val===undefined ? 0 : val); this.left = (left===undefined ? null : left); this.right = (right===undefined ? null : right) }\n")
		}
	}
	b.WriteString(jsRuntime(name))
	for i, c := range cases {
		fmt.Fprintf(&b, "__B(%d);\ntry {\n", i)
		if s.Fn != nil {
			var args []string
			for _, k := range callArgs(s) {
				p := s.Fn.Params[k]
				lit, err := jsLit(p.Type, c.Args[k], posOf(s, c))
				if err != nil {
					return nil, err
				}
				fmt.Fprintf(&b, "  const __a%d = %s;\n", k, lit)
				args = append(args, fmt.Sprintf("__a%d", k))
			}
			call := fmt.Sprintf("%s(%s)", s.Fn.Name, strings.Join(args, ", "))
			if k, ok := voidArg(s); s.Fn.Return == "void" && ok {
				fmt.Fprintf(&b, "  %s;\n  __R(%d, __ser(__a%d, %q));\n", call, i, k, s.Fn.Params[k].Type)
			} else if s.Fn.Return == "void" {
				fmt.Fprintf(&b, "  %s;\n  __R(%d, \"null\");\n", call, i)
			} else {
				fmt.Fprintf(&b, "  const __r = %s;\n  __R(%d, __ser(__r, %q));\n", call, i, s.Fn.Return)
			}
		} else {
			args, err := jsArgs(s.Ctor, c.OpArg[0])
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, "  const __o = new %s(%s);\n  const __outs = [\"null\"];\n", s.Class, args)
			for k := 1; k < len(c.Ops); k++ {
				m := s.Methods[c.Ops[k]]
				args, err := jsArgs(m.Params, c.OpArg[k])
				if err != nil {
					return nil, err
				}
				fmt.Fprintf(&b, "  __outs.push(__ser(__o.%s(%s), %q));\n", m.Name, args, m.Return)
			}
			fmt.Fprintf(&b, "  __R(%d, \"[\" + __outs.join(\",\") + \"]\");\n", i)
		}
		fmt.Fprintf(&b, "} catch (e) { __E(%d, e); }\n", i)
	}
	srcName := name
	return &program{
		files:   map[string]string{name: b.String()},
		run:     run,
		srcName: srcName,
		crash: func(stderr string) (string, int) {
			msg := firstLine(stderr, func(l string) bool { return strings.Contains(l, "Error") })
			return msg, lineIn(stderr, srcName)
		},
	}, nil
}

func jsArgs(ps []Param, vals []any) (string, error) {
	var out []string
	for i, p := range ps {
		lit, err := jsLit(p.Type, vals[i], -1)
		if err != nil {
			return "", err
		}
		out = append(out, lit)
	}
	return strings.Join(out, ", "), nil
}

// jsLit is a value as JavaScript source.
func jsLit(t string, v any, pos int) (string, error) {
	switch t {
	case "listnode":
		return fmt.Sprintf("__list([%s], %d)", strings.Join(listVals(v), ","), pos), nil
	case "treenode":
		return fmt.Sprintf("__tree([%s])", strings.Join(treeVals(v), ",")), nil
	}
	if e, ok := elem(t); ok {
		if v == nil {
			return "null", nil
		}
		a, ok := v.([]any)
		if !ok {
			return "", fmt.Errorf("%v isn't a list", v)
		}
		parts := make([]string, len(a))
		for i, x := range a {
			s, err := jsLit(e, x, -1)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func jsRuntime(name string) string {
	return `const __fs = process.getBuiltinModule ? process.getBuiltinModule("fs") : require("fs");
const __out = (s) => __fs.writeSync(1, s);
const __B = (i) => __out("\x1eB" + i + "\n");
const __R = (i, s) => __out("\x1eR" + i + "\t" + s + "\n");
const __E = (i, e) => {
  const st = (e && e.stack) ? String(e.stack) : String(e);
  const m = /` + regexp.QuoteMeta(name) + `:(\d+)/.exec(st);
  const msg = (e && e.name && e.message !== undefined) ? e.name + ": " + e.message : String(e);
  __out("\x1eE" + i + "\t" + (m ? m[1] : 0) + "\t" + msg.replace(/\n/g, "\x1f") + "\n");
  process.exit(0);
};
function __elem(t) { if (t.endsWith("[]")) return t.slice(0, -2); const m = /^list<(.*)>$/.exec(t); return m ? m[1] : null; }
function __list(a, pos) { const nodes = a.map((v) => new ListNode(v)); for (let i = 0; i + 1 < nodes.length; i++) nodes[i].next = nodes[i + 1]; if (pos >= 0 && pos < nodes.length) nodes[nodes.length - 1].next = nodes[pos]; return nodes.length ? nodes[0] : null; }
function __tree(a) { if (!a.length || a[0] === null) return null; const root = new TreeNode(a[0]); const q = [root]; let i = 1, h = 0; while (h < q.length && i < a.length) { const n = q[h++]; if (i < a.length && a[i] !== null) { n.left = new TreeNode(a[i]); q.push(n.left); } i++; if (i < a.length && a[i] !== null) { n.right = new TreeNode(a[i]); q.push(n.right); } i++; } return root; }
function __ser(x, t) {
  if (t === "void") return "null";
  if (x === null || x === undefined) return (t === "listnode" || t === "treenode") ? "[]" : "null";
  if (t === "listnode") { const out = []; const seen = new Set(); while (x && !seen.has(x)) { seen.add(x); out.push(__ser(x.val, "integer")); x = x.next; } return "[" + out.join(",") + "]"; }
  if (t === "treenode") { const out = []; const q = [x]; let h = 0; while (h < q.length) { const n = q[h++]; if (!n) { out.push("null"); continue; } out.push(__ser(n.val, "integer")); q.push(n.left || null, n.right || null); } while (out.length && out[out.length - 1] === "null") out.pop(); return "[" + out.join(",") + "]"; }
  const e = __elem(t);
  if (e !== null) return "[" + Array.from(x).map((v) => __ser(v, e)).join(",") + "]";
  if (t === "double" || t === "float") return Number(x).toFixed(5);
  if (t === "string" || t === "character") return JSON.stringify(String(x));
  if (t === "boolean") return x ? "true" : "false";
  return String(x);
}
`
}

// firstLine is the first line of s that ok accepts, else the first line.
func firstLine(s string, ok func(string) bool) string {
	lines := strings.Split(s, "\n")
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" && ok(l) {
			return l
		}
	}
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}
