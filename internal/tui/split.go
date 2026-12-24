package tui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/editor"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// The split view: the statement on the left, the editor (vim) running in a
// pane on the right, the run/submit result in a strip under the editor.
//
// While the editor has focus every key goes to it, except the leader,
// ctrl+\, which takes one more key: tab (statement), r (run), s (submit),
// x (close the result), q (hide the editor), < > (resize), ? (help).
// Anything else after ctrl+\ goes to vim as typed, so vim's own ctrl+\
// ctrl+n still works; ctrl+\ twice sends one ctrl+\.

const (
	leaderKey     = `ctrl+\`
	splitMinWidth = 100 // narrower: the focused pane fills the screen
	splitDefault  = 45  // statement share, percent
)

type focusPane int

const (
	focusEditor focusPane = iota
	focusStatement
)

type splitView struct {
	pane   *editor.Pane
	shown  bool
	focus  focusPane
	leader bool // ctrl+\ pressed; the next key is a command
	ratio  int
	result bool // the result strip is open

	stacked        bool // too narrow for side by side
	lw, rw, rows   int
	stripH         int
	edCols, edRows int
}

// paneMsg: the editor's screen changed, or it exited.
type paneMsg struct{ pane *editor.Pane }

// savedMsg: the editor saved (or was asked to), so the file can be judged.
type savedMsg struct {
	kind  leetcode.Kind
	asked bool // leet could ask the editor to save (vim)
	err   error
}

func waitPane(pn *editor.Pane) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-pn.Changed():
		case <-pn.Done():
		}
		return paneMsg{pn}
	}
}

func (p *problemView) splitShown() bool { return p.split != nil && p.split.shown }

// editorFocused: keys go to the editor.
func (p *problemView) editorFocused() bool {
	return p.splitShown() && p.split.focus == focusEditor && p.split.pane != nil && p.modal == modalNone && p.viz == nil && !p.ask.open
}

// openSplit is the e key.
func (p *problemView) openSplit() tea.Cmd {
	if p.q == nil {
		return nil
	}
	if p.split == nil {
		p.split = &splitView{ratio: splitDefault}
	}
	s := p.split
	if s.pane != nil {
		if exited, _ := s.pane.Exited(); exited {
			s.pane = nil
		}
	}
	if s.pane == nil && p.w < splitMinWidth {
		return p.edit() // too narrow: vim full screen, as before
	}
	var cmds []tea.Cmd
	if s.pane == nil {
		path, _, err := p.m.o.Backend.EnsureSolution(p.q, p.lang)
		if err != nil {
			return p.m.setFlash(err.Error(), true)
		}
		argv, env, err := p.m.editorSpec()
		if err != nil {
			return p.m.setFlash(err.Error(), true)
		}
		s.shown = true
		p.layout()
		pn, err := editor.Start(p.m.ctx, editor.Spec{Argv: argv, Path: path, Env: env, Dir: dirOf(path)}, max(s.edCols, 10), max(s.edRows, 4))
		if err != nil {
			s.shown = false
			p.layout()
			return p.m.setFlash(err.Error(), true)
		}
		s.pane = pn
		cmds = append(cmds, waitPane(pn))
	}
	s.shown, s.focus, s.leader = true, focusEditor, false
	p.layout()
	return tea.Batch(cmds...)
}

func dirOf(path string) string {
	if i := strings.LastIndexByte(path, '/'); i > 0 {
		return path[:i]
	}
	return ""
}

// hideSplit puts the problem back to full width; vim keeps running.
func (p *problemView) hideSplit() {
	if p.split != nil {
		p.split.shown, p.split.leader = false, false
	}
	p.layout()
}

// closeEditor ends vim (it is asked to save and quit first). With wait
// false it happens in the background.
func (p *problemView) closeEditor(wait bool) {
	if p.split == nil || p.split.pane == nil {
		return
	}
	pn := p.split.pane
	p.split.pane, p.split.shown = nil, false
	if wait {
		pn.Close()
	} else {
		go pn.Close()
	}
}

func (p *problemView) paneUpdate(msg paneMsg) tea.Cmd {
	if p.split == nil || p.split.pane != msg.pane {
		return nil
	}
	if exited, err := msg.pane.Exited(); exited {
		p.split.pane = nil
		p.hideSplit()
		name := p.m.o.Backend.DisplayPath(msg.pane.Path)
		if err != nil && !strings.Contains(err.Error(), "signal") {
			return p.m.setFlash("The editor exited: "+err.Error(), true)
		}
		return p.m.setFlash("Closed the editor · "+name+" · r to run, s to submit", false)
	}
	return waitPane(msg.pane)
}

// layout sizes the statement, the editor pane and the result strip.
func (p *problemView) layout() {
	defer p.renderAsk()
	w, h := p.w-p.askColumn(), p.h
	if !p.splitShown() {
		p.vp.Width = w - 4
		p.vp.Height = max(h-5, 3) // and the tab row
		if p.verdict != nil {
			p.verdict.resize(w, h)
		}
		p.rerender()
		return
	}
	s := p.split
	s.rows = max(h-2, 6) // between the title line and the status line
	s.stacked = w < splitMinWidth
	if s.stacked {
		s.lw, s.rw = w, w
	} else {
		s.lw = w * s.ratio / 100
		s.rw = w - s.lw
	}
	s.stripH = 0
	if s.result && p.verdict != nil {
		s.stripH = min(max(s.rows*45/100, 8), s.rows-6)
	}
	s.edCols, s.edRows = max(s.rw-2, 4), max(s.rows-s.stripH-2, 2)
	p.vp.Width = max(s.lw-4, 10)
	p.vp.Height = max(s.rows-3, 3) // the box and the tab row
	if s.pane != nil {
		s.pane.Resize(s.edCols, s.edRows)
	}
	if p.verdict != nil {
		p.verdict.split = true
		p.verdict.resize(s.rw+6, s.stripH+2)
	}
	p.rerender()
}

func (p *problemView) rerender() {
	if p.q != nil && p.renderedW != p.vp.Width {
		p.render()
	}
}

// editorKey handles a key while the editor has focus.
func (p *problemView) editorKey(msg tea.KeyMsg) tea.Cmd {
	s := p.split
	k := msg.String()
	if !s.leader {
		if k == leaderKey {
			s.leader = true
			return nil
		}
		s.pane.Key(msg)
		return nil
	}
	s.leader = false
	switch k {
	case "tab", "h", "left", "w", "ctrl+w":
		s.focus = focusStatement
		p.layout()
	case "r":
		return p.saveThen(leetcode.KindRun)
	case "s":
		return p.saveThen(leetcode.KindSubmit)
	case "v":
		return p.openViz()
	case "a":
		return p.openAsk()
	case "x":
		s.result = false
		p.layout()
	case "q":
		p.hideSplit()
	case "<", ">":
		p.resizeSplit(k)
	case "?":
		p.m.showHelp = true
	case leaderKey:
		s.pane.Key(msg)
	default:
		s.pane.Type("\x1c")
		s.pane.Key(msg)
	}
	return nil
}

// statementKey handles split-only keys while the statement has focus; ok
// is false for keys the problem view handles as usual.
func (p *problemView) statementKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	s := p.split
	switch k := msg.String(); k {
	case "tab", "e":
		if s.pane == nil {
			return p.openSplit(), true
		}
		s.focus = focusEditor
		p.layout()
		return nil, true
	case "q", "esc":
		p.hideSplit()
		return nil, true
	case "<", ">":
		p.resizeSplit(k)
		return nil, true
	case "x":
		s.result = false
		p.layout()
		return nil, true
	case "J", "K":
		if s.result && p.verdict != nil {
			t := tea.KeyDown
			if k == "K" {
				t = tea.KeyUp
			}
			return p.verdict.handleKey(tea.KeyMsg{Type: t}), true
		}
		return nil, true
	case "r":
		return p.saveThen(leetcode.KindRun), true
	case "s":
		return p.saveThen(leetcode.KindSubmit), true
	case "v":
		return p.openViz(), true
	case leaderKey:
		return nil, true
	}
	return nil, false
}

func (p *problemView) resizeSplit(k string) {
	if k == "<" {
		p.split.ratio = max(p.split.ratio-5, 25)
	} else {
		p.split.ratio = min(p.split.ratio+5, 70)
	}
	p.layout()
}

// saveThen asks vim to save (it waits until it has), then runs or submits
// the file. Other editors are not asked: what is on disk is judged.
func (p *problemView) saveThen(kind leetcode.Kind) tea.Cmd {
	pn := (*editor.Pane)(nil)
	if p.split != nil {
		pn = p.split.pane
	}
	if pn == nil {
		return p.judge(kind)
	}
	return func() tea.Msg {
		asked, err := pn.Save(3 * time.Second)
		return savedMsg{kind: kind, asked: asked, err: err}
	}
}

func (p *problemView) judge(kind leetcode.Kind) tea.Cmd {
	if kind == leetcode.KindSubmit {
		return p.submit()
	}
	return p.run()
}

func (p *problemView) savedUpdate(msg savedMsg) tea.Cmd {
	if msg.err != nil {
		return p.m.setFlash(msg.err.Error(), true)
	}
	cmd := p.judge(msg.kind)
	if !msg.asked {
		return tea.Batch(cmd, p.m.setFlash("Judging the file as saved: save in your editor first", false))
	}
	return cmd
}

// showVerdict puts the result in the strip (split) or a card (otherwise).
func (p *problemView) showVerdict() {
	if p.splitShown() {
		p.split.result = true
		p.layout()
		return
	}
	p.verdict.resize(p.w, p.h)
	p.modal = modalVerdict
}

// splitBody draws the split screen below the title line.
func (p *problemView) splitBody(content string) string {
	st := p.m.st
	s := p.split
	border := func(f focusPane) lipgloss.Style {
		b := st.Pane
		if s.focus == f {
			b = b.BorderForeground(st.T.Accent)
		}
		return b
	}
	left := border(focusStatement).Width(s.lw - 2).Height(s.rows - 2).Render(content)
	var screen string
	if s.pane != nil {
		screen = strings.Join(s.pane.Lines(s.focus == focusEditor), "\n")
	}
	if p.askReplaces() && !s.stacked {
		left = p.askBordered(s.lw, s.rows)
	}
	right := border(focusEditor).Padding(0).Width(s.edCols).Height(s.edRows).Render(screen)
	if s.stripH > 0 && p.verdict != nil {
		strip := lipgloss.Place(s.rw, s.stripH, lipgloss.Center, lipgloss.Top, p.verdict.view())
		right = lipgloss.JoinVertical(lipgloss.Left, right, strip)
	}
	switch {
	case s.stacked && p.ask.open:
		return p.askBordered(p.w, s.rows)
	case s.stacked && s.focus == focusEditor:
		return right
	case s.stacked:
		return left
	}
	if aw := p.askColumn(); aw > 0 {
		return lipgloss.JoinHorizontal(lipgloss.Top, left, right, p.askBordered(aw, s.rows))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

// splitStatus is the status line in the split view.
func (p *problemView) splitStatus() string {
	st := p.m.st
	s := p.split
	l := leetcode.LangBySlug(p.lang)
	file := p.m.o.Backend.DisplayPath(p.m.o.Backend.SolutionPath(p.slug, p.lang))
	where := "editor"
	if s.focus == focusStatement {
		where = "statement"
	}
	left := st.Accent.Render(l.Name) + st.Faint.Render(" · ") + st.Text.Render(file) + st.Faint.Render(" · ") + st.Muted.Render("focus: "+where)
	right := ""
	if s.leader {
		right = st.Key.Render(leaderKey) + st.Muted.Render(" … tab statement · r run · s submit · x close result · q hide")
	}
	return fitLine(left, right, p.w-2)
}

func fitLine(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ansi.Truncate(left+" "+right, w, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}

// editorSpec is the editor command and the environment it runs in.
func (m *Model) editorSpec() (argv, env []string, err error) {
	fields := strings.Fields(m.o.Backend.Editor(m.o.Env))
	if len(fields) == 0 {
		fields = []string{"vim"}
	}
	bin, err := exec.LookPath(fields[0])
	if err != nil {
		return nil, nil, fmt.Errorf("editor %q not found on PATH", fields[0])
	}
	env = os.Environ()
	for _, kv := range m.o.Env {
		if strings.HasPrefix(kv, "LANG=") || strings.HasPrefix(kv, "LC_") || strings.HasPrefix(kv, "COLORTERM=") {
			env = append(env, kv)
		}
	}
	return append([]string{bin}, fields[1:]...), env, nil
}
