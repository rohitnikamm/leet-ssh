package tui

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

var errNoNet = &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: network is unreachable")}

// judgeFeed is feed without the spinner (it ticks for as long as a judge
// runs, and feed would follow it forever).
func judgeFeed(m *Model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	for _, r := range collect(cmd) {
		switch r.(type) {
		case snowTickMsg, flashTimeoutMsg, spinner.TickMsg:
			continue
		}
		judgeFeed(m, r)
	}
}

func judgeKeys(m *Model, keys string) {
	for _, k := range keys {
		judgeFeed(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{k}})
	}
}

func offlineModel(t *testing.T, w, h int) (*Model, *fakeBackend) {
	t.Helper()
	m, f := sideModel(t, termenv.Ascii, images.Blocks, w, h)
	f.netErr = errNoNet
	feed(m, syncMsg{gen: m.syncGen, err: errNoNet})
	if !m.off.on {
		t.Fatal("a sync with no network turns offline on")
	}
	return m, f
}

func TestOfflinePill(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{200, 40}, {120, 36}, {80, 24}, {60, 20}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m, _ := offlineModel(t, sz.w, sz.h)
			press(m, "q")
			v := m.View()
			checkFrame(t, v, sz.w, sz.h)
			if sz.w >= 80 && !strings.Contains(v, "☁ Offline") {
				t.Fatalf("pill:\n%s", v)
			}
			if sz.w == 200 && !strings.Contains(v, "Offline — your work is saved and will sync") {
				t.Fatalf("the long pill:\n%s", v)
			}
			golden.RequireEqual(t, []byte(v))
		})
	}
}

// While offline leet asks LeetCode now and then; an answer turns it off
// and sends the queue.
func TestOfflineProbe(t *testing.T) {
	m, f := offlineModel(t, 120, 36)
	gen := m.off.probeGen
	feed(m, probeTickMsg{gen})
	if !m.off.on {
		t.Fatal("still no network")
	}
	f.netErr = nil
	f.queue = []app.Queued{{ID: "1", Slug: "3sum", Title: "3Sum", Lang: "python3"}}
	m.refreshQueue(f.queue)
	feed(m, probeTickMsg{m.off.probeGen})
	if m.off.on || f.kicks != 1 || !strings.Contains(m.flash, "Back online · sending 1 queued submit") {
		t.Fatalf("back: on %v kicks %d flash %q", m.off.on, f.kicks, m.flash)
	}
	feed(m, probeTickMsg{gen}) // an old probe does nothing
	if strings.Contains(m.View(), "Offline") {
		t.Fatal("the pill is gone")
	}
	// A sync that works turns it off too.
	f.netErr = errNoNet
	feed(m, syncMsg{gen: m.syncGen, err: errNoNet})
	f.netErr = nil
	feed(m, syncMsg{gen: m.syncGen})
	if m.off.on {
		t.Fatal("a sync answered")
	}
}

// r offline runs the solution on this Mac, labelled as such.
func TestOfflineRun(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m, f := offlineModel(t, sz.w, sz.h)
			f.EnsureSolution(f.q, "python3")
			judgeKeys(m, "r")
			if len(f.local) != 1 || f.local[0] != "3sum:"+f.q.TestInput() {
				t.Fatalf("local runs %v", f.local)
			}
			v := m.View()
			checkFrame(t, v, sz.w, sz.h)
			if !strings.Contains(v, "tested on your Mac — not judged by LeetCode") || !strings.Contains(v, "queues it for LeetCode") {
				t.Fatalf("card:\n%s", v)
			}
			golden.RequireEqual(t, []byte(v))
		})
	}
	// Go runs here too.
	m, f := offlineModel(t, 120, 40)
	m.prob.lang = "golang"
	f.EnsureSolution(f.q, "golang")
	judgeKeys(m, "r")
	if len(f.local) != 1 {
		t.Fatalf("go: %v %q", f.local, m.flash)
	}
	// Java doesn't: it says which do.
	m, f = offlineModel(t, 120, 40)
	m.prob.lang = "java"
	f.EnsureSolution(f.q, "java")
	judgeKeys(m, "r")
	if len(f.local) != 0 || !strings.Contains(m.flash, "Python, JavaScript, TypeScript, Go, C++ and Swift") || !strings.Contains(m.flash, "s still queues") {
		t.Fatalf("java: %v %q", f.local, m.flash)
	}
}

// A local run that can't happen says why, not "can't reach LeetCode".
func TestOfflineRunError(t *testing.T) {
	m, f := offlineModel(t, 120, 40)
	f.EnsureSolution(f.q, "python3")
	f.localV, f.localErr = &leetcode.Verdict{}, errors.New("offline runs need Python 3 on this Mac: brew install python")
	judgeKeys(m, "r")
	if v := m.View(); !strings.Contains(v, "Couldn't run it here: offline runs need Python 3") || strings.Contains(v, "Can't reach LeetCode") {
		t.Fatalf("card:\n%s", v)
	}
}

// A run that finds no network turns offline on and runs here instead.
func TestRunFallsBackToLocal(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 40)
	f.EnsureSolution(f.q, "python3")
	f.netErr = errNoNet
	judgeKeys(m, "r")
	if !m.off.on || len(f.local) != 1 || !strings.Contains(m.View(), "tested on your Mac") {
		t.Fatalf("on %v local %v:\n%s", m.off.on, f.local, m.View())
	}
}

// s offline queues the submit; the lists mark it; Q shows the queue and x
// cancels.
func TestOfflineSubmitQueues(t *testing.T) {
	m, f := offlineModel(t, 120, 36)
	f.EnsureSolution(f.q, "python3")
	judgeKeys(m, "s")
	if len(f.queue) != 1 || f.queue[0].Slug != "3sum" || !strings.Contains(f.queue[0].Code, "class Solution") {
		t.Fatalf("queue %+v", f.queue)
	}
	if f.netSubmits != 0 || !strings.Contains(m.flash, "⧗ Queued") || m.prob.modal != modalNone {
		t.Fatalf("no judge, a toast: %d %q", f.netSubmits, m.flash)
	}
	if !m.problem("3sum").Queued || !strings.Contains(m.View(), "Offline ⧗1") {
		t.Fatalf("marked:\n%s", m.View())
	}
	press(m, "q")
	if v := m.View(); !strings.Contains(v, "⧗    15  3Sum") {
		t.Fatalf("the list's mark:\n%s", v)
	}
	for _, sz := range []struct{ w, h int }{{120, 36}, {80, 24}, {60, 20}} {
		m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		press(m, "Q")
		v := m.View()
		checkFrame(t, v, sz.w, sz.h)
		if sz.w >= 80 && (!strings.Contains(v, "Queued submits") || !strings.Contains(v, "3Sum")) {
			t.Fatalf("queue card:\n%s", v)
		}
		t.Run(fmt.Sprintf("queue_%dx%d", sz.w, sz.h), func(t *testing.T) { golden.RequireEqual(t, []byte(v)) })
		press(m, "\x1b")
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	press(m, "Qx")
	if len(f.queue) != 0 || m.problem("3sum").Queued || !strings.Contains(m.flash, "Cancelled") {
		t.Fatalf("cancel: %+v %q", f.queue, m.flash)
	}
	if !strings.Contains(m.View(), "Nothing waiting") {
		t.Fatal("empty queue")
	}
	press(m, "\x1b")
	if m.queue != nil {
		t.Fatal("esc closes")
	}
}

// A submit that finds no network is queued rather than lost.
func TestSubmitFallsBackToQueue(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 40)
	f.EnsureSolution(f.q, "python3")
	f.netErr = errNoNet
	judgeKeys(m, "s")
	if f.netSubmits != 1 || len(f.queue) != 1 || !m.off.on || m.prob.verdict != nil || m.prob.modal != modalNone {
		t.Fatalf("submits %d queue %d on %v", f.netSubmits, len(f.queue), m.off.on)
	}
}

// What LeetCode made of the queue shows as a toast, and an Accepted marks
// the problem solved.
func TestQueueResults(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 36)
	press(m, "q")
	f.qResults = []app.QueueResult{{Item: app.Queued{Slug: "3sum", Title: "3Sum", Lang: "python3"}, Status: "Accepted", Accepted: true}}
	feed(m, queueTickMsg{})
	if !strings.Contains(m.flash, "✓ Queued submit judged: 3Sum — Accepted") || m.problem("3sum").Status != "ac" {
		t.Fatalf("flash %q status %q", m.flash, m.problem("3sum").Status)
	}
	if m.rater == nil || m.rater.box.slug != "3sum" || !strings.Contains(m.View(), "3Sum") {
		t.Fatalf("no rating card for the queued Accepted:\n%s", m.View())
	}
	before := m.problem("group-anagrams").Status
	f.qResults = []app.QueueResult{
		{Item: app.Queued{Slug: "two-sum", Title: "Two Sum"}, Status: "Accepted", Accepted: true},
		{Item: app.Queued{Slug: "group-anagrams", Title: "Group Anagrams"}, Status: "Wrong Answer", Passed: "3 / 9"},
	}
	feed(m, queueTickMsg{})
	if !strings.Contains(m.flash, "Sent 2 queued submits: 1 Accepted · Group Anagrams: Wrong Answer") || m.problem("group-anagrams").Status != before {
		t.Fatalf("flash %q", m.flash)
	}
	// The card already open rates the next Accepted after its own; the
	// Wrong Answer is not rated.
	if m.rater == nil || m.rater.box.slug != "3sum" || len(m.rater.queue) != 1 || m.rater.queue[0] != "two-sum" || m.rater.total != 2 {
		t.Fatalf("rater %+v", m.rater)
	}
}

// A queued Accepted never opens its rating card over typing: it waits
// until the search is done.
func TestQueueResultWaitsForTyping(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 36)
	press(m, "q")
	press(m, "/")
	if !m.typing() {
		t.Fatal("not typing a search")
	}
	f.qResults = []app.QueueResult{{Item: app.Queued{Slug: "3sum", Title: "3Sum", Lang: "python3"}, Status: "Accepted", Accepted: true}}
	feed(m, queueTickMsg{})
	if m.rater != nil {
		t.Fatal("the rating card opened over a search being typed")
	}
	press(m, "two")
	if m.rater != nil {
		t.Fatal("the card took keys typed into the search")
	}
	pressKey(m, tea.KeyEnter) // the search is done
	if m.typing() {
		t.Fatal("still typing")
	}
	if m.rater == nil || m.rater.box.slug != "3sum" {
		t.Fatalf("no rating card once the search was done:\n%s", m.View())
	}
}

// Settings › Save offline saves now and says how it went.
func TestSettingsSaveOffline(t *testing.T) {
	m, f := settingsModel(t, termenv.Ascii, 120, 36)
	f.saveRep = app.OfflineReport{At: now, Total: 212, Saved: 12, Fresh: 200, Bytes: 48_200_000}
	press(m, ",")
	for range 40 {
		if settingRows[m.settings.cursor].action == "offline" {
			break
		}
		press(m, "j")
	}
	if !strings.Contains(m.View(), "nothing saved yet") {
		t.Fatalf("before:\n%s", m.View())
	}
	press(m, "\r")
	if f.saveCalls != 1 || !strings.Contains(m.flash, "Saved for offline: 212 of 212 problems open offline (12 fetched) · cache 48.2 MB") {
		t.Fatalf("calls %d flash %q", f.saveCalls, m.flash)
	}
	if v := m.View(); !strings.Contains(v, "212 problems · 48.2 MB · just now") {
		t.Fatalf("after:\n%s", v)
	}
	f.offSaveErr = fmt.Errorf("save: %w", app.ErrOffline)
	press(m, "\r")
	if !strings.Contains(m.flash, "Couldn't save for offline") || !m.off.on {
		t.Fatalf("failed save: %q on %v", m.flash, m.off.on)
	}
	press(m, "j\r") // Queue
	if m.queue == nil {
		t.Fatal("the Queue row opens the queue")
	}
}

// A problem that isn't saved says what to do about it.
func TestOfflineUnsavedProblem(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 36)
	feed(m, questionMsg{slug: m.prob.slug, err: fmt.Errorf("question: %w", errNoNet)})
	_ = f
	v := m.View()
	if !m.off.on || !strings.Contains(v, "isn't saved for offline yet") || !strings.Contains(v, "Save offline") {
		t.Fatalf("unsaved:\n%s", v)
	}
}

func TestOfflineResize(t *testing.T) {
	m, f := offlineModel(t, 120, 36)
	f.EnsureSolution(f.q, "python3")
	judgeKeys(m, "s")
	press(m, "Q")
	checkResizes(t, m)
	m, _ = offlineModel(t, 120, 36)
	press(m, "q")
	checkResizes(t, m)
}

func TestOfflineBothTerminals(t *testing.T) {
	for _, proto := range []images.Protocol{images.Blocks, images.Kitty} {
		m, f := sideModel(t, termenv.TrueColor, proto, 140, 40)
		f.netErr = errNoNet
		feed(m, syncMsg{gen: m.syncGen, err: errNoNet})
		f.EnsureSolution(f.q, "python3")
		judgeKeys(m, "s")
		press(m, "Q")
		v := m.View()
		checkFrame(t, v, 140, 40)
		for _, r := range v {
			if r >= 0x1FB00 && r <= 0x1FBFF {
				t.Fatalf("%v: a Legacy Computing glyph", proto)
			}
		}
	}
}

// A click on the pill opens the queue.
func TestOfflinePillClick(t *testing.T) {
	m, _ := offlineModel(t, 120, 36)
	m.mouse = true
	m.syncMouse()
	press(m, "q")
	click(t, m, "☁ Offline")
	if m.queue == nil {
		t.Fatal("the queue opens")
	}
}

// The queue card's first line says what will happen to the queue: it only
// promises "in a moment" when there is something waiting that can go.
func TestQueueCardState(t *testing.T) {
	m, f := sideModel(t, termenv.Ascii, images.Blocks, 120, 36)
	press(m, "q")
	press(m, "Q")
	if v := m.View(); strings.Contains(v, "in a moment") || !strings.Contains(v, "LeetCode is reachable") {
		t.Fatalf("empty queue:\n%s", v)
	}
	press(m, "\x1b")
	f.queue = []app.Queued{{ID: "a", Slug: "3sum", Title: "3Sum", Lang: "python3"}}
	m.refreshQueue(f.queue)
	press(m, "Q")
	if v := m.View(); !strings.Contains(v, "they go in a moment") {
		t.Fatalf("waiting, online, signed in:\n%s", v)
	}
	press(m, "\x1b")
	f.signedIn = false
	press(m, "Q")
	if v := m.View(); strings.Contains(v, "in a moment") || !strings.Contains(v, "Sign in to LeetCode and they go") {
		t.Fatalf("signed out:\n%s", v)
	}
}
