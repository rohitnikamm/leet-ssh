package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/leetcode/leetcodetest"
)

func communityService(t *testing.T) (*Service, *leetcodetest.CommunityServer, *time.Time) {
	t.Helper()
	s, _ := newTestService(t)
	srv := leetcodetest.NewCommunityServer("../leetcode/testdata/community")
	t.Cleanup(srv.Close)
	s.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New("", "")
		c.BaseURL = srv.URL
		return c
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	s.Cache.Now = s.Now
	return s, srv, &now
}

func TestCommunityCached(t *testing.T) {
	s, srv, now := communityService(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		page, err := s.CommunitySolutions(ctx, "two-sum", leetcode.MostVotes, "", "python3", 0, false)
		if err != nil || len(page.Posts) != 2 {
			t.Fatalf("page %+v %v", page, err)
		}
	}
	if srv.Requests() != 1 {
		t.Fatalf("%d requests; the second comes from the cache", srv.Requests())
	}
	// Another order or language is another page.
	s.CommunitySolutions(ctx, "two-sum", leetcode.MostRecent, "", "python3", 0, false)
	if srv.Requests() != 2 {
		t.Fatalf("%d requests", srv.Requests())
	}
	// Stale after a few hours; a failure then falls back on it.
	*now = now.Add(4 * time.Hour)
	srv.Fail = 1
	page, err := s.CommunitySolutions(ctx, "two-sum", leetcode.MostVotes, "", "python3", 0, false)
	if err != nil || len(page.Posts) != 2 {
		t.Fatalf("stale fallback %+v %v", page, err)
	}
	// LeetCode said 429: nothing more is sent for a minute.
	before := srv.Requests()
	_, err = s.Discussion(ctx, "two-sum", leetcode.CommentsTop, 1, false)
	if err == nil || !strings.Contains(err.Error(), "fewer requests") || srv.Requests() != before {
		t.Fatalf("during the backoff: %v (%d requests, was %d)", err, srv.Requests(), before)
	}
	*now = now.Add(2 * time.Minute)
	d, err := s.Discussion(ctx, "two-sum", leetcode.CommentsTop, 1, false)
	if err != nil || len(d.Comments) != 3 {
		t.Fatalf("after it %+v %v", d, err)
	}
	if _, body, err := s.CommunitySolution(ctx, "101"); err != nil || !strings.Contains(body, "seen = {}") {
		t.Fatalf("post %v", err)
	}
	if r, err := s.Replies(ctx, 7001); err != nil || len(r) != 2 {
		t.Fatalf("replies %v %v", r, err)
	}
}
