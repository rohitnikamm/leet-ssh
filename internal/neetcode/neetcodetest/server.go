// Package neetcodetest serves a folder as if it were NeetCode's repository
// on GitHub (the API's commit and tree answers, and raw files), for tests.
package neetcodetest

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Server is a fake GitHub for one repository folder.
type Server struct {
	*httptest.Server
	Dir   string
	SHA   string       // the commit the branch points at
	Hits  atomic.Int64 // requests served
	Fail  atomic.Bool  // answer 503 to everything
	trees map[string][]string
}

// API and Raw are the addresses to give neetcode.Source.
func (s *Server) API() string { return s.URL + "/api" }
func (s *Server) Raw() string { return s.URL + "/raw" }

// New serves dir at commit sha.
func New(dir, sha string) *Server {
	s := &Server{Dir: dir, SHA: sha}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func treeSHA(name string) string {
	h := sha1.Sum([]byte(name))
	return hex.EncodeToString(h[:])
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Hits.Add(1)
	if s.Fail.Load() {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/api/commits/"):
		json.NewEncoder(w).Encode(map[string]string{"sha": s.SHA})
	case strings.HasPrefix(p, "/api/git/trees/"):
		sha := strings.TrimPrefix(p, "/api/git/trees/")
		dir := ""
		if sha != s.SHA {
			found := false
			for _, d := range []string{"articles", "hints"} {
				if treeSHA(d) == sha {
					dir, found = d, true
				}
			}
			if !found {
				http.NotFound(w, r)
				return
			}
		}
		ents, _ := os.ReadDir(filepath.Join(s.Dir, dir))
		var tree []map[string]string
		for _, e := range ents {
			name := strings.TrimSuffix(e.Name(), ".txt")
			tree = append(tree, map[string]string{"path": name, "sha": treeSHA(name)})
		}
		json.NewEncoder(w).Encode(map[string]any{"sha": sha, "tree": tree})
	case strings.HasPrefix(p, "/raw/"+s.SHA+"/"):
		rel := strings.TrimPrefix(p, "/raw/"+s.SHA+"/")
		name := filepath.Join(s.Dir, filepath.FromSlash(rel))
		b, err := os.ReadFile(name)
		if err != nil {
			// Source files are kept as name.txt so the toolchain skips them.
			b, err = os.ReadFile(name + ".txt")
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	default:
		http.NotFound(w, r)
	}
}
