package editor

import (
	"reflect"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Code is a key on the keyboard, apart from its modifiers.
type Code int

const (
	CodeNone  Code = iota
	CodeRune       // Rune, typed (with Ctrl or Alt, a shortcut)
	CodeText       // Text typed in one go (several runes)
	CodePaste      // Text pasted (bracketed paste)
	CodeEnter
	CodeTab
	CodeBackspace
	CodeDelete
	CodeEsc
	CodeUp
	CodeDown
	CodeLeft
	CodeRight
	CodeHome
	CodeEnd
	CodePgUp
	CodePgDown
	CodeInsert
)

// Key is a key press, the same whichever way the terminal encoded it:
// legacy bytes (Terminal.app), xterm's modifyOtherKeys or the kitty
// keyboard protocol (Ghostty, kitty, WezTerm).
type Key struct {
	Code             Code
	Rune             rune
	Text             string
	Shift, Ctrl, Alt bool
	Super            bool
	Legacy           bool // came as a legacy byte (^A), not a kitty sequence
}

// String names the key the way Bubble Tea does: "ctrl+shift+z", "alt+left".
func (k Key) String() string {
	var b strings.Builder
	if k.Ctrl {
		b.WriteString("ctrl+")
	}
	if k.Alt {
		b.WriteString("alt+")
	}
	if k.Shift {
		b.WriteString("shift+")
	}
	if k.Super {
		b.WriteString("super+")
	}
	switch k.Code {
	case CodeRune:
		if k.Rune == ' ' {
			b.WriteString("space")
		} else {
			b.WriteRune(k.Rune)
		}
	case CodeText:
		b.WriteString(k.Text)
	case CodePaste:
		b.WriteString("[" + k.Text + "]")
	default:
		b.WriteString(codeNames[k.Code])
	}
	return b.String()
}

var codeNames = map[Code]string{
	CodeEnter: "enter", CodeTab: "tab", CodeBackspace: "backspace", CodeDelete: "delete", CodeEsc: "esc",
	CodeUp: "up", CodeDown: "down", CodeLeft: "left", CodeRight: "right", CodeHome: "home", CodeEnd: "end",
	CodePgUp: "pgup", CodePgDown: "pgdown", CodeInsert: "insert",
}

type teaKey struct {
	code             Code
	shift, ctrl, alt bool
}

var teaKeys = map[tea.KeyType]teaKey{
	tea.KeyEnter: {code: CodeEnter}, tea.KeyCtrlJ: {code: CodeEnter},
	tea.KeyTab: {code: CodeTab}, tea.KeyShiftTab: {code: CodeTab, shift: true},
	tea.KeyBackspace: {code: CodeBackspace}, tea.KeyCtrlH: {code: CodeBackspace, ctrl: true},
	tea.KeyDelete: {code: CodeDelete}, tea.KeyEsc: {code: CodeEsc}, tea.KeyInsert: {code: CodeInsert},

	tea.KeyUp: {code: CodeUp}, tea.KeyDown: {code: CodeDown}, tea.KeyLeft: {code: CodeLeft}, tea.KeyRight: {code: CodeRight},
	tea.KeyShiftUp: {code: CodeUp, shift: true}, tea.KeyShiftDown: {code: CodeDown, shift: true},
	tea.KeyShiftLeft: {code: CodeLeft, shift: true}, tea.KeyShiftRight: {code: CodeRight, shift: true},
	tea.KeyCtrlUp: {code: CodeUp, ctrl: true}, tea.KeyCtrlDown: {code: CodeDown, ctrl: true},
	tea.KeyCtrlLeft: {code: CodeLeft, ctrl: true}, tea.KeyCtrlRight: {code: CodeRight, ctrl: true},
	tea.KeyCtrlShiftUp: {code: CodeUp, ctrl: true, shift: true}, tea.KeyCtrlShiftDown: {code: CodeDown, ctrl: true, shift: true},
	tea.KeyCtrlShiftLeft: {code: CodeLeft, ctrl: true, shift: true}, tea.KeyCtrlShiftRight: {code: CodeRight, ctrl: true, shift: true},

	tea.KeyHome: {code: CodeHome}, tea.KeyEnd: {code: CodeEnd},
	tea.KeyShiftHome: {code: CodeHome, shift: true}, tea.KeyShiftEnd: {code: CodeEnd, shift: true},
	tea.KeyCtrlHome: {code: CodeHome, ctrl: true}, tea.KeyCtrlEnd: {code: CodeEnd, ctrl: true},
	tea.KeyCtrlShiftHome: {code: CodeHome, ctrl: true, shift: true}, tea.KeyCtrlShiftEnd: {code: CodeEnd, ctrl: true, shift: true},
	tea.KeyPgUp: {code: CodePgUp}, tea.KeyPgDown: {code: CodePgDown},
	tea.KeyCtrlPgUp: {code: CodePgUp, ctrl: true}, tea.KeyCtrlPgDown: {code: CodePgDown, ctrl: true},
}

// FromTea is a Bubble Tea key press as a Key.
func FromTea(m tea.KeyMsg) Key {
	k := Key{Alt: m.Alt, Legacy: true}
	switch {
	case m.Type == tea.KeyRunes:
		switch {
		case m.Paste:
			k.Code, k.Text = CodePaste, string(m.Runes)
		case len(m.Runes) == 1:
			k.Code, k.Rune = CodeRune, m.Runes[0]
		default:
			k.Code, k.Text = CodeText, string(m.Runes)
		}
		return k
	case m.Type == tea.KeySpace:
		k.Code, k.Rune = CodeRune, ' '
		return k
	}
	if t, ok := teaKeys[m.Type]; ok {
		k.Code, k.Shift, k.Ctrl = t.code, t.shift, t.ctrl
		k.Alt = k.Alt || t.alt
		return k
	}
	switch m.Type {
	case tea.KeyCtrlAt:
		return Key{Code: CodeRune, Rune: ' ', Ctrl: true, Alt: m.Alt, Legacy: true}
	case tea.KeyCtrlBackslash:
		return Key{Code: CodeRune, Rune: '\\', Ctrl: true, Alt: m.Alt, Legacy: true}
	case tea.KeyCtrlCloseBracket:
		return Key{Code: CodeRune, Rune: ']', Ctrl: true, Alt: m.Alt, Legacy: true}
	case tea.KeyCtrlCaret:
		return Key{Code: CodeRune, Rune: '^', Ctrl: true, Alt: m.Alt, Legacy: true}
	case tea.KeyCtrlUnderscore:
		// ctrl+/ in every terminal that sends one byte for it.
		return Key{Code: CodeRune, Rune: '/', Ctrl: true, Alt: m.Alt, Legacy: true}
	}
	if m.Type >= tea.KeyCtrlA && m.Type <= tea.KeyCtrlZ {
		return Key{Code: CodeRune, Rune: rune('a' + int(m.Type) - int(tea.KeyCtrlA)), Ctrl: true, Alt: m.Alt, Legacy: true}
	}
	return Key{}
}

// Tea is the key as Bubble Tea would have delivered it from legacy bytes,
// when it has such a form (ctrl+shift+z and shift+enter do not).
func (k Key) Tea() (tea.KeyMsg, bool) {
	if k.Super {
		return tea.KeyMsg{}, false
	}
	switch k.Code {
	case CodeRune:
		if k.Ctrl {
			if k.Shift {
				return tea.KeyMsg{}, false
			}
			r := k.Rune
			switch {
			case r >= 'a' && r <= 'z':
				return tea.KeyMsg{Type: tea.KeyCtrlA + tea.KeyType(r-'a'), Alt: k.Alt}, true
			case r == '\\':
				return tea.KeyMsg{Type: tea.KeyCtrlBackslash, Alt: k.Alt}, true
			case r == '/' || r == '_':
				return tea.KeyMsg{Type: tea.KeyCtrlUnderscore, Alt: k.Alt}, true
			case r == ']':
				return tea.KeyMsg{Type: tea.KeyCtrlCloseBracket, Alt: k.Alt}, true
			case r == ' ' || r == '@':
				return tea.KeyMsg{Type: tea.KeyCtrlAt, Alt: k.Alt}, true
			}
			return tea.KeyMsg{}, false
		}
		if k.Rune == ' ' {
			return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}, Alt: k.Alt}, true
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{k.Rune}, Alt: k.Alt}, true
	case CodeText:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k.Text), Alt: k.Alt}, true
	case CodePaste:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k.Text), Paste: true}, true
	case CodeEsc:
		if k.Ctrl || k.Shift {
			return tea.KeyMsg{}, false
		}
		return tea.KeyMsg{Type: tea.KeyEsc, Alt: k.Alt}, true
	case CodeEnter:
		if k.Ctrl || k.Shift {
			return tea.KeyMsg{}, false
		}
		return tea.KeyMsg{Type: tea.KeyEnter, Alt: k.Alt}, true
	case CodeBackspace:
		if k.Shift {
			return tea.KeyMsg{}, false
		}
		if k.Ctrl {
			return tea.KeyMsg{Type: tea.KeyCtrlH, Alt: k.Alt}, true
		}
		return tea.KeyMsg{Type: tea.KeyBackspace, Alt: k.Alt}, true
	}
	for t, v := range teaKeys {
		if v.code == k.Code && v.shift == k.Shift && v.ctrl == k.Ctrl && t != tea.KeyCtrlJ && t != tea.KeyCtrlH {
			return tea.KeyMsg{Type: t, Alt: k.Alt || v.alt}, true
		}
	}
	return tea.KeyMsg{}, false
}

// DecodeCSI reads a key from a CSI sequence Bubble Tea v1 does not know:
// the kitty keyboard protocol's CSI code;mods u, xterm's modifyOtherKeys
// CSI 27;mods;code ~, and modified arrows and editing keys it has no
// name for (CSI 1;10D, CSI 5;2~).
func DecodeCSI(seq []byte) (Key, bool) {
	s := string(seq)
	if !strings.HasPrefix(s, "\x1b[") || len(s) < 3 {
		return Key{}, false
	}
	body, final := s[2:len(s)-1], s[len(s)-1]
	if strings.ContainsAny(body, "?<>=") {
		return Key{}, false
	}
	params := strings.Split(body, ";")
	num := func(i, def int) int {
		if i >= len(params) {
			return def
		}
		p := params[i]
		if j := strings.IndexByte(p, ':'); j >= 0 {
			p = p[:j] // kitty sub-fields: shifted key, event type
		}
		if p == "" {
			return def
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return -1
		}
		return n
	}
	event := func(i int) int { // kitty: 1 press, 2 repeat, 3 release
		if i >= len(params) {
			return 1
		}
		if j := strings.IndexByte(params[i], ':'); j >= 0 {
			if n, err := strconv.Atoi(params[i][j+1:]); err == nil {
				return n
			}
		}
		return 1
	}
	var k Key
	mods := 1
	switch final {
	case 'u':
		code := num(0, -1)
		mods = num(1, 1)
		if code < 0 || mods < 1 || event(1) == 3 {
			return Key{}, false
		}
		k = keyOfCode(code)
		if len(params) > 2 && params[2] != "" && k.Code == CodeRune && mods&^(1|64|128) == 0 {
			// The text the key produced, when it differs (shifted).
			var b strings.Builder
			for _, cp := range strings.Split(params[2], ":") {
				if n, err := strconv.Atoi(cp); err == nil {
					b.WriteRune(rune(n))
				}
			}
			if t := []rune(b.String()); len(t) == 1 {
				k.Rune = t[0]
				mods &^= 1 // the shift is in the rune
			}
		}
	case '~':
		n := num(0, -1)
		if n == 27 { // modifyOtherKeys: CSI 27;mods;code~
			mods = num(1, 1)
			code := num(2, -1)
			if code < 0 {
				return Key{}, false
			}
			k = keyOfCode(code)
			break
		}
		mods = num(1, 1)
		if event(1) == 3 {
			return Key{}, false
		}
		switch n {
		case 2:
			k.Code = CodeInsert
		case 3:
			k.Code = CodeDelete
		case 1, 7:
			k.Code = CodeHome
		case 4, 8:
			k.Code = CodeEnd
		case 5:
			k.Code = CodePgUp
		case 6:
			k.Code = CodePgDown
		default:
			return Key{}, false
		}
	case 'A', 'B', 'C', 'D', 'H', 'F':
		mods = num(1, 1)
		if event(1) == 3 {
			return Key{}, false
		}
		k.Code = map[byte]Code{'A': CodeUp, 'B': CodeDown, 'C': CodeRight, 'D': CodeLeft, 'H': CodeHome, 'F': CodeEnd}[final]
	default:
		return Key{}, false
	}
	if k.Code == CodeNone || mods < 1 {
		return Key{}, false
	}
	m := mods - 1
	k.Shift = k.Shift || m&1 != 0
	k.Alt = m&2 != 0 || m&32 != 0 // alt, or meta
	k.Ctrl = m&4 != 0
	if final == 'u' {
		k.Super = m&8 != 0
	} else if m&8 != 0 {
		k.Alt = true // xterm's meta (Terminal.app's ⇧⌥←: CSI 1;10D)
	}
	if k.Code == CodeRune && k.Ctrl && k.Rune >= 'A' && k.Rune <= 'Z' {
		// modifyOtherKeys sends ctrl+shift+z as ctrl with a Z.
		k.Rune += 'a' - 'A'
		k.Shift = true
	}
	if k.Code == CodeRune && k.Shift && !k.Ctrl && !k.Alt && !k.Super {
		// shift+a with no text field: the shifted letter.
		if k.Rune >= 'a' && k.Rune <= 'z' {
			k.Rune -= 'a' - 'A'
			k.Shift = false
		}
	}
	return k, true
}

// keyOfCode is the key for a kitty / modifyOtherKeys key code.
func keyOfCode(code int) Key {
	switch code {
	case 13, 57414: // enter, keypad enter
		return Key{Code: CodeEnter}
	case 9:
		return Key{Code: CodeTab}
	case 27:
		return Key{Code: CodeEsc}
	case 127, 8:
		return Key{Code: CodeBackspace}
	case 57399, 57400, 57401, 57402, 57403, 57404, 57405, 57406, 57407, 57408:
		return Key{Code: CodeRune, Rune: rune('0' + code - 57399)}
	}
	if code >= 57344 && code <= 63743 {
		return Key{} // private-use: modifier keys alone, media keys
	}
	if code < 32 {
		return Key{}
	}
	return Key{Code: CodeRune, Rune: rune(code)}
}

// KeyOf is a message as a key press: Bubble Tea's own key messages, and
// the CSI sequences it passes on unread (kitty, modifyOtherKeys).
func KeyOf(msg tea.Msg) (Key, bool) {
	switch m := msg.(type) {
	case tea.KeyMsg:
		k := FromTea(m)
		return k, k.Code != CodeNone
	}
	if b, ok := UnknownCSI(msg); ok {
		return DecodeCSI(b)
	}
	return Key{}, false
}

// UnknownCSI is the bytes of a CSI sequence Bubble Tea v1 did not
// recognise (its unexported unknownCSISequenceMsg).
func UnknownCSI(msg tea.Msg) ([]byte, bool) {
	if msg == nil {
		return nil, false
	}
	v := reflect.ValueOf(msg)
	t := v.Type()
	if t.Kind() != reflect.Slice || t.Elem().Kind() != reflect.Uint8 || t.Name() != "unknownCSISequenceMsg" || t.PkgPath() != "github.com/charmbracelet/bubbletea" {
		return nil, false
	}
	return v.Bytes(), true
}
