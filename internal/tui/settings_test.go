package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/images"
)

func settingsModel(t *testing.T, p termenv.Profile, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	m, f := panelModel(t, p, w, h)
	f.source = "Chrome"
	f.info = app.SignInInfo{SignedIn: true, Source: "Chrome", Profile: "Default profile", Expires: now.AddDate(0, 0, 14)}
	return m, f
}

func arrow(m *Model, k tea.KeyType) { feed(m, tea.KeyMsg{Type: k}) }

// The page at the rule's sizes: every row, the selected one's note.
func TestSettingsGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 36}, {80, 24}, {60, 20}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m, _ := settingsModel(t, termenv.Ascii, sz.w, sz.h)
			press(m, ",jjjj")
			v := m.View()
			checkFrame(t, v, sz.w, sz.h)
			if !strings.Contains(v, "Snow sweep") || !strings.Contains(v, "the mouse sweeps snow") {
				t.Errorf("no snow sweep row or its note:\n%s", v)
			}
			golden.RequireEqual(t, []byte(v))
		})
	}
}

// , opens Settings as a tab and esc goes back to the tab it came from;
// the tab row and the number key reach it too.
func TestSettingsOpenClose(t *testing.T) {
	m, _ := settingsModel(t, termenv.Ascii, 120, 36)
	press(m, "3,")
	if m.tab != tabSettings || !strings.Contains(m.View(), "saved to config.toml as you go") {
		t.Fatalf("tab %d:\n%s", m.tab, m.View())
	}
	press(m, "\x1b")
	if m.tab != tabNeet {
		t.Errorf("esc went to tab %d", m.tab)
	}
	press(m, "7")
	if m.tab != tabSettings {
		t.Errorf("7 went to tab %d", m.tab)
	}
	press(m, "1")
	if m.tab != tabHome {
		t.Errorf("1 from Settings went to tab %d", m.tab)
	}
	// Over a problem: the page covers it, esc brings it back.
	press(m, "3"+open3sum[1:])
	if m.prob == nil {
		t.Fatal("no problem")
	}
	press(m, ",")
	if !m.settingsShown() || !strings.Contains(m.View(), "Settings") {
		t.Fatal("no settings over the problem")
	}
	press(m, "s") // signs in here; it doesn't submit
	press(m, "\x1b")
	if m.settingsShown() || m.prob == nil || !strings.Contains(m.View(), "3Sum") {
		t.Errorf("esc should go back to the problem:\n%s", m.View())
	}
}

// Every change is one key, saved at once, and shows straight away.
func TestSettingsChangeAndApply(t *testing.T) {
	m, f := settingsModel(t, termenv.TrueColor, 120, 36)
	press(m, ",")
	arrow(m, tea.KeyRight) // theme → Rosé Pine
	if m.st.T.Name != "rose-pine" || f.saves[0] != "theme=rose-pine" {
		t.Errorf("theme %s, saves %v", m.st.T.Name, f.saves)
	}
	if !strings.Contains(ansi.Strip(m.View()), "✓ saved") {
		t.Error("no ✓ saved")
	}
	arrow(m, tea.KeyLeft)
	press(m, "jj") // animations
	arrow(m, tea.KeyRight)
	if m.anim {
		t.Error("animations still on")
	}
	press(m, "j") // snow: off; left walks to on
	arrow(m, tea.KeyLeft)
	if !m.snow.on {
		t.Error("snow not on")
	}
	arrow(m, tea.KeyRight) // back off
	arrow(m, tea.KeyRight) // the end: no change, no save
	if m.snow.on {
		t.Error("snow still on")
	}
	press(m, "j")
	arrow(m, tea.KeyRight) // snow sweep on
	press(m, "jjjjj")
	arrow(m, tea.KeyRight) // list panel: frosted
	press(m, "j")
	arrow(m, tea.KeyRight) // mouse on
	press(m, "j")
	arrow(m, tea.KeyRight) // tutor: ChatGPT
	press(m, "jjj")        // past Save offline and Queue (← → do nothing there)
	arrow(m, tea.KeyRight) // sync 5 min
	if !m.sweep || !m.frosted || !m.mouse || !m.mouseOn || m.syncEvery != 5*time.Minute {
		t.Errorf("sweep %v frosted %v mouse %v/%v sync %v", m.sweep, m.frosted, m.mouse, m.mouseOn, m.syncEvery)
	}
	want := "theme=rose-pine theme=leet animations=off snow=on snow=off snow_sweep=on panel_backdrop=frosted mouse=on ask_provider=chatgpt sync_interval=5m"
	if got := strings.Join(f.saves, " "); got != want {
		t.Errorf("saves\n got %s\nwant %s", got, want)
	}
	// The language and editor cycle through their lists.
	press(m, "gjjjjjj")
	arrow(m, tea.KeyRight)
	press(m, "j")
	arrow(m, tea.KeyRight)
	if got := strings.Join(f.saves[len(f.saves)-2:], " "); got != "default_language=python editor=vim" {
		t.Errorf("got %s", got)
	}
}

// A failed write says so in red, and nothing claims it was saved.
func TestSettingsSaveError(t *testing.T) {
	m, f := settingsModel(t, termenv.Ascii, 120, 36)
	f.saveErr = errors.New("config.toml is read-only")
	press(m, ",j")
	arrow(m, tea.KeyRight)
	v := m.View()
	if !strings.Contains(v, "✗ Could not save Background: config.toml is read-only") || strings.Contains(v, "✓ saved") {
		t.Errorf("no error state:\n%s", v)
	}
}

// The ✓ glows and settles over a few frames when animations are on.
func TestSettingsSavedFades(t *testing.T) {
	m, _ := settingsModel(t, termenv.TrueColor, 120, 36)
	m.anim = true
	press(m, ",j")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if cmd == nil {
		t.Fatal("no fade tick")
	}
	first := m.savedMark()
	for i := 0; i < settingsFrames; i++ {
		m.Update(settingsTickMsg{m.settings.gen})
	}
	if last := m.savedMark(); last == first || !strings.Contains(ansi.Strip(last), "✓ saved") {
		t.Errorf("no fade: %q → %q", first, last)
	}
	if c := m.settingsTick(settingsTickMsg{m.settings.gen}); c != nil {
		t.Error("the fade should stop")
	}
}

// The sign-in row: where from and until when, never a cookie; s reads
// the browser again and says how it went.
func TestSettingsSignIn(t *testing.T) {
	m, f := settingsModel(t, termenv.Ascii, 120, 36)
	press(m, ",G")
	v := m.View()
	if !strings.Contains(v, "rohit · from Chrome (Default profile) · until") || !strings.Contains(v, "s signs in") {
		t.Errorf("sign-in row:\n%s", v)
	}
	f.signIn = func() (app.SignInResult, error) {
		return app.SignInResult{Username: "rohit", Browser: "Chrome", Profile: "Default", Expires: now.AddDate(0, 0, 14), Verified: true}, nil
	}
	press(m, "s")
	if v := m.View(); !strings.Contains(v, "✓ Signed in as rohit from Chrome · until") {
		t.Errorf("no success:\n%s", v)
	}
	f.signIn = func() (app.SignInResult, error) {
		return app.SignInResult{}, &app.SignInError{Message: "Chrome has no leetcode.com sign-in. Sign in there, then press s."}
	}
	press(m, "s")
	if v := m.View(); !strings.Contains(v, "✗ Chrome has no leetcode.com sign-in") {
		t.Errorf("no failure:\n%s", v)
	}
	f.info = app.SignInInfo{}
	press(m, "\x1b,")
	if v := m.View(); !strings.Contains(v, "○ signed out") {
		t.Errorf("signed out:\n%s", v)
	}
}

// Ghostty and Terminal.app: the same page, each saying how images are
// drawn this session.
func TestSettingsBothTerminals(t *testing.T) {
	for _, c := range []struct {
		p    images.Protocol
		want string
	}{{images.Blocks, "this session: blocks"}, {images.Kitty, "this session: kitty"}} {
		f := newFake(t, true)
		m := New(Options{Backend: f, Renderer: colourRenderer(termenv.TrueColor), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true, Images: c.p})
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
		press(m, ",")
		if v := ansi.Strip(m.View()); !strings.Contains(v, c.want) {
			t.Errorf("%v: no %q", c.p, c.want)
		}
	}
}

func TestSettingsResize(t *testing.T) {
	m, _ := settingsModel(t, termenv.TrueColor, 120, 36)
	press(m, ",jjjjjjj")
	checkResizes(t, m)
	press(m, "G")
	checkResizes(t, m)
}

// The tab row keeps the current tab in view however narrow.
func TestTabsNarrow(t *testing.T) {
	m, _ := settingsModel(t, termenv.Ascii, 60, 20)
	press(m, "7")
	head := strings.Split(m.View(), "\n")[0]
	if !strings.Contains(head, "Settings") || !strings.Contains(head, "‹") {
		t.Errorf("60 columns: %q", head)
	}
	press(m, "1")
	head = strings.Split(m.View(), "\n")[0]
	if !strings.Contains(head, "Home") || !strings.Contains(head, "›") {
		t.Errorf("60 columns: %q", head)
	}
}

// A new sync interval starts a new loop; the old one's ticks are dropped.
func TestSyncIntervalChange(t *testing.T) {
	m, f := settingsModel(t, termenv.Ascii, 120, 36)
	m.o.NoFetch = false
	old := m.syncGen
	if cmd := m.setSyncInterval(5 * time.Minute); cmd == nil {
		t.Fatal("no new tick")
	}
	if _, cmd := m.Update(syncTickMsg{old}); cmd != nil {
		t.Error("a stale tick synced")
	}
	if _, cmd := m.Update(syncMsg{gen: old}); collect(cmd) != nil && len(collect(cmd)) > 0 {
		t.Error("a stale sync scheduled another")
	}
	m.setSyncInterval(0)
	if m.syncNow() != nil {
		t.Error("off still syncs")
	}
	_ = f
}

// The footer and ? name as many tabs as there are.
func TestTabsHintCount(t *testing.T) {
	m, _ := settingsModel(t, termenv.Ascii, 200, 40)
	want := fmt.Sprintf("1-%d tabs", len(tabNames))
	if !strings.Contains(m.View(), want) {
		t.Errorf("footer lacks %q", want)
	}
	press(m, "?")
	if v := m.View(); !strings.Contains(v, fmt.Sprintf("1-%d", len(tabNames))) || strings.Contains(v, "1-6 ") {
		t.Errorf("help:\n%s", v)
	}
	if len(keys.Tabs.Keys()) != len(tabNames) {
		t.Errorf("tab keys %v", keys.Tabs.Keys())
	}
}
