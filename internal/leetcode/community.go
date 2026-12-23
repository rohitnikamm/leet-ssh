package leetcode

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// The community's solutions and discussion, as the problem page's
// Solutions and Discussion tabs read them.

// Orders for Solutions.
const (
	MostVotes  = "MOST_VOTES"
	MostRecent = "MOST_RECENT"
)

// Orders for Discussion comments.
const (
	CommentsTop    = "most_votes"
	CommentsNewest = "newest_to_oldest"
	CommentsBest   = "best"
)

// Post is one community solution in a list.
type Post struct {
	TopicID  string    `json:"topic_id"`
	Title    string    `json:"title"`
	Summary  string    `json:"summary"`
	Author   string    `json:"author"`
	Votes    int       `json:"votes"`
	Comments int       `json:"comments"`
	Views    int       `json:"views"`
	Created  time.Time `json:"created"`
	Tags     []string  `json:"tags"` // tag slugs: topics and languages (python3, cpp, golang…)
}

// SolutionsPage is a page of community solutions.
type SolutionsPage struct {
	Total int    `json:"total"`
	More  bool   `json:"more"`
	Posts []Post `json:"posts"`
}

const solutionsQuery = `query communitySolutions($questionSlug: String!, $skip: Int!, $first: Int!, $query: String, $orderBy: ArticleOrderByEnum, $languageTags: [String!]) {
  ugcArticleSolutionArticles(questionSlug: $questionSlug, orderBy: $orderBy, userInput: $query, tagSlugs: $languageTags, skip: $skip, first: $first) {
    totalNum
    pageInfo { hasNextPage }
    edges { node {
      title summary topicId hitCount createdAt
      author { userName }
      topic { id topLevelCommentCount }
      reactions { count reactionType }
      tags { slug }
    } }
  }
}`

type ugcNode struct {
	Title     string `json:"title"`
	Summary   string `json:"summary"`
	Content   string `json:"content"`
	TopicID   any    `json:"topicId"`
	HitCount  int    `json:"hitCount"`
	CreatedAt string `json:"createdAt"`
	Author    struct {
		UserName string `json:"userName"`
	} `json:"author"`
	Topic struct {
		TopLevelCommentCount int `json:"topLevelCommentCount"`
	} `json:"topic"`
	Reactions []struct {
		Count int    `json:"count"`
		Type  string `json:"reactionType"`
	} `json:"reactions"`
	Tags []struct {
		Slug string `json:"slug"`
	} `json:"tags"`
}

func (n ugcNode) post() Post {
	p := Post{TopicID: idString(n.TopicID), Title: strings.TrimSpace(n.Title), Summary: unescape(n.Summary), Author: n.Author.UserName,
		Comments: n.Topic.TopLevelCommentCount, Views: n.HitCount}
	for _, r := range n.Reactions {
		if r.Type == "UPVOTE" {
			p.Votes += r.Count
		}
	}
	for _, t := range n.Tags {
		p.Tags = append(p.Tags, t.Slug)
	}
	p.Created, _ = time.Parse(time.RFC3339Nano, n.CreatedAt)
	return p
}

func idString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	}
	return ""
}

// Solutions is a page of the community's solutions to slug: order is
// MostVotes or MostRecent, query searches them, lang (a language slug such
// as python3) keeps those tagged with it.
func (c *Client) Solutions(ctx context.Context, slug, order, query, lang string, skip, first int) (SolutionsPage, error) {
	vars := map[string]any{"questionSlug": slug, "skip": skip, "first": first, "orderBy": order, "query": query}
	if lang != "" {
		vars["languageTags"] = []string{lang}
	}
	var out struct {
		A struct {
			TotalNum int `json:"totalNum"`
			PageInfo struct {
				HasNextPage bool `json:"hasNextPage"`
			} `json:"pageInfo"`
			Edges []struct {
				Node ugcNode `json:"node"`
			} `json:"edges"`
		} `json:"ugcArticleSolutionArticles"`
	}
	if err := c.GraphQL(ctx, solutionsQuery, vars, &out); err != nil {
		return SolutionsPage{}, err
	}
	page := SolutionsPage{Total: out.A.TotalNum, More: out.A.PageInfo.HasNextPage}
	for _, e := range out.A.Edges {
		page.Posts = append(page.Posts, e.Node.post())
	}
	return page, nil
}

const solutionQuery = `query communitySolution($topicId: ID!) {
  ugcArticleSolutionArticle(topicId: $topicId) {
    title content topicId hitCount createdAt
    author { userName }
    topic { id topLevelCommentCount }
    reactions { count reactionType }
    tags { slug }
  }
}`

// Solution is one community solution in full, its content Markdown.
func (c *Client) Solution(ctx context.Context, topicID string) (Post, string, error) {
	var out struct {
		A *ugcNode `json:"ugcArticleSolutionArticle"`
	}
	if err := c.GraphQL(ctx, solutionQuery, map[string]any{"topicId": topicID}, &out); err != nil {
		return Post{}, "", err
	}
	if out.A == nil {
		return Post{}, "", &HTTPError{Status: 404, Body: "no such solution"}
	}
	return out.A.post(), unescape(out.A.Content), nil
}

// unescape turns the literal \n and \t LeetCode leaves in some posts into
// the characters (only when the text has no real line breaks).
func unescape(s string) string {
	if strings.Contains(s, "\n") || !strings.Contains(s, `\n`) {
		return s
	}
	return strings.NewReplacer(`\r\n`, "\n", `\n`, "\n", `\t`, "\t", `\"`, `"`, `\\`, `\`).Replace(s)
}

// Comment is one comment of a discussion, or a reply.
type Comment struct {
	ID      int       `json:"id"`
	Author  string    `json:"author"`
	Votes   int       `json:"votes"`
	Content string    `json:"content"`
	Created time.Time `json:"created"`
	Replies int       `json:"replies"`
}

// Discussion is a page of a problem's discussion.
type Discussion struct {
	TopicID  int       `json:"topic_id"`
	Total    int       `json:"total"` // top-level comments
	Comments []Comment `json:"comments"`
}

type commentNode struct {
	ID          int `json:"id"`
	NumChildren int `json:"numChildren"`
	Post        struct {
		VoteCount    int    `json:"voteCount"`
		Content      string `json:"content"`
		CreationDate int64  `json:"creationDate"`
		Author       *struct {
			Username string `json:"username"`
		} `json:"author"`
	} `json:"post"`
}

func (n commentNode) comment() Comment {
	c := Comment{ID: n.ID, Votes: n.Post.VoteCount, Content: unescape(n.Post.Content), Replies: n.NumChildren}
	if n.Post.Author != nil {
		c.Author = n.Post.Author.Username
	}
	if n.Post.CreationDate > 0 {
		c.Created = time.Unix(n.Post.CreationDate, 0).UTC()
	}
	return c
}

const discussionTopicQuery = `query discussionTopic($questionSlug: String!) {
  questionDiscussionTopic(questionSlug: $questionSlug) { id topLevelCommentCount }
}`

const commentsQuery = `query discussionComments($topicId: Int!, $orderBy: String, $pageNo: Int, $numPerPage: Int) {
  topicComments(topicId: $topicId, orderBy: $orderBy, pageNo: $pageNo, numPerPage: $numPerPage) {
    totalNum
    data { id numChildren post { voteCount content creationDate author { username } } }
  }
}`

// Discussion is page pageNo (from 1) of slug's discussion, per comments a
// page, in order (CommentsTop, CommentsNewest, CommentsBest).
func (c *Client) Discussion(ctx context.Context, slug, order string, pageNo, per int) (Discussion, error) {
	var topic struct {
		T *struct {
			ID                   any `json:"id"`
			TopLevelCommentCount int `json:"topLevelCommentCount"`
		} `json:"questionDiscussionTopic"`
	}
	if err := c.GraphQL(ctx, discussionTopicQuery, map[string]any{"questionSlug": slug}, &topic); err != nil {
		return Discussion{}, err
	}
	if topic.T == nil {
		return Discussion{}, nil
	}
	id, _ := strconv.Atoi(idString(topic.T.ID))
	d := Discussion{TopicID: id, Total: topic.T.TopLevelCommentCount}
	if id == 0 {
		return d, nil
	}
	var out struct {
		C struct {
			TotalNum int           `json:"totalNum"`
			Data     []commentNode `json:"data"`
		} `json:"topicComments"`
	}
	if err := c.GraphQL(ctx, commentsQuery, map[string]any{"topicId": id, "orderBy": order, "pageNo": pageNo, "numPerPage": per}, &out); err != nil {
		return d, err
	}
	d.Total = out.C.TotalNum
	for _, n := range out.C.Data {
		d.Comments = append(d.Comments, n.comment())
	}
	return d, nil
}

const repliesQuery = `query commentReplies($commentId: Int!) {
  commentReplies(commentId: $commentId) {
    id numChildren post { voteCount content creationDate author { username } }
  }
}`

// Replies are a comment's replies, oldest first.
func (c *Client) Replies(ctx context.Context, commentID int) ([]Comment, error) {
	var out struct {
		R []commentNode `json:"commentReplies"`
	}
	if err := c.GraphQL(ctx, repliesQuery, map[string]any{"commentId": commentID}, &out); err != nil {
		return nil, err
	}
	var cs []Comment
	for _, n := range out.R {
		cs = append(cs, n.comment())
	}
	return cs, nil
}
