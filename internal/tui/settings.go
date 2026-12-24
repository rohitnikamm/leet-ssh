package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// The Settings page (, or the Settings tab): config.toml's everyday keys,
// changed with ← → and saved one key at a time, at once. The change shows
// straight away where it can (theme, snow, sync…). The cookies are never
// shown or written here; the sign-in row says only where they come from
// and until when, and s reads them from the browser again.

type settingsView struct {
	cursor  int
	vals    map[string]string
	info    app.SignInInfo
	back    tabID // the tab , came from
	over    bool  // opened over a problem
	saved   int   // the row whose change was just saved, or -1
	savedAt int   // frame of its ✓ (a short fade)
	gen     int
	err     string
	signing bool
	signMsg string
	signBad bool
	hits    hits // the rows and their choices, where the page drew them
}

type settingsTickMsg struct{ gen int }
type signInMsg struct {
	res app.SignInResult
	err error
}

// A setting row.
type setRow struct {
	key, label, group string
	opts              []string          // values ← → walks through (nil: computed)
	names             map[string]string // how a value reads, when not as written
	segmented         bool              // draw every value, the current one lit
	note              string
	action            string // a row that does something: "signin", "offline", "queue"
}

var settingRows = []setRow{
	{key: "theme", label: "Theme", group: "Look",
		note: "Colours for every screen. ← → tries one at once; enter lists them all with their swatches."},
	{key: "background", label: "Background", group: "Look", opts: []string{"auto", "terminal", "theme"}, segmented: true,
		note: "terminal keeps your terminal's own background (see-through if it is); theme paints the theme's; auto paints it only when the theme is light on a dark terminal or the other way round."},
	{key: "animations", label: "Animations", group: "Look", opts: []string{"on", "off"}, segmented: true,
		note: "Off shows every animation's last frame: result cards, dials, the advent tree. Snow stays as set below."},

	{key: "snow", label: "Snow", group: "Season", opts: []string{"auto", "on", "off"}, segmented: true,
		note: "auto snows from December 1 to January 6. * turns it on or off anywhere, and so does the tree at the top right."},
	{key: "snow_sweep", label: "Snow sweep", group: "Season", opts: []string{"off", "on"}, segmented: true,
		note: "On, the mouse sweeps snow off the screen. leet then asks the terminal for the mouse, so while it snows the trackpad no longer scrolls your terminal's history."},
	{key: "advent", label: "Advent tree", group: "Season", opts: []string{"auto", "off"}, segmented: true,
		note: "auto shows the December tree on Home: a light for each day you solve a problem, the star on the 25th."},

	{key: "default_language", label: "Language", group: "Problems",
		note: "What a problem opens in until you pick a language for it with l."},
	{key: "editor", label: "Editor", group: "Problems", names: map[string]string{"": "leet's editor", "leet": "leet's editor", "$EDITOR": "$EDITOR, then vim"},
		note: "What e and E open your solution in. leet's own editor colours your code in the theme, needs no vim keys and saves before every run; vim runs in the pane as before; $EDITOR is your SSH session's, then vim."},
	{key: "images", label: "Images", group: "Problems", opts: []string{"auto", "kitty", "iterm2", "sixel", "blocks", "off"}, segmented: true,
		note: "How diagrams are drawn. auto asks the terminal: Ghostty and kitty get real images, Terminal.app coloured blocks. A change applies from your next session."},
	{key: "panel_backdrop", label: "List panel", group: "Problems", opts: []string{"solid", "frosted"}, segmented: true,
		note: "How the list panel (L) covers the problem: solid, or frosted, its colours glowing faintly through."},
	{key: "mouse", label: "Mouse", group: "Problems", opts: []string{"off", "on"}, segmented: true,
		note: "On, you can click tabs, hints, solutions and buttons, and the wheel scrolls the pane under the pointer. Off by default: while leet has the mouse the trackpad scrolls leet, not your terminal, and selecting text needs Option (⌥) held."},
	{key: "ask_provider", label: "Tutor", group: "Problems", opts: []string{"claude", "chatgpt"}, segmented: true,
		names: map[string]string{"claude": "Claude", "chatgpt": "ChatGPT"},
		note:  "Who a (Ask) asks, through its own app on this Mac and your own sign-in: claude, or codex for ChatGPT. It gives hints, never the solution."},

	{key: "", label: "Save offline", group: "Offline", action: "offline"},
	{key: "", label: "Queue", group: "Offline", action: "queue"},

	{key: "sync_interval", label: "Sync", group: "LeetCode", opts: []string{"1m", "2m", "5m", "15m", "off"}, segmented: true,
		names: map[string]string{"1m": "1 min", "2m": "2 min", "5m": "5 min", "15m": "15 min"},
		note:  "How often leet checks leetcode.com for problems you solved there, so they get their ✓ here too."},
	{key: "", label: "Sign-in", group: "LeetCode", action: "signin"},
}

var editors = []string{"", "vim", "$EDITOR"}

func (m *Model) settingsShown() bool {
	return m.settings != nil && (m.settings.over || (m.prob == nil && m.tab == tabSettings))
}

// openSettings is ,: the Settings tab, or the page over an open problem.
func (m *Model) openSettings() tea.Cmd {
	s := m.settings
	s.vals = m.o.Backend.Settings()
	s.info = m.o.Backend.SignInInfo()
	s.saved, s.err = -1, ""
	if m.prob != nil {
		s.over = true
		return nil
	}
	if m.tab != tabSettings {
		s.back = m.tab
	}
	m.tab = tabSettings
	return nil
}

func (m *Model) closeSettings() {
	s := m.settings
	if s.over {
		s.over = false
		return
	}
	m.tab = s.back
	if m.tab == tabSettings {
		m.tab = tabHome
	}
}

func (s *settingsView) opts(r setRow) []string {
	switch r.key {
	case "theme":
		var o []string
		for _, t := range themes {
			o = append(o, t.Name)
		}
		return o
	case "default_language":
		var o []string
		for _, l := range leetcode.Langs {
			o = append(o, l.Slug)
		}
		return o
	case "editor":
		o := append([]string(nil), editors...)
		if v := s.vals["editor"]; !slices.Contains(o, v) && v != "leet" {
			o = append(o, v)
		}
		return o
	}
	return r.opts
}

func (s *settingsView) name(r setRow, v string) string {
	switch r.key {
	case "theme":
		t, _ := LookupTheme(v)
		return t.Title
	case "default_language":
		return leetcode.LangBySlug(v).Name
	}
	if n, ok := r.names[v]; ok {
		return n
	}
	return v
}

func (m *Model) settingsKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	s := m.settings
	if s.vals == nil {
		s.vals = m.o.Backend.Settings()
		s.info = m.o.Backend.SignInInfo()
	}
	n := len(settingRows)
	switch msg.String() {
	case "up", "k":
		s.cursor = (s.cursor + n - 1) % n
	case "down", "j":
		s.cursor = (s.cursor + 1) % n
	case "home", "g":
		s.cursor = 0
	case "end", "G":
		s.cursor = n - 1
	case "left", "h":
		return m.stepSetting(-1), true
	case "right", "l", " ":
		return m.stepSetting(1), true
	case "enter":
		if settingRows[s.cursor].key == "theme" {
			m.openThemes()
			return nil, true
		}
		switch settingRows[s.cursor].action {
		case "signin":
			return m.settingsSignIn(), true
		case "offline":
			return m.saveOffline(), true
		case "queue":
			m.openQueue()
			return nil, true
		}
		return m.stepSetting(1), true
	case "s":
		return m.settingsSignIn(), true
	case "esc", "q", ",":
		m.closeSettings()
	default:
		return nil, false
	}
	s.saved, s.err = -1, ""
	return nil, true
}

// stepSetting moves the selected row's value by d, applies it and saves it.
func (m *Model) stepSetting(d int) tea.Cmd {
	s := m.settings
	r := settingRows[s.cursor]
	if r.key == "" {
		return nil
	}
	o := s.opts(r)
	i := max(slices.Index(o, s.vals[r.key]), 0)
	if s.vals[r.key] == "" && r.key == "theme" {
		i = 0
	}
	if r.segmented && (i+d < 0 || i+d >= len(o)) {
		return nil // a row of choices stops at its ends
	}
	v := o[(i+d+len(o))%len(o)]
	s.vals[r.key] = v
	cmd := m.applySetting(r.key, v)
	s.err = ""
	if err := m.o.Backend.SetSetting(r.key, v); err != nil {
		s.saved, s.err = -1, "Could not save "+r.label+": "+err.Error()
		return cmd
	}
	s.saved, s.savedAt = s.cursor, 0
	s.gen++
	if m.anim {
		gen := s.gen
		cmd = tea.Batch(cmd, tea.Tick(settingsFrame, func(time.Time) tea.Msg { return settingsTickMsg{gen} }))
	}
	return cmd
}

const (
	settingsFrame  = 60 * time.Millisecond
	settingsFrames = 24 // the ✓ glows, then settles
)

func (m *Model) settingsTick(msg settingsTickMsg) tea.Cmd {
	s := m.settings
	if msg.gen != s.gen || s.saved < 0 {
		return nil
	}
	s.savedAt++
	if s.savedAt >= settingsFrames {
		return nil
	}
	gen := s.gen
	return tea.Tick(settingsFrame, func(time.Time) tea.Msg { return settingsTickMsg{gen} })
}

// applySetting makes a change show at once, where it can.
func (m *Model) applySetting(key, v string) tea.Cmd {
	switch key {
	case "theme":
		t, _ := LookupTheme(v)
		m.applyTheme(t)
	case "background":
		m.background = v
	case "animations":
		m.anim = v != "off" && !m.o.ReduceMotion
	case "snow":
		on := snowWanted(v, m.o.Now(), false)
		if on == m.snow.on {
			return nil
		}
		m.snow.on = on
		if !on {
			m.snow.flakes, m.snow.parts = nil, nil
			m.snow.piles = map[[2]int]int{}
			return m.syncMouse()
		}
		return tea.Batch(m.snowTickCmd(), m.syncMouse())
	case "snow_sweep":
		m.sweep = v == "on"
		return m.syncMouse()
	case "mouse":
		m.mouse = v == "on"
		return m.syncMouse()
	case "advent":
		m.adventSetting = v
	case "panel_backdrop":
		m.frosted = v == "frosted"
	case "sync_interval":
		return m.setSyncInterval(syncInterval(v))
	case "ask_provider":
		if p := m.prob; p != nil && p.ask.provider != "" && !p.ask.streaming {
			p.ask.provider, p.ask.model, p.ask.err, p.ask.signedOut, p.ask.codexOut = v, "", nil, false, false
			p.renderAsk()
		}
	}
	return nil
}

func (m *Model) settingsSignIn() tea.Cmd {
	s := m.settings
	if s.signing {
		return nil
	}
	s.signing, s.signMsg, s.signBad = true, "", false
	b, ctx := m.o.Backend, m.ctx
	return tea.Batch(m.startSpin(), func() tea.Msg {
		res, err := b.SignIn(ctx, "")
		return signInMsg{res, err}
	})
}

func (m *Model) signInDone(msg signInMsg) tea.Cmd {
	s := m.settings
	s.signing = false
	s.info = m.o.Backend.SignInInfo()
	if msg.err != nil {
		s.signMsg, s.signBad = msg.err.Error(), true
		return nil
	}
	r := msg.res
	who := ""
	if r.Username != "" {
		who = " as " + r.Username
	}
	s.signMsg = fmt.Sprintf("Signed in%s from %s · until %s", who, r.Browser, app.ExpiryText(r.Expires))
	if !r.Verified {
		s.signMsg = fmt.Sprintf("Read the sign-in from %s; LeetCode didn't answer to confirm it", r.Browser)
	}
	return m.loadProfile(true)
}

// settingsView draws the page into w×h.
func (m *Model) settingsPage(w, h int) string {
	st := m.st
	s := m.settings
	if s.vals == nil {
		s.vals = m.o.Backend.Settings()
		s.info = m.o.Backend.SignInInfo()
	}
	bw := min(w, 100)
	iw := bw - 4
	labelW := 14
	if iw < 64 {
		labelW = 12
	}
	valW := iw - labelW - 3

	// The note under the list: the selected row's, or what just went wrong.
	var note []string
	r := settingRows[s.cursor]
	noteText := r.note
	switch r.action {
	case "signin":
		noteText = m.signInNote()
	case "offline":
		noteText = m.offlineNote()
	case "queue":
		noteText = queueNote
	}
	noteH := 3
	if h < 22 {
		noteH = 2
	}
	switch {
	case s.err != "":
		note = wrap(st.Bad.Render, "✗ "+s.err, iw, noteH)
	case r.action == "signin" && s.signMsg != "":
		render := st.Good.Render
		mark := "✓ "
		if s.signBad {
			render, mark = st.Bad.Render, "✗ "
		}
		note = wrap(render, mark+s.signMsg, iw, noteH)
	default:
		note = wrap(st.Muted.Render, noteText, iw, noteH)
	}

	type line struct {
		s     string
		row   int // the setting row, or -1
		blank bool
	}
	var ls []line
	group := ""
	for i, row := range settingRows {
		if row.group != group {
			if group != "" {
				ls = append(ls, line{"", -1, true})
			}
			group = row.group
			rule := st.r.NewStyle().Foreground(st.T.Border).Render(strings.Repeat("─", max(iw-len(group)-1, 0)))
			ls = append(ls, line{st.Section.Render(group) + " " + rule, -1, false})
		}
		ls = append(ls, line{m.settingLine(i, labelW, valW), i, false})
	}
	top := 0
	if h >= 30 {
		top = 1 // a line of air above the card
	}
	room := max(h-top-2-1-len(note), 3) // box edges, a rule, the note
	if len(ls) > room {
		var tight []line
		for _, l := range ls {
			if !l.blank {
				tight = append(tight, l)
			}
		}
		ls = tight
	}
	if len(ls) > room {
		at := 0
		for i, l := range ls {
			if l.row == s.cursor {
				at = i
			}
		}
		first := min(max(at-room/2, 0), len(ls)-room)
		ls = ls[first : first+room]
	}
	var body []string
	pad0 := max((w-bw)/2, 0)
	s.hits = s.hits[:0]
	for k, l := range ls {
		body = append(body, l.s)
		if l.row >= 0 {
			m.settingHits(l.row, pad0+2, top+1+k, iw, labelW)
		}
	}
	body = append(body, st.Faint.Render(strings.Repeat("╌", iw)))
	body = append(body, note...)
	for len(note) < noteH && len(body)+2 < h-top {
		body = append(body, "") // the card keeps its height as notes change
		note = append(note, "")
	}
	box := m.box("Settings", "saved to config.toml as you go", body, bw, min(len(body)+2, h-top), st.T.Accent)
	pad := strings.Repeat(" ", max((w-bw)/2, 0))
	out := make([]string, top)
	for _, l := range box {
		out = append(out, pad+l)
	}
	return strings.Join(out, "\n")
}

// settingHits notes row i, drawn at (x, y): a click picks the row, and a
// click on one of its choices picks that too.
func (m *Model) settingHits(i, x, y, w, labelW int) {
	s := m.settings
	s.hits.click(x, y, w, 1, func() tea.Cmd {
		s.cursor = i
		return nil
	})
	r := settingRows[i]
	if !r.segmented {
		return
	}
	ox := x + 2 + labelW + 1
	for j, o := range r.opts {
		ow := ansi.StringWidth(s.name(r, o)) + 2
		j := j
		s.hits.click(ox, y, ow, 1, func() tea.Cmd {
			s.cursor = i
			cur := max(slices.Index(r.opts, s.vals[r.key]), 0)
			if j == cur {
				return nil
			}
			return m.stepSetting(j - cur)
		})
		ox += ow
	}
}

// settingLine is one row: the cursor bar, the label, the value.
func (m *Model) settingLine(i, labelW, valW int) string {
	st := m.st
	s := m.settings
	r := settingRows[i]
	sel := i == s.cursor
	bar := "  "
	label := st.Text.Render(fmt.Sprintf("%-*s", labelW, r.label))
	if sel {
		bar = st.Accent.Render("▌ ")
		label = st.Bold.Render(fmt.Sprintf("%-*s", labelW, r.label))
	}
	var val string
	switch r.action {
	case "signin":
		val = m.signInValue(sel)
	case "offline":
		val = m.offlineValue(sel)
	case "queue":
		val = m.queueValue(sel)
	default:
		val = m.settingValue(r, sel, valW)
	}
	if s.saved == i && s.err == "" {
		val += "  " + m.savedMark()
	}
	return ansi.Truncate(bar+label+" "+val, labelW+valW+3, "…")
}

func (m *Model) settingValue(r setRow, sel bool, w int) string {
	st := m.st
	s := m.settings
	v := s.vals[r.key]
	ascii := m.o.Renderer.ColorProfile() == termenv.Ascii
	if r.segmented {
		var b strings.Builder
		for _, o := range r.opts {
			name := s.name(r, o)
			switch {
			case o == v && ascii:
				b.WriteString("[" + name + "]")
			case o == v && sel:
				b.WriteString(st.r.NewStyle().Background(st.T.Accent).Foreground(st.T.OnAccent).Bold(true).Render(" " + name + " "))
			case o == v:
				b.WriteString(st.r.NewStyle().Background(st.T.Highlight).Foreground(st.T.Text).Bold(true).Render(" " + name + " "))
			default:
				b.WriteString(st.Faint.Render(" " + name + " "))
			}
		}
		seg := b.String()
		if hint := m.settingHint(r); lipgloss.Width(seg+hint) <= w {
			return seg + hint
		}
		if lipgloss.Width(seg) <= w {
			return seg
		}
	}
	arrow := st.Faint
	if sel {
		arrow = st.Accent
	}
	out := arrow.Render("‹ ") + st.Text.Bold(sel).Render(s.name(r, v)) + arrow.Render(" ›")
	if r.key == "theme" {
		t, _ := LookupTheme(v)
		out += "  "
		for _, c := range []Color{t.Accent, t.Easy, t.Medium, t.Hard, t.Accent2} {
			out += st.r.NewStyle().Foreground(c).Render("●")
		}
		if t.Light {
			out += st.Faint.Render("  light")
		}
	}
	return out + m.settingHint(r)
}

// settingHint is a faint word after some values: what this session does.
func (m *Model) settingHint(r setRow) string {
	st := m.st
	switch r.key {
	case "images":
		return st.Faint.Render("  this session: " + protocolName(m.o.Images))
	case "snow":
		if m.snow.on {
			return st.Faint.Render("  snowing")
		}
	}
	return ""
}

func protocolName(p images.Protocol) string {
	switch p {
	case images.Kitty:
		return "kitty"
	case images.ITerm2:
		return "iterm2"
	case images.Sixel:
		return "sixel"
	case images.Off:
		return "off"
	}
	return "blocks"
}

// savedMark is the ✓ after a saved value: bright, then settling to quiet.
func (m *Model) savedMark() string {
	st := m.st
	if m.o.Renderer.ColorProfile() == termenv.Ascii {
		return "✓ saved"
	}
	t := 1.0
	if m.anim {
		t = float64(m.settings.savedAt) / settingsFrames
	}
	c := mix(st.Hex(st.T.Good), st.Hex(st.T.Muted), max(t-0.3, 0)/0.7)
	return st.r.NewStyle().Foreground(lipgloss.Color(c)).Bold(t < 0.5).Render("✓ saved")
}

func (m *Model) signInValue(sel bool) string {
	st := m.st
	s := m.settings
	in := s.info
	if s.signing {
		return m.spin.View() + " " + st.Muted.Render("reading the sign-in from "+orChrome(in.Source)+"…")
	}
	key := ""
	if sel {
		key = "  " + st.Key.Render("s") + st.KeyDesc.Render(" signs in")
	}
	if !in.SignedIn {
		return st.Faint.Render("○ ") + st.Muted.Render("signed out") + key
	}
	dot := st.Good.Render("● ")
	expired := !in.Expires.IsZero() && !in.Expires.After(m.o.Now())
	if expired {
		dot = st.Warn.Render("● ")
	}
	who := "signed in"
	if m.profile != nil && m.profile.Username != "" {
		who = m.profile.Username
	}
	parts := []string{st.Text.Render(who)}
	if in.Source == "" {
		parts = append(parts, st.Muted.Render("cookies pasted by hand"))
	} else {
		from := "from " + in.Source
		if in.Profile != "" {
			from += " (" + in.Profile + ")"
		}
		parts = append(parts, st.Muted.Render(from))
	}
	switch {
	case expired:
		parts = append(parts, st.Warn.Render("expired "+app.ExpiryText(in.Expires)))
	case !in.Expires.IsZero():
		parts = append(parts, st.Muted.Render("until "+app.ExpiryText(in.Expires)))
	}
	return dot + strings.Join(parts, st.Faint.Render(" · ")) + key
}

func (m *Model) signInNote() string {
	in := m.settings.info
	if in.Source == "" {
		return `Your cookies are pasted by hand (cookie_source = "manual"). s reads them from Chrome instead; macOS may ask the Mac running leet for Keychain access.`
	}
	return "leet reads your leetcode.com sign-in from " + in.Source + " and again by itself when LeetCode stops taking it. s reads it now; macOS may ask the Mac running leet for Keychain access."
}

func orChrome(s string) string {
	if s == "" {
		return "Chrome"
	}
	return s
}
