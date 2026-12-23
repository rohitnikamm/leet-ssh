package tui

import (
	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
)

func kb(help string, desc string, keys ...string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(help, desc))
}

var keys = struct {
	Tabs, NextTab, Move, Up, Down, Open, Back, Filter, Refresh, Help, Quit key.Binding
	Diff, Status, Tags, ClearTags, Search                                  key.Binding
	Edit, Run, Submit, Lang, Input, Link, Scroll, Close, Period            key.Binding
}{
	Tabs:      kb("1-5", "tabs", "1", "2", "3", "4", "5"),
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
	Diff:      kb("d", "difficulty", "d"),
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
	if m.prob != nil && m.prob.splitShown() {
		L := leaderKey + " "
		editorKeys := []key.Binding{kb(L+"tab", "statement", "tab"), kb(L+"r", "run", "r"), kb(L+"s", "submit", "s"),
			kb(L+"x", "close result", "x"), kb(L+"q", "hide editor", "q"), kb(L+"< >", "resize", "<"), kb(L+"?", "help", "?")}
		stmtKeys := []key.Binding{kb("tab/e", "editor", "tab"), kb("↑↓", "scroll", "up"), kb("r", "run", "r"), kb("s", "submit", "s"),
			kb("< >", "resize", "<"), kb("x", "close result", "x"), kb("J K", "scroll result", "J"), kb("q", "hide editor", "q")}
		full := [][]key.Binding{
			{kb("in the editor:", "", "")}, editorKeys[:4], editorKeys[4:],
			{kb("in the statement:", "", "")}, stmtKeys[:4], stmtKeys[4:],
			{kb(L+L, "a ctrl+\\ for vim", ""), keys.Lang, keys.Input, kb("E", "vim full screen", "E")},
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
				{kb(",", "theme", ","), keys.Help, keys.Back, kb("ctrl+c", "quit", "ctrl+c")},
			},
		}
		return pk
	}
	common := []key.Binding{keys.Tabs, keys.NextTab, keys.Refresh, kb(",", "theme", ","), kb("*", "snow", "*"), keys.Help, kb("ctrl+c", "quit", "ctrl+c")}
	switch m.tab {
	case tabHome:
		hk := helpKeys{
			short: []key.Binding{keys.Tabs, keys.Move, kb("enter", "open", "enter"), kb("/", "search", "/"), keys.Refresh, keys.Help, keys.Quit},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter", "open recent", "enter")}, {kb("/ ctrl+f", "search every problem", "/")}, common, {keys.Quit}},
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
	case tabNeet, tabBlind:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("enter/→", "open", "enter"), kb("←", "patterns", "left"), keys.Filter, keys.Tags, keys.Tabs, keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter/→", "open", "enter"), kb("←/esc", "patterns", "left")}, {keys.Filter, filterTags, keys.Tags, keys.ClearTags}, {keys.Search, kb("pgup/pgdn", "page", "pgup")}, common},
		}
	case tabCompanies:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("enter", "open", "enter"), keys.Period, keys.Filter, keys.Tags, kb("esc", "back", "esc"), keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter", "open", "enter"), kb("esc", "companies", "esc")}, {keys.Period, keys.Filter, filterTags}, {keys.Tags, keys.ClearTags, keys.Search}, common},
		}
	default:
		return helpKeys{
			short: []key.Binding{keys.Move, kb("enter", "open", "enter"), keys.Filter, keys.Diff, keys.Status, keys.Tags, keys.Help},
			full:  [][]key.Binding{{keys.Up, keys.Down, kb("enter", "open", "enter"), kb("pgup/pgdn", "page", "pgup")}, {keys.Filter, filterTags, keys.Search}, {keys.Diff, keys.Status, keys.Tags, keys.ClearTags}, common},
		}
	}
}
