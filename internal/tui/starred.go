package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/lists"
)

// The Starred tab: the user's own LeetCode lists (Favorite first) on the
// left, the picked list's problems on the right, as NeetCode 150 draws
// its patterns. A ★ marks a starred problem's row in every other list.

// starsState is the lists as the backend last gave them.
type starsState struct {
	lists   []app.StarList
	of      map[string][]string // problem slug -> the names of the lists holding it
	more    int                 // lists LeetCode left out
	loading bool
	loaded  bool      // read from LeetCode in this session
	at      time.Time // when
	err     error     // the latest read's
}

type starsMsg struct {
	lists []app.StarList
	err   error
}

// starsStaleAfter: opening Starred reads the lists again after this.
const starsStaleAfter = 10 * time.Minute

const starredEmpty = "Nothing here yet · + on any problem saves it here"

func (m *Model) isStarred(slug string) bool { return len(m.stars.of[slug]) > 0 }

// starredList is every starred problem as one list (Home's card); false
// when none is.
func (m *Model) starredList() (lists.List, bool) {
	var slugs []string
	seen := map[string]bool{}
	for _, l := range m.stars.lists {
		for _, s := range l.Slugs {
			if !seen[s] {
				seen[s] = true
				slugs = append(slugs, s)
			}
		}
	}
	l := lists.List{Key: "starred", Name: "Starred", Groups: []lists.Group{{Name: "Starred", Slugs: slugs}}}
	return l, len(slugs) > 0
}

// starsOf is the names of the lists holding slug, in list order.
func (m *Model) starsOf(slug string) []string { return m.stars.of[slug] }

// applyStars shows new lists everywhere.
func (m *Model) applyStars(ls []app.StarList) {
	m.stars.lists = ls
	m.stars.of = map[string][]string{}
	for _, l := range ls {
		for _, s := range l.Slugs {
			m.stars.of[s] = append(m.stars.of[s], l.Name)
		}
	}
	m.starred.setLists(ls)
}

// loadStars sends the waiting changes and reads the lists from LeetCode.
func (m *Model) loadStars() tea.Cmd {
	if m.stars.loading || m.o.NoFetch || !m.o.Backend.SignedIn() {
		return nil
	}
	m.stars.loading = true
	b := m.o.Backend
	return func() tea.Msg {
		ls, err := b.RefreshStars(context.Background())
		return starsMsg{lists: ls, err: err}
	}
}

func (m *Model) starsUpdate(msg starsMsg) tea.Cmd {
	m.stars.loading = false
	m.stars.err = msg.err
	if msg.err == nil {
		m.stars.loaded, m.stars.at = true, m.o.Now()
	}
	m.stars.more = m.o.Backend.MoreStarLists()
	m.applyStars(msg.lists)
	return nil
}

func (m *Model) starsStale() bool {
	return !m.stars.loaded || m.o.Now().Sub(m.stars.at) > starsStaleAfter
}

// starredView is the Starred tab.
type starredView struct {
	m    *Model
	c    *curatedView // nil while there are no lists
	w, h int
	hits hits
}

func newStarredView(m *Model) *starredView { return &starredView{m: m} }

func (s *starredView) setLists(ls []app.StarList) {
	if len(ls) == 0 {
		s.c = nil
		return
	}
	l := lists.List{Key: "starred", Name: "Starred"}
	for _, x := range ls {
		l.Groups = append(l.Groups, lists.Group{Name: x.Name, Slugs: x.Slugs})
	}
	if s.c != nil {
		s.c.setList(l)
		return
	}
	s.c = newCuratedView(s.m, l)
	s.c.note = func() string {
		if n := s.m.stars.more; n > 0 {
			return fmt.Sprintf("+%d more on leetcode.com", n)
		}
		return ""
	}
	s.c.plist.SetDelegate(problemDelegate{st: &s.m.st, showRate: true}) // every row is starred: no ★
	s.c.empty = starredEmpty
	s.c.resize(s.w, s.h)
}

func (s *starredView) rebuild() {
	if s.c != nil {
		s.c.rebuild()
	}
}

func (s *starredView) resize(w, h int) {
	s.w, s.h = w, h
	if s.c != nil {
		s.c.resize(w, h)
	}
}

func (s *starredView) typing() bool { return s.c != nil && s.c.typing() }

func (s *starredView) handleKey(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "n" && !s.typing() {
		return s.m.openSaver("")
	}
	if s.c == nil {
		if k := msg.String(); k == "q" || k == "esc" {
			s.m.tab = tabHome
		}
		return nil
	}
	return s.c.handleKey(msg)
}

func (s *starredView) view() string {
	if s.c != nil {
		v := s.c.view()
		s.hits = s.c.hits
		return v
	}
	s.hits = nil
	st, m := s.m.st, s.m
	var msg string
	switch {
	case !m.o.Backend.SignedIn():
		msg = st.Muted.Render("Sign in to see your LeetCode lists")
	case m.stars.loading:
		msg = m.spin.View() + st.Muted.Render(" Reading your lists from LeetCode…")
	case m.stars.err != nil:
		msg = st.Muted.Render("Your lists show here once LeetCode can be reached")
	default:
		msg = st.Muted.Render("No lists yet · + on any problem starts one")
	}
	inner := max(s.w-4, 1)
	lines := []string{st.Section.Render("Starred"), "", msg}
	for i, l := range lines {
		lines[i] = lipgloss.PlaceHorizontal(inner, lipgloss.Center, l)
	}
	body := strings.Join(vcenter(lines, max(s.h-2, 1)), "\n")
	return st.Pane.Width(max(s.w-2, 1)).Height(max(s.h-2, 1)).Render(body)
}
