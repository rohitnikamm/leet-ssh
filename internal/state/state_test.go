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

// Everything in the file survives a reopen: the advent days and the
// date the tree last played, not only languages and tags.
func TestReopenKeepsEverything(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAccepted("2026-12-20", "2026-12-20", "2026-12-21"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTreeShown("2026-12-21"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPresentsOpened(2026); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	days, since := s2.AcceptedDays()
	if since != "2026-12-20" || !days["2026-12-20"] || !days["2026-12-21"] || len(days) != 2 {
		t.Errorf("accepted days after reopen: %v since %q", days, since)
	}
	if got := s2.TreeShownOn(); got != "2026-12-21" {
		t.Errorf("tree shown after reopen: %q", got)
	}
	if got := s2.PresentsOpenedIn(); got != 2026 {
		t.Errorf("presents opened after reopen: %d", got)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temporary file left behind: %v", err)
	}
}

func TestPlaylistPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Playlist() != nil {
		t.Fatal("a new state has a playlist")
	}
	if err := s.SetPlaylist(&Playlist{Name: "Depth-First Search", Source: "all", Chips: []Chip{{Kind: "diff", Value: "Easy"}}, Slugs: []string{"same-tree", "symmetric-tree"}}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p := s2.Playlist()
	if p == nil || p.Name != "Depth-First Search" || len(p.Slugs) != 2 || p.Chips[0].Value != "Easy" || p.Source != "all" {
		t.Errorf("after a restart: %+v", p)
	}
}
