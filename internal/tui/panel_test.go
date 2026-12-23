package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/state"
)

// press sends keys one at a time and feeds back what their commands
// produce (opening a problem is a command), but not timers.
func press(m *Model, keys string) {
	for _, k := range keys {
		msg := tea.Msg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{k}})
		switch k {
		case '\r':
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case '\x1b':
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		}
		feed(m, msg)
	}
}

func feed(m *Model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	for _, r := range collect(cmd) {
		switch r.(type) {
		case snowTickMsg, flashTimeoutMsg:
			continue
		}
		feed(m, r)
	}
}

func panelModel(t *testing.T, p termenv.Profile, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	f := newFake(t, true)
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m, f
}

// The All tab filtered to Easy: the problem's header names the list and
// its place in it, and L shows it.
func TestPanelFromFilteredList(t *testing.T) {
	m, f := panelModel(t, termenv.Ascii, 140, 40)
	press(m, "6D\r")
	if m.prob == nil {
		t.Fatal("no problem open")
	}
	pl := f.playlist
	if pl == nil || pl.Name != "All problems" || len(pl.Chips) != 1 || pl.Chips[0].Value != "Easy" {
		t.Fatalf("playlist %+v", pl)
	}
	for _, s := range pl.Slugs {
		if m.problem(s).Difficulty != "Easy" {
			t.Fatalf("%s in an Easy playlist", s)
		}
	}
	head := plainLines(m.View())[0]
	if !strings.Contains(head, "▦ All problems · Easy ▾") || !strings.Contains(head, fmt.Sprintf("1 / %d", len(pl.Slugs))) {
		t.Errorf("header %q", head)
	}
	press(m, "]")
	if m.prob.slug != pl.Slugs[1] {
		t.Errorf("] opened %s, want %s", m.prob.slug, pl.Slugs[1])
	}
	press(m, "[[")
	if m.prob.slug != pl.Slugs[0] || !strings.Contains(m.flash, "first problem") {
		t.Errorf("[ at the start: %s, flash %q", m.prob.slug, m.flash)
	}
	press(m, "L")
	if m.panel == nil {
		t.Fatal("L: no panel")
	}
	v := plainLines(m.View())
	if !strings.Contains(v[3], "All problems") || !strings.Contains(strings.Join(v, "\n"), "Easy ✕") {
		t.Errorf("panel:\n%s", strings.Join(v[:8], "\n"))
	}
	// x drops the Easy filter: the list grows back to every problem.
	press(m, "x")
	if n := len(m.playlist.Slugs); n != len(m.problems) || len(f.playlist.Chips) != 0 {
		t.Errorf("after x: %d problems, chips %v", n, f.playlist.Chips)
	}
	// s sorts; / searches; enter opens.
	press(m, "s")
	if m.playlist.Sort != "number" {
		t.Errorf("sort %q", m.playlist.Sort)
	}
	press(m, "/3sum\r\r")
	if m.prob.slug != "3sum" || m.panel != nil {
		t.Errorf("search and enter opened %s (panel %v)", m.prob.slug, m.panel != nil)
	}
}

// Panel goldens: the side panel at 140 and 100 columns, the whole screen
// at 80; and the resize rule with it open.
func TestPanelGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{140, 40}, {100, 30}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m, _ := panelModel(t, termenv.Ascii, sz.w, sz.h)
			press(m, open3sum+"L")
			if m.panel == nil {
				t.Fatal("no panel")
			}
			v := m.View()
			checkFrame(t, v, sz.w, sz.h)
			golden.RequireEqual(t, []byte(ansi.Strip(v)))
		})
	}
	m, _ := panelModel(t, termenv.TrueColor, 120, 36)
	press(m, open3sum+"L")
	checkResizes(t, m)
}

// Over a page dense with text, only the panel's empty rows let it show:
// the golden (colours stripped) has page text on those rows alone.
func TestPanelOverDenseText(t *testing.T) {
	m, _ := panelModel(t, termenv.TrueColor, 140, 40)
	press(m, open3sum+"L")
	h := m.bodyHeight()
	words := "Find two numbers such that they add up to a specific target number where 1 <= index1 < index2 <= numbers.length "
	var b strings.Builder
	for y := 0; y < h; y++ {
		line := strings.Repeat(words, 3)[y%len(words):]
		b.WriteString("\x1b[38;2;224;222;244m" + line[:140] + "\x1b[0m")
		if y < h-1 {
			b.WriteByte('\n')
		}
	}
	out := m.panelOverlay(b.String(), 140, h)
	grid := m.panelView(panelW, h)
	lines := strings.Split(ansi.Strip(out), "\n")
	for y, l := range lines {
		if panelRowUsed(grid[y]) {
			for _, w := range []string{"two", "numbers", "target", "index", "such", "add up"} {
				if strings.Contains(ansi.Truncate(l, panelW, ""), w) {
					t.Errorf("row %d holds the panel and shows the page (%q): %q", y, w, ansi.Truncate(l, panelW, ""))
				}
			}
		}
	}
	golden.RequireEqual(t, []byte(ansi.Strip(out)))
}

// ] at the end of a NeetCode section goes on into the next section, and
// [ at its start back into the one before.
func TestPlaylistCrossesSections(t *testing.T) {
	m, f := panelModel(t, termenv.Ascii, 120, 36)
	press(m, open3sum)
	pl := f.playlist
	if pl == nil || !strings.HasSuffix(pl.Name, "Two Pointers") {
		t.Fatalf("playlist %+v", pl)
	}
	l, g, _ := listGroup(pl.Source)
	last := pl.Slugs[len(pl.Slugs)-1]
	press(m, strings.Repeat("]", len(pl.Slugs)-m.playlistIndex("3sum")))
	next := l.Groups[g+1]
	if m.prob.slug != next.Slugs[0] || m.playlist.Name != l.Name+" › "+next.Name {
		t.Fatalf("] past the end: %s in %q, want %s in %s", m.prob.slug, m.playlist.Name, next.Slugs[0], next.Name)
	}
	press(m, "[")
	if m.prob.slug != last || !strings.HasSuffix(m.playlist.Name, "Two Pointers") {
		t.Errorf("[ back: %s in %q, want %s", m.prob.slug, m.playlist.Name, last)
	}
}

// The playlist is remembered: after a restart ] still walks it.
func TestPlaylistAfterRestart(t *testing.T) {
	m, f := panelModel(t, termenv.Ascii, 120, 36)
	press(m, "6D\r")
	saved := f.playlist
	m2 := New(Options{Backend: f, Renderer: colourRenderer(termenv.Ascii), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true})
	m2.SetProblems(fixtureProblems())
	m2.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	if m2.playlist == nil || m2.playlist.Name != saved.Name {
		t.Fatal("the playlist was not remembered")
	}
	feed(m2, openProblemMsg{slug: saved.Slugs[2], crumb: "Home › Recently solved"})
	press(m2, "]")
	if m2.prob.slug != saved.Slugs[3] {
		t.Errorf("] after a restart opened %s, want %s", m2.prob.slug, saved.Slugs[3])
	}
}

// n after an Accepted goes to the playlist's next unsolved problem.
func TestPlaylistNext(t *testing.T) {
	m, _ := panelModel(t, termenv.Ascii, 120, 36)
	m.playlist = &state.Playlist{Name: "Picked", Source: "company", Slugs: []string{"two-sum", "3sum", "valid-palindrome", "trapping-rain-water"}}
	feed(m, openProblemMsg{slug: "3sum", crumb: "Picked"})
	done, total, name, next := m.playlistNext("3sum")
	if done != 3 || total != 4 || name != "Picked" || next != "trapping-rain-water" {
		t.Errorf("playlistNext: %d/%d in %q, next %q", done, total, name, next)
	}
}

// The see-through: empty panel cells show the page's character in its
// colour blended 80% into the panel; text cells stay solid.
func TestPanelSolidAndFrosted(t *testing.T) {
	row := "\x1b[38;2;255;0;0m" + strings.Repeat("X", 140) + "\x1b[0m"
	for _, frosted := range []bool{false, true} {
		m, f := panelModel(t, termenv.TrueColor, 140, 40)
		f.frosted = frosted
		m.frosted = frosted
		press(m, open3sum+"L")
		h := m.bodyHeight()
		body := strings.TrimSuffix(strings.Repeat(row+"\n", h), "\n")
		out := strings.Split(m.panelOverlay(body, 140, h), "\n")
		c := rgb(mix(m.panelBg(), "#ff0000", frostStrength))
		tint := fmt.Sprintf("48;2;%d;%d;%d", c[0], c[1], c[2])
		tinted := 0
		for y := 0; y < h; y++ {
			cells := pageCells(out[y], 140)
			for x := 0; x < panelW; x++ {
				if cells[x].r == 'X' {
					t.Fatalf("frosted=%v: row %d shows page text at %d: %q", frosted, y, x, ansi.Strip(out[y])[:panelW])
				}
			}
			if strings.Contains(ansi.Truncate(out[y], panelW, ""), tint) {
				tinted++
			}
			if cells[panelW+2].r != 'X' || cells[panelW+2].fg != "#ff0000" {
				t.Fatalf("row %d: the page right of the panel changed", y)
			}
		}
		if frosted && tinted < h/2 {
			t.Errorf("frosted: only %d of %d rows carry the blurred page colour %s", tinted, h, tint)
		}
		if !frosted && tinted > 0 {
			t.Errorf("solid: %d rows carry the page colour", tinted)
		}
	}
	// Without colour the panel is opaque.
	a, _ := panelModel(t, termenv.Ascii, 140, 40)
	press(a, open3sum+"L")
	plain := strings.Split(ansi.Strip(a.panelOverlay(strings.Repeat(strings.Repeat("X", 140)+"\n", 10), 140, 10)), "\n")
	if strings.Contains(plain[0][:panelW], "X") {
		t.Errorf("plain panel shows the page: %q", plain[0])
	}
}
