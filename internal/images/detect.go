package images

import (
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/input"
	xterm "github.com/charmbracelet/x/term"
)

// Protocol is how a terminal draws images.
type Protocol int

// Blocks (half-block characters) work everywhere; the others are crisp.
const (
	Blocks Protocol = iota
	Kitty           // kitty graphics with Unicode placeholders: kitty, Ghostty
	ITerm2          // iTerm2 inline images: iTerm2, WezTerm
	Sixel
	Off // no images, just the alt text
)

func (p Protocol) String() string {
	return [...]string{"blocks", "kitty", "iterm2", "sixel", "off"}[p]
}

// ParseProtocol reads config.toml's images value; ok is false for "auto" or "".
func ParseProtocol(s string) (Protocol, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "blocks", "halfblocks", "half-blocks":
		return Blocks, true
	case "kitty":
		return Kitty, true
	case "iterm2", "iterm":
		return ITerm2, true
	case "sixel":
		return Sixel, true
	case "off", "none", "no":
		return Off, true
	}
	return Blocks, false
}

// Reply is what the terminal said to Query.
type Reply struct {
	Answered bool   // it answered the device attributes query
	Version  string // XTVERSION: "ghostty 1.2.0", "iTerm2 3.5.10", "WezTerm 2024…", "kitty(0.39.1)"
	Sixel    bool   // device attributes include 4 (sixel)
	CellW    int    // pixels per cell, from CSI 16 t
	CellH    int
}

// Queries: terminal version, the cell size in pixels, then primary device
// attributes, which every terminal answers, so the reply ends there. All
// three are plain CSI sequences, which terminals that do not know them
// (Terminal.app ignores the first two) swallow without drawing anything. No
// kitty graphics probe (an APC string): the version reply already names the
// terminals that get kitty graphics, and a terminal that does not parse APC
// would print it.
const queries = "\x1b[>0q" + "\x1b[16t" + "\x1b[c"

// Query asks the terminal at in/out what it can do. in must be in raw mode.
// Reading stops at the device attributes reply or after timeout; the reader
// is cancelled, so it does not swallow later keystrokes.
func Query(in io.Reader, out io.Writer, timeout time.Duration) Reply {
	rd, err := input.NewReader(in, "", 0)
	if err != nil {
		return Reply{}
	}
	defer rd.Close()
	if _, err := io.WriteString(out, queries); err != nil {
		return Reply{}
	}
	var mu sync.Mutex
	var r Reply
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			events, err := rd.ReadEvents()
			if err != nil {
				return
			}
			mu.Lock()
			for _, e := range events {
				switch e := e.(type) {
				case input.TerminalVersionEvent:
					r.Version = string(e)
				case input.WindowOpEvent:
					if e.Op == 6 && len(e.Args) >= 2 {
						r.CellH, r.CellW = e.Args[0], e.Args[1]
					}
				case input.PrimaryDeviceAttributesEvent:
					r.Answered = true
					r.Sixel = slices.Contains([]int(e), 4)
					mu.Unlock()
					return
				}
			}
			mu.Unlock()
		}
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		rd.Cancel() // a terminal file reader stops here; the goroutine then ends
	}
	mu.Lock()
	defer mu.Unlock()
	return r
}

func getenv(env []string, k string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], k+"="); ok {
			return v
		}
	}
	return ""
}

// Choose picks the protocol from the terminal's reply and what the
// environment says (TERM, and TERM_PROGRAM or LC_TERMINAL when the client
// sends them). Unknown terminals, Terminal.app included, get Blocks.
func Choose(term string, env []string, r Reply) Protocol {
	v := strings.ToLower(r.Version)
	tp := strings.ToLower(getenv(env, "TERM_PROGRAM"))
	lct := strings.ToLower(getenv(env, "LC_TERMINAL"))
	term = strings.ToLower(term)
	switch {
	case strings.Contains(v, "ghostty"), strings.HasPrefix(v, "kitty"),
		term == "xterm-kitty", term == "xterm-ghostty", tp == "ghostty", getenv(env, "KITTY_WINDOW_ID") != "":
		return Kitty
	case strings.Contains(v, "iterm2"), strings.Contains(v, "wezterm"),
		tp == "iterm.app", tp == "wezterm", lct == "iterm2", term == "wezterm":
		return ITerm2
	case tp == "apple_terminal":
		return Blocks
	case r.Sixel && r.CellW > 0 && r.CellH > 0:
		return Sixel
	}
	return Blocks
}

// TrueColor guesses whether the terminal shows 24-bit colour.
func TrueColor(env []string, p Protocol, r Reply) bool {
	ct := strings.ToLower(getenv(env, "COLORTERM"))
	return ct == "truecolor" || ct == "24bit" || p == Kitty || p == ITerm2 || r.Version != ""
}

// Setup is what a session found out about its terminal.
type Setup struct {
	Protocol  Protocol
	TrueColor bool
	CellW     int
	CellH     int
}

// Detect works out how to draw images. setting is config.toml's images
// value. With a terminal file tty (an SSH session's pty) and "auto", it asks
// the terminal, which takes one round trip; without one it goes by env.
func Detect(setting, term string, env []string, tty *os.File) Setup {
	var r Reply
	p, forced := ParseProtocol(setting)
	if tty != nil && xterm.IsTerminal(tty.Fd()) && (!forced || p == Sixel) {
		if st, err := xterm.MakeRaw(tty.Fd()); err == nil {
			r = Query(tty, tty, 1500*time.Millisecond)
			_ = xterm.Restore(tty.Fd(), st)
		}
	}
	if !forced {
		p = Choose(term, env, r)
	}
	return Setup{Protocol: p, TrueColor: TrueColor(env, p, r), CellW: r.CellW, CellH: r.CellH}
}
