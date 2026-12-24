package tui

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/rohitnikamm/leet/internal/editor"
	"github.com/rohitnikamm/leet/internal/shapes"
	"github.com/rohitnikamm/leet/internal/viz"
)

// The visualizer (v): runs your Python solution here, on one test case,
// under a tracer, and replays it a line at a time. On the left what the
// variables hold (arrays with their pointers, linked lists, trees, maps
// and sets, the call stack), on the right your code with the line about
// to run lit.

type vizView struct {
	cases   [][]string // test cases, a JSON value per parameter
	ci      int
	params  []viz.Param
	method  string
	code    map[int][]string // the file each case was traced from
	traces  map[int]*viz.Trace
	errs    map[int]error
	loading bool
	step    int
	playing bool
	speed   int
	gen     int
}

type vizMsg struct {
	ci   int
	code string
	t    *viz.Trace
	err  error
}

type vizTickMsg struct{ gen int }

var vizSpeeds = []struct {
	d     time.Duration
	label string
}{{1200 * time.Millisecond, "0.5×"}, {600 * time.Millisecond, "1×"}, {300 * time.Millisecond, "2×"}, {150 * time.Millisecond, "4×"}, {75 * time.Millisecond, "8×"}}

// openViz is the v key.
func (p *problemView) openViz() tea.Cmd {
	if p.q == nil {
		return nil
	}
	if p.lang != "python3" && p.lang != "python" {
		return p.m.setFlash("The visualizer supports Python for now · l switches language", false)
	}
	in := p.m.o.Backend.CustomInput(p.slug)
	if in == "" {
		in = p.q.TestInput()
	}
	per := p.q.ParamCount()
	lines := strings.Split(strings.TrimRight(in, "\n"), "\n")
	var cases [][]string
	for i := 0; i < len(lines); i += per {
		cases = append(cases, lines[i:min(i+per, len(lines))])
	}
	if len(cases) == 0 {
		cases = [][]string{{}}
	}
	var params []viz.Param
	for _, pr := range shapes.Detect(p.q.MetaDataJSON, p.q.Slug, nil) {
		params = append(params, viz.Param{Name: pr.Name, Type: pr.Type})
	}
	p.viz = &vizView{cases: cases, params: params, method: p.q.MethodName(), speed: 1,
		code: map[int][]string{}, traces: map[int]*viz.Trace{}, errs: map[int]error{}}
	return tea.Batch(p.vizRun(0), p.m.startSpin())
}

// vizRun traces case ci (once; r runs it again).
func (p *problemView) vizRun(ci int) tea.Cmd {
	v := p.viz
	v.ci, v.step, v.playing = ci, 0, false
	v.gen++
	if v.traces[ci] != nil || v.errs[ci] != nil {
		return nil
	}
	if err := p.saveEditor(); err != nil {
		// leet's editor could not save (the file changed on disk).
		if errors.Is(err, editor.ErrConflict) {
			return p.edSaveErr(err)
		}
		v.errs[ci] = err
		return nil
	}
	v.loading = true
	var pn *editor.Pane
	if p.split != nil {
		pn = p.split.pane
	}
	b, slug, lang, ctx := p.m.o.Backend, p.slug, p.lang, p.m.ctx
	job := viz.Job{Method: v.method, Params: v.params, Args: v.cases[ci]}
	return func() tea.Msg {
		if pn != nil {
			pn.Save(3 * time.Second) // vim's buffer, not an older file
		}
		code, err := b.ReadSolution(slug, lang)
		if err != nil {
			return vizMsg{ci: ci, err: err}
		}
		job.Code = code
		t, err := b.Visualize(ctx, job)
		return vizMsg{ci: ci, code: code, t: t, err: err}
	}
}

func (p *problemView) vizUpdate(msg tea.Msg) tea.Cmd {
	v := p.viz
	if v == nil {
		return nil
	}
	switch msg := msg.(type) {
	case vizMsg:
		v.loading = false
		if msg.err != nil {
			v.errs[msg.ci] = msg.err
			return nil
		}
		v.traces[msg.ci] = msg.t
		v.code[msg.ci] = strings.Split(strings.ReplaceAll(msg.code, "\t", "    "), "\n")
	case vizTickMsg:
		t := v.traces[v.ci]
		if msg.gen != v.gen || !v.playing || t == nil {
			return nil
		}
		if v.step >= len(t.Steps)-1 {
			v.playing = false
			return nil
		}
		v.step++
		return v.tick()
	}
	return nil
}

func (v *vizView) tick() tea.Cmd {
	gen := v.gen
	return tea.Tick(vizSpeeds[v.speed].d, func(time.Time) tea.Msg { return vizTickMsg{gen} })
}

func (p *problemView) vizKey(msg tea.KeyMsg) tea.Cmd {
	v := p.viz
	t := v.traces[v.ci]
	last := 0
	if t != nil {
		last = max(len(t.Steps)-1, 0)
	}
	k := msg.String()
	switch k {
	case "esc", "q", "v":
		p.viz = nil
		return nil
	case " ", "space", "p":
		if t == nil {
			return nil
		}
		v.playing = !v.playing
		if v.playing {
			if v.step >= last {
				v.step = 0
			}
			v.gen++
			return v.tick()
		}
	case "right", "l":
		v.playing, v.step = false, min(v.step+1, last)
	case "left", "h":
		v.playing, v.step = false, max(v.step-1, 0)
	case "home", "g":
		v.playing, v.step = false, 0
	case "end", "G":
		v.playing, v.step = false, last
	case "+", "=", "]":
		v.speed = min(v.speed+1, len(vizSpeeds)-1)
	case "-", "[":
		v.speed = max(v.speed-1, 0)
	case "r":
		v.traces, v.errs, v.code = map[int]*viz.Trace{}, map[int]error{}, map[int][]string{}
		return tea.Batch(p.vizRun(v.ci), p.m.startSpin())
	default:
		if n, err := strconv.Atoi(k); err == nil && n >= 1 && n <= len(v.cases) && n-1 != v.ci {
			return tea.Batch(p.vizRun(n-1), p.m.startSpin())
		}
	}
	return nil
}

// ---- drawing --------------------------------------------------------------------

// vizBody is the screen under the title line: rows lines of width w.
func (p *problemView) vizBody(w, rows int) string {
	var out []string
	if w >= splitMinWidth {
		lw := max(w*56/100, 50)
		rw := w - lw - 1
		left := p.vizPane(lw, rows)
		right := p.codePane(rw, rows)
		for i := 0; i < rows; i++ {
			out = append(out, left[i]+" "+right[i])
		}
	} else {
		ch := min(max(rows/3, 5), 9)
		out = append(p.vizPane(w, rows-ch), p.codePane(w, ch)...)
	}
	return strings.Join(out, "\n")
}

// vizStatus is the line under the panes: what is being traced.
func (p *problemView) vizStatus() string {
	st := p.m.st
	v := p.viz
	file := p.m.o.Backend.DisplayPath(p.m.o.Backend.SolutionPath(p.slug, p.lang))
	left := st.Accent.Render("Python") + st.Faint.Render(" · ") + st.Text.Render(file) + st.Faint.Render(" · ") +
		st.Muted.Render(fmt.Sprintf("case %d of %d", v.ci+1, len(v.cases)))
	right := st.Faint.Render("traced on this machine")
	if t := v.traces[v.ci]; t != nil && t.Stdout != "" {
		right = st.Muted.Render("printed: ") + st.Text.Render(ansi.Truncate(strings.ReplaceAll(strings.TrimSpace(t.Stdout), "\n", " ⏎ "), 30, "…"))
	}
	return fitLine(left, right, p.w-2)
}

// box is an edge-framed pane: "▁▁ Title ▁▁▁ right ▁▁", "▏ … ▕", "▔▔▔".
func (m *Model) box(title, right string, lines []string, w, h int, tc lipgloss.AdaptiveColor) []string {
	st := m.st
	bc := st.r.NewStyle().Foreground(st.T.Border)
	title = ansi.Truncate(title, max(w-8, 1), "…")
	tw := lipgloss.Width(title)
	rt := ""
	if right != "" && w-tw-lipgloss.Width(right)-10 > 0 {
		rt = " " + st.Muted.Render(right) + " " + bc.Render("▁▁")
	}
	top := bc.Render("▁▁") + " " + st.r.NewStyle().Foreground(tc).Bold(true).Render(title) + " "
	top += bc.Render(strings.Repeat("▁", max(w-4-tw-lipgloss.Width(rt), 0))) + rt
	out := []string{top}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(lines[i], w-4, "")
		}
		out = append(out, bc.Render("▏ ")+l+strings.Repeat(" ", max(w-4-lipgloss.Width(l), 0))+bc.Render(" ▕"))
	}
	if h >= 2 {
		out = append(out, bc.Render(strings.Repeat("▔", w)))
	}
	return out[:max(h, 0)]
}

func (p *problemView) vizPane(w, h int) []string {
	st := p.m.st
	v := p.viz
	iw, ih := w-4, h-2
	var lines []string
	t := v.traces[v.ci]
	switch {
	case v.loading:
		lines = []string{"", " " + p.m.spin.View() + st.Muted.Render(" Running your code under the tracer…")}
	case v.errs[v.ci] != nil:
		lines = []string{"", st.Bad.Render(ansi.Wordwrap("✗ "+v.errs[v.ci].Error(), iw, " ")), "", st.Muted.Render("r tries again · esc goes back")}
	case t == nil || len(t.Steps) == 0:
		lines = []string{"", st.Muted.Render("Nothing ran.")}
		if t != nil && t.Error != "" {
			lines = append(lines, "", st.Bad.Render(ansi.Wordwrap("✗ "+t.Error, iw, " ")))
		}
	default:
		lines = p.vizFrame(t, iw, ih)
	}
	return p.m.box("Visualization", "", lines, w, h, st.T.Accent2)
}

// vizFrame is the inside of the Visualization pane for the current step.
func (p *problemView) vizFrame(t *viz.Trace, iw, ih int) []string {
	st := p.m.st
	v := p.viz
	s := &t.Steps[v.step]
	var prev *viz.Step
	if v.step > 0 {
		prev = &t.Steps[v.step-1]
	}
	out := []string{p.playBar(t, iw)}
	if ih >= 20 {
		out = append(out, "")
	}
	// The input.
	var args []string
	for i, a := range v.cases[v.ci] {
		name := "arg"
		if i < len(v.params) {
			name = v.params[i].Name
		}
		args = append(args, name+" = "+a)
	}
	in := st.Muted.Render("Input  ") + st.Text.Render(strings.Join(args, ", "))
	if n := len(v.cases); n > 1 {
		in = ansi.Truncate(in, iw-13, "…")
		in += strings.Repeat(" ", max(iw-lipgloss.Width(in)-12, 1)) + st.Faint.Render(fmt.Sprintf("case %d of %d", v.ci+1, n))
	}
	out = append(out, ansi.Truncate(in, iw, "…"))
	if ih >= 16 {
		out = append(out, "")
	}

	caption := p.caption(t, s, prev, iw)
	room := ih - len(out) - len(caption) - 1
	var main []string
	if s.Big {
		main = []string{st.Muted.Render("This step's variables are too big to show (over 64 KB).")}
	} else {
		main = p.vizSections(t, s, prev, iw, room)
	}
	for len(main) < room {
		main = append(main, "")
	}
	out = append(out, main[:max(room, 0)]...)
	out = append(out, "")
	return append(out, caption...)
}

// playBar: "⇤ ‹ ▶ › ⇥  ━━━━━●━━━━━  4/9  1×".
func (p *problemView) playBar(t *viz.Trace, iw int) string {
	st := p.m.st
	v := p.viz
	play := "▶"
	if v.playing {
		play = "❚❚"
	}
	ctrl := st.Muted.Render("⇤ ‹ ") + st.Accent.Bold(true).Render(play) + st.Muted.Render(" › ⇥")
	n := len(t.Steps)
	count := fmt.Sprintf("%d/%d", v.step+1, n)
	speed := vizSpeeds[v.speed].label
	bw := iw - lipgloss.Width(ctrl) - len(count) - lipgloss.Width(speed) - 7
	bar := ""
	if bw >= 4 {
		f := 0
		if n > 1 {
			f = v.step * (bw - 1) / (n - 1)
		}
		bar = st.Accent.Render(strings.Repeat("━", f)+"●") + st.Faint.Render(strings.Repeat("━", bw-1-f))
	}
	return ctrl + "  " + bar + "  " + st.Text.Render(count) + "  " + st.Muted.Render(speed)
}

// ---- what the variables are --------------------------------------------------------

var pointerNames = map[string]bool{"i": true, "j": true, "k": true, "l": true, "r": true, "lo": true, "hi": true, "low": true, "high": true,
	"left": true, "right": true, "mid": true, "m": false, "start": true, "end": true, "p": true, "q": true, "a": false, "b": false,
	"slow": true, "fast": true, "idx": true, "index": true, "ptr": true, "L": true, "R": true, "pos": true, "p1": true, "p2": true,
	"i1": true, "i2": true, "first": true, "second": true, "write": true, "read": true, "w": true, "cur": true, "curr": true}

// isPointer says whether an int variable reads as an index.
func isPointer(name string) bool {
	if pointerNames[name] {
		return true
	}
	n := strings.ToLower(name)
	return strings.HasSuffix(n, "idx") || strings.HasSuffix(n, "index") || strings.HasSuffix(n, "ptr")
}

func scalar(v viz.Value) bool {
	switch v.Kind {
	case "none", "bool", "int", "float", "str":
		return true
	}
	return false
}

// flat says whether a list holds only scalars.
func flat(v viz.Value) bool {
	if v.Kind != "list" && v.Kind != "tuple" {
		return false
	}
	for _, x := range v.Items {
		if !scalar(x) {
			return false
		}
	}
	return true
}

func nested(v viz.Value) bool {
	if v.Kind != "list" || len(v.Items) == 0 {
		return false
	}
	for _, x := range v.Items {
		if !flat(x) {
			return false
		}
	}
	return true
}

// cellsOf is a value's cells: a flat list's items, a string's letters.
func cellsOf(v viz.Value) ([]string, bool) {
	switch {
	case flat(v):
		var cs []string
		for _, x := range v.Items {
			if x.Kind == "str" {
				cs = append(cs, strconv.Quote(x.Text))
			} else {
				cs = append(cs, x.Text)
			}
		}
		return cs, true
	case v.Kind == "str" && len([]rune(v.Text)) >= 2 && len([]rune(v.Text)) <= 60:
		var cs []string
		for _, r := range v.Text {
			cs = append(cs, string(r))
		}
		return cs, true
	}
	return nil, false
}

// indexes says whether an int could index one of the frame's arrays.
func indexes(s *viz.Step, v viz.Value) bool {
	n, err := strconv.Atoi(v.Text)
	if err != nil || n < 0 {
		return false
	}
	for _, lv := range s.Locals {
		if cs, ok := cellsOf(lv.V); ok && n <= len(cs) {
			return true
		}
	}
	return false
}

// vizKind is what a variable is drawn as.
type vizKind int

const (
	vkScalar vizKind = iota
	vkPointer
	vkArray
	vkGrid
	vkList
	vkTree
	vkMap
	vkSet
	vkOther
)

// kindOf decides how a variable is drawn.
func kindOf(s *viz.Step, name string, v viz.Value) vizKind {
	switch {
	case v.Kind == "node":
		if n := s.Heap[v.ID]; n != nil && n.T == "tree" {
			return vkTree
		}
		return vkList
	case v.Kind == "int" && isPointer(name) && indexes(s, v):
		return vkPointer
	case v.Kind == "dict":
		return vkMap
	case v.Kind == "set":
		return vkSet
	case nested(v):
		return vkGrid
	}
	if _, ok := cellsOf(v); ok {
		return vkArray
	}
	if scalar(v) {
		return vkScalar
	}
	return vkOther
}

// vizSections draws the step's variables in at most room lines: nodes,
// then arrays, the call stack, maps and sets, the rest; whatever doesn't
// fit is left out (scalars first).
func (p *problemView) vizSections(t *viz.Trace, s, prev *viz.Step, iw, room int) []string {
	type section struct {
		order, prio int
		lines       []string
		short       string // one line, when the whole doesn't fit
	}
	var secs []section
	add := func(order, prio int, lines []string) {
		if len(lines) > 0 {
			secs = append(secs, section{order, prio, lines, ""})
		}
	}
	oneLine := func(v viz.Var) string {
		st := p.m.st
		return st.Accent.Bold(true).Render(v.Name) + st.Faint.Render(" = ") + st.Text.Render(ansi.Truncate(v.V.String(), max(iw-len(v.Name)-3, 4), "…"))
	}
	colors := p.vizColors(t)
	ptrs := map[string]int{}
	var scal []viz.Var
	var arrays, grids, maps []viz.Var
	listSeen, treeSeen := false, false
	for _, lv := range s.Locals {
		switch kindOf(s, lv.Name, lv.V) {
		case vkPointer:
			n, _ := strconv.Atoi(lv.V.Text)
			ptrs[lv.Name] = n
			scal = append(scal, lv)
		case vkArray:
			arrays = append(arrays, lv)
		case vkGrid:
			grids = append(grids, lv)
		case vkMap, vkSet:
			maps = append(maps, lv)
		case vkList:
			listSeen = true
		case vkTree:
			treeSeen = true
		case vkScalar:
			scal = append(scal, lv)
		}
	}
	// Outer frames' nodes count too (a tree's root up the stack).
	for _, n := range s.Heap {
		if n.T == "tree" {
			treeSeen = true
		} else {
			listSeen = true
		}
	}
	if treeSeen {
		add(0, 0, p.vizTree(s, colors, iw, room))
	}
	if listSeen {
		add(1, 0, p.vizLists(s, colors, iw))
	}
	for i, a := range arrays {
		prio := 1
		if i > 0 {
			prio = 4
		}
		var before *viz.Value
		if prev != nil {
			if pv, ok := prev.Var(a.Name); ok {
				before = &pv
			}
		}
		add(2+i, prio, p.vizArray(a, before, ptrs, colors, iw, i == 0))
		secs[len(secs)-1].short = oneLine(a)
	}
	for _, g := range grids {
		add(10, 4, p.vizGrid(g, iw, room))
		secs[len(secs)-1].short = oneLine(g)
	}
	if len(s.Stack) > 1 {
		add(20, 2, p.vizStack(s, iw))
	}
	for _, mv := range maps {
		var before *viz.Value
		if prev != nil {
			if pv, ok := prev.Var(mv.Name); ok {
				before = &pv
			}
		}
		add(12, 3, p.vizMap(mv, before, iw))
		secs[len(secs)-1].short = oneLine(mv)
	}
	if len(scal) > 0 {
		add(15, 5, p.vizScalars(scal, prev, colors, iw))
	}
	// Fit: take sections by priority while they fit.
	sort.SliceStable(secs, func(i, j int) bool { return secs[i].prio < secs[j].prio })
	var keep []section
	used := 0
	for _, sc := range secs {
		need := len(sc.lines)
		if used > 0 {
			need++
		}
		if used+need > room {
			if sc.short == "" || used+need-len(sc.lines)+1 > room {
				continue
			}
			sc.lines = []string{sc.short}
			need = len(sc.lines) + boolInt(used > 0)
		}
		used += need
		keep = append(keep, sc)
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].order < keep[j].order })
	var out []string
	for i, sc := range keep {
		if i > 0 {
			out = append(out, "")
		}
		// Centre the section as a block, so its rows stay lined up.
		bw := 0
		for _, l := range sc.lines {
			bw = max(bw, lipgloss.Width(l))
		}
		left := max((iw-bw)/2, 0)
		for _, l := range sc.lines {
			out = append(out, ansi.Truncate(strings.Repeat(" ", left)+l, iw, ""))
		}
	}
	return out
}

func centerLine(l string, w int) string {
	lw := lipgloss.Width(l)
	if lw >= w {
		return ansi.Truncate(l, w, "")
	}
	return strings.Repeat(" ", (w-lw)/2) + l
}

// vizColors gives every variable one colour for the whole trace, in the
// order they first appear.
func (p *problemView) vizColors(t *viz.Trace) map[string]lipgloss.AdaptiveColor {
	st := p.m.st
	pal := []lipgloss.AdaptiveColor{st.T.Medium, st.T.Accent2, st.T.Accent, st.T.Easy, st.T.Hard, st.T.Good}
	out := map[string]lipgloss.AdaptiveColor{}
	for _, s := range t.Steps {
		for _, v := range s.Locals {
			if _, ok := out[v.Name]; !ok {
				out[v.Name] = pal[len(out)%len(pal)]
			}
		}
	}
	return out
}

// vizArray: joined cells, indices under them, the pointers under their
// cells in their colours; a long array shows a window around them.
func (p *problemView) vizArray(a viz.Var, before *viz.Value, ptrs map[string]int, colors map[string]lipgloss.AdaptiveColor, iw int, primary bool) []string {
	st := p.m.st
	cells, _ := cellsOf(a.V)
	n := len(cells)
	var old []string
	if before != nil {
		old, _ = cellsOf(*before)
	}
	head := st.Accent.Bold(true).Render(a.Name) + "   " + st.Muted.Render(fmt.Sprintf("len %d", max(n, a.V.Len)))
	if n == 0 {
		return []string{head, st.Faint.Render("[ ] empty")}
	}
	cw := 3
	for i, c := range cells {
		cw = max(cw, runewidth.StringWidth(c)+2, len(strconv.Itoa(i))+2)
	}
	// Which pointers point here.
	at := map[int][]string{}
	var names []string
	for name, i := range ptrs {
		if primary && i >= 0 && i < n {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	lo, hi := n, -1
	for _, name := range names {
		i := ptrs[name]
		at[i] = append(at[i], name)
		lo, hi = min(lo, i), max(hi, i)
	}
	fit := max((iw-3)/(cw+1), 1)
	a0 := 0
	if n > fit {
		if hi >= 0 {
			a0 = min(max(lo-1, 0), n-fit)
			if hi >= a0+fit {
				a0 = max(hi-fit+1, 0)
			}
		}
	}
	a1 := min(a0+fit, n)
	edge := st.r.NewStyle().Foreground(st.T.Border)
	hot := st.r.NewStyle().Background(st.T.Highlight).Foreground(st.T.Medium).Bold(true)
	changed := st.r.NewStyle().Foreground(st.T.Accent2).Bold(true)
	var top, mid, bot, idx strings.Builder
	more := func(b *strings.Builder, s string) { b.WriteString(st.Faint.Render(s)) }
	if a0 > 0 {
		more(&top, "  ")
		more(&mid, "… ")
		more(&bot, "  ")
		idx.WriteString("  ")
	}
	top.WriteString(edge.Render("┌"))
	mid.WriteString(edge.Render("│"))
	bot.WriteString(edge.Render("└"))
	idx.WriteString(" ")
	for i := a0; i < a1; i++ {
		c := cells[i]
		pad := cw - runewidth.StringWidth(c)
		text := strings.Repeat(" ", pad/2) + c + strings.Repeat(" ", pad-pad/2)
		sty := st.Text
		switch {
		case len(at[i]) > 0:
			sty = hot
		case old != nil && (i >= len(old) || old[i] != c):
			sty = changed
		}
		mid.WriteString(sty.Render(text) + edge.Render("│"))
		sep := "┬"
		bsep := "┴"
		if i == a1-1 {
			sep, bsep = "┐", "┘"
		}
		top.WriteString(edge.Render(strings.Repeat("─", cw) + sep))
		bot.WriteString(edge.Render(strings.Repeat("─", cw) + bsep))
		is := strconv.Itoa(i)
		ip := cw + 1 - len(is)
		idx.WriteString(st.Faint.Render(strings.Repeat(" ", ip/2) + is + strings.Repeat(" ", ip-ip/2)))
	}
	if a1 < n {
		more(&mid, " …")
	}
	out := []string{head, top.String(), mid.String(), bot.String(), idx.String()}
	// Pointer labels: up to two rows.
	for row := 0; row < 2; row++ {
		var b strings.Builder
		if a0 > 0 {
			b.WriteString("  ")
		}
		b.WriteString(" ")
		any := false
		for i := a0; i < a1; i++ {
			lab := ""
			var sty lipgloss.Style
			if row < len(at[i]) {
				name := at[i][row]
				if row == 1 && len(at[i]) > 2 {
					name = strings.Join(at[i][1:], ",")
				}
				lab = ansi.Truncate(name, cw+1, "…")
				sty = st.r.NewStyle().Foreground(colors[name]).Bold(true)
				any = true
			}
			lp := cw + 1 - runewidth.StringWidth(lab)
			b.WriteString(strings.Repeat(" ", lp/2) + sty.Render(lab) + strings.Repeat(" ", lp-lp/2))
		}
		if any {
			out = append(out, b.String())
		}
	}
	// Pointers past the end (r = len) say so.
	var off []string
	for _, name := range names {
		if i := ptrs[name]; i < a0 || i >= a1 {
			off = append(off, fmt.Sprintf("%s = %d", name, i))
		}
	}
	if len(off) > 0 {
		out = append(out, st.Faint.Render(strings.Join(off, "   ")+" (off screen)"))
	}
	return out
}

// vizGrid: a 2-D list as a table.
func (p *problemView) vizGrid(g viz.Var, iw, room int) []string {
	var rows [][]string
	for _, r := range g.V.Items {
		cs, _ := cellsOf(r)
		rows = append(rows, cs)
	}
	d := shapes.Grid(rows, iw, max(min(room-3, 10), 2), false)
	st := p.m.st
	out := []string{st.Accent.Bold(true).Render(g.Name) + "   " + st.Muted.Render(d.Caption)}
	return append(out, p.m.paintCanvas(d.Canvas)...)
}

// vizMap: a dict as a key → value table, a set as a row of cells.
func (p *problemView) vizMap(mv viz.Var, before *viz.Value, iw int) []string {
	st := p.m.st
	v := mv.V
	edge := st.r.NewStyle().Foreground(st.T.Border)
	fresh := st.r.NewStyle().Foreground(st.T.Medium).Bold(true)
	had := map[string]string{}
	if before != nil {
		for _, kv := range before.Pairs {
			had[kv[0].String()] = kv[1].String()
		}
		for _, x := range before.Items {
			had[x.String()] = ""
		}
	}
	if v.Kind == "set" {
		head := st.Accent.Bold(true).Render(mv.Name) + "   " + st.Muted.Render(fmt.Sprintf("set · %d", v.Len))
		if len(v.Items) == 0 {
			return []string{head, st.Faint.Render("{ } empty")}
		}
		var top, mid, bot strings.Builder
		top.WriteString(edge.Render("╭"))
		mid.WriteString(edge.Render("│"))
		bot.WriteString(edge.Render("╰"))
		shown := 0
		for i, x := range v.Items {
			c := " " + x.String() + " "
			if lipgloss.Width(mid.String())+len(c)+4 > iw {
				break
			}
			sty := st.Text
			if _, ok := had[x.String()]; before != nil && !ok {
				sty = fresh
			}
			sep, bsep := "┬", "┴"
			if i == len(v.Items)-1 {
				sep, bsep = "╮", "╯"
			}
			top.WriteString(edge.Render(strings.Repeat("─", len(c)) + sep))
			mid.WriteString(sty.Render(c) + edge.Render("│"))
			bot.WriteString(edge.Render(strings.Repeat("─", len(c)) + bsep))
			shown++
		}
		out := []string{head, top.String(), mid.String(), bot.String()}
		if shown < v.Len {
			out[2] += st.Faint.Render(fmt.Sprintf(" +%d", v.Len-shown))
		}
		return out
	}
	head := st.Accent.Bold(true).Render(mv.Name) + "   " + st.Muted.Render(fmt.Sprintf("dict · %d", v.Len))
	if len(v.Pairs) == 0 {
		return []string{head, st.Faint.Render("{ } empty")}
	}
	kw, vw := 3, 5
	for _, kv := range v.Pairs {
		kw = max(kw, min(lipgloss.Width(kv[0].String()), 20))
		vw = max(vw, min(lipgloss.Width(kv[1].String()), max(iw-kw-9, 5)))
	}
	cell := func(s string, w int) string {
		return " " + ansi.Truncate(s, w, "…") + strings.Repeat(" ", max(w-lipgloss.Width(s), 0)) + " "
	}
	out := []string{head,
		edge.Render("┌" + strings.Repeat("─", kw+2) + "┬" + strings.Repeat("─", vw+2) + "┐"),
		edge.Render("│") + st.Faint.Render(cell("key", kw)) + edge.Render("│") + st.Faint.Render(cell("value", vw)) + edge.Render("│"),
		edge.Render("├" + strings.Repeat("─", kw+2) + "┼" + strings.Repeat("─", vw+2) + "┤")}
	for i, kv := range v.Pairs {
		if i == 6 && len(v.Pairs) > 7 {
			out = append(out, edge.Render("│")+st.Faint.Render(cell(fmt.Sprintf("⋮ %d more", v.Len-6), kw))+edge.Render("│")+cell("", vw)+edge.Render("│"))
			break
		}
		ks, vs := kv[0].String(), kv[1].String()
		sty := st.Text
		if old, ok := had[ks]; before != nil && (!ok || old != vs) {
			sty = fresh
		}
		out = append(out, edge.Render("│")+sty.Render(cell(ks, kw))+edge.Render("│")+sty.Render(cell(vs, vw))+edge.Render("│"))
	}
	return append(out, edge.Render("└"+strings.Repeat("─", kw+2)+"┴"+strings.Repeat("─", vw+2)+"┘"))
}

// vizScalars: "i = 1   s = 9", the ones that just changed in gold.
func (p *problemView) vizScalars(vs []viz.Var, prev *viz.Step, colors map[string]lipgloss.AdaptiveColor, iw int) []string {
	st := p.m.st
	var parts []string
	for _, v := range vs {
		val := st.Text.Render(ansi.Truncate(v.V.String(), 24, "…"))
		if prev != nil {
			if pv, ok := prev.Var(v.Name); !ok || !pv.Equal(v.V) {
				val = st.r.NewStyle().Foreground(st.T.Medium).Bold(true).Render(ansi.Truncate(v.V.String(), 24, "…"))
			}
		}
		name := st.Muted.Render(v.Name)
		if isPointer(v.Name) {
			name = st.r.NewStyle().Foreground(colors[v.Name]).Render(v.Name)
		}
		parts = append(parts, name+st.Faint.Render(" = ")+val)
	}
	var out []string
	line := ""
	for _, pt := range parts {
		if line != "" && lipgloss.Width(line)+3+lipgloss.Width(pt) > iw {
			out = append(out, line)
			line = ""
		}
		if line != "" {
			line += "   "
		}
		line += pt
	}
	return append(out, line)
}

// vizLists draws each linked-list chain in the heap as boxed nodes with
// arrows, the variables pointing at a node under it.
func (p *problemView) vizLists(s *viz.Step, colors map[string]lipgloss.AdaptiveColor, iw int) []string {
	st := p.m.st
	labels := map[int][]string{}
	for _, lv := range s.Locals {
		if lv.V.Kind == "node" {
			labels[lv.V.ID] = append(labels[lv.V.ID], lv.Name)
		}
	}
	in := map[int]bool{}
	var ids []int
	for id, n := range s.Heap {
		if n.T != "list" {
			continue
		}
		ids = append(ids, id)
		if n.Next != nil {
			in[*n.Next] = true
		}
	}
	sort.Ints(ids)
	var heads []int
	for _, id := range ids {
		if !in[id] {
			heads = append(heads, id)
		}
	}
	drawn := map[int]bool{}
	for _, h := range heads {
		for id := h; ; {
			n := s.Heap[id]
			if n == nil || drawn[id] {
				break
			}
			drawn[id] = true
			if n.Next == nil {
				break
			}
			id = *n.Next
		}
	}
	for _, id := range ids { // a cycle with no head
		if !drawn[id] {
			heads = append(heads, id)
			for x := id; s.Heap[x] != nil && !drawn[x]; {
				drawn[x] = true
				if s.Heap[x].Next == nil {
					break
				}
				x = *s.Heap[x].Next
			}
		}
	}
	// The chain a variable points into first.
	sort.SliceStable(heads, func(i, j int) bool { return chainLen(s, heads[i]) > chainLen(s, heads[j]) })
	out := []string{st.Accent.Bold(true).Render("Linked list") + "   " + st.Muted.Render(fmt.Sprintf("%d nodes", len(ids)))}
	edge := st.r.NewStyle().Foreground(st.T.Border)
	gold := st.r.NewStyle().Foreground(st.T.Medium)
	for ci, h := range heads {
		if ci == 3 {
			out = append(out, st.Faint.Render(fmt.Sprintf("⋮ %d more chains", len(heads)-3)))
			break
		}
		var top, mid, bot strings.Builder
		var lab [2]strings.Builder
		seen := map[int]bool{}
		width := 0
		id := h
		for {
			n := s.Heap[id]
			if n == nil {
				break
			}
			if seen[id] {
				mid.WriteString(gold.Render("↺ " + n.Val.Text))
				break
			}
			seen[id] = true
			val := n.Val.Text
			bw := runewidth.StringWidth(val) + 2
			if width+bw+2+6 > iw {
				mid.WriteString(st.Faint.Render("…"))
				break
			}
			bs := edge
			vs := st.Text
			if len(labels[id]) > 0 {
				bs, vs = gold, gold.Bold(true)
			}
			top.WriteString(bs.Render("╭" + strings.Repeat("─", bw) + "╮"))
			mid.WriteString(bs.Render("│") + vs.Render(" "+val+" ") + bs.Render("│"))
			bot.WriteString(bs.Render("╰" + strings.Repeat("─", bw) + "╯"))
			for r := 0; r < 2; r++ {
				l := ""
				var sty lipgloss.Style
				if r < len(labels[id]) {
					name := labels[id][r]
					if r == 1 && len(labels[id]) > 2 {
						name = strings.Join(labels[id][1:], ",")
					}
					l = ansi.Truncate(name, bw+4, "…")
					sty = st.r.NewStyle().Foreground(colors[labels[id][r]]).Bold(true)
				}
				pad := bw + 2 - runewidth.StringWidth(l)
				lab[r].WriteString(strings.Repeat(" ", max(pad/2, 0)) + sty.Render(l) + strings.Repeat(" ", max(pad-pad/2, 0)) + "   ")
			}
			width += bw + 2
			if n.Next == nil {
				mid.WriteString(st.Faint.Render(" → null"))
				break
			}
			id = *n.Next
			top.WriteString("   ")
			bot.WriteString("   ")
			mid.WriteString(st.Muted.Render(" → "))
			width += 3
		}
		if ci > 0 {
			out = append(out, "")
		}
		out = append(out, top.String(), mid.String(), bot.String())
		for r := 0; r < 2; r++ {
			if strings.TrimSpace(ansi.Strip(lab[r].String())) != "" {
				out = append(out, lab[r].String())
			}
		}
	}
	return out
}

func chainLen(s *viz.Step, id int) int {
	n, seen := 0, map[int]bool{}
	for s.Heap[id] != nil && !seen[id] {
		seen[id] = true
		n++
		if s.Heap[id].Next == nil {
			break
		}
		id = *s.Heap[id].Next
	}
	return n
}

// vizTree draws the tree in the heap, the nodes variables point at lit,
// and says which variable is where.
func (p *problemView) vizTree(s *viz.Step, colors map[string]lipgloss.AdaptiveColor, iw, room int) []string {
	st := p.m.st
	cur := map[int][]string{}
	for _, lv := range s.Locals {
		if lv.V.Kind == "node" {
			cur[lv.V.ID] = append(cur[lv.V.ID], lv.Name)
		}
	}
	child := map[int]bool{}
	var ids []int
	for id, n := range s.Heap {
		if n.T != "tree" {
			continue
		}
		ids = append(ids, id)
		for _, c := range []*int{n.Left, n.Right} {
			if c != nil {
				child[*c] = true
			}
		}
	}
	sort.Ints(ids)
	root := 0
	for _, id := range ids {
		if !child[id] {
			root = id
			break
		}
	}
	if root == 0 {
		return nil
	}
	var build func(id int, depth int) *shapes.TreeNode
	build = func(id int, depth int) *shapes.TreeNode {
		n := s.Heap[id]
		if n == nil || depth > 12 {
			return nil
		}
		t := &shapes.TreeNode{Val: n.Val.Text, Cur: len(cur[id]) > 0}
		if n.Left != nil {
			t.Left = build(*n.Left, depth+1)
		}
		if n.Right != nil {
			t.Right = build(*n.Right, depth+1)
		}
		return t
	}
	tr := shapes.BinaryTree(build(root, 0), iw, max(room-4, 1), false)
	out := []string{st.Accent.Bold(true).Render("Tree") + "   " + st.Muted.Render(tr.Caption)}
	out = append(out, p.m.paintCanvas(tr.Canvas)...)
	var where []string
	var names []string
	for _, lv := range s.Locals {
		if lv.V.Kind == "node" {
			names = append(names, lv.Name)
		}
	}
	for _, name := range names {
		v, _ := s.Var(name)
		where = append(where, st.r.NewStyle().Foreground(colors[name]).Bold(true).Render(name)+st.Faint.Render(" → ")+st.Text.Render(s.Heap[v.ID].Val.Text))
	}
	for _, lv := range s.Locals {
		if lv.V.Kind == "none" && strings.Contains(strings.ToLower(lv.Name), "root") || lv.V.Kind == "none" && lv.Name == "node" {
			where = append(where, st.r.NewStyle().Foreground(colors[lv.Name]).Bold(true).Render(lv.Name)+st.Faint.Render(" → ")+st.Muted.Render("None"))
		}
	}
	if len(where) > 0 {
		out = append(out, "", strings.Join(where, "    "))
	}
	return out
}

// vizStack: the calls, the newest boxed (with what it returns).
func (p *problemView) vizStack(s *viz.Step, iw int) []string {
	st := p.m.st
	edge := st.r.NewStyle().Foreground(st.T.Border)
	gold := st.r.NewStyle().Foreground(st.T.Medium).Bold(true)
	n := len(s.Stack)
	out := []string{st.Accent.Bold(true).Render("Call stack") + "   " + st.Muted.Render(fmt.Sprintf("%d calls", n))}
	from := max(n-5, 0)
	if from > 0 {
		out = append(out, st.Faint.Render(fmt.Sprintf("⋮ %d earlier", from)))
	}
	for i := from; i < n; i++ {
		f := s.Stack[i]
		call := ansi.Truncate(f.Fn+"("+f.Args+")", iw-12, "…")
		if i < n-1 {
			out = append(out, edge.Render("( ")+st.Text.Render(call)+edge.Render(" )"), edge.Render("│"))
			continue
		}
		text := " " + call
		if s.Event == "return" && s.Ret != nil {
			text += "  →  returns " + ansi.Truncate(s.Ret.String(), 16, "…")
		}
		text += " "
		w := runewidth.StringWidth(text)
		out = append(out, gold.Render("╭"+strings.Repeat("─", w)+"╮"), gold.Render("│"+text+"│"), gold.Render("╰"+strings.Repeat("─", w)+"╯"))
	}
	return out
}

// caption says in words what just happened (or, at the end, how it
// ended), at most two lines.
func (p *problemView) caption(t *viz.Trace, s, prev *viz.Step, iw int) []string {
	st := p.m.st
	v := p.viz
	last := v.step == len(t.Steps)-1
	var parts []string
	fn := func(s *viz.Step) string {
		f := s.Stack[len(s.Stack)-1]
		return f.Fn + "(" + f.Args + ")"
	}
	switch {
	case s.Event == "return" && s.Ret != nil:
		parts = append(parts, fn(s)+" returns "+s.Ret.String())
	case prev != nil && len(s.Stack) > len(prev.Stack):
		parts = append(parts, "calls "+fn(s))
	case prev != nil && len(s.Stack) < len(prev.Stack):
		parts = append(parts, "back in "+fn(s))
		parts = append(parts, changes(s, prev)...)
	case prev != nil:
		parts = append(parts, changes(s, prev)...)
	}
	if len(parts) > 3 {
		parts = append(parts[:3], "…")
	}
	text := strings.Join(parts, "; ")
	code := v.code[v.ci]
	if text == "" && s.Line >= 1 && s.Line <= len(code) {
		text = "line " + strconv.Itoa(s.Line) + ": " + strings.TrimSpace(code[s.Line-1])
	}
	out := wrap(st.Text.Render, text, iw, 2)
	if last {
		var end string
		switch {
		case t.Error != "":
			end = st.Bad.Render(ansi.Truncate("✗ "+t.Error+lineOf(t.ErrorLine), iw, "…"))
		case t.Stopped:
			end = st.Warn.Render(fmt.Sprintf("trace stopped at %d steps", len(t.Steps)))
		case t.Result != nil:
			end = st.Good.Render("✓ ") + st.Text.Render(ansi.Truncate("done: returns "+t.Result.String(), iw-2, "…"))
		}
		if end != "" {
			out = append(out[:min(len(out), 1)], end)
		}
	}
	return out
}

func lineOf(n int) string {
	if n <= 0 {
		return ""
	}
	return " (line " + strconv.Itoa(n) + ")"
}

func wrap(render func(...string) string, s string, w, maxLines int) []string {
	ls := strings.Split(ansi.Wordwrap(s, w, " ,;"), "\n")
	if len(ls) > maxLines {
		ls = ls[:maxLines]
		ls[maxLines-1] = ansi.Truncate(ls[maxLines-1], w-1, "") + "…"
	}
	for i, l := range ls {
		ls[i] = render(l)
	}
	return ls
}

// changes describes what changed in the frame since the step before:
// "i moved to 3", "seen now holds 7", "nums[2] became 5".
func changes(s, prev *viz.Step) []string {
	var out []string
	for _, lv := range s.Locals {
		old, ok := prev.Var(lv.Name)
		v := lv.V
		switch {
		case !ok:
			out = append(out, lv.Name+" = "+short(v, s))
		case old.Equal(v):
		case v.Kind == "int" && isPointer(lv.Name) && indexes(s, v):
			out = append(out, lv.Name+" moved to "+v.Text)
		case v.Kind == "set" && old.Kind == "set":
			if add := added(old.Items, v.Items); len(add) > 0 {
				out = append(out, lv.Name+" now holds "+strings.Join(add, ", "))
			} else {
				out = append(out, lv.Name+" lost "+strings.Join(added(v.Items, old.Items), ", "))
			}
		case v.Kind == "dict" && old.Kind == "dict":
			ov := map[string]string{}
			for _, kv := range old.Pairs {
				ov[kv[0].String()] = kv[1].String()
			}
			for _, kv := range v.Pairs {
				if x, ok := ov[kv[0].String()]; !ok || x != kv[1].String() {
					out = append(out, lv.Name+"["+kv[0].String()+"] is now "+kv[1].String())
					break
				}
			}
		case (v.Kind == "list" || v.Kind == "tuple") && old.Kind == v.Kind:
			switch {
			case len(v.Items) == len(old.Items)+1 && prefix(old.Items, v.Items):
				out = append(out, lv.Name+" gained "+v.Items[len(v.Items)-1].String())
			case len(v.Items)+1 == len(old.Items) && prefix(v.Items, old.Items):
				out = append(out, lv.Name+" lost its last item")
			case len(v.Items) == len(old.Items):
				n, at := 0, 0
				for i := range v.Items {
					if !v.Items[i].Equal(old.Items[i]) {
						n, at = n+1, i
					}
				}
				if n == 1 {
					out = append(out, fmt.Sprintf("%s[%d] became %s", lv.Name, at, v.Items[at].String()))
				} else {
					out = append(out, lv.Name+" changed")
				}
			default:
				out = append(out, lv.Name+" changed")
			}
		default:
			out = append(out, lv.Name+" is now "+short(v, s))
		}
	}
	return out
}

func short(v viz.Value, s *viz.Step) string {
	if v.Kind == "node" {
		if n := s.Heap[v.ID]; n != nil {
			return "node " + n.Val.Text
		}
	}
	return ansi.Truncate(v.String(), 24, "…")
}

func prefix(a, b []viz.Value) bool {
	for i := range a {
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}

func added(old, now []viz.Value) []string {
	had := map[string]bool{}
	for _, x := range old {
		had[x.String()] = true
	}
	var out []string
	for _, x := range now {
		if !had[x.String()] {
			out = append(out, x.String())
		}
	}
	return out
}

// ---- the code -----------------------------------------------------------------------

// codePane is "Your code" with the line about to run lit and marked ▶
// (an error's line in red at the end).
func (p *problemView) codePane(w, h int) []string {
	st := p.m.st
	v := p.viz
	code := v.code[v.ci]
	t := v.traces[v.ci]
	cur, bad := 0, 0
	if t != nil && len(t.Steps) > 0 {
		cur = t.Steps[v.step].Line
		if v.step == len(t.Steps)-1 && t.ErrorLine > 0 {
			cur, bad = 0, t.ErrorLine
		}
	}
	iw, ih := w-4, h-2
	focus := max(cur, bad)
	top := 0
	if len(code) > ih {
		top = min(max(focus-ih/2, 0), len(code)-ih)
	}
	nw := len(strconv.Itoa(len(code)))
	hl := st.r.NewStyle().Background(st.T.Highlight)
	badBg := st.r.NewStyle().Background(lipgloss.Color(mix(p.m.pageBase(), st.Hex(st.T.Bad), 0.3)))
	var lines []string
	for i := top; i < min(top+ih, len(code)); i++ {
		n := i + 1
		num := fmt.Sprintf("%*d", nw, n)
		text := ansi.Truncate(code[i], max(iw-nw-4, 1), "…")
		switch n {
		case cur:
			row := st.Accent.Bold(true).Render("▶ ") + hl.Inherit(st.Accent).Bold(true).Render(num+"  ") + p.m.pyHighlight(text, &hl)
			lines = append(lines, row+hl.Render(strings.Repeat(" ", max(iw-lipgloss.Width(row), 0))))
		case bad:
			row := st.Bad.Bold(true).Render("✗ ") + badBg.Inherit(st.Bad).Render(num+"  ") + p.m.pyHighlight(text, &badBg)
			lines = append(lines, row+badBg.Render(strings.Repeat(" ", max(iw-lipgloss.Width(row), 0))))
		default:
			lines = append(lines, "  "+st.Faint.Render(num)+"  "+p.m.pyHighlight(text, nil))
		}
	}
	if len(code) == 0 && v.loading {
		lines = []string{st.Muted.Render("…")}
	}
	return p.m.box("Your code", "Python", lines, w, h, st.T.Medium)
}

var pyToken = regexp.MustCompile(`#.*$|"(?:[^"\\]|\\.)*"?|'(?:[^'\\]|\\.)*'?|\b\d+(?:\.\d+)?\b|\b[A-Za-z_]\w*\b|.`)

var pyKeywords = map[string]bool{"def": true, "class": true, "return": true, "if": true, "elif": true, "else": true, "for": true, "while": true,
	"in": true, "not": true, "and": true, "or": true, "is": true, "break": true, "continue": true, "pass": true, "import": true, "from": true,
	"as": true, "with": true, "lambda": true, "yield": true, "try": true, "except": true, "finally": true, "raise": true, "global": true,
	"nonlocal": true, "del": true, "assert": true}
var pyConsts = map[string]bool{"None": true, "True": true, "False": true, "self": true}
var pyBuiltins = map[string]bool{"len": true, "range": true, "min": true, "max": true, "sum": true, "sorted": true, "enumerate": true,
	"zip": true, "set": true, "dict": true, "list": true, "int": true, "str": true, "abs": true, "float": true, "map": true, "filter": true,
	"reversed": true, "any": true, "all": true, "print": true, "tuple": true, "deque": true, "defaultdict": true, "Counter": true,
	"heapq": true, "heappush": true, "heappop": true, "bool": true, "ord": true, "chr": true, "List": true, "Optional": true}

// pyHighlight colours Python a token at a time, on bg when given.
func (m *Model) pyHighlight(s string, bg *lipgloss.Style) string {
	st := m.st
	base := st.r.NewStyle()
	if bg != nil {
		base = *bg
	}
	paint := func(c lipgloss.AdaptiveColor, bold bool) lipgloss.Style { return base.Foreground(c).Bold(bold) }
	var b strings.Builder
	prevDef := false
	for _, tok := range pyToken.FindAllString(s, -1) {
		sty := base.Foreground(st.T.Text)
		switch c := tok[0]; {
		case c == '#':
			sty = paint(st.T.Faint, false)
		case c == '"' || c == '\'':
			sty = paint(st.T.Easy, false)
		case c >= '0' && c <= '9':
			sty = paint(st.T.Medium, false)
		case pyKeywords[tok]:
			sty = paint(st.T.Accent2, false)
		case pyConsts[tok]:
			sty = paint(st.T.Hard, false)
		case pyBuiltins[tok]:
			sty = paint(st.T.Accent, false)
		case prevDef:
			sty = paint(st.T.Text, true)
		}
		if strings.TrimSpace(tok) != "" {
			prevDef = tok == "def" || tok == "class"
		}
		b.WriteString(sty.Render(tok))
	}
	return b.String()
}
