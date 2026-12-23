package app

import (
	"context"
	"os"
	"testing"
)

// The distributions are fetched once per submission, then read from the
// cache; a failed fetch is an error the card can show.
func TestSubmissionStatsCached(t *testing.T) {
	s, calls := newTestService(t)
	// Test cookies (made-up values) in the temp config, hand-pasted.
	cfg := "cookie_source = \"manual\"\nleetcode_session = \"test-session\"\ncsrftoken = \"test-csrf\"\n"
	if err := os.WriteFile(s.Paths.ConfigFile, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := s.SubmissionStats(context.Background(), "1234")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RuntimeDist) == 0 || st.Runtime != "70 ms" {
		t.Fatalf("stats %+v", st)
	}
	n := calls.Load()
	if _, err := s.SubmissionStats(context.Background(), "1234"); err != nil || calls.Load() != n {
		t.Errorf("second fetch went to LeetCode (%d calls, err %v)", calls.Load()-n, err)
	}
	if _, err := s.SubmissionStats(context.Background(), "99"); err == nil {
		t.Error("a failed fetch should be an error")
	}
	if _, err := s.SubmissionStats(context.Background(), "../x"); err == nil {
		t.Error("a bad id should be refused")
	}
}
