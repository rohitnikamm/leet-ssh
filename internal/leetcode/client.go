// Package leetcode talks to leetcode.com the way the website does: GraphQL
// for problems and progress, and the interpret/submit endpoints for the judge.
// None of this is an official API and LeetCode can change it at any time.
package leetcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// UserAgent is a normal desktop browser's, which LeetCode expects.
const UserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// ErrSignedOut is returned by Run/Submit when no cookies are configured.
var ErrSignedOut = errors.New("Sign in: add your cookies to ~/.config/leet/config.toml")

// ErrRejected means LeetCode refused the request, usually expired cookies.
var ErrRejected = errors.New("LeetCode refused the request: your cookies may have expired; copy them again into ~/.config/leet/config.toml")

// Client is a LeetCode client. The zero value is not usable; use New.
type Client struct {
	BaseURL   string // https://leetcode.com
	HTTP      *http.Client
	Session   string // LEETCODE_SESSION cookie
	CSRF      string // csrftoken cookie
	PollEvery time.Duration
	PollLimit time.Duration
}

// New returns a client for leetcode.com with the given cookies (may be empty).
func New(session, csrf string) *Client {
	return &Client{
		BaseURL:   "https://leetcode.com",
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		Session:   session,
		CSRF:      csrf,
		PollEvery: time.Second,
		PollLimit: 90 * time.Second,
	}
}

// SignedIn reports whether the client has both cookies.
func (c *Client) SignedIn() bool { return c.Session != "" && c.CSRF != "" }

func (c *Client) newRequest(ctx context.Context, method, path, referer string, body any) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Origin", "https://leetcode.com")
	if referer == "" {
		referer = "https://leetcode.com/problemset/"
	}
	req.Header.Set("Referer", referer)
	if c.SignedIn() {
		req.Header.Set("Cookie", "LEETCODE_SESSION="+c.Session+"; csrftoken="+c.CSRF)
		req.Header.Set("x-csrftoken", c.CSRF)
	}
	return req, nil
}

// HTTPError is a non-2xx response.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("LeetCode answered HTTP %d: %s", e.Status, e.Body)
}

func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return ErrRejected
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body := strings.TrimSpace(string(data))
		if len(body) > 200 {
			body = body[:200] + "…"
		}
		return &HTTPError{Status: resp.StatusCode, Body: body}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("LeetCode sent something that is not JSON (%w)", err)
	}
	return nil
}

type gqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

type gqlError struct {
	Message string `json:"message"`
}

type gqlResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []gqlError      `json:"errors"`
}

// GraphQL runs a query and decodes its data field into out.
func (c *Client) GraphQL(ctx context.Context, query string, vars map[string]any, out any) error {
	_, err := c.graphQLErrs(ctx, query, vars, out)
	return err
}

// graphQLErrs is GraphQL, also returning the errors LeetCode sent beside
// data (a field it answered null for).
func (c *Client) graphQLErrs(ctx context.Context, query string, vars map[string]any, out any) ([]string, error) {
	req, err := c.newRequest(ctx, http.MethodPost, "/graphql", "", gqlRequest{Query: query, Variables: vars})
	if err != nil {
		return nil, err
	}
	var resp gqlResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	msgs := make([]string, len(resp.Errors))
	for i, e := range resp.Errors {
		msgs[i] = e.Message
	}
	return msgs, decodeGraphQL(resp, out)
}

func decodeGraphQL(resp gqlResponse, out any) error {
	if len(resp.Errors) > 0 && (len(resp.Data) == 0 || string(resp.Data) == "null") {
		msgs := make([]string, len(resp.Errors))
		for i, e := range resp.Errors {
			msgs[i] = e.Message
		}
		return fmt.Errorf("LeetCode GraphQL: %s", strings.Join(msgs, "; "))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(resp.Data, out)
}
