package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/review"
)

// The rating box: "How hard was it for you?" with Again / Hard / Good /
// Easy, each showing when FSRS would bring the problem back. It sits in
// the Accepted card, and in a card of its own for d (rate any problem).

var ratingDesc = map[review.Rating]string{
	review.Again: "needed help",
	review.Hard:  "got it, struggled",
	review.Good:  "some thinking",
	review.Easy:  "knew it at once",
}

func (st Styles) ratingColor(r review.Rating) Color {
	switch r {
	case review.Again:
		return st.T.Bad
	case review.Hard:
		return st.T.Medium
	case review.Good:
		return st.T.Good
	}
	return st.T.Easy
}

type ratingBox struct {
	slug    string
	lang    string
	keep    bool // keep the solution file as an attempt when rating
	seconds int
	tries   int

	suggest review.Rating
	why     string // "You took 31 min and 2 tries"
	cursor  review.Rating
	preview map[review.Rating]time.Time

	done   bool
	rated  review.Rating // 0 when skipped
	result string        // the line after rating
}

// newRatingBox prepares a rating for slug. After an Accepted, seconds and
// tries describe the solve and keep is true; for d they are zero and the
// suggestion is the last rating (or Good).
func (m *Model) newRatingBox(slug, lang string, seconds, tries int, helped, keep bool) *ratingBox {
	b := &ratingBox{slug: slug, lang: lang, keep: keep, seconds: seconds, tries: tries}
	if keep {
		b.suggest, b.why = review.Suggest(seconds/60, tries, helped, m.problem(slug).Difficulty)
	} else if c, ok := m.o.Backend.Review().Card(slug); ok {
		b.suggest, b.why = c.Last().Rating, "Last time you rated it "+c.Last().Rating.String()
	} else {
		b.suggest, b.why = review.Good, "Rate it as you remember solving it"
	}
	if b.suggest == 0 {
		b.suggest = review.Good
	}
	b.cursor = b.suggest
	b.preview = m.o.Backend.Review().Preview(slug, m.o.Now())
	return b
}

// rate saves the rating; it returns the flash line.
func (b *ratingBox) rate(m *Model, r review.Rating) string {
	n := 0
	if b.keep {
		if k, err := m.o.Backend.KeepAttempt(b.slug, b.lang); err == nil {
			n = k
		}
	}
	now := m.o.Now()
	c, err := m.o.Backend.Review().Rate(b.slug, r, now, review.Log{Seconds: b.seconds, Tries: b.tries, Lang: b.lang, Attempt: n})
	b.done, b.rated = true, r
	if err != nil {
		b.result = "Could not save the rating: " + err.Error()
		return b.result
	}
	parts := []string{"Saved to Review under " + m.patternLabel(b.slug)}
	if n > 0 {
		parts = append(parts, fmt.Sprintf("your code is kept as attempt %d", n))
	}
	parts = append(parts, "back "+review.Until(c.Due(), now))
	b.result = strings.Join(parts, " · ")
	if m.session != nil && m.session.current() == b.slug {
		m.session.rated = true
	}
	return b.result
}

// key handles a key while the box waits for a rating. handled=false lets
// the card take it.
func (b *ratingBox) key(m *Model, msg tea.KeyMsg) (cmd tea.Cmd, handled bool) {
	if b.done {
		return nil, false
	}
	switch s := msg.String(); s {
	case "1", "2", "3", "4":
		b.rate(m, review.Rating(s[0]-'0'))
		return m.afterRating(), true
	case "left", "h":
		b.cursor = max(b.cursor-1, review.Again)
		return nil, true
	case "right", "l":
		b.cursor = min(b.cursor+1, review.Easy)
		return nil, true
	case "enter":
		b.rate(m, b.cursor)
		return m.afterRating(), true
	case "s":
		b.done = true
		b.result = "Skipped: Review is unchanged"
		return nil, true
	}
	return nil, false
}

// view draws the box w columns wide.
func (b *ratingBox) view(m *Model, w int) []string {
	st := m.st
	if b.done {
		if b.rated == 0 {
			return []string{st.Muted.Render(b.result)}
		}
		c := st.r.NewStyle().Foreground(st.ratingColor(b.rated)).Bold(true)
		return []string{c.Render("✓ "+b.rated.String()) + st.Muted.Render("  "+ansi.Wordwrap(b.result, w-len(b.rated.String())-4, " "))}
	}
	sc := st.r.NewStyle().Foreground(st.ratingColor(b.suggest)).Bold(true)
	out := []string{
		st.Title.Render("How hard was it for you?"),
		ansi.Wordwrap(st.Muted.Render(b.why+" — that usually means ")+sc.Render(b.suggest.String())+st.Muted.Render("."), w, " "),
		"",
	}
	now := m.o.Now()
	box := func(r review.Rating, bw int) []string {
		col := st.ratingColor(r)
		sel := r == b.cursor
		border := st.T.Faint
		if sel {
			border = col
		}
		inner := bw - 4
		head := st.r.NewStyle().Foreground(col).Bold(true).Render(fmt.Sprintf("%d %s", r, r))
		desc := st.Text.Render(ansi.Truncate(ratingDesc[r], inner, "…"))
		when := "↻ " + review.Until(b.preview[r], now)
		whenS := st.Muted.Render(ansi.Truncate(when, inner, "…"))
		if sel {
			whenS = st.Bold.Render(ansi.Truncate(when, inner, "…"))
		}
		bs := st.r.NewStyle().Border(edgeBorder).BorderForeground(border).Padding(0, 1).Width(bw - 2)
		if sel {
			bs = bs.Background(st.T.Highlight)
		}
		return strings.Split(bs.Render(head+"\n"+desc+"\n\n"+whenS), "\n")
	}
	const gap = 2
	switch bw := (w - 3*gap) / 4; {
	case bw >= 18:
		row := box(review.Again, bw)
		for _, r := range review.Ratings[1:] {
			row = besideLines(row, box(r, bw), gap)
		}
		out = append(out, row...)
	case (w-gap)/2 >= 18:
		bw := (w - gap) / 2
		out = append(out, besideLines(box(review.Again, bw), box(review.Hard, bw), gap)...)
		out = append(out, besideLines(box(review.Good, bw), box(review.Easy, bw), gap)...)
	default: // a list
		for _, r := range review.Ratings {
			mark := "  "
			if r == b.cursor {
				mark = st.Accent.Render("▸ ")
			}
			c := st.r.NewStyle().Foreground(st.ratingColor(r)).Bold(true)
			out = append(out, mark+c.Render(fmt.Sprintf("%d %-5s", r, r))+st.Muted.Render(" "+review.Until(b.preview[r], now)))
		}
	}
	return out
}

// hint is the box's keys, for the card's last line.
func (b *ratingBox) hint(st Styles) string {
	if b.done {
		return ""
	}
	return st.Key.Render("1-4") + st.KeyDesc.Render(" rate") + st.Faint.Render(" · ") +
		st.Key.Render("enter") + st.KeyDesc.Render(" "+b.cursor.String()) + st.Faint.Render(" · ") +
		st.Key.Render("s") + st.KeyDesc.Render(" skip") + st.Faint.Render(" · ") +
		st.Key.Render("esc") + st.KeyDesc.Render(" close")
}

// ---- the d card ------------------------------------------------------------------

// rater is the card d opens over any screen: rate a problem solved
// elsewhere, or (from Home) every solved problem not in Review yet.
type rater struct {
	box   *ratingBox
	queue []string // the slugs after this one (Home's d)
	total int
}

func (m *Model) openRater(slug, lang string) {
	m.rater = &rater{box: m.newRatingBox(slug, lang, 0, 0, false, false), total: 1}
}

// openRaterAfterAccepted is the rating card for an Accepted in the split
// view, where the result strip has no room for the box.
func (m *Model) openRaterAfterAccepted(b *ratingBox) {
	m.rater = &rater{box: b, total: 1}
}

// unrated is the solved problems not in Review, most recently solved
// first (the profile's recent list), then by number.
func (m *Model) unrated() []string {
	deck := m.o.Backend.Review()
	seen := map[string]bool{}
	var out []string
	if m.profile != nil && m.profile.Progress != nil {
		for _, r := range m.profile.Progress.Recent {
			if _, ok := deck.Card(r.Slug); !ok && !seen[r.Slug] && m.bySlug[r.Slug].Solved() {
				seen[r.Slug] = true
				out = append(out, r.Slug)
			}
		}
	}
	var rest []string
	for _, p := range m.problems {
		if p.Solved() && !seen[p.Slug] {
			if _, ok := deck.Card(p.Slug); !ok {
				rest = append(rest, p.Slug)
			}
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return m.bySlug[rest[i]].Num() < m.bySlug[rest[j]].Num() })
	return append(out, rest...)
}

func (m *Model) openRateQueue() tea.Cmd {
	q := m.unrated()
	if len(q) == 0 {
		return m.setFlash("Every solved problem is in Review", false)
	}
	m.rater = &rater{box: m.newRatingBox(q[0], m.o.Backend.Lang(q[0]), 0, 0, false, false), queue: q[1:], total: len(q)}
	return nil
}

func (r *rater) key(m *Model, msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "esc" || msg.String() == "q" {
		m.rater = nil
		return nil
	}
	cmd, handled := r.box.key(m, msg)
	if !handled {
		return nil
	}
	if !r.box.done {
		return cmd
	}
	flash := r.box.result
	if len(r.queue) > 0 {
		next := r.queue[0]
		r.queue = r.queue[1:]
		r.box = m.newRatingBox(next, m.o.Backend.Lang(next), 0, 0, false, false)
		return tea.Batch(cmd, m.setFlash(flash, false))
	}
	m.rater = nil
	return tea.Batch(cmd, m.setFlash(flash, false))
}

func (r *rater) view(m *Model) string {
	st := m.st
	cw := min(m.w-4, 96)
	inner := cw - 6
	p := m.problem(r.box.slug)
	title := st.Title.Render(fmt.Sprintf("%s. %s", p.FrontendID, p.Title))
	if r.total > 1 {
		title += st.Muted.Render(fmt.Sprintf("   %d of %d not in Review yet", r.total-len(r.queue), r.total))
	}
	lines := []string{title, st.Muted.Render(m.patternLabel(r.box.slug)), ""}
	lines = append(lines, r.box.view(m, inner)...)
	lines = append(lines, "", r.box.hint(st))
	return st.Card.BorderForeground(st.T.Accent).Width(cw - 2).Render(strings.Join(lines, "\n"))
}

// afterRating moves a review session on once its problem is rated.
func (m *Model) afterRating() tea.Cmd {
	if m.session == nil || !m.session.rated {
		return nil
	}
	return m.sessionNext()
}

// compactView is the box in three lines, for a short card: the question,
// then the four ratings in a row (or the list form when even that is too
// wide).
func (b *ratingBox) compactView(m *Model, w int) []string {
	st := m.st
	if b.done {
		return b.view(m, w)
	}
	now := m.o.Now()
	sc := st.r.NewStyle().Foreground(st.ratingColor(b.suggest)).Bold(true)
	head := st.Title.Render("How hard was it for you?") + st.Muted.Render("  usually ") + sc.Render(b.suggest.String())
	var chips []string
	for _, r := range review.Ratings {
		c := st.r.NewStyle().Foreground(st.ratingColor(r)).Bold(true)
		chip := c.Render(fmt.Sprintf("%d %s", r, r)) + st.Muted.Render(" "+review.Until(b.preview[r], now))
		if r == b.cursor {
			chip = st.Accent.Render("▸") + chip
		} else {
			chip = " " + chip
		}
		chips = append(chips, chip)
	}
	row := strings.Join(chips, "   ")
	if lipgloss.Width(row) > w {
		return append([]string{ansi.Truncate(head, w, "…")}, b.view(m, 0)[3:]...)
	}
	return []string{ansi.Truncate(head, w, "…"), row}
}
