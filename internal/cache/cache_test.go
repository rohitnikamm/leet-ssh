package cache

import (
	"testing"
	"time"
)

func TestPutGetAge(t *testing.T) {
	s := New(t.TempDir())
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	if found, _, _ := s.Get("missing", MaxAge, new(int)); found {
		t.Error("missing key found")
	}
	if err := s.Put("question/3sum", map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	var got map[string]int
	found, fresh, err := s.Get("question/3sum", MaxAge, &got)
	if err != nil || !found || !fresh || got["a"] != 1 {
		t.Fatalf("found=%v fresh=%v err=%v got=%v", found, fresh, err, got)
	}
	now = now.Add(8 * 24 * time.Hour)
	found, fresh, _ = s.Get("question/3sum", MaxAge, &got)
	if !found || fresh {
		t.Errorf("after 8 days: found=%v fresh=%v", found, fresh)
	}
}
