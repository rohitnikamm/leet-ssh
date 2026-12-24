package ask

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCLI writes an executable script named bin that records its
// arguments, folder and stdin under dir and prints out.
func fakeCLI(t *testing.T, bin, out string, exit int) (*Runner, string) {
	t.Helper()
	dir := t.TempDir()
	rec := filepath.Join(dir, "rec")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\n' \"[$a]\" >> " + rec + ".args; done\n" +
		"pwd > " + rec + ".pwd\nls -A >> " + rec + ".pwd\n" +
		"cat > " + rec + ".stdin\n" +
		"cat <<'EOF'\n" + out + "\nEOF\n" +
		"exit " + string(rune('0'+exit)) + "\n"
	path := filepath.Join(dir, bin)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Look: func(b string) (string, bool) {
		if b == bin {
			return path, true
		}
		return "", false
	}}
	return r, rec
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const claudeStream = `{"type":"system","subtype":"init","model":"claude-opus-5-5","tools":[]}
{"type":"stream_event","event":{"type":"message_start"}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"What happens "}}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"when the array is sorted?"}}}
{"type":"assistant","message":{"content":[{"type":"text","text":"What happens when the array is sorted?"}]}}
{"type":"result","subtype":"success","is_error":false,"result":"What happens when the array is sorted?"}`

func TestClaudeStreams(t *testing.T) {
	r, rec := fakeCLI(t, "claude", claudeStream, 0)
	var text, model string
	err := r.Stream(context.Background(), ByID("claude"), "", System, "the prompt", func(e Event) {
		text += e.Text
		if e.Model != "" {
			model = e.Model
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if text != "What happens when the array is sorted?" || model != "claude-opus-5-5" {
		t.Fatalf("text %q model %q", text, model)
	}
	args := read(t, rec+".args")
	for _, want := range []string{"[-p]", "[--output-format]\n[stream-json]", "[--include-partial-messages]", "[--tools]\n[]\n",
		"[--system-prompt]\n[You are the tutor", "[--strict-mcp-config]", "[--no-session-persistence]", "[--setting-sources]\n[project]"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	if strings.Contains(args, "the prompt") {
		t.Error("the prompt goes on stdin, not the command line")
	}
	if read(t, rec+".stdin") != "the prompt" {
		t.Error("stdin")
	}
	pwd := strings.Split(strings.TrimSpace(read(t, rec+".pwd")), "\n")
	if len(pwd) != 1 || !strings.Contains(pwd[0], "leet-ask-") {
		t.Errorf("it runs in an empty temp folder: %v", pwd)
	}
	if _, err := os.Stat(pwd[0]); !errors.Is(err, os.ErrNotExist) {
		t.Error("the folder is removed after")
	}
}

func TestClaudeSignedOut(t *testing.T) {
	r, _ := fakeCLI(t, "claude", `{"type":"result","subtype":"success","is_error":true,"result":"Invalid API key · Please run /login"}`, 1)
	err := r.Stream(context.Background(), ByID("claude"), "", System, "q", func(Event) {})
	if !errors.Is(err, ErrSignedOut) {
		t.Fatalf("err %v", err)
	}
	r, _ = fakeCLI(t, "claude", `{"type":"result","subtype":"error_during_execution","is_error":true,"result":"Overloaded"}`, 1)
	if err := r.Stream(context.Background(), ByID("claude"), "", System, "q", func(Event) {}); err == nil || errors.Is(err, ErrSignedOut) || !strings.Contains(err.Error(), "Overloaded") {
		t.Fatalf("other errors say what happened: %v", err)
	}
}

func TestCodex(t *testing.T) {
	out := `{"type":"thread.started","thread_id":"x"}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"0","type":"reasoning","text":"thinking"}}
{"type":"item.completed","item":{"id":"1","type":"agent_message","text":"Try two pointers from both ends."}}
{"type":"turn.completed","usage":{}}`
	r, rec := fakeCLI(t, "codex", out, 0)
	var text string
	if err := r.Stream(context.Background(), ByID("chatgpt"), "", System, "q?", func(e Event) { text += e.Text }); err != nil {
		t.Fatal(err)
	}
	if text != "Try two pointers from both ends." {
		t.Fatalf("text %q", text)
	}
	args := read(t, rec+".args")
	for _, want := range []string{"[exec]", "[--json]", "[--sandbox]\n[read-only]", "[--skip-git-repo-check]", "[-]"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	if in := read(t, rec+".stdin"); !strings.HasPrefix(in, "You are the tutor") || !strings.HasSuffix(in, "q?") {
		t.Errorf("codex gets the instructions first: %q", in[:40])
	}
	r, _ = fakeCLI(t, "codex", `{"type":"error","message":"Not logged in. Run codex login"}`, 1)
	if err := r.Stream(context.Background(), ByID("chatgpt"), "", System, "q", func(Event) {}); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("signed out: %v", err)
	}
}

func TestMissing(t *testing.T) {
	r := &Runner{Look: func(string) (string, bool) { return "", false }}
	if err := r.Stream(context.Background(), ByID("chatgpt"), "", System, "q", func(Event) {}); !errors.Is(err, ErrMissing) {
		t.Fatalf("err %v", err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n"), 0o755)
	r = &Runner{Dirs: []string{dir}}
	t.Setenv("PATH", "/nonexistent")
	if p, ok := r.Path(ByID("chatgpt")); !ok || p != filepath.Join(dir, "codex") {
		t.Fatalf("found in the extra folders: %q %v", p, ok)
	}
}

func TestGuard(t *testing.T) {
	cases := []struct {
		name, in string
		hidden   bool
	}{
		{"prose", "Think about what you need to remember as you go.", false},
		{"inline", "Try `seen[target - x]` as the lookup.", false},
		{"two lines", "Like this:\n```python\nl, r = 0, len(nums) - 1\nwhile l < r:\n```\nthen move one.", false},
		{"a block", "Here:\n```python\nclass Solution:\n    def twoSum(self, nums, target):\n        seen = {}\n        return []\n```", true},
		{"streaming", "Here:\n```python\nclass Solution:", true},
		{"bare def", "Write it as:\ndef twoSum(nums, target):\n    seen = {}\n    for i, x in enumerate(nums):\n        pass\nand that's it.", true},
		{"go func", "func twoSum(nums []int, target int) []int {\n\tm := map[int]int{}\n\treturn nil\n}", true},
		{"cpp", "vector<int> twoSum(vector<int>& nums, int target) {\n    return {};\n}", true},
		{"a heading named def", "def is how Python starts a function.", false},
	}
	for _, c := range cases {
		out, hid := Guard(c.in)
		if hid != c.hidden {
			t.Errorf("%s: hidden %v, want %v:\n%s", c.name, hid, c.hidden, out)
		}
		if c.hidden && (strings.Contains(out, "seen = {}") || strings.Contains(out, "return")) {
			t.Errorf("%s: code shows:\n%s", c.name, out)
		}
		if c.hidden && !strings.Contains(out, Hidden) {
			t.Errorf("%s: no note", c.name)
		}
	}
	if out, _ := Guard("Here:\n```python\nclass Solution:\n    pass\n    pass\n```\nand then think."); !strings.HasSuffix(out, "and then think.") {
		t.Errorf("the prose after stays: %q", out)
	}
}

func TestPrompt(t *testing.T) {
	c := Context{Title: "3Sum", Number: "15", Difficulty: "Medium", Tags: []string{"Array", "Two Pointers"}, Statement: "Find triplets.",
		Lang: "Python 3", Code: "class Solution:\n    pass", Verdict: "Wrong Answer on [-1,0,1]", Progress: "attempted", List: "NeetCode 150 › Two Pointers · 3 of 5"}
	p := Prompt(c, []Turn{{"you", "hint?"}, {"tutor", "sort first?"}}, "why wrong?")
	for _, want := range []string{"15. 3Sum (Medium)", "Find triplets.", "class Solution:", "Wrong Answer", "NeetCode 150 › Two Pointers", "Them: hint?", "You (tutor): sort first?", "## Their question\n\nwhy wrong?"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	seen := strings.Join(c.Seen(), " · ")
	if !strings.Contains(seen, "your Python 3 code (2 lines)") || !strings.Contains(seen, "Wrong Answer") {
		t.Errorf("seen %q", seen)
	}
}

// An expired sign-in: claude puts the error in an assistant message as well
// as the result line. It is the signed-out state, and none of it is shown
// as Claude's answer.
func TestClaudeExpiredSignIn(t *testing.T) {
	out := `{"type":"system","subtype":"init","model":"claude-opus-5-5","tools":[]}
{"type":"assistant","message":{"content":[{"type":"text","text":"Failed to authenticate: OAuth session expired and could not be refreshed"}]},"error":"authentication_failed"}
{"type":"result","subtype":"success","is_error":true,"result":"Failed to authenticate: OAuth session expired and could not be refreshed"}`
	r, _ := fakeCLI(t, "claude", out, 1)
	var text string
	err := r.Stream(context.Background(), ByID("claude"), "", System, "q", func(e Event) { text += e.Text })
	if !errors.Is(err, ErrSignedOut) {
		t.Fatalf("err %v", err)
	}
	if text != "" {
		t.Fatalf("the error was shown as an answer: %q", text)
	}
	// Without partial messages, a good answer still shows once.
	out = `{"type":"assistant","message":{"content":[{"type":"text","text":"Think about pairs."}]}}
{"type":"result","subtype":"success","is_error":false,"result":"Think about pairs."}`
	r, _ = fakeCLI(t, "claude", out, 0)
	text = ""
	if err := r.Stream(context.Background(), ByID("claude"), "", System, "q", func(e Event) { text += e.Text }); err != nil || text != "Think about pairs." {
		t.Fatalf("text %q err %v", text, err)
	}
}
