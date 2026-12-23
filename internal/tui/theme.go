package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Color is a colour with a value for light and one for dark terminals. The
// built-in palettes other than leet's use the same value for both.
type Color = lipgloss.AdaptiveColor

// Theme is every colour leet draws with.
type Theme struct {
	Name  string // config value: "rose-pine"
	Title string // "Rosé Pine"
	Light bool   // a light palette (dawn, latte)

	Base  string // the theme's background, for background = "theme"
	Panel string // a slightly raised surface (cards when painted)

	Text, Muted, Faint, Border Color
	Accent, Accent2            Color // keys, headings / strong text, notes
	Highlight                  Color // the selected row's background
	OnAccent                   Color // text on an accent or difficulty pill
	Easy, Medium, Hard         Color
	Good, Bad                  Color // accepted / failed
	Code, CodeBg, Link         Color // Markdown: inline code, links
	Heat                       [5]Color
	Snow                       Color
}

func fixed(hex string) Color { return Color{Light: hex, Dark: hex} }

// themes, in the picker's order. leet's own is first and the default.
var themes = []Theme{
	{
		Name: "leet", Title: "leet (warm)",
		Base: "#1E1915", Panel: "#2A221C",
		Text:      Color{Light: "#3B3228", Dark: "#EAE0D3"},
		Muted:     Color{Light: "#857A6E", Dark: "#968A7C"},
		Faint:     Color{Light: "#C9BEB1", Dark: "#4F453C"},
		Border:    Color{Light: "#C9BEB1", Dark: "#4F453C"},
		Accent:    Color{Light: "#B5651D", Dark: "#EBA866"},
		Accent2:   Color{Light: "#9C4A2E", Dark: "#F0C28A"},
		Highlight: Color{Light: "#F2E6D6", Dark: "#382E27"},
		OnAccent:  Color{Light: "#FFF9F1", Dark: "#2A221C"},
		Easy:      Color{Light: "#3E7D4F", Dark: "#9CC59A"},
		Medium:    Color{Light: "#A06A12", Dark: "#E7BD62"},
		Hard:      Color{Light: "#B1432F", Dark: "#E5826F"},
		Good:      Color{Light: "#3E7D4F", Dark: "#9CC59A"},
		Bad:       Color{Light: "#B1432F", Dark: "#E5826F"},
		Code:      Color{Light: "#B5651D", Dark: "#EBA866"},
		CodeBg:    Color{Light: "#F2E6D6", Dark: "#382E27"},
		Link:      Color{Light: "#857A6E", Dark: "#968A7C"},
		Heat: [5]Color{
			{Light: "#C9BEB1", Dark: "#4F453C"},
			{Light: "#E9C9A3", Dark: "#6B4B2E"},
			{Light: "#D9A066", Dark: "#9C6A3A"},
			{Light: "#C27A35", Dark: "#D08C4C"},
			{Light: "#9C5A1E", Dark: "#F0B474"},
		},
		Snow: Color{Light: "#9FB4C7", Dark: "#F4F1EC"},
	},
	palette("rose-pine", "Rosé Pine", false, map[string]string{
		"base": "#191724", "panel": "#1f1d2e", "text": "#e0def4", "muted": "#908caa", "faint": "#524f67", "border": "#403d52",
		"accent": "#ebbcba", "accent2": "#c4a7e7", "highlight": "#26233a", "easy": "#9ccfd8", "medium": "#f6c177", "hard": "#eb6f92",
		"code": "#9ccfd8", "link": "#31748f", "heat": "#ebbcba", "snow": "#e0def4",
	}),
	palette("rose-pine-moon", "Rosé Pine Moon", false, map[string]string{
		"base": "#232136", "panel": "#2a273f", "text": "#e0def4", "muted": "#908caa", "faint": "#56526e", "border": "#44415a",
		"accent": "#ea9a97", "accent2": "#c4a7e7", "highlight": "#393552", "easy": "#9ccfd8", "medium": "#f6c177", "hard": "#eb6f92",
		"code": "#9ccfd8", "link": "#3e8fb0", "heat": "#ea9a97", "snow": "#e0def4",
	}),
	palette("rose-pine-dawn", "Rosé Pine Dawn", true, map[string]string{
		"base": "#faf4ed", "panel": "#fffaf3", "text": "#575279", "muted": "#797593", "faint": "#cecacd", "border": "#dfdad9",
		"accent": "#d7827e", "accent2": "#907aa9", "highlight": "#f2e9e1", "easy": "#56949f", "medium": "#ea9d34", "hard": "#b4637a",
		"code": "#286983", "link": "#286983", "heat": "#d7827e", "snow": "#9893a5",
	}),
	palette("tokyo-night", "Tokyo Night", false, map[string]string{
		"base": "#1a1b26", "panel": "#16161e", "text": "#c0caf5", "muted": "#737aa2", "faint": "#3b4261", "border": "#3b4261",
		"accent": "#7aa2f7", "accent2": "#bb9af7", "highlight": "#292e42", "easy": "#9ece6a", "medium": "#e0af68", "hard": "#f7768e",
		"code": "#7dcfff", "link": "#565f89", "heat": "#7aa2f7", "snow": "#c0caf5",
	}),
	palette("tokyo-night-storm", "Tokyo Night Storm", false, map[string]string{
		"base": "#24283b", "panel": "#1f2335", "text": "#c0caf5", "muted": "#737aa2", "faint": "#3b4261", "border": "#3b4261",
		"accent": "#7aa2f7", "accent2": "#bb9af7", "highlight": "#292e42", "easy": "#9ece6a", "medium": "#e0af68", "hard": "#f7768e",
		"code": "#7dcfff", "link": "#565f89", "heat": "#7aa2f7", "snow": "#c0caf5",
	}),
	palette("catppuccin-mocha", "Catppuccin Mocha", false, map[string]string{
		"base": "#1e1e2e", "panel": "#181825", "text": "#cdd6f4", "muted": "#a6adc8", "faint": "#585b70", "border": "#45475a",
		"accent": "#cba6f7", "accent2": "#f5c2e7", "highlight": "#313244", "easy": "#a6e3a1", "medium": "#f9e2af", "hard": "#f38ba8",
		"code": "#fab387", "link": "#89b4fa", "heat": "#a6e3a1", "snow": "#cdd6f4",
	}),
	palette("catppuccin-latte", "Catppuccin Latte", true, map[string]string{
		"base": "#eff1f5", "panel": "#e6e9ef", "text": "#4c4f69", "muted": "#6c6f85", "faint": "#bcc0cc", "border": "#ccd0da",
		"accent": "#8839ef", "accent2": "#ea76cb", "highlight": "#ccd0da", "easy": "#40a02b", "medium": "#df8e1d", "hard": "#d20f39",
		"code": "#fe640b", "link": "#1e66f5", "heat": "#40a02b", "snow": "#7287fd",
	}),
	palette("gruvbox-dark", "Gruvbox Dark", false, map[string]string{
		"base": "#282828", "panel": "#3c3836", "text": "#ebdbb2", "muted": "#a89984", "faint": "#665c54", "border": "#504945",
		"accent": "#fe8019", "accent2": "#d3869b", "highlight": "#3c3836", "easy": "#b8bb26", "medium": "#fabd2f", "hard": "#fb4934",
		"code": "#8ec07c", "link": "#83a598", "heat": "#b8bb26", "snow": "#fbf1c7",
	}),
	palette("nord", "Nord", false, map[string]string{
		"base": "#2e3440", "panel": "#3b4252", "text": "#eceff4", "muted": "#9aa5b8", "faint": "#4c566a", "border": "#434c5e",
		"accent": "#88c0d0", "accent2": "#b48ead", "highlight": "#3b4252", "easy": "#a3be8c", "medium": "#ebcb8b", "hard": "#bf616a",
		"code": "#8fbcbb", "link": "#81a1c1", "heat": "#88c0d0", "snow": "#eceff4",
	}),
	palette("kanagawa", "Kanagawa", false, map[string]string{
		"base": "#1F1F28", "panel": "#2A2A37", "text": "#DCD7BA", "muted": "#9a9884", "faint": "#54546D", "border": "#363646",
		"accent": "#7E9CD8", "accent2": "#957FB8", "highlight": "#2D4F67", "easy": "#98BB6C", "medium": "#E6C384", "hard": "#E46876",
		"code": "#FFA066", "link": "#7AA89F", "heat": "#98BB6C", "snow": "#DCD7BA",
	}),
	palette("everforest", "Everforest Dark", false, map[string]string{
		"base": "#2d353b", "panel": "#343f44", "text": "#d3c6aa", "muted": "#9da9a0", "faint": "#56635f", "border": "#475258",
		"accent": "#a7c080", "accent2": "#d699b6", "highlight": "#3d484d", "easy": "#83c092", "medium": "#dbbc7f", "hard": "#e67e80",
		"code": "#e69875", "link": "#7fbbb3", "heat": "#a7c080", "snow": "#d3c6aa",
	}),
}

// palette builds a theme from a palette's named colours.
func palette(name, title string, light bool, c map[string]string) Theme {
	t := Theme{
		Name: name, Title: title, Light: light, Base: c["base"], Panel: c["panel"],
		Text: fixed(c["text"]), Muted: fixed(c["muted"]), Faint: fixed(c["faint"]), Border: fixed(c["border"]),
		Accent: fixed(c["accent"]), Accent2: fixed(c["accent2"]), Highlight: fixed(c["highlight"]), OnAccent: fixed(c["base"]),
		Easy: fixed(c["easy"]), Medium: fixed(c["medium"]), Hard: fixed(c["hard"]),
		Good: fixed(c["easy"]), Bad: fixed(c["hard"]),
		Code: fixed(c["code"]), CodeBg: fixed(c["highlight"]), Link: fixed(c["link"]),
		Snow: fixed(c["snow"]),
	}
	// Activity: from the faint colour to the heat colour, over the base.
	t.Heat[0] = fixed(c["faint"])
	for i := 1; i < 5; i++ {
		t.Heat[i] = fixed(mix(c["border"], c["heat"], float64(i)/4))
	}
	return t
}

// ThemeNames lists the themes (for help and errors).
func ThemeNames() []string {
	out := make([]string, len(themes))
	for i, t := range themes {
		out[i] = t.Name
	}
	return out
}

// LookupTheme finds a theme by name (case, spaces and a few spellings
// forgiven); ok is false for an unknown name, and leet's own is returned.
func LookupTheme(name string) (Theme, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	n = strings.NewReplacer(" ", "-", "_", "-", "é", "e").Replace(n)
	switch n {
	case "", "default":
		return themes[0], true
	case "rosepine", "rose-pine-main":
		n = "rose-pine"
	case "tokyonight", "tokyo-night-night":
		n = "tokyo-night"
	case "catppuccin", "mocha":
		n = "catppuccin-mocha"
	case "latte":
		n = "catppuccin-latte"
	case "gruvbox":
		n = "gruvbox-dark"
	case "everforest-dark":
		n = "everforest"
	case "kanagawa-wave":
		n = "kanagawa"
	}
	for _, t := range themes {
		if t.Name == n {
			return t, true
		}
	}
	return themes[0], false
}

// mix blends two #rrggbb colours: t=0 is a, t=1 is b.
func mix(a, b string, t float64) string {
	pa, pb := rgb(a), rgb(b)
	var out [3]int
	for i := range out {
		out[i] = int(float64(pa[i])*(1-t) + float64(pb[i])*t + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func rgb(hex string) [3]int {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		return [3]int{}
	}
	v, _ := strconv.ParseUint(hex, 16, 32)
	return [3]int{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}

// lightHex reports whether a colour is light (for background choice).
func lightHex(hex string) bool {
	c := rgb(hex)
	return 0.299*float64(c[0])+0.587*float64(c[1])+0.114*float64(c[2]) > 140
}
