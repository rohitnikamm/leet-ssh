package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rohitnikamm/leet/internal/app"
)

// Staying in step with leetcode.com: a sync when the session starts and
// every sync_interval after (two minutes unless Settings says otherwise),
// so a problem solved on the website shows its ✓ here (lists, Home, dials,
// the tree) soon after.

const syncEvery = 2 * time.Minute

// syncIntervals are sync_interval's values; 0 is off.
var syncIntervals = map[string]time.Duration{"1m": time.Minute, "2m": 2 * time.Minute, "5m": 5 * time.Minute, "15m": 15 * time.Minute, "off": 0}

func syncInterval(v string) time.Duration {
	if d, ok := syncIntervals[v]; ok {
		return d
	}
	return syncEvery
}

// Ticks and results carry the generation they were started in; changing the
// interval starts a new one, so the old loop stops instead of doubling up.
type syncTickMsg struct{ gen int }
type syncMsg struct {
	res    app.SyncResult
	err    error
	gen    int
	news   app.NewReport // a look for new problems no session has shown yet
	hasNew bool
}

func (m *Model) syncNow() tea.Cmd {
	if m.o.NoFetch || m.syncEvery == 0 {
		return nil
	}
	b, ctx, gen := m.o.Backend, m.ctx, m.syncGen
	return func() tea.Msg {
		res, err := b.Sync(ctx)
		news, ok := b.TakeNews()
		return syncMsg{res: res, err: err, gen: gen, news: news, hasNew: ok}
	}
}

// setSyncInterval applies a new sync_interval now.
func (m *Model) setSyncInterval(d time.Duration) tea.Cmd {
	m.syncEvery = d
	m.syncGen++
	if d == 0 || m.o.NoFetch {
		return nil
	}
	gen := m.syncGen
	return tea.Tick(d, func(time.Time) tea.Msg { return syncTickMsg{gen} })
}

func (m *Model) syncUpdate(msg syncMsg) tea.Cmd {
	var next tea.Cmd
	if msg.gen == m.syncGen && m.syncEvery > 0 {
		gen := m.syncGen
		next = tea.Tick(m.syncEvery, func(time.Time) tea.Msg { return syncTickMsg{gen} })
	}
	if msg.hasNew {
		next = tea.Batch(next, m.newsUpdate(newsMsg{rep: msg.news}))
	}
	if msg.err != nil {
		return tea.Batch(next, m.noteNet(msg.err)) // quiet: the next one will try again
	}
	if m.off.on && msg.gen >= 0 {
		next = tea.Batch(next, m.setOffline(false))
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
		m.starred.rebuild()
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
