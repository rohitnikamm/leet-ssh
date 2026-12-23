package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/rohitnikamm/leet/internal/app"
)

// A problem solved on leetcode.com shows its ✓ after a sync, in the lists
// and the Home counts.
func TestSyncShowsWebsiteSolves(t *testing.T) {
	m := signedIn(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.bySlug["3sum"].Solved() {
		t.Fatal("3sum solved before the sync")
	}
	before, _ := m.listProgress(m.curated[0].list)
	_, cmd := m.Update(syncMsg{res: app.SyncResult{Statuses: map[string]string{"3sum": "ac", "two-sum": "notac"}}})
	if !m.bySlug["3sum"].Solved() || !m.bySlug["two-sum"].Solved() {
		t.Error("sync not applied (or a stale notac undid a solve)")
	}
	if after, _ := m.listProgress(m.curated[0].list); after != before+1 {
		t.Errorf("NeetCode 150 progress %d → %d", before, after)
	}
	if cmd == nil {
		t.Error("no profile refresh and next sync")
	}
	// The list loading again (from an older cache) keeps what the sync said.
	m.SetProblems(fixtureProblems())
	if !m.bySlug["3sum"].Solved() {
		t.Error("lost the synced status on reload")
	}
}

func TestPrefillFromLastSubmission(t *testing.T) {
	f := newFake(t, true)
	f.lastSub = map[string]string{"3sum.python3": "class Solution:\n    pass # from LeetCode\n"}
	m := newTestModel(f)
	m.SetProblems(fixtureProblems())
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.prob = newProblemView(m, "3sum", "")
	m.resize()
	q := loadQuestion(t, "3sum")
	cmd := m.prob.update(questionMsg{"3sum", q, nil})
	runCmd(m, cmd)
	b, err := os.ReadFile(f.SolutionPath("3sum", "python3"))
	if err != nil || !strings.Contains(string(b), "from LeetCode") {
		t.Fatalf("no prefill: %v %q", err, b)
	}
	if !strings.Contains(ansi.Strip(m.View()), "Loaded your last submission") {
		t.Error("no toast")
	}
	// Never over an existing file.
	_ = os.WriteFile(f.SolutionPath("3sum", "python3"), []byte("mine"), 0o644)
	if cmd := m.prob.prefill(); cmd != nil {
		t.Error("prefill over an existing file")
	}
}

// runCmd runs cmd and feeds its messages back (batches included), once.
func runCmd(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runCmd(m, c)
		}
	case nil:
	case prefillMsg:
		m.Update(msg)
	}
}
