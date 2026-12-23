package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// The community's side of the statement tabs: LeetCode's solutions under
// NeetCode's in the Solutions tab, and the problem's Discussion.

type community struct {
	posts     []leetcode.Post
	total     int
	more      bool
	loading   bool
	loaded    bool
	err       error
	order     string // leetcode.MostVotes or MostRecent
	query     string
	all       bool   // every language, not just the problem's
	lang      string // the language the posts are cut to
	gen       int    // drops answers to an older question
	searching bool
	typed     string // the search as it is typed
	headTop   int    // the section's first line in the list, to show the search
}

type postView struct {
	i       int
	post    leetcode.Post
	body    string
	loading bool
	err     error
}

type discussion struct {
	topic    int
	comments []leetcode.Comment
	total    int
	page     int // pages loaded
	loading  bool
	loaded   bool
	err      error
	order    string // leetcode.CommentsTop or CommentsNewest
	gen      int
	cur      int
	itemTop  int
	itemLen  int
}

type threadView struct {
	c       leetcode.Comment
	replies []leetcode.Comment
	loading bool
	err     error
}

type solutionsMsg struct {
	slug string
	gen  int
	skip int
	page leetcode.SolutionsPage
	err  error
}
type postMsg struct {
	slug, id string
	post     leetcode.Post
	body     string
	err      error
}
type discMsg struct {
	slug   string
	gen    int
	pageNo int
	d      leetcode.Discussion
	err    error
}
type repliesMsg struct {
	slug string
	id   int
	cs   []leetcode.Comment
	err  error
}

// csLang is the language the list is cut to, "" for all.
func (p *problemView) csLang() string {
	if p.side.cs.all {
		return ""
	}
	return p.lang
}

// langChanged reloads what depends on the language when its tab shows.
func (p *problemView) langChanged() tea.Cmd {
	if p.side.tab != tabSols {
		return nil
	}
	cmd := tea.Batch(p.loadNeetCode(false), p.loadSolutions(false))
	p.render()
	return cmd
}

func (p *problemView) loadSolutions(force bool) tea.Cmd {
	c := &p.side.cs
	same := c.lang == p.csLang()
	if p.q == nil || (c.loading && same) || (c.loaded && same && !force) {
		return nil
	}
	if c.order == "" {
		c.order = leetcode.MostVotes
	}
	c.gen++
	c.loading, c.err, c.lang = true, nil, p.csLang()
	if force || !same {
		c.posts, c.loaded, c.more, c.total = nil, false, false, 0
	}
	return p.fetchSolutions(0, force)
}

func (p *problemView) fetchSolutions(skip int, force bool) tea.Cmd {
	c := &p.side.cs
	b, ctx, slug, gen := p.m.o.Backend, p.m.ctx, p.slug, c.gen
	order, query, lang := c.order, c.query, p.csLang()
	return func() tea.Msg {
		page, err := b.CommunitySolutions(ctx, slug, order, query, lang, skip, force)
		return solutionsMsg{slug, gen, skip, page, err}
	}
}

// moreSolutions loads the next page once the cursor nears the end.
func (p *problemView) moreSolutions() tea.Cmd {
	c := &p.side.cs
	if c.loading || !c.more || p.side.cur < len(p.solItems())-3 {
		return nil
	}
	c.loading = true
	return p.fetchSolutions(len(c.posts), false)
}

// reloadSolutions asks again from the top after the order, the search or
// the languages changed.
func (p *problemView) reloadSolutions() tea.Cmd {
	c := &p.side.cs
	c.posts, c.loaded, c.loading, c.more, c.total = nil, false, false, false, 0
	p.side.cur = min(p.side.cur, max(len(p.solItems())-1, 0))
	cmd := p.loadSolutions(false)
	p.render()
	return cmd
}

func (p *problemView) solutionsOrder() tea.Cmd {
	c := &p.side.cs
	if c.order == leetcode.MostRecent {
		c.order = leetcode.MostVotes
	} else {
		c.order = leetcode.MostRecent
	}
	return p.reloadSolutions()
}

func (p *problemView) solutionsLangs() tea.Cmd {
	p.side.cs.all = !p.side.cs.all
	return p.reloadSolutions()
}

// showHead scrolls the community's title and search into view.
func (p *problemView) showHead() {
	top := p.side.cs.headTop
	if top < p.vp.YOffset || top+4 > p.vp.YOffset+p.vp.Height {
		p.vp.SetYOffset(max(top, 0))
	}
}

// searchKey edits the search line; enter searches, esc leaves it as it was.
func (p *problemView) searchKey(msg tea.KeyMsg) tea.Cmd {
	c := &p.side.cs
	switch msg.Type {
	case tea.KeyEnter:
		c.searching = false
		if strings.TrimSpace(c.typed) == c.query {
			p.render()
			return nil
		}
		c.query = strings.TrimSpace(c.typed)
		cmd := p.reloadSolutions()
		p.showHead()
		return cmd
	case tea.KeyEsc:
		c.searching = false
	case tea.KeyBackspace:
		if r := []rune(c.typed); len(r) > 0 {
			c.typed = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		c.typed += " "
	case tea.KeyRunes:
		if len([]rune(c.typed)) < 60 {
			c.typed += string(msg.Runes)
		}
	case tea.KeyCtrlU:
		c.typed = ""
	}
	p.render()
	return nil
}

// communityHead is the community section's title line, its order and
// language switches, and the search.
func (p *problemView) communityHead(w, y int) []string {
	st := p.m.st
	c := &p.side.cs
	count := ""
	if c.loaded {
		count = " · " + plural(c.total, "solution")
		if c.total >= 3000 {
			count = " · 3,000+ solutions"
		}
	}
	order := "most votes"
	if c.order == leetcode.MostRecent {
		order = "newest"
	}
	langs := "every language"
	if !c.all {
		langs = leetcode.LangBySlug(p.lang).Name + " only"
	}
	c.headTop = y
	head := " " + st.Section.Render("Community") + st.Muted.Render(count)
	ctl := []struct {
		key, label string
		f          func() tea.Cmd
	}{
		{"O", order, p.solutionsOrder},
		{"t", langs, p.solutionsLangs},
	}
	// The switches sit after the title, or on a line of their own when
	// the pane is narrow.
	lines := []string{"", head}
	x, row := lipgloss.Width(head)+2, 1
	parts := 0
	for _, k := range ctl {
		part := st.Key.Render(k.key) + " " + st.Text.Render(k.label)
		pw := lipgloss.Width(part)
		if x+pw > w-1 {
			if parts == 0 && row == 1 {
				lines = append(lines, "")
				x, row = 1, 2
			} else if x > 1 {
				lines = append(lines, "")
				x, row = 1, row+1
			}
		}
		p.side.hits.click(x, y+row, pw, 1, k.f)
		lines[row] += strings.Repeat(" ", max(x-lipgloss.Width(lines[row]), 0)) + part
		x += pw + 2
		parts++
	}
	out := []string{}
	for _, l := range lines {
		out = append(out, ansi.Truncate(l, w, "…"))
	}
	switch {
	case c.searching:
		out = append(out, " "+st.Accent.Render("/ ")+st.Text.Render(c.typed)+st.Accent.Render("▏")+"  "+st.Faint.Render("enter search · esc cancel"))
	case c.query != "":
		out = append(out, " "+st.Muted.Render("/ ")+st.Text.Render(c.query)+"  "+st.Faint.Render("/ to change it"))
	default:
		out = append(out, " "+st.Faint.Render("/ search the solutions"))
	}
	switch {
	case c.loading && len(c.posts) == 0:
		out = append(out, "", p.stateLine("loading", "Asking LeetCode for the community's solutions…"))
	case c.err != nil && len(c.posts) == 0:
		out = append(out, "", p.stateLine("error", "Could not load the community's solutions: "+c.err.Error()), p.stateLine("", "R tries again"))
	case c.loaded && len(c.posts) == 0 && c.query != "":
		out = append(out, "", p.stateLine("", "No solutions match “"+c.query+"”."))
	case c.loaded && len(c.posts) == 0 && !c.all:
		out = append(out, "", p.stateLine("", "No "+leetcode.LangBySlug(p.lang).Name+" solutions yet; t shows every language."))
	case c.loaded && len(c.posts) == 0:
		out = append(out, "", p.stateLine("", "No community solutions yet."))
	}
	if len(c.posts) > 0 {
		out = append(out, "")
	}
	return out
}

// communityTail is the line under the list: more coming, or the end.
func (p *problemView) communityTail(w int) []string {
	c := &p.side.cs
	switch {
	case c.loading && len(c.posts) > 0:
		return []string{p.stateLine("loading", "More…")}
	case c.err != nil && len(c.posts) > 0:
		return []string{p.stateLine("error", "Could not load more: "+c.err.Error())}
	case c.more:
		return []string{" " + p.m.st.Faint.Render("↓ for more")}
	}
	return nil
}

// postRow is one community solution: title and votes, who and when, the
// start of its summary.
func (p *problemView) postRow(w, i int, sel bool) []string {
	st := p.m.st
	x := p.side.cs.posts[i]
	bar := "  "
	title := st.Text.Render
	if sel {
		bar = st.Accent.Render("▌ ")
		title = st.Bold.Render
	}
	votes := st.Good.Render("▲ ") + st.Text.Render(commas(x.Votes))
	right := votes
	if x.Comments > 0 {
		right += st.Faint.Render(" · ") + st.Muted.Render(plural(x.Comments, "comment"))
	}
	tw := w - 2 - lipgloss.Width(right) - 3
	line1 := bar + title(ansi.Truncate(x.Title, max(tw, 8), "…"))
	line1 += strings.Repeat(" ", max(w-lipgloss.Width(line1)-lipgloss.Width(right)-1, 1)) + right
	var meta []string
	if x.Author != "" {
		meta = append(meta, x.Author)
	}
	if !x.Created.IsZero() {
		meta = append(meta, x.Created.Format("Jan 2006"))
	}
	var tags []string
	for _, t := range x.Tags {
		for _, l := range leetcode.Langs {
			if l.Slug == t {
				tags = append(tags, l.Name)
			}
		}
	}
	if len(tags) > 0 {
		meta = append(meta, strings.Join(tags, ", "))
	}
	out := []string{ansi.Truncate(line1, w, "…"), "  " + st.Muted.Render(ansi.Truncate(strings.Join(meta, " · "), w-3, "…"))}
	if sum := oneLine(x.Summary); sum != "" {
		out = append(out, "  "+st.Faint.Render(ansi.Truncate(sum, w-3, "…")))
	}
	return append(out, "")
}

var reSpace = regexp.MustCompile(`\s+`)

func oneLine(s string) string { return strings.TrimSpace(reSpace.ReplaceAllString(s, " ")) }

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return commas(n) + " " + what + "s"
}

func commas(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (p *problemView) openPost(i int) tea.Cmd {
	c := &p.side.cs
	if i < 0 || i >= len(c.posts) {
		return nil
	}
	x := c.posts[i]
	p.side.post = &postView{i: i, post: x, loading: true}
	p.render()
	p.vp.GotoTop()
	b, ctx, slug := p.m.o.Backend, p.m.ctx, p.slug
	return tea.Batch(p.m.startSpin(), func() tea.Msg {
		post, body, err := b.CommunitySolution(ctx, x.TopicID)
		return postMsg{slug, x.TopicID, post, body, err}
	})
}

func (p *problemView) postKey(k string) (tea.Cmd, bool) {
	switch k {
	case "esc", "q":
		p.side.post = nil
		p.render()
		p.showSelected()
		return nil, true
	}
	return nil, false
}

// reMath is LeetCode's $$…$$ maths, shown as the text inside.
var reMath = regexp.MustCompile(`\$\$([^$\n]+?)\$\$`)

var reFenceTail = regexp.MustCompile("(?m)^(```+\\s*\\w+)\\s*\\[[^\\]]*\\]\\s*$")

// postReader is a community solution, full pane.
func (p *problemView) postReader(w int) string {
	st := p.m.st
	v := p.side.post
	x := v.post
	out := []string{" " + st.Section.Render(ansi.Truncate(x.Title, w-2, "…"))}
	meta := "by " + x.Author + " on LeetCode"
	if x.Author == "" {
		meta = "on LeetCode"
	}
	if !x.Created.IsZero() {
		meta += " · " + x.Created.Format("Jan 2, 2006")
	}
	out = append(out, " "+st.Good.Render("▲ ")+st.Text.Render(commas(x.Votes))+st.Faint.Render(" · ")+st.Muted.Render(ansi.Truncate(meta, w-12, "…")), "")
	switch {
	case v.loading:
		out = append(out, p.stateLine("loading", "Fetching the solution…"))
	case v.err != nil:
		out = append(out, p.stateLine("error", "Could not load it: "+v.err.Error()), p.stateLine("", "esc goes back"))
	default:
		md := reMath.ReplaceAllString(reFenceTail.ReplaceAllString(v.body, "$1"), "$1")
		for _, l := range strings.Split(RenderMarkdown(st, p.m.o.Renderer, md, w-3), "\n") {
			out = append(out, " "+l)
		}
	}
	out = append(out, "", " "+st.Key.Render("esc")+st.KeyDesc.Render(" back to the list")+st.Faint.Render(" · ↑↓ scroll"))
	return strings.Join(out, "\n")
}

// ---- Discussion -----------------------------------------------------------------

func (p *problemView) loadDiscussion(force bool) tea.Cmd {
	d := &p.side.disc
	if p.q == nil || d.loading || (d.loaded && !force) {
		return nil
	}
	if d.order == "" {
		d.order = leetcode.CommentsTop
	}
	d.gen++
	d.loading, d.err = true, nil
	if force {
		d.comments, d.page, d.loaded = nil, 0, false
	}
	return p.fetchComments(1, force)
}

func (p *problemView) fetchComments(pageNo int, force bool) tea.Cmd {
	d := &p.side.disc
	b, ctx, slug, gen, order := p.m.o.Backend, p.m.ctx, p.slug, d.gen, d.order
	return func() tea.Msg {
		got, err := b.Discussion(ctx, slug, order, pageNo, force)
		return discMsg{slug, gen, pageNo, got, err}
	}
}

func (p *problemView) moreComments() tea.Cmd {
	d := &p.side.disc
	if d.loading || len(d.comments) >= d.total || d.cur < len(d.comments)-3 {
		return nil
	}
	d.loading = true
	return p.fetchComments(d.page+1, false)
}

func (p *problemView) discussionOrder() tea.Cmd {
	d := &p.side.disc
	if d.order == leetcode.CommentsNewest {
		d.order = leetcode.CommentsTop
	} else {
		d.order = leetcode.CommentsNewest
	}
	d.comments, d.page, d.loaded, d.loading, d.cur = nil, 0, false, false, 0
	cmd := p.loadDiscussion(false)
	p.render()
	return cmd
}

func (p *problemView) discKey(k string) (tea.Cmd, bool) {
	d := &p.side.disc
	if p.side.thread != nil {
		switch k {
		case "esc", "q":
			p.side.thread = nil
			p.render()
			p.showComment()
			return nil, true
		}
		return nil, false
	}
	switch k {
	case "esc":
		return p.switchTab(tabDesc), true
	case "up", "k", "down", "j":
		if len(d.comments) == 0 {
			return nil, true
		}
		if k == "up" || k == "k" {
			d.cur = max(d.cur-1, 0)
		} else {
			d.cur = min(d.cur+1, len(d.comments)-1)
		}
		p.render()
		p.showComment()
		return p.moreComments(), true
	case "enter":
		return p.openThread(d.cur), true
	case "O":
		return p.discussionOrder(), true
	}
	return nil, false
}

func (p *problemView) showComment() {
	d := &p.side.disc
	top, n := d.itemTop, d.itemLen
	switch {
	case top < p.vp.YOffset:
		p.vp.SetYOffset(max(top-1, 0))
	case top+n > p.vp.YOffset+p.vp.Height:
		p.vp.SetYOffset(max(min(top-1, top+n-p.vp.Height), 0))
	}
}

func (p *problemView) openThread(i int) tea.Cmd {
	d := &p.side.disc
	if i < 0 || i >= len(d.comments) {
		return nil
	}
	d.cur = i
	c := d.comments[i]
	p.side.thread = &threadView{c: c, loading: c.Replies > 0}
	p.render()
	p.vp.GotoTop()
	if c.Replies == 0 {
		return nil
	}
	b, ctx, slug := p.m.o.Backend, p.m.ctx, p.slug
	return func() tea.Msg {
		cs, err := b.Replies(ctx, c.ID)
		return repliesMsg{slug, c.ID, cs, err}
	}
}

// discList is the Discussion tab: the top-level comments.
func (p *problemView) discList(w int) string {
	st := p.m.st
	d := &p.side.disc
	order := "top"
	if d.order == leetcode.CommentsNewest {
		order = "newest"
	}
	head := " " + st.Section.Render("Discussion")
	if d.loaded {
		head += st.Muted.Render(" · " + plural(d.total, "comment"))
	}
	ctl := st.Key.Render("O") + " " + st.Text.Render(order)
	x := lipgloss.Width(head) + 2
	if x+lipgloss.Width(ctl) <= w {
		p.side.hits.click(x, 0, lipgloss.Width(ctl), 1, p.discussionOrder)
		head += "  " + ctl
	}
	out := []string{head, ""}
	switch {
	case d.loading && len(d.comments) == 0:
		return strings.Join(append(out, p.stateLine("loading", "Asking LeetCode for the discussion…")), "\n")
	case d.err != nil && len(d.comments) == 0:
		return strings.Join(append(out, p.stateLine("error", "Could not load the discussion: "+d.err.Error()), p.stateLine("", "R tries again")), "\n")
	case d.loaded && len(d.comments) == 0:
		return strings.Join(append(out, p.stateLine("", "No one has commented on this problem yet.")), "\n")
	}
	d.cur = min(d.cur, len(d.comments)-1)
	for i, c := range d.comments {
		row := p.commentRow(w, c, i == d.cur, 3)
		if i == d.cur {
			d.itemTop, d.itemLen = len(out), len(row)
		}
		i := i
		p.side.hits.click(0, len(out), w, len(row), func() tea.Cmd { return p.openThread(i) })
		out = append(out, row...)
	}
	switch {
	case d.loading:
		out = append(out, p.stateLine("loading", "More…"))
	case d.err != nil:
		out = append(out, p.stateLine("error", "Could not load more: "+d.err.Error()))
	case len(d.comments) < d.total:
		out = append(out, " "+st.Faint.Render("↓ for more"))
	}
	return strings.Join(out, "\n")
}

// commentRow is a comment: votes, who, when, replies, then its text cut
// to lines (0 for all of it).
func (p *problemView) commentRow(w int, c leetcode.Comment, sel bool, lines int) []string {
	st := p.m.st
	bar := "  "
	if sel {
		bar = st.Accent.Render("▌ ")
	}
	who := c.Author
	if who == "" {
		who = "[deleted]"
	}
	head := bar + st.Good.Render("▲ ") + st.Text.Render(fmt.Sprintf("%-5s", commas(c.Votes))) + " " + st.Bold.Render(who)
	if !c.Created.IsZero() {
		head += st.Faint.Render(" · ") + st.Muted.Render(c.Created.Format("Jan 2006"))
	}
	if c.Replies > 0 {
		n := "1 reply"
		if c.Replies > 1 {
			n = commas(c.Replies) + " replies"
		}
		head += st.Faint.Render(" · ") + st.Section.Render(n)
	}
	out := []string{ansi.Truncate(head, w, "…")}
	body := strings.Split(RenderMarkdown(st, p.m.o.Renderer, c.Content, w-6), "\n")
	for len(body) > 0 && strings.TrimSpace(ansi.Strip(body[0])) == "" {
		body = body[1:]
	}
	if lines > 0 && len(body) > lines {
		body = append(body[:lines-1], ansi.Truncate(body[lines-1], w-10, "")+st.Faint.Render(" …"))
	}
	for _, l := range body {
		out = append(out, "    "+l)
	}
	return append(out, "")
}

// threadView is a comment in full with its replies under it.
func (p *problemView) threadView(w int) string {
	st := p.m.st
	t := p.side.thread
	out := []string{" " + st.Section.Render("Discussion") + st.Muted.Render(" · a comment and its replies"), ""}
	out = append(out, p.commentRow(w, t.c, true, 0)...)
	switch {
	case t.loading:
		out = append(out, p.stateLine("loading", "Fetching the replies…"))
	case t.err != nil:
		out = append(out, p.stateLine("error", "Could not load the replies: "+t.err.Error()))
	case t.c.Replies == 0:
		out = append(out, " "+st.Faint.Render("No replies."))
	default:
		for _, r := range t.replies {
			for _, l := range p.commentRow(w-4, r, false, 0) {
				out = append(out, "    "+st.Faint.Render("│")+l)
			}
		}
	}
	out = append(out, "", " "+st.Key.Render("esc")+st.KeyDesc.Render(" back to the comments")+st.Faint.Render(" · ↑↓ scroll"))
	return strings.Join(out, "\n")
}

// communityUpdate takes the community's answers.
func (p *problemView) communityUpdate(msg tea.Msg) {
	s := &p.side
	switch msg := msg.(type) {
	case solutionsMsg:
		c := &s.cs
		if msg.slug != p.slug || msg.gen != c.gen {
			return
		}
		c.loading, c.err = false, msg.err
		if msg.err != nil {
			return
		}
		c.loaded = true
		if msg.skip == 0 {
			c.posts = nil
		}
		if msg.skip == len(c.posts) {
			c.posts = append(c.posts, msg.page.Posts...)
		}
		c.total, c.more = msg.page.Total, msg.page.More && len(msg.page.Posts) > 0
	case postMsg:
		v := s.post
		if msg.slug != p.slug || v == nil || v.post.TopicID != msg.id {
			return
		}
		v.loading, v.err = false, msg.err
		if msg.err == nil {
			v.body = msg.body
			if msg.post.Title != "" {
				v.post.Title = msg.post.Title
			}
		}
	case discMsg:
		d := &s.disc
		if msg.slug != p.slug || msg.gen != d.gen {
			return
		}
		d.loading, d.err = false, msg.err
		if msg.err != nil {
			return
		}
		d.loaded, d.topic, d.total = true, msg.d.TopicID, msg.d.Total
		if msg.pageNo == d.page+1 {
			d.comments = append(d.comments, msg.d.Comments...)
			d.page = msg.pageNo
		}
	case repliesMsg:
		t := s.thread
		if msg.slug != p.slug || t == nil || t.c.ID != msg.id {
			return
		}
		t.loading, t.err, t.replies = false, msg.err, msg.cs
	}
}
