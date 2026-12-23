package server

import (
	"context"
	"math/rand"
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

// session stands in for the ssh library: it records each window-change
// request in order, then offers it on winch.
type session struct {
	mu    sync.Mutex
	cur   ssh.Window
	winch chan ssh.Window
}

func (s *session) change(w ssh.Window) {
	s.mu.Lock()
	s.cur = w
	s.mu.Unlock()
	s.winch <- w
}
func (s *session) latest() ssh.Window {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// The ssh library's own goroutine also reads the window channel and only
// resizes the pty, and it may do so late, after a newer size. Every resize
// must still reach the TUI, and the last one must win.
func TestWindowChangesReachTUIDespiteCompetingReader(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skip("no pty:", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	var p ssh.Pty
	p.Master, p.Slave = ptmx, tty
	se := &session{winch: make(chan ssh.Window, 1)}
	se.change(ssh.Window{Width: 134, Height: 62})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rng := rand.New(rand.NewSource(1))
	readerDone := make(chan struct{})
	defer func() { close(se.winch); <-readerDone }()
	go func() { // the library's reader, sometimes slow to apply what it read
		defer close(readerDone)
		for w := range se.winch {
			if rng.Intn(3) == 0 {
				time.Sleep(time.Duration(rng.Intn(40)) * time.Millisecond)
			}
			_ = p.Resize(w.Width, w.Height)
		}
	}()
	s := &sizes{}
	done := make(chan struct{})
	go func() { watchWindow(ctx, s, p, se.winch, se.latest, false); close(done) }()
	defer func() { cancel(); <-done }() // before the pty closes
	for i := 0; i < 30; i++ {
		se.change(ssh.Window{Width: 60 + i, Height: 20 + i%5})
	}
	se.change(ssh.Window{Width: 66, Height: 62})
	waitFor(t, s, 66, 62)
	settled(t, tty, 66, 62)
	// Big, small, big again: the TUI ends on the last one every time.
	for _, sz := range [][2]int{{200, 60}, {60, 20}, {120, 36}} {
		se.change(ssh.Window{Width: sz[0], Height: sz[1]})
		waitFor(t, s, sz[0], sz[1])
		settled(t, tty, sz[0], sz[1])
	}
}

// settled waits for the pty to end at w×h, after any late resize.
func settled(t *testing.T, tty interface{ Fd() uintptr }, w, h int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(60 * time.Millisecond)
		if gw, gh, _ := term.GetSize(int(tty.Fd())); gw == w && gh == h {
			time.Sleep(300 * time.Millisecond) // and stays there
			if gw, gh, _ := term.GetSize(int(tty.Fd())); gw == w && gh == h {
				return
			}
		}
	}
	gw, gh, _ := term.GetSize(int(tty.Fd()))
	t.Fatalf("pty is %dx%d, want %dx%d", gw, gh, w, h)
}

func TestWindowChangesEmulatedPty(t *testing.T) {
	se := &session{winch: make(chan ssh.Window, 1)}
	se.change(ssh.Window{Width: 80, Height: 24})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &sizes{}
	go watchWindow(ctx, s, ssh.Pty{}, se.winch, se.latest, true)
	waitFor(t, s, 80, 24)
	se.change(ssh.Window{Width: 100, Height: 30})
	waitFor(t, s, 100, 30)
	se.change(ssh.Window{Width: 100, Height: 30}) // unchanged: no repeat
	time.Sleep(50 * time.Millisecond)
	if _, n := s.last(); n != 2 {
		t.Errorf("%d size messages, want 2", n)
	}
}
