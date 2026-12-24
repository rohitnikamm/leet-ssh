package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The advent tree on Home in December: a bulb for each day from the 1st to
// the 24th with an Accepted submission. The day a bulb first lights, it
// lights up on screen (once; leet remembers). On Christmas Day the
// presents under the tree open: the first time the tree is seen on or
// after the 25th they wiggle, pop their lids one by one and show their
// gifts while every bulb and the star come on, and they stay open while
// the tree is up (to January 6). t opens the tree when Home has no room
// for it beside the activity, and t again (or r inside it) replays the
// animation.

type treeAnim int

const (
	animNone treeAnim = iota
	animDaily
	animPresents
)

type adventState struct {
	anim    treeAnim
	frame   int
	day     int  // the bulb lighting up (daily)
	twinkle int  // shimmer frame
	overlay bool // t: the tree as a card over Home
	inline  bool // the last Home frame had the tree beside the activity
	ticking bool
	// layoutKey is the size the inline decision was last made for.
	layoutKey [3]int
	// litToday: today's bulb was lit when the problem was opened (so an
	// Accepted that lights it can say so).
	litToday bool
}

type adventTickMsg struct{}

const (
	dailyFrameDur = 150 * time.Millisecond
	twinkleDur    = 500 * time.Millisecond
)

// The presents in half blocks: shut, lids hop, lids pop, open.
var hbBeatMs = [presentsHBBeats]int{400, 300, 400, 0}

const presentsHBBeats = 4

// adventOn: config advent = "auto" (not "off"), December 1 to January 6,
// signed in with progress.
func (m *Model) adventOn() bool {
	if m.adventSetting == "off" || m.progress() == nil {
		return false
	}
	now := m.o.Now()
	return now.Month() == time.December || (now.Month() == time.January && now.Day() <= 6)
}

// adventYear is the year of the December the tree is for.
func (m *Model) adventYear() int {
	now := m.o.Now()
	if now.Month() == time.January {
		return now.Year() - 1
	}
	return now.Year()
}

// adventToday is today's December day (32 in January, 0 outside).
func (m *Model) adventToday() int {
	now := m.o.Now()
	if now.Month() != time.December {
		if now.Month() == time.January {
			return 32
		}
		return 0
	}
	return now.Day()
}

// christmas: the tree is up and it is December 25 or later, the days the
// presents are open.
func (m *Model) christmas() bool { return m.adventOn() && m.adventToday() >= 25 }

// presentsOpen: the presents rest open (they have opened this year, or
// there is no animation to open them with).
func (m *Model) presentsOpen() bool {
	return m.christmas() && (m.o.Backend.PresentsOpened() == m.adventYear() || !m.anim)
}

// presentsBeats is how many beats the opening has here.
func (m *Model) presentsBeats() int {
	if m.kittyArt() {
		return len(xmasBeats)
	}
	return presentsHBBeats
}

// adventLit is the December days (1 to 25) with an Accepted submission:
// the days leet saw one (its own submits, sync, the profile's recent list)
// and, for days before leet began keeping them, LeetCode's calendar.
func (m *Model) adventLit() map[int]bool {
	lit := map[int]bool{}
	year := m.adventYear()
	add := func(t time.Time) {
		if t.Year() == year && t.Month() == time.December && t.Day() <= 25 {
			lit[t.Day()] = true
		}
	}
	days, since := m.o.Backend.AcceptedDays()
	for d := range days {
		if t, err := time.ParseInLocation(time.DateOnly, d, time.Local); err == nil {
			add(t)
		}
	}
	if p := m.progress(); p != nil {
		for _, r := range p.Recent {
			add(r.At.Local())
		}
		for ts, n := range p.Calendar {
			day := time.Unix(ts, 0).UTC()
			d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
			if n > 0 && (since == "" || d.Format(time.DateOnly) < since) {
				add(d)
			}
		}
	}
	return lit
}

func (m *Model) treeBg() pix {
	base := m.st.T.Base
	if m.st.T.Name == "leet" && !m.o.Renderer.HasDarkBackground() {
		base = "#FAF7F2"
	}
	c := rgb(base)
	return c3(c[0], c[1], c[2])
}

// treeScale is the bigger tree when rows allow it.
func treeScale(rows int) float64 {
	if rows >= 26+2 {
		return 1
	}
	return 0.74
}

// treeLines is the tree as it should look now.
func (m *Model) treeLines(s float64) []string {
	a := &m.advent
	lit := m.adventLit()
	open := a.anim == animNone && m.presentsOpen()
	if m.kittyArt() {
		switch {
		case a.anim == animPresents:
			if ls, ok := m.presentsArt(a.frame, lit, s); ok {
				return ls
			}
		case open:
			if ls, ok := m.presentsArt(len(xmasBeats)-1, lit, s); ok {
				return ls
			}
		}
		// The pixel tree: today's bauble off then on; no flash, glow or
		// twinkle.
		on := lit
		if a.anim == animDaily && a.frame == 0 {
			on = map[int]bool{}
			for d, v := range lit {
				on[d] = v && d != a.day
			}
		}
		if ls, ok := m.treeArt(on, lit[25], s); ok {
			return ls
		}
	}
	bg := m.treeBg()
	var t *treeScene
	switch {
	case a.anim == animPresents:
		t = treePresentsHB(min(a.frame, presentsHBBeats-1), lit, lit[25], s, bg)
	case open:
		t = treePresentsHB(presentsHBBeats-1, lit, true, s, bg)
		if m.anim && a.twinkle > 0 {
			t.twinkle(allDays(), a.twinkle)
		}
	case a.anim == animDaily:
		t = treeDaily(min(a.frame, dailyFrames-1), a.day, lit, s, bg)
	default:
		t = treeRest(lit, false, s, bg)
		if m.anim && a.twinkle > 0 {
			t.twinkle(lit, a.twinkle)
		}
	}
	return t.lines(m.o.Renderer.ColorProfile())
}

// allDays is every bulb, 1 to 24.
func allDays() map[int]bool {
	all := map[int]bool{}
	for d := 1; d <= 24; d++ {
		all[d] = true
	}
	return all
}

// adventInfo is the text beside the tree, wrapped to w columns.
func (m *Model) adventInfo(w int) []string {
	st := m.st
	lit := m.adventLit()
	n := 0
	for d := 1; d <= 24; d++ {
		if lit[d] {
			n++
		}
	}
	today := m.adventToday()
	wrap := func(s string, style lipgloss.Style) []string {
		var out []string
		for _, l := range wrapWords(s, w) {
			out = append(out, style.Render(l))
		}
		return out
	}
	goldBold := st.r.NewStyle().Foreground(lipgloss.Color(gold.hex())).Bold(true)
	out := []string{""}
	out = append(out, wrap(fmt.Sprintf("%d of 24 days lit", n), st.Bold)...)
	out = append(out, "")
	out = append(out, wrap("Solve one problem a day in December to light a bulb. Christmas Day lights the star.", st.Muted)...)
	out = append(out, "")
	if today < 25 {
		left := 25 - today
		unit := "days"
		if left == 1 {
			unit = "day"
		}
		for i, l := range wrapWords(fmt.Sprintf("✶ %d %s until Christmas", left, unit), w) {
			if i == 0 {
				l = st.Accent.Render("✶") + st.Text.Render(strings.TrimPrefix(l, "✶"))
			} else {
				l = st.Text.Render(l)
			}
			out = append(out, l)
		}
		if lit[today] {
			out = append(out, wrap("✓ Today's bulb is lit", st.Good)...)
		} else {
			out = append(out, wrap("Today's bulb is still off", st.Muted)...)
		}
	} else {
		out = append(out, wrap("★ Merry Christmas! Your presents are open", goldBold)...)
	}
	if w >= 27 { // the strip of days needs its width
		star := m.christmas()
		var strip strings.Builder
		for d := 1; d <= 24; d++ {
			if lit[d] {
				strip.WriteString(st.r.NewStyle().Foreground(lipgloss.Color(bulbColors[d%len(bulbColors)].hex())).Render("●"))
			} else {
				strip.WriteString(st.Faint.Render("·"))
			}
		}
		strip.WriteString(" ")
		if star {
			strip.WriteString(st.r.NewStyle().Foreground(lipgloss.Color(gold.hex())).Render("★"))
		} else {
			strip.WriteString(st.Faint.Render("☆"))
		}
		out = append(out, "", strip.String(), st.Muted.Render("1"+strings.Repeat(" ", 21)+"24 25"))
	}
	if m.anim && (m.christmas() || lit[min(today, 24)]) {
		out = append(out, "", st.Key.Render("r")+st.KeyDesc.Render(" play it again"))
	}
	return out
}

func wrapWords(s string, w int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && lipgloss.Width(line)+1+lipgloss.Width(word) > w {
			out = append(out, line)
			line = word
			continue
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// treeCard is the tree with its text in a titled box: the text beside the
// tree, or under it when the window is too narrow for both.
func (m *Model) treeCard(rows int) string {
	s := treeScale(rows)
	tw := 38
	if s == 1 && m.w > 0 && m.w < 38+4 {
		s = 0.74
	}
	if s != 1 {
		tw = 28
	}
	tree := m.treeLines(s)
	title := "Advent tree · December " + strconv.Itoa(m.adventYear())
	iw := 30
	if m.w > 0 {
		iw = min(30, m.w-tw-3-4)
	}
	if iw >= 14 {
		info := m.adventInfo(iw)
		lines := besideLines(tree, vcenter(info, len(tree)), 3)
		return titledBox(m.st, title, lines, tw+3+iw+4, min(len(lines), max(rows-2, len(tree)))+2)
	}
	// Narrow: the text under the tree.
	iw = max(min(30, m.w-4), 10)
	lines := append(append(append([]string(nil), tree...), ""), m.adventInfo(iw)[1:]...)
	return titledBox(m.st, title, lines, max(tw, iw)+4, min(len(lines), max(rows-2, len(tree)))+2)
}

// treeCardSize is the card's width and height at scale s.
func treeCardSize(s float64) (int, int) {
	if s == 1 {
		return 38 + 3 + 30 + 4, 26 + 2
	}
	return 28 + 3 + 30 + 4, 19 + 2
}

// adventLine is the short note on Home when the tree is not shown.
func (m *Model) adventLine() string {
	lit := m.adventLit()
	n := 0
	for d := 1; d <= 24; d++ {
		if lit[d] {
			n++
		}
	}
	st := m.st
	s := st.r.NewStyle().Foreground(lipgloss.Color(c3(96, 158, 86).hex())).Render("▲ ") + st.Text.Render(fmt.Sprintf("Advent %d/24", n))
	if m.christmas() {
		s += st.r.NewStyle().Foreground(lipgloss.Color(gold.hex())).Render(" ★")
	}
	return s + st.Faint.Render(" · ") + st.Key.Render("t") + st.KeyDesc.Render(" tree")
}

// ---- animation --------------------------------------------------------------

func (m *Model) treeVisible() bool {
	return m.adventOn() && m.prob == nil && m.tab == tabHome && (m.advent.inline || m.advent.overlay)
}

// adventCheck starts the day's animation the first time the tree is seen
// with today's bulb lit, opens the presents the first time it is seen on
// or after Christmas Day, and keeps the twinkle going while the tree is on
// screen.
func (m *Model) adventCheck() tea.Cmd {
	a := &m.advent
	if !m.adventOn() {
		return nil
	}
	if key := [3]int{m.w, m.h, len(m.problems)}; m.prob == nil && m.tab == tabHome && m.w > 0 && key != a.layoutKey {
		a.layoutKey = key
		m.home.view(m) // is the tree beside the activity at this size?
	}
	day := m.adventToday()
	switch {
	case a.anim != animNone:
	case m.christmas() && m.o.Backend.PresentsOpened() != m.adventYear():
		if m.prob == nil && m.tab == tabHome && !a.inline {
			a.overlay = true // the presents open on screen, whatever the room
		}
		if m.treeVisible() {
			m.o.Backend.SetPresentsOpened(m.adventYear())
			if m.anim {
				a.anim, a.frame = animPresents, 0
			}
		}
	case day >= 1 && day <= 24 && m.adventLit()[day] && m.o.Backend.TreeShown() != m.o.Now().Format(time.DateOnly):
		if m.treeVisible() {
			m.o.Backend.SetTreeShown(m.o.Now().Format(time.DateOnly))
			if m.anim {
				a.anim, a.frame, a.day = animDaily, 0, day
			}
		}
	}
	if !m.anim || a.ticking || !m.treeVisible() {
		return nil
	}
	a.ticking = true
	return m.adventTick()
}

func (m *Model) adventTick() tea.Cmd {
	d := twinkleDur
	switch a := &m.advent; a.anim {
	case animDaily:
		d = dailyFrameDur
	case animPresents:
		d = time.Duration(m.presentsBeatMs(a.frame)) * time.Millisecond
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return adventTickMsg{} })
}

// presentsBeatMs is how long beat n of the opening stays.
func (m *Model) presentsBeatMs(n int) int {
	if m.kittyArt() {
		return xmasBeats[max(0, min(n, len(xmasBeats)-1))].ms
	}
	return hbBeatMs[max(0, min(n, presentsHBBeats-1))]
}

func (m *Model) adventTickUpdate() tea.Cmd {
	a := &m.advent
	a.ticking = false
	if !m.treeVisible() || !m.anim {
		a.anim, a.frame = animNone, 0
		return nil
	}
	switch a.anim {
	case animDaily:
		if a.frame++; a.frame >= dailyFrames {
			a.anim, a.frame = animNone, 0
		}
	case animPresents:
		// The last beat is the open tree, which then stays.
		if a.frame++; a.frame >= m.presentsBeats()-1 {
			a.anim, a.frame = animNone, 0
		}
	default:
		a.twinkle++
	}
	a.ticking = true
	return m.adventTick()
}

// replayTree plays the animation again (r on the tree, or t on Home with
// the tree beside the activity): the presents from Christmas Day, else
// today's bulb.
func (m *Model) replayTree() tea.Cmd {
	a := &m.advent
	if !m.anim {
		return nil
	}
	lit := m.adventLit()
	day := m.adventToday()
	switch {
	case m.christmas():
		a.anim = animPresents
	case day >= 1 && day <= 24 && lit[day]:
		a.anim, a.day = animDaily, day
	default:
		// Today's is off: light the last lit bulb again.
		for d := min(day, 24); d >= 1; d-- {
			if lit[d] {
				a.anim, a.day = animDaily, d
				break
			}
		}
	}
	if a.anim == animNone {
		return nil
	}
	a.frame = 0
	if a.ticking {
		return nil
	}
	a.ticking = true
	return m.adventTick()
}

// treeKey handles keys while the tree card is open.
func (m *Model) treeKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "t", "enter":
		m.advent.overlay = false
		m.advent.anim = animNone
		return nil
	case "r", " ":
		return m.replayTree()
	}
	return nil
}

// adventAccepted is the note for an Accepted verdict that lit a bulb.
func (m *Model) adventAccepted() string {
	if !m.adventOn() || m.advent.litToday {
		return ""
	}
	m.advent.litToday = true
	switch day := m.adventToday(); {
	case day >= 1 && day <= 24:
		return fmt.Sprintf("✶ Day %d's bulb is lit on your tree", day)
	case day == 25:
		return "★ Merry Christmas! You solved one on Christmas Day"
	}
	return ""
}
