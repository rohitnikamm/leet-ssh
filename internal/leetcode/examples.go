package leetcode

import (
	"encoding/json"
	"html"
	"math"
	"regexp"
	"sort"
	"strings"
)

var (
	reTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	reOutput = regexp.MustCompile(`^\s*Output\s*(?::\s*(.*)|$)`)
)

// ExampleOutputs is the expected output of each example in a statement,
// in order ("[[-1,-1,2],[-1,0,1]]", "true", "\"bab\"").
func ExampleOutputs(content string) []string {
	text := strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "</p>", "\n", "</pre>", "\n", "</div>", "\n").Replace(content)
	text = html.UnescapeString(reTag.ReplaceAllString(text, ""))
	var out []string
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		m := reOutput.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		v := strings.TrimSpace(m[1])
		if v == "" && strings.TrimSpace(l) == "Output" && i+1 < len(lines) {
			// A design problem's: "Output" alone, its calls' results below.
			v = strings.TrimSpace(lines[i+1])
		}
		out = append(out, v)
	}
	return out
}

// SameOutput compares a result with an expected output, the way a
// reader would: as JSON values (numbers within 1e-5), and failing that
// in any order at the top level, then inside too. order is false when
// it matched only once reordered.
func SameOutput(got, want string) (ok, order bool) {
	got, want = strings.TrimSpace(got), strings.TrimSpace(want)
	if got == want {
		return true, true
	}
	var g, w any
	if json.Unmarshal([]byte(got), &g) != nil || json.Unmarshal([]byte(want), &w) != nil {
		return strings.Join(strings.Fields(got), "") == strings.Join(strings.Fields(want), ""), true
	}
	if sameJSON(g, w) {
		return true, true
	}
	if sameJSON(sorted(g, 1), sorted(w, 1)) || sameJSON(sorted(g, 2), sorted(w, 2)) {
		return true, false
	}
	return false, true
}

func sameJSON(a, b any) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && math.Abs(x-y) <= 1e-5*math.Max(1, math.Abs(y))
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameJSON(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			if !sameJSON(v, y[k]) {
				return false
			}
		}
		return true
	}
	return a == b
}

// sorted orders arrays down to depth levels, by their JSON.
func sorted(v any, depth int) any {
	a, ok := v.([]any)
	if !ok || depth == 0 {
		return v
	}
	out := make([]any, len(a))
	for i := range a {
		out[i] = sorted(a[i], depth-1)
	}
	key := func(x any) string { b, _ := json.Marshal(x); return string(b) }
	sort.SliceStable(out, func(i, j int) bool { return key(out[i]) < key(out[j]) })
	return out
}
