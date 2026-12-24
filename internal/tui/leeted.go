package tui

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/editor"
)

// leet's own editor in the split view (and full screen for E): drawn by
// leet in the theme's colours, the mouse leet's, saved before every run.

// leetEditor reports whether e and E use leet's own editor.
func (m *Model) leetEditor() bool { return m.o.Backend.Editor(m.o.Env) == app.LeetEditor }

// editorPalette is the theme's colours for code.
func (m *Model) editorPalette() editor.Palette {
	st := m.st
	t := st.T
	h := st.Hex
	text, muted, faint := h(t.Text), h(t.Muted), h(t.Faint)
	accent, accent2 := h(t.Accent), h(t.Accent2)
	hl := h(t.Highlight)
	bg := ""
	if m.paintsBase() {
		bg = t.Base
	}
	return editor.Palette{
		Bg:   bg,
		Text: text, Muted: muted, Faint: faint,
		Keyword: accent2, Type: h(t.Easy), Func: accent, String: h(t.Medium), Number: h(t.Hard),
		Comment: muted, Const: h(t.Hard), Op: mix(text, muted, 0.35), Punct: mix(text, muted, 0.55),
		Self: accent2, Deco: accent, Preproc: accent2,
		LineNo: mix(faint, muted, 0.55), LineNoCur: accent,
		CurLine:   hl,
		Selection: mix(hl, accent2, 0.38),
		Match:     mix(hl, h(t.Medium), 0.32), MatchCur: h(t.Medium), MatchCurText: h(t.OnAccent),
		Bracket: mix(hl, accent, 0.45),
		Cursor:  accent, CursorOn: h(t.OnAccent), CursorIdle: mix(hl, muted, 0.5),
		Key: accent, Accent: accent, Good: h(t.Good), Warn: h(t.Medium),
	}
}

// lookKey changes when the editor's colours would.
func (m *Model) lookKey() string {
	d := "light"
	if m.st.Dark() {
		d = "dark"
	}
	return m.st.T.Name + d + m.o.Renderer.ColorProfile().Name() + m.background
}

// openLeetEditor opens leet's editor on path. If the session drops it
// saves (Close keeps a newer file on disk and puts yours beside it); stop
// lets go of that once the editor is closed.
func (m *Model) openLeetEditor(path, lang string) (*editor.Editor, func() bool, error) {
	if m.clip == nil {
		m.clip = &editor.Clipboard{}
	}
	ed, err := editor.Open(path, editor.Options{
		Lang: lang, Palette: m.editorPalette(), Profile: m.o.Renderer.ColorProfile(),
		Clipboard: m.clip, Copy: m.copyOSC52, Now: m.o.Now,
	})
	if err != nil {
		return nil, nil, err
	}
	stop := func() bool { return false }
	if ctx := m.ctx; ctx != nil {
		stop = context.AfterFunc(ctx, func() { _ = ed.Close() })
	}
	return ed, stop, nil
}

// copyOSC52 puts text on the system clipboard of the terminal leet is
// drawn in (Ghostty, kitty, iTerm2, WezTerm; Terminal.app ignores it, and
// the editor's own clipboard still has it).
func (m *Model) copyOSC52(text string) {
	if m.o.Send == nil || len(text) > 1<<20 {
		return
	}
	m.o.Send([]byte("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"))
}

// edSaveErr says what a failed save before a run means.
func (p *problemView) edSaveErr(err error) tea.Cmd {
	if errors.Is(err, editor.ErrConflict) {
		if s := p.split; s != nil {
			s.shown, s.focus = true, focusEditor
			p.layout()
		}
		return p.m.setFlash("The file changed on disk: in the editor, y keeps yours, r loads it", true)
	}
	return p.m.setFlash("Could not save: "+err.Error(), true)
}

// editorReload has leet's editor look at its file now that leet wrote
// it: unchanged, it loads it; with your edits, it asks.
func (p *problemView) editorReload() {
	if p.split != nil && p.split.ed != nil {
		p.split.ed.Check()
	}
}

// saveEditor saves leet's editor if it is open; nil means the file on
// disk is the editor's text.
func (p *problemView) saveEditor() error {
	if p.split == nil || p.split.ed == nil {
		return nil
	}
	return p.split.ed.Save()
}

// editorHits notes the editor's text for the mouse (place, drag, double
// and triple click) and the wheel, at (x, y) in the problem view.
func (p *problemView) editorHits(x, y int) {
	s := p.split
	ed := s.ed
	if ed == nil || !p.m.mouse {
		return
	}
	if !s.stacked && s.focus == focusEditor {
		// A click in the statement moves there.
		p.hits.click(0, 1, s.lw, s.rows, func() tea.Cmd {
			s.focus = focusStatement
			p.layout()
			return nil
		})
	}
	p.hits.dragArea(x, y, s.edCols, s.edRows, "editor", func(ev dragEv) tea.Cmd {
		switch ev.kind {
		case dragPress:
			ed.Mouse(editor.MousePress, ev.x, ev.y, ev.shift)
		case dragMove:
			ed.Mouse(editor.MouseDrag, ev.x, ev.y, ev.shift)
		case dragRelease:
			ed.Mouse(editor.MouseRelease, ev.x, ev.y, ev.shift)
			if s.focus != focusEditor {
				s.focus = focusEditor
				p.layout()
			}
		case dragCancel:
			ed.CancelMouse()
		}
		return nil
	})
	p.hits.wheel(x, y, s.edCols, s.edRows, func(d int) tea.Cmd {
		ed.Scroll(2 * d)
		return nil
	})
}

// Keys from the kitty keyboard protocol. Bubble Tea v1 reads only legacy
// bytes, where ctrl+a and Ghostty's ⌘← are both ^A and ctrl+shift+z is
// ctrl+z. While leet's editor has focus leet asks a terminal that speaks
// the protocol for it (CSI > 1 u, "disambiguate"); every key it then
// sends with ctrl or alt, and esc, comes as CSI code;mods u, which
// Bubble Tea passes on unread and extKey decodes. Plain typing, enter,
// tab and backspace stay as they were. Leaving the editor pops it again,
// so the rest of leet sees what it always has; the alternate screen keeps
// its own stack, so quitting leaves the shell as it was.

type kittyState struct {
	asked, yes bool // asked the terminal (CSI ? u); it answered
	on         bool // pushed: keys come as CSI u
}

// syncKitty pushes or pops the kitty keyboard mode to match whether
// leet's editor has the keys.
func (m *Model) syncKitty() {
	if m.o.Send == nil {
		return
	}
	var ed *editor.Editor
	if m.prob != nil && m.prob.split != nil {
		ed = m.prob.split.ed
	}
	want := ed != nil && m.prob.editorFocused()
	switch {
	case want && !m.kitty.asked:
		m.kitty.asked = true
		m.o.Send([]byte("\x1b[?u")) // a terminal without it says nothing
	case want && m.kitty.yes && !m.kitty.on:
		m.kitty.on = true
		m.o.Send([]byte("\x1b[>1u"))
		ed.SetKitty(true)
	case !want && m.kitty.on:
		m.kitty.on = false
		m.o.Send([]byte("\x1b[<u"))
		if ed != nil {
			ed.SetKitty(false)
		}
	}
}

// extKey is a CSI sequence Bubble Tea v1 did not read: a key from the
// kitty protocol or modifyOtherKeys, or the terminal's answer to CSI ? u.
func (m *Model) extKey(b []byte) tea.Cmd {
	if s := string(b); strings.HasPrefix(s, "\x1b[?") && strings.HasSuffix(s, "u") {
		m.kitty.yes = true // CSI ? flags u: it speaks the protocol
		return nil
	}
	k, ok := editor.DecodeCSI(b)
	if !ok {
		return nil
	}
	p := m.prob
	overlay := m.showHelp || m.confirm != nil || m.rater != nil || m.panel != nil
	if p != nil && p.editorFocused() && !overlay && p.split.ed != nil {
		return p.editorExtKey(k)
	}
	if km, ok := k.Tea(); ok {
		return m.handleKey(km) // as the usual key everywhere else
	}
	return nil
}

// editorExtKey gives leet's editor a decoded key as it is (a real ctrl+a
// is not ⌘←), keeping ctrl+\ and what follows it leet's.
func (p *problemView) editorExtKey(k editor.Key) tea.Cmd {
	s := p.split
	if s.leader || k.Ctrl && !k.Alt && k.Code == editor.CodeRune && k.Rune == '\\' {
		if km, ok := k.Tea(); ok {
			return p.editorKey(km)
		}
		s.leader = false
		return nil
	}
	return s.ed.Key(k)
}
