// Package review is leet's spaced-repetition deck: one card per problem
// the user has rated, scheduled with FSRS (the scheduler Anki uses by
// default since 23.10) through go-fsrs.
//
// Problems are not flashcards you answer in seconds, so the deck uses
// FSRS's long-term scheduler (whole days, no minute-long learning steps):
// Again on a problem brings it back tomorrow, not in a minute: like
// Anki's relearning step, set to one day.
package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v3"
)

// Rating is how hard a problem was: 1 Again, 2 Hard, 3 Good, 4 Easy.
type Rating int

const (
	Again Rating = 1
	Hard  Rating = 2
	Good  Rating = 3
	Easy  Rating = 4
)

func (r Rating) String() string {
	switch r {
	case Again:
		return "Again"
	case Hard:
		return "Hard"
	case Good:
		return "Good"
	case Easy:
		return "Easy"
	}
	return ""
}

// Ratings in order.
var Ratings = []Rating{Again, Hard, Good, Easy}

// Defaults.
const (
	DefaultRetention = 0.9
	MaxInterval      = 365 // days
)

// Log is one rating.
type Log struct {
	At      time.Time `json:"at"`
	Rating  Rating    `json:"rating"`
	Seconds int       `json:"seconds,omitempty"` // time on the problem before Accepted
	Tries   int       `json:"tries,omitempty"`   // submissions, the Accepted one included
	Lang    string    `json:"lang,omitempty"`
	Attempt int       `json:"attempt,omitempty"` // the attempt file the code was kept as
	Due     time.Time `json:"due"`               // when it was scheduled for
}

// Card is one problem in the deck.
type Card struct {
	Slug     string    `json:"slug"`
	Added    time.Time `json:"added"`
	FSRS     fsrs.Card `json:"fsrs"`
	Logs     []Log     `json:"logs"`
	Attempts int       `json:"attempts,omitempty"` // attempt files kept so far
}

// Due is when the card comes back.
func (c Card) Due() time.Time { return c.FSRS.Due }

// Last is the latest rating (zero if none).
func (c Card) Last() Log {
	if len(c.Logs) == 0 {
		return Log{}
	}
	return c.Logs[len(c.Logs)-1]
}

// DueBy reports whether the card is due on or before the local day of now.
func (c Card) DueBy(now time.Time) bool { return !c.Due().After(EndOfDay(now)) }

// EndOfDay is the last instant of now's local day.
func EndOfDay(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, now.Location()).Add(-time.Nanosecond)
}

// file is review.json.
type file struct {
	Version int              `json:"version"`
	Cards   map[string]*Card `json:"cards"`
}

const version = 1

// Deck is the cards, kept in a JSON file. It is safe for concurrent use.
type Deck struct {
	path  string
	mu    sync.Mutex
	data  file
	sched *fsrs.FSRS
}

// Open loads the deck at path (a missing file is an empty deck). A file
// that does not parse is never overwritten: leet falls back to the backup
// beside it, and keeps the bad file as review.json.unreadable-<time>.
func Open(path string, retention float64) (*Deck, error) {
	if retention <= 0 || retention >= 1 {
		retention = DefaultRetention
	}
	p := fsrs.DefaultParam()
	p.RequestRetention = retention
	p.MaximumInterval = MaxInterval
	p.EnableFuzz = true
	p.EnableShortTerm = false
	d := &Deck{path: path, data: file{Version: version, Cards: map[string]*Card{}}, sched: fsrs.NewFSRS(p)}
	f, err := readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		bad := fmt.Sprintf("%s.unreadable-%d", path, time.Now().Unix())
		if rerr := os.Rename(path, bad); rerr != nil {
			return nil, fmt.Errorf("review deck %s: %w (and could not set it aside: %v)", path, err, rerr)
		}
		f, err = readFile(path + ".bak")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("review deck %s and its backup are unreadable: %w", path, err)
		}
	}
	if f.Cards != nil {
		d.data.Cards = f.Cards
	}
	return d, nil
}

func readFile(path string) (file, error) {
	var f file
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, err
	}
	if f.Version > version {
		return f, fmt.Errorf("review deck version %d is newer than this leet understands (%d)", f.Version, version)
	}
	return f, nil
}

// save writes the deck: the old file becomes review.json.bak, then the
// new one goes to a temporary file renamed over it.
func (d *Deck) save() error {
	b, err := json.MarshalIndent(d.data, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.path), 0o700); err != nil {
		return err
	}
	if old, err := os.ReadFile(d.path); err == nil {
		if json.Valid(old) {
			_ = os.WriteFile(d.path+".bak", old, 0o600)
		}
	}
	tmp := d.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, d.path)
}

// Card returns slug's card.
func (d *Deck) Card(slug string) (Card, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.data.Cards[slug]
	if !ok {
		return Card{}, false
	}
	return clone(c), true
}

// Cards is every card, soonest due first.
func (d *Deck) Cards() []Card {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]Card, 0, len(d.data.Cards))
	for _, c := range d.data.Cards {
		out = append(out, clone(c))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Due().Equal(out[j].Due()) {
			return out[i].Due().Before(out[j].Due())
		}
		return out[i].Slug < out[j].Slug
	})
	return out
}

func clone(c *Card) Card {
	out := *c
	out.Logs = append([]Log(nil), c.Logs...)
	return out
}

func (d *Deck) fsrsCard(slug string, now time.Time) fsrs.Card {
	if c, ok := d.data.Cards[slug]; ok {
		return c.FSRS
	}
	c := fsrs.NewCard()
	c.Due = now
	return c
}

// Preview is when slug would come back after each rating, now.
func (d *Deck) Preview(slug string, now time.Time) map[Rating]time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	rec := d.sched.Repeat(d.fsrsCard(slug, now), now)
	out := map[Rating]time.Time{}
	for _, r := range Ratings {
		out[r] = relearn(rec[fsrs.Rating(r)].Card, r, now).Due
	}
	return out
}

// relearn brings a card rated Again back tomorrow (FSRS has already
// lowered its stability, which sets the intervals after that).
func relearn(c fsrs.Card, r Rating, now time.Time) fsrs.Card {
	if r == Again {
		c.Due = now.AddDate(0, 0, 1)
		c.ScheduledDays = 1
	}
	return c
}

// Rate records a rating and reschedules the card (adding it if new).
func (d *Deck) Rate(slug string, r Rating, now time.Time, l Log) (Card, error) {
	if r < Again || r > Easy {
		return Card{}, fmt.Errorf("rating %d: want 1-4", r)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	info := d.sched.Next(d.fsrsCard(slug, now), now, fsrs.Rating(r))
	info.Card = relearn(info.Card, r, now)
	c, ok := d.data.Cards[slug]
	if !ok {
		c = &Card{Slug: slug, Added: now}
		d.data.Cards[slug] = c
	}
	c.FSRS = info.Card
	l.At, l.Rating, l.Due = now, r, info.Card.Due
	if l.Attempt > c.Attempts {
		c.Attempts = l.Attempt
	}
	c.Logs = append(c.Logs, l)
	return clone(c), d.save()
}

// SetAttempts records how many attempt files slug has.
func (d *Deck) SetAttempts(slug string, n int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.data.Cards[slug]
	if !ok || c.Attempts >= n {
		return nil
	}
	c.Attempts = n
	return d.save()
}

// Memory is how likely the user is to solve the card's problem now (FSRS
// retrievability, 0-1).
func (d *Deck) Memory(c Card, now time.Time) float64 {
	return d.sched.GetRetrievability(c.FSRS, now)
}

// Retention is the share of ratings in the last days that were not Again,
// and how many ratings that counts (first ratings of new cards are left
// out: they are not reviews).
func (d *Deck) Retention(now time.Time, days int) (float64, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	from := now.AddDate(0, 0, -days)
	n, ok := 0, 0
	for _, c := range d.data.Cards {
		for i, l := range c.Logs {
			if i == 0 || l.At.Before(from) || l.At.After(now) {
				continue
			}
			n++
			if l.Rating != Again {
				ok++
			}
		}
	}
	if n == 0 {
		return 0, 0
	}
	return float64(ok) / float64(n), n
}

// Suggest picks a rating from how the solve went: minutes on the problem,
// submissions (the Accepted one included), whether help was opened (hints,
// solutions, Ask) and the problem's difficulty ("Easy", "Medium", "Hard").
// It returns the rating and the reason in words.
func Suggest(minutes, tries int, helped bool, difficulty string) (Rating, string) {
	par := map[string]int{"Easy": 15, "Medium": 25, "Hard": 40}[difficulty]
	if par == 0 {
		par = 25
	}
	took := fmt.Sprintf("You took %s", Minutes(minutes))
	if tries > 1 {
		took += fmt.Sprintf(" and %d tries", tries)
	}
	switch {
	case helped && (tries >= 3 || minutes*10 >= par*25):
		return Again, took + " with help"
	case helped:
		return Hard, "You opened help"
	case tries >= 4 || minutes*10 >= par*25:
		return Again, took
	case tries >= 2 || minutes*10 > par*12:
		return Hard, took
	case tries <= 1 && minutes*10 <= par*4:
		return Easy, took
	}
	return Good, took
}

// Minutes is "31 min", "1 h 5 min", "under a minute".
func Minutes(m int) string {
	switch {
	case m < 1:
		return "under a minute"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// Until is a due time in words, from now: "now", "tomorrow", "in 3 days",
// "in 1 week", "in 3 weeks", "in 2 months".
func Until(due, now time.Time) string {
	days := DaysBetween(now, due)
	switch {
	case days <= 0:
		return "today"
	case days == 1:
		return "tomorrow"
	case days < 7:
		return fmt.Sprintf("in %d days", days)
	case days < 30:
		w := (days + 3) / 7
		if w == 1 {
			return "in 1 week"
		}
		return fmt.Sprintf("in %d weeks", w)
	case days < 365:
		mo := (days + 15) / 30
		if mo == 1 {
			return "in 1 month"
		}
		return fmt.Sprintf("in %d months", mo)
	}
	return "in a year"
}

// Ago is a past time in words: "2h ago", "yesterday", "3 days ago",
// "2 weeks ago".
func Ago(at, now time.Time) string {
	if d := now.Sub(at); d < 24*time.Hour && DaysBetween(at, now) == 0 {
		switch {
		case d < time.Hour:
			return "just now"
		default:
			return fmt.Sprintf("%dh ago", int(d.Hours()))
		}
	}
	days := DaysBetween(at, now)
	switch {
	case days <= 1:
		return "yesterday"
	case days < 7:
		return fmt.Sprintf("%d days ago", days)
	case days < 30:
		w := days / 7
		if w == 1 {
			return "a week ago"
		}
		return fmt.Sprintf("%d weeks ago", w)
	case days < 365:
		mo := days / 30
		if mo <= 1 {
			return "a month ago"
		}
		return fmt.Sprintf("%d months ago", mo)
	}
	return "over a year ago"
}

// DaysBetween counts calendar days from a to b in a's location.
func DaysBetween(a, b time.Time) int {
	loc := a.Location()
	ya, ma, da := a.Date()
	yb, mb, db := b.In(loc).Date()
	ta := time.Date(ya, ma, da, 12, 0, 0, 0, time.UTC)
	tb := time.Date(yb, mb, db, 12, 0, 0, 0, time.UTC)
	return int(tb.Sub(ta).Hours() / 24)
}
