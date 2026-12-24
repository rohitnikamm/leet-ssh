package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// listSite is LeetCode's side of the user's lists.
type listSite struct {
	mu     sync.Mutex
	order  []string            // list slugs, Favorite first
	names  map[string]string   // slug -> name
	slugs  map[string][]string // slug -> problems
	sent   []string            // "add fav two-sum", "remove fav 3sum", "new Graphs"
	refuse string              // ok:false with this message
	failN  int                 // this many more changes answer HTTP 500
	down   atomic.Bool
}

func newStarService(t *testing.T) (*Service, *listSite) {
	t.Helper()
	site := &listSite{order: []string{"fav"}, names: map[string]string{"fav": "Favorite"}, slugs: map[string][]string{"fav": {"two-sum"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		site.mu.Lock()
		defer site.mu.Unlock()
		v := func(k string) string { return fmt.Sprint(req.Variables[k]) }
		change := func(op string) {
			if site.failN > 0 {
				site.failN--
				http.Error(w, "busy", 500)
				return
			}
			if site.refuse != "" {
				fmt.Fprintf(w, `{"data":{"%s":{"ok":false,"error":%q}}}`, op, site.refuse)
				return
			}
			l, s := v("favoriteSlug"), v("questionSlug")
			if strings.HasPrefix(op, "add") {
				site.sent = append(site.sent, "add "+l+" "+s)
				site.slugs[l] = append(site.slugs[l], s)
			} else {
				site.sent = append(site.sent, "remove "+l+" "+s)
				site.slugs[l] = slices.DeleteFunc(site.slugs[l], func(x string) bool { return x == s })
			}
			fmt.Fprintf(w, `{"data":{"%s":{"ok":true,"error":null}}}`, op)
		}
		switch {
		case strings.Contains(req.Query, "myCreatedFavoriteList"):
			var fs []string
			for _, sl := range site.order {
				fs = append(fs, fmt.Sprintf(`{"slug":%q,"name":%q,"isPublicFavorite":false,"questionNumber":%d}`, sl, site.names[sl], len(site.slugs[sl])))
			}
			fmt.Fprintf(w, `{"data":{"myCreatedFavoriteList":{"favorites":[%s],"hasMore":false,"totalLength":%d}}}`, strings.Join(fs, ","), len(fs))
		case strings.Contains(req.Query, "favoriteQuestionList"):
			var qs []string
			for _, s := range site.slugs[v("favoriteSlug")] {
				qs = append(qs, fmt.Sprintf(`{"difficulty":"EASY","questionFrontendId":"1","title":%q,"titleSlug":%q,"topicTags":[],"acRate":50}`, s, s))
			}
			fmt.Fprintf(w, `{"data":{"favoriteQuestionList":{"questions":[%s],"totalLength":%d,"hasMore":false}}}`, strings.Join(qs, ","), len(qs))
		case strings.Contains(req.Query, "addQuestionToFavoriteV2"):
			change("addQuestionToFavoriteV2")
		case strings.Contains(req.Query, "removeQuestionFromFavoriteV2"):
			change("removeQuestionFromFavoriteV2")
		case strings.Contains(req.Query, "createEmptyFavorite"):
			sl := fmt.Sprintf("new%d", len(site.order))
			site.order = append(site.order, sl)
			site.names[sl] = v("name")
			site.sent = append(site.sent, "new "+v("name"))
			fmt.Fprintf(w, `{"data":{"createEmptyFavorite":{"ok":true,"error":null,"favoriteSlug":%q}}}`, sl)
		default:
			http.Error(w, "unexpected query", 500)
		}
	}))
	t.Cleanup(srv.Close)
	p := config.PathsFor(t.TempDir())
	_ = os.MkdirAll(p.ConfigDir, 0o700)
	cfg := "cookie_source = \"manual\"\nleetcode_session = \"s\"\ncsrftoken = \"c\"\n"
	if err := os.WriteFile(p.ConfigFile, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(p)
	if err != nil {
		t.Fatal(err)
	}
	s.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		c.BaseURL = srv.URL
		if site.down.Load() {
			c.BaseURL = "http://127.0.0.1:1"
		}
		return c
	}
	return s, site
}

func (l *listSite) changes() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.sent)
}

func starsIn(ls []StarList, list string) []string {
	for _, l := range ls {
		if l.Slug == list {
			return l.Slugs
		}
	}
	return nil
}

func TestRefreshStarsReadsLists(t *testing.T) {
	s, site := newStarService(t)
	site.order = append(site.order, "graphs")
	site.names["graphs"] = "Graphs to redo"
	site.slugs["graphs"] = []string{"number-of-islands", "clone-graph"}
	ls, err := s.RefreshStars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 2 || ls[0].Name != "Favorite" || ls[1].Name != "Graphs to redo" {
		t.Fatalf("lists = %+v", ls)
	}
	if got := starsIn(ls, "graphs"); !slices.Equal(got, []string{"number-of-islands", "clone-graph"}) {
		t.Errorf("graphs = %v", got)
	}
	// Kept: a new Service on the same files sees them without LeetCode.
	s2, err := NewService(s.Paths)
	if err != nil {
		t.Fatal(err)
	}
	if got := starsIn(s2.StarLists(), "fav"); !slices.Equal(got, []string{"two-sum"}) {
		t.Errorf("kept fav = %v", got)
	}
}

func TestSetStarShowsAtOnceAndSends(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	if _, err := s.RefreshStars(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStar("fav", "3sum", true); err != nil {
		t.Fatal(err)
	}
	if got := starsIn(s.StarLists(), "fav"); !slices.Equal(got, []string{"two-sum", "3sum"}) {
		t.Errorf("after star = %v", got)
	}
	if s.PendingStars() != 1 {
		t.Errorf("pending = %d", s.PendingStars())
	}
	if err := s.SetStar("fav", "two-sum", false); err != nil {
		t.Fatal(err)
	}
	n, err := s.ReplayStars(ctx)
	if err != nil || n != 2 {
		t.Fatalf("replay = %d, %v", n, err)
	}
	if got := site.changes(); !slices.Equal(got, []string{"add fav 3sum", "remove fav two-sum"}) {
		t.Errorf("sent = %v", got)
	}
	if s.PendingStars() != 0 || !slices.Equal(starsIn(s.StarLists(), "fav"), []string{"3sum"}) {
		t.Errorf("after replay: pending %d, fav %v", s.PendingStars(), starsIn(s.StarLists(), "fav"))
	}
}

func TestStarThenUnstarSendsNothing(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	if _, err := s.RefreshStars(ctx); err != nil {
		t.Fatal(err)
	}
	_ = s.SetStar("fav", "3sum", true)
	_ = s.SetStar("fav", "3sum", false)
	_ = s.SetStar("fav", "two-sum", true) // already starred: nothing to do
	if s.PendingStars() != 0 {
		t.Errorf("pending = %d", s.PendingStars())
	}
	if n, _ := s.ReplayStars(ctx); n != 0 || len(site.changes()) != 0 {
		t.Errorf("sent %d: %v", n, site.changes())
	}
}

func TestStarsOfflineWait(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	if _, err := s.RefreshStars(ctx); err != nil {
		t.Fatal(err)
	}
	site.down.Store(true)
	_ = s.SetStar("fav", "3sum", true)
	if _, err := s.ReplayStars(ctx); !IsOffline(err) {
		t.Fatalf("offline replay: %v", err)
	}
	// Refresh while offline keeps the lists and the star.
	ls, err := s.RefreshStars(ctx)
	if !IsOffline(err) || !slices.Contains(starsIn(ls, "fav"), "3sum") || s.PendingStars() != 1 {
		t.Fatalf("offline refresh: %v %v pending %d", ls, err, s.PendingStars())
	}
	site.down.Store(false)
	// Back online: the queue watcher sends it.
	s.tryQueue(ctx)
	if got := site.changes(); !slices.Equal(got, []string{"add fav 3sum"}) || s.PendingStars() != 0 {
		t.Errorf("sent %v, pending %d", got, s.PendingStars())
	}
}

func TestRefreshSendsPendingFirst(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	_ = s.SetStar("fav", "lru-cache", true) // before the lists were ever read
	ls, err := s.RefreshStars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(site.changes(), []string{"add fav lru-cache"}) || !slices.Contains(starsIn(ls, "fav"), "lru-cache") {
		t.Errorf("sent %v, fav %v", site.changes(), starsIn(ls, "fav"))
	}
}

func TestStarRefusals(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	if _, err := s.RefreshStars(ctx); err != nil {
		t.Fatal(err)
	}
	// Already in the list: done.
	site.refuse = "Question already in the favorite list"
	_ = s.SetStar("fav", "3sum", true)
	if n, err := s.ReplayStars(ctx); err != nil || n != 1 || s.PendingStars() != 0 {
		t.Fatalf("already: n=%d err=%v pending=%d", n, err, s.PendingStars())
	}
	if !slices.Contains(starsIn(s.StarLists(), "fav"), "3sum") {
		t.Error("an already-made change still shows")
	}
	// The list is gone: dropped, the next one still goes.
	site.refuse = "Favorite does not exist"
	_ = s.SetStar("fav", "lru-cache", true)
	if _, err := s.ReplayStars(ctx); err != nil || s.PendingStars() != 0 {
		t.Fatalf("refused: err=%v pending=%d", err, s.PendingStars())
	}
	if slices.Contains(starsIn(s.StarLists(), "fav"), "lru-cache") {
		t.Error("a refused star still shows")
	}
	// LeetCode busy: kept for later, dropped after five tries.
	site.refuse = ""
	site.failN = 100
	_ = s.SetStar("fav", "word-search", true)
	for i := 0; i < 4; i++ {
		_, _ = s.ReplayStars(ctx)
	}
	if s.PendingStars() != 1 {
		t.Fatalf("busy: pending %d after 4 tries", s.PendingStars())
	}
	_, _ = s.ReplayStars(ctx)
	if s.PendingStars() != 0 {
		t.Errorf("busy: pending %d after 5 tries", s.PendingStars())
	}
}

func TestNewStarList(t *testing.T) {
	s, site := newStarService(t)
	l, err := s.NewStarList(context.Background(), "Before the onsite")
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "Before the onsite" || l.Slug == "" || !slices.Equal(site.changes(), []string{"new Before the onsite"}) {
		t.Errorf("list %+v, sent %v", l, site.changes())
	}
	if ls := s.StarLists(); len(ls) == 0 || ls[len(ls)-1].Slug != l.Slug {
		t.Errorf("lists = %+v", ls)
	}
}

func TestOfflineSavesStarred(t *testing.T) {
	s, _ := newStarService(t)
	if _, err := s.RefreshStars(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Neither is in NeetCode 150 or Blind 75: only the starred set saves them.
	_ = s.SetStar("fav", "fizz-buzz", true)
	_ = s.SetStar("fav", "sqrtx", true)
	got := s.offlineSlugs()
	if !slices.Contains(got, "fizz-buzz") || !slices.Contains(got, "sqrtx") {
		t.Errorf("offline slugs miss the starred ones: %d slugs", len(got))
	}
}
