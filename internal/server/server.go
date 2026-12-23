// Package server serves the leet TUI over SSH with Wish.
package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/log"
	"github.com/charmbracelet/ssh"
	"github.com/charmbracelet/wish"
	"github.com/charmbracelet/wish/activeterm"
	"github.com/charmbracelet/wish/bubbletea"
	"github.com/charmbracelet/wish/logging"
	"github.com/muesli/termenv"
	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/term"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/tui"
)

// Keys decides which SSH public keys may log in.
type Keys struct {
	Paths config.Paths
	mu    sync.Mutex
}

// ParseAuthorizedKeys reads authorized_keys-format data (comments and blank lines are skipped).
func ParseAuthorizedKeys(data []byte) []gossh.PublicKey {
	var out []gossh.PublicKey
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, _, _, _, err := gossh.ParseAuthorizedKey([]byte(line))
		if err == nil {
			out = append(out, k)
		}
	}
	return out
}

// Allowed returns every key that may log in, read fresh from disk:
// ~/.ssh/id_ed25519.pub, ~/.config/leet/authorized_keys, and the cached GitHub keys.
func (k *Keys) Allowed() []gossh.PublicKey {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []gossh.PublicKey
	for _, f := range []string{k.Paths.SSHPubKey, k.Paths.AuthKeys, k.Paths.GitHubKeys} {
		if data, err := os.ReadFile(f); err == nil {
			out = append(out, ParseAuthorizedKeys(data)...)
		}
	}
	return out
}

// Check reports whether key may log in.
func (k *Keys) Check(key ssh.PublicKey) bool {
	for _, a := range k.Allowed() {
		if ssh.KeysEqual(a, key) {
			return true
		}
	}
	return false
}

// FetchGitHubKeys refreshes the cached copy of github.com/<user>.keys.
func (k *Keys) FetchGitHubKeys(ctx context.Context, baseURL, user string) error {
	if user == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/"+user+".keys", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "leet-ssh")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github keys: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(ParseAuthorizedKeys(data)) == 0 {
		return errors.New("github keys: none found")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := os.MkdirAll(k.Paths.ConfigDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(k.Paths.GitHubKeys, data, 0o600)
}

// Server is the SSH server.
type Server struct {
	Paths   config.Paths
	Service *app.Service
	Keys    *Keys
	Addr    string
	ssh     *ssh.Server
}

// New prepares a server; it generates the host key on first start.
func New(p config.Paths, svc *app.Service, addr string) (*Server, error) {
	if err := os.MkdirAll(p.ConfigDir, 0o700); err != nil {
		return nil, err
	}
	s := &Server{Paths: p, Service: svc, Keys: &Keys{Paths: p}, Addr: addr}
	srv, err := wish.NewServer(
		wish.WithAddress(addr),
		wish.WithHostKeyPath(p.HostKey),
		wish.WithPublicKeyAuth(func(_ ssh.Context, key ssh.PublicKey) bool {
			ok := s.Keys.Check(key)
			if !ok {
				log.Warn("rejected key", "fingerprint", gossh.FingerprintSHA256(key))
			}
			return ok
		}),
		ssh.AllocatePty(),
		wish.WithIdleTimeout(12*time.Hour),
		wish.WithMiddleware(
			s.teaMiddleware,
			activeterm.Middleware(),
			s.commandMiddleware, // runs before activeterm: commands need no terminal
			logging.Middleware(),
		),
	)
	if err != nil {
		return nil, err
	}
	s.ssh = srv
	return s, nil
}

func (s *Server) programHandler(sess ssh.Session) *tea.Program {
	pty, _, _ := sess.Pty()
	r := bubbletea.MakeRenderer(sess)
	// SSH clients rarely forward COLORTERM; any terminal leet will meet does 256 colours.
	if pty.Term != "" && pty.Term != "dumb" && r.ColorProfile() > termenv.ANSI256 {
		r.SetColorProfile(termenv.ANSI256)
	}
	opts := tui.Options{
		Backend:  s.Service,
		Renderer: r,
		Env:      sess.Environ(),
		Term:     pty.Term,
		Context:  sess.Context(),
	}
	popts := []tea.ProgramOption{tea.WithAltScreen()}
	if pty.Slave != nil && !sess.EmulatedPty() {
		// Ask the terminal how it draws images (one round trip, before
		// Bubble Tea starts reading keys).
		img := images.Detect(s.Service.Config().Images, pty.Term, sess.Environ(), pty.Slave)
		opts.Images, opts.TrueColor, opts.CellW, opts.CellH = img.Protocol, img.TrueColor, img.CellW, img.CellH
		out := tui.NewSyncOutput(pty.Slave)
		opts.Send = out.Send
		log.Info("terminal", "term", pty.Term, "images", img.Protocol.String())
		popts = append(popts, tea.WithInput(pty.Slave), tea.WithOutput(out))
	} else {
		popts = append(popts, bubbletea.MakeOptions(sess)...)
	}
	return tea.NewProgram(tui.New(opts), popts...)
}

// commandMiddleware runs `ssh leet signin [--profile NAME]` on the server,
// the same as `leet signin`, and hands everything else to the TUI.
func (s *Server) commandMiddleware(next ssh.Handler) ssh.Handler {
	return func(sess ssh.Session) {
		cmd := sess.Command()
		if len(cmd) == 0 || cmd[0] != "signin" {
			next(sess)
			return
		}
		var out, errOut io.Writer = sess, sess.Stderr()
		if _, _, isPty := sess.Pty(); isPty {
			// The client's terminal is raw: \n alone does not go back to the start.
			out, errOut = crlf{sess}, crlf{sess}
		}
		ctx, cancel := context.WithTimeout(sess.Context(), 3*time.Minute)
		defer cancel()
		if err := app.SignInCommand(ctx, s.Service, cmd[1:], out); err != nil {
			fmt.Fprintln(errOut, "leet:", err)
			_ = sess.Exit(1)
			return
		}
		_ = sess.Exit(0)
	}
}

// crlf turns \n into \r\n.
type crlf struct{ w io.Writer }

func (c crlf) Write(p []byte) (int, error) {
	if _, err := c.w.Write(bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n"))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// ListenAndServe serves until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}

// Serve serves on a listener until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	errc := make(chan error, 1)
	go func() { errc <- s.ssh.Serve(ln) }()
	select {
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.ssh.Shutdown(sctx)
		return nil
	case err := <-errc:
		if errors.Is(err, ssh.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// teaMiddleware runs the TUI for a session and keeps it told the window size.
//
// It replaces wish's bubbletea middleware, which reads window changes from
// the same channel as the ssh library's own pty-resizing goroutine. Each
// change went to one reader or the other, so about half of all resizes never
// reached the TUI and the screen was drawn at a stale width: lines wrapped,
// and kitty images came out in stripes.
//
// Here every change this goroutine receives resizes the pty and goes to the
// TUI; a short poll of the pty's size catches the ones the library took.
func (s *Server) teaMiddleware(next ssh.Handler) ssh.Handler {
	return func(sess ssh.Session) {
		program := s.programHandler(sess)
		if program == nil {
			next(sess)
			return
		}
		pty, winch, ok := sess.Pty()
		if !ok {
			wish.Fatalln(sess, "no active terminal, skipping")
			return
		}
		ctx, cancel := context.WithCancel(sess.Context())
		latest := func() ssh.Window {
			p, _, _ := sess.Pty()
			return p.Window
		}
		watched := make(chan struct{})
		go func() {
			watchWindow(ctx, program, pty, winch, latest, sess.EmulatedPty())
			close(watched)
		}()
		if _, err := program.Run(); err != nil {
			log.Error("app exit with error", "error", err)
		}
		program.Kill()
		cancel()
		<-watched // it touches the pty; it must stop before the session closes it
		next(sess)
	}
}

// sizeSender is the part of *tea.Program watchWindow needs.
type sizeSender interface {
	Send(tea.Msg)
	Quit()
}

// watchWindow sends the TUI the window size whenever it changes, until ctx ends.
//
// The ssh library has a goroutine of its own reading winch that resizes the
// pty, so a window change may never reach this one, and that goroutine can
// resize the pty to an older size after a newer one has been applied. So the
// size comes from latest, the session's own record of the last window-change
// request (kept in order before winch hears of it); winch and a ticker only
// say when to look. A pty left at a stale size is put back to the latest.
func watchWindow(ctx context.Context, p sizeSender, pty ssh.Pty, winch <-chan ssh.Window, latest func() ssh.Window, emulated bool) {
	last := ssh.Window{}
	real := pty.Slave != nil && !emulated
	check := func(fallback ssh.Window) {
		w := latest()
		if w.Width <= 0 || w.Height <= 0 {
			w = fallback
		}
		if w.Width <= 0 || w.Height <= 0 {
			return
		}
		if real {
			if cw, ch, err := term.GetSize(int(pty.Slave.Fd())); err != nil || cw != w.Width || ch != w.Height {
				_ = pty.Resize(w.Width, w.Height)
			}
		}
		if w.Width == last.Width && w.Height == last.Height {
			return
		}
		last.Width, last.Height = w.Width, w.Height
		p.Send(tea.WindowSizeMsg{Width: w.Width, Height: w.Height})
	}
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			p.Quit()
			return
		case w, ok := <-winch:
			if !ok {
				winch = nil
				continue
			}
			check(w)
		case <-t.C:
			check(ssh.Window{})
		}
	}
}
