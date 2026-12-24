package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/localrun"
)

// Offline. leet notices it when LeetCode can't be reached (a sync, a
// problem, a judge), says so in a pill at the top, and keeps working:
// saved problems open, r runs the solution on this Mac against the examples
// (with its language's toolchain), and
// s keeps the submit in a queue that is sent once LeetCode answers again
// (the problem's lists show ⧗ meanwhile). Q, or Settings › Queue, shows the
// queue; Settings › Save offline saves the offline lists now.

const (
	probeEvery     = 20 * time.Second // while offline: is LeetCode back?
	queueWatchTick = 5 * time.Second  // while submits wait: what happened to them?
)

const queueNote = "Submits you make offline wait here, oldest first, and go to LeetCode in that order once it can be reached (leet serve sends them even with leet closed). Only LeetCode's Accepted marks a problem solved, and it counts for the day it is judged: a queue sent after midnight lands on the next day's streak."

type offlineState struct {
	on        bool
	probeGen  int
	queued    map[string]bool // slugs with a submit waiting
	watching  bool            // the queue tick is running
	saving    bool
	saveDone  int
	saveTotal int
	saved     app.OfflineReport
	pillX     int // where the header drew the pill (a click opens the queue)
	pillW     int
	toRate    []string // queued submits judged Accepted, waiting for the rating card
}

type probeTickMsg struct{ gen int }
type probeMsg struct {
	gen int
	err error
	res app.SyncResult
}
type queueTickMsg struct{}
type queueMsg struct {
	items []app.Queued
	res   []app.QueueResult
}
type saveProgressMsg struct{ done, total int }
type savedOfflineMsg struct {
	rep app.OfflineReport
	err error
}

// noteNet looks at an error from LeetCode: the network's turns the pill on.
func (m *Model) noteNet(err error) tea.Cmd {
	if app.IsOffline(err) {
		return m.setOffline(true)
	}
	return nil
}

// setOffline switches the offline state.
func (m *Model) setOffline(on bool) tea.Cmd {
	o := &m.off
	if o.on == on {
		return nil
	}
	o.on = on
	o.probeGen++
	if on {
		return m.probeLater()
	}
	// Back: send what waits now.
	m.o.Backend.KickQueue()
	n := len(o.queued)
	if n == 0 {
		return m.setFlash("Back online", false)
	}
	return tea.Batch(m.setFlash("Back online · sending "+plural(n, "queued submit")+" to LeetCode", false), m.watchQueue())
}

func (m *Model) probeLater() tea.Cmd {
	if m.o.NoFetch {
		return nil
	}
	gen := m.off.probeGen
	return tea.Tick(probeEvery, func(time.Time) tea.Msg { return probeTickMsg{gen} })
}

// probe asks LeetCode for the latest submissions: an answer means it's back.
func (m *Model) probe(gen int) tea.Cmd {
	if gen != m.off.probeGen || !m.off.on {
		return nil
	}
	b, ctx := m.o.Backend, m.ctx
	return func() tea.Msg {
		res, err := b.Sync(ctx)
		return probeMsg{gen: gen, err: err, res: res}
	}
}

func (m *Model) probeUpdate(msg probeMsg) tea.Cmd {
	if msg.gen != m.off.probeGen || !m.off.on {
		return nil
	}
	if msg.err != nil {
		return m.probeLater()
	}
	cmd := m.setOffline(false)
	return tea.Batch(cmd, m.syncUpdate(syncMsg{res: msg.res, gen: -1}))
}

// refreshQueue marks the problems with a submit waiting.
func (m *Model) refreshQueue(items []app.Queued) {
	set := map[string]bool{}
	for _, it := range items {
		set[it.Slug] = true
	}
	same := len(set) == len(m.off.queued)
	for k := range set {
		if !m.off.queued[k] {
			same = false
		}
	}
	m.off.queued = set
	if same {
		return
	}
	for i := range m.problems {
		p := &m.problems[i]
		if p.Queued != set[p.Slug] {
			p.Queued = set[p.Slug]
			m.bySlug[p.Slug] = *p
		}
	}
	for _, c := range m.curated {
		c.rebuild()
	}
	m.starred.rebuild()
	m.all.rebuild()
}

// watchQueue keeps an eye on the queue while it has items: what LeetCode
// said shows as a toast.
func (m *Model) watchQueue() tea.Cmd {
	if m.off.watching || m.o.NoFetch {
		return nil
	}
	m.off.watching = true
	return tea.Tick(queueWatchTick, func(time.Time) tea.Msg { return queueTickMsg{} })
}

func (m *Model) readQueue() tea.Cmd {
	b := m.o.Backend
	return func() tea.Msg { return queueMsg{items: b.Queue(), res: b.TakeQueueResults()} }
}

func (m *Model) queueUpdate(msg queueMsg) tea.Cmd {
	m.refreshQueue(msg.items)
	if m.queue != nil {
		m.queue.items = msg.items
		m.queue.clamp()
	}
	var cmds []tea.Cmd
	if len(msg.res) > 0 {
		cmds = append(cmds, m.setOffline(false), m.setFlash(queueToast(msg.res, m.problem), !anyAccepted(msg.res)))
		for _, r := range msg.res {
			if r.Accepted {
				slug := r.Item.Slug
				cmds = append(cmds, func() tea.Msg { return solvedMsg{slug} })
				if !slices.Contains(m.off.toRate, slug) {
					m.off.toRate = append(m.off.toRate, slug)
				}
			}
		}
	}
	if len(msg.items) > 0 {
		cmds = append(cmds, m.watchQueue())
	}
	return tea.Batch(cmds...)
}

// rateQueued opens the rating card for queued submits LeetCode accepted,
// as an Accepted in leet does, once nothing else has the keys: never over
// typing, the editor or another card. A card already open takes them after
// its own.
func (m *Model) rateQueued() {
	q := m.off.toRate
	if len(q) == 0 {
		return
	}
	if m.rater != nil {
		for _, s := range q {
			if s != m.rater.box.slug && !slices.Contains(m.rater.queue, s) {
				m.rater.queue = append(m.rater.queue, s)
				m.rater.total++
			}
		}
		m.off.toRate = nil
		return
	}
	if m.typing() || m.covered() || m.settingsShown() || (m.prob != nil && (m.prob.modal != modalNone || m.prob.viz != nil)) {
		return
	}
	m.off.toRate = nil
	m.rater = &rater{box: m.newRatingBox(q[0], m.o.Backend.Lang(q[0]), 0, 0, false, false), queue: q[1:], total: len(q)}
}

func anyAccepted(rs []app.QueueResult) bool {
	for _, r := range rs {
		if r.Accepted {
			return true
		}
	}
	return false
}

// queueToast says what LeetCode made of queued submits.
func queueToast(rs []app.QueueResult, problem func(string) leetcode.Problem) string {
	title := func(r app.QueueResult) string {
		if r.Item.Title != "" {
			return r.Item.Title
		}
		return problem(r.Item.Slug).Title
	}
	if len(rs) == 1 {
		r := rs[0]
		mark := "✗"
		if r.Accepted {
			mark = "✓"
		}
		s := fmt.Sprintf("%s Queued submit judged: %s — %s", mark, title(r), r.Status)
		if !r.Accepted && r.Passed != "" {
			s += " (" + r.Passed + ")"
		}
		return s
	}
	ac := 0
	var not []string
	for _, r := range rs {
		if r.Accepted {
			ac++
		} else {
			not = append(not, title(r)+": "+r.Status)
		}
	}
	s := fmt.Sprintf("Sent %d queued submits: %d Accepted", len(rs), ac)
	if len(not) > 0 {
		s += " · " + strings.Join(not, " · ")
	}
	return s
}

// ---- the pill ----------------------------------------------------------------

// offlinePill is the header's "Offline" notice, in at most w columns.
func (m *Model) offlinePill(w int) string {
	if !m.off.on {
		return ""
	}
	st := m.st
	pill := st.r.NewStyle().Background(st.T.Highlight).Foreground(st.T.Text).Bold(true)
	n := len(m.off.queued)
	long := " ☁ Offline — your work is saved and will sync "
	if n > 0 {
		long = " ☁ Offline — " + plural(n, "submit") + " queued, sent when you're back "
	}
	short := " ☁ Offline "
	if n > 0 {
		short = fmt.Sprintf(" ☁ Offline ⧗%d ", n)
	}
	switch {
	case lipgloss.Width(long) <= w:
		return pill.Render(long)
	case lipgloss.Width(short) <= w:
		return pill.Render(short)
	}
	return ""
}

// ---- judging offline -----------------------------------------------------------

// runLocal is r while offline: the examples, on this Mac.
func (p *problemView) runLocal(code, input string) tea.Cmd {
	q, lang, b := p.q, p.lang, p.m.o.Backend
	if !localrun.Supports(lang) {
		return p.m.setFlash("Offline, r runs "+localrun.Names()+" on this Mac; this is "+leetcode.LangBySlug(lang).Name+" · s still queues the submit", false)
	}
	c := p.startJudge(leetcode.KindRun, func(ctx context.Context) (leetcode.Verdict, error) {
		v, err := b.RunLocal(ctx, q, lang, code, input)
		if err != nil && !app.IsOffline(err) {
			// This Mac couldn't run it: say why, not "can't reach LeetCode".
			return leetcode.Verdict{Kind: leetcode.KindRun, Local: true, Lang: leetcode.LangBySlug(lang).Name,
				StatusCode: leetcode.StatusRuntimeError, Status: "Runtime Error", Error: "Couldn't run it here: " + err.Error()}, nil
		}
		return v, err
	})
	p.verdict.input = input
	return c
}

// queueSubmit is s while offline: the code as it is now waits for LeetCode.
func (p *problemView) queueSubmit(code string) tea.Cmd {
	it, err := p.m.o.Backend.Enqueue(p.q, p.lang, code)
	if err != nil {
		return p.m.setFlash("Couldn't queue the submit: "+err.Error(), true)
	}
	_ = it
	m := p.m
	m.refreshQueue(m.o.Backend.Queue())
	n := len(m.off.queued)
	text := "⧗ Queued: LeetCode judges it when leet can reach it"
	if n > 1 {
		text = fmt.Sprintf("⧗ Queued (%d waiting): LeetCode judges them in order when leet can reach it", n)
	}
	return tea.Batch(m.setFlash(text+" · Q shows the queue", false), m.watchQueue())
}

// offlineVerdict turns a judge that found no network into what offline
// does instead: a local run, or a queued submit. ok is false when the
// error is something else.
func (p *problemView) offlineVerdict(msg verdictMsg) (tea.Cmd, bool) {
	v := p.verdict
	if v == nil || msg.err == nil || !app.IsOffline(msg.err) || v.kind == leetcode.KindSubmit && p.q == nil {
		return nil, false
	}
	on := p.m.setOffline(true)
	code, err := p.m.o.Backend.ReadSolution(p.slug, p.lang)
	if err != nil {
		return nil, false
	}
	if v.kind == leetcode.KindRun {
		if p.lang != "python3" && p.lang != "python" {
			return nil, false // the offline card says what happened
		}
		return tea.Batch(on, p.runLocal(code, v.input)), true
	}
	p.hideVerdict()
	return tea.Batch(on, p.queueSubmit(code)), true
}

// hideVerdict closes the card (or the split view's strip).
func (p *problemView) hideVerdict() {
	if p.splitShown() {
		p.split.result = false
		p.layout()
	}
	if p.modal == modalVerdict {
		p.modal = modalNone
	}
	p.verdict = nil
}

// ---- Settings › Save offline ------------------------------------------------

func (m *Model) saveOffline() tea.Cmd {
	o := &m.off
	if o.saving {
		return nil
	}
	o.saving, o.saveDone, o.saveTotal = true, 0, 0
	ch := make(chan tea.Msg, 16)
	b, ctx := m.o.Backend, m.ctx
	go func() {
		rep, err := b.SaveOffline(ctx, func(done, total int) {
			select {
			case ch <- saveProgressMsg{done, total}:
			default: // the page only needs the latest
			}
		})
		ch <- savedOfflineMsg{rep, err}
		close(ch)
	}()
	return tea.Batch(waitFor(ch), m.startSpin())
}

func (m *Model) saveUpdate(msg tea.Msg) tea.Cmd {
	o := &m.off
	switch msg := msg.(type) {
	case saveProgressMsg:
		o.saveDone, o.saveTotal = msg.done, msg.total
	case savedOfflineMsg:
		o.saving = false
		if msg.err != nil {
			if errors.Is(msg.err, app.ErrSaving) {
				return m.setFlash("leet is already saving for offline (leet serve does it daily)", false)
			}
			return tea.Batch(m.noteNet(msg.err), m.setFlash("Couldn't save for offline: "+msg.err.Error(), true))
		}
		o.saved = msg.rep
		return m.setFlash("Saved for offline: "+msg.rep.Summary(), false)
	}
	return nil
}

func (m *Model) offlineValue(sel bool) string {
	st := m.st
	o := &m.off
	if o.saving {
		prog := "saving…"
		if o.saveTotal > 0 {
			prog = fmt.Sprintf("saving %d / %d…", o.saveDone, o.saveTotal)
		}
		return m.spin.View() + " " + st.Muted.Render(prog)
	}
	key := ""
	if sel {
		key = "  " + st.Key.Render("enter") + st.KeyDesc.Render(" saves now")
	}
	r := o.saved
	if r.At.IsZero() {
		r = m.o.Backend.OfflineInfo()
		o.saved = r
	}
	if r.At.IsZero() {
		return st.Faint.Render("○ ") + st.Muted.Render("nothing saved yet") + key
	}
	return st.Good.Render("● ") + st.Text.Render(fmt.Sprintf("%d problems", r.Ready())) + st.Faint.Render(" · ") +
		st.Muted.Render(app.HumanBytes(r.Bytes)+" · "+ago(m.o.Now(), r.At)) + key
}

func (m *Model) offlineNote() string {
	return "Saves NeetCode 150, Blind 75, your starred lists, the problems you have code for and your Review deck (offline_lists in config.toml): statements, examples, hints, templates, images and NeetCode's write-ups, so they open with no network. leet serve does it every day; leet sync --offline does it from a terminal."
}

func (m *Model) queueValue(sel bool) string {
	st := m.st
	n := len(m.off.queued)
	key := ""
	if sel {
		key = "  " + st.Key.Render("enter") + st.KeyDesc.Render(" shows it")
	}
	if n == 0 {
		return st.Faint.Render("○ ") + st.Muted.Render("no submits waiting") + key
	}
	return st.Medium.Render("⧗ ") + st.Text.Render(plural(n, "submit")+" waiting") + key
}

// ---- the queue view (Q) ----------------------------------------------------------

type queueView struct {
	items  []app.Queued
	cursor int
	hits   hits // the rows, over the body as last drawn
}

func (q *queueView) clamp() { q.cursor = min(max(q.cursor, 0), max(len(q.items)-1, 0)) }

func (m *Model) openQueue() {
	m.queue = &queueView{items: m.o.Backend.Queue()}
	m.refreshQueue(m.queue.items)
}

func (m *Model) queueKey(msg tea.KeyMsg) tea.Cmd {
	q := m.queue
	switch msg.String() {
	case "esc", "q", "Q", "enter":
		if msg.String() == "enter" && len(q.items) > 0 {
			slug := q.items[q.cursor].Slug
			m.queue = nil
			return m.openProblem(slug, "Queue")
		}
		m.queue = nil
	case "up", "k":
		q.cursor--
		q.clamp()
	case "down", "j":
		q.cursor++
		q.clamp()
	case "x", "d", "delete", "backspace":
		if len(q.items) == 0 {
			return nil
		}
		it := q.items[q.cursor]
		if err := m.o.Backend.CancelQueued(it.ID); err != nil {
			return m.setFlash("Couldn't cancel it: "+err.Error(), true)
		}
		q.items = m.o.Backend.Queue()
		q.clamp()
		m.refreshQueue(q.items)
		return m.setFlash("Cancelled the queued submit of "+it.Title+" (your file is unchanged)", false)
	}
	return nil
}

func (m *Model) queueCard(h int) string {
	st := m.st
	q := m.queue
	cw := min(m.w-4, 84)
	iw := cw - 6
	lines := []string{st.Title.Render("Queued submits")}
	state := "LeetCode is reachable: they go in a moment."
	switch {
	case m.off.on:
		state = "Offline: they go once leet can reach LeetCode."
	case !m.o.Backend.SignedIn():
		state = "Sign in to LeetCode and they go."
	case len(q.items) == 0:
		state = "LeetCode is reachable."
	}
	lines = append(lines, st.Muted.Render(ansi.Truncate(state, iw, "…")), "")
	if len(q.items) == 0 {
		lines = append(lines, st.Faint.Render("Nothing waiting. ")+st.Muted.Render("s while offline puts a submit here."))
	}
	room := max(h-12, 3)
	first := min(max(q.cursor-room/2, 0), max(len(q.items)-room, 0))
	var rows hits
	for i := first; i < min(len(q.items), first+room); i++ {
		// Inside the card's border and padding.
		rows.click(3, 2+len(lines), iw, 1, func() tea.Cmd { q.cursor = i; return m.queueKey(tea.KeyMsg{Type: tea.KeyEnter}) })
		it := q.items[i]
		bar := "  "
		title := st.Text.Render(it.Title)
		if i == q.cursor {
			bar = st.Accent.Render("▌ ")
			title = st.Bold.Render(it.Title)
		}
		when := it.At.Local().Format("Jan 2 3:04 PM")
		if !it.SentAt.IsZero() {
			when = "sending now"
		}
		row := bar + st.Medium.Render("⧗ ") + st.Muted.Render(fmt.Sprintf("%d  ", i+1)) + title + st.Faint.Render(" · ") +
			st.Muted.Render(leetcode.LangBySlug(it.Lang).Name+" · "+when)
		lines = append(lines, ansi.Truncate(row, iw, "…"))
	}
	lines = append(lines, "")
	for _, l := range strings.Split(ansi.Wordwrap("They go in this order. Only LeetCode's Accepted marks a problem solved, on the day it is judged: sent after midnight, it counts for the next day.", iw, " "), "\n") {
		lines = append(lines, st.Faint.Render(l))
	}
	keys := st.Key.Render("enter") + st.KeyDesc.Render(" open") + st.Faint.Render(" · ") +
		st.Key.Render("x") + st.KeyDesc.Render(" cancel one") + st.Faint.Render(" · ") +
		st.Key.Render("esc") + st.KeyDesc.Render(" close")
	lines = append(lines, "", ansi.Truncate(keys, iw, "…"))
	card := st.Card.BorderForeground(st.T.Medium).Padding(1, 2).Width(cw - 2).Render(strings.Join(lines, "\n"))
	q.hits = onCard(rows, card, m.w, h)
	return card
}
