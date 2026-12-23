package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// Synthetic community posts and comments (made up, in LeetCode's shapes).
func communityFixture(f *fakeBackend) {
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 9, 0, 0, 0, time.UTC) }
	f.cs = []leetcode.Post{
		{TopicID: "11", Title: "Sort, then two pointers for each anchor", Author: "ada", Votes: 2412, Comments: 48, Created: day(2022, 3, 4),
			Summary: "Sort once. For each i, walk l and r inwards and skip duplicates on both sides.", Tags: []string{"two-pointers", "python3", "cpp"}},
		{TopicID: "12", Title: "Hash set per anchor, O(n²) without the sort", Author: "grace", Votes: 530, Comments: 9, Created: day(2023, 8, 19),
			Summary: "A set of seen values turns 3Sum into n rounds of 2Sum.", Tags: []string{"hash-table", "python3"}},
		{TopicID: "13", Title: "Why skipping duplicates needs l < r", Author: "linus", Votes: 77, Created: day(2025, 1, 2),
			Summary: "The inner skip loops can run past r; the guard keeps them honest.", Tags: []string{"python3"}},
		{TopicID: "14", Title: "C++ in 20 lines", Author: "bjarne", Votes: 41, Created: day(2024, 6, 1), Tags: []string{"cpp"}},
	}
	f.csBody = map[string]string{
		"11": "# Intuition\nSort the array, then fix one number and look for the other two with **two pointers**.\n\n" +
			"# Complexity\n- Time: $$O(n^2)$$\n- Space: $$O(1)$$\n\n# Code\n```python3 []\nclass Solution:\n    def threeSum(self, nums):\n        nums.sort()\n        return []\n```\n",
	}
	f.disc = []leetcode.Comment{
		{ID: 1, Author: "barbara", Votes: 312, Replies: 2, Created: day(2021, 5, 1), Content: "The trick is that sorting makes duplicates **adjacent**, so skipping them is one comparison."},
		{ID: 2, Author: "ken", Votes: 18, Created: day(2024, 2, 9), Content: "Is there a way to do this in O(n)?\n\nI tried a hash map of pairs and it was slower."},
		{ID: 3, Author: "", Votes: 0, Created: day(2025, 11, 30), Content: "deleted"},
	}
	f.replies = map[int][]leetcode.Comment{
		1: {
			{ID: 101, Author: "dennis", Votes: 40, Created: day(2021, 5, 2), Content: "And it lets you stop early once nums[i] > 0."},
			{ID: 102, Author: "ada", Votes: 3, Created: day(2021, 6, 1), Content: "Same reason two pointers work at all."},
		},
	}
}

func communityModel(t *testing.T, p termenv.Profile, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	m, f := sideModel(t, p, images.Blocks, w, h)
	communityFixture(f)
	return m, f
}

func TestCommunityGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}, {60, 20}} {
		shots := []struct{ name, keys string }{
			{"list", "Sjj"},
			{"post", "Sjj\r"},
			{"searching", "S/two p"},
			{"searched", "S/hash\r"},
			{"discussion", "D"},
			{"thread", "D\r"},
		}
		for _, s := range shots {
			t.Run(fmt.Sprintf("%s_%dx%d", s.name, sz.w, sz.h), func(t *testing.T) {
				m, _ := communityModel(t, termenv.Ascii, sz.w, sz.h)
				press(m, s.keys)
				if s.name == "list" {
					m.prob.vp.SetYOffset(m.prob.side.itemTop - 6)
				}
				checkFrame(t, m.View(), sz.w, sz.h)
				golden.RequireEqual(t, []byte(m.View()))
			})
		}
	}
}

// Loading, empty and error states use the result-state lines.
func TestCommunityStates(t *testing.T) {
	m, f := communityModel(t, termenv.Ascii, 100, 40)
	f.csErr = errors.New("LeetCode asked for fewer requests; try again in a minute")
	f.discErr = errors.New("HTTP 502")
	press(m, "S")
	v := m.View()
	if !strings.Contains(v, "✗ Could not load the community's solutions: LeetCode asked for fewer") || !strings.Contains(v, "R tries again") {
		t.Fatalf("solutions error:\n%s", v)
	}
	press(m, "D")
	if v := m.View(); !strings.Contains(v, "✗ Could not load the discussion: HTTP 502") {
		t.Fatalf("discussion error:\n%s", v)
	}
	// R tries again, and works now.
	f.csErr, f.discErr = nil, nil
	feed(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	if v := m.View(); !strings.Contains(v, "barbara") {
		t.Fatalf("after R:\n%s", v)
	}
	// Loading.
	p := m.prob
	p.side.disc = discussion{loading: true}
	p.render()
	if v := m.View(); !strings.Contains(v, "Asking LeetCode for the discussion…") {
		t.Fatalf("loading:\n%s", v)
	}
	// Empty.
	f.disc = nil
	p.side.disc = discussion{}
	feed(m, p.loadDiscussion(false)())
	if v := m.View(); !strings.Contains(v, "No one has commented on this problem yet.") {
		t.Fatalf("empty:\n%s", v)
	}
	press(m, "S")
	f.cs = nil
	press(m, "t")
	if v := m.View(); !strings.Contains(v, "No community solutions yet.") {
		t.Fatalf("no solutions at all:\n%s", v)
	}
}

func TestCommunityKeys(t *testing.T) {
	m, f := communityModel(t, termenv.Ascii, 120, 40)
	p := m.prob
	press(m, "S")
	if got := f.csCalls; len(got) != 1 || got[0] != "MOST_VOTES||python3|0" {
		t.Fatalf("first call %v", got)
	}
	if len(p.side.cs.posts) != 3 {
		t.Fatalf("Python posts only: %d", len(p.side.cs.posts))
	}
	items := p.solItems()
	if items[0].kind != itemWriteup || items[1].kind != itemVideo || items[2].kind != itemPost {
		t.Fatalf("NeetCode stays pinned first: %+v", items)
	}
	press(m, "O")
	if p.side.cs.order != leetcode.MostRecent || p.side.cs.posts[0].TopicID != "13" {
		t.Fatalf("newest first: %v", p.side.cs.posts)
	}
	press(m, "t")
	if len(p.side.cs.posts) != 4 || !strings.HasSuffix(f.csCalls[len(f.csCalls)-1], "||0") {
		t.Fatalf("every language: %v", f.csCalls)
	}
	press(m, "t")
	press(m, "O")

	// Search: typing takes every key (q, H, L, ? included), enter searches.
	press(m, "/")
	if !m.typing() {
		t.Fatal("searching is typing")
	}
	press(m, "Hq?")
	if m.showHelp || m.prob == nil || p.side.tab != tabSols || p.side.cs.typed != "Hq?" {
		t.Fatalf("keys went to the search: %q", p.side.cs.typed)
	}
	pressKey(m, tea.KeyBackspace)
	pressKey(m, tea.KeyBackspace)
	pressKey(m, tea.KeyBackspace)
	press(m, "pointers\r")
	if p.side.cs.query != "pointers" || len(p.side.cs.posts) != 1 {
		t.Fatalf("searched %q: %d posts", p.side.cs.query, len(p.side.cs.posts))
	}
	press(m, "/x")
	pressKey(m, tea.KeyEsc)
	if p.side.cs.searching || p.side.cs.query != "pointers" || p.side.tab != tabSols {
		t.Fatal("esc leaves the search as it was")
	}
	press(m, "/")
	pressKey(m, tea.KeyCtrlU)
	press(m, "\r")
	if p.side.cs.query != "" || len(p.side.cs.posts) != 3 {
		t.Fatal("an empty search shows them all")
	}

	// enter reads one full pane; esc goes back to the same spot.
	press(m, "jj\r")
	if p.side.post == nil || p.side.post.post.TopicID != "11" || !strings.Contains(m.View(), "two pointers") {
		t.Fatalf("reading:\n%s", m.View())
	}
	if v := m.View(); strings.Contains(v, "python3 []") || strings.Contains(v, "```") || strings.Contains(v, "$$") || !strings.Contains(v, "def threeSum") {
		t.Fatalf("the code block (LeetCode's ```python3 [] tag cleaned):\n%s", v)
	}
	pressKey(m, tea.KeyEsc)
	if p.side.post != nil || p.side.cur != 2 || p.side.tab != tabSols {
		t.Fatal("esc is back on the list")
	}
	pressKey(m, tea.KeyEsc)
	if p.side.tab != tabDesc {
		t.Fatal("esc again is the description")
	}

	// Discussion.
	press(m, "D")
	if p.side.tab != tabDisc || len(p.side.disc.comments) != 3 || f.discCalls[0] != "most_votes|1" {
		t.Fatalf("discussion %v", f.discCalls)
	}
	v := m.View()
	for _, want := range []string{"Discussion · 3 comments", "▲ 312", "barbara", "2 replies", "[deleted]"} {
		if !strings.Contains(v, want) {
			t.Errorf("%q is not on the screen", want)
		}
	}
	press(m, "O")
	if p.side.disc.comments[0].ID != 3 || f.discCalls[len(f.discCalls)-1] != "newest_to_oldest|1" {
		t.Fatal("O is newest first")
	}
	press(m, "O")
	press(m, "\r")
	if p.side.thread == nil || len(p.side.thread.replies) != 2 || !strings.Contains(m.View(), "dennis") {
		t.Fatalf("thread:\n%s", m.View())
	}
	pressKey(m, tea.KeyEsc)
	press(m, "j\r")
	if p.side.thread == nil || p.side.thread.c.ID != 2 || !strings.Contains(m.View(), "No replies.") {
		t.Fatal("a comment without replies")
	}
	pressKey(m, tea.KeyEsc)
	press(m, "D")
	if p.side.tab != tabDesc {
		t.Fatal("D again is the description")
	}
}

// More pages load as the cursor nears the end.
func TestCommunityPaging(t *testing.T) {
	m, f := communityModel(t, termenv.Ascii, 120, 40)
	f.csPer = 2
	for i := 0; i < 6; i++ {
		f.cs = append(f.cs, leetcode.Post{TopicID: fmt.Sprint(20 + i), Title: fmt.Sprintf("More %d", i), Tags: []string{"python3"}})
	}
	p := m.prob
	press(m, "S")
	if len(p.side.cs.posts) != 2 || !p.side.cs.more || !strings.Contains(p.vp.View()+p.renderTab(p.vp.Width-2), "↓ for more") {
		t.Fatalf("first page %d", len(p.side.cs.posts))
	}
	press(m, "jjjjjjjjjjjj")
	if len(p.side.cs.posts) != 9 || p.side.cs.more {
		t.Fatalf("all pages: %d posts, calls %v", len(p.side.cs.posts), f.csCalls)
	}
	if f.csCalls[1] != "MOST_VOTES||python3|2" {
		t.Fatalf("the second page skips the first: %v", f.csCalls)
	}
	if p.side.cur != len(p.solItems())-1 {
		t.Fatal("the cursor is on the last")
	}
}

// A changed language reloads the community's list for it.
func TestCommunityLanguage(t *testing.T) {
	m, f := communityModel(t, termenv.Ascii, 120, 40)
	p := m.prob
	press(m, "S")
	p.lang = "cpp"
	for _, r := range collect(p.langChanged()) {
		feed(m, r)
	}
	if len(p.side.cs.posts) != 2 || f.csCalls[len(f.csCalls)-1] != "MOST_VOTES||cpp|0" {
		t.Fatalf("C++: %v", f.csCalls)
	}
	if !strings.Contains(m.View(), "C++ only") {
		t.Fatal("the switch says C++")
	}
}

func TestCommunityMouse(t *testing.T) {
	m, f := communityModel(t, termenv.TrueColor, 120, 40)
	m.mouse = true
	m.syncMouse()
	p := m.prob
	press(m, "S")
	m.prob.vp.SetYOffset(m.prob.vp.TotalLineCount())
	click(t, m, "most votes")
	if p.side.cs.order != leetcode.MostRecent {
		t.Fatal("clicking the order switches it")
	}
	click(t, m, "Python 3 only")
	if !strings.HasSuffix(f.csCalls[len(f.csCalls)-1], "||0") {
		t.Fatal("clicking the language shows every language")
	}
	click(t, m, "Sort, then two pointers")
	if p.side.post == nil || p.side.post.post.TopicID != "11" {
		t.Fatal("clicking a solution reads it")
	}
	pressKey(m, tea.KeyEsc)
	click(t, m, "Discussion")
	if p.side.tab != tabDisc {
		t.Fatal("the Discussion tab")
	}
	click(t, m, "barbara")
	if p.side.thread == nil || p.side.thread.c.ID != 1 {
		t.Fatal("clicking a comment opens its thread")
	}
	pressKey(m, tea.KeyEsc)
	click(t, m, "top")
	if p.side.disc.order != leetcode.CommentsNewest {
		t.Fatal("clicking the order switches it")
	}
}

func TestCommunityResize(t *testing.T) {
	for _, keys := range []string{"Sjj", "Sjj\r", "S/abc", "D", "D\r"} {
		m, _ := communityModel(t, termenv.TrueColor, 120, 36)
		press(m, keys)
		checkResizes(t, m)
	}
}

func TestCommunityBothTerminals(t *testing.T) {
	for _, proto := range []images.Protocol{images.Blocks, images.Kitty} {
		m, f := sideModel(t, termenv.TrueColor, proto, 120, 40)
		communityFixture(f)
		for _, keys := range []string{"Sjj\r", "D\r"} {
			press(m, keys)
			v := m.View()
			checkFrame(t, v, 120, 40)
			for _, r := range v {
				if r >= 0x1FB00 && r <= 0x1FBFF {
					t.Fatalf("%v: a Legacy Computing glyph %U", proto, r)
				}
			}
			pressKey(m, tea.KeyEsc)
			pressKey(m, tea.KeyEsc)
		}
	}
}

// Discussion works in the split view's statement pane.
func TestCommunitySplit(t *testing.T) {
	f := splitFake(t)
	communityFixture(f)
	d := drive(t, newTestModel(f), 120, 40)
	d.keys(open3sum)
	d.wait("run: examples")
	d.keys("e")
	d.wait("hello 3sum.py")
	d.leader("\t")
	d.wait("focus: statement")
	d.keys("D")
	d.wait("barbara")
	d.keys("\r")
	d.wait("dennis")
	m := d.done()
	if m.prob.side.tab != tabDisc || m.prob.side.thread == nil || !m.prob.splitShown() {
		t.Fatal("the thread beside the editor")
	}
	checkFrame(t, m.View(), 120, 40)
}
