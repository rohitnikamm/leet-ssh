package localrun

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Go: the solution is solution.go in package main, with the standard
// packages it uses imported for it (LeetCode does that too); main.go
// holds the cases.

var (
	goDefinesList = regexp.MustCompile(`(?m)^\s*type\s+ListNode\s+struct`)
	goDefinesTree = regexp.MustCompile(`(?m)^\s*type\s+TreeNode\s+struct`)
	goHasImport   = regexp.MustCompile(`(?m)^\s*import\b`)
	goUnused      = regexp.MustCompile(`"([a-z/0-9]+)" imported and not used`)
)

// goPackages are the standard packages a solution may use without
// importing them, by the name it uses.
var goPackages = map[string]string{
	"sort": "sort", "strings": "strings", "strconv": "strconv", "math": "math", "bits": "math/bits",
	"rand": "math/rand", "big": "math/big", "heap": "container/heap", "list": "container/list",
	"ring": "container/ring", "fmt": "fmt", "unicode": "unicode", "utf8": "unicode/utf8",
	"bytes": "bytes", "slices": "slices", "maps": "maps", "cmp": "cmp", "regexp": "regexp",
	"errors": "errors", "time": "time",
}

func genGo(s *Spec, cases []Case, code string) (*program, error) {
	gobin, ok := findTool("go", "/usr/local/go/bin")
	if !ok {
		return nil, errors.New("offline Go runs need Go on this Mac: brew install go")
	}
	var sol strings.Builder
	sol.WriteString("package main\n\n")
	if !goHasImport.MatchString(code) {
		var used []string
		for name, path := range goPackages {
			if regexp.MustCompile(`\b` + name + `\.[A-Z]`).MatchString(code) {
				used = append(used, path)
			}
		}
		sort.Strings(used)
		for _, p := range used {
			fmt.Fprintf(&sol, "import %q\n", p)
		}
	}
	sol.WriteString("\n//line solution.go:1\n")
	sol.WriteString(code)
	sol.WriteString("\n")

	var b strings.Builder
	b.WriteString("package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"reflect\"\n\t\"strconv\"\n\t\"strings\"\n)\n\n")
	if !definesType(code, goDefinesList) {
		b.WriteString("type ListNode struct {\n\tVal  int\n\tNext *ListNode\n}\n\n")
	}
	if !definesType(code, goDefinesTree) {
		b.WriteString("type TreeNode struct {\n\tVal   int\n\tLeft  *TreeNode\n\tRight *TreeNode\n}\n\n")
	}
	b.WriteString(goRuntime)
	b.WriteString("func main() {\n")
	for i, c := range cases {
		fmt.Fprintf(&b, "\t__B(%d)\n\t{\n", i)
		if s.Fn != nil {
			var args []string
			for _, k := range callArgs(s) {
				p := s.Fn.Params[k]
				lit, err := goLit(p.Type, c.Args[k], posOf(s, c))
				if err != nil {
					return nil, err
				}
				fmt.Fprintf(&b, "\t\tvar a%d %s = %s\n", k, goType(p.Type), lit)
				args = append(args, fmt.Sprintf("a%d", k))
			}
			call := fmt.Sprintf("%s(%s)", s.Fn.Name, strings.Join(args, ", "))
			if k, ok := voidArg(s); s.Fn.Return == "void" && ok {
				fmt.Fprintf(&b, "\t\t%s\n\t\t__R(%d, __ser(a%d, %q))\n", call, i, k, s.Fn.Params[k].Type)
			} else if s.Fn.Return == "void" {
				fmt.Fprintf(&b, "\t\t%s\n\t\t__R(%d, \"null\")\n", call, i)
			} else {
				fmt.Fprintf(&b, "\t\t__R(%d, __ser(%s, %q))\n", i, call, s.Fn.Return)
			}
		} else {
			args, err := goArgs(&b, "c", s.Ctor, c.OpArg[0])
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, "\t\tobj := Constructor(%s)\n\t\touts := []string{\"null\"}\n", args)
			for k := 1; k < len(c.Ops); k++ {
				m := s.Methods[c.Ops[k]]
				b.WriteString("\t\t{\n")
				args, err := goArgs(&b, "m", m.Params, c.OpArg[k])
				if err != nil {
					return nil, err
				}
				call := fmt.Sprintf("obj.%s(%s)", goExport(m.Name), args)
				if m.Return == "void" {
					fmt.Fprintf(&b, "\t\t%s\n\t\touts = append(outs, \"null\")\n", call)
				} else {
					fmt.Fprintf(&b, "\t\touts = append(outs, __ser(%s, %q))\n", call, m.Return)
				}
				b.WriteString("\t\t}\n")
			}
			fmt.Fprintf(&b, "\t\t_ = obj\n\t\t__R(%d, \"[\"+strings.Join(outs, \",\")+\"]\")\n", i)
		}
		b.WriteString("\t}\n")
	}
	b.WriteString("\tos.Stdout.Sync()\n}\n")

	cache := filepath.Join(os.TempDir(), "leet-go-cache")
	return &program{
		files: map[string]string{
			"go.mod":      "module leetrun\n\ngo 1.21\n",
			"solution.go": sol.String(),
			"main.go":     b.String(),
		},
		build:   [][]string{{gobin, "build", "-o", "run", "."}},
		run:     []string{"./run"},
		env:     []string{"GOCACHE=" + cache, "GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=-mod=mod", "GOWORK=off", "GO111MODULE=on", "CGO_ENABLED=0"},
		srcName: "solution.go",
		crash: func(stderr string) (string, int) {
			msg := firstLine(stderr, func(l string) bool {
				return strings.HasPrefix(l, "panic:") || strings.HasPrefix(l, "fatal error:") || strings.Contains(l, "stack overflow")
			})
			return msg, lineIn(stderr, "solution.go")
		},
		tidy: func(msg string) string {
			var keep []string
			for _, l := range strings.Split(msg, "\n") {
				if !strings.HasPrefix(l, "# ") {
					keep = append(keep, strings.TrimPrefix(l, "./"))
				}
			}
			return strings.Join(keep, "\n")
		},
		retry: func(files map[string]string, msg string) bool {
			// A package name that's also a variable (list, heap): drop it.
			m := goUnused.FindAllStringSubmatch(msg, -1)
			if m == nil {
				return false
			}
			src := files["solution.go"]
			for _, x := range m {
				src = strings.Replace(src, fmt.Sprintf("import %q\n", x[1]), "", 1)
			}
			if src == files["solution.go"] {
				return false
			}
			files["solution.go"] = src
			return true
		},
	}, nil
}

func goExport(name string) string {
	r := []rune(name)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func goArgs(b *strings.Builder, prefix string, ps []Param, vals []any) (string, error) {
	var names []string
	for i, p := range ps {
		lit, err := goLit(p.Type, vals[i], -1)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(b, "\t\tvar %s%d %s = %s\n", prefix, i, goType(p.Type), lit)
		names = append(names, fmt.Sprintf("%s%d", prefix, i))
	}
	return strings.Join(names, ", "), nil
}

func goType(t string) string {
	if e, ok := elem(t); ok {
		return "[]" + goType(e)
	}
	switch t {
	case "integer":
		return "int"
	case "long":
		return "int64"
	case "double", "float":
		return "float64"
	case "boolean":
		return "bool"
	case "string":
		return "string"
	case "character":
		return "byte"
	case "listnode":
		return "*ListNode"
	case "treenode":
		return "*TreeNode"
	}
	return "any"
}

func goLit(t string, v any, pos int) (string, error) {
	switch t {
	case "listnode":
		return fmt.Sprintf("__list([]int{%s}, %d)", strings.Join(listVals(v), ", "), pos), nil
	case "treenode":
		vals := treeVals(v)
		for i, x := range vals {
			vals[i] = strconv.Quote(x)
		}
		return fmt.Sprintf("__tree([]string{%s})", strings.Join(vals, ", ")), nil
	}
	if e, ok := elem(t); ok {
		if v == nil {
			return "nil", nil
		}
		a, ok := v.([]any)
		if !ok {
			return "", fmt.Errorf("%v isn't a list", v)
		}
		parts := make([]string, len(a))
		for i, x := range a {
			s, err := goLit(e, x, -1)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return goType(t) + "{" + strings.Join(parts, ", ") + "}", nil
	}
	switch t {
	case "string":
		s, _ := v.(string)
		return strconv.Quote(s), nil
	case "character":
		s, _ := v.(string)
		if len(s) != 1 {
			return "", fmt.Errorf("%q isn't one character", s)
		}
		return strconv.QuoteRune(rune(s[0])), nil
	case "boolean":
		return fmt.Sprint(v == true), nil
	}
	if v == nil {
		return "0", nil
	}
	return fmt.Sprint(v), nil
}

const goRuntime = `func __B(i int) { fmt.Fprintf(os.Stdout, "\x1eB%d\n", i) }
func __R(i int, s string) { fmt.Fprintf(os.Stdout, "\x1eR%d\t%s\n", i, s) }

func __list(vals []int, pos int) *ListNode {
	var nodes []*ListNode
	for _, v := range vals {
		nodes = append(nodes, &ListNode{Val: v})
	}
	for i := 0; i+1 < len(nodes); i++ {
		nodes[i].Next = nodes[i+1]
	}
	if pos >= 0 && pos < len(nodes) {
		nodes[len(nodes)-1].Next = nodes[pos]
	}
	if len(nodes) == 0 {
		return nil
	}
	return nodes[0]
}

func __tree(vals []string) *TreeNode {
	mk := func(s string) *TreeNode { n, _ := strconv.Atoi(s); return &TreeNode{Val: n} }
	if len(vals) == 0 || vals[0] == "null" {
		return nil
	}
	root := mk(vals[0])
	q := []*TreeNode{root}
	for i, h := 1, 0; h < len(q) && i < len(vals); h++ {
		n := q[h]
		if i < len(vals) && vals[i] != "null" {
			n.Left = mk(vals[i])
			q = append(q, n.Left)
		}
		i++
		if i < len(vals) && vals[i] != "null" {
			n.Right = mk(vals[i])
			q = append(q, n.Right)
		}
		i++
	}
	return root
}

func __elem(t string) (string, bool) {
	if strings.HasSuffix(t, "[]") {
		return t[:len(t)-2], true
	}
	if strings.HasPrefix(t, "list<") && strings.HasSuffix(t, ">") {
		return t[5 : len(t)-1], true
	}
	return "", false
}

func __ser(x any, t string) string {
	switch t {
	case "listnode":
		n, _ := x.(*ListNode)
		var out []string
		seen := map[*ListNode]bool{}
		for ; n != nil && !seen[n]; n = n.Next {
			seen[n] = true
			out = append(out, strconv.Itoa(n.Val))
		}
		return "[" + strings.Join(out, ",") + "]"
	case "treenode":
		root, _ := x.(*TreeNode)
		var out []string
		q := []*TreeNode{root}
		for h := 0; h < len(q); h++ {
			n := q[h]
			if n == nil {
				out = append(out, "null")
				continue
			}
			out = append(out, strconv.Itoa(n.Val))
			q = append(q, n.Left, n.Right)
		}
		for len(out) > 0 && out[len(out)-1] == "null" {
			out = out[:len(out)-1]
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	rv := reflect.ValueOf(x)
	if e, ok := __elem(t); ok {
		if !rv.IsValid() || (rv.Kind() == reflect.Slice && rv.IsNil()) {
			return "[]"
		}
		out := make([]string, rv.Len())
		for i := range out {
			out[i] = __ser(rv.Index(i).Interface(), e)
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	if !rv.IsValid() {
		return "null"
	}
	switch t {
	case "double", "float":
		return strconv.FormatFloat(rv.Convert(reflect.TypeOf(float64(0))).Float(), 'f', 5, 64)
	case "boolean":
		return strconv.FormatBool(rv.Bool())
	case "string":
		return strconv.Quote(rv.String())
	case "character":
		switch rv.Kind() {
		case reflect.String:
			return strconv.Quote(rv.String())
		case reflect.Int32:
			return strconv.Quote(string(rune(rv.Int())))
		}
		return strconv.Quote(string([]byte{byte(rv.Uint())}))
	}
	return fmt.Sprint(x)
}

`
