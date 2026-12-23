package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/lists"
)

// New problems: leet serve looks once a day (and R looks now) for problems
// LeetCode or NeetCode added; a toast says what it found, the rows show a
// "new" badge for a week, and the All tab's f filter has New.

type newsMsg struct {
	rep    app.NewReport
	err    error
	forced bool // R asked: say so even when there's nothing
}

// checkNew looks now (after R; the list was just fetched).
func (m *Model) checkNew() tea.Cmd {
	b, ctx := m.o.Backend, m.ctx
	return func() tea.Msg {
		rep, err := b.CheckNew(ctx, true)
		if !rep.Empty() {
			b.TakeNews() // shown here: not again in another session
		}
		return newsMsg{rep, err, true}
	}
}

// newsUpdate shows a look's report and applies it.
func (m *Model) newsUpdate(msg newsMsg) tea.Cmd {
	if msg.rep.Empty() {
		if msg.forced && msg.err == nil {
			return m.setFlash("Up to date: no new problems on LeetCode or NeetCode", false)
		}
		return nil
	}
	m.newSet = m.o.Backend.NewProblems()
	if len(msg.rep.Lists) > 0 {
		m.curated[0].setList(lists.NeetCode150())
		m.curated[1].setList(lists.Blind75())
	}
	text := msg.rep.Summary(func(slug string) string { return m.problem(slug).Title })
	if len(msg.rep.Problems) > 0 {
		text += " · All › f New lists them"
	}
	text = "✦ " + text
	for _, p := range msg.rep.Problems {
		if _, ok := m.bySlug[p.Slug]; !ok && !m.loading {
			// The cache has them now: load it, then say so.
			m.newsFlash = text
			return m.loadProblems(false)
		}
	}
	m.SetProblems(m.problems)
	return m.setFlash(text, false)
}
