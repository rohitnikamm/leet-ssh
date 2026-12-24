package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

type modal int

const (
	modalNone modal = iota
	modalVerdict
	modalLang
	modalInput
	modalImages
	modalAttempts
)

// problemView shows one problem: statement, status line, and the judge.
type problemView struct {
	m       *Model
	slug    string
	crumb   string
	retries int // the next judge is retry number retries (backoff)

	// For the rating after an Accepted (spaced repetition).
	opened  time.Time // when the problem was opened
	submits int       // submissions this visit, the Accepted one included
	helped  bool      // hints, solutions or Ask were opened
	fresh   bool      // practising from Review: start over in a fresh file
	attempt *attemptsView
	ask     askView // the tutor sidebar (a)

	q       *leetcode.Question
	err     error
	loading bool

	vp        viewport.Model
	renderedW int
	lang      string

	modal   modal
	verdict *verdictView
	langs   list.Model
	input   textarea.Model

	refs         []images.Ref // the statement's images, in order
	imgs         []*images.Image
	imgLoading   bool
	imgCursor    int
	placed       map[int]placed
	kittySent    map[uint32]placed
	overlayCache map[string]string

	split *splitView // the editor beside the statement; nil until e

	viz *vizView // the visualizer (v); nil when closed

	side      sideState // the statement pane's tabs (Hints, Solutions)
	hits      hits      // the view's clickable regions, relative to it
	modalHits hits      // the language picker's rows, relative to the view

	inputGood map[string]string // the last value of each input line that drew
	heapTree  bool              // heap arrays drawn as trees

	w, h         int
	starX, starW int // the title's "★ Favorite", as last drawn
}

type questionMsg struct {
	slug string
	q    *leetcode.Question
	err  error
}

func newProblemView(m *Model, slug, crumb string) *problemView {
	p := &problemView{m: m, slug: slug, crumb: crumb, loading: true, opened: m.o.Now(),
		placed: map[int]placed{}, kittySent: map[uint32]placed{}, overlayCache: map[string]string{}}
	p.vp = viewport.New(40, 10)
	p.vp.KeyMap.Left.SetEnabled(false)
	p.vp.KeyMap.Right.SetEnabled(false)
	p.vp.KeyMap.HalfPageDown = key.NewBinding(key.WithKeys("ctrl+d"))
	p.vp.KeyMap.HalfPageUp = key.NewBinding(key.WithKeys("ctrl+u"))
	p.vp.KeyMap.PageDown = key.NewBinding(key.WithKeys("pgdown", " ", "f"))
	p.vp.KeyMap.PageUp = key.NewBinding(key.WithKeys("pgup", "b"))
	p.lang = m.o.Backend.Lang(slug)
	return p
}

func (p *problemView) load(force bool) tea.Cmd {
	p.loading = true
	b, slug := p.m.o.Backend, p.slug
	return func() tea.Msg {
		q, err := b.Question(context.Background(), slug, force)
		return questionMsg{slug, q, err}
	}
}

func (p *problemView) busy() bool {
	return p.loading || (p.verdict != nil && p.verdict.judging)
}

func (p *problemView) typing() bool {
	return p.modal == modalInput || (p.modal == modalLang && p.langs.SettingFilter()) || p.side.cs.searching || p.askFocused()
}

func (p *problemView) resize(w, h int) {
	p.w, p.h = w, h
	// title line + box border (2) + status line = 4
	p.layout()
	if p.modal == modalInput {
		p.sizeInput()
	}
	if p.modal == modalLang {
		p.langs.SetSize(30, min(h-6, 14))
	}
}

func (p *problemView) render() {
	p.renderedW = p.vp.Width
	if p.side.tab != tabDesc {
		p.overlayCache = map[string]string{}
		p.vp.SetContent(p.renderTab(p.vp.Width - 2))
		return
	}
	md := ProblemMarkdown(p.q)
	p.overlayCache = map[string]string{}
	out := RenderMarkdown(p.m.st, p.m.o.Renderer, md, p.vp.Width-2)
	p.vp.SetContent(p.placeImages(out, p.vp.Width-2))
}

func (p *problemView) update(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case vizMsg, vizTickMsg:
		return p.vizUpdate(msg)
	case hintsMsg, ncMsg, thumbMsg, videoTitleMsg:
		return p.sideUpdate(msg)
	case askEventMsg, askDoneMsg, askTickMsg, askSignedMsg:
		return p.askUpdate(msg)
	case solutionsMsg, postMsg, discMsg, repliesMsg:
		p.communityUpdate(msg)
		if p.q != nil {
			y := p.vp.YOffset
			p.render()
			p.vp.SetYOffset(y)
		}
		return nil
	}
	switch msg := msg.(type) {
	case questionMsg:
		if msg.slug != p.slug {
			return nil
		}
		p.loading = false
		p.q, p.err = msg.q, msg.err
		if msg.err != nil && msg.q == nil {
			return p.m.noteNet(msg.err)
		}
		if p.q != nil {
			if _, ok := p.q.Snippet(p.lang); !ok && len(p.q.Snippets) > 0 {
				// Remembered/default language not offered here (e.g. SQL problems).
				p.lang = p.q.Snippets[0].LangSlug
			}
			p.refs = images.Refs(p.q.Content)
			p.imgs = nil
			p.render()
			if p.fresh {
				p.fresh = false
				return tea.Batch(p.loadImages(), p.startFresh())
			}
			return tea.Batch(p.loadImages(), p.prefill())
		}
		return nil
	case prefillMsg:
		if msg.slug == p.slug && msg.written {
			p.editorReload()
			return p.m.setFlash("Loaded your last submission from LeetCode into "+p.m.o.Backend.DisplayPath(msg.path), false)
		}
		return nil
	case imagesMsg:
		if msg.slug != p.slug {
			return nil
		}
		p.imgLoading = false
		p.imgs = msg.imgs
		if p.q != nil {
			p.render()
		}
		return nil
	case paneMsg:
		return p.paneUpdate(msg)
	case savedMsg:
		return p.savedUpdate(msg)
	case editorDoneMsg:
		// The editor ran on the terminal's screens, which may have dropped
		// the pixel art: send it again as it is next drawn.
		p.m.artSent, p.m.plowSent, p.m.snowPix = nil, map[uint32]bool{}, snowArtState{}
		if msg.err != nil {
			return p.m.setFlash("Editor: "+msg.err.Error(), true)
		}
		name := p.m.o.Backend.DisplayPath(msg.path)
		if modTime(msg.path).After(msg.before) || msg.created {
			return p.m.setFlash("Saved "+name+" · r to run, s to submit", false)
		}
		return p.m.setFlash("No changes to "+name, false)
	}
	if p.modal == modalLang {
		return updateList(&p.langs, msg)
	}
	if p.modal == modalInput {
		var cmd tea.Cmd
		p.input, cmd = p.input.Update(msg)
		return cmd
	}
	if msg, ok := msg.(retryNowMsg); ok {
		if p.verdict != nil && p.verdict.state == rsOffline && !p.verdict.judging {
			return p.retry(msg.kind)
		}
		return nil
	}
	if msg, ok := msg.(freshMsg); ok {
		return p.freshDone(msg)
	}
	var back tea.Cmd
	if vm, ok := msg.(verdictMsg); ok {
		if cmd, ok := p.offlineVerdict(vm); ok {
			return cmd // no network: a local run, or the queue
		}
		if vm.err == nil && !vm.v.Local {
			back = p.m.setOffline(false) // LeetCode answered
		}
	}
	if p.verdict != nil {
		cmd, solved := p.verdict.update(msg)
		if solved {
			slug := p.slug
			p.askRating()
			return tea.Batch(back, cmd, func() tea.Msg { return solvedMsg{slug} })
		}
		return tea.Batch(back, cmd)
	}
	return nil
}

// handleKey returns closed=true when the view should be popped.
func (p *problemView) handleKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if p.viz != nil && p.modal == modalNone {
		return p.vizKey(msg), false
	}
	if p.modal == modalNone {
		if cmd, ok := p.tabKey(msg); ok {
			return cmd, false
		}
	}
	if p.modal == modalNone && p.splitShown() {
		if cmd, ok := p.statementKey(msg); ok {
			return cmd, false
		}
	}
	switch p.modal {
	case modalImages:
		return p.imagesKey(msg), false
	case modalAttempts:
		return p.attempt.key(p, msg), false
	case modalVerdict:
		if v := p.verdict; v != nil && v.rate != nil && !v.judging {
			if cmd, handled := v.rate.key(p.m, msg); handled {
				return cmd, false
			}
		}
		if v := p.verdict; v != nil && v.dist != nil && !v.judging && v.dist.key(msg) {
			return nil, false
		}
		switch msg.String() {
		case "enter", "esc", "q":
			if p.verdict != nil && p.verdict.judging {
				return p.m.setFlash("Still judging… the result will show here.", false), false
			}
			if p.verdict != nil {
				p.verdict.stopRetry()
			}
			p.modal = modalNone
			return nil, false
		case "n":
			if v := p.verdict; v != nil && !v.judging && v.state == rsAccepted {
				if _, _, _, next, crumb := p.m.listNext(p.slug, p.crumb); next != "" {
					return func() tea.Msg { return openProblemMsg{next, crumb, nil} }, false
				}
			}
		case "i":
			if v := p.verdict; v != nil && !v.judging && v.state == rsWrong {
				p.verdict.stopRetry()
				p.openInputWith(v.failingInput())
				return textarea.Blink, false
			}
		case "s":
			if p.verdict != nil && !p.verdict.judging {
				return p.saveThen(leetcode.KindSubmit), false
			}
		case "r":
			if v := p.verdict; v != nil && !v.judging && v.state == rsOffline {
				return p.retry(v.kind), false
			}
			if p.verdict != nil && !p.verdict.judging {
				return p.saveThen(leetcode.KindRun), false
			}
		case "e":
			if p.verdict != nil && !p.verdict.judging {
				p.modal = modalNone
				return p.openSplit(), false
			}
		}
		return p.verdict.handleKey(msg), false
	case modalLang:
		if !p.langs.SettingFilter() {
			switch msg.String() {
			case "esc", "q":
				p.modal = modalNone
				return nil, false
			case "enter":
				if it, ok := p.langs.SelectedItem().(langItem); ok {
					p.lang = it.slug
					p.m.o.Backend.SetLang(p.slug, it.slug)
					p.modal = modalNone
					path := p.m.o.Backend.DisplayPath(p.m.o.Backend.SolutionPath(p.slug, it.slug))
					flash := tea.Batch(p.m.setFlash("Language: "+it.name+" · "+path, false), p.prefill(), p.langChanged())
					if p.split != nil && p.split.open() {
						// The editor has the old language's file: save it, open the new one.
						shown := p.splitShown()
						p.closeEditor(true)
						if shown {
							return tea.Batch(flash, p.openSplit()), false
						}
						p.layout()
					}
					return flash, false
				}
			}
		}
		var cmd tea.Cmd
		p.langs, cmd = p.langs.Update(msg)
		return cmd, false
	case modalInput:
		switch msg.String() {
		case "esc":
			val := strings.TrimRight(p.input.Value(), "\n ")
			if p.q != nil && val == strings.TrimRight(p.q.TestInput(), "\n ") {
				val = ""
			}
			p.m.o.Backend.SetCustomInput(p.slug, val)
			p.modal = modalNone
			if val == "" {
				return p.m.setFlash("Run will use the examples", false), false
			}
			return p.m.setFlash("Saved custom input · r to run it", false), false
		case "ctrl+r":
			if p.q != nil {
				p.input.SetValue(p.q.TestInput())
			}
			return nil, false
		case "ctrl+t":
			p.heapTree = !p.heapTree
			return nil, false
		}
		var cmd tea.Cmd
		p.input, cmd = p.input.Update(msg)
		return cmd, false
	}

	switch msg.String() {
	case "q", "esc":
		return nil, true
	case "R":
		if p.side.tab != tabDesc {
			return tea.Batch(p.refreshSide(), p.m.setFlash("Looking for a newer version…", false)), false
		}
		return tea.Batch(p.load(true), p.m.startSpin(), p.m.setFlash("Refreshing problem from LeetCode…", false)), false
	}
	if p.q == nil {
		return nil, false
	}
	switch msg.String() {
	case "e":
		return p.openSplit(), false
	case "E":
		if p.m.leetEditor() && (p.split == nil || p.split.pane == nil) {
			return p.openEditor(true), false // leet's editor, full screen
		}
		p.closeEditor(true) // one editor per file: the pane's vim saves and quits first
		p.layout()
		return p.edit(), false
	case "r":
		return p.saveThen(leetcode.KindRun), false
	case "s":
		return p.saveThen(leetcode.KindSubmit), false
	case "v":
		return p.openViz(), false
	case "l":
		p.openLangs()
		return nil, false
	case "d":
		p.m.openRater(p.slug, p.lang)
		return nil, false
	case "+":
		return p.m.openSaver(p.slug), false
	case "A":
		return p.openAttempts(), false
	case "a":
		return p.openAsk(), false
	case "i":
		p.openInput()
		return textarea.Blink, false
	case "o":
		if c := p.openImages(); c != nil || p.modal == modalImages {
			return c, false
		}
		url := p.q.URL()
		link := ansi.SetHyperlink(url) + url + ansi.ResetHyperlink()
		return p.m.setFlash("Open in your browser: "+link, false), false
	}
	var cmd tea.Cmd
	p.vp, cmd = p.vp.Update(msg)
	return cmd, false
}

func (p *problemView) edit() tea.Cmd {
	path, created, err := p.m.o.Backend.EnsureSolution(p.q, p.lang)
	if err != nil {
		return p.m.setFlash(err.Error(), true)
	}
	cmd, err := p.m.editorCmd(path)
	if err != nil {
		return p.m.setFlash(err.Error(), true)
	}
	before := modTime(path)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorDoneMsg{path: path, before: before, created: created, err: err}
	})
}

// code reads the solution file; ok is false when there is nothing to judge
// (signed out with hand-pasted cookies, or no file yet), and cmd then shows
// why. With a browser as cookie source the backend signs in by itself.
func (p *problemView) code() (code string, cmd tea.Cmd, ok bool) {
	if !p.m.o.Backend.SignedIn() && p.m.o.Backend.SignInSource() == "" {
		p.verdict = newVerdictView(p.m, leetcode.KindRun)
		p.showVerdict()
		return "", p.verdict.finish(nil, leetcode.ErrSignedOut), false
	}
	code, err := p.m.o.Backend.ReadSolution(p.slug, p.lang)
	if err != nil {
		return "", p.m.setFlash(err.Error(), true), false
	}
	return code, nil, true
}

func (p *problemView) startJudge(kind leetcode.Kind, f func(ctx context.Context) (leetcode.Verdict, error)) tea.Cmd {
	p.verdict = newVerdictView(p.m, kind)
	p.verdict.attempt, p.retries = p.retries, 0
	p.showVerdict()
	return tea.Batch(p.m.startSpin(), func() tea.Msg {
		v, err := f(context.Background())
		return verdictMsg{v: v, err: err}
	})
}

// retry judges again after LeetCode could not be reached, backing off
// further each time.
func (p *problemView) retry(kind leetcode.Kind) tea.Cmd {
	p.retries = p.verdict.attempt + 1
	p.verdict.stopRetry()
	return p.saveThen(kind)
}

func (p *problemView) run() tea.Cmd {
	code, cmd, ok := p.code()
	if !ok {
		return cmd
	}
	input := p.m.o.Backend.CustomInput(p.slug)
	if input == "" {
		input = p.q.TestInput()
	}
	if p.m.off.on {
		return p.runLocal(code, input)
	}
	q, lang, b := p.q, p.lang, p.m.o.Backend
	c := p.startJudge(leetcode.KindRun, func(ctx context.Context) (leetcode.Verdict, error) {
		return b.Run(ctx, q, lang, code, input)
	})
	p.verdict.input = input
	return c
}

func (p *problemView) submit() tea.Cmd {
	code, cmd, ok := p.code()
	if !ok {
		return cmd
	}
	if p.m.off.on {
		return p.queueSubmit(code)
	}
	q, lang, b := p.q, p.lang, p.m.o.Backend
	p.submits++
	return p.startJudge(leetcode.KindSubmit, func(ctx context.Context) (leetcode.Verdict, error) {
		return b.Submit(ctx, q, lang, code)
	})
}

// ---- language picker ---------------------------------------------------------

type langItem struct{ slug, name string }

func (i langItem) FilterValue() string { return i.name }
func (i langItem) Title() string       { return i.name }
func (i langItem) Description() string { return "" }

func (p *problemView) openLangs() {
	var items []list.Item
	sel := 0
	for i, s := range p.q.Snippets {
		items = append(items, langItem{s.LangSlug, s.Lang})
		if s.LangSlug == p.lang {
			sel = i
		}
	}
	d := list.NewDefaultDelegate()
	d.ShowDescription = false
	d.SetSpacing(0)
	st := p.m.st
	d.Styles.NormalTitle = st.Text.PaddingLeft(2)
	d.Styles.SelectedTitle = st.Accent.Bold(true).Border(lipgloss.ThickBorder(), false, false, false, true).BorderForeground(st.T.Accent).PaddingLeft(1)
	d.Styles.DimmedTitle = st.Muted.PaddingLeft(2)
	d.Styles.FilterMatch = st.r.NewStyle().Underline(true)
	p.langs = list.New(items, d, 30, min(p.h-6, 14))
	styleList(st, &p.langs)
	p.langs.SetShowPagination(true)
	p.langs.Select(sel)
	p.modal = modalLang
}

// ---- custom input ------------------------------------------------------------

func (p *problemView) openInput() {
	val := p.m.o.Backend.CustomInput(p.slug)
	if val == "" {
		val = p.q.TestInput()
	}
	p.openInputWith(val)
}

// openInputWith opens the custom input editor holding val.
func (p *problemView) openInputWith(val string) {
	st := p.m.st
	ta := textarea.New()
	ta.ShowLineNumbers = true
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.MaxHeight = 0
	fs, bs := textarea.DefaultStyles()
	fs.Base = st.r.NewStyle()
	fs.CursorLine = st.r.NewStyle().Background(st.T.Highlight)
	fs.LineNumber = st.Faint
	fs.CursorLineNumber = st.Accent
	fs.Text = st.Text
	fs.Placeholder = st.Muted
	bs.Base = st.r.NewStyle()
	bs.LineNumber = st.Faint
	bs.Text = st.Muted
	ta.FocusedStyle, ta.BlurredStyle = fs, bs
	ta.Cursor.Style = st.Accent
	ta.Placeholder = "One argument per line, cases one after another"
	ta.SetValue(val)
	ta.Focus()
	p.input = ta
	p.modal = modalInput
	p.sizeInput()
}

// ---- view ---------------------------------------------------------------------

// starNames is "  ★ Favorite · Before the onsite" for a starred problem,
// and a faint ☆ to click for one in no list.
func (p *problemView) starNames() string {
	names := p.m.starsOf(p.slug)
	st := p.m.st
	if len(names) == 0 {
		if !p.m.o.Backend.SignedIn() {
			return ""
		}
		return "  " + st.Faint.Render("☆") // + saves it to a list
	}
	return "  " + st.Medium.Render("★ ") + st.Muted.Render(strings.Join(names, " · "))
}

// withStars is left with starNames after it, noting where they are on
// the title row (after its one-space margin) for a click.
func (p *problemView) withStars(left string) string {
	s := p.starNames()
	p.starX, p.starW = 1+lipgloss.Width(left)+2, max(lipgloss.Width(s)-2, 0)
	return left + s
}

func (p *problemView) titleLine() string {
	st := p.m.st
	if p.q == nil {
		pr := p.m.problem(p.slug)
		return p.withStars(st.Title.Render(pr.Title))
	}
	q := p.q
	left := st.Title.Render(q.FrontendID+". "+q.Title) + "  " + st.Pill(q.Difficulty)
	if q.PaidOnly {
		left += " " + st.Accent.Render("◆ Premium")
	}
	left = p.withStars(left)
	status := ""
	switch s := p.m.bySlug[p.slug].Status; {
	case s == "ac" || q.Status == "ac":
		status = st.Good.Render("✓ Solved")
	case s == "notac" || q.Status == "notac":
		status = st.Warn.Render("◐ Attempted")
	}
	tagW := p.w - 2 - lipgloss.Width(left) - lipgloss.Width(status) - 4
	tags := ""
	if tagW > 6 && len(q.Tags) > 0 {
		tags = "  " + st.Tag.Render(ansi.Truncate(strings.Join(q.TagNames(), " · "), tagW, "…"))
	}
	gap := p.w - 2 - lipgloss.Width(left) - lipgloss.Width(tags) - lipgloss.Width(status)
	return left + tags + strings.Repeat(" ", max(gap, 1)) + status
}

func (p *problemView) statusLine() string {
	st := p.m.st
	b := p.m.o.Backend
	l := leetcode.LangBySlug(p.lang)
	path := b.SolutionPath(p.slug, p.lang)
	file := b.DisplayPath(path)
	mark := st.Faint.Render(" (new)")
	if !modTime(path).IsZero() {
		mark = ""
	}
	input := "examples"
	if b.CustomInput(p.slug) != "" {
		input = "custom input"
	}
	left := st.Accent.Render(l.Name) + st.Faint.Render(" · ") + st.Text.Render(file) + mark + st.Faint.Render(" · ") + st.Muted.Render("run: "+input)
	if n := len(p.refs); n > 0 {
		word := "images"
		if n == 1 {
			word = "image"
		}
		left += st.Faint.Render(" · ") + st.Muted.Render(fmt.Sprintf("%d %s · o to open", n, word))
	}
	right := ""
	if p.q != nil {
		right = st.Muted.Render(fmt.Sprintf("%3.0f%%", p.vp.ScrollPercent()*100))
	}
	gap := p.w - 2 - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		left = ansi.Truncate(left, p.w-2-lipgloss.Width(right)-1, "…")
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func (p *problemView) view() string {
	st := p.m.st
	title := " " + p.titleLine()
	var content string
	switch {
	case p.loading && p.q == nil:
		content = "\n " + p.m.spin.View() + st.Muted.Render(" Fetching the problem from LeetCode…")
	case p.err != nil && p.q == nil && app.IsOffline(p.err):
		content = "\n " + st.Accent.Render("☁ ") + st.Text.Render("You're offline, and this problem isn't saved for offline yet.") + "\n " +
			st.Muted.Render(ansi.Wordwrap("Settings › Save offline (or leet sync --offline) saves NeetCode 150, Blind 75 and the problems you have code for, so they open with no network.", max(p.w-4, 20), " ")) +
			"\n\n " + st.Muted.Render("R to try again · q to go back")
	case p.err != nil && p.q == nil:
		content = "\n " + st.FlashErr.Render("Could not load the problem: "+p.err.Error()) + "\n " + st.Muted.Render("R to retry · q to go back")
	default:
		content = p.tabRow(p.vp.Width) + "\n" + p.vp.View()
	}
	p.hits = p.hits[:0]
	p.modalHits = nil
	if p.starW > 0 {
		p.hits.click(p.starX, 0, p.starW, 1, func() tea.Cmd { return p.m.openSaver(p.slug) })
	}
	var body string
	if p.viz != nil {
		body = title + "\n" + p.vizBody(p.w, max(p.h-2, 3)) + "\n " + p.vizStatus()
	} else if p.splitShown() {
		body = title + "\n" + p.splitBody(content) + "\n " + p.splitStatus()
	} else {
		aw := p.askColumn()
		var box string
		if p.askReplaces() {
			box = p.askBordered(p.w, p.h-2)
		} else {
			box = st.Pane.Width(p.w - aw - 2).Height(p.vp.Height).Render(content)
			if aw > 0 {
				box = lipgloss.JoinHorizontal(lipgloss.Top, box, p.askBordered(aw, lipgloss.Height(box)))
			}
		}
		body = title + "\n" + box + "\n " + p.statusLine()
	}

	if p.viz == nil && p.modal == modalNone && p.q != nil && !p.askReplaces() && !(p.splitShown() && p.split.stacked && p.split.focus == focusEditor) {
		p.paneHits()
	}
	if p.viz == nil && p.modal == modalNone && p.ask.open {
		x := 2
		if aw := p.askColumn(); aw > 0 {
			x = p.w - aw + 2
		}
		p.askPaneHits(x, 2)
	}
	switch p.modal {
	case modalVerdict:
		card := p.verdict.view()
		p.modalHits = onCard(p.verdict.hits, card, p.w, p.h)
		return p.overlay(body, card)
	case modalLang:
		head := st.Section.Render("Language") + "\n" + st.Muted.Render("enter pick · / search · esc close") + "\n\n"
		card := st.Card.Padding(1, 2).Render(head + p.langs.View())
		// The rows: inside the card's border and padding, under the head.
		var rows hits
		rowHits(&rows, &p.langs, 3, 2+strings.Count(head, "\n"), func() tea.Cmd {
			cmd, _ := p.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
			return cmd
		})
		p.modalHits = onCard(rows, card, p.w, p.h)
		return p.overlay(body, card)
	case modalImages:
		return p.overlay(body, p.imagesCard())
	case modalAttempts:
		card := p.attempt.view(p)
		p.modalHits = onCard(p.attempt.hits, card, p.w, p.h)
		return p.overlay(body, card)
	case modalInput:
		return p.overlay(body, p.inputCard())
	}
	return body
}

// overlay centres card over base (base lines show around it).
func (p *problemView) overlay(base, card string) string {
	reset := "\x1b[0m"
	if p.m.o.Renderer.ColorProfile() == termenv.Ascii {
		reset = ""
	}
	return overlay(base, card, p.w, p.h, reset)
}

func overlay(base, card string, w, h int, reset string) string {
	baseLines := strings.Split(fit(base, w, h), "\n")
	cardLines := strings.Split(card, "\n")
	cw := lipgloss.Width(card)
	if cw > w {
		cw = w
	}
	top := max((h-len(cardLines))/2, 0)
	left := max((w-cw)/2, 0)
	for i, cl := range cardLines {
		y := top + i
		if y >= len(baseLines) {
			break
		}
		bl := baseLines[y]
		prefix := ansi.Truncate(bl, left, "")
		prefix += strings.Repeat(" ", max(0, left-lipgloss.Width(prefix)))
		suffix := ansi.TruncateLeft(bl, left+cw, "")
		cl = ansi.Truncate(cl, cw, "")
		cl += strings.Repeat(" ", max(0, cw-lipgloss.Width(cl)))
		baseLines[y] = prefix + reset + cl + reset + suffix
	}
	return strings.Join(baseLines, "\n")
}

type prefillMsg struct {
	slug, path string
	written    bool
}

// prefill fills in the solution file from the user's latest LeetCode
// submission in this language when there is no file yet (never over one).
func (p *problemView) prefill() tea.Cmd {
	if p.q == nil || !p.m.o.Backend.SignedIn() {
		return nil
	}
	b, q, slug, lang, ctx := p.m.o.Backend, p.q, p.slug, p.lang, p.m.ctx
	if _, err := b.ReadSolution(slug, lang); err == nil {
		return nil
	}
	return func() tea.Msg {
		code, ok, err := b.LastSubmission(ctx, slug, lang)
		if err != nil || !ok {
			return nil
		}
		path, written, err := b.PrefillSolution(q, lang, code)
		if err != nil {
			return nil
		}
		return prefillMsg{slug: slug, path: path, written: written}
	}
}

// askRating puts "How hard was it for you?" under an Accepted submit: in
// the card, or in a card of its own over the split view (the strip has no
// room for it).
func (p *problemView) askRating() {
	secs := int(p.m.o.Now().Sub(p.opened).Seconds())
	b := p.m.newRatingBox(p.slug, p.lang, secs, max(p.submits, 1), p.helped, true)
	if p.verdict.split {
		p.m.openRaterAfterAccepted(b)
		return
	}
	p.verdict.rate = b
}
