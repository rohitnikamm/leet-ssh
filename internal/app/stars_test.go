package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	reject atomic.Bool // every request answers 403 (expired cookies)
	more   int         // lists LeetCode leaves out of its answer
	// Run before a change, and before a list's problems are answered (with
	// the problems as they were when asked), outside the lock.
	onChange, onList func()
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
		if site.reject.Load() {
			http.Error(w, "forbidden", 403)
			return
		}
		if site.onChange != nil && strings.Contains(req.Query, "QuestionToFavoriteV2") || site.onChange != nil && strings.Contains(req.Query, "QuestionFromFavoriteV2") {
			site.onChange()
		}
		var snapshot []string
		if strings.Contains(req.Query, "favoriteQuestionList") {
			site.mu.Lock()
			snapshot = slices.Clone(site.slugs[fmt.Sprint(req.Variables["favoriteSlug"])])
			site.mu.Unlock()
			if site.onList != nil {
				site.onList()
			}
		}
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
			fmt.Fprintf(w, `{"data":{"myCreatedFavoriteList":{"favorites":[%s],"hasMore":%v,"totalLength":%d}}}`, strings.Join(fs, ","), site.more > 0, len(fs)+site.more)
		case strings.Contains(req.Query, "favoriteQuestionList"):
			var qs []string
			for _, s := range snapshot {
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

// Expired cookies: LeetCode answers 403. The changes wait for a working
// sign-in; none is dropped however often the queue ticks.
func TestStarsWaitForSignIn(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	_ = s.SetStar("fav", "3sum", true)
	_ = s.SetStar("fav", "two-sum", false)
	site.reject.Store(true)
	for i := 0; i < 10; i++ {
		_, _ = s.ReplayStars(ctx)
	}
	if n := s.PendingStars(); n != 2 {
		t.Fatalf("pending = %d after 403s, want 2", n)
	}
	site.reject.Store(false)
	if n, err := s.ReplayStars(ctx); n != 2 || err != nil {
		t.Errorf("signed in again: sent %d, %v", n, err)
	}
}

// Undone while LeetCode is taking it: the undo is sent after it, so
// LeetCode and leet agree.
func TestUndoWhileSending(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	if _, err := s.RefreshStars(ctx); err != nil {
		t.Fatal(err)
	}
	once := false
	site.onChange = func() {
		if !once {
			once = true
			_ = s.SetStar("fav", "3sum", false)
		}
	}
	_ = s.SetStar("fav", "3sum", true)
	if _, err := s.ReplayStars(ctx); err != nil {
		t.Fatal(err)
	}
	site.mu.Lock()
	on := slices.Contains(site.slugs["fav"], "3sum")
	site.mu.Unlock()
	if on || slices.Contains(starsIn(s.StarLists(), "fav"), "3sum") || s.PendingStars() != 0 {
		t.Errorf("LeetCode has 3sum %v, leet %v, pending %d; sent %v", on, starsIn(s.StarLists(), "fav"), s.PendingStars(), site.changes())
	}
	// And the other way: re-starred while the unstar goes.
	once = false
	site.onChange = func() {
		if !once {
			once = true
			_ = s.SetStar("fav", "two-sum", true)
		}
	}
	_ = s.SetStar("fav", "two-sum", false)
	_, _ = s.ReplayStars(ctx)
	site.mu.Lock()
	on = slices.Contains(site.slugs["fav"], "two-sum")
	site.mu.Unlock()
	if !on || !slices.Contains(starsIn(s.StarLists(), "fav"), "two-sum") {
		t.Errorf("re-star lost: LeetCode %v, leet %v", on, starsIn(s.StarLists(), "fav"))
	}
}

// A refresh while the watcher sends waits for it, so the list it reads
// has the change and the change still shows.
func TestRefreshWaitsForSend(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	release := make(chan struct{})
	replayed := make(chan struct{})
	var once sync.Once
	site.onChange = func() {
		select {
		case <-release:
		case <-time.After(300 * time.Millisecond):
		}
	}
	site.onList = func() {
		once.Do(func() { close(release) })
		select {
		case <-replayed:
		case <-time.After(time.Second):
		}
	}
	_ = s.SetStar("fav", "3sum", true)
	go func() { _, _ = s.ReplayStars(ctx); close(replayed) }()
	time.Sleep(50 * time.Millisecond) // the send is on its way
	ls, err := s.RefreshStars(ctx)
	<-replayed
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(starsIn(ls, "fav"), "3sum") || !slices.Contains(starsIn(s.StarLists(), "fav"), "3sum") {
		t.Errorf("the sent star vanished: refresh %v, now %v", starsIn(ls, "fav"), starsIn(s.StarLists(), "fav"))
	}
}

// LeetCode failing for a while: the change waits (backing off) instead of
// being dropped within minutes, and changes behind it still go.
func TestStarFailureBacksOff(t *testing.T) {
	s, site := newStarService(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return at }
	site.failN = 1
	_ = s.SetStar("fav", "3sum", true)
	_ = s.SetStar("fav", "lru-cache", true)
	if n, _ := s.ReplayStars(ctx); n != 1 {
		t.Fatalf("sent %d, want the second change to go", n)
	}
	if s.PendingStars() != 1 {
		t.Fatalf("pending %d", s.PendingStars())
	}
	site.failN = 1000
	for i := 0; i < 20; i++ {
		_, _ = s.ReplayStars(ctx) // the queue ticks and kicks
	}
	at = at.Add(2 * time.Hour)
	for i := 0; i < 10; i++ {
		at = at.Add(time.Hour)
		_, _ = s.ReplayStars(ctx)
	}
	if s.PendingStars() != 1 {
		t.Fatalf("dropped within a day: pending %d", s.PendingStars())
	}
	at = at.Add(24 * time.Hour)
	_, _ = s.ReplayStars(ctx)
	if s.PendingStars() != 0 {
		t.Errorf("still pending after failing for more than a day")
	}
}

// Lists LeetCode leaves out are counted, so leet can say so.
func TestMoreStarLists(t *testing.T) {
	s, site := newStarService(t)
	site.more = 20
	if _, err := s.RefreshStars(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := s.MoreStarLists(); n != 20 {
		t.Errorf("MoreStarLists = %d, want 20", n)
	}
}

// A stars.json that can't be read is set aside, and stars work again.
func TestStarsFileDamaged(t *testing.T) {
	s, _ := newStarService(t)
	if err := os.WriteFile(s.starsPath(), []byte(`{"lists": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.SetStar("fav", "3sum", true); err != nil {
		t.Fatalf("SetStar on a damaged file: %v", err)
	}
	if got := starsIn(s.StarLists(), "fav"); got != nil {
		t.Logf("lists after: %v", got)
	}
	if n := s.PendingStars(); n != 1 {
		t.Errorf("PendingStars = %d, want 1", n)
	}
	bad, _ := filepath.Glob(s.starsPath() + ".bad*")
	if len(bad) != 1 {
		t.Errorf("the damaged file wasn't set aside: %v", bad)
	}
}

// PendingStars runs on every frame the save card is open: it doesn't read
// stars.json again while the file is unchanged.
func TestPendingStarsCached(t *testing.T) {
	s, site := newStarService(t)
	site.down.Store(true)
	_ = s.SetStar("fav", "3sum", true)
	_ = s.SetStar("fav", "lru-cache", true)
	if n := s.PendingStars(); n != 2 {
		t.Fatalf("PendingStars = %d, want 2", n)
	}
	fi, err := os.Stat(s.starsPath())
	if err != nil {
		t.Fatal(err)
	}
	// Same size and time, different bytes: a read would see no changes.
	b, _ := os.ReadFile(s.starsPath())
	if err := os.WriteFile(s.starsPath(), []byte(strings.Repeat(" ", len(b)-2)+"{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(s.starsPath(), fi.ModTime(), fi.ModTime())
	if n := s.PendingStars(); n != 2 {
		t.Errorf("PendingStars read the file again: %d", n)
	}
}

// Another leet sends a star while this one reads the lists: what this one
// keeps has that star (it reads again).
func TestRefreshAfterOtherSend(t *testing.T) {
	s, site := newStarService(t)
	other, err := NewService(s.Paths)
	if err != nil {
		t.Fatal(err)
	}
	other.NewClient = s.NewClient
	ctx := context.Background()
	var once sync.Once
	site.onList = func() {
		once.Do(func() {
			if err := other.SetStar("fav", "3sum", true); err != nil {
				t.Error(err)
			}
			if _, err := other.ReplayStars(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	if _, err := s.RefreshStars(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(starsIn(s.StarLists(), "fav"), "3sum") {
		t.Errorf("the other leet's star is gone: %v", starsIn(s.StarLists(), "fav"))
	}
}
