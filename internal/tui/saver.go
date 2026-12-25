package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/app"
)

// The save card (+ on a problem, or a click on its ★): the user's
// LeetCode lists, Favorite first, each ticked when it holds the problem.
// enter adds or removes, n names a new list, esc closes. The change shows
// at once; the backend sends it to LeetCode (later, when offline).

const signInToStar = "Sign in to save problems to your LeetCode lists"

type saver struct {
	slug   string // "" when it only makes a list (n in Starred)
	cursor int    // a list, or len(lists): "New list…"
	top    int    // the first list row drawn, when they don't all fit
	naming bool
	name   []rune
	busy   bool   // LeetCode is making the list
	err    string // the latest failure
	hits   hits
}

type newListMsg struct {
	card *saver // the card that asked
	list app.StarList
	err  error
}

// openSaver opens the card for slug ("" to name a new list at once).
func (m *Model) openSaver(slug string) tea.Cmd {
	if !m.o.Backend.SignedIn() {
		return m.setFlash(signInToStar, false)
	}
	m.saver = &saver{slug: slug, naming: slug == ""}
	return nil
}

func (s *saver) key(m *Model, msg tea.KeyMsg) tea.Cmd {
	if s.naming {
		switch msg.Type {
		case tea.KeyEsc:
			if s.slug == "" {
				m.saver = nil
				return nil
			}
			s.naming, s.name, s.err = false, nil, ""
		case tea.KeyEnter:
			return s.create(m)
		case tea.KeyBackspace:
			if len(s.name) > 0 {
				s.name = s.name[:len(s.name)-1]
			}
		case tea.KeySpace:
			s.typeName([]rune{' '})
		case tea.KeyRunes:
			s.typeName(msg.Runes)
		}
		return nil
	}
	n := len(m.stars.lists)
	s.cursor = min(s.cursor, n) // the lists may have been read again, fewer
	switch msg.String() {
	case "esc", "q", "+":
		m.saver = nil
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, n)
	case "n":
		s.naming, s.cursor, s.err = true, n, ""
	case "enter", " ":
		if s.cursor == n {
			s.naming, s.err = true, ""
			return nil
		}
		return s.toggle(m, m.stars.lists[s.cursor])
	}
	return nil
}

// typeName adds rs to the name: one line (breaks and tabs are spaces,
// other control characters dropped), at most maxListName runes.
func (s *saver) typeName(rs []rune) {
	for _, r := range rs {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			r = ' '
		case unicode.IsControl(r):
			continue
		}
		if len(s.name) >= maxListName {
			return
		}
		s.name = append(s.name, r)
	}
}

const maxListName = 60

// toggle puts the problem in list l, or takes it out.
func (s *saver) toggle(m *Model, l app.StarList) tea.Cmd {
	on := !slices.Contains(l.Slugs, s.slug)
	if err := m.o.Backend.SetStar(l.Slug, s.slug, on); err != nil {
		s.err = err.Error()
		return nil
	}
	s.err = ""
	m.applyStars(m.o.Backend.StarLists())
	return nil
}

func (s *saver) create(m *Model) tea.Cmd {
	name := strings.TrimSpace(string(s.name))
	if name == "" || s.busy {
		return nil
	}
	s.busy, s.err = true, ""
	b := m.o.Backend
	return func() tea.Msg {
		l, err := b.NewStarList(context.Background(), name)
		return newListMsg{card: s, list: l, err: err}
	}
}

// created is LeetCode's answer to a new list: the problem goes in it.
func (m *Model) newListUpdate(msg newListMsg) tea.Cmd {
	s := msg.card
	if s != m.saver || s == nil {
		// That card is gone: the list shows, nothing goes in it.
		if msg.err == nil {
			m.applyStars(m.o.Backend.StarLists())
		}
		return nil
	}
	s.busy = false
	if msg.err != nil {
		s.err = msg.err.Error()
		if app.IsOffline(msg.err) {
			s.err = "You're offline · a new list needs LeetCode"
		}
		return nil
	}
	if s.slug != "" {
		_ = m.o.Backend.SetStar(msg.list.Slug, s.slug, true)
	}
	m.applyStars(m.o.Backend.StarLists())
	if s.slug == "" {
		m.saver = nil
		return m.setFlash(fmt.Sprintf("Made the list %s on LeetCode", msg.list.Name), false)
	}
	s.naming, s.name = false, nil
	for i, l := range m.stars.lists {
		if l.Slug == msg.list.Slug {
			s.cursor = i
		}
	}
	return nil
}

func (s *saver) view(m *Model) string {
	st := m.st
	cw := min(m.w-4, 52)
	inner := cw - 6
	var lines []string
	if s.slug != "" {
		p := m.problem(s.slug)
		head := st.Title.Render("Save to a list") + st.Muted.Render(fmt.Sprintf("   %s. %s", p.FrontendID, p.Title))
		lines = append(lines, ansi.Truncate(head, inner, "…"))
	} else {
		lines = append(lines, st.Title.Render("New list"))
	}
	lines = append(lines, st.Muted.Render("Your lists on LeetCode"), "")
	send := func(k tea.KeyMsg) tea.Cmd {
		if m.saver != s {
			return nil
		}
		return s.key(m, k)
	}
	note := ""
	if s.err != "" {
		note = st.Bad.Render(ansi.Truncate(s.err, inner, "…"))
	} else if m.off.on || m.o.Backend.PendingStars() > 0 {
		note = st.Muted.Render(ansi.Truncate("Saved here · goes to LeetCode when it's back", inner, "…"))
	}
	var rs hits
	if s.slug != "" {
		n := len(m.stars.lists)
		if n == 0 && m.stars.loading {
			lines = append(lines, "  "+m.spin.View()+st.Muted.Render(" Reading your lists from LeetCode…"))
		}
		// The rows that fit: the card's border and padding (4), the lines
		// above, "New list…", the note, a blank and the hints.
		fit := m.bodyHeight() - 4 - len(lines) - 1 - 2
		if note != "" {
			fit--
		}
		from, to := 0, n
		if n > fit {
			k := max(fit-2, 1) // a row each for "↑ more" and "↓ more"
			cur := min(s.cursor, n-1)
			s.top = min(max(s.top, cur-k+1), cur)
			s.top = max(min(s.top, n-k), 0)
			from, to = s.top, s.top+k
		}
		if from > 0 {
			lines = append(lines, st.Faint.Render(fmt.Sprintf("  ↑ %d more", from)))
		}
		for i := from; i < to; i++ {
			l := m.stars.lists[i]
			in := slices.Contains(l.Slugs, s.slug)
			star, mark := st.Muted.Render("☆ "), "  "
			if in {
				star, mark = st.Medium.Render("★ "), st.Good.Render("✓")+" "
			}
			count := st.Muted.Render(fmt.Sprintf("%3d", len(l.Slugs)))
			nameW := max(inner-2-2-2-3, 4)
			name := ansi.Truncate(l.Name, nameW, "…")
			name += strings.Repeat(" ", max(nameW-lipgloss.Width(name), 0))
			bar, nameS := "  ", st.Text.Render(name)
			if i == s.cursor && !s.naming {
				bar, nameS = st.Accent.Render("▌ "), st.Bold.Render(name)
			}
			rs.click(0, len(lines), inner, 1, func() tea.Cmd {
				if m.saver != s || s.naming || i >= len(m.stars.lists) {
					return nil
				}
				s.cursor = i
				return s.toggle(m, m.stars.lists[i])
			})
			lines = append(lines, bar+star+nameS+mark+count)
		}
		if to < n {
			lines = append(lines, st.Faint.Render(fmt.Sprintf("  ↓ %d more", n-to)))
		}
	}
	row := len(lines)
	if s.naming {
		cur := st.Accent.Render("▏")
		if s.busy {
			cur = " " + m.spin.View()
		}
		field := st.Text.Render(ansi.TruncateLeft(string(s.name), max(len(s.name)-(inner-12), 0), "…"))
		lines = append(lines, st.Accent.Render("▌ + ")+st.Muted.Render("Name: ")+field+cur)
	} else {
		bar := "  "
		if s.cursor == len(m.stars.lists) {
			bar = st.Accent.Render("▌ ")
		}
		lines = append(lines, bar+st.Accent.Render("+ ")+st.Muted.Render("New list…"))
		rs.click(0, row, inner, 1, func() tea.Cmd {
			if m.saver != s {
				return nil
			}
			s.cursor, s.naming, s.err = len(m.stars.lists), true, ""
			return nil
		})
	}
	if note != "" {
		lines = append(lines, note)
	}
	lines = append(lines, "")
	var ks []hintKey
	if s.naming {
		ks = []hintKey{{"enter", "make it", "enter"}, {"esc", "back", "esc"}}
	} else {
		ks = []hintKey{{"enter", "add / remove", "enter"}, {"n", "new list", "n"}, {"esc", "done", "esc"}}
	}
	hint, hs := hintLine(st, ks, inner, send)
	rs = append(rs, hs.moved(0, len(lines))...)
	lines = append(lines, hint)
	card := st.Card.BorderForeground(st.T.Accent).Width(cw - 2).Render(strings.Join(lines, "\n"))
	// Inside the card's border and padding.
	s.hits = onCard(rs.moved(3, 2), card, m.w, m.bodyHeight())
	return card
}
