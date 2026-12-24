package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// The submit queue: s while offline keeps the code as it is in
// ~/.config/leet/queue.json, and once LeetCode can be reached the queue is
// sent in order, a few seconds apart. Only LeetCode's Accepted marks a
// problem solved. Nothing is sent twice: an item is marked while it is
// being sent, and one found marked after a crash is checked against
// LeetCode's latest submissions before it is sent again.

// Queued is a submit waiting to be sent.
type Queued struct {
	ID     string    `json:"id"`
	Slug   string    `json:"slug"`
	Title  string    `json:"title"`
	Lang   string    `json:"lang"`
	Code   string    `json:"code"`
	At     time.Time `json:"at"`
	SentAt time.Time `json:"sent_at,omitzero"` // set while it is being sent
}

// QueueResult is what LeetCode said about a queued submit.
type QueueResult struct {
	Item     Queued    `json:"item"`
	Status   string    `json:"status"` // "Accepted", "Wrong Answer", ...
	Accepted bool      `json:"accepted"`
	Passed   string    `json:"passed,omitempty"` // "41 / 312"
	At       time.Time `json:"at"`
	Shown    bool      `json:"shown,omitempty"`
}

type queueFile struct {
	Items   []Queued      `json:"items"`
	Results []QueueResult `json:"results,omitempty"` // the latest, for the toasts
}

var (
	// QueueSpacing is the pause between two queued submits.
	QueueSpacing = 8 * time.Second
	// queueEvery is how often a waiting queue is tried.
	queueEvery = 30 * time.Second
	// sendingFor is how long an item marked as being sent belongs to that
	// sender; after it, the sender is taken to have crashed.
	sendingFor = 3 * time.Minute
	lockStale  = 2 * time.Minute
)

const keepResults = 20

func (s *Service) queuePath() string { return filepath.Join(s.Paths.ConfigDir, "queue.json") }

// withQueue runs f on the queue file under this process's lock and a lock
// file (leet serve and a local leet can both be running), saving it when
// f returns true.
func (s *Service) withQueue(f func(q *queueFile) bool) error {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	unlock, err := s.lockQueue()
	if err != nil {
		return err
	}
	defer unlock()
	var q queueFile
	if b, err := os.ReadFile(s.queuePath()); err == nil {
		if err := json.Unmarshal(b, &q); err != nil {
			return fmt.Errorf("queue.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !f(&q) {
		return nil
	}
	if len(q.Results) > keepResults {
		q.Results = q.Results[len(q.Results)-keepResults:]
	}
	b, err := json.MarshalIndent(q, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Paths.ConfigDir, 0o700); err != nil {
		return err
	}
	tmp := s.queuePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.queuePath())
}

func (s *Service) lockQueue() (func(), error) { return s.lockFile(s.queuePath() + ".lock") }

// lockFile takes a lock file next to a file leet serve and a local leet
// both write.
func (s *Service) lockFile(path string) (func(), error) {
	_ = os.MkdirAll(s.Paths.ConfigDir, 0o700)
	for i := 0; ; i++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprint(f, os.Getpid())
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) > lockStale {
			os.Remove(path) // its process went away
			continue
		}
		if i >= 100 {
			return nil, fmt.Errorf("%s is busy", filepath.Base(strings.TrimSuffix(path, ".lock")))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Enqueue keeps a submit for when LeetCode can be reached. A second one
// for the same problem and language replaces the first (its newer code is
// what you'd submit).
func (s *Service) Enqueue(q *leetcode.Question, lang, code string) (Queued, error) {
	it := Queued{ID: newID(), Slug: q.Slug, Title: q.Title, Lang: lang, Code: code, At: s.Now()}
	err := s.withQueue(func(f *queueFile) bool {
		for i, old := range f.Items {
			if old.Slug == it.Slug && old.Lang == it.Lang && old.SentAt.IsZero() {
				it.ID = old.ID
				f.Items[i] = it
				return true
			}
		}
		f.Items = append(f.Items, it)
		return true
	})
	if err == nil {
		s.KickQueue()
	}
	return it, err
}

// Queue is the waiting submits, oldest first.
func (s *Service) Queue() []Queued {
	var out []Queued
	_ = s.withQueue(func(f *queueFile) bool { out = f.Items; return false })
	return out
}

// CancelQueued drops a waiting submit; one being sent can't be.
func (s *Service) CancelQueued(id string) error {
	var err error
	if e := s.withQueue(func(f *queueFile) bool {
		for i, it := range f.Items {
			if it.ID != id {
				continue
			}
			if !it.SentAt.IsZero() {
				err = errors.New("it is being sent to LeetCode right now")
				return false
			}
			f.Items = append(f.Items[:i], f.Items[i+1:]...)
			return true
		}
		err = errors.New("it isn't in the queue any more")
		return false
	}); e != nil {
		return e
	}
	return err
}

// TakeQueueResults is the results no session has shown yet, marking them
// shown.
func (s *Service) TakeQueueResults() []QueueResult {
	var out []QueueResult
	_ = s.withQueue(func(f *queueFile) bool {
		for i := range f.Results {
			if !f.Results[i].Shown {
				f.Results[i].Shown = true
				out = append(out, f.Results[i])
			}
		}
		return len(out) > 0
	})
	return out
}

// KickQueue asks the watcher to try the queue now (back online, or a new
// item).
func (s *Service) KickQueue() {
	s.kickOnce.Do(func() { s.queueKick = make(chan struct{}, 1) })
	select {
	case s.queueKick <- struct{}{}:
	default:
	}
}

// WatchQueue sends the queue whenever it has items and LeetCode answers:
// at start (a queue left from last time), every 30 seconds, and at once
// when kicked.
func (s *Service) WatchQueue(ctx context.Context) {
	s.kickOnce.Do(func() { s.queueKick = make(chan struct{}, 1) })
	t := time.NewTicker(queueEvery)
	defer t.Stop()
	for {
		s.tryQueue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.queueKick:
		}
	}
}

func (s *Service) tryQueue(ctx context.Context) {
	if !s.SignedIn() {
		return
	}
	if s.PendingStars() > 0 {
		if n, err := s.ReplayStars(ctx); err != nil && !IsOffline(err) {
			log.Warn("star queue", "sent", n, "err", err)
		} else if n > 0 {
			log.Info("star queue", "sent", n)
		}
	}
	if len(s.Queue()) == 0 {
		return
	}
	if n, err := s.ReplayQueue(ctx); err != nil && !IsOffline(err) {
		log.Warn("submit queue", "sent", n, "err", err)
	} else if n > 0 {
		log.Info("submit queue", "sent", n)
	}
}

// errClaimed: another sender has the first item.
var errClaimed = errors.New("another leet is sending the queue")

// ReplayQueue sends the queue in order, QueueSpacing apart, and stops at
// the first one LeetCode can't take (offline, signed out, busy), which
// stays first. It returns how many were judged.
func (s *Service) ReplayQueue(ctx context.Context) (int, error) {
	if !s.replayMu.TryLock() {
		return 0, nil
	}
	defer s.replayMu.Unlock()
	sent := 0
	for {
		it, recovered, ok, err := s.claimNext()
		if err != nil || !ok {
			if errors.Is(err, errClaimed) {
				err = nil
			}
			return sent, err
		}
		var res *QueueResult
		if recovered {
			// Sent before a crash? LeetCode's latest submissions say.
			res, err = s.alreadySent(ctx, it)
			if err != nil {
				s.release(it.ID)
				return sent, err
			}
		}
		if res == nil {
			q, err := s.Question(ctx, it.Slug, false)
			if err != nil {
				s.release(it.ID)
				return sent, err
			}
			v, err := s.Submit(ctx, q, it.Lang, it.Code)
			if err != nil {
				s.release(it.ID)
				return sent, err
			}
			res = &QueueResult{Item: it, Status: v.Status, Accepted: v.Accepted, At: s.Now()}
			if v.TotalTestcases > 0 {
				res.Passed = strconv.Itoa(v.TotalCorrect) + " / " + strconv.Itoa(v.TotalTestcases)
			}
		}
		if err := s.finish(it.ID, *res); err != nil {
			return sent, err
		}
		sent++
		if len(s.Queue()) == 0 {
			return sent, nil
		}
		select {
		case <-ctx.Done():
			return sent, ctx.Err()
		case <-time.After(QueueSpacing):
		}
	}
}

// claimNext marks the first item as being sent. recovered is set when it
// was already marked by a sender that went away.
func (s *Service) claimNext() (it Queued, recovered, ok bool, err error) {
	err = s.withQueue(func(f *queueFile) bool {
		if len(f.Items) == 0 {
			return false
		}
		first := &f.Items[0]
		if !first.SentAt.IsZero() {
			if s.Now().Sub(first.SentAt) < sendingFor {
				err = errClaimed
				return false
			}
			recovered = true
		}
		if !recovered {
			first.SentAt = s.Now()
		}
		it, ok = *first, true
		return true
	})
	return it, recovered, ok, err
}

// alreadySent looks for a submission of it made after it was marked.
func (s *Service) alreadySent(ctx context.Context, it Queued) (*QueueResult, error) {
	var subs []leetcode.Submission
	err := s.withAuth(ctx, func(c *leetcode.Client) error {
		var err error
		subs, err = c.RecentSubmissions(ctx, 20)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, sub := range subs {
		if sub.Slug == it.Slug && !sub.At.Before(it.SentAt.Add(-time.Minute)) {
			return &QueueResult{Item: it, Status: sub.Status, Accepted: sub.Accepted(), At: s.Now()}, nil
		}
	}
	// Not sent: mark it as ours now and send it.
	_ = s.withQueue(func(f *queueFile) bool {
		if len(f.Items) > 0 && f.Items[0].ID == it.ID {
			f.Items[0].SentAt = s.Now()
			return true
		}
		return false
	})
	return nil, nil
}

// release unmarks an item LeetCode could not take, so it goes again later.
func (s *Service) release(id string) {
	_ = s.withQueue(func(f *queueFile) bool {
		for i := range f.Items {
			if f.Items[i].ID == id {
				f.Items[i].SentAt = time.Time{}
				return true
			}
		}
		return false
	})
}

// finish takes a judged item off the queue and keeps its result.
func (s *Service) finish(id string, r QueueResult) error {
	return s.withQueue(func(f *queueFile) bool {
		for i := range f.Items {
			if f.Items[i].ID == id {
				f.Items = append(f.Items[:i], f.Items[i+1:]...)
				break
			}
		}
		r.Item.Code = "" // the result needs no copy of the code
		f.Results = append(f.Results, r)
		return true
	})
}
