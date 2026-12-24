package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"github.com/rohitnikamm/leet/internal/ask"
)

// The tutor: a in a problem asks Claude or ChatGPT about it, through their
// CLIs on this Mac. Each problem keeps its conversation in
// ~/.config/leet/ask/<slug>.json.

// AskProvider is a tutor and whether its CLI is installed.
type AskProvider struct {
	ask.Provider
	Installed bool
}

func (s *Service) askRunner() *ask.Runner {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.AskRunner == nil {
		s.AskRunner = ask.NewRunner(s.Paths.Home)
	}
	return s.AskRunner
}

// AskProviders lists the tutors.
func (s *Service) AskProviders() []AskProvider {
	r := s.askRunner()
	var out []AskProvider
	for _, p := range ask.Providers {
		_, ok := r.Path(p)
		out = append(out, AskProvider{p, ok})
	}
	return out
}

// AskSignedIn asks codex whether it is signed in (codex login status);
// known is false for Claude, whose CLI only says when asked a question.
func (s *Service) AskSignedIn(ctx context.Context, provider string) (known, ok bool) {
	p := ask.ByID(provider)
	if p.ID != "chatgpt" {
		return false, false
	}
	bin, found := s.askRunner().Path(p)
	if !found {
		return true, false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "leet-ask-")
	if err != nil {
		return false, false
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, bin, "login", "status")
	cmd.Dir = dir
	err = cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return true, true
	case errors.As(err, &ee):
		return true, false
	}
	return false, false
}

// Ask streams the tutor's answer to question about the problem in c.
func (s *Service) Ask(ctx context.Context, provider string, c ask.Context, history []ask.Turn, question string, emit func(ask.Event)) error {
	return s.askRunner().Stream(ctx, ask.ByID(provider), s.Config().AskModel, ask.System, ask.Prompt(c, history, question), emit)
}

var reSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)

func (s *Service) askPath(slug string) (string, bool) {
	if !reSlug.MatchString(slug) {
		return "", false
	}
	return filepath.Join(s.Paths.ConfigDir, "ask", slug+".json"), true
}

type askFile struct {
	Turns []ask.Turn `json:"turns"`
}

// AskHistory is the problem's conversation so far.
func (s *Service) AskHistory(slug string) []ask.Turn {
	p, ok := s.askPath(slug)
	if !ok {
		return nil
	}
	var f askFile
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	return f.Turns
}

// AskSave keeps the problem's conversation.
func (s *Service) AskSave(slug string, turns []ask.Turn) error {
	p, ok := s.askPath(slug)
	if !ok {
		return errors.New("bad slug")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(askFile{turns})
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// AskClear forgets the problem's conversation.
func (s *Service) AskClear(slug string) error {
	p, ok := s.askPath(slug)
	if !ok {
		return nil
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
