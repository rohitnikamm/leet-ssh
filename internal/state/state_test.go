package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update("3sum", func(p *Problem) { p.Lang = "cpp" }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update("3sum", func(p *Problem) { p.Input = "[0,0,0]" }); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Get("3sum"); got.Lang != "cpp" || got.Input != "[0,0,0]" {
		t.Errorf("reloaded = %+v", got)
	}
	if got := again.Get("two-sum"); got.Lang != "" {
		t.Errorf("unknown slug = %+v", got)
	}
}

func TestTagsAndOldFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	// state.json as leet wrote it before tags: the problems map on its own.
	if err := os.WriteFile(path, []byte(`{"3sum":{"lang":"cpp"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Get("3sum").Lang != "cpp" || len(s.Tags("all")) != 0 {
		t.Fatalf("old file not read: %+v", s.Get("3sum"))
	}
	if err := s.SetTags("all", []string{"Array", "Hash Table"}); err != nil {
		t.Fatal(err)
	}
	again, _ := Open(path)
	if got := again.Tags("all"); len(got) != 2 || got[1] != "Hash Table" || again.Get("3sum").Lang != "cpp" {
		t.Errorf("tags %v lang %q", got, again.Get("3sum").Lang)
	}
	_ = again.SetTags("all", nil)
	if third, _ := Open(path); len(third.Tags("all")) != 0 {
		t.Error("cleared tags came back")
	}
}
