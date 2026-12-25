package leetcode

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// The user's own LeetCode lists ("Favorite" and the ones they made), as
// leetcode.com's problem lists show them. The requests are leetcode.com's
// own; they are not documented.

// List is one of the user's lists.
type List struct {
	Slug   string
	Name   string
	Public bool
	Count  int // problems in it
}

// ListError is LeetCode refusing a change to a list (ok: false).
type ListError struct{ Msg string }

func (e *ListError) Error() string { return "LeetCode: " + e.Msg }

// IsAlreadyDone reports LeetCode refusing a change because it is already
// made: the problem is already in the list, or already not.
func IsAlreadyDone(err error) bool {
	var le *ListError
	if !errors.As(err, &le) {
		return false
	}
	m := strings.ToLower(le.Msg)
	return strings.Contains(m, "already") || strings.Contains(m, "not in")
}

const myListsQuery = `query myCreatedFavoriteList {
  myCreatedFavoriteList { favorites { slug name isPublicFavorite questionNumber } hasMore totalLength }
}`

// MyLists is the lists the user made, Favorite first as LeetCode orders them,
// and how many more LeetCode left out (it sends one page, with no way to ask
// for the next).
func (c *Client) MyLists(ctx context.Context) ([]List, int, error) {
	if !c.SignedIn() {
		return nil, 0, ErrSignedOut
	}
	var d struct {
		L struct {
			Favorites []struct {
				Slug           string `json:"slug"`
				Name           string `json:"name"`
				Public         bool   `json:"isPublicFavorite"`
				QuestionNumber int    `json:"questionNumber"`
			} `json:"favorites"`
			HasMore bool `json:"hasMore"`
			Total   int  `json:"totalLength"`
		} `json:"myCreatedFavoriteList"`
	}
	if err := c.GraphQL(ctx, myListsQuery, nil, &d); err != nil {
		return nil, 0, err
	}
	out := make([]List, 0, len(d.L.Favorites))
	for _, f := range d.L.Favorites {
		out = append(out, List{Slug: f.Slug, Name: f.Name, Public: f.Public, Count: f.QuestionNumber})
	}
	more := 0
	if d.L.HasMore {
		more = max(d.L.Total-len(out), 0)
	}
	return out, more, nil
}

// ListProblems is every problem in one of the user's lists.
func (c *Client) ListProblems(ctx context.Context, slug string) ([]Problem, error) {
	if !c.SignedIn() {
		return nil, ErrSignedOut
	}
	return c.favoriteProblems(ctx, slug)
}

// AddToList puts a problem in a list.
func (c *Client) AddToList(ctx context.Context, list, slug string) error {
	return c.listChange(ctx, "addQuestionToFavoriteV2", list, slug)
}

// RemoveFromList takes a problem out of a list.
func (c *Client) RemoveFromList(ctx context.Context, list, slug string) error {
	return c.listChange(ctx, "removeQuestionFromFavoriteV2", list, slug)
}

type listResult struct {
	OK    bool    `json:"ok"`
	Error *string `json:"error"`
	Slug  string  `json:"favoriteSlug"`
}

func (r listResult) err() error {
	if r.OK {
		return nil
	}
	msg := "the change was refused"
	if r.Error != nil && *r.Error != "" {
		msg = *r.Error
	}
	return &ListError{Msg: msg}
}

func (c *Client) listChange(ctx context.Context, op, list, slug string) error {
	if !c.SignedIn() {
		return ErrSignedOut
	}
	q := `mutation ` + op + `($favoriteSlug: String!, $questionSlug: String!) {
  ` + op + `(favoriteSlug: $favoriteSlug, questionSlug: $questionSlug) { ok error }
}`
	var d map[string]*listResult
	errs, err := c.graphQLErrs(ctx, q, map[string]any{"favoriteSlug": list, "questionSlug": slug}, &d)
	if err != nil {
		return err
	}
	if d[op] != nil {
		return d[op].err()
	}
	// No answer, with errors. A change already made is answered so
	// ("🐸☕question not in list"); for anything else the list is read,
	// and a problem already where it should be is done too.
	msg := strings.TrimLeftFunc(strings.Join(errs, "; "), func(r rune) bool { return !unicode.IsLetter(r) })
	if e := (&ListError{Msg: msg}); IsAlreadyDone(e) {
		return e
	}
	if ps, err := c.ListProblems(ctx, list); err == nil {
		in := slices.ContainsFunc(ps, func(p Problem) bool { return p.Slug == slug })
		if in == strings.HasPrefix(op, "add") {
			return &ListError{Msg: "already so on LeetCode (" + msg + ")"}
		}
	}
	return fmt.Errorf("LeetCode gave no answer for %s: %s", op, msg) // failing, not refusing: try again
}

// NewList makes an empty private list.
func (c *Client) NewList(ctx context.Context, name string) (List, error) {
	if !c.SignedIn() {
		return List{}, ErrSignedOut
	}
	const q = `mutation createEmptyFavorite($name: String!) {
  createEmptyFavorite(favoriteType: NORMAL, name: $name) { ok error favoriteSlug }
}`
	var d struct {
		R listResult `json:"createEmptyFavorite"`
	}
	if err := c.GraphQL(ctx, q, map[string]any{"name": name}, &d); err != nil {
		return List{}, err
	}
	if err := d.R.err(); err != nil {
		return List{}, err
	}
	if d.R.Slug == "" {
		return List{}, errors.New("LeetCode made the list but didn't say where it is: R to read your lists again")
	}
	return List{Slug: d.R.Slug, Name: name}, nil
}
