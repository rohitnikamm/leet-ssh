package app

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// Page sizes for the community lists.
const (
	SolutionsPerPage = 15
	CommentsPerPage  = 20
)

// How long community answers are kept before asking LeetCode again.
const (
	listsFresh = 3 * time.Hour
	postFresh  = 7 * 24 * time.Hour
	slowFor    = time.Minute // after LeetCode answers 429
)

// community runs get through the cache: a fresh answer is used as is; a
// stale one is the fallback when LeetCode fails; while LeetCode has asked
// for fewer requests (429) nothing is sent.
func community[T any](s *Service, ctx context.Context, key string, fresh time.Duration, force bool, get func(*leetcode.Client) (T, error)) (T, error) {
	var v T
	found, ok, _ := s.Cache.Get(key, fresh, &v)
	if found && ok && !force {
		return v, nil
	}
	s.mu.Lock()
	wait := s.slowUntil.Sub(s.now())
	s.mu.Unlock()
	if wait > 0 {
		if found {
			return v, nil
		}
		return v, fmt.Errorf("LeetCode asked for fewer requests; try again in %ds", int(wait.Seconds())+1)
	}
	got, err := get(s.client())
	if err != nil {
		var he *leetcode.HTTPError
		if errors.As(err, &he) && he.Status == 429 {
			s.mu.Lock()
			s.slowUntil = s.now().Add(slowFor)
			s.mu.Unlock()
			err = fmt.Errorf("LeetCode asked for fewer requests; try again in a minute")
		}
		if found {
			return v, nil
		}
		return v, err
	}
	_ = s.Cache.Put(key, got)
	return got, nil
}

func hashed(parts ...string) string {
	h := sha1.New()
	for _, p := range parts {
		h.Write([]byte(p + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// CommunitySolutions is a page of the community's solutions to slug.
func (s *Service) CommunitySolutions(ctx context.Context, slug, order, query, lang string, skip int, force bool) (leetcode.SolutionsPage, error) {
	key := "community_sols_" + slug + "_" + hashed(order, query, lang, fmt.Sprint(skip))
	return community(s, ctx, key, listsFresh, force, func(c *leetcode.Client) (leetcode.SolutionsPage, error) {
		return c.Solutions(ctx, slug, order, query, lang, skip, SolutionsPerPage)
	})
}

type fullPost struct {
	Post leetcode.Post `json:"post"`
	Body string        `json:"body"`
}

// CommunitySolution is one community solution in full.
func (s *Service) CommunitySolution(ctx context.Context, topicID string) (leetcode.Post, string, error) {
	fp, err := community(s, ctx, "community_post_"+hashed(topicID), postFresh, false, func(c *leetcode.Client) (fullPost, error) {
		p, body, err := c.Solution(ctx, topicID)
		return fullPost{p, body}, err
	})
	return fp.Post, fp.Body, err
}

// Discussion is page pageNo of slug's comments.
func (s *Service) Discussion(ctx context.Context, slug, order string, pageNo int, force bool) (leetcode.Discussion, error) {
	key := "community_disc_" + slug + "_" + hashed(order, fmt.Sprint(pageNo))
	return community(s, ctx, key, listsFresh, force, func(c *leetcode.Client) (leetcode.Discussion, error) {
		return c.Discussion(ctx, slug, order, pageNo, CommentsPerPage)
	})
}

// Replies are a comment's replies.
func (s *Service) Replies(ctx context.Context, commentID int) ([]leetcode.Comment, error) {
	return community(s, ctx, "community_replies_"+fmt.Sprint(commentID), listsFresh, false, func(c *leetcode.Client) ([]leetcode.Comment, error) {
		return c.Replies(ctx, commentID)
	})
}
