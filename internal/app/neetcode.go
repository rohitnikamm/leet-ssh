package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/neetcode"
)

// neet is the NeetCode repository source, made on first use.
func (s *Service) neet() *neetcode.Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.NeetCode == nil {
		s.NeetCode = neetcode.NewSource(filepath.Join(s.Paths.CacheDir, "neetcode"))
	}
	return s.NeetCode
}

// NeetCodeSolution is NeetCode's write-up and code for slug, the code in
// lang (else Python); nil when NeetCode doesn't cover the problem. force
// looks for a newer commit first.
func (s *Service) NeetCodeSolution(ctx context.Context, slug, lang string, force bool) (*neetcode.Solution, error) {
	src := s.neet()
	ix, err := src.Index(ctx, force)
	if err != nil {
		return nil, err
	}
	return src.Solution(ctx, ix, slug, lang)
}

// NeetCodeHints is NeetCode's hints for slug (nil when it has none).
func (s *Service) NeetCodeHints(ctx context.Context, slug string) ([]neetcode.Hint, error) {
	src := s.neet()
	ix, err := src.Index(ctx, false)
	if err != nil {
		return nil, err
	}
	return src.Hints(ctx, ix, slug)
}

// VideoTitle is a YouTube video's title (YouTube's oEmbed, cached), or ""
// when it can't be had.
func (s *Service) VideoTitle(ctx context.Context, id string) string {
	if !neetcode.ValidVideo(id) {
		return ""
	}
	key := "video_" + id
	var title string
	if found, _, _ := s.Cache.Get(key, 365*24*time.Hour, &title); found {
		return title
	}
	base := s.OEmbed
	if base == "" {
		base = "https://www.youtube.com/oembed"
	}
	u := base + "?format=json&url=" + url.QueryEscape(neetcode.VideoURL(id))
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return ""
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var v struct {
		Title string `json:"title"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v) != nil || v.Title == "" {
		return ""
	}
	_ = s.Cache.Put(key, v.Title)
	return v.Title
}

// mpvPaths are where Homebrew puts mpv.
var mpvPaths = []string{"/opt/homebrew/bin/mpv", "/usr/local/bin/mpv"}

func (s *Service) mpv() string {
	for _, p := range mpvPaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("mpv"); err == nil {
		return p
	}
	return ""
}

// HasMPV reports whether mpv is installed on this Mac.
func (s *Service) HasMPV() bool { return s.mpv() != "" }

// OpenVideo opens a YouTube video on this Mac: in the browser, or in a
// small always-on-top mpv window (mpv streams it; nothing is downloaded).
func (s *Service) OpenVideo(id string, mpv bool) error {
	if !neetcode.ValidVideo(id) {
		return errors.New("not a YouTube video")
	}
	u := neetcode.VideoURL(id)
	if s.OpenURL != nil {
		if mpv {
			u = "mpv:" + u
		}
		return s.OpenURL(u)
	}
	if mpv {
		bin := s.mpv()
		if bin == "" {
			return errors.New("mpv isn't installed (brew install mpv)")
		}
		cmd := exec.Command(bin, "--ontop", "--autofit=640x360", "--geometry=-20-60", "--force-window=immediate", "--title=NeetCode", u)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	return exec.Command("/usr/bin/open", u).Run()
}

// ReplaceSolution writes code as the solution file. A file that is more
// than the starter code is kept as the next attempt first (kept is its
// number, 0 if none was needed).
func (s *Service) ReplaceSolution(q *leetcode.Question, lang, code, from string) (string, int, error) {
	path := s.SolutionPath(q.Slug, lang)
	kept := 0
	if b, err := os.ReadFile(path); err == nil && !s.isStarter(q, lang, b) && strings.TrimSpace(string(b)) != "" {
		n, err := s.KeepAttempt(q.Slug, lang)
		if err != nil {
			return "", 0, fmt.Errorf("could not keep your code as an attempt, so the file is left as it is: %w", err)
		}
		kept = n
	}
	if err := os.MkdirAll(s.Paths.SolutionsDir, 0o755); err != nil {
		return "", kept, err
	}
	l := leetcode.LangBySlug(lang)
	header := l.Comment + " " + q.FrontendID + ". " + q.Title + "\n" + l.Comment + " " + q.URL() + "\n" +
		l.Comment + " " + from + "\n\n"
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(header+strings.TrimRight(code, "\n")+"\n"), 0o644); err != nil {
		return "", kept, err
	}
	return path, kept, os.Rename(tmp, path)
}
