package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// tagAliases are short names for LeetCode topic tags, for #searches and the
// tag picker: #dfs is Depth-First Search.
var tagAliases = map[string]string{
	"dfs": "depth first search",
	"bfs": "breadth first search",
	"dp":  "dynamic programming",
	"bst": "binary search tree",
	"ll":  "linked list",
	"uf":  "union find",
	"bit": "bit manipulation",
}

// normTag lowercases a tag and treats - and _ as spaces.
func normTag(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(strings.ToLower(s))), " ")
}

// tagTermMatches reports whether one search word (without its #) matches a tag:
// an alias names its tag exactly; anything else matches part of the name.
func tagTermMatches(term, tag string) bool {
	t := normTag(term)
	if t == "" {
		return true
	}
	if a, ok := tagAliases[t]; ok {
		return normTag(tag) == a
	}
	return strings.Contains(normTag(tag), t)
}

// hasAllTags reports whether p has every tag in sel.
func hasAllTags(p leetcode.Problem, sel []string) bool {
	for _, want := range sel {
		found := false
		for _, t := range p.Tags {
			if t == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

type tagCount struct {
	name string
	n    int
}

// countTags lists the tags in ps, most common first.
func countTags(ps []leetcode.Problem) []tagCount {
	n := map[string]int{}
	for _, p := range ps {
		for _, t := range p.Tags {
			n[t]++
		}
	}
	out := make([]tagCount, 0, len(n))
	for name, c := range n {
		out = append(out, tagCount{name, c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].n != out[j].n {
			return out[i].n > out[j].n
		}
		return out[i].name < out[j].name
	})
	return out
}

// tagChips draws the active tags in at most w cells: "t Array · Hash Table +2".
func tagChips(st Styles, tags []string, w int) string {
	if len(tags) == 0 {
		return st.Muted.Render("t ") + st.Chip.Render("Any tag")
	}
	out := st.Muted.Render("t ")
	for i, t := range tags {
		chip := st.ChipActive.Render(t)
		more := ""
		if rest := len(tags) - i - 1; rest > 0 {
			more = st.Muted.Render(fmt.Sprintf(" +%d", rest))
		}
		if lipgloss.Width(out)+1+lipgloss.Width(chip)+lipgloss.Width(more) > w && i > 0 {
			return out + st.Muted.Render(fmt.Sprintf(" +%d", len(tags)-i))
		}
		if i > 0 {
			out += " "
		}
		out += chip
	}
	return out
}

// tagPicker is the overlay the t key opens: every tag in a list, with counts.
type tagPicker struct {
	m      *Model
	scope  string // "All problems", "NeetCode 150", "Amazon"
	all    []tagCount
	sel    map[string]bool
	query  string
	cursor int // 0 is the "clear" row, then the visible tags
	off    int
	apply  func(sel []string) tea.Cmd
	hits   hits // the rows, in the card as last drawn
}

func newTagPicker(m *Model, scope string, ps []leetcode.Problem, current []string, apply func([]string) tea.Cmd) *tagPicker {
	t := &tagPicker{m: m, scope: scope, all: countTags(ps), sel: map[string]bool{}, apply: apply, cursor: 1}
	for _, s := range current {
		t.sel[s] = true
	}
	return t
}

// visible are the tags that match every word typed.
func (t *tagPicker) visible() []tagCount {
	words := strings.Fields(strings.TrimPrefix(strings.TrimSpace(t.query), "#"))
	if len(words) == 0 {
		return t.all
	}
	var out []tagCount
	for _, tc := range t.all {
		ok := true
		for _, w := range words {
			if !tagTermMatches(strings.TrimPrefix(w, "#"), tc.name) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, tc)
		}
	}
	return out
}

func (t *tagPicker) selected() []string {
	var out, rest []string
	seen := map[string]bool{}
	for _, tc := range t.all { // in the picker's order: most common first
		if t.sel[tc.name] {
			out = append(out, tc.name)
			seen[tc.name] = true
		}
	}
	for s := range t.sel { // remembered tags this list does not have
		if !seen[s] {
			rest = append(rest, s)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

func (t *tagPicker) rows() int { return max(t.m.bodyHeight()-12, 3) }

// handleKey returns done when the picker should close.
func (t *tagPicker) handleKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	vis := t.visible()
	last := len(vis) // the clear row is 0
	switch msg.String() {
	case "esc":
		return nil, true
	case "enter":
		if t.cursor == 0 {
			t.sel = map[string]bool{}
		}
		return t.apply(t.selected()), true
	case "up", "ctrl+p":
		t.cursor = max(t.cursor-1, 0)
	case "down", "ctrl+n":
		t.cursor = min(t.cursor+1, last)
	case "pgup":
		t.cursor = max(t.cursor-t.rows(), 0)
	case "pgdown":
		t.cursor = min(t.cursor+t.rows(), last)
	case " ", "space":
		if t.cursor == 0 {
			t.sel = map[string]bool{}
		} else if t.cursor-1 < len(vis) {
			n := vis[t.cursor-1].name
			t.sel[n] = !t.sel[n]
			if !t.sel[n] {
				delete(t.sel, n)
			}
		}
	case "backspace":
		if r := []rune(t.query); len(r) > 0 {
			t.query = string(r[:len(r)-1])
			t.cursor = 1
		}
	case "ctrl+u":
		t.query, t.cursor = "", 1
	default:
		if msg.Type == tea.KeyRunes {
			t.query += strings.ToLower(string(msg.Runes))
			t.cursor = 1
		}
	}
	if n := len(t.visible()); t.cursor > n {
		t.cursor = n
	}
	return nil, false
}

// click picks row i and does what space does there: the clear row
// clears, a tag turns on or off.
func (t *tagPicker) click(i int) tea.Cmd {
	t.cursor = i
	cmd, _ := t.handleKey(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	return cmd
}

func (t *tagPicker) view() string {
	st := t.m.st
	w := min(t.m.w-8, 60)
	inner := w - 6 // card border + padding
	vis := t.visible()
	n := len(t.sel)

	head := st.Section.Render("Tags") + st.Muted.Render(" · "+t.scope)
	count := st.Muted.Render(fmt.Sprintf("%d selected", n))
	head += spaces(inner-lipgloss.Width(head)-lipgloss.Width(count)) + count
	sub := st.Muted.Render(ansi.Truncate("Problems must have every tag you pick.", inner, "…"))
	query := st.Accent.Render("/ ") + st.Text.Render(t.query) + st.Accent.Render("▏")
	if t.query == "" {
		query += st.Faint.Render("type to narrow (dfs, dp, hash …)")
	}

	rows := t.rows()
	// keep the cursor on screen; the clear row scrolls with the rest
	if t.cursor < t.off {
		t.off = t.cursor
	}
	if t.cursor >= t.off+rows {
		t.off = t.cursor - rows + 1
	}
	var lines []string
	t.hits = nil
	// Inside the card's border and padding, under the heading, the note, a
	// blank line and the search.
	y0 := 2 + linesAt(head, inner) + linesAt(sub, inner) + 1 + linesAt(query, inner)
	for i := t.off; i <= len(vis) && i < t.off+rows; i++ {
		t.hits.click(3, y0+i-t.off, inner, 1, func() tea.Cmd { return t.click(i) })
		cur := i == t.cursor
		bar := "  "
		if cur {
			bar = st.Accent.Render("▌ ")
		}
		if i == 0 {
			label := "Clear all tags"
			style := st.Muted
			if n == 0 {
				style = st.Faint
			}
			if cur {
				style = st.Bold
			}
			lines = append(lines, bar+style.Render("✕ "+label))
			continue
		}
		tc := vis[i-1]
		box := st.Faint.Render("[ ]")
		if t.sel[tc.name] {
			box = st.Accent.Render("[x]")
		}
		num := fmt.Sprint(tc.n)
		nameW := inner - 2 - 4 - 1 - len(num)
		name := ansi.Truncate(tc.name, nameW, "…")
		nameS := st.Text.Render(name)
		if cur {
			nameS = st.Bold.Render(name)
		}
		lines = append(lines, bar+box+" "+nameS+spaces(nameW-lipgloss.Width(name)+1)+st.Faint.Render(num))
	}
	if len(vis) == 0 {
		lines = append(lines, st.Muted.Render("  No tag matches "+fmt.Sprintf("%q", t.query)))
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	foot := st.Muted.Render("space pick · enter apply · esc cancel")
	body := head + "\n" + sub + "\n\n" + query + "\n" + strings.Join(lines, "\n") + "\n\n" + foot
	card := st.Card.Padding(1, 2).Width(w - 2).Render(body)
	t.hits = onCard(t.hits, card, t.m.w, t.m.bodyHeight())
	return card
}
