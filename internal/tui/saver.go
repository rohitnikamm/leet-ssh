package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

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
	naming bool
	name   []rune
	busy   bool   // LeetCode is making the list
	err    string // the latest failure
	hits   hits
}

type newListMsg struct {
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
		case tea.KeyRunes, tea.KeySpace:
			if len(s.name) < 60 {
				s.name = append(s.name, msg.Runes...)
				if msg.Type == tea.KeySpace {
					s.name = append(s.name, ' ')
				}
			}
		}
		return nil
	}
	n := len(m.stars.lists)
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
		return newListMsg{list: l, err: err}
	}
}

// created is LeetCode's answer to a new list: the problem goes in it.
func (m *Model) newListUpdate(msg newListMsg) tea.Cmd {
	s := m.saver
	if s == nil {
		return nil
	}
	s.busy = false
	if msg.err != nil {
		s.err = msg.err.Error()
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
	var rs hits
	top := len(lines)
	if s.slug != "" {
		for i, l := range m.stars.lists {
			in := slices.Contains(l.Slugs, s.slug)
			star, mark := st.Faint.Render("☆ "), "  "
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
			lines = append(lines, bar+star+nameS+mark+count)
			rs.click(0, top+i, inner, 1, func() tea.Cmd {
				if m.saver != s || s.naming {
					return nil
				}
				s.cursor = i
				return s.toggle(m, m.stars.lists[i])
			})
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
	if s.err != "" {
		lines = append(lines, st.Bad.Render(ansi.Truncate(s.err, inner, "…")))
	} else if m.off.on || m.o.Backend.PendingStars() > 0 {
		lines = append(lines, st.Muted.Render(ansi.Truncate("Saved here · goes to LeetCode when it's back", inner, "…")))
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
