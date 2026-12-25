// Package tui is leet's Bubble Tea interface.
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/editor"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
	"github.com/rohitnikamm/leet/internal/lists"
	"github.com/rohitnikamm/leet/internal/state"
)

// Options configure a TUI session.
type Options struct {
	Backend  app.Backend
	Renderer *lipgloss.Renderer
	Env      []string         // the SSH client's environment (EDITOR, LANG, ...)
	Term     string           // the client's TERM, passed to the editor
	Now      func() time.Time // clock (tests fix it)
	NoFetch  bool             // tests: do not start background loads on Init

	// Context ends with the SSH session; it stops a running editor so a
	// dropped connection does not leave vim behind.
	Context context.Context

	// ReduceMotion skips the verdict animations (tests use it for stable goldens).
	ReduceMotion bool

	// Images is how statement images are drawn in this terminal (zero: blocks).
	Images    images.Protocol
	TrueColor bool           // 24-bit colour for block images
	CellW     int            // cell size in pixels (sixel)
	CellH     int            //
	Send      func(b []byte) // writes straight to the terminal (kitty images)

	// Theme overrides config.toml's theme for this session (leet --theme).
	Theme string
	// Seed makes the snow (and other randomness) repeatable; 0 is random.
	Seed int64
}

type tabID int

const (
	tabHome tabID = iota
	tabReview
	tabNeet
	tabBlind
	tabStarred
	tabCompanies
	tabAll
	tabSettings
)

var tabNames = []string{"Home", "Review", "NeetCode 150", "Blind 75", "Starred", "Companies", "All", "Settings"}

// Model is the root of the TUI.
type Model struct {
	o  Options
	st Styles

	background    string // config.toml's background setting
	anim          bool   // animations on (config animations, not ReduceMotion)
	snow          *snowState
	lastMouseX    int
	mouseOn       bool              // mouse reporting asked of the terminal
	mouseAll      bool              // and every motion (for sweeping), not just clicks
	mouse         bool              // mouse = "on": clicks and the wheel work everywhere
	hits          hits              // the last frame's clickable regions
	clip          *editor.Clipboard // what leet's editors copied this session
	grab          *region           // the drag region the left button went down in
	kitty         kittyState        // the kitty keyboard mode, for leet's editor
	pressed       *region           // the region a button went down on
	fired         region            // the last region a click ran, and when
	firedAt       time.Time
	sweep         bool // snow_sweep = "on": the mouse sweeps snow
	frosted       bool // panel_backdrop = "frosted": the page glows through the list panel, blurred
	wheel         wheelState
	wheelClock    func() time.Time // time.Now; tests set it
	pileRenderer  pileRenderer     // how settled snow is drawn (columnPiles)
	advent        adventState
	adventSetting string
	lastFrame     []string             // the last frame before snow
	plowSent      map[uint32]bool      // plow images the terminal has (kitty)
	snowPix       snowArtState         // snow pictures the terminal has (kitty)
	artSent       map[uint32]string    // pixel art the terminal has, by id: what it shows (kitty)
	playlist      *state.Playlist      // the list the problem was opened from
	panel         *panelState          // L: that list over the left side
	hdrHits       []hit                // the header's playlist buttons
	lastView      string               // the last frame drawn
	quiet         bool                 // nothing changed since lastView (a queued mouse move)
	synced        map[string]string    // statuses learned from LeetCode this session
	newSet        map[string]time.Time // problems first seen in the last week
	checkAfter    bool                 // R: look for new problems once the list is in
	newsFlash     string               // the new problems' toast, once their list is in

	themes    *themePicker  // the theme list (enter on Settings' Theme row)
	settings  *settingsView // the Settings page's state
	syncEvery time.Duration // sync_interval; 0 is off
	syncGen   int           // bumps when the interval changes
	ctx       context.Context

	w, h int
	tab  tabID

	problems  []leetcode.Problem
	bySlug    map[string]leetcode.Problem
	loading   bool
	loadDone  int
	loadTotal int
	loadErr   error

	profile        *app.Profile
	profileErr     error
	profileLoading bool

	spin spinner.Model
	help help.Model

	home        homeView
	review      reviewView
	rater       *rater         // the d card: rate a problem for Review
	saver       *saver         // the + card: save a problem to a LeetCode list
	session     *session       // a Review session (p), while one runs
	confirm     *confirmGiveUp // "Leave it unrated?" in a session
	off         offlineState   // LeetCode can't be reached; the submit queue
	queue       *queueView     // Q: the queued submits
	unratedSeen bool           // the one-time "N solved problems aren't in Review" notice was shown
	curated     [2]*curatedView
	starred     *starredView
	stars       starsState
	companies   *companiesView
	all         *allView
	prob        *problemView

	showHelp bool
	picker   *tagPicker // the t key's tag picker, over the current list
	flash    string
	flashErr bool
	flashID  int

	seenSignIn time.Time // the last sign-in refresh this session has shown
}

// New builds the root model.
func New(o Options) *Model {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Renderer == nil {
		o.Renderer = lipgloss.DefaultRenderer()
	}
	name, bg := o.Backend.ThemeSetting()
	if o.Theme != "" {
		name = o.Theme
	}
	theme, _ := LookupTheme(name)
	st := NewStyles(o.Renderer, theme)
	if o.Context == nil {
		o.Context = context.Background()
	}
	m := &Model{o: o, st: st, ctx: o.Context, bySlug: map[string]leetcode.Problem{}, w: 80, h: 24, background: bg}
	snowSetting, animSetting, adventSetting := o.Backend.Effects()
	m.adventSetting = adventSetting
	m.sweep = o.Backend.SnowSweep()
	m.mouse = o.Backend.Mouse()
	m.newSet = o.Backend.NewProblems()
	m.off.queued = map[string]bool{}
	for _, it := range o.Backend.Queue() {
		m.off.queued[it.Slug] = true
	}
	m.frosted = o.Backend.PanelFrosted()
	m.anim = animSetting != "off" && !o.ReduceMotion
	seed := o.Seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	m.snow = newSnow(seed)
	m.snow.on = snowWanted(snowSetting, o.Now(), animSetting == "off")
	m.lastMouseX = -1
	m.plowSent = map[uint32]bool{}
	m.playlist = o.Backend.Playlist()
	m.spin = spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(st.Accent))
	m.help = newHelp(st)
	m.curated[0] = newCuratedView(m, lists.NeetCode150())
	m.curated[1] = newCuratedView(m, lists.Blind75())
	m.companies = newCompaniesView(m)
	m.all = newAllView(m)
	m.starred = newStarredView(m)
	m.stars.more = o.Backend.MoreStarLists()
	m.applyStars(o.Backend.StarLists())
	m.seenSignIn = o.Backend.SignInStatus().At
	m.syncEvery = syncInterval(o.Backend.Settings()["sync_interval"])
	m.settings = &settingsView{}
	return m
}

// ---- messages ---------------------------------------------------------------

type problemsMsg struct {
	ps  []leetcode.Problem
	err error
}
type loadProgressMsg struct{ done, total int }
type profileMsg struct {
	p   *app.Profile
	err error
}
type flashTimeoutMsg struct{ id int }

// Init starts loading the problem list and the profile.
func (m *Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.snow.on {
		cmds = append(cmds, m.snowTickCmd())
	}
	cmds = append(cmds, m.syncMouse())
	if m.o.NoFetch {
		return tea.Batch(cmds...)
	}
	if len(m.off.queued) > 0 {
		cmds = append(cmds, m.watchQueue())
	}
	return tea.Batch(append(cmds, m.loadProblems(false), m.loadProfile(false), m.loadStars(), m.spin.Tick, m.syncNow())...)
}

func (m *Model) loadProblems(force bool) tea.Cmd {
	m.loading = true
	m.loadErr = nil
	ch := make(chan tea.Msg, 8)
	go func() {
		ps, err := m.o.Backend.Problems(m.ctx, force, func(done, total int) {
			select {
			case ch <- loadProgressMsg{done, total}:
			default:
			}
		})
		ch <- problemsMsg{ps, err}
		close(ch)
	}()
	return waitFor(ch)
}

type chanMsg struct {
	msg tea.Msg
	ch  chan tea.Msg
}

func waitFor(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return chanMsg{msg, ch}
	}
}

func (m *Model) loadProfile(force bool) tea.Cmd {
	m.profileLoading = true
	return func() tea.Msg {
		p, err := m.o.Backend.Profile(m.ctx, force)
		return profileMsg{p, err}
	}
}

func (m *Model) setFlash(s string, isErr bool) tea.Cmd {
	m.flash, m.flashErr = s, isErr
	m.flashID++
	id := m.flashID
	d := 4 * time.Second
	if isErr || len(s) > 60 {
		d = 8 * time.Second
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return flashTimeoutMsg{id} })
}

// SetProblems loads a problem list directly (tests, and after a fetch).
func (m *Model) SetProblems(ps []leetcode.Problem) {
	ps = slices.Clone(ps) // the session marks its own copy (the service's is shared)
	m.problems = ps
	m.bySlug = make(map[string]leetcode.Problem, len(ps))
	for i := range ps {
		_, ps[i].New = m.newSet[ps[i].Slug]
		ps[i].Queued = m.off.queued[ps[i].Slug]
		m.bySlug[ps[i].Slug] = ps[i]
	}
	m.loading = false
	m.applySynced(m.synced)
	for _, c := range m.curated {
		c.rebuild()
	}
	m.starred.rebuild()
	m.all.rebuild()
}

// SetProfile sets the profile directly (tests).
func (m *Model) SetProfile(p *app.Profile) {
	m.profile = p
	m.profileLoading = false
	m.startDials()
}

func (m *Model) problem(slug string) leetcode.Problem {
	if p, ok := m.bySlug[slug]; ok {
		return p
	}
	return leetcode.Problem{Slug: slug, Title: titleFromSlug(slug)}
}

func titleFromSlug(slug string) string {
	words := strings.Split(slug, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// ---- update -----------------------------------------------------------------

// noticeSignIn shows "Refreshed sign-in from Chrome" once per refresh, and
// reloads the profile (so the header shows who is signed in) if asked.
func (m *Model) noticeSignIn(reload bool) tea.Cmd {
	ev := m.o.Backend.SignInStatus()
	if ev.Message == "" || !ev.At.After(m.seenSignIn) {
		return nil
	}
	m.seenSignIn = ev.At
	cmds := []tea.Cmd{m.setFlash(ev.Message, false)}
	if reload {
		cmds = append(cmds, m.loadProfile(true))
	}
	return tea.Batch(cmds...)
}

// extKeyMsg is a CSI sequence Bubble Tea v1 did not read (a key from
// the kitty protocol or modifyOtherKeys), copied out of its buffer.
type extKeyMsg struct{ b []byte }

// Update handles a message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if b, ok := editor.UnknownCSI(msg); ok {
		// First thing: the bytes are Bubble Tea's read buffer, which the
		// next read overwrites.
		msg = extKeyMsg{b: append([]byte(nil), b...)}
	}
	m.quiet = false
	if _, ok := msg.(tea.MouseMsg); !ok {
		// Anything else may change what is where: the regions come back
		// with the next frame, so no click lands on an old layout.
		m.hits = nil
	}
	if _, ok := msg.(editorDoneMsg); ok {
		// Running the editor full screen gave the terminal its mouse back.
		m.mouseOn, m.mouseAll = false, false
	}
	mod, cmd := m.update(msg)
	m.rateQueued()
	m.syncKitty()
	if c := m.adventCheck(); c != nil {
		cmd = tea.Batch(cmd, c)
	}
	if c := m.syncMouse(); c != nil {
		cmd = tea.Batch(cmd, c)
	}
	if _, ok := msg.(verdictMsg); ok {
		if c := m.noticeSignIn(true); c != nil {
			cmd = tea.Batch(cmd, c)
		}
	}
	return mod, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.cancelDrag() // its regions were for the old size
		m.w, m.h = msg.Width, msg.Height
		m.resize()
		return m, nil
	case chanMsg:
		_, cmd := m.update(msg.msg)
		return m, tea.Batch(cmd, waitFor(msg.ch))
	case probeTickMsg:
		return m, m.probe(msg.gen)
	case probeMsg:
		return m, m.probeUpdate(msg)
	case queueTickMsg:
		m.off.watching = false
		return m, m.readQueue()
	case queueMsg:
		return m, m.queueUpdate(msg)
	case saveProgressMsg, savedOfflineMsg:
		return m, m.saveUpdate(msg)
	case loadProgressMsg:
		m.loadDone, m.loadTotal = msg.done, msg.total
		return m, nil
	case newsMsg:
		return m, m.newsUpdate(msg)
	case problemsMsg:
		m.loading = false
		if msg.err != nil {
			m.loadErr = msg.err
			return m, m.setFlash("Could not fetch problems: "+msg.err.Error(), true)
		}
		m.SetProblems(msg.ps)
		var check tea.Cmd
		if m.checkAfter {
			m.checkAfter = false
			check = m.checkNew()
		}
		if f := m.newsFlash; f != "" {
			m.newsFlash = ""
			return m, tea.Batch(m.setFlash(f, false), check)
		}
		return m, tea.Batch(m.unratedNotice(), check)
	case profileMsg:
		m.profileLoading = false
		m.profile, m.profileErr = msg.p, msg.err
		dials := m.startDials()
		var se *app.SignInError
		switch {
		case errors.As(msg.err, &se):
			return m, m.setFlash(se.Message, true)
		case msg.err != nil && errors.Is(msg.err, leetcode.ErrRejected):
			return m, m.setFlash("LeetCode did not accept your cookies; copy them again into ~/.config/leet/config.toml", true)
		}
		return m, tea.Batch(m.noticeSignIn(false), dials, m.unratedNotice())
	case adventTickMsg:
		return m, m.adventTickUpdate()
	case dialTickMsg:
		return m, m.dialTickUpdate()
	case syncTickMsg:
		if msg.gen != m.syncGen {
			return m, nil
		}
		return m, m.syncNow()
	case syncMsg:
		return m, m.syncUpdate(msg)
	case settingsTickMsg:
		return m, m.settingsTick(msg)
	case signInMsg:
		return m, m.signInDone(msg)
	case flashTimeoutMsg:
		if msg.id == m.flashID {
			m.flash = ""
		}
		return m, nil
	case snowTickMsg:
		if !m.snow.on {
			return m, nil
		}
		m.snow.still = !m.anim
		m.snow.noPlow = m.prob != nil || m.typing()
		m.snow.sweepQueued()
		m.snow.step()
		return m, m.snowTickCmd()
	case tea.MouseMsg:
		return m, m.mouseMsg(msg)
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		var cmds []tea.Cmd
		if m.busy() {
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)
	case openProblemMsg:
		if msg.pl != nil {
			m.setPlaylist(msg.pl)
		}
		m.panel = nil
		return m, m.openProblem(msg.slug, msg.crumb)
	case sessionNextMsg:
		if m.session != nil && m.session.rated {
			return m, m.sessionAdvance()
		}
		return m, nil
	case solvedMsg:
		if p, ok := m.bySlug[msg.slug]; ok {
			p.Status = "ac"
			m.bySlug[msg.slug] = p
			for i := range m.problems {
				if m.problems[i].Slug == msg.slug {
					m.problems[i].Status = "ac"
				}
			}
			for _, c := range m.curated {
				c.rebuild()
			}
			m.starred.rebuild()
			m.all.rebuild()
		}
		return m, m.loadProfile(true)
	case companiesMsg, companyProblemsMsg:
		return m, m.companies.update(msg)
	case starsMsg:
		return m, m.starsUpdate(msg)
	case newListMsg:
		return m, m.newListUpdate(msg)
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}
	if x, ok := msg.(extKeyMsg); ok {
		return m, m.extKey(x.b)
	}

	// Everything else (async results, animation frames) goes to the active screen.
	if m.prob != nil {
		return m, m.prob.update(msg)
	}
	// Lists filter in the background and report back with their own messages.
	switch m.tab {
	case tabNeet, tabBlind:
		return m, updateList(&m.curated[m.tab-tabNeet].plist, msg)
	case tabStarred:
		if m.starred.c != nil {
			return m, updateList(&m.starred.c.plist, msg)
		}
	case tabAll:
		return m, updateList(&m.all.plist, msg)
	case tabCompanies:
		return m, m.companies.passMsg(msg)
	}
	return m, nil
}

func (m *Model) busy() bool {
	return m.loading || m.profileLoading || m.companies.loading || m.off.saving || (m.prob != nil && m.prob.busy())
}

func (m *Model) startSpin() tea.Cmd { return m.spin.Tick }

type openProblemMsg struct {
	slug, crumb string
	pl          *state.Playlist // the list it was opened from, as filtered
}
type solvedMsg struct{ slug string }

func (m *Model) openProblem(slug, crumb string) tea.Cmd {
	m.closeProblem()
	m.advent.litToday = m.adventOn() && m.adventLit()[min(m.adventToday(), 25)]
	m.prob = newProblemView(m, slug, crumb)
	m.resize()
	return tea.Batch(m.prob.load(false), m.startSpin())
}

func (m *Model) typing() bool {
	if m.prob != nil {
		return m.prob.typing() || m.prob.editorFocused()
	}
	switch m.tab {
	case tabNeet, tabBlind:
		return m.curated[m.tab-tabNeet].typing()
	case tabStarred:
		return m.starred.typing()
	case tabCompanies:
		return m.companies.typing()
	case tabAll:
		return m.all.typing()
	}
	return false
}

func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	// The rating card takes keys even over a focused editor (an Accepted
	// in the split view opens it there).
	if m.confirm != nil && msg.String() != "ctrl+c" {
		return m.confirm.key(m, msg)
	}
	if m.rater != nil && msg.String() != "ctrl+c" {
		return m.rater.key(m, msg)
	}
	if m.saver != nil && msg.String() != "ctrl+c" && !m.showHelp {
		return m.saver.key(m, msg)
	}
	if m.queue != nil && msg.String() != "ctrl+c" && !m.showHelp {
		return m.queueKey(msg)
	}
	if m.panel != nil && m.prob != nil && !m.showHelp && msg.String() != "ctrl+c" {
		return m.panelKey(msg)
	}
	if m.prob != nil && m.prob.askFocused() && !m.showHelp && m.panel == nil && m.picker == nil && m.themes == nil {
		return m.prob.askKey(msg) // the sidebar takes every key; esc closes it
	}
	if m.prob != nil && m.prob.editorFocused() && !m.showHelp {
		return m.prob.editorKey(msg) // everything goes to vim but ctrl+\
	}
	if msg.String() == "ctrl+c" {
		if m.prob != nil {
			m.prob.closeEditor(true) // let vim save and quit before leet goes
		}
		return tea.Quit
	}
	if m.showHelp {
		m.showHelp = false
		return nil
	}
	if m.themes != nil {
		return m.themeKey(msg)
	}
	if m.advent.overlay && m.prob == nil && m.tab == tabHome && !m.showHelp {
		return m.treeKey(msg)
	}
	if m.picker != nil {
		cmd, done := m.picker.handleKey(msg)
		if done {
			m.picker = nil
		}
		return cmd
	}
	if key.Matches(msg, keys.Search) && !m.typing() {
		return m.globalSearch()
	}
	if msg.String() == "Q" && !m.typing() {
		m.openQueue()
		return nil
	}
	if !m.typing() {
		if m.flash != "" && msg.String() != "o" {
			m.flash = ""
		}
		switch msg.String() {
		case "?":
			m.showHelp = true
			return nil
		case ",":
			if m.settingsShown() {
				m.closeSettings()
				return nil
			}
			return m.openSettings()
		case "*":
			return m.toggleSnow()
		case "P":
			if m.prob == nil {
				return m.callPlow()
			}
		}
	}
	if m.settingsShown() {
		if cmd, ok := m.settingsKey(msg); ok || m.settings.over {
			return cmd
		}
	}
	if m.prob != nil && !m.typing() && m.prob.modal == modalNone {
		switch msg.String() {
		case "[":
			return m.stepPlaylist(-1)
		case "]":
			return m.stepPlaylist(1)
		case "L":
			return m.openPanel()
		case "~":
			return m.shuffle()
		}
	}
	if m.prob != nil {
		cmd, closed := m.prob.handleKey(msg)
		if closed {
			if s := m.session; s != nil && s.current() == m.prob.slug && !s.rated {
				m.confirm = &confirmGiveUp{slug: m.prob.slug}
				return cmd
			}
			m.closeProblem()
		}
		return cmd
	}
	if !m.typing() {
		switch {
		case len(msg.String()) == 1 && msg.String() >= "1" && msg.String() <= fmt.Sprint(len(tabNames)):
			return m.switchTab(tabID(msg.String()[0] - '1'))
		case key.Matches(msg, keys.NextTab):
			return m.switchTab((m.tab + 1) % tabID(len(tabNames)))
		case msg.String() == "shift+tab":
			return m.switchTab((m.tab + tabID(len(tabNames)) - 1) % tabID(len(tabNames)))
		case msg.String() == "R":
			return m.refresh()
		}
	}
	if msg.String() == "+" && !m.typing() {
		if p, ok := m.selectedProblem(); ok {
			return m.openSaver(p.Slug)
		}
	}
	if msg.String() == "d" && !m.typing() {
		if p, ok := m.selectedProblem(); ok {
			m.openRater(p.Slug, m.o.Backend.Lang(p.Slug))
			return nil
		}
	}
	switch m.tab {
	case tabHome:
		if msg.String() == "/" {
			return m.globalSearch()
		}
		if msg.String() == "d" {
			return m.openRateQueue()
		}
		return m.home.handleKey(m, msg)
	case tabReview:
		return m.review.handleKey(m, msg)
	case tabNeet, tabBlind:
		return m.curated[m.tab-tabNeet].handleKey(msg)
	case tabStarred:
		return m.starred.handleKey(msg)
	case tabCompanies:
		return m.companies.handleKey(msg)
	case tabAll:
		return m.all.handleKey(msg)
	}
	return nil
}

// globalSearch opens the All tab with the search open over every problem.
func (m *Model) globalSearch() tea.Cmd {
	m.closeProblem()
	m.tab = tabAll
	return m.all.search()
}

func (m *Model) closeProblem() {
	if m.prob != nil {
		m.prob.closeImages()
		m.prob.closeEditor(false)
		m.prob.stopAsk() // an answer still coming is kept, marked stopped
	}
	m.prob = nil
	m.panel = nil
}

func (m *Model) switchTab(t tabID) tea.Cmd {
	m.tab = t
	if t == tabCompanies {
		return m.companies.enter()
	}
	if t == tabStarred && m.starsStale() {
		if cmd := m.loadStars(); cmd != nil {
			return tea.Batch(cmd, m.startSpin())
		}
	}
	return nil
}

func (m *Model) refresh() tea.Cmd {
	cmds := []tea.Cmd{m.setFlash("Refreshing from LeetCode…", false), m.startSpin()}
	switch m.tab {
	case tabCompanies:
		cmds = append(cmds, m.companies.refresh())
	default:
		cmds = append(cmds, m.loadProblems(true), m.loadProfile(true), m.loadStars())
		m.checkAfter = true
	}
	return tea.Batch(cmds...)
}

// bodyHeight is the space between the header and the footer.
func (m *Model) bodyHeight() int { return max(m.h-3, 1) }

func (m *Model) resize() {
	bw, bh := m.w, m.bodyHeight()
	for _, c := range m.curated {
		c.resize(bw, bh)
	}
	m.companies.resize(bw, bh)
	m.starred.resize(bw, bh)
	m.all.resize(bw, bh)
	if m.prob != nil {
		m.prob.resize(bw, bh)
	}
}

// ---- view ---------------------------------------------------------------------

// View draws the screen.
// The smallest window leet draws its screens in.
const (
	minWidth  = 60
	minHeight = 20
)

// tooSmall asks for a bigger window, centred, in whatever room there is.
func (m *Model) tooSmall() string {
	msg := m.st.Bold.Render("Make the window a little bigger") + "\n" +
		m.st.Muted.Render(fmt.Sprintf("leet needs %d×%d; this is %d×%d", minWidth, minHeight, m.w, m.h))
	if m.w < 30 {
		msg = m.st.Muted.Render(fmt.Sprintf("%d×%d: too small", m.w, m.h))
	}
	out := lipgloss.Place(max(m.w, 1), max(m.h, 1), lipgloss.Center, lipgloss.Center, msg)
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, max(m.w, 0), "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) View() string {
	if m.quiet && m.lastView != "" {
		return m.lastView
	}
	if m.w < minWidth || m.h < minHeight {
		return m.tooSmall()
	}
	header := m.headerView()
	m.hits = m.hits[:0]
	headH := strings.Count(header, "\n") + 1
	bodyR := rect{0, headH, m.w, headH + m.bodyHeight()}
	var bodyHits hits // the body's regions, relative to it
	var body string
	switch {
	case m.showHelp:
		body = m.helpView()
	case m.settingsShown():
		body = m.settingsPage(m.w, m.bodyHeight())
		bodyHits = m.settings.hits
	case m.prob != nil:
		body = m.prob.view()
		bodyHits = m.prob.hits
	default:
		switch m.tab {
		case tabHome:
			body = m.home.view(m)
			bodyHits = m.home.hits
		case tabReview:
			body = m.review.view(m)
			bodyHits = m.review.hits
		case tabNeet, tabBlind:
			c := m.curated[m.tab-tabNeet]
			body = c.view()
			bodyHits = c.hits
		case tabStarred:
			body = m.starred.view()
			bodyHits = m.starred.hits
		case tabCompanies:
			body = m.companies.view()
			bodyHits = m.companies.hits
		case tabAll:
			body = m.all.view()
			bodyHits = m.all.hits
		}
	}
	body = fit(body, m.w, m.bodyHeight())
	if m.picker != nil && !m.showHelp {
		reset := "\x1b[0m"
		if m.o.Renderer.ColorProfile() == termenv.Ascii {
			reset = ""
		}
		body = overlay(body, m.picker.view(), m.w, m.bodyHeight(), reset)
	}
	if m.advent.overlay && m.prob == nil && m.tab == tabHome && m.adventOn() && !m.showHelp && m.themes == nil {
		reset := "\x1b[0m"
		if m.o.Renderer.ColorProfile() == termenv.Ascii {
			reset = ""
		}
		body = overlay(body, m.treeCard(m.bodyHeight()), m.w, m.bodyHeight(), reset)
	}
	if m.panel != nil && m.prob != nil && m.playlist != nil && !m.showHelp && !m.settingsShown() {
		body = m.panelOverlay(body, m.w, m.bodyHeight())
	}
	if m.rater != nil && !m.showHelp {
		body = overlay(body, m.rater.view(m), m.w, m.bodyHeight(), m.reset())
	}
	if m.saver != nil && !m.showHelp {
		body = overlay(body, m.saver.view(m), m.w, m.bodyHeight(), m.reset())
	}
	if m.confirm != nil && !m.showHelp {
		body = overlay(body, m.confirm.view(m), m.w, m.bodyHeight(), m.reset())
	}
	if m.queue != nil && !m.showHelp {
		body = overlay(body, m.queueCard(m.bodyHeight()), m.w, m.bodyHeight(), m.reset())
	}
	if m.themes != nil && !m.showHelp {
		reset := "\x1b[0m"
		if m.o.Renderer.ColorProfile() == termenv.Ascii {
			reset = ""
		}
		body = overlay(body, m.themesView(m.bodyHeight()), m.w, m.bodyHeight(), reset)
	}
	if !m.covered() {
		m.headerHits()
		m.hits.place(bodyHits, 0, headH, bodyR)
	} else {
		m.hits.place(m.cardHits(), 0, headH, bodyR)
	}
	lines := strings.Split(header+"\n"+body+"\n"+m.footerView(), "\n")
	var imgSeq string
	if m.prob != nil && len(m.prob.imgs) > 0 && m.themes == nil && m.panel == nil && !m.settingsShown() {
		imgSeq = m.imageOverlay(lines)
	}
	m.lastFrame = append(m.lastFrame[:0], lines...)
	lines = m.drawSnow(lines)
	lines = m.paintBackground(lines)
	lines[len(lines)-1] += imgSeq
	m.lastView = strings.Join(lines, "\n")
	return m.lastView
}

// fit pads or cuts s to exactly w×h.
func fit(s string, w, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			lines[i] = ansi.Truncate(l, w, "")
		}
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) headerView() string {
	st := m.st
	left := st.Brand.Render("leet") + " "
	m.hdrHits = nil
	if m.prob != nil && m.playlistIndex(m.prob.slug) >= 0 {
		left += "\x00crumb" // after the right side is known
	} else if m.prob != nil {
		crumb := m.prob.crumb
		left += st.Muted.Render(" " + crumb)
	} else {
		left += "\x00tabs"
	}
	right := ""
	switch {
	case m.busy():
		right = m.spin.View() + " "
	}
	if m.profile != nil && m.profile.SignedIn {
		name := m.profile.Username
		if m.profile.Premium {
			name += " " + st.Accent.Render("◆")
		}
		right += st.Good.Render("●") + " " + st.Text.Render(name)
	} else if m.o.Backend.SignedIn() {
		right += st.Warn.Render("●") + " " + st.Muted.Render("signing in")
	} else {
		right += st.Faint.Render("○") + " " + st.Muted.Render("signed out")
	}
	if icon := m.treeIcon(); icon != "" {
		right += " " + icon
	}
	m.off.pillW = 0
	if pill := m.offlinePill(m.w/3 - 2); pill != "" {
		right = pill + "  " + right
		m.off.pillW = lipgloss.Width(pill)
		m.off.pillX = m.w - 1 - lipgloss.Width(right)
	}
	if before, ok := strings.CutSuffix(left, "\x00tabs"); ok {
		left = before + m.tabsView(m.w-lipgloss.Width(before)-lipgloss.Width(right)-2)
	}
	if before, ok := strings.CutSuffix(left, "\x00crumb"); ok {
		x0 := lipgloss.Width(before)
		crumb, hits := m.playlistCrumb(x0, max(m.w-x0-lipgloss.Width(right)-2, 8))
		left, m.hdrHits = before+crumb, hits
	}
	gap := m.w - lipgloss.Width(left) - lipgloss.Width(right) - 1
	if gap < 1 {
		// Narrow: drop the tab padding.
		left = ansi.Truncate(left, max(m.w-lipgloss.Width(right)-2, 10), "…")
		gap = max(m.w-lipgloss.Width(left)-lipgloss.Width(right)-1, 1)
	}
	line := left + strings.Repeat(" ", gap) + right
	return line + "\n" + st.Rule.Render(strings.Repeat("▔", m.w))
}

// tabsView is the tab row in at most w columns: padded, then tighter, then
// only the tabs around the current one, so it always shows.
func (m *Model) tabsView(w int) string {
	st := m.st
	render := func(i int, tight bool) string {
		style := st.Tab
		if tabID(i) == m.tab {
			style = st.TabActive
		}
		if tight {
			style = style.Padding(0)
		}
		name := tabNames[i]
		if n := m.dueCount(); tabID(i) == tabReview && n > 0 {
			// The gold due count sits outside the (underlined) tab style.
			return style.PaddingRight(0).Render(name) + " " + st.r.NewStyle().Background(st.T.Medium).Foreground(st.T.OnAccent).Bold(true).Render(" "+fmt.Sprint(n)+" ") + " "
		}
		return style.Render(name)
	}
	all := func(tight bool) []string {
		var out []string
		for i := range tabNames {
			out = append(out, render(i, tight))
		}
		return out
	}
	if s := strings.Join(all(false), ""); lipgloss.Width(s) <= w {
		return s
	}
	parts := all(true)
	if s := " " + strings.Join(parts, "  "); lipgloss.Width(s) <= w {
		return s
	}
	// Grow a window around the current tab while it fits.
	lo, hi := int(m.tab), int(m.tab)+1
	width := func(lo, hi int) int {
		n := 1 + lipgloss.Width(strings.Join(parts[lo:hi], " "))
		if lo > 0 {
			n += 2
		}
		if hi < len(parts) {
			n += 2
		}
		return n
	}
	for {
		grew := false
		if hi < len(parts) && width(lo, hi+1) <= w {
			hi++
			grew = true
		}
		if lo > 0 && width(lo-1, hi) <= w {
			lo--
			grew = true
		}
		if !grew {
			break
		}
	}
	s := " "
	if lo > 0 {
		s += st.Faint.Render("‹ ")
	}
	s += strings.Join(parts[lo:hi], " ")
	if hi < len(parts) {
		s += st.Faint.Render(" ›")
	}
	return s
}

func (m *Model) footerView() string {
	if m.flash != "" {
		style := m.st.Flash
		if m.flashErr {
			style = m.st.FlashErr
		}
		return " " + ansi.Truncate(style.Render(m.flash), m.w-1, "…")
	}
	m.help.Width = m.w - 1
	return ansi.Truncate(" "+m.help.ShortHelpView(m.contextKeys().short), m.w, "…")
}

func (m *Model) helpView() string {
	m.help.Width = 0 // laid out below, so nothing is cut
	k := m.contextKeys()
	title := m.st.Section.Render("Keys")
	body := m.helpColumns(k.full, m.w-8)
	note := m.st.Muted.Render("Press any key to close.")
	card := m.st.Card.Render(title + "\n\n" + body + "\n\n" + note)
	return lipgloss.Place(m.w, m.bodyHeight(), lipgloss.Center, lipgloss.Center, card)
}

// helpColumns lays the key groups out side by side, in as many bands as it
// takes to fit w.
func (m *Model) helpColumns(groups [][]key.Binding, w int) string {
	var bands []string
	for len(groups) > 0 {
		n := len(groups)
		for n > 1 && lipgloss.Width(m.help.FullHelpView(groups[:n])) > w {
			n--
		}
		bands = append(bands, m.help.FullHelpView(groups[:n]))
		groups = groups[n:]
	}
	return strings.Join(bands, "\n\n")
}

// ---- editor -----------------------------------------------------------------

type editorDoneMsg struct {
	path    string
	before  time.Time
	created bool
	err     error
}

func (m *Model) editorCmd(path string) (*exec.Cmd, error) {
	argv, env, err := m.editorSpec()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(m.ctx, argv[0], append(argv[1:], path)...)
	// If the session drops, hang up on the editor like a closed terminal would,
	// then kill it if it is still there a few seconds later.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGHUP) }
	cmd.WaitDelay = 3 * time.Second
	if m.o.Term != "" {
		env = append(env, "TERM="+m.o.Term)
	}
	cmd.Env = env
	return cmd, nil
}

func modTime(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// View0 is the last frame as it was before the snow went on.
func (m *Model) View0() []string { return append([]string(nil), m.lastFrame...) }

// reset ends an overlay line's styles (nothing to end in plain text).
func (m *Model) reset() string {
	if m.o.Renderer.ColorProfile() == termenv.Ascii {
		return ""
	}
	return "\x1b[0m"
}

// selectedProblem is the problem under the cursor of the current list.
func (m *Model) selectedProblem() (leetcode.Problem, bool) {
	var it list.Item
	switch m.tab {
	case tabNeet, tabBlind:
		it = m.curated[m.tab-tabNeet].plist.SelectedItem()
	case tabStarred:
		if m.starred.c != nil {
			it = m.starred.c.plist.SelectedItem()
		}
	case tabCompanies:
		it = m.companies.plist.SelectedItem()
	case tabAll:
		it = m.all.plist.SelectedItem()
	}
	if p, ok := it.(problemItem); ok {
		return p.p, true
	}
	return leetcode.Problem{}, false
}

// unratedNotice says once, while Review is empty, that solved problems can
// be rated into it.
func (m *Model) unratedNotice() tea.Cmd {
	if m.unratedSeen || m.loading || m.profile == nil || len(m.o.Backend.Review().Cards()) > 0 || m.tab != tabHome || m.prob != nil {
		return nil
	}
	n := len(m.unrated())
	if n == 0 {
		return nil
	}
	m.unratedSeen = true
	return m.setFlash(fmt.Sprintf("%d solved problems aren't in Review yet · d on Home rates them, 2 opens Review", n), false)
}
