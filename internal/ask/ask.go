// Package ask runs the problem tutor: a question about the problem on
// screen goes to Claude (the claude CLI) or ChatGPT (the codex CLI) on this
// Mac, signed in the way those tools are, and the answer streams back.
// leet never sees or stores an API key or token; the tools run with no
// tools of their own, in an empty folder.
package ask

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Provider is a tutor leet can ask.
type Provider struct {
	ID      string // "claude", "chatgpt"
	Name    string // "Claude", "ChatGPT"
	Bin     string // the CLI it runs
	Install string // how to get it, when missing
}

// Providers are the tutors, the default first.
var Providers = []Provider{
	{ID: "claude", Name: "Claude", Bin: "claude", Install: "install Claude Code (claude.com/claude-code), then run claude once to sign in"},
	{ID: "chatgpt", Name: "ChatGPT", Bin: "codex", Install: "install with: brew install codex, then codex login"},
}

// ByID is the provider with id (the default for an unknown one).
func ByID(id string) Provider {
	for _, p := range Providers {
		if p.ID == id {
			return p
		}
	}
	return Providers[0]
}

// Runner finds and runs the CLIs; tests point it at fake scripts.
type Runner struct {
	// Dirs are searched after $PATH (leet serve runs under launchd, whose
	// PATH misses ~/.local/bin and Homebrew).
	Dirs []string
	// Look overrides where a CLI is (tests).
	Look func(bin string) (string, bool)
	// Timeout caps one answer (0: 3 minutes).
	Timeout time.Duration
}

// NewRunner looks in the usual places under home.
func NewRunner(home string) *Runner {
	return &Runner{Dirs: []string{filepath.Join(home, ".local/bin"), filepath.Join(home, ".claude/local"),
		"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".npm-global/bin"), filepath.Join(home, ".bun/bin")}}
}

// Path is where p's CLI is, ok false when it isn't installed.
func (r *Runner) Path(p Provider) (string, bool) {
	if r.Look != nil {
		return r.Look(p.Bin)
	}
	if path, err := exec.LookPath(p.Bin); err == nil {
		return path, true
	}
	for _, d := range r.Dirs {
		path := filepath.Join(d, p.Bin)
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return path, true
		}
	}
	return "", false
}

// Event is a piece of an answer.
type Event struct {
	Text  string // more of the answer
	Model string // the model answering, once known
}

// ErrSignedOut means the CLI is installed but not signed in.
var ErrSignedOut = errors.New("not signed in")

// ErrMissing means the CLI isn't installed.
var ErrMissing = errors.New("not installed")

// Stream asks p: system is the tutor's instructions, prompt the question
// with its context. Each piece of the answer goes to emit as it comes.
func (r *Runner) Stream(ctx context.Context, p Provider, model, system, prompt string, emit func(Event)) error {
	bin, ok := r.Path(p)
	if !ok {
		return ErrMissing
	}
	timeout := r.Timeout
	if timeout == 0 {
		timeout = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "leet-ask-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	var args []string
	stdin := prompt
	switch p.ID {
	case "chatgpt":
		args = []string{"exec", "--json", "--sandbox", "read-only", "--skip-git-repo-check", "--color", "never", "-C", dir}
		if model != "" {
			args = append(args, "-m", model)
		}
		args = append(args, "-")
		stdin = system + "\n\n" + prompt // codex exec has no system-prompt flag
	default:
		args = []string{"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
			"--system-prompt", system, "--tools", "", "--strict-mcp-config", "--setting-sources", "project",
			"--disable-slash-commands", "--no-session-persistence"}
		if model != "" {
			args = append(args, "--model", model)
		}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	var stderr bytes.Buffer
	cmd.Stderr = &limited{&stderr, 8 << 10}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var perr error
	if p.ID == "chatgpt" {
		perr = readCodex(out, emit)
	} else {
		perr = readClaude(out, emit)
	}
	_, _ = io.Copy(io.Discard, out)
	werr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case perr != nil:
		return perr
	case werr != nil:
		if signedOut(stderr.String()) {
			return ErrSignedOut
		}
		msg := strings.TrimSpace(lastLine(stderr.String()))
		if msg == "" {
			msg = werr.Error()
		}
		return fmt.Errorf("%s: %s", p.Bin, msg)
	}
	return nil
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

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func signedOut(s string) bool {
	s = strings.ToLower(s)
	for _, w := range []string{"/login", "not logged in", "please log in", "login required", "codex login", "invalid api key", "not authenticated", "unauthorized", "authentication", "failed to authenticate", "oauth", "session expired"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// readClaude reads claude -p's stream-json: the partial text deltas, the
// model from the init line, and the result line (its error, if any).
func readClaude(r io.Reader, emit func(Event)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	streamed, pending := false, ""
	for sc.Scan() {
		var ev struct {
			Type    string `json:"type"`
			Subtype string `json:"subtype"`
			Model   string `json:"model"`
			Event   struct {
				Type  string `json:"type"`
				Delta struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"delta"`
			} `json:"event"`
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
			Result  string `json:"result"`
			IsError bool   `json:"is_error"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "system":
			if ev.Model != "" {
				emit(Event{Model: ev.Model})
			}
		case "stream_event":
			if ev.Event.Type == "content_block_delta" && ev.Event.Delta.Type == "text_delta" && ev.Event.Delta.Text != "" {
				streamed = true
				emit(Event{Text: ev.Event.Delta.Text})
			}
		case "assistant":
			// Without partial messages the whole turn comes here, but it is held
			// until the result line: when the turn failed, claude puts its error
			// text in this message too, and that is not an answer.
			if !streamed {
				for _, c := range ev.Message.Content {
					if c.Type == "text" && c.Text != "" {
						pending += c.Text
					}
				}
			}
		case "result":
			if ev.IsError || ev.Subtype != "" && ev.Subtype != "success" {
				if signedOut(ev.Result) {
					return ErrSignedOut
				}
				msg := strings.TrimSpace(ev.Result)
				if msg == "" {
					msg = ev.Subtype
				}
				return errors.New(msg)
			}
			if !streamed {
				if ev.Result != "" {
					pending = ev.Result
				}
				if pending != "" {
					emit(Event{Text: pending})
				}
			}
			return nil
		}
	}
	if pending != "" { // the stream ended without a result line
		emit(Event{Text: pending})
	}
	return sc.Err()
}

// readCodex reads codex exec --json: agent messages (whole, or as deltas
// where codex sends them) and errors.
func readCodex(r io.Reader, emit func(Event)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	streamed := false
	for sc.Scan() {
		var ev struct {
			Type  string `json:"type"`
			Model string `json:"model"`
			Item  struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			Delta   string `json:"delta"`
			Message string `json:"message"`
			Error   struct {
				Message string `json:"message"`
			} `json:"error"`
			Msg struct { // older codex: {"msg":{"type":"agent_message","message":"…"}}
				Type    string `json:"type"`
				Message string `json:"message"`
				Delta   string `json:"delta"`
				Model   string `json:"model"`
			} `json:"msg"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch {
		case ev.Model != "":
			emit(Event{Model: ev.Model})
		case ev.Msg.Model != "":
			emit(Event{Model: ev.Msg.Model})
		}
		switch {
		case ev.Type == "item.delta" || ev.Type == "agent_message_delta" || ev.Msg.Type == "agent_message_delta":
			d := ev.Delta + ev.Msg.Delta
			if d != "" {
				streamed = true
				emit(Event{Text: d})
			}
		case ev.Type == "item.completed" && ev.Item.Type == "agent_message":
			if !streamed {
				emit(Event{Text: ev.Item.Text})
			}
		case ev.Msg.Type == "agent_message":
			if !streamed {
				emit(Event{Text: ev.Msg.Message})
			}
		case ev.Type == "error" || ev.Type == "turn.failed" || ev.Msg.Type == "error":
			msg := ev.Message + ev.Error.Message + ev.Msg.Message
			if signedOut(msg) {
				return ErrSignedOut
			}
			if msg == "" {
				msg = "codex failed"
			}
			return errors.New(msg)
		}
	}
	return sc.Err()
}
