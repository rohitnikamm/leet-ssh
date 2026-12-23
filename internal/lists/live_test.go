//go:build live

package lists

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// TestSlugsResolve asks LeetCode about every slug. Run with: go test -tags live ./internal/lists
func TestSlugsResolve(t *testing.T) {
	seen := map[string]bool{}
	var slugs []string
	for _, l := range All() {
		for _, s := range l.Slugs() {
			if !seen[s] {
				seen[s] = true
				slugs = append(slugs, s)
			}
		}
	}
	c := leetcode.New("", "")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for start := 0; start < len(slugs); start += 50 {
		end := min(start+50, len(slugs))
		var b strings.Builder
		b.WriteString("query {")
		for i, s := range slugs[start:end] {
			fmt.Fprintf(&b, " q%d: question(titleSlug: %q) { titleSlug }", i, s)
		}
		b.WriteString(" }")
		var d map[string]*struct{ TitleSlug string }
		if err := c.GraphQL(ctx, b.String(), nil, &d); err != nil {
			t.Fatal(err)
		}
		for i, s := range slugs[start:end] {
			q := d[fmt.Sprintf("q%d", i)]
			if q == nil || q.TitleSlug != s {
				t.Errorf("slug %q does not resolve on LeetCode", s)
			}
		}
	}
	t.Logf("%d slugs checked", len(slugs))
}
