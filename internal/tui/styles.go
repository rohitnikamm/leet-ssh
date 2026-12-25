package tui

import (
	"github.com/charmbracelet/lipgloss"
)

// Styles are built from the session's renderer, so colours match the client's terminal.
type Styles struct {
	r *lipgloss.Renderer
	T Theme

	Text, Muted, Faint, Accent, Bold lipgloss.Style
	Brand                            lipgloss.Style
	Tab, TabActive                   lipgloss.Style
	Rule                             lipgloss.Style
	Pane, PaneFocused                lipgloss.Style
	Card                             lipgloss.Style
	Title                            lipgloss.Style
	Section                          lipgloss.Style
	Key, KeyDesc                     lipgloss.Style
	Selected                         lipgloss.Style
	SelBar                           lipgloss.Style
	Easy, Medium, Hard               lipgloss.Style
	Good, Bad, Warn                  lipgloss.Style
	Flash, FlashErr                  lipgloss.Style
	Tag                              lipgloss.Style
	Chip, ChipActive                 lipgloss.Style
}

// NewStyles makes the styles for a renderer in a theme.
func NewStyles(r *lipgloss.Renderer, t Theme) Styles {
	ns := r.NewStyle
	s := Styles{r: r, T: t}
	cText, cMuted, cFaint, cAccent, cAccent2 := t.Text, t.Muted, t.Faint, t.Accent, t.Accent2
	cSelBg, cEasy, cMedium, cHard, cOnPill := t.Highlight, t.Easy, t.Medium, t.Hard, t.OnAccent
	s.Text = ns().Foreground(cText)
	s.Muted = ns().Foreground(cMuted)
	// Faint text sits most of the way to muted so it reads on a see-through
	// terminal; rules and empty tracks keep the faint colour itself.
	s.Faint = ns().Foreground(Color{Light: mix(cFaint.Light, cMuted.Light, 0.7), Dark: mix(cFaint.Dark, cMuted.Dark, 0.7)})
	s.Accent = ns().Foreground(cAccent)
	s.Bold = ns().Foreground(cText).Bold(true)
	s.Brand = ns().Foreground(cOnPill).Background(cAccent).Bold(true).Padding(0, 1)
	s.Tab = ns().Foreground(cMuted).Padding(0, 1)
	s.TabActive = ns().Foreground(cAccent).Bold(true).Padding(0, 1).Underline(true)
	s.Rule = ns().Foreground(cFaint)
	s.Pane = ns().Border(edgeBorder).BorderForeground(t.Border).Padding(0, 1)
	s.PaneFocused = s.Pane.BorderForeground(cAccent)
	s.Card = ns().Border(edgeBorder).BorderForeground(cAccent).Padding(1, 2)
	s.Title = ns().Foreground(cText).Bold(true)
	s.Section = ns().Foreground(cAccent2).Bold(true)
	s.Key = ns().Foreground(cAccent).Bold(true)
	s.KeyDesc = ns().Foreground(cMuted)
	s.Selected = ns().Foreground(cText).Background(cSelBg).Bold(true)
	s.SelBar = ns().Foreground(cAccent).Background(cSelBg)
	s.Easy = ns().Foreground(cEasy)
	s.Medium = ns().Foreground(cMedium)
	s.Hard = ns().Foreground(cHard)
	s.Good = ns().Foreground(t.Good).Bold(true)
	s.Bad = ns().Foreground(t.Bad).Bold(true)
	s.Warn = ns().Foreground(cMedium).Bold(true)
	s.Flash = ns().Foreground(cAccent2)
	s.FlashErr = ns().Foreground(cHard)
	s.Tag = ns().Foreground(cMuted)
	s.Chip = ns().Foreground(cMuted).Padding(0, 1)
	s.ChipActive = ns().Foreground(cOnPill).Background(cAccent).Bold(true).Padding(0, 1)
	return s
}

// Difficulty colours a difficulty word.
func (s Styles) Difficulty(d string) lipgloss.Style {
	switch d {
	case "Easy":
		return s.Easy
	case "Medium":
		return s.Medium
	case "Hard":
		return s.Hard
	}
	return s.Muted
}

// Pill is a difficulty pill: dark text on the difficulty colour.
func (s Styles) Pill(d string) string {
	var bg lipgloss.AdaptiveColor
	switch d {
	case "Easy":
		bg = s.T.Easy
	case "Medium":
		bg = s.T.Medium
	case "Hard":
		bg = s.T.Hard
	default:
		bg = s.T.Muted
	}
	return s.r.NewStyle().Foreground(s.T.OnAccent).Background(bg).Bold(true).Padding(0, 1).Render(d)
}

// Dark reports whether to use dark-background colours: the terminal's own
// for leet's adaptive palette, the palette's for the others.
func (s Styles) Dark() bool {
	if s.T.Name == "leet" || s.T.Name == "" {
		return s.r.HasDarkBackground()
	}
	return !s.T.Light
}

// Hex resolves an adaptive colour for this terminal.
func (s Styles) Hex(c lipgloss.AdaptiveColor) string {
	if s.Dark() {
		return c.Dark
	}
	return c.Light
}

// edgeBorder draws a box on the edges of its cells rather than through
// their middles: the top edge is the bottom eighth of the top row (▁), the
// sides are the outer eighths of the side columns (▏ ▕), the bottom edge
// the top eighth of the bottom row (▔). The corners meet exactly, and snow
// can rest on the top edge an eighth at a time.
var edgeBorder = lipgloss.Border{
	Top: "▁", Bottom: "▔", Left: "▏", Right: "▕",
	TopLeft: "▁", TopRight: "▁", BottomLeft: "▔", BottomRight: "▔",
	MiddleLeft: "▏", MiddleRight: "▕", Middle: "▁", MiddleTop: "▁", MiddleBottom: "▔",
}
