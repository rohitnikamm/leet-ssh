package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/editor/editortest"
)

// The test binary doubles as a fake editor (see editortest).
func TestMain(m *testing.M) {
	editortest.MaybeRun()
	os.Exit(m.Run())
}

func start(t *testing.T, ctx context.Context, cols, rows int) *Pane {
	t.Helper()
	path := filepath.Join(t.TempDir(), "two-sum.py")
	p, err := Start(ctx, Spec{Argv: []string{os.Args[0]}, Path: path, Env: append(os.Environ(), editortest.Env)}, cols, rows)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// waitFor polls the screen until it shows want.
func waitFor(t *testing.T, p *Pane, want string) []string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var lines []string
	for time.Now().Before(deadline) {
		lines = p.Lines(true)
		if strings.Contains(ansi.Strip(strings.Join(lines, "\n")), want) {
			return lines
		}
		select {
		case <-p.Changed():
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatalf("screen never showed %q:\n%s", want, ansi.Strip(strings.Join(lines, "\n")))
	return nil
}

func TestRenderScreen(t *testing.T) {
	p := start(t, context.Background(), 40, 8)
	lines := waitFor(t, p, "size 40x8")
	if len(lines) != 8 {
		t.Fatalf("%d lines", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 40 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
	if !strings.HasPrefix(ansi.Strip(lines[0]), "RED hello two-sum.py") {
		t.Errorf("first line %q", ansi.Strip(lines[0]))
	}
	if !strings.Contains(lines[0], "31") || !strings.Contains(lines[0], "\x1b[") {
		t.Errorf("colour lost: %q", lines[0])
	}
	if !strings.HasPrefix(lines[2], "\x1b[0m\x1b[7m \x1b[0m") {
		t.Errorf("no cursor at row 3, column 1: %q", lines[2])
	}
	if strings.Contains(strings.Join(p.Lines(false), ""), "\x1b[7m") {
		t.Error("cursor drawn in an unfocused pane")
	}
}

func TestKeysReachTheProgram(t *testing.T) {
	p := start(t, context.Background(), 60, 6)
	waitFor(t, p, "size")
	for _, c := range []struct {
		k    tea.KeyMsg
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ab")}, `got "ab"`},
		{tea.KeyMsg{Type: tea.KeyCtrlA}, `got "\x01"`},
		{tea.KeyMsg{Type: tea.KeyEsc}, `got "\x1b"`},
		{tea.KeyMsg{Type: tea.KeyEnter}, `got "\r"`},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x"), Alt: true}, `got "\x1bx"`},
		{tea.KeyMsg{Type: tea.KeyUp}, `got "\x1b[A"`},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("é")}, `got "é"`},
	} {
		p.Key(c.k)
		waitFor(t, p, c.want)
	}
}

func TestResizeReachesTheProgram(t *testing.T) {
	p := start(t, context.Background(), 40, 8)
	waitFor(t, p, "size 40x8")
	p.Resize(52, 11)
	lines := waitFor(t, p, "size 52x11")
	if len(lines) != 11 || ansi.StringWidth(lines[0]) != 52 {
		t.Errorf("screen is %d×%d", ansi.StringWidth(lines[0]), len(lines))
	}
	if c, r := p.Size(); c != 52 || r != 11 {
		t.Errorf("Size = %d×%d", c, r)
	}
}

func TestSaveAndCloseVim(t *testing.T) {
	p := start(t, context.Background(), 40, 8)
	p.Vim = true
	waitFor(t, p, "size")
	ok, err := p.Save(10 * time.Second)
	if !ok || err != nil {
		t.Fatalf("Save = %v, %v", ok, err)
	}
	if b, _ := os.ReadFile(p.Path); string(b) != "saved\n" {
		t.Errorf("file = %q", b)
	}
	p.Close()
	if exited, _ := p.Exited(); !exited {
		t.Error("still running after Close")
	}
}

func TestSessionEndHangsUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := start(t, ctx, 40, 8) // not vim: it is hung up on
	waitFor(t, p, "size")
	cancel()
	select {
	case <-p.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("the program outlived the session")
	}
}

func TestIsVim(t *testing.T) {
	for bin, want := range map[string]bool{"vim": true, "/opt/homebrew/bin/nvim": true, "vi": true, "nano": false, "hx": false} {
		if IsVim(bin) != want {
			t.Errorf("IsVim(%q) != %v", bin, want)
		}
	}
}
