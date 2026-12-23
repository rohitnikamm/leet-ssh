package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/muesli/termenv"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

const sampleSolution = `class Solution:
    def threeSum(self, nums: List[int]) -> List[List[int]]:
        nums.sort()
        res = []
        seen = set()
        for i in range(len(nums)):
            if nums[i] == nums[i + 1]:
                continue
        return res
`

// verdictModel is a model with 3Sum open (from NeetCode 150 › Two
// Pointers) and a card of the given kind, w×h, in colour profile p.
func verdictModel(t *testing.T, f *fakeBackend, kind leetcode.Kind, p termenv.Profile, anim bool) (*Model, *verdictView) {
	t.Helper()
	m := New(Options{Backend: f, Renderer: colourRenderer(p), Now: func() time.Time { return now }, NoFetch: true, ReduceMotion: !anim})
	m.SetProblems(fixtureProblems())
	m.w, m.h = 100, 30
	m.prob = newProblemView(m, "3sum", "NeetCode 150 › Two Pointers")
	m.prob.q = f.q
	m.prob.lang = "python3"
	m.prob.resize(100, 27)
	if err := os.WriteFile(f.SolutionPath("3sum", "python3"), []byte(sampleSolution), 0o644); err != nil {
		t.Fatal(err)
	}
	v := newVerdictView(m, kind)
	v.resize(100, 27)
	m.prob.verdict = v
	m.prob.modal = modalVerdict
	return m, v
}

func settle(v *verdictView) {
	for i := 0; i < tickFrames+2; i++ {
		v.update(tickInMsg{})
	}
}

type stateCase struct {
	name string
	kind leetcode.Kind
	res  func(t *testing.T) *leetcode.Verdict
	err  error
	want []string
}

func stateCases() []stateCase {
	file := func(name string, kind leetcode.Kind, cases int) func(t *testing.T) *leetcode.Verdict {
		return func(t *testing.T) *leetcode.Verdict {
			v := loadVerdict(t, name, kind, "[-1,0,1,2,-1,-4]\n[0,1,1]\n[0,0,0]", cases)
			return &v
		}
	}
	return []stateCase{
		{"accepted", leetcode.KindSubmit, file("submit_accepted.json", leetcode.KindSubmit, 0), nil,
			[]string{"Accepted", "testcases passed", "beats", "in Two Pointers", "n next:"}},
		{"samples_passed", leetcode.KindRun, file("run_accepted.json", leetcode.KindRun, 3), nil,
			[]string{"Samples passed", "s submits it"}},
		{"wrong", leetcode.KindSubmit, file("submit_wrong.json", leetcode.KindSubmit, 0), nil,
			[]string{"Wrong Answer", "Input", "Output", "Expected", "i try this input"}},
		{"run_wrong", leetcode.KindRun, file("run_wrong.json", leetcode.KindRun, 3), nil,
			[]string{"Wrong Answer", "2 / 3 sample cases", "Case 1", "Case 3"}},
		{"runtime_error", leetcode.KindSubmit, file("submit_runtime_error.json", leetcode.KindSubmit, 0), nil,
			[]string{"Runtime Error", "IndexError", "  7 │", "if nums[i] == nums[i + 1]:", "Last input"}},
		{"compile_error", leetcode.KindSubmit, file("submit_compile_error.json", leetcode.KindSubmit, 0), nil,
			[]string{"Compile Error"}},
		{"tle", leetcode.KindSubmit, file("submit_tle.json", leetcode.KindSubmit, 0), nil,
			[]string{"Time Limit Exceeded", "308 / 315", "Last input", "ran out of time"}},
		{"offline", leetcode.KindSubmit, nil, fmt.Errorf("post: %w", errors.New("dial tcp: lookup leetcode.com: no such host")),
			[]string{"Can't reach LeetCode", "Your code is saved.", "Retrying in 5s", "r retry now", "esc dismiss"}},
		{"server_error", leetcode.KindSubmit, nil, &leetcode.HTTPError{Status: 502, Body: "bad gateway"},
			[]string{"Can't reach LeetCode", "(it answered"}},
		{"signed_out", leetcode.KindSubmit, nil, leetcode.ErrRejected,
			[]string{"Signed out", "sign-in expired", "press s here", "ssh leet signin"}},
	}
}

// Every state, settled, in 24-bit colour: the badge, the title, the body.
func TestResultStates(t *testing.T) {
	for _, c := range stateCases() {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, true)
			f.source = "Chrome"
			_, v := verdictModel(t, f, c.kind, termenv.TrueColor, false)
			var res *leetcode.Verdict
			if c.res != nil {
				res = c.res(t)
			}
			v.finish(res, c.err)
			out := v.view()
			plain := ansi.Strip(out)
			for _, w := range c.want {
				if !strings.Contains(plain, w) {
					t.Errorf("missing %q:\n%s", w, plain)
				}
			}
			for _, bad := range []string{"dial tcp", "no such host", "bad gateway", "%!"} {
				if strings.Contains(plain, bad) {
					t.Errorf("raw error text %q shows:\n%s", bad, plain)
				}
			}
			if !strings.Contains(plain, "▀") && !strings.Contains(plain, "▄") {
				t.Errorf("no badge:\n%s", plain)
			}
			golden.RequireEqual(t, []byte(out))
		})
	}
}

// Without colour (and in the split's strip) the card has a one-cell mark
// in place of the badge.
func TestResultStatesCompact(t *testing.T) {
	f := newFake(t, true)
	_, v := verdictModel(t, f, leetcode.KindSubmit, termenv.Ascii, false)
	v.finish(nil, &leetcode.HTTPError{Status: 503})
	if out := ansi.Strip(v.view()); !strings.Contains(out, "☁ Can't reach LeetCode") {
		t.Errorf("no compact heading:\n%s", out)
	}
}

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		code int
		err  error
		want resultState
	}{
		{leetcode.StatusAccepted, nil, rsAccepted},
		{leetcode.StatusWrongAnswer, nil, rsWrong},
		{leetcode.StatusRuntimeError, nil, rsError},
		{leetcode.StatusCompileError, nil, rsError},
		{leetcode.StatusTimeLimit, nil, rsLimit},
		{leetcode.StatusMemoryLimit, nil, rsLimit},
		{leetcode.StatusOutputLimit, nil, rsLimit},
		{leetcode.StatusInternalError, nil, rsOffline},
		{0, errors.New("connection reset"), rsOffline},
		{0, &leetcode.HTTPError{Status: 403}, rsSignedOut},
		{0, &leetcode.HTTPError{Status: 500}, rsOffline},
		{0, leetcode.ErrSignedOut, rsSignedOut},
		{0, &app.SignInError{Message: "x"}, rsSignedOut},
	} {
		var res *leetcode.Verdict
		if c.err == nil {
			res = &leetcode.Verdict{StatusCode: c.code}
		}
		if got := classify(res, c.err); got != c.want {
			t.Errorf("classify(%d, %v) = %d, want %d", c.code, c.err, got, c.want)
		}
	}
}

// The badge pops in (small, then over-bright, then settled), the card
// shakes once for errors, the beats percentages count up; the last frame
// is what animations-off shows straight away.
func TestResultAnimation(t *testing.T) {
	for _, c := range stateCases()[:3] {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, true)
			_, still := verdictModel(t, f, c.kind, termenv.TrueColor, false)
			res := c.res(t)
			if cmd := still.finish(res, nil); cmd != nil && c.name != "accepted" {
				t.Error("animations off should not tick")
			}
			want := still.view()

			_, v := verdictModel(t, f, c.kind, termenv.TrueColor, true)
			if cmd := v.finish(c.res(t), nil); cmd == nil {
				t.Fatal("finish should start the animation")
			}
			frames := []string{v.view()}
			for v.frame < tickFrames {
				v.update(tickInMsg{})
				frames = append(frames, v.view())
			}
			if frames[0] == frames[len(frames)-1] {
				t.Error("the first frame should differ from the last")
			}
			if c.name == "wrong" && !strings.HasPrefix(ansi.Strip(frames[0]), "    ") {
				t.Errorf("an error card should start shaken right:\n%s", ansi.Strip(frames[0]))
			}
			if c.name == "accepted" {
				if !strings.Contains(ansi.Strip(frames[0]), "beats 0.0%") {
					t.Errorf("beats should count up from 0:\n%s", ansi.Strip(frames[0]))
				}
				// The progress bars animate on their own frames; skip them.
				return
			}
			if got := frames[len(frames)-1]; got != want {
				t.Errorf("last frame differs from animations off:\n%s\n---\n%s", ansi.Strip(got), ansi.Strip(want))
			}
			if cmd, _ := v.update(tickInMsg{}); cmd != nil {
				t.Error("the animation should stop after the last frame")
			}
		})
	}
}

// The judging card: a spinning ring and the seconds so far.
func TestJudgingCard(t *testing.T) {
	f := newFake(t, true)
	m, v := verdictModel(t, f, leetcode.KindSubmit, termenv.TrueColor, true)
	clock := now
	m.o.Now = func() time.Time { return clock }
	v.started = clock
	a := v.view()
	clock = clock.Add(1300 * time.Millisecond)
	b := v.view()
	if a == b {
		t.Error("the judging card should move")
	}
	if p := ansi.Strip(b); !strings.Contains(p, "Judging on LeetCode...") || !strings.Contains(p, "Submitting · Python 3 · 1s") {
		t.Errorf("judging card:\n%s", p)
	}
}

// Offline: the card counts down and judges again by itself, backing off;
// esc stops it; r retries now.
func TestOfflineRetry(t *testing.T) {
	f := newFake(t, true)
	m, v := verdictModel(t, f, leetcode.KindSubmit, termenv.Ascii, false)
	cmd := v.finish(nil, errors.New("timeout"))
	if cmd == nil {
		t.Fatal("the offline card should count down")
	}
	for i := 0; i < 4; i++ {
		if cmd, _ = v.update(retryTickMsg{v.retryGen}); cmd == nil {
			t.Fatal("countdown stopped early")
		}
	}
	if !strings.Contains(ansi.Strip(v.view()), "Retrying in 1s") {
		t.Errorf("countdown:\n%s", ansi.Strip(v.view()))
	}
	cmd, _ = v.update(retryTickMsg{v.retryGen})
	msg := cmd()
	if _, ok := msg.(retryNowMsg); !ok {
		t.Fatalf("got %T, want retryNowMsg", msg)
	}
	m.prob.update(msg)
	if m.prob.verdict == v || !m.prob.verdict.judging {
		t.Fatal("the retry should judge again")
	}
	if m.prob.verdict.attempt != 1 {
		t.Errorf("attempt = %d, want 1", m.prob.verdict.attempt)
	}
	m.prob.verdict.finish(nil, errors.New("timeout"))
	if m.prob.verdict.retryIn != retryDelays[1] {
		t.Errorf("second wait %ds, want %ds", m.prob.verdict.retryIn, retryDelays[1])
	}
	// esc: no more retries.
	v2 := m.prob.verdict
	m.prob.handleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd, _ := v2.update(retryTickMsg{v2.retryGen - 1}); cmd != nil {
		t.Error("a stale tick should do nothing after esc")
	}
	if m.prob.modal != modalNone {
		t.Error("esc should close the card")
	}
}

// i on a Wrong Answer opens the custom input holding the failing case;
// n on an Accepted opens the next unsolved problem in the list section.
func TestResultKeys(t *testing.T) {
	f := newFake(t, true)
	m, v := verdictModel(t, f, leetcode.KindSubmit, termenv.Ascii, false)
	wrong := loadVerdict(t, "submit_wrong.json", leetcode.KindSubmit, "", 0)
	v.finish(&wrong, nil)
	m.prob.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	if m.prob.modal != modalInput || m.prob.input.Value() != wrong.Input {
		t.Errorf("i: modal %d, input %q, want %q", m.prob.modal, m.prob.input.Value(), wrong.Input)
	}

	m, v = verdictModel(t, f, leetcode.KindSubmit, termenv.Ascii, false)
	ok := loadVerdict(t, "submit_accepted.json", leetcode.KindSubmit, "", 0)
	v.finish(&ok, nil)
	_, _, _, next, crumb := m.listNext("3sum", m.prob.crumb)
	if next == "" {
		t.Fatal("no next problem in Two Pointers")
	}
	cmd, _ := m.prob.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if cmd == nil {
		t.Fatal("n did nothing")
	}
	if got, ok := cmd().(openProblemMsg); !ok || got.slug != next || got.crumb != crumb {
		t.Errorf("n opened %+v, want %s (%s)", got, next, crumb)
	}
}

func TestSummarizeInput(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 100000; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprint(&b, i)
	}
	b.WriteString("]")
	got := summarizeInput(b.String()+"\n7", 60)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 || lines[1] != "7" {
		t.Fatalf("lines: %q", lines)
	}
	if !strings.HasPrefix(lines[0], "[0,1,2,") || !strings.HasSuffix(lines[0], "… ]  (100k numbers)") || ansi.StringWidth(lines[0]) > 60 {
		t.Errorf("summary %q", lines[0])
	}
	if s := summarizeInput("[1,2,3]", 60); s != "[1,2,3]" {
		t.Errorf("short input changed: %q", s)
	}
}

func TestBadgeArt(t *testing.T) {
	var all []string
	for _, g := range []string{"check", "x", "bolt", "glass", "cloud", "lock"} {
		ls := badgeLines(medallion(c3(0, 184, 163), g, 18, 0, g == "check"), 18, 9, termenv.TrueColor)
		if len(ls) != 9 {
			t.Fatalf("%s: %d rows", g, len(ls))
		}
		for _, l := range ls {
			if w := ansi.StringWidth(l); w != 18 {
				t.Errorf("%s: row width %d", g, w)
			}
		}
		all = append(all, ls...)
	}
	golden.RequireEqual(t, []byte(strings.Join(all, "\n")))
}

// The "n next: …" line is cut to the text column: a long next title used to
// wrap, and its tail landed in the badge column and split the badge image.
func TestListLineFitsColumn(t *testing.T) {
	f := newFake(t, true)
	_, v := verdictModel(t, f, leetcode.KindSubmit, termenv.Ascii, false)
	ok := loadVerdict(t, "submit_accepted.json", leetcode.KindSubmit, "", 0)
	v.finish(&ok, nil)
	full := v.listLine(1000)
	if !strings.Contains(full, "next:") {
		t.Fatalf("no next line to cut: %q", full)
	}
	for _, w := range []int{60, 24, 8} {
		got := v.listLine(w)
		if ansi.StringWidth(got) > w {
			t.Errorf("w=%d: %d wide: %q", w, ansi.StringWidth(got), got)
		}
		if ansi.StringWidth(full) > w && !strings.HasSuffix(ansi.Strip(got), "…") {
			t.Errorf("w=%d: cut line should end in …: %q", w, got)
		}
	}
}
