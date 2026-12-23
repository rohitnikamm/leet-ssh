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
// the 24th with an Accepted submission, the star for Christmas Day. The day
// a bulb first lights, it lights up on screen (once; leet remembers); on
// Christmas Day the star bursts, a wave of light runs down the tree and the
// presents open. t opens the tree when Home has no room for it beside the
// activity, and t again (or r inside it) replays today's animation.

type treeAnim int

const (
	animNone treeAnim = iota
	animDaily
	animXmas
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
	xmasFrameDur  = 450 * time.Millisecond
	twinkleDur    = 500 * time.Millisecond
)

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

// adventToday is today's December day (26 after Christmas, 0 outside).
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
	if m.kittyArt() {
		// The pixel tree: today's bauble off then on, the star lighting on
		// Christmas Day; no flash, glow or twinkle.
		on, star := lit, lit[25]
		switch a.anim {
		case animXmas:
			on = map[int]bool{}
			for d := 1; d <= 24; d++ {
				on[d] = true
			}
			star = a.frame >= 1
		case animDaily:
			if a.frame == 0 {
				on = map[int]bool{}
				for d, v := range lit {
					on[d] = v && d != a.day
				}
			}
		}
		if ls, ok := m.treeArt(on, star, s); ok {
			return ls
		}
	}
	bg := m.treeBg()
	var t *treeScene
	switch {
	case a.anim == animXmas:
		t = treeChristmas(min(a.frame, xmasFrames-1), s, bg)
	case a.anim == animDaily:
		t = treeDaily(min(a.frame, dailyFrames-1), a.day, lit, s, bg)
	default:
		t = treeRest(lit, lit[25], s, bg)
		if m.anim && a.twinkle > 0 {
			t.twinkle(lit, a.twinkle)
		}
	}
	return t.lines(m.o.Renderer.ColorProfile())
}

// adventInfo is the text beside the tree.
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
	out := []string{"", st.Bold.Render(fmt.Sprintf("%d of 24 days lit", n)), ""}
	for _, l := range wrapWords("Solve one problem a day in December to light a bulb. Christmas Day lights the star.", w) {
		out = append(out, st.Muted.Render(l))
	}
	out = append(out, "")
	switch {
	case today < 25:
		left := 25 - today
		unit := "days"
		if left == 1 {
			unit = "day"
		}
		out = append(out, st.Accent.Render("✶ ")+st.Text.Render(fmt.Sprintf("%d %s until Christmas", left, unit)))
		if lit[today] {
			out = append(out, st.Good.Render("✓ Today's bulb is lit"))
		} else {
			out = append(out, st.Muted.Render("Today's bulb is still off"))
		}
	case lit[25]:
		out = append(out, st.r.NewStyle().Foreground(lipgloss.Color(gold.hex())).Bold(true).Render("★ Merry Christmas!"))
	default:
		out = append(out, st.Text.Render("Christmas Day: solve one to light the star"))
	}
	var strip strings.Builder
	for d := 1; d <= 24; d++ {
		if lit[d] {
			strip.WriteString(st.r.NewStyle().Foreground(lipgloss.Color(bulbColors[d%len(bulbColors)].hex())).Render("●"))
		} else {
			strip.WriteString(st.Faint.Render("·"))
		}
	}
	strip.WriteString(" ")
	if lit[25] {
		strip.WriteString(st.r.NewStyle().Foreground(lipgloss.Color(gold.hex())).Render("★"))
	} else {
		strip.WriteString(st.Faint.Render("☆"))
	}
	out = append(out, "", strip.String(), st.Muted.Render("1"+strings.Repeat(" ", 21)+"24 25"))
	if m.anim && (lit[25] || lit[min(today, 24)]) {
		out = append(out, "", st.Key.Render("r")+st.KeyDesc.Render(" play it again"))
	}
	return out
}

func wrapWords(s string, w int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && len(line)+1+len(word) > w {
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

// treeCard is the tree with its text in a titled box.
func (m *Model) treeCard(rows int) string {
	s := treeScale(rows)
	tree := m.treeLines(s)
	info := m.adventInfo(30)
	w := lipgloss.Width(strings.Join(tree, "\n")) + 3 + 30 + 4
	if s == 1 {
		w = 38 + 3 + 30 + 4
	} else {
		w = 28 + 3 + 30 + 4
	}
	return titledBox(m.st, "Advent tree · December "+strconv.Itoa(m.adventYear()), besideLines(tree, vcenter(info, len(tree)), 3), w, len(tree)+2)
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
	if lit[25] {
		s += st.r.NewStyle().Foreground(lipgloss.Color(gold.hex())).Render(" ★")
	}
	return s + st.Faint.Render(" · ") + st.Key.Render("t") + st.KeyDesc.Render(" tree")
}

// ---- animation --------------------------------------------------------------

func (m *Model) treeVisible() bool {
	return m.adventOn() && m.prob == nil && m.tab == tabHome && (m.advent.inline || m.advent.overlay)
}

// adventCheck starts today's animation the first time the tree is seen
// with today's bulb (or the star) lit, and keeps the twinkle going while
// the tree is on screen.
func (m *Model) adventCheck() tea.Cmd {
	a := &m.advent
	if !m.adventOn() {
		return nil
	}
	if key := [3]int{m.w, m.h, len(m.problems)}; m.prob == nil && m.tab == tabHome && m.w > 0 && key != a.layoutKey {
		a.layoutKey = key
		m.home.view(m) // is the tree beside the activity at this size?
	}
	today := m.o.Now().Format(time.DateOnly)
	day := m.adventToday()
	lit := m.adventLit()
	if a.anim == animNone && day >= 1 && day <= 25 && lit[day] && m.o.Backend.TreeShown() != today {
		if day == 25 && m.prob == nil && m.tab == tabHome && !a.inline {
			a.overlay = true // Christmas Day: show it, whatever the room
		}
		if m.treeVisible() {
			m.o.Backend.SetTreeShown(today)
			if m.anim {
				a.frame = 0
				a.day = day
				a.anim = animDaily
				if day == 25 {
					a.anim = animXmas
				}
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
	switch m.advent.anim {
	case animDaily:
		d = dailyFrameDur
	case animXmas:
		d = xmasFrameDur
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return adventTickMsg{} })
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
	case animXmas:
		if a.frame++; a.frame >= xmasFrames+1 { // hold the last frame once
			a.anim, a.frame = animNone, 0
		}
	default:
		a.twinkle++
	}
	a.ticking = true
	return m.adventTick()
}

// replayTree plays today's animation again (r on the tree, or t on Home
// with the tree beside the activity).
func (m *Model) replayTree() tea.Cmd {
	a := &m.advent
	if !m.anim {
		return nil
	}
	lit := m.adventLit()
	day := m.adventToday()
	switch {
	case lit[25]:
		a.anim = animXmas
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
		return "★ Merry Christmas! The star on your tree is lit"
	}
	return ""
}
