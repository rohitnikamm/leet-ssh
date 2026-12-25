package tui

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
)

// The first row of NeetCode 150 › Arrays & Hashing: Contains Duplicate,
// in no list.
const firstNeet = "contains-duplicate"

func TestPlusOpensSaveCard(t *testing.T) {
	m := sized(newTestModel(starredFake(t)), 120, 40)
	press(m, "3+")
	if m.saver == nil || m.saver.slug != firstNeet {
		t.Fatalf("saver = %+v", m.saver)
	}
	v := ansi.Strip(m.View())
	for _, s := range []string{"Save to a list", "Your lists on LeetCode", "☆ Favorite", "Graphs to redo", "+ New list…", "enter add / remove", "n new list", "esc done", m.problem(firstNeet).Title} {
		if !strings.Contains(v, s) {
			t.Errorf("card misses %q:\n%s", s, v)
		}
	}
}

func TestSaveCardToggles(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 120, 40)
	press(m, "3+\r")
	if !m.isStarred(firstNeet) {
		t.Error("enter didn't star it")
	}
	press(m, "\r")
	press(m, "j\r")
	want := []string{"fav " + firstNeet + " true", "fav " + firstNeet + " false", "graphs " + firstNeet + " true"}
	if !slices.Equal(f.starSets, want) {
		t.Errorf("SetStar calls = %v", f.starSets)
	}
	if got := m.starsOf(firstNeet); !slices.Equal(got, []string{"Graphs to redo"}) {
		t.Errorf("starsOf = %v", got)
	}
	press(m, "\x1b")
	if m.saver != nil {
		t.Error("esc didn't close the card")
	}
}

func TestSaveCardNewList(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 120, 40)
	press(m, "3+nOnsite\r")
	if len(f.stars) != 3 || f.stars[2].Name != "Onsite" {
		t.Fatalf("lists = %+v", f.stars)
	}
	if !slices.Equal(f.starSets, []string{f.stars[2].Slug + " " + firstNeet + " true"}) {
		t.Errorf("SetStar calls = %v", f.starSets)
	}
	if m.saver == nil || m.saver.naming || !strings.Contains(ansi.Strip(m.View()), "Onsite") {
		t.Error("the card doesn't show the new list")
	}
	// A name that is only spaces makes nothing; esc leaves the name.
	press(m, "n  \r")
	if len(f.stars) != 3 || !m.saver.naming {
		t.Errorf("blank name: lists %d, naming %v", len(f.stars), m.saver.naming)
	}
	press(m, "\x1b")
	if m.saver == nil || m.saver.naming {
		t.Error("esc while naming should leave the name, not the card")
	}
	f.newListErr = fmt.Errorf("LeetCode can't be reached")
	press(m, "nLater\r")
	if !strings.Contains(ansi.Strip(m.View()), "LeetCode can't be reached") {
		t.Error("a failed new list says nothing")
	}
}

func TestSaveCardSignedOut(t *testing.T) {
	m := sized(newTestModel(newFake(t, false)), 120, 40)
	press(m, "3+")
	if m.saver != nil || !strings.Contains(m.flash, "Sign in to save problems to your LeetCode lists") {
		t.Errorf("saver %v, flash %q", m.saver, m.flash)
	}
}

func TestProblemTitleStars(t *testing.T) {
	f := starredFake(t)
	f.stars = append(f.stars, app.StarList{Slug: "onsite", Name: "Before the onsite", Slugs: []string{"3sum"}})
	m := sized(newTestModel(f), 140, 40)
	feed(m, m.openProblem("3sum", "NeetCode 150 › Two Pointers"))
	m.Update(questionMsg{slug: "3sum", q: f.q})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "★ Favorite · Before the onsite") {
		t.Errorf("title line:\n%s", plainLines(m.View())[2])
	}
	press(m, "+")
	if m.saver == nil || m.saver.slug != "3sum" {
		t.Fatal("+ on a problem doesn't open the card")
	}
	press(m, "\r\x1b") // out of Favorite
	if v := ansi.Strip(m.View()); strings.Contains(v, "★ Favorite") || !strings.Contains(v, "★ Before the onsite") {
		t.Errorf("after unstarring:\n%s", plainLines(m.View())[2])
	}
}

func TestStarredNewListKey(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 120, 40)
	press(m, "5n")
	if m.saver == nil || !m.saver.naming || m.saver.slug != "" {
		t.Fatalf("saver = %+v", m.saver)
	}
	press(m, "Graphs II\r")
	if len(f.stars) != 3 || len(f.starSets) != 0 {
		t.Errorf("lists %v, sets %v", f.stars, f.starSets)
	}
	if m.saver != nil {
		t.Error("making a list from Starred should close the card")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Graphs II") {
		t.Error("the new list isn't in Starred")
	}
}

func TestSaveCardClicks(t *testing.T) {
	for _, sz := range [][2]int{{120, 40}, {80, 24}, {60, 20}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			f := starredFake(t)
			m := sized(newTestModel(f), sz[0], sz[1])
			withMouse(m, f)
			press(m, "3+")
			v := m.View()
			checkFrame(t, v, sz[0], sz[1])
			x, y := cellFrom(t, v, "Graphs to redo", 2)
			clickAt(m, x, y)
			if !slices.Equal(f.starSets, []string{"graphs " + firstNeet + " true"}) {
				t.Errorf("click on a list: %v", f.starSets)
			}
			x, y = cellFrom(t, m.View(), "New list", 2)
			clickAt(m, x, y)
			if m.saver == nil || !m.saver.naming {
				t.Error("click on New list")
			}
			press(m, "\x1b")
			x, y = cellFrom(t, m.View(), "esc done", 2)
			clickAt(m, x, y)
			if m.saver != nil {
				t.Error("click on esc done")
			}
		})
	}
}

func TestHomeStarredCard(t *testing.T) {
	sizes := [][2]int{{230, 50}, {200, 50}, {170, 46}, {140, 40}, {120, 34}, {100, 30}, {80, 26}, {70, 24}, {60, 20}}
	for _, sz := range sizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, f := listModel(t, sz[0], sz[1])
			f.stars = starredFake(t).stars
			m.applyStars(f.StarLists())
			v := m.View()
			checkFrame(t, v, sz[0], sz[1])
			below := strings.Join(strings.Split(ansi.Strip(v), "\n")[2:], "\n")
			if !strings.Contains(below, "Starred") {
				if sz[1] > 20 {
					t.Fatalf("no Starred card:\n%s", ansi.Strip(v))
				}
				return // 60×20: All problems and a two-row Lists card
			}
			x, y := cellFrom(t, v, "Starred", 2)
			clickAt(m, x, y)
			if m.tab != tabStarred {
				t.Errorf("Starred opened tab %d:\n%s", m.tab, ansi.Strip(v))
			}
		})
	}
	// No starred problem: no card.
	m, _ := listModel(t, 200, 50)
	if strings.Contains(strings.Join(strings.Split(ansi.Strip(m.View()), "\n")[2:], "\n"), "Starred") {
		t.Error("an empty Starred card shows")
	}
}

func TestClickTitleStar(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 140, 40)
	withMouse(m, f)
	feed(m, m.openProblem("3sum", "NeetCode 150 › Two Pointers"))
	m.Update(questionMsg{slug: "3sum", q: f.q})
	x, y := cellFrom(t, m.View(), "★ Favorite", 2)
	clickAt(m, x+3, y)
	if m.saver == nil || m.saver.slug != "3sum" {
		t.Error("a click on the title's ★ doesn't open the card")
	}
}

func TestTitleEmptyStar(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 140, 40)
	withMouse(m, f)
	feed(m, m.openProblem("valid-anagram", "NeetCode 150 › Arrays & Hashing"))
	m.Update(questionMsg{slug: "valid-anagram", q: f.q})
	x, y := cellFrom(t, m.View(), "☆", 2)
	clickAt(m, x, y)
	if m.saver == nil || m.saver.slug != "valid-anagram" {
		t.Error("a click on the title's ☆ doesn't open the card")
	}
	// Signed out: no ☆ to click.
	g := newFake(t, false)
	m = sized(newTestModel(g), 140, 40)
	feed(m, m.openProblem("valid-anagram", "NeetCode 150 › Arrays & Hashing"))
	m.Update(questionMsg{slug: "valid-anagram", q: g.q})
	if strings.Contains(plainLines(m.View())[2], "☆") {
		t.Error("signed out, the title has a ☆")
	}
}

// Wide enough for four smaller dials: all four sit in a row, not one
// dial and a Lists card.
func TestHomeFourDials(t *testing.T) {
	m, f := listModel(t, 200, 50)
	f.stars = starredFake(t).stars
	m.applyStars(f.StarLists())
	for _, l := range plainLines(m.View()) {
		if strings.Contains(l, "All problems") {
			if !strings.Contains(l, "★ Starred") || !strings.Contains(l, "Blind 75") {
				t.Errorf("the dials aren't in one row:\n%s", ansi.Strip(m.View()))
			}
			return
		}
	}
	t.Error("no All problems card")
}

// Lists read again while the card is open, now fewer: the cursor stays on
// one that is there.
func TestSaveCardListsShrink(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 120, 40)
	press(m, "3+jj") // on "New list…"
	m.Update(starsMsg{lists: f.stars[:1]})
	press(m, "k\r")
	if !slices.Equal(f.starSets, []string{"fav " + firstNeet + " true"}) {
		t.Errorf("SetStar calls = %v", f.starSets)
	}
	m.View()
}

// A space key adds one space; a paste keeps to one line.
func TestListNameTyping(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 120, 40)
	press(m, "3+n")
	for _, k := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("Before")}, {Type: tea.KeySpace, Runes: []rune{' '}}, {Type: tea.KeyRunes, Runes: []rune("the\nonsite\t!"), Paste: true}} {
		m.Update(k)
	}
	if got := string(m.saver.name); got != "Before the onsite !" {
		t.Errorf("name = %q", got)
	}
}

// LeetCode's answer for a new list stars the problem the user named it
// for, even when another card is open by then.
func TestNewListAnswerGoesToItsCard(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 120, 40)
	press(m, "3+")
	asked := m.saver
	m.saver = nil
	press(m, "j+") // another problem's card
	m.Update(newListMsg{card: asked, list: app.StarList{Slug: "new9", Name: "Onsite"}})
	if len(f.starSets) != 0 {
		t.Errorf("the answer starred %v", f.starSets)
	}
}

// Many lists in a short window: the card shows the rows around the cursor
// and keeps its hints, and the cursor's row is always drawn.
func TestSaveCardScrolls(t *testing.T) {
	f := starredFake(t)
	for i := 0; i < 14; i++ {
		f.stars = append(f.stars, app.StarList{Slug: fmt.Sprintf("l%d", i), Name: fmt.Sprintf("List number %d", i)})
	}
	m := sized(newTestModel(f), 60, 20)
	withMouse(m, f)
	press(m, "3+")
	for i := 0; i <= len(f.stars); i++ {
		v := m.View()
		checkFrame(t, v, 60, 20)
		if !strings.Contains(ansi.Strip(v), "esc done") {
			t.Fatalf("row %d: no hints:\n%s", i, ansi.Strip(v))
		}
		want := "New list"
		if i < len(f.stars) {
			want = f.stars[i].Name
		}
		if !strings.Contains(ansi.Strip(v), want) {
			t.Fatalf("row %d: %q not drawn:\n%s", i, want, ansi.Strip(v))
		}
		press(m, "j")
	}
	// A click on a drawn list row toggles that list.
	press(m, "k")
	x, y := cellFrom(t, m.View(), "List number 13", 2)
	clickAt(m, x, y)
	if !slices.Equal(f.starSets, []string{"l13 " + firstNeet + " true"}) {
		t.Errorf("click: %v", f.starSets)
	}
}

// First run, lists not read yet: the card says so instead of showing only
// "New list…".
func TestSaveCardWhileReading(t *testing.T) {
	f := starredFake(t)
	f.stars = nil
	m := sized(newTestModel(f), 120, 40)
	m.stars.loading = true
	press(m, "3+")
	if !strings.Contains(ansi.Strip(m.View()), "Reading your lists from LeetCode") {
		t.Error("no reading line")
	}
}

// The ☆ on a list the problem isn't in, and on an unstarred title, is
// dim but visible: the faint colour vanished on the card in Ghostty.
func TestEmptyStarsShow(t *testing.T) {
	f := starredFake(t)
	m := New(Options{Backend: f, Renderer: colourRenderer(termenv.TrueColor), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: true})
	m.SetProblems(fixtureProblems())
	m.SetProfile(fixtureProfile(f))
	sized(m, 140, 40)
	feed(m, m.openProblem("valid-anagram", "NeetCode 150 › Arrays & Hashing"))
	m.Update(questionMsg{slug: "valid-anagram", q: f.q})
	if !strings.Contains(m.View(), m.st.Muted.Render("☆")) {
		t.Error("the title's ☆ isn't drawn in the muted colour")
	}
	press(m, "+")
	if !strings.Contains(m.View(), m.st.Muted.Render("☆ ")) {
		t.Error("the card's ☆ isn't drawn in the muted colour")
	}
}

// LeetCode left some lists out of its answer: Starred says how many, and
// where they are.
func TestStarredMoreLists(t *testing.T) {
	for _, sz := range [][2]int{{120, 40}, {60, 20}} {
		f := starredFake(t)
		f.moreLists = 20
		m := sized(newTestModel(f), sz[0], sz[1])
		press(m, "5")
		v := m.View()
		if !strings.Contains(ansi.Strip(v), "20 more on leetcode.com") {
			t.Errorf("%dx%d: no line for the lists left out", sz[0], sz[1])
		}
		checkFrame(t, v, sz[0], sz[1])
	}
}

// Offline, a new list says so in words, not with the network's error.
func TestNewListOffline(t *testing.T) {
	f := starredFake(t)
	m := sized(newTestModel(f), 120, 40)
	f.newListErr = &url.Error{Op: "Post", URL: "https://leetcode.com/graphql", Err: errors.New("proxyconnect tcp: dial tcp 127.0.0.1:9: connect: connection refused")}
	press(m, "3+nOnsite\r")
	v := ansi.Strip(m.View())
	if strings.Contains(v, "dial tcp") || !strings.Contains(v, "offline") {
		t.Errorf("the card shows the network's error:\n%s", v)
	}
}
