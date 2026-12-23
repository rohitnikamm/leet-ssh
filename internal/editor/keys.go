package editor

import (
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
)

// keyBytes is what a terminal sends for keys that do not depend on the
// terminal's modes: text, control characters, alt+ prefixes.
func keyBytes(k tea.KeyMsg) ([]byte, bool) {
	var b []byte
	if k.Alt {
		b = append(b, 0x1b)
	}
	switch {
	case k.Type == tea.KeyRunes:
		for _, r := range k.Runes {
			b = utf8.AppendRune(b, r)
		}
		return b, true
	case k.Type == tea.KeySpace:
		return append(b, ' '), true
	case k.Type >= 0 && k.Type < 32, k.Type == 127:
		// Bubble Tea's control keys are the control characters themselves
		// (ctrl+a is 1, tab 9, enter 13, esc 27, backspace 127).
		return append(b, byte(k.Type)), true
	}
	return nil, false
}

var special = map[tea.KeyType]uv.KeyPressEvent{
	tea.KeyUp:       {Code: uv.KeyUp},
	tea.KeyDown:     {Code: uv.KeyDown},
	tea.KeyLeft:     {Code: uv.KeyLeft},
	tea.KeyRight:    {Code: uv.KeyRight},
	tea.KeyHome:     {Code: uv.KeyHome},
	tea.KeyEnd:      {Code: uv.KeyEnd},
	tea.KeyPgUp:     {Code: uv.KeyPgUp},
	tea.KeyPgDown:   {Code: uv.KeyPgDown},
	tea.KeyDelete:   {Code: uv.KeyDelete},
	tea.KeyInsert:   {Code: uv.KeyInsert},
	tea.KeyShiftTab: {Code: uv.KeyTab, Mod: uv.ModShift},

	tea.KeyShiftUp: {Code: uv.KeyUp, Mod: uv.ModShift}, tea.KeyShiftDown: {Code: uv.KeyDown, Mod: uv.ModShift},
	tea.KeyShiftLeft: {Code: uv.KeyLeft, Mod: uv.ModShift}, tea.KeyShiftRight: {Code: uv.KeyRight, Mod: uv.ModShift},
	tea.KeyCtrlUp: {Code: uv.KeyUp, Mod: uv.ModCtrl}, tea.KeyCtrlDown: {Code: uv.KeyDown, Mod: uv.ModCtrl},
	tea.KeyCtrlLeft: {Code: uv.KeyLeft, Mod: uv.ModCtrl}, tea.KeyCtrlRight: {Code: uv.KeyRight, Mod: uv.ModCtrl},
	tea.KeyCtrlShiftUp: {Code: uv.KeyUp, Mod: uv.ModCtrl | uv.ModShift}, tea.KeyCtrlShiftDown: {Code: uv.KeyDown, Mod: uv.ModCtrl | uv.ModShift},
	tea.KeyCtrlShiftLeft: {Code: uv.KeyLeft, Mod: uv.ModCtrl | uv.ModShift}, tea.KeyCtrlShiftRight: {Code: uv.KeyRight, Mod: uv.ModCtrl | uv.ModShift},
	tea.KeyShiftHome: {Code: uv.KeyHome, Mod: uv.ModShift}, tea.KeyShiftEnd: {Code: uv.KeyEnd, Mod: uv.ModShift},
	tea.KeyCtrlHome: {Code: uv.KeyHome, Mod: uv.ModCtrl}, tea.KeyCtrlEnd: {Code: uv.KeyEnd, Mod: uv.ModCtrl},
	tea.KeyCtrlPgUp: {Code: uv.KeyPgUp, Mod: uv.ModCtrl}, tea.KeyCtrlPgDown: {Code: uv.KeyPgDown, Mod: uv.ModCtrl},

	tea.KeyF1: {Code: uv.KeyF1}, tea.KeyF2: {Code: uv.KeyF2}, tea.KeyF3: {Code: uv.KeyF3}, tea.KeyF4: {Code: uv.KeyF4},
	tea.KeyF5: {Code: uv.KeyF5}, tea.KeyF6: {Code: uv.KeyF6}, tea.KeyF7: {Code: uv.KeyF7}, tea.KeyF8: {Code: uv.KeyF8},
	tea.KeyF9: {Code: uv.KeyF9}, tea.KeyF10: {Code: uv.KeyF10}, tea.KeyF11: {Code: uv.KeyF11}, tea.KeyF12: {Code: uv.KeyF12},
}

// uvKey is a key whose bytes depend on the program's modes (arrows in
// application cursor mode, for one); the emulator encodes it.
func uvKey(k tea.KeyMsg) (uv.KeyPressEvent, bool) {
	ev, ok := special[k.Type]
	if ok && k.Alt {
		ev.Mod |= uv.ModAlt
	}
	return ev, ok
}
