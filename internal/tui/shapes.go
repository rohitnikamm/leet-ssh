package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/rohitnikamm/leet/internal/shapes"
)

// The run input card draws the case the cursor is in beside (or under)
// the text: a TreeNode as a tree, a ListNode as a chain with its cycle, a
// grid as land and water, intervals on a line, a graph, an array or a
// string with its indices. It redraws as you type; a value that doesn't
// parse says where and why, with the last good drawing dimmed behind.

// params is how each of the question's parameters is drawn.
func (p *problemView) params() []shapes.Param {
	if p.q == nil {
		return nil
	}
	return shapes.Detect(p.q.MetaDataJSON, p.q.Slug, p.q.TagNames())
}

// drawable says whether any parameter has a drawing.
func drawable(ps []shapes.Param) bool {
	for _, pr := range ps {
		if pr.Shape != shapes.None && pr.Shape != shapes.Pos {
			return true
		}
	}
	return false
}

// inputBox is the run input card's layout for a w×h screen.
type inputBox struct {
	taW, taH int // the text
	shW, shH int // the drawing (0: none)
	side     bool
}

func (p *problemView) inputBox() inputBox {
	w, h := p.w, p.h
	plainBox := inputBox{taW: max(min(w-10, 90), 10), taH: max(min(h-9, 14), 3)}
	if !drawable(p.params()) {
		return plainBox
	}
	inner := max(min(w-10, 150), 10)
	if inner >= 96 {
		taW := min(max(inner*2/5, 36), 56)
		taH := max(min(h-9, 20), 3)
		return inputBox{taW: taW, taH: taH, shW: inner - taW - 3, shH: taH, side: true}
	}
	taH := min(max((h-9)/4, 3), 6)
	shH := h - 9 - taH - 1
	if shH < 5 {
		return plainBox
	}
	return inputBox{taW: inner, taH: taH, shW: inner, shH: shH}
}

// sizeInput fits the text box to the screen.
func (p *problemView) sizeInput() {
	b := p.inputBox()
	p.input.SetWidth(b.taW)
	p.input.SetHeight(b.taH)
}

// inputCard is the whole run input card.
func (p *problemView) inputCard() string {
	st := p.m.st
	b := p.inputBox()
	keys := "esc save & close · ctrl+r reset to the examples"
	for _, pr := range p.params() {
		if pr.Shape == shapes.Heap {
			keys += " · ctrl+t heap as a tree"
			break
		}
	}
	head := st.Section.Render("Run input") + "  " + st.Muted.Render(ansi.Truncate("one argument per line; cases follow each other", max(b.taW+b.shW-11, 0), "…")) + "\n" +
		st.Muted.Render(ansi.Truncate(keys, max(b.taW+b.shW+3*boolInt(b.side), 1), "…")) + "\n\n"
	text := p.input.View()
	if b.shW == 0 {
		return st.Card.Padding(1, 2).Render(head + text)
	}
	sv := p.shapesView(b.shW, b.shH)
	for i, l := range sv {
		sv[i] = l + strings.Repeat(" ", max(b.shW-ansi.StringWidth(l), 0))
	}
	for len(sv) < b.shH {
		sv = append(sv, strings.Repeat(" ", b.shW))
	}
	draw := strings.Join(sv, "\n")
	var body string
	if b.side {
		body = lipgloss.JoinHorizontal(lipgloss.Top, fit(text, b.taW, b.taH), "   ", draw)
	} else {
		body = fit(text, b.taW, b.taH) + "\n\n" + draw
	}
	return st.Card.Padding(1, 2).Render(head + body)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// shapesView draws the case the cursor is in, in w×h cells.
func (p *problemView) shapesView(w, h int) []string {
	st := p.m.st
	ps := p.params()
	per := max(len(ps), 1)
	lines := strings.Split(p.input.Value(), "\n")
	row := p.input.Line()
	ci := row / per
	cases := max((len(lines)+per-1)/per, 1)
	var out []string

	// Case tabs: "Case 1  Case 2 …", the current one lifted.
	var tabs []string
	tw := 0
	for i := 0; i < cases; i++ {
		t := " Case " + strconv.Itoa(i+1) + " "
		s := st.Muted.Render(t)
		if i == ci {
			s = st.r.NewStyle().Background(st.T.Highlight).Foreground(st.T.Text).Bold(true).Render(t)
		}
		if tw+len(t)+1 > w {
			tabs = append(tabs, st.Faint.Render("…"))
			break
		}
		tabs = append(tabs, s)
		tw += len(t) + 1
	}
	out = append(out, strings.Join(tabs, " "))
	if h >= 10 {
		out = append(out, "")
	}

	pos := -1
	for j, pr := range ps {
		if pr.Shape == shapes.Pos {
			if i := ci*per + j; i < len(lines) {
				if n, err := strconv.Atoi(strings.TrimSpace(lines[i])); err == nil {
					pos = n
				}
			}
		}
	}
	// Each parameter: its name, its drawing (or why not), its caption.
	block := func(j int, budget int) []string {
		pr := ps[j]
		idx := ci*per + j
		val := ""
		if idx < len(lines) {
			val = lines[idx]
		}
		label := st.Muted.Render(pr.Name + " =")
		o := shapes.Options{Pos: pos, AsTree: p.heapTree, Partial: idx == row}
		d, err := shapes.Draw(pr, val, w, max(budget-2, 1), o)
		if pr.Shape == shapes.None || pr.Shape == shapes.Pos || (d == nil && err == nil) {
			return []string{label + " " + st.Text.Render(ansi.Truncate(strings.TrimSpace(val), max(w-len(pr.Name)-3, 1), "…"))}
		}
		key := strconv.Itoa(idx)
		res := []string{label}
		if err != nil {
			res = append(res, p.parseErr(val, err, w)...)
			if good, ok := p.inputGood[key]; ok {
				o.Partial, o.Dim = true, true // it drew while being typed
				if g, _ := shapes.Draw(pr, good, w, max(budget-6, 1), o); g != nil {
					res = append(res, "")
					res = append(res, p.m.paintCanvas(g.Canvas)...)
					res = append(res, st.Faint.Render("the last good value, dimmed"))
				}
			}
			return res
		}
		if p.inputGood == nil {
			p.inputGood = map[string]string{}
		}
		p.inputGood[key] = val
		res = append(res, p.m.paintCanvas(d.Canvas)...)
		return append(res, st.Faint.Render(ansi.Truncate(d.Caption, w, "…")))
	}
	var all []string
	for j := range ps {
		all = append(all, block(j, h-len(out))...)
		if j < len(ps)-1 {
			all = append(all, "")
		}
	}
	if len(out)+len(all) > h {
		// Too tall: only the parameter the cursor is on.
		all = block(min(row%per, len(ps)-1), h-len(out))
	}
	out = append(out, all...)
	for i, l := range out {
		out[i] = ansi.Truncate(l, w, "")
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// parseErr shows a value that doesn't parse: the text around the
// mistake, a mark under it, and the reason.
func (p *problemView) parseErr(val string, err error, w int) []string {
	st := p.m.st
	bad := st.Bad
	pe, ok := err.(*shapes.ParseError)
	if !ok {
		return []string{bad.Render("✗ " + ansi.Truncate(err.Error(), w-2, "…"))}
	}
	text := strings.TrimRight(val, " ")
	col := min(pe.Col, len(text))
	from := 0
	if col > w-4 {
		from = col - (w - 4) + 1
	}
	shown := ansi.Truncate(text[from:], w, "…")
	mark := strings.Repeat(" ", col-from) + strings.Repeat("▔", max(min(pe.Len, w-(col-from)), 1))
	return []string{
		st.Text.Render(shown),
		bad.Render(mark),
		bad.Bold(true).Render("✗ ") + bad.Render(ansi.Truncate(pe.Msg, max(w-2, 1), "…")),
	}
}

// paintCanvas styles a drawing's cells by kind. Nodes are pills: a label
// on a soft background with half blocks for rounded ends; without colour
// they are [label].
func (m *Model) paintCanvas(c *shapes.Canvas) []string {
	st := m.st
	plain := m.o.Renderer.ColorProfile() == termenv.Ascii
	base := m.pageBase()
	hex := st.Hex
	text, muted, faint := hex(st.T.Text), hex(st.T.Muted), hex(st.T.Faint)
	type look struct {
		fg, bg string
		bold   bool
	}
	looks := map[shapes.Kind]look{
		shapes.Text:    {fg: text},
		shapes.Muted:   {fg: muted},
		shapes.Faint:   {fg: faint},
		shapes.Edge:    {fg: mix(muted, base, 0.35)},
		shapes.EdgeDim: {fg: mix(faint, base, 0.45)},
		shapes.Node:    {fg: text, bg: mix(base, hex(st.T.Accent), 0.24), bold: true},
		shapes.NodeHot: {fg: text, bg: mix(base, hex(st.T.Bad), 0.5), bold: true},
		shapes.NodeCur: {fg: text, bg: mix(base, hex(st.T.Medium), 0.5), bold: true},
		shapes.NodeDim: {fg: mix(faint, base, 0.3), bg: mix(base, text, 0.06)},
		shapes.Gold:    {fg: hex(st.T.Medium)},
		shapes.Bad:     {fg: hex(st.T.Bad)},
		shapes.Land:    {fg: text, bg: mix(base, hex(st.T.Good), 0.42), bold: true},
		shapes.Water:   {fg: muted, bg: mix(base, hex(st.T.Accent2), 0.16)},
		shapes.ToneA:   {fg: text, bg: mix(base, text, 0.13)},
		shapes.ToneB:   {fg: text, bg: mix(base, text, 0.08)},
		shapes.Bar0:    {fg: hex(st.T.Accent)},
		shapes.Bar1:    {fg: hex(st.T.Accent2)},
		shapes.Bar2:    {fg: hex(st.T.Easy)},
		shapes.Bar3:    {fg: hex(st.T.Medium)},
	}
	out := make([]string, c.H)
	for y, row := range c.C {
		var b strings.Builder
		var run []rune
		var cur look
		curBold := false
		flush := func() {
			if len(run) == 0 {
				return
			}
			s := string(run)
			run = run[:0]
			if plain || (cur.fg == "" && cur.bg == "") {
				if curBold && !plain {
					s = st.r.NewStyle().Bold(true).Render(s)
				}
				b.WriteString(s)
				return
			}
			sty := st.r.NewStyle().Bold(curBold)
			if cur.fg != "" {
				sty = sty.Foreground(lipgloss.Color(cur.fg))
			}
			if cur.bg != "" {
				sty = sty.Background(lipgloss.Color(cur.bg))
			}
			b.WriteString(sty.Render(s))
		}
		last := 0
		for x, cl := range row {
			if cl.R != 0 {
				last = x + 1
			}
		}
		for _, cl := range row[:last] {
			if cl.R == -1 {
				continue
			}
			r := cl.R
			lk := looks[cl.K]
			bold := cl.Bold || lk.bold
			if r == 0 {
				r, lk, bold = ' ', look{}, false
			}
			if (r == '▐' || r == '▌') && lk.bg != "" {
				// A pill's rounded end: the node's colour, no background.
				lk = look{fg: lk.bg}
				bold = false
				if plain {
					r = map[rune]rune{'▐': '[', '▌': ']'}[r]
				}
			}
			if plain && (r == '█') {
				r = '='
			}
			if lk != cur || bold != curBold {
				flush()
				cur, curBold = lk, bold
			}
			run = append(run, r)
		}
		flush()
		out[y] = b.String()
	}
	return out
}

// treeDiffLines draws the expected tree and yours side by side for a
// Wrong Answer whose answer is a tree, the nodes that differ in red; nil
// when the answer isn't a tree or the two don't fit.
func (m *Model) treeDiffLines(q interface{ ReturnType() string }, output, expected string, w int) []string {
	if q == nil || !strings.EqualFold(q.ReturnType(), "TreeNode") {
		return nil
	}
	got, e1 := shapes.ParseTree(output, false)
	want, e2 := shapes.ParseTree(expected, false)
	if e1 != nil || e2 != nil {
		return nil
	}
	a, b, ok := shapes.TreeDiff(want, got, w, 9)
	if !ok {
		return nil
	}
	st := m.st
	la, lb := m.paintCanvas(a.Canvas), m.paintCanvas(b.Canvas)
	half := (w - 4) / 2
	out := []string{st.Good.Bold(true).Render(fmt.Sprintf("%-*s", half+4, "Expected")) + st.Bad.Bold(true).Render("Yours")}
	for i := 0; i < max(len(la), len(lb)); i++ {
		l, r := "", ""
		if i < len(la) {
			l = la[i]
		}
		if i < len(lb) {
			r = lb[i]
		}
		out = append(out, l+strings.Repeat(" ", max(half+4-ansi.StringWidth(l), 1))+r)
	}
	return out
}
