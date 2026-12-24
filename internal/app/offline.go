package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/cache"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/localrun"
	"github.com/rohitnikamm/leet/internal/shapes"
	"github.com/rohitnikamm/leet/internal/viz"
)

// Offline: leet saves problems ahead (statements, examples, hints,
// templates, images, NeetCode's write-ups) so they open with no network,
// runs solutions on this Mac against the examples (internal/localrun),
// and keeps
// submits in a queue that is sent, in order, once LeetCode can be reached
// (queue.go).

// ErrOffline is what a fake transport can return in tests; IsOffline
// also knows the real network errors.
var ErrOffline = errors.New("no connection")

// IsOffline reports whether err is the network's (no connection, DNS,
// refused, timed out) rather than an answer from LeetCode.
func IsOffline(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var he *leetcode.HTTPError
	if errors.As(err, &he) {
		return false
	}
	if errors.Is(err, ErrOffline) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETDOWN) || errors.Is(err, syscall.ECONNRESET) {
		return true
	}
	var ne net.Error
	var ue *url.Error
	var de *net.DNSError
	var oe *net.OpError
	return errors.As(err, &ne) || errors.As(err, &ue) || errors.As(err, &de) || errors.As(err, &oe)
}

// OfflineReport is the latest save for offline.
type OfflineReport struct {
	At     time.Time `json:"at"`
	Total  int       `json:"total"`  // problems in the offline lists
	Saved  int       `json:"saved"`  // fetched this time
	Fresh  int       `json:"fresh"`  // already saved and recent
	Failed int       `json:"failed"` // could not be fetched
	Bytes  int64     `json:"bytes"`  // the whole cache, after
	Err    string    `json:"err,omitempty"`
}

// Ready is how many problems open offline.
func (r OfflineReport) Ready() int { return r.Saved + r.Fresh }

// SaveOfflineEvery is how often leet serve saves the offline lists again.
const SaveOfflineEvery = 24 * time.Hour

var (
	offlineWorkers = 3
	offlineSpacing = 120 * time.Millisecond // between one worker's problems
	// ErrSaving is SaveOffline while another save runs.
	ErrSaving = errors.New("already saving for offline")
)

// offlineSlugs is offline_lists' problems, in list order.
func (s *Service) offlineSlugs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(slugs ...string) {
		for _, sl := range slugs {
			if sl != "" && !seen[sl] {
				seen[sl] = true
				out = append(out, sl)
			}
		}
	}
	for _, set := range s.Config().OfflineSets() {
		switch set {
		case "neetcode150":
			add(lists.NeetCode150().Slugs()...)
		case "blind75":
			add(lists.Blind75().Slugs()...)
		case "recent":
			add(s.recentSlugs()...)
		case "starred":
			for _, l := range s.StarLists() {
				add(l.Slugs...)
			}
		case "review":
			for _, c := range s.Review().Cards() {
				add(c.Slug)
			}
		}
	}
	return out
}

// recentSlugs are the problems with a solution file or remembered settings.
func (s *Service) recentSlugs() []string {
	type f struct {
		slug string
		at   time.Time
	}
	var fs_ []f
	dir := filepath.Dir(s.SolutionPath("x", "python3"))
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			slug, _, _ := strings.Cut(e.Name(), ".")
			if info, err := e.Info(); err == nil {
				fs_ = append(fs_, f{slug, info.ModTime()})
			}
		}
	}
	sort.SliceStable(fs_, func(i, j int) bool { return fs_[i].at.After(fs_[j].at) })
	var out []string
	for _, x := range fs_ {
		out = append(out, x.slug)
	}
	st := s.State.Slugs()
	sort.Strings(st)
	return append(out, st...)
}

// OfflineInfo is the latest save for offline (zero before the first).
func (s *Service) OfflineInfo() OfflineReport {
	var r OfflineReport
	_, _, _ = s.Cache.Get("offline", 100*365*24*time.Hour, &r)
	return r
}

// SaveOffline fetches what the offline lists need and is not saved yet
// (or is older than the cache keeps it), a few at a time. progress, if
// set, is called after each problem.
func (s *Service) SaveOffline(ctx context.Context, progress func(done, total int)) (OfflineReport, error) {
	if !s.offlineMu.TryLock() {
		return OfflineReport{}, ErrSaving
	}
	defer s.offlineMu.Unlock()
	slugs := s.offlineSlugs()
	rep := OfflineReport{At: s.Now(), Total: len(slugs)}
	lang := s.Config().DefaultLanguage
	if lang == "" {
		lang = "python3"
	}
	work := make(chan string)
	var mu sync.Mutex
	done, offline := 0, 0
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	for range max(offlineWorkers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for slug := range work {
				fresh, err := s.saveOne(ctx, slug, lang)
				mu.Lock()
				switch {
				case err != nil:
					if fresh {
						rep.Fresh++ // an older copy
					} else {
						rep.Failed++
					}
					if IsOffline(err) {
						if offline++; offline >= 3 && rep.Saved == 0 {
							rep.Err = "LeetCode can't be reached"
							cancel() // no network: stop early
						}
					} else if rep.Err == "" {
						rep.Err = err.Error()
					}
				case fresh:
					rep.Fresh++
				default:
					rep.Saved++
				}
				done++
				d := done
				mu.Unlock()
				if progress != nil {
					progress(d, len(slugs))
				}
				if !fresh {
					select {
					case <-ctx.Done():
					case <-time.After(offlineSpacing):
					}
				}
			}
		}()
	}
feed:
	for _, sl := range slugs {
		select {
		case work <- sl:
		case <-ctx.Done():
			break feed
		}
	}
	close(work)
	wg.Wait()
	rep.Bytes = dirSize(s.Paths.CacheDir)
	if rep.Err == "LeetCode can't be reached" || (rep.Ready() == 0 && rep.Total > 0) {
		if rep.Err == "" {
			rep.Err = "nothing could be saved"
		}
		return rep, errors.New(rep.Err)
	}
	_ = s.Cache.Put("offline", rep)
	return rep, nil
}

// saveOne saves one problem; fresh is true when it needed nothing.
func (s *Service) saveOne(ctx context.Context, slug, lang string) (fresh bool, err error) {
	var q leetcode.Question
	found, isFresh, _ := s.Cache.Get(s.cacheKey("question_"+slug), cache.MaxAge, &q)
	if !found || !isFresh {
		got, err := s.client().Question(ctx, slug)
		if err != nil {
			return found, err // an older copy still opens offline
		}
		_ = s.Cache.Put(s.cacheKey("question_"+slug), got)
		q = *got
	}
	missing := !found || !isFresh
	if refs := images.Refs(q.Content); len(refs) > 0 {
		st := s.imageStore()
		for _, r := range refs {
			if _, err := st.Fetch(ctx, r.URL); err != nil && !missing {
				missing = true
			}
		}
	}
	// NeetCode's write-up and code are cached by commit; the first call
	// fetches them, later ones are free.
	if _, err := s.NeetCodeSolution(ctx, slug, lang, false); err != nil && IsOffline(err) {
		return !missing, err
	}
	_, _ = s.NeetCodeHints(ctx, slug)
	return !missing, nil
}

func (s *Service) imageStore() *images.Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.imgs == nil {
		s.imgs = images.NewStore(filepath.Join(s.Paths.CacheDir, "img"))
	}
	return s.imgs
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

// WatchOffline saves the offline lists a few minutes after leet serve
// starts when the last save is a day old, and checks again every hour.
func (s *Service) WatchOffline(ctx context.Context) {
	wait := 3 * time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Hour
		if last := s.OfflineInfo(); s.Now().Sub(last.At) < SaveOfflineEvery {
			continue
		}
		rep, err := s.SaveOffline(ctx, nil)
		if err != nil && !errors.Is(err, ErrSaving) {
			log.Warn("save for offline", "err", err)
			continue
		}
		log.Info("saved for offline", "problems", rep.Ready(), "of", rep.Total, "failed", rep.Failed)
	}
}

// ---- local runs ---------------------------------------------------------------

// ErrLocalLang is RunLocal in a language offline runs don't know.
var ErrLocalLang = localrun.ErrLang

// RunLocal runs a solution here on the input's cases (no network), with
// this Mac's toolchain for its language, and checks it against the
// statement's examples when the input is theirs. The verdict is marked
// Local: LeetCode has not judged it.
func (s *Service) RunLocal(ctx context.Context, q *leetcode.Question, lang, code, input string) (leetcode.Verdict, error) {
	v := leetcode.Verdict{Kind: leetcode.KindRun, Local: true, Lang: leetcode.LangBySlug(lang).Name}
	if !localrun.Supports(lang) {
		return v, ErrLocalLang
	}
	method := q.MethodName()
	if (lang != "python3" && lang != "python") || method == "" {
		return runOther(ctx, q, lang, code, input, v)
	}
	if _, err := viz.Python(); err != nil {
		return v, errors.New("offline runs need Python 3 on this Mac: brew install python")
	}
	var params []viz.Param
	for _, pr := range shapes.Detect(q.MetaDataJSON, q.Slug, nil) {
		params = append(params, viz.Param{Name: pr.Name, Type: pr.Type})
	}
	per := max(q.ParamCount(), 1)
	lines := strings.Split(strings.TrimRight(input, "\n"), "\n")
	var want []string
	if strings.TrimSpace(input) == strings.TrimSpace(q.TestInput()) {
		want = leetcode.ExampleOutputs(q.Content)
	}
	void := strings.EqualFold(q.ReturnType(), "void")
	var stdout []string
	for i, n := 0, 0; i < len(lines); i, n = i+per, n+1 {
		args := lines[i:min(i+per, len(lines))]
		t, err := viz.Run(ctx, viz.Job{Code: code, Method: method, Params: params, Args: args, NoTrace: true}, 0)
		if err != nil {
			return v, err
		}
		c := leetcode.Case{Input: strings.Join(args, "\n"), Output: t.JSON, Stdout: strings.TrimRight(t.Stdout, "\n")}
		if void {
			c.Output = t.Arg0
		}
		if t.Stdout != "" {
			stdout = append(stdout, strings.TrimRight(t.Stdout, "\n"))
		}
		if t.Error != "" {
			v.StatusCode, v.Status = leetcode.StatusRuntimeError, "Runtime Error"
			v.Error = t.Error
			if t.ErrorLine > 0 {
				v.Error = fmt.Sprintf("%s\nLine %d in Solution", t.Error, t.ErrorLine)
			}
			v.Input = c.Input
			v.Stdout = strings.Join(stdout, "\n")
			return v, nil
		}
		c.Pass = true
		if n < len(want) {
			c.Expected = want[n]
			c.Pass, _ = leetcode.SameOutput(c.Output, c.Expected)
		}
		if c.Pass {
			v.TotalCorrect++
		}
		v.TotalTestcases++
		v.Cases = append(v.Cases, c)
	}
	v.Stdout = strings.Join(stdout, "\n")
	return judged(v), nil
}

// judged is the verdict once every case has run.
func judged(v leetcode.Verdict) leetcode.Verdict {
	if v.TotalCorrect == v.TotalTestcases {
		v.StatusCode, v.Status, v.Accepted = leetcode.StatusAccepted, "Accepted", true
	} else {
		v.StatusCode, v.Status = leetcode.StatusWrongAnswer, "Wrong Answer"
	}
	return v
}

// runOther is RunLocal through localrun: a design problem, or a language
// other than Python. It builds every case into one program, so a
// compiled language compiles once.
func runOther(ctx context.Context, q *leetcode.Question, lang, code, input string, v leetcode.Verdict) (leetcode.Verdict, error) {
	spec, err := localrun.ParseSpec(q.MetaDataJSON)
	if err == nil {
		err = spec.Check(q.Slug)
	}
	if err != nil {
		return v, err
	}
	cases, err := localrun.ParseCases(spec, input)
	if err != nil {
		return v, err
	}
	res, err := localrun.Run(ctx, lang, code, spec, cases, "")
	if err != nil {
		return v, err
	}
	if res.Compile != "" {
		v.StatusCode, v.Status, v.Error = leetcode.StatusCompileError, "Compile Error", res.Compile
		return v, nil
	}
	var stdout []string
	for _, c := range res.Cases {
		if c.Stdout != "" {
			stdout = append(stdout, c.Stdout)
		}
	}
	if f := res.Failed; f != nil {
		v.StatusCode, v.Status = leetcode.StatusRuntimeError, f.Status
		if f.Status == "Time Limit Exceeded" {
			v.StatusCode = leetcode.StatusTimeLimit
		}
		v.Error = f.Msg
		if f.Line > 0 {
			v.Error = fmt.Sprintf("%s\nLine %d in Solution", f.Msg, f.Line)
		}
		if f.Case < len(cases) {
			v.Input = cases[f.Case].Input
		}
		if f.Stdout != "" {
			stdout = append(stdout, f.Stdout)
		}
		v.Stdout = strings.Join(stdout, "\n")
		return v, nil
	}
	var want []string
	if strings.TrimSpace(input) == strings.TrimSpace(q.TestInput()) {
		want = leetcode.ExampleOutputs(q.Content)
	}
	for n, out := range res.Cases {
		c := leetcode.Case{Input: cases[n].Input, Output: out.Output, Stdout: out.Stdout, Pass: true}
		if n < len(want) {
			c.Expected = want[n]
			c.Pass, _ = leetcode.SameOutput(c.Output, c.Expected)
		}
		if c.Pass {
			v.TotalCorrect++
		}
		v.TotalTestcases++
		v.Cases = append(v.Cases, c)
	}
	v.Stdout = strings.Join(stdout, "\n")
	return judged(v), nil
}

// HumanBytes is a size the way Finder says it ("48.2 MB").
func HumanBytes(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d bytes", n)
}

// Summary is a save for offline in one line.
func (r OfflineReport) Summary() string {
	s := fmt.Sprintf("%d of %d problems open offline", r.Ready(), r.Total)
	var parts []string
	if r.Saved > 0 {
		parts = append(parts, fmt.Sprintf("%d fetched", r.Saved))
	}
	if r.Failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", r.Failed))
	}
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s + " · cache " + HumanBytes(r.Bytes)
}

// SyncCommand is leet sync: send the queued submits, and with --offline
// save the offline lists first.
func SyncCommand(ctx context.Context, s *Service, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(w)
	offline := fs.Bool("offline", false, "also save NeetCode 150, Blind 75 and your recent problems for offline")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("leet sync takes only --offline (got %q)", fs.Arg(0))
	}
	if *offline {
		fmt.Fprintln(w, "Saving problems for offline (statements, examples, hints, templates, images, NeetCode's write-ups)…")
		last := -1
		rep, err := s.SaveOffline(ctx, func(done, total int) {
			if step := done * 10 / max(total, 1); step != last || done == total {
				last = step
				fmt.Fprintf(w, "  %d / %d\n", done, total)
			}
		})
		if err != nil {
			return fmt.Errorf("saving for offline: %w", err)
		}
		fmt.Fprintln(w, "Saved: "+rep.Summary())
	}
	q := s.Queue()
	if len(q) == 0 {
		fmt.Fprintln(w, "No submits waiting.")
		return nil
	}
	if !s.SignedIn() && s.Config().CookieSource == "manual" {
		return fmt.Errorf("%d submits are waiting, but leet isn't signed in: run leet signin", len(q))
	}
	fmt.Fprintf(w, "Sending %d queued submit%s to LeetCode, %s apart…\n", len(q), map[bool]string{true: "", false: "s"}[len(q) == 1], QueueSpacing)
	_, err := s.ReplayQueue(ctx)
	for _, r := range s.TakeQueueResults() {
		mark := "✗"
		if r.Accepted {
			mark = "✓"
		}
		line := fmt.Sprintf("  %s %s (%s): %s", mark, r.Item.Title, leetcode.LangBySlug(r.Item.Lang).Name, r.Status)
		if r.Passed != "" && !r.Accepted {
			line += " · " + r.Passed + " passed"
		}
		fmt.Fprintln(w, line)
	}
	if err != nil {
		left := len(s.Queue())
		if IsOffline(err) {
			return fmt.Errorf("LeetCode can't be reached; %d still waiting (leet serve sends them once it can)", left)
		}
		return fmt.Errorf("%w; %d still waiting", err, left)
	}
	return nil
}
