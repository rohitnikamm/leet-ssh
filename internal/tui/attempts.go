package tui

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/review"
)

// The A card: your earlier attempts at this problem (kept when you rated
// an Accepted, or started over from Review), newest first, with the code.

type attemptsView struct {
	list   []app.Attempt
	cursor int
	scroll int
	hits   hits // the attempts, the code's wheel and the keys, as last drawn
}

type freshMsg struct {
	slug, path string
	kept       int
	err        error
}

// startFresh keeps the current solution as an attempt and writes the
// starter code, for practising a problem again from Review.
func (p *problemView) startFresh() tea.Cmd {
	if err := p.saveEditor(); err != nil {
		return p.edSaveErr(err) // the attempt kept must be what you see
	}
	q, lang, b, slug := p.q, p.lang, p.m.o.Backend, p.slug
	return func() tea.Msg {
		path, kept, err := b.FreshSolution(q, lang)
		return freshMsg{slug, path, kept, err}
	}
}

func (p *problemView) freshDone(msg freshMsg) tea.Cmd {
	if msg.slug != p.slug {
		return nil
	}
	if msg.err != nil {
		return p.m.setFlash("Could not start a fresh file: "+msg.err.Error(), true)
	}
	p.editorReload()
	s := "Fresh file: " + p.m.o.Backend.DisplayPath(msg.path)
	if msg.kept > 0 {
		s += fmt.Sprintf(" · your last code is attempt %d (A)", msg.kept)
	}
	return p.m.setFlash(s, false)
}

func (p *problemView) openAttempts() tea.Cmd {
	list := p.m.o.Backend.Attempts(p.slug)
	if len(list) == 0 {
		return p.m.setFlash("No earlier attempts kept for this problem yet", false)
	}
	// Newest first.
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	p.attempt = &attemptsView{list: list}
	p.modal = modalAttempts
	return nil
}

func (a *attemptsView) key(p *problemView, msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "A":
		p.modal = modalNone
		p.attempt = nil
	case "up", "k":
		a.cursor, a.scroll = max(a.cursor-1, 0), 0
	case "down", "j":
		a.cursor, a.scroll = min(a.cursor+1, len(a.list)-1), 0
	case "pgdown", "J", " ":
		a.scroll += 5
	case "pgup", "K":
		a.scroll = max(a.scroll-5, 0)
	case "enter":
		at := a.list[a.cursor]
		return p.m.setFlash("Attempt "+fmt.Sprint(at.N)+": "+p.m.o.Backend.DisplayPath(at.Path), false)
	}
	return nil
}

func (a *attemptsView) view(p *problemView) string {
	m := p.m
	st := m.st
	cw := min(m.w-4, 110)
	ch := max(m.bodyHeight()-2, 8)
	inner := cw - 6
	now := m.o.Now()
	lines := []string{st.Title.Render("Your attempts") + st.Muted.Render(fmt.Sprintf("  %d kept", len(a.list))), ""}
	listW := min(28, inner/3)
	stacked := inner < 70
	var left []string
	for i, at := range a.list {
		mark := "  "
		ts := st.Text
		if i == a.cursor {
			mark, ts = st.Accent.Render("▌ "), st.Bold
		}
		left = append(left, mark+ts.Render(fmt.Sprintf("Attempt %d", at.N))+st.Muted.Render(" "+ansi.Truncate(at.Lang+" · "+review.Ago(at.At, now), max(listW-12, 4), "…")))
	}
	codeH := ch - 6
	if stacked {
		codeH -= len(left) + 1
	}
	codeW := inner - listW - 2
	if stacked {
		codeW = inner
	}
	var code []string
	if b, err := os.ReadFile(a.list[a.cursor].Path); err == nil {
		src := strings.Split(strings.ReplaceAll(strings.TrimRight(string(b), "\n"), "\t", "    "), "\n")
		a.scroll = max(0, min(a.scroll, len(src)-1))
		for i := a.scroll; i < len(src) && len(code) < max(codeH, 3); i++ {
			code = append(code, st.Faint.Render(fmt.Sprintf("%3d ", i+1))+st.Text.Render(ansi.Truncate(src[i], codeW-4, "…")))
		}
	} else {
		code = []string{st.Bad.Render("Could not read " + m.o.Backend.DisplayPath(a.list[a.cursor].Path))}
	}
	// The regions, in the card's lines (inside its border and padding,
	// added below): each attempt picks it, the wheel scrolls the code or
	// moves through the attempts.
	var hs hits
	pick := func(i int) func() tea.Cmd {
		return func() tea.Cmd { a.cursor, a.scroll = i, 0; return nil }
	}
	step := func(dir int) tea.Cmd {
		a.cursor, a.scroll = max(0, min(a.cursor+dir, len(a.list)-1)), 0
		return nil
	}
	scroll := func(dir int) tea.Cmd { a.scroll = max(a.scroll+3*dir, 0); return nil }
	top := len(lines)
	if stacked {
		for i := range left {
			hs.click(0, top+i, inner, 1, pick(i))
		}
		hs.wheel(0, top, inner, len(left), step)
		hs.wheel(0, top+len(left)+1, inner, len(code), scroll)
		lines = append(lines, left...)
		lines = append(lines, "")
		lines = append(lines, code...)
	} else {
		for i := range left {
			hs.click(0, top+i, listW, 1, pick(i))
		}
		hs.wheel(0, top, listW, len(left), step)
		hs.wheel(listW+2, top, codeW, len(code), scroll)
		for len(left) < len(code) {
			left = append(left, "")
		}
		for i := range left {
			l := left[i]
			pad := strings.Repeat(" ", max(listW-lipgloss.Width(l), 0))
			c := ""
			if i < len(code) {
				c = code[i]
			}
			lines = append(lines, ansi.Truncate(l, listW, "…")+pad+"  "+c)
		}
	}
	send := func(k tea.KeyMsg) tea.Cmd {
		if p.attempt != a || p.modal != modalAttempts {
			return nil
		}
		cmd, _ := p.handleKey(k)
		return cmd
	}
	hint, keys := hintLine(st, []hintKey{
		{key: "↑↓", desc: "attempt"},
		{key: "space", desc: "scroll", press: "J"},
		{key: "enter", desc: "show path", press: "enter"},
		{key: "esc", desc: "close", press: "esc"},
	}, inner, send)
	if len(lines) > ch-3 {
		lines = lines[:max(ch-3, 1)]
	}
	// Inside the border and padding (0, 2); what was cut off takes none.
	a.hits = nil
	a.hits.place(hs, 3, 1, rect{3, 1, 3 + inner, 1 + len(lines)})
	a.hits = append(a.hits, keys.moved(3, 1+len(lines)+1)...)
	lines = append(lines, "", hint)
	return st.Card.BorderForeground(st.T.Accent).Padding(0, 2).Width(cw - 2).Render(strings.Join(lines, "\n"))
}
