// Package images fetches the pictures in LeetCode problem statements (tree,
// graph and grid diagrams), keeps them on disk, and draws them in a terminal:
// with the kitty graphics protocol, iTerm2 inline images or sixel where the
// terminal has one, and with coloured half-block characters everywhere else.
package images

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // first frame
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"
)

// Ref is one <img> in a statement.
type Ref struct {
	URL      string
	Alt      string
	WidthPx  int // from the width attribute or style, 0 if not given
	HeightPx int
}

var (
	reImg     = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	reAttr    = regexp.MustCompile(`(?is)\b(src|alt|width|height|style)\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))`)
	reStylePx = regexp.MustCompile(`(?i)\b(width|height)\s*:\s*([0-9.]+)px`)
)

// FindImgTags returns the <img> tags in an HTML string, in order, with their byte offsets.
func FindImgTags(h string) [][]int { return reImg.FindAllStringIndex(h, -1) }

// ParseImg reads one <img ...> tag. ok is false without a usable src.
func ParseImg(tag string) (Ref, bool) {
	var r Ref
	for _, m := range reAttr.FindAllStringSubmatch(tag, -1) {
		v := html.UnescapeString(m[3] + m[4] + m[5])
		switch strings.ToLower(m[1]) {
		case "src":
			r.URL = strings.TrimSpace(v)
		case "alt":
			r.Alt = strings.TrimSpace(v)
		case "width":
			r.WidthPx, _ = strconv.Atoi(strings.TrimSuffix(v, "px"))
		case "height":
			r.HeightPx, _ = strconv.Atoi(strings.TrimSuffix(v, "px"))
		case "style":
			for _, s := range reStylePx.FindAllStringSubmatch(v, -1) {
				n, _ := strconv.ParseFloat(s[2], 64)
				if strings.EqualFold(s[1], "width") {
					r.WidthPx = int(n)
				} else {
					r.HeightPx = int(n)
				}
			}
		}
	}
	if r.URL == "" || strings.HasPrefix(r.URL, "data:") {
		return r, false
	}
	base, _ := url.Parse("https://leetcode.com/")
	u, err := url.Parse(r.URL)
	if err != nil {
		return r, false
	}
	u = base.ResolveReference(u)
	if u.Scheme != "https" && u.Scheme != "http" {
		return r, false
	}
	r.URL = u.String()
	return r, true
}

// Refs lists the images in a statement.
func Refs(h string) []Ref {
	var out []Ref
	for _, loc := range FindImgTags(h) {
		if r, ok := ParseImg(h[loc[0]:loc[1]]); ok {
			out = append(out, r)
		}
	}
	return out
}

// Image is a fetched (and, unless it is SVG, decoded) statement image.
type Image struct {
	Ref
	Path string      // the cached file
	Img  image.Image // nil for SVG or on error
	SVG  bool
	Err  error
}

// Label is the alt text, or "image N".
func (im *Image) Label(n int) string {
	if im.Alt != "" {
		return im.Alt
	}
	return fmt.Sprintf("image %d", n)
}

// MaxAge is how long a cached image is used before it is fetched again.
const MaxAge = 7 * 24 * time.Hour

// maxBytes caps one download.
const maxBytes = 15 << 20

// Store fetches images into a folder, ~/.config/leet/cache/img.
type Store struct {
	Dir  string
	HTTP *http.Client
	Now  func() time.Time
	mu   sync.Mutex
}

// NewStore returns a store in dir.
func NewStore(dir string) *Store {
	return &Store{Dir: dir, HTTP: &http.Client{Timeout: 20 * time.Second}, Now: time.Now}
}

// file is where url is cached: a hash of the URL plus its extension.
func (s *Store) file(u string) string {
	sum := sha256.Sum256([]byte(u))
	ext := strings.ToLower(path.Ext(strings.SplitN(u, "?", 2)[0]))
	if len(ext) > 6 || ext == "" {
		ext = ".img"
	}
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:12])+ext)
}

// Fetch returns the cached file for u, downloading it if it is missing or
// older than MaxAge (an old copy is kept if the download fails).
func (s *Store) Fetch(ctx context.Context, u string) (string, error) {
	p := s.file(u)
	fi, err := os.Stat(p)
	if err == nil && s.Now().Sub(fi.ModTime()) < MaxAge {
		return p, nil
	}
	have := err == nil
	if err := s.download(ctx, u, p); err != nil {
		if have {
			return p, nil
		}
		return "", err
	}
	return p, nil
}

func (s *Store) download(ctx context.Context, u, p string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh) leet")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxBytes {
		return errors.New("image is too big")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	tmp := p + ".part"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Load fetches and decodes every ref, at most four at a time.
func (s *Store) Load(ctx context.Context, refs []Ref) []*Image {
	out := make([]*Image, len(refs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, r := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			im := &Image{Ref: r}
			im.Path, im.Err = s.Fetch(ctx, r.URL)
			if im.Err == nil {
				im.Img, im.SVG, im.Err = DecodeFile(im.Path)
			}
			out[i] = im
		}()
	}
	wg.Wait()
	return out
}

// ErrSVG: leet does not draw SVG; it shows the alt text and opens it on o.
var ErrSVG = errors.New("SVG")

// DecodeFile decodes PNG, JPEG, GIF (first frame) or WebP. For SVG it
// returns svg=true and no image.
func DecodeFile(p string) (img image.Image, svg bool, err error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if isSVG(head[:n]) {
		return nil, true, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, false, err
	}
	img, _, err = image.Decode(f)
	if err != nil {
		return nil, false, fmt.Errorf("could not decode the image: %w", err)
	}
	return img, false, nil
}

func isSVG(head []byte) bool {
	s := strings.ToLower(string(head))
	return strings.Contains(s, "<svg") || (strings.HasPrefix(strings.TrimSpace(s), "<?xml") && !strings.Contains(s, "png"))
}

// Flatten draws img onto white (transparent diagrams then read on dark
// terminals) as RGBA.
func Flatten(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Over)
	return out
}
