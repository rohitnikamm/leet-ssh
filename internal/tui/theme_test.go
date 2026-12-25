package tui

import (
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"
)

func TestEveryThemeDefinesEveryColour(t *testing.T) {
	seen := map[string]bool{}
	for _, th := range themes {
		if seen[th.Name] {
			t.Errorf("two themes named %q", th.Name)
		}
		seen[th.Name] = true
		v := reflect.ValueOf(th)
		for i := 0; i < v.NumField(); i++ {
			f, name := v.Field(i), v.Type().Field(i).Name
			switch c := f.Interface().(type) {
			case string:
				if c == "" && name != "Name" || (name == "Base" || name == "Panel") && !strings.HasPrefix(c, "#") {
					t.Errorf("%s: %s is %q", th.Name, name, c)
				}
			case Color:
				if len(c.Light) != 7 || len(c.Dark) != 7 {
					t.Errorf("%s: %s is %+v", th.Name, name, c)
				}
			case [5]Color:
				for j, h := range c {
					if len(h.Light) != 7 || len(h.Dark) != 7 {
						t.Errorf("%s: %s[%d] is %+v", th.Name, name, j, h)
					}
				}
			}
		}
		if got, ok := LookupTheme(th.Name); !ok || got.Name != th.Name {
			t.Errorf("LookupTheme(%q)", th.Name)
		}
	}
	for in, want := range map[string]string{"Rosé Pine": "rose-pine", "tokyonight": "tokyo-night", "mocha": "catppuccin-mocha", "": "leet"} {
		if got, ok := LookupTheme(in); !ok || got.Name != want {
			t.Errorf("LookupTheme(%q) = %s", in, got.Name)
		}
	}
	if _, ok := LookupTheme("solarized"); ok {
		t.Error("unknown theme found")
	}
}

func colourRenderer(p termenv.Profile) *lipgloss.Renderer {
	r := lipgloss.NewRenderer(io.Discard)
	r.SetColorProfile(p)
	r.SetHasDarkBackground(true)
	return r
}

func themedModel(f *fakeBackend, p termenv.Profile) *Model {
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	return m
}

// One colour golden per theme: the Home screen, 24-bit colour.
func TestThemeGoldens(t *testing.T) {
	for _, th := range themes {
		t.Run(th.Name, func(t *testing.T) {
			f := newFake(t, true)
			f.theme = th.Name
			m := themedModel(f, termenv.TrueColor)
			m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			out := m.View()
			if th.Name != "leet" && !strings.Contains(out, colourSeq(th.Accent.Dark)) {
				t.Errorf("no %s accent (%s) on screen", th.Name, th.Accent.Dark)
			}
			golden.RequireEqual(t, []byte(out))
		})
	}
}

// colourSeq is the SGR parameters termenv writes for a foreground hex.
func colourSeq(hex string) string { return termenv.TrueColor.Color(hex).Sequence(false) }

// 256 colours (Terminal.app without truecolor): no 24-bit sequences.
func TestTheme256(t *testing.T) {
	f := newFake(t, true)
	f.theme = "rose-pine"
	m := themedModel(f, termenv.ANSI256)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	out := m.View()
	if strings.Contains(out, "38;2;") || !strings.Contains(out, "38;5;") {
		t.Error("256-colour terminal got 24-bit colours")
	}
}

func TestThemePickerPreviewSaveCancel(t *testing.T) {
	f := newFake(t, true)
	m := themedModel(f, termenv.TrueColor)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	key := func(s string) {
		var k tea.KeyMsg
		switch s {
		case "down":
			k = tea.KeyMsg{Type: tea.KeyDown}
		case "enter":
			k = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			k = tea.KeyMsg{Type: tea.KeyEsc}
		default:
			k = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		}
		m.Update(k)
	}
	key(",")
	key("enter") // Settings' first row: the theme list
	if m.themes == nil || !strings.Contains(ansi.Strip(m.View()), "Theme") {
		t.Fatal("no theme picker")
	}
	key("down") // Rosé Pine, live
	if m.st.T.Name != "rose-pine" || !strings.Contains(m.View(), colourSeq("#ebbcba")) {
		t.Errorf("preview did not apply: %s", m.st.T.Name)
	}
	key("esc")
	if m.st.T.Name != "leet" || f.themeSaves != 0 {
		t.Errorf("cancel: %s, %d saves", m.st.T.Name, f.themeSaves)
	}
	key("enter")
	key("down")
	key("down") // Rosé Pine Moon
	key("b")    // background: terminal
	key("enter")
	if f.theme != "rose-pine-moon" || f.bg != "terminal" || f.themeSaves != 1 || m.themes != nil {
		t.Errorf("saved %q %q (%d)", f.theme, f.bg, f.themeSaves)
	}
	if !strings.Contains(ansi.Strip(m.View()), "saved to config.toml") {
		t.Error("no saved note")
	}
}

func TestThemeBackground(t *testing.T) {
	f := newFake(t, true)
	f.theme, f.bg = "tokyo-night", "theme"
	m := themedModel(f, termenv.TrueColor)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	base := termenv.TrueColor.Color("#1a1b26").Sequence(true)
	for i, l := range strings.Split(m.View(), "\n") {
		if !strings.HasPrefix(l, "\x1b["+base+"m") || ansi.StringWidth(l) != 80 {
			t.Fatalf("line %d not painted full width: %q", i, l)
		}
	}
	f.bg = "auto" // a dark theme on a dark terminal: see-through
	m = themedModel(f, termenv.TrueColor)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if strings.Contains(m.View(), base) {
		t.Error("auto painted a dark theme on a dark terminal")
	}
	f.theme = "rose-pine-dawn" // light on dark: painted
	m = themedModel(f, termenv.TrueColor)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(m.View(), termenv.TrueColor.Color("#faf4ed").Sequence(true)) {
		t.Error("auto did not paint a light theme on a dark terminal")
	}
}

func TestMarkdownFollowsTheme(t *testing.T) {
	q := loadQuestion(t, "3sum")
	th, _ := LookupTheme("gruvbox-dark")
	out := RenderMarkdown(NewStyles(colourRenderer(termenv.TrueColor), th), colourRenderer(termenv.TrueColor), ProblemMarkdown(q), 70)
	if !strings.Contains(out, colourSeq(th.Text.Dark)) {
		t.Error("statement text is not in the theme's colour")
	}
}

// Faint text reads on a see-through terminal: it sits 70% of the way from the
// theme's faint colour to its muted one, and stays dimmer than muted.
func TestFaintTextReads(t *testing.T) {
	r := colourRenderer(termenv.TrueColor)
	for _, th := range themes {
		st := NewStyles(r, th)
		want := Color{Light: mix(th.Faint.Light, th.Muted.Light, 0.7), Dark: mix(th.Faint.Dark, th.Muted.Dark, 0.7)}
		if got := st.Faint.GetForeground(); got != want {
			t.Errorf("%s: faint text is %v, want %v", th.Name, got, want)
		}
		if got := st.Rule.GetForeground(); got != th.Faint {
			t.Errorf("%s: rules are %v, want the faint colour %v", th.Name, got, th.Faint)
		}
	}
}

// Lines and the empty part of a bar keep the dark faint colour, so brighter
// faint text doesn't make the screens busier.
func TestTracksStayDark(t *testing.T) {
	st := NewStyles(colourRenderer(termenv.TrueColor), themes[0])
	dark := strings.Split(st.Rule.Render("x"), "x")[0]
	for name, out := range map[string]string{
		"list bar":       bar(st, 1, 4, 12),
		"difficulty bar": diffBar(st, "Easy", 1, 4, 12),
	} {
		if !strings.Contains(out, dark+"━") {
			t.Errorf("%s: the empty track is not in the dark faint colour: %q", name, out)
		}
	}
}
