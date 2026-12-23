package state

import (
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
