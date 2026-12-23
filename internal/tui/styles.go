package tui

import (
	"github.com/charmbracelet/lipgloss"
)

// Palette: calm and warm. Each colour has a light- and a dark-background value.
var (
	cText    = lipgloss.AdaptiveColor{Light: "#3B3228", Dark: "#EAE0D3"}
	cMuted   = lipgloss.AdaptiveColor{Light: "#857A6E", Dark: "#968A7C"}
	cFaint   = lipgloss.AdaptiveColor{Light: "#C9BEB1", Dark: "#4F453C"}
	cAccent  = lipgloss.AdaptiveColor{Light: "#B5651D", Dark: "#EBA866"}
	cAccent2 = lipgloss.AdaptiveColor{Light: "#9C4A2E", Dark: "#F0C28A"}
	cSelBg   = lipgloss.AdaptiveColor{Light: "#F2E6D6", Dark: "#382E27"}
	cEasy    = lipgloss.AdaptiveColor{Light: "#3E7D4F", Dark: "#9CC59A"}
	cMedium  = lipgloss.AdaptiveColor{Light: "#A06A12", Dark: "#E7BD62"}
	cHard    = lipgloss.AdaptiveColor{Light: "#B1432F", Dark: "#E5826F"}
	cOnPill  = lipgloss.AdaptiveColor{Light: "#FFF9F1", Dark: "#2A221C"}
)

// Styles are built from the session's renderer, so colours match the client's terminal.
type Styles struct {
	r *lipgloss.Renderer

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

// NewStyles makes the styles for a renderer.
func NewStyles(r *lipgloss.Renderer) Styles {
	ns := r.NewStyle
	s := Styles{r: r}
	s.Text = ns().Foreground(cText)
	s.Muted = ns().Foreground(cMuted)
	s.Faint = ns().Foreground(cFaint)
	s.Accent = ns().Foreground(cAccent)
	s.Bold = ns().Foreground(cText).Bold(true)
	s.Brand = ns().Foreground(cOnPill).Background(cAccent).Bold(true).Padding(0, 1)
	s.Tab = ns().Foreground(cMuted).Padding(0, 1)
	s.TabActive = ns().Foreground(cAccent).Bold(true).Padding(0, 1).Underline(true)
	s.Rule = ns().Foreground(cFaint)
	s.Pane = ns().Border(lipgloss.RoundedBorder()).BorderForeground(cFaint).Padding(0, 1)
	s.PaneFocused = s.Pane.BorderForeground(cAccent)
	s.Card = ns().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(1, 2)
	s.Title = ns().Foreground(cText).Bold(true)
	s.Section = ns().Foreground(cAccent2).Bold(true)
	s.Key = ns().Foreground(cAccent).Bold(true)
	s.KeyDesc = ns().Foreground(cMuted)
	s.Selected = ns().Foreground(cText).Background(cSelBg).Bold(true)
	s.SelBar = ns().Foreground(cAccent).Background(cSelBg)
	s.Easy = ns().Foreground(cEasy)
	s.Medium = ns().Foreground(cMedium)
	s.Hard = ns().Foreground(cHard)
	s.Good = ns().Foreground(cEasy).Bold(true)
	s.Bad = ns().Foreground(cHard).Bold(true)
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
		bg = cEasy
	case "Medium":
		bg = cMedium
	case "Hard":
		bg = cHard
	default:
		bg = cMuted
	}
	return s.r.NewStyle().Foreground(cOnPill).Background(bg).Bold(true).Padding(0, 1).Render(d)
}

// Dark reports whether the client's terminal has a dark background.
func (s Styles) Dark() bool { return s.r.HasDarkBackground() }

// Hex resolves an adaptive colour for this terminal.
func (s Styles) Hex(c lipgloss.AdaptiveColor) string {
	if s.Dark() {
		return c.Dark
	}
	return c.Light
}
