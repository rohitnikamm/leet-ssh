package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/ask"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// The Ask sidebar: a in a problem opens a tutor beside it (a third column
// in a wide split view, or in place of the statement when narrow). It
// knows the problem, your code and your last result, and never gives the
// solution: its instructions say so, and leet hides any code block longer
// than two lines that slips through.

var starters = []string{"Why is my answer wrong?", "Give me a hint", "What pattern fits here?", "What's the complexity of my code?"}

type askView struct {
	open      bool
	provider  string // ask.Provider ID
	providers []app.AskProvider
	turns     []ask.Turn
	input     []rune
	answer    string // the answer streaming in
	streaming bool
	model     string
	err       error
	signedOut bool
	cancel    context.CancelFunc
	gen       int
	seeOpen   bool // "What I can see" expanded
	starter   int  // the starter prompt the arrows are on
	vp        viewport.Model
	follow    bool // keep the newest at the bottom in view
	dots      int
	codexOut  bool // codex login status said signed out
	leader    bool // ctrl+\ pressed: a or q closes, tab goes to the editor
	hits      hits // the header's, in the sidebar's lines
	bodyHits  hits // the conversation's, in its content's lines
}

type askEventMsg struct {
	gen int
	ev  ask.Event
}
type askDoneMsg struct {
	gen int
	err error
}
type askTickMsg struct{ gen int }
type askSignedMsg struct {
	provider  string
	known, ok bool
}

func (p *problemView) askFocused() bool {
	return p.ask.open && p.modal == modalNone && p.viz == nil && p.q != nil
}

// openAsk is a: the sidebar opens with this problem's conversation.
func (p *problemView) openAsk() tea.Cmd {
	if p.q == nil {
		return nil
	}
	a := &p.ask
	b := p.m.o.Backend
	if a.provider == "" {
		a.provider = ask.ByID(b.Settings()["ask_provider"]).ID
		a.turns = b.AskHistory(p.slug)
	}
	a.providers = b.AskProviders()
	a.open, a.follow = true, true
	a.vp = viewport.New(10, 5)
	p.layout()
	p.renderAsk()
	return p.checkSignIn()
}

func (p *problemView) closeAsk() {
	p.stopAsk()
	p.ask.open = false
	p.layout()
}

func (p *problemView) stopAsk() {
	a := &p.ask
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	if a.streaming {
		a.streaming = false
		if strings.TrimSpace(a.answer) != "" {
			a.turns = append(a.turns, ask.Turn{Role: "tutor", Text: a.answer + "\n\n_(stopped)_"})
			_ = p.m.o.Backend.AskSave(p.slug, a.turns)
		}
		a.answer = ""
	}
}

func (p *problemView) checkSignIn() tea.Cmd {
	a := &p.ask
	if a.provider != "chatgpt" || !p.installed(a.provider) {
		return nil
	}
	b, ctx, id := p.m.o.Backend, p.m.ctx, a.provider
	return func() tea.Msg {
		known, ok := b.AskSignedIn(ctx, id)
		return askSignedMsg{id, known, ok}
	}
}

func (p *problemView) installed(id string) bool {
	for _, pr := range p.ask.providers {
		if pr.ID == id {
			return pr.Installed
		}
	}
	return false
}

func (p *problemView) providerName() string { return ask.ByID(p.ask.provider).Name }

// askContext is what the tutor sees, read fresh for each question.
func (p *problemView) askContext() ask.Context {
	b := p.m.o.Backend
	q := p.q
	c := ask.Context{Title: q.Title, Number: q.FrontendID, Difficulty: q.Difficulty, Tags: q.TagNames(),
		Statement: ProblemMarkdown(q), Lang: leetcode.LangBySlug(p.lang).Name}
	code, err := b.ReadSolution(p.slug, p.lang)
	if p.split != nil && p.split.ed != nil {
		code, err = p.split.ed.Text(), nil // what you see, saved or not
	}
	if err == nil {
		if snip, ok := q.Snippet(p.lang); !ok || strings.TrimSpace(code) != strings.TrimSpace(snip.Code) {
			c.Code = code
		}
	}
	if v := p.verdict; v != nil && v.v != nil {
		c.Verdict = verdictWords(v.v)
	}
	switch st := p.m.problem(p.slug).Status; {
	case st == "ac" || q.Status == "ac":
		c.Progress = "solved before"
	case st == "notac" || q.Status == "notac":
		c.Progress = "attempted, not solved yet"
	default:
		c.Progress = "not tried yet"
	}
	if pl := p.m.playlist; pl != nil {
		if i := p.m.playlistIndex(p.slug); i >= 0 {
			solved := 0
			for _, s := range pl.Slugs {
				if p.m.problem(s).Status == "ac" {
					solved++
				}
			}
			c.List = fmt.Sprintf("%s · problem %d of %d, %d solved", pl.Name, i+1, len(pl.Slugs), solved)
		}
	}
	return c
}

// verdictWords says a result the way the tutor reads it.
func verdictWords(v *leetcode.Verdict) string {
	kind := "Run"
	if v.Kind == leetcode.KindSubmit {
		kind = "Submit"
	}
	s := kind + ": " + v.Status
	if v.TotalTestcases > 0 {
		s += fmt.Sprintf(" (%d / %d test cases)", v.TotalCorrect, v.TotalTestcases)
	}
	if v.Error != "" {
		s += "\nError: " + firstLines(v.Error, 6)
	}
	if v.Input != "" {
		s += "\nFailing input: " + firstLines(v.Input, 4)
	}
	if v.Output != "" || v.Expected != "" {
		s += "\nTheir output: " + firstLines(v.Output, 3) + "\nExpected: " + firstLines(v.Expected, 3)
	}
	for i, c := range v.Cases {
		if !c.Pass {
			s += fmt.Sprintf("\nCase %d failed: input %s, got %s, expected %s", i+1, firstLines(c.Input, 2), firstLines(c.Output, 2), firstLines(c.Expected, 2))
			break
		}
	}
	return s
}

func firstLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = append(ls[:n], "…")
	}
	return strings.Join(ls, "\n")
}

// send asks the question.
func (p *problemView) send(question string) tea.Cmd {
	a := &p.ask
	question = strings.TrimSpace(question)
	if question == "" || a.streaming {
		return nil
	}
	if !p.installed(a.provider) {
		return nil
	}
	p.helped = true // a question counts as help for the rating
	history := append([]ask.Turn(nil), a.turns...)
	a.turns = append(a.turns, ask.Turn{Role: "you", Text: question})
	_ = p.m.o.Backend.AskSave(p.slug, a.turns)
	a.input, a.answer, a.err, a.signedOut, a.streaming, a.follow = nil, "", nil, false, true, true
	a.gen++
	ctx, cancel := context.WithCancel(p.m.ctx)
	a.cancel = cancel
	ch := make(chan tea.Msg, 64)
	b, id, gen, c := p.m.o.Backend, a.provider, a.gen, p.askContext()
	go func() {
		err := b.Ask(ctx, id, c, history, question, func(e ask.Event) {
			select {
			case ch <- askEventMsg{gen, e}:
			case <-ctx.Done():
			}
		})
		ch <- askDoneMsg{gen, err}
		close(ch)
	}()
	p.renderAsk()
	cmds := []tea.Cmd{waitFor(ch)}
	if !p.m.o.ReduceMotion {
		cmds = append(cmds, askTick(gen))
	}
	return tea.Batch(cmds...)
}

func askTick(gen int) tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg { return askTickMsg{gen} })
}

// askUpdate takes the tutor's messages.
func (p *problemView) askUpdate(msg tea.Msg) tea.Cmd {
	a := &p.ask
	switch msg := msg.(type) {
	case askEventMsg:
		if msg.gen != a.gen || !a.streaming {
			return nil
		}
		a.answer += msg.ev.Text
		if msg.ev.Model != "" {
			a.model = msg.ev.Model
		}
	case askDoneMsg:
		if msg.gen != a.gen || !a.streaming {
			return nil
		}
		a.streaming, a.cancel = false, nil
		switch {
		case errors.Is(msg.err, ask.ErrSignedOut):
			a.signedOut = true
		case errors.Is(msg.err, context.Canceled):
		case msg.err != nil:
			a.err = msg.err
		}
		if strings.TrimSpace(a.answer) != "" {
			a.turns = append(a.turns, ask.Turn{Role: "tutor", Text: a.answer})
			_ = p.m.o.Backend.AskSave(p.slug, a.turns)
		} else if msg.err != nil && len(a.turns) > 0 && a.turns[len(a.turns)-1].Role == "you" {
			// Nothing came back: the question goes back in the box.
			a.input = []rune(a.turns[len(a.turns)-1].Text)
			a.turns = a.turns[:len(a.turns)-1]
			_ = p.m.o.Backend.AskSave(p.slug, a.turns)
		}
		a.answer = ""
	case askTickMsg:
		if msg.gen != a.gen || !a.streaming {
			return nil
		}
		a.dots++
		p.renderAsk()
		return askTick(msg.gen)
	case askSignedMsg:
		if msg.provider == a.provider && msg.known {
			a.codexOut = !msg.ok
		}
	}
	p.renderAsk()
	return nil
}

// askKey handles a key while the sidebar has focus.
func (p *problemView) askKey(msg tea.KeyMsg) tea.Cmd {
	a := &p.ask
	k := msg.String()
	empty := len(a.input) == 0
	if a.leader {
		a.leader = false
		switch k {
		case "a", "q", "esc", "tab":
			p.closeAsk()
			return nil
		}
	}
	switch {
	case k == leaderKey:
		a.leader = true
		return nil
	case k == "esc":
		p.closeAsk()
		return nil
	case k == "ctrl+c":
		if a.streaming {
			p.stopAsk()
			p.renderAsk()
			return nil
		}
		p.closeAsk()
		return nil
	case k == "ctrl+l":
		p.stopAsk()
		a.turns, a.err, a.signedOut = nil, nil, false
		_ = p.m.o.Backend.AskClear(p.slug)
		p.renderAsk()
		return p.m.setFlash("Cleared this problem's conversation", false)
	case k == "enter":
		if empty && len(a.turns) == 0 {
			return p.send(starters[a.starter])
		}
		return p.send(string(a.input))
	case k == "tab":
		a.seeOpen = !a.seeOpen
		p.layout()
		p.renderAsk()
		return nil
	case k == "up" || k == "down":
		if empty && len(a.turns) == 0 && !a.streaming {
			if k == "up" {
				a.starter = (a.starter + len(starters) - 1) % len(starters)
			} else {
				a.starter = (a.starter + 1) % len(starters)
			}
			p.renderAsk()
			return nil
		}
		p.askScroll(map[string]int{"up": -1, "down": 1}[k])
		return nil
	case k == "pgup" || k == "pgdown":
		n := max(a.vp.Height-1, 1)
		if k == "pgup" {
			n = -n
		}
		p.askScroll(n)
		return nil
	case empty && k == "p":
		return p.switchProvider()
	case empty && len(a.turns) == 0 && len(k) == 1 && k >= "1" && k <= "4":
		return p.send(starters[k[0]-'1'])
	case k == "backspace":
		if !empty {
			a.input = a.input[:len(a.input)-1]
		}
	case k == "ctrl+u":
		a.input = nil
	case k == "ctrl+w":
		s := strings.TrimRight(string(a.input), " ")
		if i := strings.LastIndex(s, " "); i >= 0 {
			a.input = []rune(s[:i+1])
		} else {
			a.input = nil
		}
	case msg.Type == tea.KeySpace:
		a.input = append(a.input, ' ')
	case msg.Type == tea.KeyRunes && !msg.Alt:
		if len(a.input) < 2000 {
			a.input = append(a.input, msg.Runes...)
		}
	}
	p.renderAsk()
	return nil
}

func (p *problemView) askScroll(n int) {
	a := &p.ask
	if n < 0 {
		a.vp.ScrollUp(-n)
	} else {
		a.vp.ScrollDown(n)
	}
	a.follow = a.vp.AtBottom()
}

// switchProvider is p: the other tutor, remembered in config.toml.
func (p *problemView) switchProvider() tea.Cmd {
	a := &p.ask
	if a.streaming {
		return nil
	}
	next := ask.Providers[0].ID
	for i, pr := range ask.Providers {
		if pr.ID == a.provider {
			next = ask.Providers[(i+1)%len(ask.Providers)].ID
		}
	}
	a.provider, a.model, a.err, a.signedOut, a.codexOut = next, "", nil, false, false
	_ = p.m.o.Backend.SetSetting("ask_provider", next)
	p.renderAsk()
	return p.checkSignIn()
}

// ---- layout -------------------------------------------------------------------

// askColumn is the sidebar's width beside the other panes, 0 when it isn't
// open or takes the statement's place (narrow).
func (p *problemView) askColumn() int {
	if !p.ask.open || p.viz != nil {
		return 0
	}
	if p.splitShown() {
		if p.w >= 150 {
			return min(max(p.w*28/100, 36), 56)
		}
		return 0
	}
	if p.w >= 100 {
		return min(max(p.w*38/100, 38), 64)
	}
	return 0
}

// askReplaces reports whether the sidebar is drawn in the statement's box.
func (p *problemView) askReplaces() bool {
	return p.ask.open && p.viz == nil && p.askColumn() == 0
}

// askBox is the sidebar's inner size.
func (p *problemView) askBox() (w, h int) {
	rows := max(p.h-2, 6) // between the title line and the status line
	switch {
	case p.askColumn() > 0:
		return p.askColumn() - 4, rows - 2
	case p.splitShown() && !p.split.stacked:
		return p.split.lw - 4, rows - 2
	}
	return p.w - 4, rows - 2
}

// ---- drawing ------------------------------------------------------------------

func (p *problemView) askHeadLines(w int) []string {
	st := p.m.st
	a := &p.ask
	name := p.providerName()
	head := st.Section.Render("Ask " + name)
	if a.model != "" {
		head += st.Faint.Render(" · ") + st.Muted.Render(a.model)
	}
	other := ask.Providers[0]
	if a.provider == other.ID {
		other = ask.Providers[1]
	}
	sw := st.Key.Render("p") + st.Muted.Render(" "+other.Name)
	cl := st.Key.Render("esc") + st.Muted.Render(" close")
	right := sw + "  " + cl
	// Narrow: the close goes, then the model.
	if lipgloss.Width(head)+lipgloss.Width(right)+1 > w {
		right, cl = sw, ""
	}
	if lipgloss.Width(head)+lipgloss.Width(right)+1 > w {
		head = st.Section.Render("Ask " + name)
	}
	out := []string{fitLine(head, right, w)}
	if lipgloss.Width(head)+lipgloss.Width(right)+1 <= w {
		x := w - lipgloss.Width(right)
		a.hits.click(x, 0, lipgloss.Width(sw), 1, p.switchProvider)
		if cl != "" {
			a.hits.click(w-lipgloss.Width(cl), 0, lipgloss.Width(cl), 1, func() tea.Cmd { p.closeAsk(); return nil })
		}
	}
	c := p.askContext()
	seen := c.Seen()
	arrow := "▸"
	if a.seeOpen {
		arrow = "▾"
	}
	line := st.Accent.Render(arrow+" What I can see") + st.Faint.Render(" · ") + st.Muted.Render(strings.Join(seen, " · "))
	out = append(out, ansi.Truncate(line, w, "…"))
	a.hits.click(0, 1, w, 1, func() tea.Cmd { a.seeOpen = !a.seeOpen; p.layout(); p.renderAsk(); return nil })
	if a.seeOpen {
		for _, s := range seen {
			out = append(out, "  "+st.Faint.Render("· ")+st.Text.Render(ansi.Truncate(s, w-4, "…")))
		}
		out = append(out, "  "+st.Faint.Render(ansi.Truncate("Not NeetCode's or the community's solutions. Refreshed with every question.", w-2, "…")))
	}
	return append(out, st.Faint.Render(strings.Repeat("─", max(w, 1))))
}

// askFoot is the input box and the keys under it.
func (p *problemView) askFoot(w int) []string {
	st := p.m.st
	a := &p.ask
	var out []string
	out = append(out, st.Faint.Render(strings.Repeat("─", max(w, 1))))
	var in string
	if len(a.input) == 0 {
		in = st.Faint.Render("Ask about this problem…")
		if len(a.turns) == 0 {
			in = st.Faint.Render("Ask, or pick one above (1-4)")
		}
	} else {
		in = st.Text.Render(string(a.input))
	}
	cursor := st.Accent.Render("▏")
	// The input wraps to at most three lines; its end shows.
	text := string(a.input)
	lines := wrapRunes(text, w-3)
	if len(a.input) == 0 {
		lines = []string{""}
	}
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	for i, l := range lines {
		lead := "  "
		if i == 0 {
			lead = st.Accent.Render("› ")
		}
		body := st.Text.Render(l)
		if len(a.input) == 0 {
			body = in
		}
		if i == len(lines)-1 {
			if len(a.input) == 0 {
				body = cursor + body
			} else {
				body += cursor
			}
		}
		out = append(out, ansi.Truncate(lead+body, w, ""))
	}
	return out
}

func wrapRunes(s string, w int) []string {
	w = max(w, 4)
	r := []rune(s)
	var out []string
	for len(r) > w {
		out = append(out, string(r[:w]))
		r = r[w:]
	}
	return append(out, string(r))
}

// askBody is the conversation, or the state it is in.
func (p *problemView) askBody(w int) string {
	st := p.m.st
	a := &p.ask
	name := p.providerName()
	pr := ask.ByID(a.provider)
	var out []string
	state := func(kind, text string) {
		for i, l := range strings.Split(wrapText(text, w-3), "\n") {
			if i == 0 {
				out = append(out, p.stateLine(kind, l))
			} else {
				out = append(out, "   "+st.Muted.Render(l))
			}
		}
	}
	none := true
	for _, x := range a.providers {
		if x.Installed {
			none = false
		}
	}
	switch {
	case none:
		state("", "No tutor is set up on this Mac yet. leet asks Claude or ChatGPT through their own apps, signed in your way; it never needs an API key.")
		out = append(out, "")
		for _, x := range a.providers {
			for i, l := range strings.Split(wrapText(x.Name+": "+x.Install, w-4), "\n") {
				if i == 0 {
					l = st.Bold.Render(x.Name) + st.Muted.Render(strings.TrimPrefix(l, x.Name))
				} else {
					l = st.Muted.Render(l)
				}
				out = append(out, "   "+l)
			}
		}
		return strings.Join(out, "\n")
	case !p.installed(a.provider):
		state("", name+" isn't installed: "+pr.Install+". p switches to the other tutor.")
		return strings.Join(out, "\n")
	case a.codexOut && a.provider == "chatgpt":
		state("error", "ChatGPT isn't signed in. Run codex login in a terminal on this Mac, then ask again.")
		return strings.Join(out, "\n")
	}
	if len(a.turns) == 0 && !a.streaming {
		for _, l := range strings.Split(wrapText(name+" helps you get there yourself: hints and questions, never the solution.", w), "\n") {
			out = append(out, st.Muted.Render(l))
		}
		out = append(out, "")
		for i, s := range starters {
			bar := "  "
			txt := st.Text.Render(s)
			if i == a.starter {
				bar = st.Accent.Render("▌ ")
				txt = st.Bold.Render(s)
			}
			i := i
			a.bodyHits.click(0, len(out), w, 1, func() tea.Cmd { return p.send(starters[i]) })
			out = append(out, ansi.Truncate(bar+st.Key.Render(fmt.Sprint(i+1))+" "+txt, w, "…"))
		}
	}
	for _, t := range a.turns {
		out = append(out, p.turnLines(t, w)...)
	}
	if a.streaming {
		if strings.TrimSpace(a.answer) == "" {
			dots := []string{"●○○", "○●○", "○○●"}[a.dots%3]
			out = append(out, st.Section.Render(name), "  "+st.Accent.Render(dots)+st.Muted.Render(" "+name+" is thinking"))
		} else {
			out = append(out, p.turnLines(ask.Turn{Role: "tutor", Text: a.answer}, w)...)
			out = append(out, "  "+st.Accent.Render([]string{"▍", " "}[a.dots%2]))
		}
	}
	switch {
	case a.signedOut:
		msg := "Claude isn't signed in on this Mac. Run claude in a terminal once and sign in, then ask again."
		if a.provider == "chatgpt" {
			msg = "ChatGPT isn't signed in. Run codex login in a terminal on this Mac, then ask again."
		}
		out = append(out, "")
		state("error", msg)
	case a.err != nil:
		out = append(out, "")
		state("error", name+" couldn't answer: "+a.err.Error())
		out = append(out, p.stateLine("", "enter asks again"))
	}
	return strings.Join(out, "\n")
}

// turnLines is one message: yours in a quiet block, the tutor's rendered
// Markdown with any solution code hidden.
func (p *problemView) turnLines(t ask.Turn, w int) []string {
	st := p.m.st
	if t.Role == "you" {
		out := []string{st.Accent.Render("You")}
		for _, l := range strings.Split(wrapText(t.Text, w-2), "\n") {
			out = append(out, st.Faint.Render("│ ")+st.Text.Render(l))
		}
		return append(out, "")
	}
	text, _ := ask.Guard(t.Text)
	out := []string{st.Section.Render(p.providerName())}
	md := RenderMarkdown(st, p.m.o.Renderer, text, w-1)
	lines := strings.Split(strings.Trim(md, "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[0])) == "" {
		lines = lines[1:]
	}
	for _, l := range lines {
		out = append(out, ansi.Truncate(l, w, ""))
	}
	return append(out, "")
}

// wrapText wraps plain text to w columns at spaces.
func wrapText(s string, w int) string {
	w = max(w, 8)
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			switch {
			case line == "":
				line = word
			case lipgloss.Width(line)+1+lipgloss.Width(word) > w:
				out = append(out, line)
				line = word
			default:
				line += " " + word
			}
			for lipgloss.Width(line) > w {
				out = append(out, ansi.Truncate(line, w, ""))
				line = ansi.TruncateLeft(line, w, "")
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// renderAsk lays the conversation into its viewport.
func (p *problemView) renderAsk() {
	a := &p.ask
	if !a.open {
		return
	}
	w, h := p.askBox()
	a.hits = a.hits[:0]
	head := p.askHeadLines(w)
	foot := p.askFoot(w)
	a.vp.Width, a.vp.Height = max(w, 4), max(h-len(head)-len(foot), 2)
	a.bodyHits = nil
	a.vp.SetContent(p.askBody(w))
	if a.follow {
		a.vp.GotoBottom()
	}
}

// askView draws the sidebar's inside (w×h).
func (p *problemView) askPane() string {
	a := &p.ask
	w, h := p.askBox()
	if a.vp.Width != max(w, 4) {
		p.renderAsk()
	}
	a.hits = a.hits[:0]
	head := p.askHeadLines(w)
	foot := p.askFoot(w)
	body := a.vp.View()
	lines := append(append(head, strings.Split(body, "\n")...), foot...)
	for len(lines) < h {
		lines = append(lines[:len(lines)-len(foot)], append([]string{""}, foot...)...)
	}
	if len(lines) > h {
		lines = append(lines[:h-len(foot)], foot...)
	}
	return strings.Join(lines, "\n")
}

// askBordered is the sidebar in its box, focused.
func (p *problemView) askBordered(w, h int) string {
	st := p.m.st
	return st.Pane.BorderForeground(st.T.Accent).Width(w - 2).Height(h - 2).Render(p.askPane())
}

// askPaneHits places the sidebar's clickable things; (ox, oy) is its inner
// top-left on the screen, below the title line.
func (p *problemView) askPaneHits(ox, oy int) {
	a := &p.ask
	w, _ := p.askBox()
	head := len(p.askHeadLines(w))
	p.hits.place(a.hits, ox, oy, rect{ox, oy, ox + w, oy + head})
	top := oy + head
	p.hits.place(a.bodyHits, ox, top-a.vp.YOffset, rect{ox, top, ox + w, top + a.vp.Height})
	p.hits.wheel(ox, top, w, a.vp.Height, func(dir int) tea.Cmd { p.askScroll(dir); return nil })
}
