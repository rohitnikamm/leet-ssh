package app

import (
	"os"
	"strings"
	"testing"

	"github.com/rohitnikamm/leet/internal/config"
)

// The snow toggle writes only the snow line: comments, other keys and the
// cookies stay byte for byte, and a reopened service sees the new value.
func TestSetSnowPersists(t *testing.T) {
	p := config.PathsFor(t.TempDir())
	if _, err := config.Load(p); err != nil { // writes the template
		t.Fatal(err)
	}
	b, err := os.ReadFile(p.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	orig := strings.Replace(string(b), `leetcode_session = ""`, `leetcode_session = "test-session-value"`, 1)
	orig += "\n# my own note\nunknown_key = \"kept\"\n"
	if err := os.WriteFile(p.ConfigFile, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSnow("off"); err != nil {
		t.Fatal(err)
	}
	s2, err := NewService(p)
	if err != nil {
		t.Fatal(err)
	}
	if snow, _, _ := s2.Effects(); snow != "off" {
		t.Errorf("snow after reopen = %q, want off", snow)
	}
	after, _ := os.ReadFile(p.ConfigFile)
	a, o := strings.Split(string(after), "\n"), strings.Split(orig, "\n")
	if len(a) != len(o) {
		t.Fatalf("line count changed: %d -> %d", len(o), len(a))
	}
	changed := 0
	for i := range o {
		if a[i] != o[i] {
			changed++
			if a[i] != `snow = "off"` {
				t.Errorf("line %d changed: %q -> %q", i+1, o[i], a[i])
			}
		}
	}
	if changed != 1 {
		t.Errorf("%d lines changed, want 1", changed)
	}
	if fi, _ := os.Stat(p.ConfigFile); fi.Mode().Perm() != 0o600 {
		t.Errorf("config mode %v", fi.Mode().Perm())
	}
}
