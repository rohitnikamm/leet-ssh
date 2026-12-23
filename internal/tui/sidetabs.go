package tui

import (
	"fmt"
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/neetcode"
)

// The statement pane's tabs: Description · Hints · Solutions. Hints come
// one at a time (space shows the next) so they don't spoil the problem.
// Solutions pins NeetCode's write-up first (its approaches, complexity,
// code in your language, the video), with the community's below.

type stmtTab int

const (
	tabDesc stmtTab = iota
	tabHints
	tabSols
	tabDisc
	nStmtTabs
)

var stmtTabNames = [nStmtTabs]string{"Description", "Hints", "Solutions", "Discussion"}

type hintItem struct{ title, text string }

type sideState struct {
	tab     stmtTab
	offsets [nStmtTabs]int

	hints        []hintItem
	hintsFrom    string // "NeetCode" or "LeetCode"
	hintsLoading bool
	hintsLoaded  bool
	hintsErr     error
	shown        int // hints revealed

	nc        *neetcode.Solution
	ncLoading bool
	ncLoaded  bool
	ncErr     error
	ncLang    string // the language nc's code was asked in
	video     string // the video's title
	thumb     *images.Image
	thumbLoad bool

	cur      int  // the focused item of the Solutions list
	reading  bool // NeetCode's write-up open, full pane
	approach int
	confirm  bool // "replace your file?" is asked
	itemTop  int  // the focused item's first line and height, to keep it in view
	itemLen  int

	cs     community   // the community's solutions
	post   *postView   // a community solution open, full pane
	disc   discussion  // the discussion
	thread *threadView // a comment open with its replies

	hits hits     // the open tab's clickable lines, in the viewport's content
	tabX [][2]int // where each tab's name sits on the tab row
}

type ncMsg struct {
	slug, lang string
	sol        *neetcode.Solution
	err        error
}
type hintsMsg struct {
	slug  string
	hints []neetcode.Hint
	err   error
}
type thumbMsg struct {
	slug string
	img  *images.Image
}
type videoTitleMsg struct{ slug, title string }

// tabKey handles the tab keys, and the open tab's own keys; ok is false for
// keys the problem view handles as usual (scrolling among them).
func (p *problemView) tabKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	s := &p.side
	k := msg.String()
	if s.cs.searching {
		return p.searchKey(msg), true
	}
	if s.confirm {
		s.confirm = false
		if k == "y" || k == "enter" {
			return p.copyNeetCode(true), true
		}
		p.render()
		return p.m.setFlash("Left your file as it is", false), true
	}
	switch k {
	case "H":
		return p.switchTab(toggle(s.tab, tabHints)), true
	case "S":
		return p.switchTab(toggle(s.tab, tabSols)), true
	case "D":
		return p.switchTab(toggle(s.tab, tabDisc)), true
	case "ctrl+right", "alt+right":
		return p.switchTab((s.tab + 1) % nStmtTabs), true
	case "ctrl+left", "alt+left":
		return p.switchTab((s.tab + nStmtTabs - 1) % nStmtTabs), true
	}
	if p.q == nil {
		return nil, false
	}
	switch s.tab {
	case tabHints:
		switch k {
		case " ", "enter", "n":
			return p.nextHint(), true
		case "esc":
			return p.switchTab(tabDesc), true
		}
	case tabSols:
		return p.solsKey(k)
	case tabDisc:
		return p.discKey(k)
	}
	return nil, false
}

// nextHint shows the next hint.
func (p *problemView) nextHint() tea.Cmd {
	s := &p.side
	if s.shown < len(s.hints) {
		s.shown++
		p.helped = true
		p.render()
		p.vp.GotoBottom()
	}
	return nil
}

func toggle(cur, t stmtTab) stmtTab {
	if cur == t {
		return tabDesc
	}
	return t
}

// switchTab shows tab t, loading what it needs.
func (p *problemView) switchTab(t stmtTab) tea.Cmd {
	s := &p.side
	if s.tab == t {
		return nil
	}
	s.offsets[s.tab] = p.vp.YOffset
	s.tab = t
	var cmd tea.Cmd
	switch t {
	case tabHints:
		cmd = p.loadHints()
	case tabSols:
		p.helped = true
		cmd = tea.Batch(p.loadNeetCode(false), p.loadSolutions(false))
	case tabDisc:
		cmd = p.loadDiscussion(false)
	}
	p.render()
	p.vp.SetYOffset(s.offsets[t])
	return cmd
}

func (p *problemView) loadHints() tea.Cmd {
	s := &p.side
	if s.hintsLoaded || s.hintsLoading || p.q == nil {
		return nil
	}
	s.hintsLoading = true
	b, slug, ctx := p.m.o.Backend, p.slug, p.m.ctx
	return func() tea.Msg {
		h, err := b.NeetCodeHints(ctx, slug)
		return hintsMsg{slug, h, err}
	}
}

func (p *problemView) loadNeetCode(force bool) tea.Cmd {
	s := &p.side
	if s.ncLoading || (s.ncLoaded && !force && s.ncLang == p.lang) {
		return nil
	}
	s.ncLoading = true
	b, slug, lang, ctx := p.m.o.Backend, p.slug, p.lang, p.m.ctx
	return tea.Batch(p.m.startSpin(), func() tea.Msg {
		sol, err := b.NeetCodeSolution(ctx, slug, lang, force)
		return ncMsg{slug, lang, sol, err}
	})
}

// sideUpdate takes the tabs' messages.
func (p *problemView) sideUpdate(msg tea.Msg) tea.Cmd {
	s := &p.side
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case hintsMsg:
		if msg.slug != p.slug {
			return nil
		}
		s.hintsLoading, s.hintsLoaded, s.hintsErr = false, true, msg.err
		s.hints = nil
		for _, h := range msg.hints {
			s.hints = append(s.hints, hintItem{h.Title, h.Text})
		}
		s.hintsFrom = "NeetCode"
		if len(s.hints) == 0 && p.q != nil {
			for i, h := range p.q.Hints {
				md, err := htmltomarkdown.ConvertString(h)
				if err != nil {
					md = h
				}
				s.hints = append(s.hints, hintItem{fmt.Sprintf("Hint %d", i+1), strings.TrimSpace(md)})
			}
			s.hintsFrom, s.hintsErr = "LeetCode", nil
		}
	case ncMsg:
		if msg.slug != p.slug {
			return nil
		}
		s.ncLoading, s.ncLoaded, s.ncErr, s.ncLang = false, true, msg.err, msg.lang
		if msg.err == nil {
			s.nc = msg.sol
		}
		if s.nc != nil && s.nc.HasEntry && neetcode.ValidVideo(s.nc.Entry.Video) {
			cmd = p.loadVideo(s.nc.Entry.Video)
		}
		if s.nc != nil && s.nc.Article != nil {
			s.approach = min(s.approach, max(len(s.nc.Article.Approaches)-1, 0))
			if !s.reading {
				s.approach = max(len(s.nc.Article.Approaches)-1, 0) // the best one first
			}
		}
	case thumbMsg:
		if msg.slug != p.slug {
			return nil
		}
		s.thumb, s.thumbLoad = msg.img, false
	case videoTitleMsg:
		if msg.slug != p.slug {
			return nil
		}
		s.video = msg.title
	default:
		return nil
	}
	if p.q != nil {
		y := p.vp.YOffset
		p.render()
		p.vp.SetYOffset(y)
	}
	return cmd
}

// loadVideo fetches the video's title and thumbnail.
func (p *problemView) loadVideo(id string) tea.Cmd {
	s := &p.side
	b, slug, ctx := p.m.o.Backend, p.slug, p.m.ctx
	cmds := []tea.Cmd{func() tea.Msg { return videoTitleMsg{slug, b.VideoTitle(ctx, id)} }}
	if p.m.o.Images != images.Off && s.thumb == nil && !s.thumbLoad {
		s.thumbLoad = true
		cmds = append(cmds, func() tea.Msg {
			imgs := b.Images(ctx, []images.Ref{{URL: neetcode.ThumbURL(id), Alt: "NeetCode's video"}})
			var im *images.Image
			if len(imgs) == 1 {
				im = imgs[0]
			}
			return thumbMsg{slug, im}
		})
	}
	return tea.Batch(cmds...)
}

// tabRow is the line of tabs over the statement.
func (p *problemView) tabRow(w int) string {
	st := p.m.st
	var parts []string
	for i, name := range stmtTabNames {
		t := stmtTab(i)
		label := name
		if t == tabHints && p.side.hintsLoaded && len(p.side.hints) > 0 {
			label += fmt.Sprintf(" %d/%d", p.side.shown, len(p.side.hints))
		}
		if t == p.side.tab {
			parts = append(parts, st.TabActive.Padding(0).Render(label))
		} else {
			parts = append(parts, st.Muted.Render(label))
		}
	}
	keys := st.Faint.Render("H S D ctrl+← →")
	sep := "  ·  "
	row := strings.Join(parts, st.Faint.Render(sep))
	if lipgloss.Width(row)+lipgloss.Width(keys)+2 <= w {
		row += strings.Repeat(" ", w-lipgloss.Width(row)-lipgloss.Width(keys)) + keys
	} else if lipgloss.Width(row) > w {
		sep = " "
		row = strings.Join(parts, sep)
	}
	p.side.tabX = p.side.tabX[:0]
	x := 0
	for _, part := range parts {
		pw := lipgloss.Width(part)
		p.side.tabX = append(p.side.tabX, [2]int{x, min(x+pw, w)})
		x += pw + len([]rune(sep))
	}
	return ansi.Truncate(row, w, "…")
}

// renderTab fills the viewport with the open tab.
func (p *problemView) renderTab(w int) string {
	p.side.hits = p.side.hits[:0]
	switch p.side.tab {
	case tabHints:
		return p.hintsContent(w)
	case tabSols:
		switch {
		case p.side.post != nil:
			return p.postReader(w)
		case p.side.reading:
			return p.neetReader(w)
		}
		return p.solsList(w)
	case tabDisc:
		if p.side.thread != nil {
			return p.threadView(w)
		}
		return p.discList(w)
	}
	return ""
}

// stateLine is a loading/empty/error line in the result-state style.
func (p *problemView) stateLine(kind, text string) string {
	st := p.m.st
	switch kind {
	case "loading":
		return " " + p.m.spin.View() + " " + st.Muted.Render(text)
	case "error":
		return " " + st.Bad.Render("✗ ") + st.Text.Render(text)
	}
	return " " + st.Faint.Render("◌ ") + st.Muted.Render(text)
}

func (p *problemView) hintsContent(w int) string {
	st := p.m.st
	s := &p.side
	switch {
	case !s.hintsLoaded:
		return "\n" + p.stateLine("loading", "Looking for hints…")
	case len(s.hints) == 0 && s.hintsErr != nil:
		return "\n" + p.stateLine("error", "Could not load NeetCode's hints: "+s.hintsErr.Error()) + "\n" + p.stateLine("", "R tries again")
	case len(s.hints) == 0:
		return "\n" + p.stateLine("", "No hints for this one.")
	}
	var out []string
	from := "from LeetCode"
	if s.hintsFrom == "NeetCode" {
		from = "from NeetCode (neetcode-gh/leetcode, MIT)"
	}
	out = append(out, " "+st.Section.Render("Hints")+"  "+st.Faint.Render(from), "")
	for i, h := range s.hints {
		if i >= s.shown {
			lock := st.Faint.Render("  ◌ " + h.title)
			if i == s.shown {
				lock = " " + st.Accent.Render("▸ ") + st.Muted.Render(h.title) + "   " + st.Key.Render("space") + st.KeyDesc.Render(" shows it")
				s.hits.click(0, len(out), w, 1, p.nextHint)
			}
			out = append(out, lock)
			continue
		}
		body := strings.Split(RenderMarkdown(st, p.m.o.Renderer, h.text, w-6), "\n")
		out = append(out, p.m.box(h.title, "", body, w-2, len(body)+2, st.T.Accent2)...)
	}
	if s.shown == len(s.hints) {
		out = append(out, "", " "+st.Faint.Render("That's every hint. S shows solutions."))
	}
	return strings.Join(out, "\n")
}

// ---- Solutions ----------------------------------------------------------------

// solItem is one focusable entry of the Solutions list.
type solItem struct {
	kind int
	i    int // the community post, for itemPost
}

const (
	itemWriteup = iota // NeetCode's write-up and code
	itemVideo          // NeetCode's video
	itemPost           // a community solution
)

// solItems lists what the Solutions tab offers, in order: NeetCode's
// first, then the community's as loaded.
func (p *problemView) solItems() []solItem {
	nc := p.side.nc
	var items []solItem
	if nc.Has() {
		items = append(items, solItem{kind: itemWriteup})
	}
	if p.hasVideo() {
		items = append(items, solItem{kind: itemVideo})
	}
	for i := range p.side.cs.posts {
		items = append(items, solItem{kind: itemPost, i: i})
	}
	return items
}

func (p *problemView) hasVideo() bool {
	nc := p.side.nc
	return nc != nil && nc.HasEntry && neetcode.ValidVideo(nc.Entry.Video)
}

func (p *problemView) solsKey(k string) (tea.Cmd, bool) {
	s := &p.side
	items := p.solItems()
	if s.post != nil {
		return p.postKey(k)
	}
	if s.reading {
		switch k {
		case "esc", "q":
			s.reading = false
			p.render()
			p.showSelected()
			return nil, true
		case "left":
			return p.setApproach(s.approach - 1), true
		case "right":
			return p.setApproach(s.approach + 1), true
		}
	} else {
		switch k {
		case "esc":
			return p.switchTab(tabDesc), true
		case "up", "k", "down", "j":
			if len(items) == 0 {
				return nil, true
			}
			if k == "up" || k == "k" {
				s.cur = max(s.cur-1, 0)
			} else {
				s.cur = min(s.cur+1, len(items)-1)
			}
			p.render()
			p.showSelected()
			return p.moreSolutions(), true
		case "enter":
			return p.openItem(s.cur), true
		case "/":
			s.cs.searching = true
			s.cs.typed = s.cs.query
			p.render()
			p.showHead()
			return nil, true
		case "O":
			return p.solutionsOrder(), true
		case "t":
			return p.solutionsLangs(), true
		}
	}
	switch k {
	case "w", "W":
		return p.watch(k == "W"), true
	case "y":
		if s.nc == nil || s.nc.Code == "" {
			return p.m.setFlash("NeetCode has no code file for this one to copy", false), true
		}
		return p.copyNeetCode(false), true
	}
	return nil, false
}

// openItem focuses item i of the list and opens it: the write-up to read,
// the video to watch.
func (p *problemView) openItem(i int) tea.Cmd {
	s := &p.side
	items := p.solItems()
	if i < 0 || i >= len(items) {
		return nil
	}
	s.cur = i
	switch items[i].kind {
	case itemWriteup:
		s.reading = true
		p.render()
		p.vp.GotoTop()
	case itemVideo:
		p.render()
		return p.watch(false)
	case itemPost:
		return p.openPost(items[i].i)
	}
	return nil
}

// setApproach shows approach i of NeetCode's write-up.
func (p *problemView) setApproach(i int) tea.Cmd {
	s := &p.side
	if s.nc == nil || s.nc.Article == nil || len(s.nc.Article.Approaches) == 0 {
		return nil
	}
	n := len(s.nc.Article.Approaches)
	s.approach = (i%n + n) % n
	p.render()
	p.vp.GotoTop()
	return nil
}

// showSelected scrolls the list so the focused item shows.
func (p *problemView) showSelected() {
	top, n := p.side.itemTop, p.side.itemLen
	switch {
	case top < p.vp.YOffset:
		p.vp.SetYOffset(max(top-1, 0))
	case top+n > p.vp.YOffset+p.vp.Height:
		p.vp.SetYOffset(max(min(top-1, top+n-p.vp.Height), 0))
	}
}

// watch opens NeetCode's video: on this Mac's browser, or in mpv.
func (p *problemView) watch(mpv bool) tea.Cmd {
	if !p.hasVideo() {
		return p.m.setFlash("NeetCode has no video for this one", false)
	}
	if mpv && !p.m.o.Backend.HasMPV() {
		return p.m.setFlash("W plays it in a small window with mpv: brew install mpv", false)
	}
	id := p.side.nc.Entry.Video
	url := neetcode.VideoURL(id)
	link := ansi.SetHyperlink(url) + url + ansi.ResetHyperlink()
	if err := p.m.o.Backend.OpenVideo(id, mpv); err != nil {
		return p.m.setFlash("Could not open the video ("+err.Error()+"): "+link, true)
	}
	where := "Opened NeetCode's video in your browser: "
	if mpv {
		where = "Playing NeetCode's video in mpv: "
	}
	return p.m.setFlash(where+link, false)
}

// copyNeetCode writes NeetCode's solution into the solution file, asking
// first when the file holds code of yours (it's kept as an attempt).
func (p *problemView) copyNeetCode(sure bool) tea.Cmd {
	s := &p.side
	b := p.m.o.Backend
	lang := p.lang
	if l, ok := neetcode.LangFor(lang); !ok || l != s.nc.CodeLang {
		// NeetCode had no file in this language: switch to Python.
		lang = "python3"
		if _, ok := p.q.Snippet(lang); !ok {
			return p.m.setFlash("NeetCode has no "+leetcode.LangBySlug(p.lang).Name+" file for this one", true)
		}
	}
	if !sure {
		if code, err := b.ReadSolution(p.slug, lang); err == nil && strings.TrimSpace(code) != "" {
			if snip, ok := p.q.Snippet(lang); !ok || !strings.Contains(code, strings.TrimSpace(snip.Code)) || len(strings.TrimSpace(code)) > len(snip.Code)+200 {
				s.confirm = true
				p.render()
				p.vp.GotoTop()
				return nil
			}
		}
	}
	shown := p.splitShown()
	hadPane := p.split != nil && p.split.pane != nil
	p.closeEditor(true) // vim saves first; the file is then replaced
	path, kept, err := b.ReplaceSolution(p.q, lang, s.nc.Code, neetcode.Attribution+".")
	var cmds []tea.Cmd
	if lang != p.lang {
		p.lang = lang
		b.SetLang(p.slug, lang)
	}
	if hadPane && shown {
		cmds = append(cmds, p.openSplit())
	}
	p.layout()
	p.render()
	if err != nil {
		return p.m.setFlash("Could not copy NeetCode's solution: "+err.Error(), true)
	}
	msg := "Copied NeetCode's " + leetcode.LangBySlug(lang).Name + " solution into " + b.DisplayPath(path)
	if kept > 0 {
		msg += fmt.Sprintf(" · your code is attempt %d (A)", kept)
	}
	return tea.Batch(append(cmds, p.m.setFlash(msg, false))...)
}

// solsList is the Solutions tab: NeetCode's write-up pinned first, then
// its video.
func (p *problemView) solsList(w int) string {
	s := &p.side
	var out []string
	if s.confirm {
		out = append(out, p.confirmBar(w), "")
	}
	items := p.solItems()
	switch {
	case s.ncLoading && s.nc == nil:
		out = append(out, "", p.stateLine("loading", "Fetching NeetCode's solution…"), "")
	case s.ncErr != nil && s.nc == nil:
		out = append(out, "", p.stateLine("error", "Could not reach NeetCode's repository: "+s.ncErr.Error()), p.stateLine("", "R tries again"), "")
	case !s.nc.Has() && !p.hasVideo():
		out = append(out, "", p.stateLine("", "No NeetCode solution for this one."), "")
	}
	s.cur = min(s.cur, max(len(items)-1, 0))
	credited := false
	for i, it := range items {
		var card []string
		if it.kind == itemPost && !credited {
			if s.nc.Has() || p.hasVideo() {
				out = append(out, p.attributionLine(w))
			}
			out = append(out, p.communityHead(w, len(out))...)
			credited = true
		}
		switch it.kind {
		case itemWriteup:
			card = p.writeupCard(w, s.cur == i)
		case itemVideo:
			card = p.videoCard(w, s.cur == i)
		case itemPost:
			card = p.postRow(w, it.i, s.cur == i)
		}
		if s.cur == i {
			s.itemTop, s.itemLen = len(out), len(card)
		}
		i := i
		s.hits.click(0, len(out), w, len(card), func() tea.Cmd { return p.openItem(i) })
		out = append(out, card...)
	}
	if !credited {
		if s.nc.Has() || p.hasVideo() {
			out = append(out, p.attributionLine(w))
		}
		out = append(out, p.communityHead(w, len(out))...)
	}
	out = append(out, p.communityTail(w)...)
	return strings.Join(out, "\n")
}

// attributionLine credits NeetCode under its cards.
func (p *problemView) attributionLine(w int) string {
	return " " + p.m.st.Faint.Render(ansi.Truncate(neetcode.Attribution, w-1, "…"))
}

func (p *problemView) confirmBar(w int) string {
	st := p.m.st
	text := " Replace your " + leetcode.LangBySlug(p.lang).Name + " file with NeetCode's? Your code is kept as an attempt first.  "
	keys := st.Key.Render("y") + st.KeyDesc.Render(" replace  ") + st.Key.Render("n") + st.KeyDesc.Render(" keep mine ")
	return st.r.NewStyle().Background(st.T.Highlight).Render(ansi.Truncate(st.Warn.Render(text)+keys, w, "…"))
}

// card frames body as a list entry, accented when focused.
func (p *problemView) card(title, right string, body []string, w int, sel bool) []string {
	st := p.m.st
	tc := st.T.Border
	if sel {
		tc = st.T.Accent
	}
	box := p.m.box(title, right, body, w, len(body)+2, tc)
	out := make([]string, 0, len(box))
	for i, l := range box {
		lead := " "
		if sel && i > 0 && i < len(box)-1 {
			lead = st.Accent.Render("▌")
		}
		out = append(out, lead+l)
	}
	return out
}

// writeupCard is NeetCode's entry: its pattern, approaches, complexity.
func (p *problemView) writeupCard(w int, sel bool) []string {
	st := p.m.st
	nc := p.side.nc
	iw := w - 4
	var body []string
	var meta []string
	if nc.HasEntry {
		if nc.Entry.Pattern != "" {
			meta = append(meta, nc.Entry.Pattern)
		}
		if nc.Entry.NeetCode150 {
			meta = append(meta, "NeetCode 150")
		}
		if nc.Entry.Blind75 {
			meta = append(meta, "Blind 75")
		}
	}
	if len(meta) > 0 {
		body = append(body, st.Muted.Render(strings.Join(meta, " · ")))
	}
	if a := nc.Article; a != nil && len(a.Approaches) > 0 {
		nameW := 0
		for _, ap := range a.Approaches {
			nameW = max(nameW, lipgloss.Width(ap.Title))
		}
		nameW = min(nameW, max(iw/2, 12))
		for i, ap := range a.Approaches {
			mark := ""
			if i == len(a.Approaches)-1 {
				mark = st.Good.Render("  ← best")
			}
			line := st.Section.Render(fmt.Sprintf("%d ", i+1)) + st.Text.Render(fmt.Sprintf("%-*s", nameW, ansi.Truncate(ap.Title, nameW, "…"))) + "  " + st.Muted.Render(complexity(ap)) + mark
			body = append(body, ansi.Truncate(line, iw, "…"))
		}
	} else {
		body = append(body, st.Muted.Render("No write-up, just NeetCode's "+langName(nc.CodeLang)+" code."))
	}
	body = append(body, "")
	keys := st.Key.Render("enter") + st.KeyDesc.Render(" read it")
	if nc.Code != "" {
		keys += st.Faint.Render(" · ") + st.Key.Render("y") + st.KeyDesc.Render(" copy the "+langName(nc.CodeLang)+" solution into your editor")
	}
	body = append(body, ansi.Truncate(keys, iw, "…"))
	return p.card("NeetCode · recommended", "pinned", body, w, sel)
}

// videoCard is NeetCode's video: its thumbnail beside the title and keys.
func (p *problemView) videoCard(w int, sel bool) []string {
	st := p.m.st
	s := &p.side
	iw := w - 4
	title := s.video
	if title == "" {
		title = "NeetCode's video"
	}
	url := neetcode.VideoURL(s.nc.Entry.Video)
	watch := st.Key.Render("w")
	if sel {
		watch = st.Key.Render("enter") + st.Faint.Render("/") + watch
	}
	text := []string{
		st.Bold.Render(ansi.Truncate(title, max(iw-2, 10), "…")),
		"",
		st.Accent.Render("▶ ") + watch + st.KeyDesc.Render("  watch NeetCode's explanation"),
	}
	if p.m.o.Backend.HasMPV() {
		text = append(text, "  "+st.Key.Render("W")+st.KeyDesc.Render("  in a small window (mpv)"))
	}
	text = append(text, "  "+st.Faint.Render(ansi.SetHyperlink(url)+ansi.Truncate(url, max(iw-2, 10), "…")+ansi.ResetHyperlink()))
	var body []string
	tc := iw * 2 / 5
	if iw < 90 {
		tc = iw / 3
	}
	thumb := p.thumbLines(min(tc, 34))
	tw := 0
	if len(thumb) > 0 {
		tw = lipgloss.Width(thumb[0])
	}
	if rw := iw - tw - 2; len(thumb) > 0 && rw >= 32 {
		for i := 0; i < max(len(thumb), len(text)); i++ {
			l := strings.Repeat(" ", tw)
			if i < len(thumb) {
				l = thumb[i]
			}
			if j := i - (len(thumb)-len(text))/2; j >= 0 && j < len(text) {
				l += "  " + ansi.Truncate(text[j], rw, "…")
			}
			body = append(body, l)
		}
	} else {
		body = append(body, thumb...)
		for _, t := range text {
			body = append(body, ansi.Truncate(t, iw, "…"))
		}
	}
	return p.card("Video", "YouTube", body, w, sel)
}

func langName(l neetcode.Lang) string {
	if l.LeetCode == "" {
		return ""
	}
	return leetcode.LangBySlug(l.LeetCode).Name
}

// complexity is "O(n) time · O(n) space".
func complexity(ap neetcode.Approach) string {
	var parts []string
	if ap.Time != "" {
		parts = append(parts, firstClause(ap.Time)+" time")
	}
	if ap.Space != "" {
		parts = append(parts, firstClause(ap.Space)+" space")
	}
	return strings.Join(parts, " · ")
}

// firstClause cuts "O(1) or O(n) depending on…" to "O(1) or O(n)".
func firstClause(s string) string {
	for _, sep := range []string{" depending", ", plus", ", where", ". "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
		}
	}
	return strings.TrimSuffix(strings.TrimSpace(s), ".")
}

// thumbLines draws the video's thumbnail cols wide (kitty in Ghostty and
// kitty, coloured half blocks elsewhere), framed; none while it loads.
func (p *problemView) thumbLines(cols int) []string {
	st := p.m.st
	im := p.side.thumb
	if im == nil || im.Img == nil || cols < 12 {
		return nil
	}
	cols, rows := images.Fit(im.Img, im.Ref, cols, max(cols*3/8, 4))
	if cols < 1 || rows < 1 {
		return nil
	}
	var body []string
	if p.protocol() == images.Kitty {
		id := kittyID(im.URL)
		if p.kittySent[id] != (placed{cols, rows}) {
			p.m.o.Send(images.KittyTransmit(id, im.Img, cols, rows))
			p.kittySent[id] = placed{cols, rows}
		}
		body = images.KittyPlaceholders(id, cols, rows)
	} else {
		body = images.HalfBlocks(im.Img, cols, rows, p.m.o.TrueColor)
	}
	frame := st.Faint
	out := []string{frame.Render(strings.Repeat("▁", cols+2))}
	for _, l := range body {
		out = append(out, frame.Render("▏")+l+frame.Render("▕"))
	}
	return append(out, frame.Render(strings.Repeat("▔", cols+2)))
}

// neetReader is NeetCode's write-up, one approach at a time.
func (p *problemView) neetReader(w int) string {
	st := p.m.st
	s := &p.side
	nc := s.nc
	var out []string
	if s.confirm {
		out = append(out, p.confirmBar(w), "")
	}
	title := "NeetCode"
	if nc.HasEntry && nc.Entry.Problem != "" {
		title += " · " + nc.Entry.Problem
	}
	head := " " + st.Section.Render(title) + "  " + st.Faint.Render(neetcode.Attribution)
	if lipgloss.Width(head) > w {
		head = ansi.Truncate(" "+st.Section.Render(title), w, "…") + "\n " + st.Faint.Render(ansi.Truncate(neetcode.Attribution, w-1, "…"))
	}
	out = append(out, head)
	a := nc.Article
	if a == nil || len(a.Approaches) == 0 {
		out = append(out, "")
		md := "NeetCode has no write-up for this one, just the code.\n\n```" + nc.CodeLang.Fence() + "\n" + strings.TrimRight(nc.Code, "\n") + "\n```\n"
		return strings.Join(out, "\n") + "\n" + RenderMarkdown(st, p.m.o.Renderer, md, w-2)
	}
	ap := a.Approaches[s.approach]
	// The approach picker: ‹ 1 Brute Force · 2 Sorting · [3 Hash Set] ›.
	var tabs []string
	for i, x := range a.Approaches {
		name := fmt.Sprintf("%d %s", i+1, x.Title)
		if i == s.approach {
			tabs = append(tabs, st.r.NewStyle().Background(st.T.Accent).Foreground(st.T.OnAccent).Bold(true).Render(" "+name+" "))
		} else {
			tabs = append(tabs, st.Muted.Render(" "+name+" "))
		}
	}
	picker := st.Accent.Render("‹ ") + strings.Join(tabs, st.Faint.Render("·")) + st.Accent.Render(" ›")
	y := strings.Count(strings.Join(out, "\n"), "\n") + 2 // the picker's line
	if lipgloss.Width(picker) > w-2 {
		picker = st.Accent.Render("‹ ") + tabs[s.approach] + st.Accent.Render(" ›") + st.Faint.Render(fmt.Sprintf("  %d of %d", s.approach+1, len(a.Approaches)))
		tw := lipgloss.Width(tabs[s.approach])
		s.hits.click(1, y, 2, 1, func() tea.Cmd { return p.setApproach(s.approach - 1) })
		s.hits.click(3+tw, y, 2, 1, func() tea.Cmd { return p.setApproach(s.approach + 1) })
	} else {
		x := 1
		s.hits.click(x, y, 2, 1, func() tea.Cmd { return p.setApproach(s.approach - 1) })
		x += 2
		for i, t := range tabs {
			i, tw := i, lipgloss.Width(t)
			s.hits.click(x, y, tw, 1, func() tea.Cmd { return p.setApproach(i) })
			x += tw + 1
		}
		s.hits.click(x-1, y, 2, 1, func() tea.Cmd { return p.setApproach(s.approach + 1) })
	}
	out = append(out, "", " "+picker+"  "+st.Faint.Render("← →"))
	cx := complexity(ap)
	if s.approach == len(a.Approaches)-1 {
		cx += "  " + st.Good.Render("best")
	}
	out = append(out, " "+st.Text.Render(cx), "")
	var parts []string
	section := func(name, body string) {
		if strings.TrimSpace(body) == "" {
			return
		}
		md := strings.Split(RenderMarkdown(st, p.m.o.Renderer, body, w-3), "\n")
		for i, l := range md {
			md[i] = " " + l
		}
		parts = append(parts, " "+st.Section.Render(name), strings.Join(md, "\n"), "")
	}
	if s.approach == 0 {
		section("Before you start", a.Prerequisites)
	}
	section("Intuition", ap.Intuition)
	section("Algorithm", ap.Algorithm)
	want, _ := neetcode.LangFor(p.lang)
	fence, code := want.Fence(), ""
	if fence != "" {
		code = ap.Code[fence]
	}
	note := ""
	if code == "" {
		fence, code = "python", ap.Code["python"]
		if p.lang != "python3" && p.lang != "python" {
			note = "_No " + leetcode.LangBySlug(p.lang).Name + " for this approach; here it is in Python._\n\n"
		}
	}
	if code != "" {
		section("Code", note+"```"+fence+"\n"+code+"\n```")
	}
	section("Complexity", ap.Complexity)
	if s.approach == len(a.Approaches)-1 {
		section("Common pitfalls", a.Pitfalls)
	}
	body := strings.Join(parts, "\n")
	foot := []string{"", " " + st.Key.Render("← →") + st.KeyDesc.Render(" approaches")}
	if nc.Code != "" {
		foot[1] += st.Faint.Render(" · ") + st.Key.Render("y") + st.KeyDesc.Render(" copy the "+langName(nc.CodeLang)+" solution into your editor")
	}
	if p.hasVideo() {
		foot[1] += st.Faint.Render(" · ") + st.Key.Render("w") + st.KeyDesc.Render(" watch the video")
	}
	foot[1] += st.Faint.Render(" · ") + st.Key.Render("esc") + st.KeyDesc.Render(" back")
	return strings.Join(out, "\n") + "\n" + body + "\n" + strings.Join(foot, "\n")
}

// refreshSide reloads the open tab's sources (R).
func (p *problemView) refreshSide() tea.Cmd {
	s := &p.side
	switch s.tab {
	case tabHints:
		s.hintsLoaded = false
		return p.loadHints()
	case tabSols:
		return tea.Batch(p.loadNeetCode(true), p.loadSolutions(true))
	case tabDisc:
		return p.loadDiscussion(true)
	}
	return nil
}

// paneHits notes the statement pane's regions: the tab row, the open tab's
// lines as scrolled, and the pane for the wheel. The pane's text starts two
// rows down (the title, the border) and two columns in (border, padding).
func (p *problemView) paneHits() {
	const ox, oy = 2, 2
	for i, x := range p.side.tabX {
		t := stmtTab(i)
		p.hits.click(ox+x[0], oy, x[1]-x[0], 1, func() tea.Cmd { return p.switchTab(t) })
	}
	top := oy + 1
	area := rect{ox, top, ox + p.vp.Width, top + p.vp.Height}
	if p.side.tab != tabDesc {
		p.hits.place(p.side.hits, ox, top-p.vp.YOffset, area)
	}
	p.hits.wheel(0, oy-1, ox+p.vp.Width+2, p.vp.Height+3, p.wheelScroll)
}

// wheelScroll scrolls the statement pane a line.
func (p *problemView) wheelScroll(dir int) tea.Cmd {
	if dir < 0 {
		p.vp.ScrollUp(1)
	} else {
		p.vp.ScrollDown(1)
	}
	return nil
}
