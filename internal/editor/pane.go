// Package editor is where the solution is edited inside leet's screen.
//
// Editor is leet's own editor: modeless, colour-coded with chroma in the
// theme's colours, and drawn by leet itself.
//
// Pane runs a terminal program (vim, or any $EDITOR) inside a rectangle of
// leet's screen instead: the program gets a pty of that size, a virtual
// terminal (charm.land/cvt) keeps its screen, and leet draws that screen in
// the pane and forwards keys to it.
package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"charm.land/cvt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

// Pane is one running program and its screen.
type Pane struct {
	Path string // the file being edited
	Vim  bool   // the program is vim or neovim: leet can save and quit it

	mu   sync.Mutex
	emu  *cvt.Emulator
	ptmx *os.File
	cmd  *exec.Cmd
	cols int
	rows int

	changed chan struct{} // a token when the screen changed
	done    chan struct{} // closed when the program has exited
	err     error

	input     chan []byte // bytes for the program, written in order
	closeOnce sync.Once
}

// Spec says what to run.
type Spec struct {
	Argv []string // the editor and its arguments; the file is added at the end
	Path string
	Env  []string // the child's environment (TERM is set here)
	Dir  string
}

// IsVim reports whether argv[0] is vim, nvim, vi or view (leet then knows
// how to save and quit it).
func IsVim(bin string) bool {
	switch filepath.Base(bin) {
	case "vim", "nvim", "vi", "gvim", "mvim":
		return true
	}
	return false
}

// Start runs the program on a cols×rows pty. When ctx ends (the SSH session
// closed), the program is asked to save and quit, then hung up on.
func Start(ctx context.Context, s Spec, cols, rows int) (*Pane, error) {
	if len(s.Argv) == 0 {
		return nil, errors.New("no editor")
	}
	cols, rows = max(cols, 2), max(rows, 2)
	cmd := exec.Command(s.Argv[0], append(s.Argv[1:], s.Path)...)
	cmd.Env = append(s.Env, "TERM=xterm-256color")
	cmd.Dir = s.Dir
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, fmt.Errorf("could not start %s: %w", filepath.Base(s.Argv[0]), err)
	}
	p := &Pane{
		Path: s.Path, Vim: IsVim(s.Argv[0]),
		emu: cvt.NewEmulator(cols, rows), ptmx: ptmx, cmd: cmd, cols: cols, rows: rows,
		changed: make(chan struct{}, 1), done: make(chan struct{}), input: make(chan []byte, 256),
	}
	// Replies to the program's queries come out of the emulator.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.emu.Read(buf)
			if n > 0 {
				p.send(append([]byte(nil), buf[:n]...))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		for {
			select {
			case b := <-p.input:
				if _, err := ptmx.Write(b); err != nil {
					return
				}
			case <-p.done:
				return
			}
		}
	}()
	// The program's output goes into the emulator.
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				p.mu.Lock()
				_, _ = p.emu.Write(buf[:n])
				p.mu.Unlock()
				p.poke()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		p.err = cmd.Wait()
		close(p.done)
		p.poke()
	}()
	go func() {
		select {
		case <-ctx.Done():
			p.Close()
		case <-p.done:
		}
	}()
	return p, nil
}

func (p *Pane) poke() {
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

func (p *Pane) send(b []byte) {
	select {
	case <-p.done:
	case p.input <- b:
	default: // the program is not reading; drop rather than block the UI
	}
}

// Changed is a token whenever the screen changes or the program exits.
func (p *Pane) Changed() <-chan struct{} { return p.changed }

// Done is closed when the program has exited.
func (p *Pane) Done() <-chan struct{} { return p.done }

// Exited reports whether the program is gone, and how it ended.
func (p *Pane) Exited() (bool, error) {
	select {
	case <-p.done:
		return true, p.err
	default:
		return false, nil
	}
}

// Size is the pane's size in cells.
func (p *Pane) Size() (cols, rows int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cols, p.rows
}

// Resize changes the pty size (the program gets SIGWINCH) and the screen.
func (p *Pane) Resize(cols, rows int) {
	cols, rows = max(cols, 2), max(rows, 2)
	p.mu.Lock()
	defer p.mu.Unlock()
	if cols == p.cols && rows == p.rows {
		return
	}
	p.cols, p.rows = cols, rows
	p.emu.Resize(cols, rows)
	_ = pty.Setsize(p.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// Key sends a key press to the program, encoded the way a terminal would.
func (p *Pane) Key(k tea.KeyMsg) {
	if k.Paste {
		p.mu.Lock()
		p.emu.Paste(string(k.Runes))
		p.mu.Unlock()
		return
	}
	if b, ok := keyBytes(k); ok {
		p.send(b)
		return
	}
	if ev, ok := uvKey(k); ok {
		p.mu.Lock()
		p.emu.SendKey(ev)
		p.mu.Unlock()
	}
}

// Type sends text as typed.
func (p *Pane) Type(s string) { p.send([]byte(s)) }

// Lines is the program's screen, cols×rows, one string per row. With
// cursor, the cursor cell is shown in reverse video.
func (p *Pane) Lines(cursor bool) []string {
	p.mu.Lock()
	out := p.emu.Render()
	pos := p.emu.CursorPosition()
	hidden := p.emu.CursorHidden()
	var under string
	if c := p.emu.CellAt(pos.X, pos.Y); c != nil {
		under = c.Content
	}
	cols, rows := p.cols, p.rows
	p.mu.Unlock()

	lines := strings.Split(out, "\n")
	res := make([]string, rows)
	for y := 0; y < rows; y++ {
		l := ""
		if y < len(lines) {
			l = strings.TrimRight(lines[y], "\r")
		}
		l = ansi.Truncate(l, cols, "")
		if w := ansi.StringWidth(l); w < cols {
			l += "\x1b[0m" + strings.Repeat(" ", cols-w)
		}
		if cursor && !hidden && y == pos.Y && pos.X >= 0 && pos.X < cols {
			if under == "" {
				under = " "
			}
			uw := max(ansi.StringWidth(under), 1)
			l = ansi.Truncate(l, pos.X, "") + "\x1b[0m\x1b[7m" + under + "\x1b[0m" + ansi.TruncateLeft(l, pos.X+uw, "")
		}
		res[y] = l + "\x1b[0m"
	}
	return res
}

// Save asks vim to write the file if it changed and waits (up to timeout)
// until it has. Other editors are left alone: ok is false.
func (p *Pane) Save(timeout time.Duration) (ok bool, err error) {
	if !p.Vim {
		return false, nil
	}
	if exited, _ := p.Exited(); exited {
		return true, nil
	}
	f, err := os.CreateTemp("", "leet-saved-*")
	if err != nil {
		return false, err
	}
	marker := f.Name()
	f.Close()
	os.Remove(marker)
	defer os.Remove(marker)
	// ctrl+\ ctrl+n: normal mode from any mode. update: write if modified.
	// The marker file says vim got this far; echo clears the command line.
	p.Type("\x1c\x0e:silent! update | call writefile([], '" + strings.ReplaceAll(marker, "'", "''") + "') | echo ''\r")
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return true, nil
		}
		if exited, _ := p.Exited(); exited {
			return true, nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false, errors.New("vim did not answer; save with :w")
}

// Close ends the program: vim is told to save and quit; anything still
// running after that is hung up on, then killed.
func (p *Pane) Close() {
	p.closeOnce.Do(func() {
		if exited, _ := p.Exited(); !exited && p.Vim {
			p.Type("\x1c\x0e:silent! wall | qa!\r")
			select {
			case <-p.done:
			case <-time.After(1500 * time.Millisecond):
			}
		}
		if exited, _ := p.Exited(); !exited && p.cmd.Process != nil {
			_ = p.cmd.Process.Signal(syscall.SIGHUP)
			select {
			case <-p.done:
			case <-time.After(2 * time.Second):
				_ = p.cmd.Process.Kill()
				<-p.done
			}
		}
		p.ptmx.Close()
		p.emu.Close()
	})
}
