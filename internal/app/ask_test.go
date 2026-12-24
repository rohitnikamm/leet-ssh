package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rohitnikamm/leet/internal/ask"
)

func TestAskService(t *testing.T) {
	s, _ := newTestService(t)
	dir := t.TempDir()
	script := "#!/bin/sh\ncat > /dev/null\necho '{\"type\":\"stream_event\",\"event\":{\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Sort it first?\"}}}'\necho '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"result\":\"Sort it first?\"}'\n"
	os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755)
	os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n[ \"$1 $2\" = \"login status\" ] && exit 1\nexit 0\n"), 0o755)
	s.AskRunner = &ask.Runner{Look: func(b string) (string, bool) {
		p := filepath.Join(dir, b)
		_, err := os.Stat(p)
		return p, err == nil
	}}
	ps := s.AskProviders()
	if len(ps) != 2 || ps[0].ID != "claude" || !ps[0].Installed || !ps[1].Installed {
		t.Fatalf("providers %+v", ps)
	}
	if known, ok := s.AskSignedIn(context.Background(), "chatgpt"); !known || ok {
		t.Fatal("codex says it is signed out")
	}
	if known, _ := s.AskSignedIn(context.Background(), "claude"); known {
		t.Fatal("claude can't say")
	}
	var got string
	err := s.Ask(context.Background(), "claude", ask.Context{Title: "3Sum"}, nil, "hint?", func(e ask.Event) { got += e.Text })
	if err != nil || got != "Sort it first?" {
		t.Fatalf("%q %v", got, err)
	}
	turns := []ask.Turn{{Role: "you", Text: "hint?"}, {Role: "tutor", Text: got}}
	if err := s.AskSave("3sum", turns); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(s.Paths.ConfigDir, "ask", "3sum.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("saved 0600: %v %v", fi, err)
	}
	if h := s.AskHistory("3sum"); len(h) != 2 || h[1].Text != "Sort it first?" {
		t.Fatalf("history %v", h)
	}
	if err := s.AskSave("../etc/passwd", turns); err == nil || !strings.Contains(err.Error(), "slug") {
		t.Fatal("slugs only")
	}
	s.AskClear("3sum")
	if len(s.AskHistory("3sum")) != 0 {
		t.Fatal("cleared")
	}
}
