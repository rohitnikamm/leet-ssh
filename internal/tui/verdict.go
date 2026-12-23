package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/leetcode"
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

	frame   int // tick-in animation frame
	rt, mem progress.Model
	vp      viewport.Model
	w, h    int
}

type verdictMsg struct {
	v   leetcode.Verdict
	err error
}

type tickInMsg struct{ at time.Time }

const tickFrames = 14

func newVerdictView(m *Model, kind leetcode.Kind) *verdictView {
	v := &verdictView{m: m, kind: kind, judging: true, started: m.o.Now()}
	mk := func() progress.Model {
		from, to := m.st.Hex(m.st.T.Medium), m.st.Hex(m.st.T.Easy)
		return progress.New(
			progress.WithGradient(from, to),
			progress.WithoutPercentage(),
			progress.WithColorProfile(m.o.Renderer.ColorProfile()),
			progress.WithWidth(20),
		)
	}
	v.rt, v.mem = mk(), mk()
	v.rt.Empty, v.mem.Empty = '━', '━'
	v.rt.Full, v.mem.Full = '━', '━'
	v.rt.EmptyColor, v.mem.EmptyColor = m.st.Hex(m.st.T.Faint), m.st.Hex(m.st.T.Faint)
	v.vp = viewport.New(40, 10)
	return v
}

func (v *verdictView) cardWidth() int { return max(min(v.w-6, 76), 40) }

func (v *verdictView) resize(w, h int) {
	v.w, v.h = w, h
	inner := v.cardWidth() - 6
	barW := max(inner-9-10-2-12-1, 8) // label, value, gap, beats 100.0%
	v.rt.Width, v.mem.Width = barW, barW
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

// finish shows a result; it returns the commands that animate it in.
func (v *verdictView) finish(res *leetcode.Verdict, err error) tea.Cmd {
	v.judging = false
	v.v, v.err = res, err
	v.frame = 0
	if v.m.o.ReduceMotion {
		v.frame = tickFrames
		return nil
	}
	cmds := []tea.Cmd{v.tick()}
	if res != nil && res.Kind == leetcode.KindSubmit && res.Accepted {
		cmds = append(cmds, v.rt.SetPercent(pct(res.RuntimePercentile)), v.mem.SetPercent(pct(res.MemoryPercentile)))
	}
	return tea.Batch(cmds...)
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
		return cmd, res.Kind == leetcode.KindSubmit && res.Accepted
	case tickInMsg:
		if v.frame < tickFrames {
			v.frame++
			return v.tick(), false
		}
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

func (v *verdictView) handleKey(msg tea.KeyMsg) tea.Cmd {
	var cmd tea.Cmd
	v.vp, cmd = v.vp.Update(msg)
	return cmd
}

// ---- drawing ------------------------------------------------------------------

func (v *verdictView) icon(ok bool) string {
	st := v.m.st
	if !ok {
		return st.Bad.Render("✗")
	}
	frames := []string{"·", "·", "•", "•", "●", "●", "✓"}
	if v.frame < len(frames) {
		return st.Good.Render(frames[v.frame])
	}
	return st.Good.Render("✓")
}

func (v *verdictView) heading(ok bool, text string) string {
	st := v.m.st
	style := st.Bad
	if ok {
		style = st.Good
		// Type the word in after the tick lands.
		n := max(0, (v.frame-4)*3)
		r := []rune(text)
		if n < len(r) {
			text = string(r[:n])
		}
	}
	shake := ""
	if !ok && v.frame < 6 {
		shake = []string{"  ", "", " ", "", " ", ""}[v.frame]
	}
	return shake + v.icon(ok) + "  " + style.Render(text)
}

func (v *verdictView) field(label, value string, width int, style lipgloss.Style) string {
	st := v.m.st
	const lw = 10
	value = strings.TrimRight(value, "\n")
	if value == "" {
		value = st.Faint.Render("(empty)")
		return st.Muted.Render(fmt.Sprintf("%-*s", lw, label)) + value
	}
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

func (v *verdictView) content(inner int) (string, bool) {
	st := v.m.st
	if v.judging {
		what := "Running the samples"
		if v.kind == leetcode.KindSubmit {
			what = "Submitting"
		}
		secs := int(v.m.o.Now().Sub(v.started).Seconds())
		return v.m.spin.View() + "  " + st.Title.Render("Judging on LeetCode…") + "\n\n" +
			st.Muted.Render(fmt.Sprintf("%s · %s · %ds", what, leetcode.LangBySlug(v.m.prob.lang).Name, secs)), true
	}
	if v.err != nil {
		title := "Could not reach the judge"
		if errors.Is(v.err, leetcode.ErrSignedOut) {
			title = "Not signed in"
		}
		body := v.heading(false, title) + "\n\n" + st.Text.Render(ansi.Wordwrap(v.err.Error(), inner, " "))
		var se *app.SignInError
		switch {
		case errors.As(v.err, &se):
			if se.Hint != "" {
				body += "\n\n" + st.Muted.Render(ansi.Wordwrap(se.Hint, inner, " "))
			}
		case errors.Is(v.err, leetcode.ErrSignedOut):
			body += "\n\n" + st.Muted.Render(ansi.Wordwrap("Copy the LEETCODE_SESSION and csrftoken cookies from your browser into that file; the steps are at the top of it.", inner, " "))
		}
		return body, false
	}
	r := v.v
	if r.Kind == leetcode.KindRun {
		return v.runContent(inner), r.Accepted
	}
	return v.submitContent(inner), r.Accepted
}

func (v *verdictView) submitContent(inner int) string {
	st := v.m.st
	r := v.v
	out := v.heading(r.Accepted, r.Status)
	count := ""
	if r.TotalTestcases > 0 {
		count = fmt.Sprintf("%d / %d testcases passed", r.TotalCorrect, r.TotalTestcases)
	}
	sub := strings.Trim(strings.Join(nonEmpty(count, r.Lang), " · "), " ")
	if sub != "" {
		out += "\n" + "   " + st.Muted.Render(sub)
	}
	if v.note != "" && r.Accepted {
		out += "\n" + "   " + st.Accent.Render(v.note)
	}
	out += "\n"
	switch {
	case r.Accepted:
		line := func(label, val string, p *float64, bar progress.Model) string {
			beats := st.Faint.Render("no percentile")
			if p != nil {
				beats = st.Muted.Render("beats ") + st.Bold.Render(fmt.Sprintf("%.1f%%", *p))
			}
			if v.m.o.ReduceMotion {
				return st.Muted.Render(fmt.Sprintf("%-9s", label)) + st.Text.Render(fmt.Sprintf("%-10s", val)) + bar.ViewAs(pct(p)) + "  " + beats
			}
			return st.Muted.Render(fmt.Sprintf("%-9s", label)) + st.Text.Render(fmt.Sprintf("%-10s", val)) + bar.View() + "  " + beats
		}
		out += "\n" + line("Runtime", r.Runtime, r.RuntimePercentile, v.rt)
		out += "\n" + line("Memory", r.Memory, r.MemoryPercentile, v.mem)
	case r.StatusCode == leetcode.StatusCompileError || r.StatusCode == leetcode.StatusRuntimeError:
		out += "\n" + st.FlashErr.Render(ansi.Hardwrap(strings.TrimSpace(r.Error), inner, true))
		if r.Input != "" {
			out += "\n\n" + v.field("Last input", r.Input, inner, st.Text)
		}
		if r.Stdout != "" {
			out += "\n" + v.field("Stdout", r.Stdout, inner, st.Muted)
		}
	default:
		if r.Input != "" {
			out += "\n" + v.field("Input", r.Input, inner, st.Text)
		}
		if r.StatusCode == leetcode.StatusWrongAnswer || r.Output != "" || r.Expected != "" {
			out += "\n" + v.field("Output", r.Output, inner, st.Bad)
			out += "\n" + v.field("Expected", r.Expected, inner, st.Good)
		}
		if r.Stdout != "" {
			out += "\n" + v.field("Stdout", r.Stdout, inner, st.Muted)
		}
	}
	return out
}

func (v *verdictView) runContent(inner int) string {
	st := v.m.st
	r := v.v
	passed := 0
	for _, c := range r.Cases {
		if c.Pass {
			passed++
		}
	}
	var out string
	switch {
	case r.StatusCode == leetcode.StatusCompileError || r.StatusCode == leetcode.StatusRuntimeError ||
		r.StatusCode == leetcode.StatusTimeLimit || r.StatusCode == leetcode.StatusMemoryLimit || r.StatusCode == leetcode.StatusOutputLimit:
		out = v.heading(false, r.Status)
		if r.Error != "" {
			out += "\n\n" + st.FlashErr.Render(ansi.Hardwrap(strings.TrimSpace(r.Error), inner, true))
		}
		if r.StatusCode == leetcode.StatusCompileError {
			return out
		}
	case r.Accepted:
		out = v.heading(true, fmt.Sprintf("All %d sample cases passed", len(r.Cases)))
	default:
		out = v.heading(false, fmt.Sprintf("Wrong Answer · %d / %d sample cases passed", passed, len(r.Cases)))
	}
	if r.Runtime != "" {
		out += "\n   " + st.Muted.Render(strings.Join(nonEmpty(r.Runtime, r.Lang), " · "))
	}
	for i, c := range r.Cases {
		mark := st.Good.Render("✓")
		if !c.Pass {
			mark = st.Bad.Render("✗")
		}
		out += "\n\n" + st.Bold.Render(fmt.Sprintf("Case %d ", i+1)) + mark
		if c.Pass && r.Accepted {
			out += "  " + st.Muted.Render(ansi.Truncate(strings.ReplaceAll(c.Input, "\n", "  "), inner-10, "…"))
			continue
		}
		out += "\n" + v.field("Input", c.Input, inner, st.Text)
		out += "\n" + v.field("Output", c.Output, inner, map[bool]lipgloss.Style{true: st.Text, false: st.Bad}[c.Pass])
		out += "\n" + v.field("Expected", c.Expected, inner, st.Good)
		if c.Stdout != "" {
			out += "\n" + v.field("Stdout", c.Stdout, inner, st.Muted)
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

func (v *verdictView) view() string {
	st := v.m.st
	cw := v.cardWidth()
	inner := cw - 6
	body, ok := v.content(inner)
	hint := st.Muted.Render("enter close")
	if v.split {
		hint = st.Key.Render(leaderKey) + st.KeyDesc.Render(" then ") + st.Key.Render("r") + st.KeyDesc.Render(" run · ") +
			st.Key.Render("s") + st.KeyDesc.Render(" submit · ") + st.Key.Render("x") + st.KeyDesc.Render(" close")
	} else if !v.judging {
		hint = st.Key.Render("enter") + st.KeyDesc.Render(" close") + st.Faint.Render(" · ") +
			st.Key.Render("e") + st.KeyDesc.Render(" edit") + st.Faint.Render(" · ") +
			st.Key.Render("r") + st.KeyDesc.Render(" run") + st.Faint.Render(" · ") +
			st.Key.Render("s") + st.KeyDesc.Render(" submit")
	}
	maxBody := max(v.h-6-2, 3)
	lines := strings.Count(body, "\n") + 1
	if lines > maxBody {
		v.vp.Width, v.vp.Height = inner, maxBody
		v.vp.SetContent(body)
		body = v.vp.View()
		hint += st.Faint.Render(" · ") + st.Muted.Render(fmt.Sprintf("↑↓ scroll %3.0f%%", v.vp.ScrollPercent()*100))
	}
	border := st.T.Accent
	switch {
	case v.judging:
		border = st.T.Accent
	case ok && v.frame >= 6:
		border = st.T.Good
	case ok:
		border = st.T.Faint
	default:
		border = st.T.Bad
	}
	return st.Card.BorderForeground(border).Padding(1, 2).Width(cw - 2).Render(body + "\n\n" + hint)
}
