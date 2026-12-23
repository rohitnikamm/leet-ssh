package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

var submissionIDRe = regexp.MustCompile(`^\d+$`)

// SubmissionStats is the runtime and memory distribution behind an
// accepted submission, fetched once and then kept in the cache folder
// (a submission's numbers never change).
func (s *Service) SubmissionStats(ctx context.Context, id string) (*leetcode.SubmissionStats, error) {
	if !submissionIDRe.MatchString(id) {
		return nil, fmt.Errorf("submission id %q", id)
	}
	path := filepath.Join(s.Paths.CacheDir, "submissions", id+".json")
	if b, err := os.ReadFile(path); err == nil {
		var st leetcode.SubmissionStats
		if json.Unmarshal(b, &st) == nil && len(st.RuntimeDist) > 0 {
			return &st, nil
		}
	}
	var st *leetcode.SubmissionStats
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		var err error
		st, err = c.SubmissionStats(ctx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(st.RuntimeDist) > 0 || len(st.MemoryDist) > 0 {
		if b, err := json.Marshal(st); err == nil && os.MkdirAll(filepath.Dir(path), 0o700) == nil {
			tmp := path + ".tmp"
			if os.WriteFile(tmp, b, 0o600) == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
	return st, nil
}
