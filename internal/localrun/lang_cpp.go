package localrun

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// C++ builds with clang++ -std=c++20 and the address and undefined-
// behaviour sanitizers, as LeetCode does, so an out-of-bounds read or an
// overflow is a Runtime Error rather than a wrong answer. #line keeps the
// solution's line numbers.

var (
	cppDefinesList = regexp.MustCompile(`(?m)^\s*(?:struct|class)\s+ListNode\b[^;]*\{`)
	cppDefinesTree = regexp.MustCompile(`(?m)^\s*(?:struct|class)\s+TreeNode\b[^;]*\{`)
	cppSanitizer   = regexp.MustCompile(`(?:ERROR: AddressSanitizer: [\w-]+|runtime error: .*)`)
	// GCC's all-in-one header, which Apple's clang doesn't have: leet
	// includes the standard headers itself.
	cppBits = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*include[ \t]*<bits/stdc\+\+\.h>.*$`)
)

const cppHeaders = `#include <algorithm>
#include <array>
#include <bitset>
#include <cassert>
#include <climits>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <deque>
#include <functional>
#include <iomanip>
#include <iostream>
#include <iterator>
#include <limits>
#include <list>
#include <map>
#include <memory>
#include <numeric>
#include <optional>
#include <queue>
#include <random>
#include <set>
#include <sstream>
#include <stack>
#include <string>
#include <string_view>
#include <tuple>
#include <unordered_map>
#include <unordered_set>
#include <utility>
#include <vector>
using namespace std;
`

func genCpp(s *Spec, cases []Case, code string) (*program, error) {
	if !xcodeTools() {
		return nil, errors.New("offline C++ runs need Apple's command line tools: xcode-select --install")
	}
	cxx, ok := findTool("clang++", "/usr/bin")
	if !ok {
		return nil, errors.New("offline C++ runs need clang++: xcode-select --install")
	}
	var b strings.Builder
	b.WriteString(cppHeaders)
	if !definesType(code, cppDefinesList) {
		b.WriteString("struct ListNode {\n    int val;\n    ListNode *next;\n    ListNode() : val(0), next(nullptr) {}\n    ListNode(int x) : val(x), next(nullptr) {}\n    ListNode(int x, ListNode *next) : val(x), next(next) {}\n};\n")
	}
	if !definesType(code, cppDefinesTree) {
		b.WriteString("struct TreeNode {\n    int val;\n    TreeNode *left;\n    TreeNode *right;\n    TreeNode() : val(0), left(nullptr), right(nullptr) {}\n    TreeNode(int x) : val(x), left(nullptr), right(nullptr) {}\n    TreeNode(int x, TreeNode *left, TreeNode *right) : val(x), left(left), right(right) {}\n};\n")
	}
	b.WriteString("#line 1 \"solution.cpp\"\n")
	b.WriteString(cppBits.ReplaceAllString(code, ""))
	b.WriteString("\n#line 1 \"leet_main.cpp\"\n")
	b.WriteString(cppRuntime)
	b.WriteString("int main() {\n    setvbuf(stdout, nullptr, _IONBF, 0);\n    ios::sync_with_stdio(true);\n")
	for i, c := range cases {
		fmt.Fprintf(&b, "    leet_B(%d);\n    {\n", i)
		if s.Fn != nil {
			var args []string
			for _, k := range callArgs(s) {
				p := s.Fn.Params[k]
				lit, err := cppLit(p.Type, c.Args[k], posOf(s, c))
				if err != nil {
					return nil, err
				}
				fmt.Fprintf(&b, "        %s a%d = %s;\n", cppType(p.Type), k, lit)
				args = append(args, fmt.Sprintf("a%d", k))
			}
			call := fmt.Sprintf("sol.%s(%s)", s.Fn.Name, strings.Join(args, ", "))
			b.WriteString("        Solution sol;\n")
			if k, ok := voidArg(s); s.Fn.Return == "void" && ok {
				fmt.Fprintf(&b, "        %s;\n        leet_R(%d, leet_ser(a%d));\n", call, i, k)
			} else if s.Fn.Return == "void" {
				fmt.Fprintf(&b, "        %s;\n        leet_R(%d, \"null\");\n", call, i)
			} else {
				fmt.Fprintf(&b, "        leet_R(%d, leet_ser(%s));\n", i, call)
			}
		} else {
			args, err := cppArgs(&b, "c", s.Ctor, c.OpArg[0])
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, "        %s* obj = new %s(%s);\n        vector<string> outs{\"null\"};\n", s.Class, s.Class, args)
			for k := 1; k < len(c.Ops); k++ {
				m := s.Methods[c.Ops[k]]
				b.WriteString("        {\n")
				args, err := cppArgs(&b, "m", m.Params, c.OpArg[k])
				if err != nil {
					return nil, err
				}
				call := fmt.Sprintf("obj->%s(%s)", m.Name, args)
				if m.Return == "void" {
					fmt.Fprintf(&b, "        %s;\n        outs.push_back(\"null\");\n", call)
				} else {
					fmt.Fprintf(&b, "        outs.push_back(leet_ser(%s));\n", call)
				}
				b.WriteString("        }\n")
			}
			fmt.Fprintf(&b, "        leet_R(%d, leet_join(outs));\n", i)
		}
		b.WriteString("    }\n")
	}
	b.WriteString("    return 0;\n}\n")
	return &program{
		files: map[string]string{"main.cpp": b.String()},
		build: [][]string{{cxx, "-std=c++20", "-O1", "-g", "-fsanitize=address,undefined", "-fno-sanitize-recover=all",
			"-fno-omit-frame-pointer", "-w", "-o", "run", "main.cpp"}},
		run:     []string{"./run"},
		env:     []string{"ASAN_OPTIONS=detect_leaks=0:abort_on_error=0", "UBSAN_OPTIONS=print_stacktrace=1"},
		srcName: "solution.cpp",
		crash: func(stderr string) (string, int) {
			msg := cppSanitizer.FindString(stderr)
			if msg == "" {
				msg = firstLine(stderr, func(l string) bool { return strings.Contains(l, "error") || strings.Contains(l, "terminate") })
			}
			return strings.TrimPrefix(msg, "ERROR: "), lineIn(stderr, "solution.cpp")
		},
	}, nil
}

func cppArgs(b *strings.Builder, prefix string, ps []Param, vals []any) (string, error) {
	var names []string
	for i, p := range ps {
		lit, err := cppLit(p.Type, vals[i], -1)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(b, "        %s %s%d = %s;\n", cppType(p.Type), prefix, i, lit)
		names = append(names, fmt.Sprintf("%s%d", prefix, i))
	}
	return strings.Join(names, ", "), nil
}

func cppType(t string) string {
	if e, ok := elem(t); ok {
		return "vector<" + cppType(e) + ">"
	}
	switch t {
	case "integer":
		return "int"
	case "long":
		return "long long"
	case "double", "float":
		return "double"
	case "boolean":
		return "bool"
	case "string":
		return "string"
	case "character":
		return "char"
	case "listnode":
		return "ListNode*"
	case "treenode":
		return "TreeNode*"
	}
	return "int"
}

// cppString is s as a C++ string literal.
func cppString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\n':
			b.WriteString(`\n`)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, `\x%02x""`, c) // "" ends the escape
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func cppLit(t string, v any, pos int) (string, error) {
	switch t {
	case "listnode":
		return fmt.Sprintf("leet_list({%s}, %d)", strings.Join(listVals(v), ", "), pos), nil
	case "treenode":
		vals := treeVals(v)
		for i, x := range vals {
			vals[i] = strconv.Quote(x)
		}
		return fmt.Sprintf("leet_tree({%s})", strings.Join(vals, ", ")), nil
	}
	if e, ok := elem(t); ok {
		a, _ := v.([]any)
		parts := make([]string, len(a))
		for i, x := range a {
			s, err := cppLit(e, x, -1)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return cppType(t) + "{" + strings.Join(parts, ", ") + "}", nil
	}
	switch t {
	case "string":
		s, _ := v.(string)
		return cppString(s), nil
	case "character":
		s, _ := v.(string)
		if len(s) != 1 {
			return "", fmt.Errorf("%q isn't one character", s)
		}
		if s == "'" || s == `\` {
			return `'\` + s + `'`, nil
		}
		return "'" + s + "'", nil
	case "boolean":
		return fmt.Sprint(v == true), nil
	case "long":
		return fmt.Sprintf("%vLL", v), nil
	}
	if v == nil {
		return "0", nil
	}
	if n, ok := v.(json.Number); ok {
		return n.String(), nil
	}
	return fmt.Sprint(v), nil
}

const cppRuntime = `static void leet_B(int i) { printf("\x1e" "B%d\n", i); fflush(stdout); }
static void leet_R(int i, const string& s) { cout << flush; printf("\x1e" "R%d\t%s\n", i, s.c_str()); fflush(stdout); }
static ListNode* leet_list(vector<int> vals, int pos) {
    vector<ListNode*> nodes;
    for (int v : vals) nodes.push_back(new ListNode(v));
    for (size_t i = 0; i + 1 < nodes.size(); i++) nodes[i]->next = nodes[i + 1];
    if (pos >= 0 && pos < (int)nodes.size()) nodes.back()->next = nodes[pos];
    return nodes.empty() ? nullptr : nodes[0];
}
static TreeNode* leet_tree(vector<string> vals) {
    if (vals.empty() || vals[0] == "null") return nullptr;
    TreeNode* root = new TreeNode(stoi(vals[0]));
    deque<TreeNode*> q{root};
    size_t i = 1;
    while (!q.empty() && i < vals.size()) {
        TreeNode* n = q.front(); q.pop_front();
        if (i < vals.size() && vals[i] != "null") { n->left = new TreeNode(stoi(vals[i])); q.push_back(n->left); }
        i++;
        if (i < vals.size() && vals[i] != "null") { n->right = new TreeNode(stoi(vals[i])); q.push_back(n->right); }
        i++;
    }
    return root;
}
static string leet_quote(const string& s) {
    string out = "\"";
    for (unsigned char c : s) {
        if (c == '"' || c == '\\') { out += '\\'; out += c; }
        else if (c == '\n') out += "\\n";
        else if (c < 0x20) { char buf[8]; snprintf(buf, sizeof buf, "\\u%04x", c); out += buf; }
        else out += c;
    }
    return out + "\"";
}
static string leet_ser(int x) { return to_string(x); }
static string leet_ser(long x) { return to_string(x); }
static string leet_ser(long long x) { return to_string(x); }
static string leet_ser(unsigned x) { return to_string(x); }
static string leet_ser(double x) { char buf[64]; snprintf(buf, sizeof buf, "%.5f", x); return buf; }
static string leet_ser(bool x) { return x ? "true" : "false"; }
static string leet_ser(char x) { return leet_quote(string(1, x)); }
static string leet_ser(const string& x) { return leet_quote(x); }
static string leet_ser(const char* x) { return leet_quote(x); }
static string leet_ser(ListNode* n) {
    string out = "[";
    unordered_set<ListNode*> seen;
    for (bool first = true; n && !seen.count(n); n = n->next, first = false) { seen.insert(n); if (!first) out += ","; out += to_string(n->val); }
    return out + "]";
}
static string leet_ser(TreeNode* root) {
    vector<string> out;
    deque<TreeNode*> q{root};
    while (!q.empty()) {
        TreeNode* n = q.front(); q.pop_front();
        if (!n) { out.push_back("null"); continue; }
        out.push_back(to_string(n->val));
        q.push_back(n->left); q.push_back(n->right);
    }
    while (!out.empty() && out.back() == "null") out.pop_back();
    string s = "[";
    for (size_t i = 0; i < out.size(); i++) { if (i) s += ","; s += out[i]; }
    return s + "]";
}
template <class T> static string leet_ser(const vector<T>& v);
static string leet_join(const vector<string>& parts) {
    string s = "[";
    for (size_t i = 0; i < parts.size(); i++) { if (i) s += ","; s += parts[i]; }
    return s + "]";
}
template <class T> static string leet_ser(const vector<T>& v) {
    vector<string> parts;
    for (size_t i = 0; i < v.size(); i++) parts.push_back(leet_ser((T)v[i]));
    return leet_join(parts);
}
`
