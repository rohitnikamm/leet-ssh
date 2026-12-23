package neetcode

import (
	"context"
	"errors"
	"html"
	"regexp"
	"strings"
)

// Article is a NeetCode write-up: its approaches from brute force to the
// best one, each with its idea, steps, code and complexity.
type Article struct {
	Prerequisites string // markdown
	Approaches    []Approach
	Pitfalls      string // markdown, "Common Pitfalls"
}

// Approach is one "## N. Title" section.
type Approach struct {
	Title      string            // "Hash Set"
	Intuition  string            // markdown
	Algorithm  string            // markdown
	Code       map[string]string // fence language → code
	Time       string            // "O(n)"
	Space      string            // "O(n)"
	Complexity string            // the whole complexity section, markdown
}

var (
	reApproach = regexp.MustCompile(`^\d+\.\s*(.+)$`)
	reFence    = regexp.MustCompile("(?s)```([A-Za-z0-9+#]*)[^\n]*\n(.*?)\n```")
	reMath     = regexp.MustCompile(`\$([^$\n]+)\$`)
)

// ParseArticle splits an article into its sections.
func ParseArticle(md string) *Article {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	a := &Article{}
	for _, sec := range splitHeadings(md, "## ") {
		title, body := sec[0], sec[1]
		switch {
		case strings.EqualFold(title, "Prerequisites"):
			a.Prerequisites = Clean(trimRule(body))
		case strings.EqualFold(title, "Common Pitfalls"):
			a.Pitfalls = Clean(trimRule(body))
		case reApproach.MatchString(title):
			a.Approaches = append(a.Approaches, parseApproach(reApproach.FindStringSubmatch(title)[1], body))
		}
	}
	return a
}

func parseApproach(title, body string) Approach {
	ap := Approach{Title: strings.TrimSpace(title), Code: map[string]string{}}
	for _, sec := range splitHeadings(body, "### ") {
		name, text := strings.ToLower(sec[0]), sec[1]
		switch {
		case strings.HasPrefix(name, "intuition"):
			ap.Intuition = Clean(trimRule(text))
		case strings.HasPrefix(name, "algorithm"):
			ap.Algorithm = Clean(trimRule(stripTabs(text)))
		case strings.Contains(name, "complexity"):
			ap.Complexity = Clean(trimRule(text))
			for _, l := range strings.Split(text, "\n") {
				l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- "))
				if v, ok := cutFold(l, "Time complexity:"); ok {
					ap.Time = Math(v)
				} else if v, ok := cutFold(l, "Space complexity:"); ok {
					ap.Space = Math(v)
				}
			}
		}
		for _, m := range reFence.FindAllStringSubmatch(text, -1) {
			lang := strings.ToLower(m[1])
			if _, dup := ap.Code[lang]; !dup && lang != "" {
				ap.Code[lang] = m[2]
			}
		}
	}
	return ap
}

func cutFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return strings.TrimSpace(s[len(prefix):]), true
	}
	return "", false
}

// splitHeadings cuts md at lines starting with prefix ("## "), outside
// code fences: [heading, body] pairs (text before the first is dropped).
func splitHeadings(md, prefix string) [][2]string {
	var out [][2]string
	var cur *[2]string
	var b strings.Builder
	fence := false
	flush := func() {
		if cur != nil {
			cur[1] = b.String()
			out = append(out, *cur)
		}
		b.Reset()
	}
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(l, prefix) {
			flush()
			cur = &[2]string{strings.TrimSpace(strings.TrimPrefix(l, prefix)), ""}
			continue
		}
		b.WriteString(l)
		b.WriteByte('\n')
	}
	flush()
	return out
}

// stripTabs drops the ::tabs blocks of code (kept separately).
func stripTabs(s string) string {
	for {
		i := strings.Index(s, "::tabs-start")
		if i < 0 {
			return s
		}
		j := strings.Index(s[i:], "::tabs-end")
		if j < 0 {
			return s[:i]
		}
		s = s[:i] + s[i+j+len("::tabs-end"):]
	}
}

func trimRule(s string) string {
	s = strings.TrimSpace(stripTabs(s))
	s = strings.TrimSuffix(s, "---")
	return strings.TrimSpace(s)
}

var mathWords = strings.NewReplacer(
	`\log`, "log", `\times`, "×", `\cdot`, "·", `\sqrt`, "√", `\leq`, "≤", `\geq`, "≥",
	`\le`, "≤", `\ge`, "≥", `\neq`, "≠", `\ne`, "≠", `\infty`, "∞", `\min`, "min", `\max`, "max",
	`\{`, "{", `\}`, "}", `\text`, "", `\,`, " ", `\ `, " ")

var reSup = regexp.MustCompile(`\s*\^\s*(?:\{([^}]*)\}|([0-9a-z+]+))`)

var sup = map[rune]rune{'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴', '5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹', 'n': 'ⁿ', 'k': 'ᵏ', 'm': 'ᵐ', '+': '⁺'}

// Math turns the articles' inline TeX into plain text: "$O(n ^ 2)$" is
// "O(n²)".
func Math(s string) string {
	s = reMath.ReplaceAllString(s, "$1")
	s = mathWords.Replace(s)
	s = reSup.ReplaceAllStringFunc(s, func(m string) string {
		g := reSup.FindStringSubmatch(m)
		v := g[1] + g[2]
		out := []rune{}
		for _, r := range v {
			u, ok := sup[r]
			if !ok {
				return "^" + v
			}
			out = append(out, u)
		}
		return string(out)
	})
	return strings.TrimSpace(s)
}

// Clean makes an article's markdown plain enough for a terminal: TeX
// becomes text outside code.
func Clean(md string) string {
	var b strings.Builder
	fence := false
	for i, l := range strings.Split(md, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if fence || !strings.Contains(l, "$") {
			b.WriteString(l)
			continue
		}
		b.WriteString(reMath.ReplaceAllStringFunc(l, Math))
	}
	return b.String()
}

// Hint is one of NeetCode's hints.
type Hint struct {
	Title string // "Recommended Time & Space Complexity", "Hint 1"
	Text  string // markdown (code as `code`)
}

var (
	reHint = regexp.MustCompile(`(?s)<summary>(.*?)</summary>\s*(.*?)</details>`)
	reCode = regexp.MustCompile(`(?s)<code>(.*?)</code>`)
	reTag  = regexp.MustCompile(`(?s)<[^>]+>`)
	reWS   = regexp.MustCompile(`[ \t]*\n[ \t]*|[ \t]{2,}`)
)

// ParseHints reads a hints file.
func ParseHints(md string) []Hint {
	var out []Hint
	for _, m := range reHint.FindAllStringSubmatch(md, -1) {
		text := reCode.ReplaceAllString(m[2], "`$1`")
		text = strings.ReplaceAll(text, "</p>", "\n\n")
		text = html.UnescapeString(reTag.ReplaceAllString(text, ""))
		var paras []string
		for _, p := range strings.Split(text, "\n\n") {
			p = strings.TrimSpace(reWS.ReplaceAllString(p, " "))
			if p != "" {
				paras = append(paras, p)
			}
		}
		title := strings.TrimSpace(html.UnescapeString(reTag.ReplaceAllString(m[1], "")))
		out = append(out, Hint{Title: title, Text: strings.Join(paras, "\n\n")})
	}
	return out
}

// Solution is everything NeetCode has for one problem.
type Solution struct {
	Entry    Entry
	HasEntry bool     // in .problemSiteData.json (video, code files)
	Article  *Article // nil without one
	Code     string   // the repository's solution, in CodeLang
	CodeLang Lang     // the language asked for, else Python
	SHA      string
}

// Has reports whether there is anything to show.
func (s *Solution) Has() bool {
	return s != nil && (s.Article != nil && len(s.Article.Approaches) > 0 || s.Code != "")
}

// Solution gathers slug's article and code (lang, else Python). A
// problem NeetCode doesn't cover gives (nil, nil).
func (s *Source) Solution(ctx context.Context, ix *Index, slug, lang string) (*Solution, error) {
	e, ok := ix.Lookup(slug)
	name := ix.ArticleName(slug)
	if !ok && name == "" {
		return nil, nil
	}
	sol := &Solution{Entry: e, HasEntry: ok, SHA: ix.SHA}
	if name != "" {
		b, err := s.File(ctx, ix, "articles/"+name+".md")
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err == nil {
			sol.Article = ParseArticle(string(b))
		}
	}
	if ok {
		want, known := LangFor(lang)
		py, _ := LangFor("python3")
		for _, l := range []Lang{want, py} {
			if (l == Lang{}) || !e.HasLang(l) || (!known && l == want) {
				continue
			}
			b, err := s.File(ctx, ix, e.CodePath(l))
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			sol.Code, sol.CodeLang = string(b), l
			break
		}
	}
	if !sol.Has() && !ok {
		return nil, nil
	}
	return sol, nil
}

// Hints reads slug's hints (nil when NeetCode has none).
func (s *Source) Hints(ctx context.Context, ix *Index, slug string) ([]Hint, error) {
	name := ix.HintsName(slug)
	if name == "" {
		return nil, nil
	}
	b, err := s.File(ctx, ix, "hints/"+name+".md")
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseHints(string(b)), nil
}
