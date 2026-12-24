// Package neetcode reads NeetCode's solutions, written explanations, hints
// and video ids from github.com/neetcode-gh/leetcode (MIT licence), the
// repository neetcode.io is built from.
//
// The index (.problemSiteData.json plus the names of the articles and
// hints) is pinned to one commit, recorded in the cache, and refreshed at
// most once a day or on request. Files are fetched when first needed from
// raw.githubusercontent.com at that commit and kept, so the same commit is
// never fetched twice.
package neetcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Attribution is shown wherever NeetCode's work is.
const Attribution = "Solution from NeetCode (neetcode-gh/leetcode, MIT)"

// Repo is the repository's address, for links.
const Repo = "https://github.com/neetcode-gh/leetcode"

// RefreshEvery is the least time between two looks for a new commit.
const RefreshEvery = 24 * time.Hour

// Entry is one problem in .problemSiteData.json.
type Entry struct {
	Problem     string          `json:"problem"`
	Pattern     string          `json:"pattern"`
	Link        string          `json:"link"` // the LeetCode slug, "contains-duplicate/"
	Video       string          `json:"video"`
	Difficulty  string          `json:"difficulty"`
	Code        string          `json:"code"` // "0217-contains-duplicate"
	NeetCode150 bool            `json:"neetcode150"`
	Blind75     bool            `json:"blind75"`
	Langs       map[string]bool `json:"-"` // repository folders with a solution
}

// Slug is the LeetCode slug.
func (e Entry) Slug() string { return strings.Trim(e.Link, "/") }

// UnmarshalJSON keeps the per-language booleans.
func (e *Entry) UnmarshalJSON(b []byte) error {
	type plain Entry
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	p.Langs = map[string]bool{}
	for _, d := range dirs {
		if v, ok := all[d.dir].(bool); ok && v {
			p.Langs[d.dir] = true
		}
	}
	*e = Entry(p)
	return nil
}

// MarshalJSON writes the per-language booleans back.
func (e Entry) MarshalJSON() ([]byte, error) {
	type plain Entry
	b, err := json.Marshal(plain(e))
	if err != nil {
		return nil, err
	}
	var all map[string]any
	_ = json.Unmarshal(b, &all)
	for d := range e.Langs {
		all[d] = true
	}
	return json.Marshal(all)
}

// Index is what the repository has, at one commit.
type Index struct {
	SHA      string    `json:"sha"`
	Fetched  time.Time `json:"fetched"`
	Problems []Entry   `json:"problems"`
	Articles []string  `json:"articles"` // file names without .md
	Hints    []string  `json:"hints"`
}

// Lookup finds a LeetCode slug's entry (ok false when the site data has
// none; the article or hints may still exist).
func (ix *Index) Lookup(slug string) (Entry, bool) {
	for _, e := range ix.Problems {
		if e.Slug() == slug {
			return e, true
		}
	}
	return Entry{}, false
}

// ArticleName is the article's file name for a LeetCode slug, or "".
func (ix *Index) ArticleName(slug string) string { return pick(ix.Articles, slug) }

// HintsName is the hints file name for a LeetCode slug, or "".
func (ix *Index) HintsName(slug string) string { return pick(ix.Hints, slug) }

func pick(names []string, slug string) string {
	if a, ok := aliases[slug]; ok && slices.Contains(names, a) {
		return a
	}
	if slices.Contains(names, slug) {
		return slug
	}
	return ""
}

// Has reports whether NeetCode has anything for slug.
func (ix *Index) Has(slug string) bool {
	_, ok := ix.Lookup(slug)
	return ok || ix.ArticleName(slug) != "" || ix.HintsName(slug) != ""
}

// Source fetches and caches the repository's files.
type Source struct {
	Dir     string       // ~/.config/leet/cache/neetcode
	API     string       // https://api.github.com/repos/neetcode-gh/leetcode
	Raw     string       // https://raw.githubusercontent.com/neetcode-gh/leetcode
	Branch  string       // main
	HTTP    *http.Client // nil: a client with a 20 s timeout
	Now     func() time.Time
	mu      sync.Mutex
	index   *Index
	refresh time.Time // the last failed refresh, so a broken network isn't asked every call
}

// NewSource is the real repository, cached under dir.
func NewSource(dir string) *Source {
	return &Source{Dir: dir, API: "https://api.github.com/repos/neetcode-gh/leetcode",
		Raw: "https://raw.githubusercontent.com/neetcode-gh/leetcode", Branch: "main"}
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Source) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// ErrNotFound means the repository has no such file.
var ErrNotFound = errors.New("not in NeetCode's repository")

func (s *Source) get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "leet (terminal LeetCode client)")
	if strings.HasPrefix(u, s.API) {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("GitHub is rate-limiting requests for now (%s)", resp.Status)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func (s *Source) indexPath() string { return filepath.Join(s.Dir, "index.json") }

func (s *Source) loadIndex() *Index {
	b, err := os.ReadFile(s.indexPath())
	if err != nil {
		return nil
	}
	var ix Index
	if json.Unmarshal(b, &ix) != nil || ix.SHA == "" {
		return nil
	}
	return &ix
}

// Cached is the index on disk, without asking the network (nil if none).
func (s *Source) Cached() *Index {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index == nil {
		s.index = s.loadIndex()
	}
	return s.index
}

// Index is the cached index, refreshed when it is older than a day (or
// force). A failed refresh falls back to the cached one.
func (s *Source) Index(ctx context.Context, force bool) (*Index, error) {
	ix := s.Cached()
	if ix != nil && !force && s.now().Sub(ix.Fetched) < RefreshEvery {
		return ix, nil
	}
	s.mu.Lock()
	recentFail := !force && !s.refresh.IsZero() && s.now().Sub(s.refresh) < 10*time.Minute
	s.mu.Unlock()
	if recentFail && ix != nil {
		return ix, nil
	}
	fresh, err := s.fetchIndex(ctx, ix)
	if err != nil {
		s.mu.Lock()
		s.refresh = s.now()
		s.mu.Unlock()
		if ix != nil {
			return ix, nil
		}
		return nil, err
	}
	s.mu.Lock()
	s.index = fresh
	s.mu.Unlock()
	return fresh, nil
}

// fetchIndex reads the newest commit's index (the old one stays if the
// commit is the same).
func (s *Source) fetchIndex(ctx context.Context, old *Index) (*Index, error) {
	b, err := s.get(ctx, s.API+"/commits/"+url.PathEscape(s.Branch))
	if err != nil {
		return nil, err
	}
	var c struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(b, &c); err != nil || !reSHA.MatchString(c.SHA) {
		return nil, errors.New("GitHub's answer has no commit")
	}
	if old != nil && old.SHA == c.SHA {
		ix := *old
		ix.Fetched = s.now()
		return &ix, s.saveIndex(&ix)
	}
	ix := &Index{SHA: c.SHA, Fetched: s.now()}
	site, err := s.get(ctx, s.Raw+"/"+c.SHA+"/.problemSiteData.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(site, &ix.Problems); err != nil {
		return nil, fmt.Errorf("NeetCode's problem list: %w", err)
	}
	root, err := s.tree(ctx, c.SHA)
	if err != nil {
		return nil, err
	}
	for _, dir := range []struct {
		name string
		into *[]string
	}{{"articles", &ix.Articles}, {"hints", &ix.Hints}} {
		sha, ok := root[dir.name]
		if !ok {
			continue
		}
		files, err := s.tree(ctx, sha)
		if err != nil {
			return nil, err
		}
		for f := range files {
			if name, ok := strings.CutSuffix(f, ".md"); ok && name != "README" {
				*dir.into = append(*dir.into, name)
			}
		}
		sort.Strings(*dir.into)
	}
	if err := s.saveIndex(ix); err != nil {
		return nil, err
	}
	s.prune(c.SHA)
	return ix, nil
}

var reSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// tree lists a git tree: name → sha.
func (s *Source) tree(ctx context.Context, sha string) (map[string]string, error) {
	b, err := s.get(ctx, s.API+"/git/trees/"+sha)
	if err != nil {
		return nil, err
	}
	var t struct {
		Tree []struct {
			Path string `json:"path"`
			SHA  string `json:"sha"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("NeetCode's file list: %w", err)
	}
	out := map[string]string{}
	for _, e := range t.Tree {
		out[e.Path] = e.SHA
	}
	return out, nil
}

func (s *Source) saveIndex(ix *Index) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(ix)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.Dir, "index.json.*.tmp") // its own, so two saves never collide
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), s.indexPath())
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// prune removes files kept for other commits.
func (s *Source) prune(keep string) {
	ents, _ := os.ReadDir(s.Dir)
	for _, e := range ents {
		if e.IsDir() && reSHA.MatchString(e.Name()) && e.Name() != keep {
			os.RemoveAll(filepath.Join(s.Dir, e.Name()))
		}
	}
}

// File is a repository file at the index's commit, from the cache when it
// has it.
func (s *Source) File(ctx context.Context, ix *Index, path string) ([]byte, error) {
	if strings.Contains(path, "..") || strings.HasPrefix(path, "/") {
		return nil, ErrNotFound
	}
	local := filepath.Join(s.Dir, ix.SHA, filepath.FromSlash(path))
	if b, err := os.ReadFile(local); err == nil {
		return b, nil
	}
	b, err := s.get(ctx, s.Raw+"/"+ix.SHA+"/"+path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(local), 0o700); err == nil {
		_ = os.WriteFile(local, b, 0o600)
	}
	return b, nil
}

// Lang is a repository folder and the article's code-fence name for a
// LeetCode language.
type Lang struct {
	LeetCode, dir, ext, fence string
}

var dirs = []Lang{
	{"python3", "python", "py", "python"},
	{"cpp", "cpp", "cpp", "cpp"},
	{"java", "java", "java", "java"},
	{"c", "c", "c", "c"},
	{"csharp", "csharp", "cs", "csharp"},
	{"javascript", "javascript", "js", "javascript"},
	{"typescript", "typescript", "ts", "typescript"},
	{"golang", "go", "go", "go"},
	{"ruby", "ruby", "rb", "ruby"},
	{"swift", "swift", "swift", "swift"},
	{"kotlin", "kotlin", "kt", "kotlin"},
	{"rust", "rust", "rs", "rust"},
	{"scala", "scala", "scala", "scala"},
	{"dart", "dart", "dart", "dart"},
}

// LangFor is the repository's language for a LeetCode language slug.
func LangFor(leetcodeLang string) (Lang, bool) {
	if leetcodeLang == "python" {
		leetcodeLang = "python3"
	}
	for _, d := range dirs {
		if d.LeetCode == leetcodeLang {
			return d, true
		}
	}
	return Lang{}, false
}

// Fence is the article's code-fence name.
func (l Lang) Fence() string { return l.fence }

// CodePath is the repository path of an entry's solution in lang.
func (e Entry) CodePath(l Lang) string { return l.dir + "/" + e.Code + "." + l.ext }

// HasLang reports whether the repository has the entry in lang.
func (e Entry) HasLang(l Lang) bool { return e.Langs[l.dir] }

// VideoURL is the YouTube address of the entry's video.
func VideoURL(id string) string { return "https://www.youtube.com/watch?v=" + id }

// ThumbURL is the video's thumbnail.
func ThumbURL(id string) string { return "https://img.youtube.com/vi/" + id + "/hqdefault.jpg" }

var reVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// ValidVideo reports whether id looks like a YouTube video id.
func ValidVideo(id string) bool { return reVideoID.MatchString(id) }
