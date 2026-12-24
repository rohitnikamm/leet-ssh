package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
)

func kb(help string, desc string, keys ...string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(help, desc))
}

// tabsKey is "1-N tabs", N the number of tabs there are.
func tabsKey() key.Binding {
	var ks []string
	for i := range tabNames {
		ks = append(ks, fmt.Sprint(i+1))
	}
	return kb(fmt.Sprintf("1-%d", len(tabNames)), "tabs", ks...)
}

var keys = struct {
	Tabs, NextTab, Move, Up, Down, Open, Back, Filter, Refresh, Help, Quit key.Binding
	Diff, Status, Tags, ClearTags, Search                                  key.Binding
	Edit, Run, Submit, Lang, Input, Link, Scroll, Close, Period            key.Binding
}{
	Tabs:      tabsKey(),
	NextTab:   kb("tab", "next tab", "tab"),
	Move:      kb("↑↓", "move", "up", "down", "k", "j"),
	Up:        kb("↑/k", "up", "up", "k"),
	Down:      kb("↓/j", "down", "down", "j"),
	Open:      kb("enter", "open", "enter", "right"),
	Back:      kb("q", "back", "q", "esc", "left"),
	Filter:    kb("/", "search", "/"),
	Refresh:   kb("R", "refresh", "R"),
	Help:      kb("?", "help", "?"),
	Quit:      kb("q", "quit", "q", "ctrl+c"),
	Diff:      kb("D", "difficulty", "D"),
	Status:    kb("f", "status", "f"),
	Tags:      kb("t", "tags", "t"),
	ClearTags: kb("T", "clear tags", "T"),
	Search:    kb("ctrl+f", "search all", "ctrl+f"),
	Edit:      kb("e", "edit", "e"),
	Run:       kb("r", "run", "r"),
	Submit:    kb("s", "submit", "s"),
	Lang:      kb("l", "lang", "l"),
	Input:     kb("i", "input", "i"),
	Link:      kb("o", "link", "o"),
	Scroll:    kb("↑↓ pgup pgdn", "scroll", "up", "down"),
	Close:     kb("enter/esc", "close", "enter", "esc"),
	Period:    kb("[ ]", "period", "[", "]"),
}

// filterTags explains #words in a search (help screen only).
var filterTags = kb("/ #dfs", "search tags (#dp #bfs #ll …)", "/")

// helpKeys is a key.Map for the bubbles help view.
type helpKeys struct {
	short []key.Binding
	full  [][]key.Binding
}

func (h helpKeys) ShortHelp() []key.Binding  { return h.short }
func (h helpKeys) FullHelp() [][]key.Binding { return h.full }

func newHelp(st Styles) help.Model {
	h := help.New()
	h.ShortSeparator = " · "
	h.Styles = help.Styles{
		Ellipsis:       st.Faint,
		ShortKey:       st.Key,
		ShortDesc:      st.KeyDesc,
		ShortSeparator: st.Faint,
		FullKey:        st.Key,
		FullDesc:       st.KeyDesc,
		FullSeparator:  st.Faint,
	}
	return h
}

func (m *Model) contextKeys() helpKeys {
	if m.settingsShown() && m.themes == nil {
		sk := []key.Binding{kb("↑↓", "move", "up"), kb("← →", "change", "left"), kb("enter", "themes", "enter"), kb("s", "sign in", "s"), kb("esc", "back", "esc")}
		return helpKeys{short: sk, full: [][]key.Binding{sk[:3], append(sk[3:], kb("tab", "next tab", "tab"))}}
	}
	if m.prob != nil && m.prob.viz != nil {
		vk := []key.Binding{kb("space", "play/pause", " "), kb("← →", "step", "left"), kb("home end", "first/last", "home"),
			kb("+ -", "speed", "+"), kb("r", "run again", "r"), kb("esc", "back", "esc")}
		if len(m.prob.viz.cases) > 1 {
			vk = append(vk[:4:4], append([]key.Binding{kb("1-9", "test case", "1")}, vk[4:]...)...)
		}
		return helpKeys{short: vk, full: [][]key.Binding{vk[:4], vk[4:]}}
	}
	if p := m.prob; p != nil && p.askFocused() {
		var sk []key.Binding
		switch a := &p.ask; {
		case a.streaming:
			sk = []key.Binding{kb("ctrl+c", "stop", "ctrl+c"), kb("↑↓", "scroll", "up"), kb("esc", "close", "esc")}
		case len(a.turns) == 0 && len(a.input) == 0:
			sk = []key.Binding{kb("↑↓", "pick", "up"), kb("enter", "ask", "enter"), kb("1-4", "ask one", "1"), kb("tab", "what I can see", "tab"), kb("p", "other tutor", "p"), kb("esc", "close", "esc")}
		default:
			sk = []key.Binding{kb("enter", "send", "enter"), kb("↑↓", "scroll", "up"), kb("tab", "what I can see", "tab"), kb("p", "other tutor (empty box)", "p"), kb("ctrl+l", "clear", "ctrl+l"), kb("esc", "close", "esc")}
		}
		return helpKeys{short: sk, full: [][]key.Binding{sk}}
	}
	if p := m.prob; p != nil && p.side.tab != tabDesc && p.modal == modalNone && (!p.splitShown() || p.split.focus == focusStatement) {
		tabs := kb("ctrl+← →", "tabs", "ctrl+right")
		var sk []key.Binding
		switch {
		case p.side.tab == tabHints:
			sk = []key.Binding{kb("space", "next hint", " "), kb("↑↓", "scroll", "up"), tabs, kb("esc", "description", "esc")}
		case p.side.cs.searching:
			sk = []key.Binding{kb("enter", "search", "enter"), kb("ctrl+u", "clear", "ctrl+u"), kb("esc", "cancel", "esc")}
		case p.side.tab == tabSols && p.side.post != nil, p.side.tab == tabDisc && p.side.thread != nil:
			sk = []key.Binding{kb("↑↓", "scroll", "up"), tabs, kb("esc", "back", "esc")}
		case p.side.tab == tabDisc:
			sk = []key.Binding{kb("↑↓", "move", "up"), kb("enter", "replies", "enter"), kb("O", "top / newest", "O"), tabs, kb("esc", "description", "esc")}
		case p.side.reading:
			sk = []key.Binding{kb("← →", "approaches", "left"), kb("↑↓", "scroll", "up"), kb("y", "copy into my file", "y"), kb("w", "watch the video", "w"), kb("esc", "back", "esc")}
		default:
			sk = []key.Binding{kb("↑↓", "move", "up"), kb("enter", "open", "enter"), kb("w", "watch the video", "w"), kb("y", "copy into my file", "y"),
				kb("/", "search", "/"), kb("O", "votes / newest", "O"), kb("t", "this language / all", "t"), tabs, kb("esc", "description", "esc")}
		}
		if p.side.tab == tabSols && p.m.o.Backend.HasMPV() && p.side.post == nil && !p.side.cs.searching {
			sk = append(sk, kb("W", "video in mpv", "W"))
		}
		return helpKeys{short: sk, full: [][]key.Binding{sk, {kb("H", "hints", "H"), kb("S", "solutions", "S"), kb("D", "discussion", "D"), kb("R", "look for newer", "R"), keys.Help}}}
	}
	if m.prob != nil && m.prob.splitShown() {
		L := leaderKey + " "
		editorKeys := []key.Binding{kb(L+"tab", "statement", "tab"), kb(L+"r", "run", "r"), kb(L+"s", "submit", "s"), kb(L+"v", "visualize", "v"), kb(L+"a", "ask", "a"),
			kb(L+"x", "close result", "x"), kb(L+"q", "hide editor", "q"), kb(L+"< >", "resize", "<"), kb(L+"?", "help", "?")}
		stmtKeys := []key.Binding{kb("tab/e", "editor", "tab"), kb("↑↓", "scroll", "up"), kb("r", "run", "r"), kb("s", "submit", "s"), kb("v", "visualize", "v"),
			kb("< >", "resize", "<"), kb("x", "close result", "x"), kb("J K", "scroll result", "J"), kb("q", "hide editor", "q")}
		full := [][]key.Binding{
			{kb("in the editor:", "", "")}, editorKeys[:4], editorKeys[4:],
			{kb("in the statement:", "", "")}, stmtKeys[:4], stmtKeys[4:],
			{kb(L+L, "a ctrl+\\ for vim", ""), keys.Lang, keys.Input, kb("E", "vim full screen", "E")},
			{kb("H S D", "hints / solutions / discussion", "H"), kb("ctrl+← →", "statement tabs", "ctrl+right")},
		}
		if m.prob.split.ed != nil {
			full[len(full)-2] = []key.Binding{keys.Lang, keys.Input, kb("E", "editor full screen", "E")}
			full = append(full,
				[]key.Binding{kb("leet's editor:", "", "")},
				[]key.Binding{kb("ctrl+s", "save", ""), kb("ctrl+z", "undo", ""), kb("ctrl+y", "redo", ""), kb("ctrl+f", "find", ""), kb("ctrl+g", "go to line", ""), kb("ctrl+/", "comment", "")},
				[]key.Binding{kb("shift+move", "select", ""), kb("ctrl+a", "all", ""), kb("ctrl+c x v", "copy / cut / paste", ""), kb("tab ⇧tab", "indent", ""), kb("alt+← →", "word", ""), kb("esc", "clear", "")},
				[]key.Binding{kb("ctrl+d", "duplicate line", ""), kb("ctrl+k", "delete line", ""), kb("ctrl+home end", "top / bottom", ""), kb("mouse", "click · drag · double-click word", "")},
			)
		}
		if m.prob.split.focus == focusEditor {
			return helpKeys{short: editorKeys, full: full}
		}
		return helpKeys{short: stmtKeys, full: full}
	}
	if m.prob != nil {
		link := keys.Link
		if len(m.prob.refs) > 0 {
			link = kb("o", "images", "o")
		}
		pk := helpKeys{
			short: []key.Binding{keys.Edit, keys.Run, keys.Submit, keys.Lang, keys.Input, link, keys.Help, keys.Back},
			full: [][]key.Binding{
				{keys.Edit, keys.Run, keys.Submit, keys.Input},
				{keys.Lang, link, keys.Refresh, keys.Scroll, keys.Search},
				{kb("d", "rate for Review", "d"), kb("+", "save to a list", "+"), kb("A", "your attempts", "A"), kb("v", "visualize your code", "v"), kb("a", "ask the tutor", "a")},
				{kb("H", "hints", "H"), kb("S", "solutions", "S"), kb("D", "discussion", "D"), kb("ctrl+← →", "tabs", "ctrl+right")},
				{kb("[ ]", "prev/next in the list", "["), kb("L", "the list", "L"), kb("~", "random unsolved", "~")},
				{kb(",", "settings", ","), keys.Help, keys.Back, kb("ctrl+c", "quit", "ctrl+c")},
			},
		}
		return pk
	}
	common := []key.Binding{keys.Tabs, keys.NextTab, keys.Refresh, kb(",", "settings", ","), kb("*", "snow", "*"), kb("P", "snowplow", "P"), kb("Q", "queued submits", "Q"), keys.Help, kb("ctrl+c", "quit", "ctrl+c")}
	switch m.tab {
	case tabHome:
		hk := helpKeys{
			short: []key.Binding{keys.Tabs, keys.Move, kb("enter", "open", "enter"), kb("/", "search", "/"), keys.Refresh, keys.Help, keys.Quit},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter", "open recent", "enter")}, {kb("/ ctrl+f", "search every problem", "/"), kb("d", "rate solved problems", "d")}, common, {keys.Quit}},
		}
		if m.adventOn() {
			t := kb("t", "advent tree", "t")
			if m.advent.overlay {
				return helpKeys{short: []key.Binding{kb("r", "play again", "r"), kb("esc", "close", "esc")}, full: [][]key.Binding{{kb("r", "play again", "r"), kb("esc t", "close", "esc")}}}
			}
			hk.short = append(hk.short[:4:4], append([]key.Binding{t}, hk.short[4:]...)...)
			hk.full[1] = append(hk.full[1], t)
		}
		return hk
	case tabReview:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("←→", "patterns/problems", "left"), kb("enter", "practise", "enter"), kb("p", "session", "p"), keys.Tags, keys.Tabs, keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("← →", "patterns / problems", "left"), kb("enter", "practise again", "enter")}, {kb("p", "review session", "p"), keys.Tags, keys.ClearTags}, common},
		}
	case tabStarred:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("enter/→", "open", "enter"), kb("←", "lists", "left"), kb("+", "star / unstar", "+"), kb("n", "new list", "n"), kb("R", "sync with LeetCode", "R"), keys.Tabs, keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter/→", "open", "enter"), kb("←/esc", "lists", "left")}, {keys.Filter, filterTags, keys.Tags, keys.ClearTags}, {keys.Search, kb("R", "sync with LeetCode", "R"), kb("d", "rate for Review", "d"), kb("+", "save to a list", "+")}, common},
		}
	case tabNeet, tabBlind:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("enter/→", "open", "enter"), kb("←", "patterns", "left"), keys.Filter, keys.Tags, keys.Tabs, keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter/→", "open", "enter"), kb("←/esc", "patterns", "left")}, {keys.Filter, filterTags, keys.Tags, keys.ClearTags}, {keys.Search, kb("pgup/pgdn", "page", "pgup"), kb("d", "rate for Review", "d"), kb("+", "save to a list", "+")}, common},
		}
	case tabCompanies:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("enter", "open", "enter"), keys.Period, keys.Filter, keys.Tags, kb("esc", "back", "esc"), keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter", "open", "enter"), kb("esc", "companies", "esc")}, {keys.Period, keys.Filter, filterTags}, {keys.Tags, keys.ClearTags, keys.Search, kb("d", "rate for Review", "d"), kb("+", "save to a list", "+")}, common},
		}
	default:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("enter", "open", "enter"), keys.Filter, keys.Diff, keys.Status, keys.Tags, keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter", "open", "enter"), kb("pgup/pgdn", "page", "pgup")}, {keys.Filter, filterTags, keys.Search}, {keys.Diff, keys.Status, keys.Tags, keys.ClearTags, kb("d", "rate for Review", "d"), kb("+", "save to a list", "+")}, common},
		}
	}
}
