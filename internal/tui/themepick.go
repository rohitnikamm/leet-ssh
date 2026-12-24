package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// The theme screen (,): moving through the list shows each theme at once
// over the whole screen; enter keeps it (config.toml), esc goes back.

type themePicker struct {
	cursor int
	orig   Theme
	origBg string
	hits   hits // the rows, over the body as last drawn
}

var backgrounds = []string{"auto", "terminal", "theme"}

func (m *Model) openThemes() {
	tp := &themePicker{orig: m.st.T, origBg: m.background}
	for i, t := range themes {
		if t.Name == m.st.T.Name {
			tp.cursor = i
		}
	}
	m.themes = tp
}

// applyTheme switches every style to t, now.
func (m *Model) applyTheme(t Theme) {
	m.st = NewStyles(m.o.Renderer, t)
	m.spin.Style = m.st.Accent
	w := m.help.Width
	m.help = newHelp(m.st)
	m.help.Width = w
	styleList(m.st, &m.all.plist)
	styleList(m.st, &m.companies.clist)
	styleList(m.st, &m.companies.plist)
	for i := range m.curated {
		styleList(m.st, &m.curated[i].plist)
	}
	if p := m.prob; p != nil {
		styleList(m.st, &p.langs)
		p.overlayCache = map[string]string{}
		if p.q != nil {
			p.render()
		}
	}
}

func (m *Model) themeKey(msg tea.KeyMsg) tea.Cmd {
	tp := m.themes
	switch msg.String() {
	case "up", "k", "shift+tab":
		tp.cursor = (tp.cursor + len(themes) - 1) % len(themes)
		m.applyTheme(themes[tp.cursor])
	case "down", "j", "tab":
		tp.cursor = (tp.cursor + 1) % len(themes)
		m.applyTheme(themes[tp.cursor])
	case "b":
		i := 0
		for j, b := range backgrounds {
			if b == m.background || (m.background == "" && b == "auto") {
				i = j
			}
		}
		m.background = backgrounds[(i+1)%len(backgrounds)]
	case "enter":
		m.themes = nil
		t := themes[tp.cursor]
		bg := m.background
		if bg == "" {
			bg = "auto"
		}
		if s := m.settings; s != nil && s.vals != nil {
			s.vals["theme"], s.vals["background"] = t.Name, bg
		}
		if err := m.o.Backend.SetTheme(t.Name, bg); err != nil {
			return m.setFlash("Theme "+t.Title+" for now; could not save it: "+err.Error(), true)
		}
		return m.setFlash("Theme: "+t.Title+" · saved to config.toml", false)
	case "esc", "q", ",":
		m.themes = nil
		m.background = tp.origBg
		m.applyTheme(tp.orig)
	}
	return nil
}

// themesView is the picker card, at most h lines tall.
func (m *Model) themesView(h int) string {
	st := m.st
	tp := m.themes
	bg := m.background
	if bg == "" {
		bg = "auto"
	}
	head := []string{
		st.Section.Render("Theme"),
		st.Muted.Render("↑↓ try one · enter keep · esc cancel"),
		st.Key.Render("b") + st.KeyDesc.Render(" background: ") + st.Text.Render(bg),
		"",
	}
	room := max(h-2-2-len(head), 3) // card border and padding
	first := min(max(tp.cursor-room/2, 0), max(len(themes)-room, 0))
	var rows []string
	var rh hits
	for i := first; i < len(themes) && i < first+room; i++ {
		t := themes[i]
		sw := ""
		for _, c := range []Color{t.Accent, t.Easy, t.Medium, t.Hard, t.Accent2} {
			sw += st.r.NewStyle().Foreground(c).Render("●")
		}
		name, tag := fmt.Sprintf("%-18s", t.Title), "      "
		if t.Light {
			tag = st.Faint.Render("light ")
		}
		row := "  " + st.Text.Render(name) + tag + sw
		if i == tp.cursor {
			row = st.Accent.Render("▌ ") + st.Bold.Render(name) + tag + sw
		}
		// Inside the card's border and padding, under the head.
		rh.click(3, 2+len(head)+len(rows), lipgloss.Width(row), 1, func() tea.Cmd { return m.clickTheme(i) })
		rows = append(rows, row)
	}
	card := st.Card.Padding(1, 2).Render(strings.Join(append(head, rows...), "\n"))
	tp.hits = onCard(rh, card, m.w, h)
	return card
}

// clickTheme moves to theme i, as the arrows do, and keeps it, as enter
// does.
func (m *Model) clickTheme(i int) tea.Cmd {
	m.themes.cursor = i
	m.applyTheme(themes[i])
	return m.themeKey(tea.KeyMsg{Type: tea.KeyEnter})
}

// paintsBase reports whether leet paints the theme's base colour under
// the frame: the background setting asks for it or, on auto, the theme is
// light on a dark terminal or the other way round.
func (m *Model) paintsBase() bool {
	t := m.st.T
	if t.Base == "" || m.o.Renderer.ColorProfile() == termenv.Ascii {
		return false
	}
	switch m.background {
	case "terminal":
		return false
	case "theme":
		return true
	}
	return t.Name != "leet" && t.Light != !m.o.Renderer.HasDarkBackground()
}

// paintBackground fills the frame with the theme's base colour when the
// background setting asks for it (or, on auto, when the theme is light on a
// dark terminal or the other way round).
func (m *Model) paintBackground(lines []string) []string {
	t := m.st.T
	if !m.paintsBase() {
		return lines
	}
	bg := "\x1b[" + m.o.Renderer.ColorProfile().Color(t.Base).Sequence(true) + "m"
	r := strings.NewReplacer("\x1b[0m", "\x1b[0m"+bg, "\x1b[m", "\x1b[m"+bg, "\x1b[49m", bg)
	for i, l := range lines {
		pad := max(m.w-lipgloss.Width(l), 0)
		lines[i] = bg + r.Replace(l) + strings.Repeat(" ", pad) + "\x1b[0m"
	}
	return lines
}
