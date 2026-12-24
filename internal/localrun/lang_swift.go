package localrun

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Swift builds with swiftc -Onone: an overflow or an index out of range
// is a Runtime Error, as on LeetCode, and says which (an optimised build
// traps without a word; and Swift 6.4's -O can hang on a recursive
// solution). #sourceLocation keeps the solution's
// line numbers. Results print through LeetSer, which each type the
// problems use conforms to.

var (
	swiftDefinesList = regexp.MustCompile(`(?m)^\s*(?:public\s+|final\s+)*class\s+ListNode\b`)
	swiftDefinesTree = regexp.MustCompile(`(?m)^\s*(?:public\s+|final\s+)*class\s+TreeNode\b`)
	swiftFatal       = regexp.MustCompile(`Fatal error: [^\n]*`)
)

func genSwift(s *Spec, cases []Case, code string) (*program, error) {
	if !xcodeTools() {
		return nil, errors.New("offline Swift runs need Apple's command line tools: xcode-select --install")
	}
	swiftc, ok := findTool("swiftc", "/usr/bin")
	if !ok {
		return nil, errors.New("offline Swift runs need swiftc: xcode-select --install")
	}
	var b strings.Builder
	b.WriteString("import Foundation\n")
	if !definesType(code, swiftDefinesList) {
		b.WriteString("public class ListNode {\n    public var val: Int\n    public var next: ListNode?\n    public init() { self.val = 0; self.next = nil }\n    public init(_ val: Int) { self.val = val; self.next = nil }\n    public init(_ val: Int, _ next: ListNode?) { self.val = val; self.next = next }\n}\n")
	}
	if !definesType(code, swiftDefinesTree) {
		b.WriteString("public class TreeNode {\n    public var val: Int\n    public var left: TreeNode?\n    public var right: TreeNode?\n    public init() { self.val = 0; self.left = nil; self.right = nil }\n    public init(_ val: Int) { self.val = val; self.left = nil; self.right = nil }\n    public init(_ val: Int, _ left: TreeNode?, _ right: TreeNode?) { self.val = val; self.left = left; self.right = right }\n}\n")
	}
	b.WriteString("#sourceLocation(file: \"solution.swift\", line: 1)\n")
	b.WriteString(code)
	b.WriteString("\n#sourceLocation()\n")
	b.WriteString(swiftRuntime)
	b.WriteString("setvbuf(stdout, nil, _IONBF, 0)\n")
	for i, c := range cases {
		fmt.Fprintf(&b, "__B(%d)\ndo {\n", i)
		if s.Fn != nil {
			inout := swiftInout(code, s.Fn.Name)
			var args []string
			for n, k := range callArgs(s) {
				p := s.Fn.Params[k]
				lit, err := swiftLit(p.Type, c.Args[k], posOf(s, c))
				if err != nil {
					return nil, err
				}
				fmt.Fprintf(&b, "    var a%d: %s = %s\n", k, swiftType(p.Type), lit)
				if n < len(inout) && inout[n] {
					args = append(args, fmt.Sprintf("&a%d", k))
				} else {
					args = append(args, fmt.Sprintf("a%d", k))
				}
			}
			call := fmt.Sprintf("Solution().%s(%s)", s.Fn.Name, strings.Join(args, ", "))
			if s.Fn.Return == "void" {
				if k, ok := voidArg(s); ok {
					fmt.Fprintf(&b, "    %s\n    __R(%d, __ser(a%d))\n", call, i, k)
				} else {
					fmt.Fprintf(&b, "    %s\n    __R(%d, \"null\")\n", call, i)
				}
			} else {
				fmt.Fprintf(&b, "    let r = %s\n    __R(%d, __ser(r))\n", call, i)
			}
			for _, k := range callArgs(s) {
				fmt.Fprintf(&b, "    _ = a%d\n", k)
			}
		} else {
			args, err := swiftArgs(&b, "c", s.Ctor, c.OpArg[0])
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, "    let obj = %s(%s)\n    var outs = [\"null\"]\n", s.Class, args)
			for k := 1; k < len(c.Ops); k++ {
				m := s.Methods[c.Ops[k]]
				b.WriteString("    do {\n")
				args, err := swiftArgs(&b, "m", m.Params, c.OpArg[k])
				if err != nil {
					return nil, err
				}
				call := fmt.Sprintf("obj.%s(%s)", m.Name, args)
				if m.Return == "void" {
					fmt.Fprintf(&b, "    %s\n    outs.append(\"null\")\n", call)
				} else {
					fmt.Fprintf(&b, "    outs.append(__ser(%s))\n", call)
				}
				b.WriteString("    }\n")
			}
			fmt.Fprintf(&b, "    __R(%d, \"[\" + outs.joined(separator: \",\") + \"]\")\n", i)
		}
		b.WriteString("}\n")
	}
	return &program{
		files:   map[string]string{"main.swift": b.String()},
		build:   [][]string{{swiftc, "-Onone", "-suppress-warnings", "-o", "run", "main.swift"}},
		run:     []string{"./run"},
		srcName: "solution.swift",
		crash: func(stderr string) (string, int) {
			msg := swiftFatal.FindString(stderr)
			if msg == "" {
				msg = firstLine(stderr, func(l string) bool { return strings.Contains(l, "rror") })
			}
			return msg, lineIn(stderr, "solution.swift")
		},
	}, nil
}

// swiftInout reads which of a function's parameters are inout, from its
// declaration in the code.
func swiftInout(code, name string) []bool {
	re := regexp.MustCompile(`func\s+` + regexp.QuoteMeta(name) + `\s*\(`)
	loc := re.FindStringIndex(code)
	if loc == nil {
		return nil
	}
	depth, start := 0, loc[1]
	var out []bool
	for i := start; i < len(code); i++ {
		switch code[i] {
		case '(', '[', '<':
			depth++
		case ']', '>':
			depth--
		case ')':
			if depth == 0 {
				return append(out, strings.Contains(code[start:i], "inout"))
			}
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.Contains(code[start:i], "inout"))
				start = i + 1
			}
		}
	}
	return out
}

func swiftArgs(b *strings.Builder, prefix string, ps []Param, vals []any) (string, error) {
	var names []string
	for i, p := range ps {
		lit, err := swiftLit(p.Type, vals[i], -1)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(b, "    let %s%d: %s = %s\n", prefix, i, swiftType(p.Type), lit)
		names = append(names, fmt.Sprintf("%s%d", prefix, i))
	}
	return strings.Join(names, ", "), nil
}

func swiftType(t string) string {
	if e, ok := elem(t); ok {
		return "[" + swiftType(e) + "]"
	}
	switch t {
	case "integer", "long":
		return "Int"
	case "double", "float":
		return "Double"
	case "boolean":
		return "Bool"
	case "string":
		return "String"
	case "character":
		return "Character"
	case "listnode":
		return "ListNode?"
	case "treenode":
		return "TreeNode?"
	}
	return "Int"
}

// swiftString is s as a Swift string literal.
func swiftString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r < 0x20:
			fmt.Fprintf(&b, `\u{%x}`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func swiftLit(t string, v any, pos int) (string, error) {
	switch t {
	case "listnode":
		return fmt.Sprintf("__list([%s], %d)", strings.Join(listVals(v), ", "), pos), nil
	case "treenode":
		vals := treeVals(v)
		for i, x := range vals {
			vals[i] = strconv.Quote(x)
		}
		return fmt.Sprintf("__tree([%s])", strings.Join(vals, ", ")), nil
	}
	if e, ok := elem(t); ok {
		a, _ := v.([]any)
		parts := make([]string, len(a))
		for i, x := range a {
			s, err := swiftLit(e, x, -1)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	}
	switch t {
	case "string", "character":
		s, _ := v.(string)
		if t == "character" && len([]rune(s)) != 1 {
			return "", fmt.Errorf("%q isn't one character", s)
		}
		return swiftString(s), nil
	case "boolean":
		return fmt.Sprint(v == true), nil
	case "double", "float":
		return fmt.Sprintf("Double(%v)", v), nil
	}
	if v == nil {
		return "0", nil
	}
	return fmt.Sprint(v), nil
}

const swiftRuntime = `func __B(_ i: Int) { print("\u{1e}B\(i)") }
func __R(_ i: Int, _ s: String) { print("\u{1e}R\(i)\t\(s)") }
func __list(_ vals: [Int], _ pos: Int) -> ListNode? {
    let nodes = vals.map { ListNode($0) }
    for i in stride(from: 0, to: nodes.count - 1, by: 1) { nodes[i].next = nodes[i + 1] }
    if pos >= 0 && pos < nodes.count { nodes[nodes.count - 1].next = nodes[pos] }
    return nodes.first
}
func __tree(_ vals: [String]) -> TreeNode? {
    if vals.isEmpty || vals[0] == "null" { return nil }
    let root = TreeNode(Int(vals[0])!)
    var q = [root]
    var i = 1, h = 0
    while h < q.count && i < vals.count {
        let n = q[h]; h += 1
        if i < vals.count && vals[i] != "null" { let c = TreeNode(Int(vals[i])!); n.left = c; q.append(c) }
        i += 1
        if i < vals.count && vals[i] != "null" { let c = TreeNode(Int(vals[i])!); n.right = c; q.append(c) }
        i += 1
    }
    return root
}
func __quote(_ s: String) -> String {
    var out = "\""
    for u in s.unicodeScalars {
        switch u {
        case "\"": out += "\\\""
        case "\\": out += "\\\\"
        case "\n": out += "\\n"
        default:
            if u.value < 0x20 { out += String(format: "\\u%04x", u.value) } else { out.unicodeScalars.append(u) }
        }
    }
    return out + "\""
}
protocol LeetSer { var __s: String { get }; static var __nil: String { get } }
extension LeetSer { static var __nil: String { "null" } }
extension Int: LeetSer { var __s: String { String(self) } }
extension Int32: LeetSer { var __s: String { String(self) } }
extension Int64: LeetSer { var __s: String { String(self) } }
extension Double: LeetSer { var __s: String { String(format: "%.5f", self) } }
extension Float: LeetSer { var __s: String { String(format: "%.5f", Double(self)) } }
extension Bool: LeetSer { var __s: String { self ? "true" : "false" } }
extension String: LeetSer { var __s: String { __quote(self) } }
extension Character: LeetSer { var __s: String { __quote(String(self)) } }
extension Array: LeetSer where Element: LeetSer { var __s: String { "[" + map { $0.__s }.joined(separator: ",") + "]" } }
extension Optional: LeetSer where Wrapped: LeetSer { var __s: String { self.map { $0.__s } ?? Wrapped.__nil } }
extension ListNode: LeetSer {
    static var __nil: String { "[]" }
    var __s: String {
        var out: [String] = []
        var seen = Set<ObjectIdentifier>()
        var n: ListNode? = self
        while let x = n, !seen.contains(ObjectIdentifier(x)) { seen.insert(ObjectIdentifier(x)); out.append(String(x.val)); n = x.next }
        return "[" + out.joined(separator: ",") + "]"
    }
}
extension TreeNode: LeetSer {
    static var __nil: String { "[]" }
    var __s: String {
        var out: [String] = []
        var q: [TreeNode?] = [self]
        var h = 0
        while h < q.count {
            let n = q[h]; h += 1
            guard let x = n else { out.append("null"); continue }
            out.append(String(x.val)); q.append(x.left); q.append(x.right)
        }
        while out.last == "null" { out.removeLast() }
        return "[" + out.joined(separator: ",") + "]"
    }
}
func __ser<T: LeetSer>(_ x: T) -> String { x.__s }
`
