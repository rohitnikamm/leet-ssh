package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rohitnikamm/leet/internal/app"
)

// Staying in step with leetcode.com: a sync when the session starts and
// every two minutes after, so a problem solved on the website shows its ✓
// here (lists, Home, dials, the tree) within a couple of minutes.

const syncEvery = 2 * time.Minute

type syncTickMsg struct{}
type syncMsg struct {
	res app.SyncResult
	err error
}

func (m *Model) syncNow() tea.Cmd {
	if m.o.NoFetch {
		return nil
	}
	b, ctx := m.o.Backend, m.ctx
	return func() tea.Msg {
		res, err := b.Sync(ctx)
		return syncMsg{res, err}
	}
}

func (m *Model) syncUpdate(msg syncMsg) tea.Cmd {
	next := tea.Tick(syncEvery, func(time.Time) tea.Msg { return syncTickMsg{} })
	if msg.err != nil {
		return next // quiet: the next one will try again
	}
	if m.synced == nil {
		m.synced = map[string]string{}
	}
	for k, v := range msg.res.Statuses {
		if v == "ac" || m.synced[k] == "" || msg.res.Full {
			m.synced[k] = v
		}
	}
	newly := m.applySynced(msg.res.Statuses)
	if len(newly) > 0 {
		for _, c := range m.curated {
			c.rebuild()
		}
		m.all.rebuild()
	}
	if len(newly) > 0 || len(msg.res.Solved) > 0 {
		return tea.Batch(next, m.loadProfile(true))
	}
	return next
}

// applySynced puts statuses on the loaded problems ("ac" always, "notac"
// over no status) and returns the ones that turned solved.
func (m *Model) applySynced(st map[string]string) []string {
	var newly []string
	for i := range m.problems {
		p := &m.problems[i]
		want, ok := st[p.Slug]
		if !ok || want == p.Status {
			continue
		}
		switch {
		case want == "ac":
			p.Status = "ac"
			newly = append(newly, p.Slug)
		case want == "notac" && p.Status == "":
			p.Status = "notac"
		default:
			continue
		}
		m.bySlug[p.Slug] = *p
	}
	return newly
}
