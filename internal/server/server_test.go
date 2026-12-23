package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/browser"
	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

func newSigner(t *testing.T) gossh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func startServer(t *testing.T, allowed gossh.Signer) (string, config.Paths, *app.Service) {
	t.Helper()
	// Not t.TempDir: a TUI session's background load (problem list, profile)
	// can still be writing the cache for a moment after the server stops, and
	// t.TempDir's cleanup fails the test on "directory not empty". Retry instead.
	home, err := os.MkdirTemp("", "leet-server-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 40 && os.RemoveAll(home) != nil; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	})
	p := config.PathsFor(home)
	if err := os.MkdirAll(filepath.Dir(p.SSHPubKey), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.SSHPubKey, gossh.MarshalAuthorizedKey(allowed.PublicKey()), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, err := app.NewService(p)
	if err != nil {
		t.Fatal(err)
	}
	// No real LeetCode in unit tests.
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	t.Cleanup(fake.Close)
	svc.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		c.BaseURL = fake.URL
		return c
	}
	srv, err := New(p, svc, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = srv.Serve(ctx, ln); close(done) }()
	// Stop the server and wait for its sessions to finish before t.TempDir is removed,
	// or a session still writing under ~/.config/leet races the cleanup.
	t.Cleanup(func() { cancel(); <-done })
	return ln.Addr().String(), p, svc
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func dial(addr string, s gossh.Signer) (*gossh.Client, error) {
	return gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User:            "rohit",
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(s)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	})
}

func TestAllowedKeyGetsTheTUI(t *testing.T) {
	key := newSigner(t)
	addr, p, _ := startServer(t, key)
	if _, err := os.Stat(p.HostKey); err != nil {
		t.Fatalf("host key not generated: %v", err)
	}
	c, err := dial(addr, key)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sess, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	var out syncBuffer
	sess.Stdout = &out
	if err := sess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatal(err)
	}
	if err := sess.Shell(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(out.String(), "NeetCode 150") {
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(out.String(), "NeetCode 150") {
		t.Fatalf("no TUI over SSH; got %q", out.String())
	}
}

func TestOtherKeyRejected(t *testing.T) {
	addr, _, _ := startServer(t, newSigner(t))
	if c, err := dial(addr, newSigner(t)); err == nil {
		c.Close()
		t.Fatal("a key that is not allowed got in")
	} else if !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPasswordRejected(t *testing.T) {
	addr, _, _ := startServer(t, newSigner(t))
	_, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User: "rohit", Auth: []gossh.AuthMethod{gossh.Password("hunter2")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second,
	})
	if err == nil {
		t.Fatal("password auth should be refused")
	}
}

func TestParseAuthorizedKeys(t *testing.T) {
	a, b := newSigner(t), newSigner(t)
	data := "# comment\n\n" + string(gossh.MarshalAuthorizedKey(a.PublicKey())) + "garbage line\n" + string(gossh.MarshalAuthorizedKey(b.PublicKey()))
	if got := ParseAuthorizedKeys([]byte(data)); len(got) != 2 {
		t.Errorf("parsed %d keys, want 2", len(got))
	}
}

func TestExtraKeysAndGitHub(t *testing.T) {
	home := t.TempDir()
	p := config.PathsFor(home)
	k := &Keys{Paths: p}
	extra, gh := newSigner(t), newSigner(t)
	_ = os.MkdirAll(p.ConfigDir, 0o700)
	_ = os.WriteFile(p.AuthKeys, gossh.MarshalAuthorizedKey(extra.PublicKey()), 0o600)
	if !k.Check(extra.PublicKey()) {
		t.Error("key in ~/.config/leet/authorized_keys refused")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/someone.keys" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(gossh.MarshalAuthorizedKey(gh.PublicKey()))
	}))
	defer srv.Close()
	if k.Check(gh.PublicKey()) {
		t.Fatal("GitHub key allowed before fetching")
	}
	if err := k.FetchGitHubKeys(context.Background(), srv.URL, "someone"); err != nil {
		t.Fatal(err)
	}
	if !k.Check(gh.PublicKey()) {
		t.Error("GitHub key refused after fetching")
	}
	if err := k.FetchGitHubKeys(context.Background(), srv.URL, "nobody"); err == nil {
		t.Error("404 should be an error")
	}
	if !k.Check(gh.PublicKey()) {
		t.Error("failed refresh dropped the cached GitHub keys")
	}
}

// fakeChrome hands out fixed cookies; the real Chrome is never read.
type fakeChrome struct{ session string }

func (f fakeChrome) Read(_ context.Context, b browser.Browser, _ string) (browser.Result, error) {
	if f.session == "" {
		return browser.Result{}, browser.ErrNoCookies
	}
	return browser.Result{Browser: b, Profile: "Default",
		Session: browser.Cookie{Name: browser.SessionCookie, Value: f.session, Expires: time.Date(2027, 1, 6, 12, 0, 0, 0, time.Local)},
		CSRF:    browser.Cookie{Name: browser.CSRFCookie, Value: "c"}}, nil
}
func (fakeChrome) Fingerprint(browser.Browser) string { return "" }

func runCommand(t *testing.T, addr string, key gossh.Signer, pty bool, cmd string) (string, error) {
	t.Helper()
	c, err := dial(addr, key)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sess, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	var out syncBuffer
	sess.Stdout, sess.Stderr = &out, &out
	if pty {
		if err := sess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
			t.Fatal(err)
		}
	}
	err = sess.Run(cmd)
	return out.String(), err
}

func TestSSHSignin(t *testing.T) {
	key := newSigner(t)
	addr, p, svc := startServer(t, key)
	lc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("LEETCODE_SESSION"); err == nil && c.Value == "good" {
			_, _ = w.Write([]byte(`{"data":{"userStatus":{"username":"rohit","isSignedIn":true,"isPremium":true}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"userStatus":{"username":"","isSignedIn":false}}}`))
	}))
	t.Cleanup(lc.Close)
	svc.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		c.BaseURL = lc.URL
		return c
	}
	svc.Cookies = fakeChrome{session: "good"}
	for _, pty := range []bool{false, true} {
		out, err := runCommand(t, addr, key, pty, "signin")
		if err != nil {
			t.Fatalf("pty=%v: %v\n%s", pty, err, out)
		}
		want := "Signed in as rohit from Chrome (Default profile), session cookie expires Jan 6, 2027."
		if !strings.Contains(out, want) {
			t.Errorf("pty=%v: output %q", pty, out)
		}
		if pty && !strings.Contains(out, "2027.\r\n") {
			t.Errorf("pty output should end lines with \\r\\n: %q", out)
		}
		if strings.Contains(out, "good") {
			t.Error("the cookie value was printed")
		}
	}
	if c, _ := config.Load(p); c.LeetcodeSession != "good" {
		t.Error("ssh leet signin did not save the cookies")
	}
	svc.Cookies = fakeChrome{}
	out, err := runCommand(t, addr, key, false, "signin --profile Default")
	var exit *gossh.ExitError
	if !errors.As(err, &exit) || exit.ExitStatus() != 1 || !strings.Contains(out, "not signed in to leetcode.com in Chrome") {
		t.Errorf("no cookies: err %v out %q", err, out)
	}
}
