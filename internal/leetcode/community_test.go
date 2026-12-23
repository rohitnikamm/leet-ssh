package leetcode_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/leetcode/leetcodetest"
)

func communityClient(t *testing.T) (*leetcode.Client, *leetcodetest.CommunityServer) {
	t.Helper()
	srv := leetcodetest.NewCommunityServer("testdata/community")
	t.Cleanup(srv.Close)
	c := leetcode.New("", "")
	c.BaseURL = srv.URL
	return c, srv
}

func TestCommunitySolutions(t *testing.T) {
	c, srv := communityClient(t)
	ctx := context.Background()
	page, err := c.Solutions(ctx, "two-sum", leetcode.MostVotes, "map", "python3", 0, 15)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || page.More || len(page.Posts) != 2 {
		t.Fatalf("page %+v", page)
	}
	p := page.Posts[0]
	if p.TopicID != "101" || p.Title != "Hash map, one pass" || p.Votes != 420 || p.Comments != 12 || p.Author != "ada" ||
		p.Created.Year() != 2024 || strings.Join(p.Tags, ",") != "array,hash-table,python3" {
		t.Errorf("post %+v", p)
	}
	if page.Posts[1].TopicID != "102" {
		t.Errorf("a string topic id: %q", page.Posts[1].TopicID)
	}
	v := srv.Vars[0]
	if v["questionSlug"] != "two-sum" || v["orderBy"] != "MOST_VOTES" || v["query"] != "map" || v["first"] != float64(15) {
		t.Errorf("vars %v", v)
	}
	if tags, _ := v["languageTags"].([]any); len(tags) != 1 || tags[0] != "python3" {
		t.Errorf("language %v", v["languageTags"])
	}
	_, body, err := c.Solution(ctx, "101")
	if err != nil || !strings.Contains(body, "# Code\n```python3") || strings.Contains(body, `\n`) {
		t.Fatalf("body %q %v", body, err)
	}
}

func TestCommunityDiscussion(t *testing.T) {
	c, srv := communityClient(t)
	ctx := context.Background()
	d, err := c.Discussion(ctx, "two-sum", leetcode.CommentsTop, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if d.TopicID != 5001 || d.Total != 3 || len(d.Comments) != 3 {
		t.Fatalf("discussion %+v", d)
	}
	if c0 := d.Comments[0]; c0.ID != 7001 || c0.Votes != 88 || c0.Replies != 2 || c0.Author != "linus" || c0.Created.Unix() != 1710000000 {
		t.Errorf("comment %+v", c0)
	}
	if d.Comments[2].Author != "" {
		t.Error("a deleted author")
	}
	if v := srv.Vars[1]; v["topicId"] != float64(5001) || v["orderBy"] != "most_votes" || v["pageNo"] != float64(1) {
		t.Errorf("vars %v", v)
	}
	r, err := c.Replies(ctx, 7001)
	if err != nil || len(r) != 2 || r[0].Author != "ken" {
		t.Fatalf("replies %+v %v", r, err)
	}
}

func TestCommunityRateLimited(t *testing.T) {
	c, srv := communityClient(t)
	srv.Fail = 1
	_, err := c.Solutions(context.Background(), "two-sum", leetcode.MostVotes, "", "", 0, 15)
	var he *leetcode.HTTPError
	if !errors.As(err, &he) || he.Status != 429 {
		t.Fatalf("err %v", err)
	}
}
