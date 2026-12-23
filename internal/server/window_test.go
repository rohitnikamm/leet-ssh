package server

import (
	"context"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/ssh"
	"github.com/creack/pty"
	"golang.org/x/term"
)

type sizes struct {
	mu   sync.Mutex
	msgs []tea.WindowSizeMsg
}

func (s *sizes) Send(m tea.Msg) {
	if w, ok := m.(tea.WindowSizeMsg); ok {
		s.mu.Lock()
		s.msgs = append(s.msgs, w)
		s.mu.Unlock()
	}
}
func (s *sizes) Quit() {}
func (s *sizes) last() (tea.WindowSizeMsg, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.msgs) == 0 {
		return tea.WindowSizeMsg{}, 0
	}
	return s.msgs[len(s.msgs)-1], len(s.msgs)
}

func waitFor(t *testing.T, s *sizes, w, h int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if m, _ := s.last(); m.Width == w && m.Height == h {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	m, n := s.last()
	t.Fatalf("TUI last told %dx%d after %d messages, want %dx%d", m.Width, m.Height, n, w, h)
}

// The ssh library's own goroutine also reads the window channel and only
// resizes the pty. Every resize must still reach the TUI.
func TestWindowChangesReachTUIDespiteCompetingReader(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skip("no pty:", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	var p ssh.Pty
	p.Master, p.Slave = ptmx, tty
	winch := make(chan ssh.Window, 1)
	winch <- ssh.Window{Width: 134, Height: 62}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { // the library's reader
		for w := range winch {
			_ = p.Resize(w.Width, w.Height)
		}
	}()
	s := &sizes{}
	go watchWindow(ctx, s, p, winch, false)
	for i := 0; i < 30; i++ {
		winch <- ssh.Window{Width: 60 + i, Height: 20 + i%5}
	}
	winch <- ssh.Window{Width: 66, Height: 62}
	waitFor(t, s, 66, 62)
	if w, h, _ := term.GetSize(int(tty.Fd())); w != 66 || h != 62 {
		t.Errorf("pty is %dx%d", w, h)
	}
	// Big, small, big again: the TUI ends on the last one every time.
	for _, sz := range [][2]int{{200, 60}, {60, 20}, {120, 36}} {
		winch <- ssh.Window{Width: sz[0], Height: sz[1]}
		waitFor(t, s, sz[0], sz[1])
	}
}

func TestWindowChangesEmulatedPty(t *testing.T) {
	winch := make(chan ssh.Window, 1)
	winch <- ssh.Window{Width: 80, Height: 24}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &sizes{}
	go watchWindow(ctx, s, ssh.Pty{}, winch, true)
	waitFor(t, s, 80, 24)
	winch <- ssh.Window{Width: 100, Height: 30}
	waitFor(t, s, 100, 30)
	winch <- ssh.Window{Width: 100, Height: 30} // unchanged: no repeat
	time.Sleep(50 * time.Millisecond)
	if _, n := s.last(); n != 2 {
		t.Errorf("%d size messages, want 2", n)
	}
}
