// Package leetcodetest fakes leetcode.com for tests.
package leetcodetest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// CommunityServer answers the community queries from the synthetic
// fixtures in dir (testdata/community), and records the variables it was
// sent. For tests in this and other packages.
type CommunityServer struct {
	*httptest.Server
	mu   sync.Mutex
	Vars []map[string]any
	Fail int // answer the next Fail requests with HTTP 429
}

// NewCommunityServer serves dir.
func NewCommunityServer(dir string) *CommunityServer {
	s := &CommunityServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		s.mu.Lock()
		s.Vars = append(s.Vars, req.Variables)
		fail := s.Fail > 0
		if fail {
			s.Fail--
		}
		s.mu.Unlock()
		if fail {
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		name := ""
		for k, f := range map[string]string{"communitySolutions": "solutions", "communitySolution(": "solution", "discussionTopic": "topic", "discussionComments": "comments", "commentReplies": "replies"} {
			if strings.Contains(req.Query, "query "+k) {
				name = f
			}
		}
		b, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if name == "" || err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	return s
}

// Requests is how many requests the server has had.
func (s *CommunityServer) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Vars)
}
