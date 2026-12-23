package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 23, 20, 0, 0, 0, time.Local)

func open(t *testing.T) (*Deck, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "review.json")
	d, err := Open(path, 0.9)
	if err != nil {
		t.Fatal(err)
	}
	return d, path
}

// A new problem: Again comes back tomorrow, Hard soon, Good later, Easy
// latest; all in whole days, none past the year cap.
func TestNewCardPreview(t *testing.T) {
	d, _ := open(t)
	p := d.Preview("two-sum", t0)
	days := map[Rating]int{}
	for _, r := range Ratings {
		days[r] = DaysBetween(t0, p[r])
	}
	t.Logf("new card: %v", days)
	if days[Again] != 1 {
		t.Errorf("Again in %d days, want 1 (tomorrow)", days[Again])
	}
	if !(days[Again] <= days[Hard] && days[Hard] < days[Good] && days[Good] < days[Easy]) {
		t.Errorf("intervals out of order: %v", days)
	}
	if days[Easy] > MaxInterval {
		t.Errorf("Easy past the cap: %d", days[Easy])
	}
}

// Ratings reschedule with the library, deterministically for a fixed
// clock, and survive a reopen.
func TestRateAndPersist(t *testing.T) {
	d, path := open(t)
	c, err := d.Rate("two-sum", Good, t0, Log{Seconds: 600, Tries: 1, Lang: "python3", Attempt: 1})
	if err != nil {
		t.Fatal(err)
	}
	first := c.Due()
	if !first.After(t0) || c.Last().Rating != Good || c.Attempts != 1 {
		t.Fatalf("after Good: %+v", c)
	}
	// Review when due: Good again pushes it further out.
	c2, _ := d.Rate("two-sum", Good, first, Log{})
	if !c2.Due().After(first.Add(24 * time.Hour)) {
		t.Errorf("second Good due %v, not much after %v", c2.Due(), first)
	}
	// Again: back tomorrow, a lapse.
	c3, _ := d.Rate("two-sum", Again, c2.Due(), Log{})
	if DaysBetween(c2.Due(), c3.Due()) != 1 || c3.FSRS.Lapses != 1 {
		t.Errorf("after Again: due %v lapses %d", c3.Due(), c3.FSRS.Lapses)
	}

	d2, err := Open(path, 0.9)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := d2.Card("two-sum")
	if !ok || len(got.Logs) != 3 || !got.Due().Equal(c3.Due()) || got.Logs[0].Lang != "python3" {
		t.Errorf("reopened: %+v", got)
	}
	// Same inputs, same schedule.
	d3, _ := open(t)
	again, _ := d3.Rate("two-sum", Good, t0, Log{})
	if !again.Due().Equal(first) {
		t.Errorf("not deterministic: %v vs %v", again.Due(), first)
	}
}

// A broken file is set aside, never overwritten; the backup is used.
func TestUnreadableDeckKept(t *testing.T) {
	d, path := open(t)
	d.Rate("a", Good, t0, Log{})
	d.Rate("b", Hard, t0, Log{}) // review.json.bak now holds the deck with "a"
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	d2, err := Open(path, 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := d2.Card("a"); !ok {
		t.Error("the backup's card is missing")
	}
	ms, _ := filepath.Glob(path + ".unreadable-*")
	if len(ms) != 1 {
		t.Fatalf("bad file not kept: %v", ms)
	}
	if b, _ := os.ReadFile(ms[0]); string(b) != "{not json" {
		t.Errorf("bad file changed: %q", b)
	}
}

func TestRetention(t *testing.T) {
	d, _ := open(t)
	d.Rate("a", Good, t0.AddDate(0, 0, -20), Log{}) // first rating: not a review
	d.Rate("a", Good, t0.AddDate(0, 0, -10), Log{})
	d.Rate("a", Again, t0.AddDate(0, 0, -5), Log{})
	d.Rate("a", Good, t0.AddDate(0, 0, -40), Log{}) // too old (out of order on purpose)
	r, n := d.Retention(t0, 30)
	if n != 2 || r != 0.5 {
		t.Errorf("retention %.2f over %d, want 0.50 over 2", r, n)
	}
}

func TestMemory(t *testing.T) {
	d, _ := open(t)
	c, _ := d.Rate("a", Good, t0, Log{})
	now, later := d.Memory(c, t0.Add(time.Hour)), d.Memory(c, t0.AddDate(0, 0, 30))
	if !(now > 0.95 && later < now && later > 0) {
		t.Errorf("memory %.2f then %.2f", now, later)
	}
}

func TestSuggest(t *testing.T) {
	for _, c := range []struct {
		min, tries int
		helped     bool
		diff       string
		want       Rating
	}{
		{31, 2, false, "Easy", Hard}, // the mockup
		{5, 1, false, "Medium", Easy},
		{15, 1, false, "Medium", Good},
		{35, 1, false, "Medium", Hard},
		{70, 1, false, "Medium", Again},
		{20, 4, false, "Medium", Again},
		{10, 1, true, "Medium", Hard},
		{10, 3, true, "Medium", Again},
		{45, 1, false, "Hard", Good},
	} {
		got, why := Suggest(c.min, c.tries, c.helped, c.diff)
		if got != c.want {
			t.Errorf("Suggest(%d min, %d tries, helped %v, %s) = %s (%s), want %s", c.min, c.tries, c.helped, c.diff, got, why, c.want)
		}
	}
	if _, why := Suggest(31, 2, false, "Easy"); why != "You took 31 min and 2 tries" {
		t.Errorf("reason %q", why)
	}
}

func TestWords(t *testing.T) {
	for _, c := range []struct {
		d    int
		want string
	}{{0, "today"}, {1, "tomorrow"}, {3, "in 3 days"}, {7, "in 1 week"}, {20, "in 3 weeks"}, {60, "in 2 months"}} {
		if got := Until(t0.AddDate(0, 0, c.d), t0); got != c.want {
			t.Errorf("Until +%d = %q, want %q", c.d, got, c.want)
		}
	}
	for _, c := range []struct {
		at   time.Time
		want string
	}{{t0.Add(-2 * time.Hour), "2h ago"}, {t0.AddDate(0, 0, -1), "yesterday"}, {t0.AddDate(0, 0, -3), "3 days ago"}, {t0.AddDate(0, 0, -14), "2 weeks ago"}} {
		if got := Ago(c.at, t0); got != c.want {
			t.Errorf("Ago = %q, want %q", got, c.want)
		}
	}
	if !strings.Contains(Minutes(65), "1 h 5 min") {
		t.Error(Minutes(65))
	}
}
