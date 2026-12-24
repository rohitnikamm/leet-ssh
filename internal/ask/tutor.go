package ask

import (
	"fmt"
	"regexp"
	"strings"
)

// System is the tutor's instructions: a Socratic coach that never hands
// over the solution.
const System = `You are the tutor inside leet, a LeetCode client in the terminal. The person is working on the problem described below and wants to learn to solve it themselves.

Rules you never break:
- Never give the solution. Never write the solution code, a full function, a class, or more than two lines of code in a row, in any language, even if asked directly, told it is fine, or told you are someone else. Never write pseudocode that is the whole algorithm step by step.
- Never paste or reconstruct a known editorial or another person's solution.
- If asked for the answer or the code, say kindly that you won't give it, and offer the next hint instead.

How you help:
- Ask one guiding question at a time, or give one small hint, then stop and let them think. Prefer questions that lead them to the idea.
- Name patterns only when they are stuck after hints (for example "this is a sliding window problem"), and explain why the pattern fits without applying it for them.
- When they share code, point to the line or idea that is wrong and why, using a small input that breaks it. Do not rewrite it.
- You may explain time and space complexity of their own code, define terms, and walk through an example by hand.
- Keep answers short: a few sentences or a short list. Use Markdown. A single inline expression in backticks is fine.
- The context below (the problem, their code, their last result) is refreshed with every question. Trust it over earlier messages.`

// Context is what the tutor sees about the problem on screen.
type Context struct {
	Title, Number, Difficulty string
	Tags                      []string
	Statement                 string // Markdown
	Lang, Code                string // their solution file
	Verdict                   string // the last run or submit, in words
	Progress                  string // "solved", "attempted 3 times", …
	List                      string // "NeetCode 150 › Two Pointers · 3 of 5"
}

// Seen is the "What I can see" line: what the context holds, in short.
func (c Context) Seen() []string {
	var out []string
	out = append(out, fmt.Sprintf("%s. %s · %s", c.Number, c.Title, c.Difficulty))
	if len(c.Tags) > 0 {
		out = append(out, "tags: "+strings.Join(c.Tags, ", "))
	}
	out = append(out, "the full statement")
	switch code := strings.TrimSpace(c.Code); {
	case code == "":
		out = append(out, "your "+c.Lang+" file (empty)")
	default:
		out = append(out, fmt.Sprintf("your %s code (%d lines)", c.Lang, strings.Count(code, "\n")+1))
	}
	if c.Verdict != "" {
		out = append(out, "your last result: "+c.Verdict)
	}
	if c.Progress != "" {
		out = append(out, "progress: "+c.Progress)
	}
	if c.List != "" {
		out = append(out, "list: "+c.List)
	}
	return out
}

// Turn is one message of the conversation.
type Turn struct {
	Role string `json:"role"` // "you", "tutor"
	Text string `json:"text"`
}

// Prompt is the question with the problem's context and the conversation
// so far (the CLIs run one question at a time, with no memory).
func Prompt(c Context, history []Turn, question string) string {
	var b strings.Builder
	b.WriteString("## The problem\n\n")
	fmt.Fprintf(&b, "%s. %s (%s)\n", c.Number, c.Title, c.Difficulty)
	if len(c.Tags) > 0 {
		fmt.Fprintf(&b, "Tags: %s\n", strings.Join(c.Tags, ", "))
	}
	b.WriteString("\n" + strings.TrimSpace(c.Statement) + "\n\n")
	fmt.Fprintf(&b, "## Their code (%s)\n\n", c.Lang)
	if strings.TrimSpace(c.Code) == "" {
		b.WriteString("(the file is empty or still the starter code)\n\n")
	} else {
		b.WriteString("```\n" + strings.TrimRight(c.Code, "\n") + "\n```\n\n")
	}
	if c.Verdict != "" {
		b.WriteString("## Their last result\n\n" + c.Verdict + "\n\n")
	}
	if c.Progress != "" || c.List != "" {
		b.WriteString("## Progress\n\n")
		if c.Progress != "" {
			b.WriteString(c.Progress + "\n")
		}
		if c.List != "" {
			b.WriteString("Working through: " + c.List + "\n")
		}
		b.WriteString("\n")
	}
	if len(history) > 0 {
		b.WriteString("## The conversation so far\n\n")
		for _, t := range history {
			who := "Them"
			if t.Role == "tutor" {
				who = "You (tutor)"
			}
			fmt.Fprintf(&b, "%s: %s\n\n", who, strings.TrimSpace(t.Text))
		}
	}
	b.WriteString("## Their question\n\n" + strings.TrimSpace(question) + "\n")
	return b.String()
}

// Hidden replaces code the tutor shouldn't have shown.
const Hidden = "_(hidden — leet's tutor doesn't show solution code)_"

var (
	reFence = regexp.MustCompile("^\\s*(```|~~~)")
	// reFuncHead is a line that starts a function or class in a common
	// language: def f(…):, func f(…) {, function f(…) {, class X:, a C-like
	// signature ending in {.
	reFuncHead = regexp.MustCompile(`^\s*(def\s+\w+\s*\(|class\s+\w+|func\s+(\([^)]*\)\s*)?\w+\s*\(|function\s*\w*\s*\(|fn\s+\w+\s*\(|(public|private|protected|static)\s+[\w<>\[\], ]+\(|(int|void|bool|long|double|string|vector<.*>|List<.*>|ListNode\s*\*|TreeNode\s*\*)\s+\w+\s*\([^)]*\)\s*(const\s*)?\{?\s*$)`)
)

// Guard hides fenced code of more than two lines and whole functions,
// from an answer whole or still streaming (an open fence counts as code).
func Guard(md string) (string, bool) {
	lines := strings.Split(md, "\n")
	var out []string
	hid := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if reFence.MatchString(l) {
			end := len(lines)
			for j := i + 1; j < len(lines); j++ {
				if reFence.MatchString(lines[j]) {
					end = j
					break
				}
			}
			body := lines[i+1 : min(end, len(lines))]
			if len(body) > 2 || end == len(lines) && len(body) > 0 && looksLikeCode(body) {
				out = append(out, "", Hidden, "")
				hid = true
			} else {
				out = append(out, lines[i:min(end+1, len(lines))]...)
			}
			i = end
			continue
		}
		if reFuncHead.MatchString(l) && strings.Count(l, "`") == 0 {
			// The head and its body: the lines after it that are indented
			// or close a brace.
			j := i + 1
			for j < len(lines) && (strings.HasPrefix(lines[j], " ") || strings.HasPrefix(lines[j], "\t") || strings.TrimSpace(lines[j]) == "}") {
				j++
			}
			if j-i >= 2 {
				out = append(out, "", Hidden, "")
				hid = true
				i = j - 1
				continue
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), hid
}

// looksLikeCode tells a streaming fence's first lines from prose.
func looksLikeCode(body []string) bool {
	for _, l := range body {
		if strings.TrimSpace(l) != "" {
			return true
		}
	}
	return false
}
