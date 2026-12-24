package tui

import (
	"errors"
	"fmt"
	"image"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
)

// The result card. Every outcome lands in one of seven states, each with
// its own badge and colour:
//
//	Accepted          green check    testcases, runtime and memory, list progress
//	Wrong Answer      red X          input, your output, the expected output
//	Runtime/Compile   purple bolt    the error, your code around the line
//	Time/Memory/Output limit  amber hourglass
//	Can't reach LeetCode      blue cloud     code saved, retrying with backoff
//	Signed out        gold padlock   how to sign in again
//
// No raw Go error ever shows; LeetCode's own error text does (it is about
// the user's code).

type resultState int

const (
	rsJudging resultState = iota
	rsAccepted
	rsWrong
	rsError
	rsLimit
	rsOffline
	rsSignedOut
)

// verdictView is the card that shows judging, then the result.
type verdictView struct {
	m       *Model
	kind    leetcode.Kind
	judging bool
	started time.Time
	v       *leetcode.Verdict
	err     error
	input   string
	split   bool   // shown in the split view's strip
	note    string // e.g. the advent bulb this Accepted lit

	state    resultState
	frame    int // animation frame (tickFrames: at rest)
	rt, mem  progress.Model
	vp       viewport.Model
	w, h     int
	retryIn  int // seconds to the next automatic retry (offline)
	retryGen int // which countdown the ticks belong to
	attempt  int // retries so far (backoff)

	rate *ratingBox // "How hard was it for you?" after an Accepted submit
	// where card put the rating box, in its lines (y -1: not drawn), and
	// where body put it in its own
	rateX, rateY, rateLine int
	hits                   hits       // the ratings and keys, as last drawn
	dist                   *distState // the runtime and memory charts after an Accepted submit
}

type verdictMsg struct {
	v   leetcode.Verdict
	err error
}

type tickInMsg struct{ at time.Time }

// retryTickMsg counts the offline card down; retryNowMsg judges again.
type retryTickMsg struct{ gen int }
type retryNowMsg struct{ kind leetcode.Kind }

const tickFrames = 14

// retryDelays is the backoff for automatic retries, in seconds.
var retryDelays = []int{5, 10, 20, 40, 60}

func newVerdictView(m *Model, kind leetcode.Kind) *verdictView {
	v := &verdictView{m: m, kind: kind, judging: true, started: m.o.Now()}
	mk := func(c Color) progress.Model {
		return progress.New(
			progress.WithSolidFill(m.st.Hex(c)),
			progress.WithoutPercentage(),
			progress.WithColorProfile(m.o.Renderer.ColorProfile()),
			progress.WithWidth(14),
		)
	}
	v.rt, v.mem = mk(m.st.T.Good), mk(m.st.T.Good)
	v.rt.Empty, v.mem.Empty = '━', '━'
	v.rt.Full, v.mem.Full = '━', '━'
	v.rt.EmptyColor, v.mem.EmptyColor = m.st.Hex(m.st.T.Faint), m.st.Hex(m.st.T.Faint)
	v.vp = viewport.New(40, 10)
	return v
}

func (v *verdictView) cardWidth() int {
	if v.dist != nil && v.state == rsAccepted && !v.judging {
		return max(min(v.w-6, 86), 40) // room for two charts of 16 bars
	}
	return max(min(v.w-6, 80), 40)
}

func (v *verdictView) resize(w, h int) {
	v.w, v.h = w, h
}

func (v *verdictView) tick() tea.Cmd {
	return tea.Tick(35*time.Millisecond, func(t time.Time) tea.Msg { return tickInMsg{t} })
}

func pct(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p / 100
}

// classify puts a result (or an error) in one of the states.
func classify(res *leetcode.Verdict, err error) resultState {
	if err != nil {
		var se *app.SignInError
		if errors.As(err, &se) || errors.Is(err, leetcode.ErrSignedOut) || errors.Is(err, leetcode.ErrRejected) {
			return rsSignedOut
		}
		var he *leetcode.HTTPError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			return rsSignedOut
		}
		return rsOffline
	}
	switch res.StatusCode {
	case leetcode.StatusAccepted:
		return rsAccepted
	case leetcode.StatusWrongAnswer:
		return rsWrong
	case leetcode.StatusRuntimeError, leetcode.StatusCompileError:
		return rsError
	case leetcode.StatusTimeLimit, leetcode.StatusMemoryLimit, leetcode.StatusOutputLimit:
		return rsLimit
	}
	if res.Accepted {
		return rsAccepted
	}
	return rsOffline // the judge's own trouble (internal error, judge timeout, ...)
}

// finish shows a result; it returns the commands that animate it in.
func (v *verdictView) finish(res *leetcode.Verdict, err error) tea.Cmd {
	v.judging = false
	v.v, v.err = res, err
	v.state = classify(res, err)
	v.frame = 0
	var cmds []tea.Cmd
	if v.state == rsOffline {
		v.retryGen++
		v.retryIn = retryDelays[min(v.attempt, len(retryDelays)-1)]
		cmds = append(cmds, v.retryTick())
	}
	if !v.m.anim {
		v.frame = tickFrames
		return tea.Batch(cmds...)
	}
	cmds = append(cmds, v.tick())
	if res != nil && res.Kind == leetcode.KindSubmit && v.state == rsAccepted {
		cmds = append(cmds, v.rt.SetPercent(pct(res.RuntimePercentile)), v.mem.SetPercent(pct(res.MemoryPercentile)))
	}
	return tea.Batch(cmds...)
}

func (v *verdictView) retryTick() tea.Cmd {
	gen := v.retryGen
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return retryTickMsg{gen} })
}

// update returns solved=true when an Accepted submission arrives.
func (v *verdictView) update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case verdictMsg:
		if msg.err != nil {
			return v.finish(nil, msg.err), false
		}
		res := msg.v
		if res.Kind == leetcode.KindSubmit && res.Accepted {
			v.note = v.m.adventAccepted()
		}
		cmd := v.finish(&res, nil)
		if res.Kind == leetcode.KindSubmit && res.Accepted && res.SubmissionID != "" {
			v.dist = newDist(res.SubmissionID)
			cmd = tea.Batch(cmd, fetchDist(v.m.o.Backend, res.SubmissionID))
		}
		return cmd, res.Kind == leetcode.KindSubmit && res.Accepted
	case distMsg:
		if v.dist != nil && msg.id == v.dist.id {
			v.dist.loading = false
			v.dist.stats, v.dist.err = msg.stats, msg.err
		}
		return nil, false
	case tickInMsg:
		if v.frame < tickFrames {
			v.frame++
			return v.tick(), false
		}
	case retryTickMsg:
		if msg.gen != v.retryGen || v.state != rsOffline || v.judging {
			return nil, false
		}
		if v.retryIn--; v.retryIn <= 0 {
			kind := v.kind
			return func() tea.Msg { return retryNowMsg{kind} }, false
		}
		return v.retryTick(), false
	case progress.FrameMsg:
		var c1, c2 tea.Cmd
		var pm tea.Model
		pm, c1 = v.rt.Update(msg)
		v.rt = pm.(progress.Model)
		pm, c2 = v.mem.Update(msg)
		v.mem = pm.(progress.Model)
		return tea.Batch(c1, c2), false
	}
	return nil, false
}

// failingInput is the input a Wrong Answer failed on, in the custom input
// format (one argument per line).
func (v *verdictView) failingInput() string {
	if v.v == nil {
		return ""
	}
	if v.v.Kind == leetcode.KindRun {
		for _, c := range v.v.Cases {
			if !c.Pass {
				return c.Input
			}
		}
	}
	return v.v.Input
}

// stopRetry is esc on the offline card: no more automatic retries.
func (v *verdictView) stopRetry() { v.retryGen++; v.retryIn = 0 }

func (v *verdictView) handleKey(msg tea.KeyMsg) tea.Cmd {
	var cmd tea.Cmd
	v.vp, cmd = v.vp.Update(msg)
	return cmd
}

// ---- the parts of a card --------------------------------------------------------

func (v *verdictView) stateColor() Color {
	t := v.m.st.T
	switch v.state {
	case rsAccepted:
		return t.Good
	case rsWrong:
		return t.Bad
	case rsError: // purple, leaning a little to the theme's text
		return Color{Light: mix("#8A4FB8", t.Text.Light, 0.15), Dark: mix("#BE82E8", t.Text.Dark, 0.15)}
	case rsLimit, rsSignedOut:
		return t.Medium
	case rsOffline: // blue
		return Color{Light: mix("#3F6CC4", t.Text.Light, 0.15), Dark: mix("#7FA4EC", t.Text.Dark, 0.15)}
	}
	return t.Accent
}

// badgeArt is the pixel coin for a state in kitty terminals (28×32 art
// pixels in the badge's 18×9 cells). The other states keep the drawn coin.
var badgeArt = map[resultState]string{rsAccepted: "badge_accepted.png", rsWrong: "badge_wrong.png", rsLimit: "badge_limit.png"}

var stateGlyph = map[resultState]string{rsAccepted: "check", rsWrong: "x", rsError: "bolt", rsLimit: "glass", rsOffline: "cloud", rsSignedOut: "lock"}
var stateMark = map[resultState]string{rsAccepted: "✓", rsWrong: "✗", rsError: "ϟ", rsLimit: "⧗", rsOffline: "☁", rsSignedOut: "⚿"}

// badge is the coin for the state at the current frame: it pops in small,
// overshoots a little brighter, settles; Accepted's glint twinkles twice.
func (v *verdictView) badge() []string {
	if name, ok := badgeArt[v.state]; ok && v.m.kittyArt() {
		// Ghostty and kitty: the hand-drawn coin, still (no pop, no glint).
		id := artBadgeID + uint32(v.state)
		v.m.sendArt(id, name, 28, 32, func() image.Image { return artPNG(name) }, 18, 9)
		return artLines(id, 18, 9)
	}
	c := rgb(v.m.st.Hex(v.stateColor()))
	base := c3(c[0], c[1], c[2])
	size, bright := 18, 0.0
	switch {
	case v.frame == 0:
		size = 10
	case v.frame == 1:
		size = 14
	case v.frame == 2:
		bright = 0.3
	case v.frame == 3:
		bright = 0.12
	}
	sparkle := v.state == rsAccepted && (v.frame >= 11 || v.frame == 4 || v.frame == 5 || v.frame == 8 || v.frame == 9)
	return badgeLines(medallion(base, stateGlyph[v.state], size, bright, sparkle), 18, 9, v.m.o.Renderer.ColorProfile())
}

func (v *verdictView) title() string {
	r := v.v
	switch v.state {
	case rsAccepted:
		if r.Kind == leetcode.KindRun && r.Local && slices.ContainsFunc(r.Cases, func(c leetcode.Case) bool { return c.Expected == "" }) {
			return "Ran on your Mac"
		}
		if r.Kind == leetcode.KindRun {
			return "Samples passed"
		}
		return "Accepted"
	case rsWrong:
		return "Wrong Answer"
	case rsError:
		if r.StatusCode == leetcode.StatusCompileError {
			return "Compile Error"
		}
		return "Runtime Error"
	case rsLimit:
		switch r.StatusCode {
		case leetcode.StatusMemoryLimit:
			return "Memory Limit Exceeded"
		case leetcode.StatusOutputLimit:
			return "Output Limit Exceeded"
		}
		return "Time Limit Exceeded"
	case rsOffline:
		if v.err == nil {
			return "LeetCode's judge had a problem"
		}
		return "Can't reach LeetCode"
	case rsSignedOut:
		if !v.m.o.Backend.SignedIn() && v.m.o.Backend.SignInSource() == "" {
			return "Not signed in"
		}
		return "Signed out"
	}
	return ""
}

func (v *verdictView) field(label, value string, width int, style lipgloss.Style) string {
	st := v.m.st
	lw := max(10, len(label)+2)
	value = strings.TrimRight(value, "\n")
	if value == "" {
		return st.Muted.Render(fmt.Sprintf("%-*s", lw, label)) + st.Faint.Render("(empty)")
	}
	value = summarizeInput(value, max(width-lw, 10))
	wrapped := ansi.Hardwrap(value, max(width-lw, 10), true)
	lines := strings.Split(wrapped, "\n")
	if len(lines) > 12 {
		lines = append(lines[:12], "…")
	}
	out := ""
	for i, l := range lines {
		lab := strings.Repeat(" ", lw)
		if i == 0 {
			lab = st.Muted.Render(fmt.Sprintf("%-*s", lw, label))
		}
		if i > 0 {
			out += "\n"
		}
		out += lab + style.Render(l)
	}
	return out
}

var numRe = regexp.MustCompile(`-?\d+(\.\d+)?`)

// summarizeInput shortens huge inputs line by line: the start of the line
// and how many numbers it holds ("[0,1,2, … ]  (100k numbers)").
func summarizeInput(s string, w int) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if len(l) <= max(w*3, 240) {
			continue
		}
		n := len(numRe.FindAllStringIndex(l, -1))
		count := fmt.Sprintf("(%d numbers)", n)
		switch {
		case n >= 1_000_000:
			count = fmt.Sprintf("(%.1fM numbers)", float64(n)/1e6)
		case n >= 1000:
			count = fmt.Sprintf("(%dk numbers)", n/1000)
		case n == 0:
			count = fmt.Sprintf("(%d characters)", len(l))
		}
		head := ansi.Truncate(l, max(w-len(count)-6, 12), "")
		closer := ""
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			closer = "]"
		}
		lines[i] = head + " … " + closer + "  " + count
	}
	return strings.Join(lines, "\n")
}

var errLineRe = regexp.MustCompile(`(?i)\bline (\d+)(?:\s*:\s*char\s*(\d+))?`)

// codeAround is the user's file around the line the error names: the line
// before and after, the line itself highlighted, and ^^^ under the place
// when the error gives a column.
func (v *verdictView) codeAround(errText string, inner int) string {
	m := errLineRe.FindStringSubmatch(errText)
	if m == nil || v.m.prob == nil {
		return ""
	}
	var line, col int
	fmt.Sscan(m[1], &line)
	if m[2] != "" {
		fmt.Sscan(m[2], &col)
	}
	code, err := v.m.o.Backend.ReadSolution(v.m.prob.slug, v.m.prob.lang)
	if err != nil {
		return ""
	}
	src := strings.Split(strings.ReplaceAll(code, "\t", "    "), "\n")
	if line < 1 || line > len(src) {
		return ""
	}
	st := v.m.st
	bg := dimmed(st.T, v.stateColor(), 0.30)
	accent := st.r.NewStyle().Foreground(v.stateColor())
	lo, hi := max(line-1, 1), min(line+1, len(src))
	// Take off the indent the shown lines share.
	cut := -1
	for n := lo; n <= hi; n++ {
		if s := src[n-1]; strings.TrimSpace(s) != "" {
			ind := len(s) - len(strings.TrimLeft(s, " "))
			if cut < 0 || ind < cut {
				cut = ind
			}
		}
	}
	cut = max(cut, 0)
	w := inner - 6
	var out []string
	for n := lo; n <= hi; n++ {
		s := src[n-1]
		if len(s) >= cut {
			s = s[cut:]
		}
		text := ansi.Truncate(s, w, "…")
		gutter := fmt.Sprintf("%3d │ ", n)
		if n == line {
			pad := strings.Repeat(" ", max(w-ansi.StringWidth(text), 0))
			out = append(out, st.Muted.Background(bg).Render(gutter)+st.Text.Background(bg).Render(text+pad))
			if c := col - 1 - cut; col > 0 && c >= 0 && c < len(s) {
				out = append(out, st.Muted.Render("    │ ")+strings.Repeat(" ", c)+accent.Render(strings.Repeat("^", tokenAt(s, c))))
			}
			continue
		}
		out = append(out, st.Muted.Render(gutter)+st.Text.Render(text))
	}
	return strings.Join(out, "\n")
}

// tokenAt is how long the expression starting at i is: up to a space or
// separator outside brackets.
func tokenAt(s string, i int) int {
	depth := 0
	j := i
	for ; j < len(s); j++ {
		switch c := s[j]; c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return max(j-i, 1)
			}
			depth--
		case ' ', ',', ';', ':':
			if depth == 0 {
				return max(j-i, 1)
			}
		}
	}
	return max(j-i, 1)
}

// listLine is "6/9 in Arrays & Hashing · n next: Top K Frequent" when the
// problem was opened from a curated list, cut to w so a long title never
// wraps into the badge beside it.
func (v *verdictView) listLine(w int) string {
	p := v.m.prob
	if p == nil {
		return ""
	}
	done, total, group, next, _ := v.m.listNext(p.slug, p.crumb)
	if total == 0 {
		return ""
	}
	st := v.m.st
	out := st.Muted.Render(fmt.Sprintf("%d/%d in %s", done, total, group))
	if next != "" {
		out += st.Muted.Render(" · ") + st.r.NewStyle().Foreground(v.stateColor()).Render("n") + st.Muted.Render(" next: "+v.m.problem(next).Title)
	} else if done == total {
		out += st.Muted.Render(" · all done")
	}
	return ansi.Truncate(out, max(w, 1), "…")
}

// listNext finds the list section the crumb names ("NeetCode 150 › Two
// Pointers"): how many are solved (counting slug), and the next unsolved
// problem after slug in it (then in the sections after) with its crumb.
func (m *Model) listNext(slug, crumb string) (done, total int, group, next, nextCrumb string) {
	if done, total, group, next, nextCrumb = m.curatedNext(slug, crumb); total > 0 {
		return
	}
	// Otherwise the playlist it came from ("Depth-First Search · Easy").
	if done, total, group, next = m.playlistNext(slug); total > 0 {
		nextCrumb = m.playlist.Name
	}
	return
}

func (m *Model) curatedNext(slug, crumb string) (done, total int, group, next, nextCrumb string) {
	for _, l := range lists.All() {
		if !strings.HasPrefix(crumb, l.Name+" › ") {
			continue
		}
		name := strings.TrimPrefix(crumb, l.Name+" › ")
		for gi, g := range l.Groups {
			if g.Name != name {
				continue
			}
			at := -1
			for i, s := range g.Slugs {
				if s == slug {
					at = i
				}
				if s == slug || m.bySlug[s].Solved() {
					done++
				}
			}
			if at < 0 {
				return 0, 0, "", "", ""
			}
			total, group = len(g.Slugs), g.Name
			for i := 1; i < len(g.Slugs); i++ {
				s := g.Slugs[(at+i)%len(g.Slugs)]
				if !m.bySlug[s].Solved() && s != slug {
					return done, total, group, s, crumb
				}
			}
			for _, g2 := range l.Groups[gi+1:] {
				for _, s := range g2.Slugs {
					if !m.bySlug[s].Solved() && s != slug {
						return done, total, group, s, l.Name + " › " + g2.Name
					}
				}
			}
			return done, total, group, "", ""
		}
	}
	return 0, 0, "", "", ""
}

// beats is "beats 87.3%", counting up while the card comes in.
func (v *verdictView) beats(p *float64) string {
	st := v.m.st
	if p == nil {
		return st.Faint.Render("no percentile")
	}
	f := min(1, float64(v.frame)/10)
	return st.Muted.Render("beats ") + st.Bold.Render(fmt.Sprintf("%.1f%%", *p*f))
}

// offlineReason says why LeetCode could not be reached, in words.
func offlineReason(err error) string {
	var he *leetcode.HTTPError
	var ne net.Error
	switch {
	case err == nil:
		return "LeetCode's judge had trouble with this one. Trying again usually works."
	case errors.As(err, &he) && he.Status == 429:
		return "LeetCode asked leet to slow down for a moment."
	case errors.As(err, &he) && he.Status >= 500:
		return fmt.Sprintf("LeetCode is having trouble right now (it answered %d).", he.Status)
	case errors.As(err, &he):
		return fmt.Sprintf("LeetCode turned the request down (it answered %d).", he.Status)
	case errors.As(err, &ne) && ne.Timeout():
		return "LeetCode took too long to answer. Check your connection."
	case strings.Contains(err.Error(), "still busy"):
		return "The judge is still busy with it."
	case strings.Contains(err.Error(), "did not take") || strings.Contains(err.Error(), "did not start"):
		return "LeetCode didn't accept the request. It may be busy."
	}
	return "LeetCode didn't answer. Check your connection."
}

// body is the text beside the badge.
func (v *verdictView) body(w int) []string {
	st := v.m.st
	r := v.v
	var out []string
	add := func(s ...string) { out = append(out, s...) }
	key := func(k string) string { return st.r.NewStyle().Foreground(v.stateColor()).Render(k) }
	if r != nil && r.Local {
		add(st.Accent.Render("☁ ")+st.Muted.Render(ansi.Truncate("tested on your Mac — not judged by LeetCode", max(w-2, 8), "…")), "")
	}
	passed := func() string {
		if r.Kind == leetcode.KindRun {
			n := 0
			for _, c := range r.Cases {
				if c.Pass {
					n++
				}
			}
			return fmt.Sprintf("%d / %d sample cases passed", n, len(r.Cases))
		}
		if r.TotalTestcases > 0 {
			return fmt.Sprintf("%d / %d testcases passed", r.TotalCorrect, r.TotalTestcases)
		}
		return ""
	}
	switch v.state {
	case rsAccepted:
		add(st.Muted.Render(strings.Join(nonEmpty(passed(), r.Lang), " · ")))
		if v.note != "" {
			add(st.Accent.Render(v.note))
		}
		if r.Kind == leetcode.KindSubmit && v.dist != nil {
			// The charts (or their one-line form) go under the badge: see lower.
			if l := v.listLine(w); l != "" {
				add("", l)
			}
		} else if r.Kind == leetcode.KindSubmit {
			bar := func(b progress.Model, p *float64) string {
				if !v.m.anim {
					return b.ViewAs(pct(p))
				}
				return b.View()
			}
			add(st.Muted.Render("Runtime ")+st.Text.Render(fmt.Sprintf("%-8s ", r.Runtime))+bar(v.rt, r.RuntimePercentile)+" "+v.beats(r.RuntimePercentile),
				st.Muted.Render("Memory  ")+st.Text.Render(fmt.Sprintf("%-8s ", r.Memory))+bar(v.mem, r.MemoryPercentile)+" "+v.beats(r.MemoryPercentile))
			if l := v.listLine(w); l != "" {
				add("", l)
			}
			if v.rate != nil {
				add("", st.Faint.Render(strings.Repeat("┄", max(w, 4))), "")
				v.rateLine = lineCount(out)
				add(v.rate.view(v.m, w)...)
			}
		} else {
			if r.Runtime != "" {
				add(st.Muted.Render(r.Runtime))
			}
			switch {
			case r.Local && v.m.off.on:
				add("", st.Muted.Render("Looks right on the examples. ")+key("s")+st.Muted.Render(" queues it for LeetCode."))
			case r.Local:
				add("", st.Muted.Render("Looks right on the examples. ")+key("s")+st.Muted.Render(" submits it to LeetCode."))
			default:
				add("", st.Muted.Render("Looks right on the samples. ")+key("s")+st.Muted.Render(" submits it."))
			}
		}
	case rsWrong:
		add(st.Muted.Render(passed()), "")
		input, output, expected := r.Input, r.Output, r.Expected
		if r.Kind == leetcode.KindRun {
			for _, c := range r.Cases {
				if !c.Pass {
					input, output, expected = c.Input, c.Output, c.Expected
					break
				}
			}
		}
		add(v.field("Input", input, w, st.Text), v.field("Output", output, w, st.Bad.Bold(true)), v.field("Expected", expected, w, st.Good.Bold(true)))
		if p := v.m.prob; p != nil && p.q != nil {
			if d := v.m.treeDiffLines(p.q, output, expected, w); d != nil {
				add("")
				add(d...)
			}
		}
		if r.Stdout != "" {
			add(v.field("Stdout", r.Stdout, w, st.Muted))
		}
		if r.Kind == leetcode.KindRun && len(r.Cases) > 1 {
			var cs []string
			for i, c := range r.Cases {
				mark := st.Good.Render("✓")
				if !c.Pass {
					mark = st.Bad.Render("✗")
				}
				cs = append(cs, st.Muted.Render(fmt.Sprintf("Case %d ", i+1))+mark)
			}
			add("", strings.Join(cs, st.Faint.Render(" · ")))
		}
		add("", key("i")+st.Muted.Render(" try this input"))
	case rsError:
		msg := strings.TrimSpace(r.Error)
		first := strings.SplitN(msg, "\n", 2)[0]
		add(st.r.NewStyle().Foreground(v.stateColor()).Render(ansi.Hardwrap(ansi.Truncate(first, w*3, "…"), w, true)), "")
		if c := v.codeAround(msg, w); c != "" {
			add(c, "")
		} else if strings.Contains(msg, "\n") {
			add(st.Muted.Render(ansi.Hardwrap(ansi.Truncate(strings.TrimSpace(strings.SplitN(msg, "\n", 2)[1]), w*4, "…"), w, true)), "")
		}
		if r.Input != "" {
			add(v.field("Last input", r.Input, w, st.Text))
		}
		if r.Stdout != "" {
			add(v.field("Stdout", r.Stdout, w, st.Muted))
		}
	case rsLimit:
		head := passed()
		if rt := strings.TrimSpace(r.Runtime); rt != "" && rt != "N/A" && r.StatusCode == leetcode.StatusTimeLimit {
			head = strings.Join(nonEmpty(head, "stopped after "+rt), " · ")
		}
		if head != "" {
			add(st.Muted.Render(head), "")
		}
		if r.Input != "" {
			add(v.field("Last input", r.Input, w, st.Text), "")
		}
		switch r.StatusCode {
		case leetcode.StatusMemoryLimit:
			add(st.Muted.Render("Your code used too much memory on this case."))
		case leetcode.StatusOutputLimit:
			add(st.Muted.Render("Your code printed too much; check for leftover prints."))
		default:
			add(st.Muted.Render("Your code ran out of time on this case."))
		}
	case rsOffline:
		add(st.Text.Render("Your code is saved."), "")
		retry := key("r") + st.Muted.Render(" retry now  ·  ") + key("esc") + st.Muted.Render(" dismiss")
		if v.retryIn > 0 {
			retry = st.Muted.Render("Retrying in ") + st.Bold.Render(fmt.Sprintf("%ds", v.retryIn)) + st.Muted.Render("  ·  ") + retry
		}
		add(retry, "", st.Muted.Render(ansi.Wordwrap(offlineReason(v.err), w, " ")))
	case rsSignedOut:
		again := "s"
		if v.kind == leetcode.KindRun {
			again = "r"
		}
		var se *app.SignInError
		switch src := v.m.o.Backend.SignInSource(); {
		case src == "":
			add(st.Text.Render("leet needs your LeetCode cookies."), "",
				st.Muted.Render(ansi.Wordwrap("Copy LEETCODE_SESSION and csrftoken from your browser into ~/.config/leet/config.toml (the steps are at the top of it).", w, " ")),
				st.Muted.Render("Then press ")+key(again)+st.Muted.Render(" here. Your code is saved."))
		case errors.As(v.err, &se) && se.Message != "":
			// The sign-in code knows what went wrong (no cookies, Keychain said no, ...).
			add(st.Text.Render(ansi.Wordwrap(se.Message, w, " ")), "",
				st.Muted.Render("Then press ")+key(again)+st.Muted.Render(" here, or run ")+key("ssh leet signin")+st.Muted.Render("."),
				st.Muted.Render("Your code is saved."))
			if se.Hint != "" {
				add("", st.Faint.Render(ansi.Wordwrap(se.Hint, w, " ")))
			}
		default:
			add(st.Text.Render("Your LeetCode sign-in expired."), "",
				st.Muted.Render("Sign in to LeetCode in "+src+", then press ")+key(again)+st.Muted.Render(" here"),
				st.Muted.Render("or run ")+key("ssh leet signin")+st.Muted.Render(". Your code is saved."))
		}
	}
	return out
}

func nonEmpty(s ...string) []string {
	var out []string
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

// judgingView is the card while LeetCode judges: a spinning ring, dots
// and the seconds so far.
func (v *verdictView) judgingView() []string {
	st := v.m.st
	el := v.m.o.Now().Sub(v.started)
	k := int(el / (120 * time.Millisecond))
	what := "Running the samples"
	if v.kind == leetcode.KindSubmit {
		what = "Submitting"
	}
	lang := ""
	if v.m.prob != nil {
		lang = leetcode.LangBySlug(v.m.prob.lang).Name
	}
	dots := strings.Repeat(".", int(el/(400*time.Millisecond))%4)
	right := []string{
		st.Title.Render("Judging on LeetCode" + dots),
		st.Muted.Render(strings.Join(nonEmpty(what, lang, fmt.Sprintf("%ds", int(el.Seconds()))), " · ")),
	}
	return besideLines(spinnerRing(st, k), right, 2)
}

// card is the whole card's content (inside the border), width inner.
func (v *verdictView) card(inner int) []string {
	if v.judging {
		return v.judgingView()
	}
	st := v.m.st
	v.rateX, v.rateY, v.rateLine = 0, -1, -1
	title := st.r.NewStyle().Foreground(v.stateColor()).Bold(true).Render(v.title())
	// The badge needs colour, and the split's strip is too short for it.
	big := inner >= 56 && !v.split && v.m.o.Renderer.ColorProfile() != termenv.Ascii
	if !big {
		mark := st.r.NewStyle().Foreground(v.stateColor()).Render(stateMark[v.state] + " ")
		top := append([]string{mark + title, ""}, v.body(inner-2)...)
		if v.rateLine >= 0 {
			v.rateY = 2 + v.rateLine
		}
		return append(top, v.lower(inner, len(top), lineCount(top))...)
	}
	right := append([]string{title, ""}, v.body(inner-21)...)
	var rows []string
	for _, l := range right {
		rows = append(rows, strings.Split(l, "\n")...)
	}
	badge := v.badge()
	if v.rateLine >= 0 {
		v.rateY = 2 + v.rateLine
		for _, l := range badge {
			v.rateX = max(v.rateX, lipgloss.Width(l))
		}
		v.rateX += 3
	}
	top := besideLines(badge, rows, 3)
	return append(top, v.lower(inner, len(top), lineCount(top))...)
}

// lineCount is how many lines ls make joined: some hold several.
func lineCount(ls []string) int {
	n := 0
	for _, l := range ls {
		n += strings.Count(l, "\n") + 1
	}
	return n
}

// lower is what goes under the badge after an Accepted submit: the
// runtime and memory charts and the rating box, sized to the room left
// in the card (above, top lines are used; they make topLines lines).
func (v *verdictView) lower(inner, top, topLines int) []string {
	if v.dist == nil || v.state != rsAccepted {
		return nil
	}
	st := v.m.st
	room := v.maxBody() - top - 1
	var rate []string
	if v.rate != nil {
		rate = v.rate.view(v.m, inner)
		if !v.rate.done && room-len(rate)-2 < 12 {
			rate = v.rate.compactView(v.m, inner)
		}
		rate = append([]string{"", st.Faint.Render(strings.Repeat("┄", max(inner, 4))), ""}, rate...)
	}
	out := append([]string{""}, v.charts(inner, room-len(rate))...)
	if v.rate != nil {
		v.rateX, v.rateY = 0, topLines+lineCount(out)+3
	}
	return append(out, rate...)
}

// maxBody is the most lines the card shows before it scrolls.
func (v *verdictView) maxBody() int { return max(v.h-6-2, 3) }

func (v *verdictView) view() string {
	st := v.m.st
	cw := v.cardWidth()
	inner := cw - 6
	lines := v.card(inner)
	body := strings.Join(lines, "\n")
	// Clicks press the card's keys, while it is the problem's card.
	send := func(k tea.KeyMsg) tea.Cmd {
		p := v.m.prob
		if p == nil || p.verdict != v || p.modal != modalVerdict {
			return nil
		}
		cmd, _ := p.handleKey(k)
		return cmd
	}
	hint := st.Muted.Render("enter close")
	var hintHits hits
	switch {
	case v.split:
		hint = st.Key.Render(leaderKey) + st.KeyDesc.Render(" then ") + st.Key.Render("r") + st.KeyDesc.Render(" run · ") +
			st.Key.Render("s") + st.KeyDesc.Render(" submit · ") + st.Key.Render("x") + st.KeyDesc.Render(" close")
	case v.judging:
	case v.state == rsOffline:
		hint, hintHits = hintLine(st, []hintKey{{"enter", "close", "enter"}, {"e", "edit", "e"}}, inner, send)
	case v.rate != nil && !v.rate.done:
		hint, hintHits = v.rate.hint(st, inner, send)
	default:
		hint, hintHits = hintLine(st, []hintKey{{"enter", "close", "enter"}, {"e", "edit", "e"}, {"r", "run", "r"}, {"s", "submit", "s"}}, inner, send)
	}
	maxBody := v.maxBody()
	n := strings.Count(body, "\n") + 1
	shown, from := n, 0
	if n > maxBody {
		v.vp.Width, v.vp.Height = inner, maxBody
		v.vp.SetContent(body)
		body = v.vp.View()
		shown, from = maxBody, v.vp.YOffset
		hint += st.Faint.Render(" · ") + st.Muted.Render(fmt.Sprintf("↑↓ scroll %3.0f%%", v.vp.ScrollPercent()*100))
	}
	hint = ansi.Truncate(hint, inner, "…")
	// The regions, inside the border and padding: the ratings where the
	// body shows them, the keys on the last line, the wheel over the body.
	v.hits = nil
	if !v.split && !v.judging {
		clip := rect{3, 2, 3 + inner, 2 + shown}
		if v.rate != nil && v.rateY >= 0 {
			v.hits.place(v.rate.clicks(send), 3+v.rateX, 2+v.rateY-from, clip)
		}
		v.hits = append(v.hits, hintHits.moved(3, 2+shown+1)...)
		if n > maxBody {
			v.hits.wheel(3, 2, inner, shown, func(dir int) tea.Cmd {
				if dir < 0 {
					v.vp.LineUp(3)
				} else {
					v.vp.LineDown(3)
				}
				return nil
			})
		}
	}
	border := st.T.Accent
	if !v.judging {
		border = dimmed(st.T, v.stateColor(), 0.55)
	}
	card := st.Card.BorderForeground(border).Padding(1, 2).Width(cw - 2).Render(body + "\n\n" + hint)
	// Error cards give one small shake as they land.
	if !v.judging && v.state != rsAccepted && v.frame < 4 {
		if off := []int{4, 0, 2, 0}[v.frame]; off > 0 {
			v.hits = v.hits.moved(off, 0)
			ls := strings.Split(card, "\n")
			for i := range ls {
				ls[i] = strings.Repeat(" ", off) + ls[i]
			}
			card = strings.Join(ls, "\n")
		}
	}
	return card
}
