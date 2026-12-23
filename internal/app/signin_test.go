package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rohitnikamm/leet/internal/browser"
	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// fakeCookies stands in for the browser; the real Chrome is never read.
type fakeCookies struct {
	session string
	err     error
	expires time.Time
	fp      string
	reads   int
	profile string // last profile asked for
}

func (f *fakeCookies) Read(_ context.Context, b browser.Browser, profile string) (browser.Result, error) {
	f.reads++
	f.profile = profile
	if f.err != nil {
		return browser.Result{}, f.err
	}
	return browser.Result{Browser: b, Profile: "Default",
		Session: browser.Cookie{Name: browser.SessionCookie, Value: f.session, Expires: f.expires},
		CSRF:    browser.Cookie{Name: browser.CSRFCookie, Value: "csrf-" + f.session}}, nil
}

func (f *fakeCookies) Fingerprint(browser.Browser) string { return f.fp }

// authLeetCode accepts only the sessions in valid: judge endpoints answer
// 403 otherwise, and userStatus says signed out.
func authLeetCode(t *testing.T, valid ...string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	runAccepted, err := os.ReadFile("../leetcode/testdata/check/run_accepted.json")
	if err != nil {
		t.Fatal(err)
	}
	ok := map[string]bool{}
	for _, v := range valid {
		ok[v] = true
	}
	judged := &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := ""
		if c, err := r.Cookie("LEETCODE_SESSION"); err == nil {
			session = c.Value
		}
		good := ok[session] && r.Header.Get("x-csrftoken") == "csrf-"+session
		switch {
		case r.URL.Path == "/graphql":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "userStatus") {
				http.Error(w, "not faked", 500)
				return
			}
			if good {
				fmt.Fprint(w, `{"data":{"userStatus":{"username":"rohit","isSignedIn":true,"isPremium":false}}}`)
			} else {
				fmt.Fprint(w, `{"data":{"userStatus":{"username":"","isSignedIn":false,"isPremium":null}}}`)
			}
		case !good:
			http.Error(w, "CSRF verification failed. Request aborted.", http.StatusForbidden)
		case strings.HasSuffix(r.URL.Path, "/interpret_solution/"):
			judged.Add(1)
			fmt.Fprint(w, `{"interpret_id":"run_1"}`)
		case strings.HasPrefix(r.URL.Path, "/submissions/detail/"):
			_, _ = w.Write(runAccepted)
		default:
			http.Error(w, "unexpected "+r.URL.Path, 500)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, judged
}

var signinNow = time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)

func newAuthService(t *testing.T, cfgText string, valid ...string) (*Service, *fakeCookies, *atomic.Int32, *time.Time) {
	t.Helper()
	srv, judged := authLeetCode(t, valid...)
	p := config.PathsFor(t.TempDir())
	if err := os.MkdirAll(p.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if cfgText != "" {
		if err := os.WriteFile(p.ConfigFile, []byte(cfgText), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewService(p)
	if err != nil {
		t.Fatal(err)
	}
	s.NewClient = func(cfg config.Config) *leetcode.Client {
		c := leetcode.New(cfg.LeetcodeSession, cfg.CSRFToken)
		c.BaseURL = srv.URL
		c.PollEvery = time.Millisecond
		return c
	}
	fc := &fakeCookies{fp: "fp1"}
	s.Cookies = fc
	now := signinNow
	s.Now = func() time.Time { return now }
	return s, fc, judged, &now
}

var testQ = &leetcode.Question{Slug: "3sum", QuestionID: "15"}

func TestRefreshAfter403(t *testing.T) {
	s, fc, judged, _ := newAuthService(t, `leetcode_session = "old"`+"\n"+`csrftoken = "csrf-old"`, "good")
	fc.session = "good"
	fc.expires = signinNow.Add(14 * 24 * time.Hour)
	v, err := s.Run(context.Background(), testQ, "python3", "code", "[1]")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Accepted || judged.Load() != 1 || fc.reads != 1 {
		t.Errorf("accepted %v judged %d reads %d", v.Accepted, judged.Load(), fc.reads)
	}
	cfg := s.Config()
	if cfg.LeetcodeSession != "good" || cfg.CSRFToken != "csrf-good" {
		t.Error("new cookies not saved to config.toml")
	}
	if ev := s.SignInStatus(); ev.Message != "Refreshed sign-in from Chrome" || !ev.At.Equal(signinNow) {
		t.Errorf("event = %+v", ev)
	}
	b, err := os.ReadFile(s.Paths.SignInFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "good") || !strings.Contains(string(b), "2027-01-06") {
		t.Errorf("signin.json should hold the expiry and no values: %s", b)
	}
	if fi, _ := os.Stat(s.Paths.SignInFile); fi.Mode().Perm() != 0o600 {
		t.Errorf("signin.json mode %v", fi.Mode().Perm())
	}
}

func TestRefreshRateLimit(t *testing.T) {
	s, fc, _, now := newAuthService(t, `leetcode_session = "old"`+"\n"+`csrftoken = "csrf-old"`, "good")
	fc.session = "stale" // Chrome's cookie is refused too
	run := func() error {
		_, err := s.Run(context.Background(), testQ, "python3", "code", "[1]")
		return err
	}
	err := run()
	var se *SignInError
	if !errors.As(err, &se) || !errors.Is(err, leetcode.ErrSignedOut) || !strings.Contains(se.Message, "did not accept the sign-in from Chrome") ||
		!strings.Contains(se.Message, "press r again") || se.Hint != ManualHint {
		t.Fatalf("err = %v", err)
	}
	if fc.reads != 1 {
		t.Fatalf("reads = %d", fc.reads)
	}
	_ = run()
	if fc.reads != 1 {
		t.Errorf("second failure within a minute read the browser again (%d)", fc.reads)
	}
	fc.fp = "fp2" // the browser's cookie file changed: worth a look
	_ = run()
	if fc.reads != 2 {
		t.Errorf("changed cookie file not re-read (%d)", fc.reads)
	}
	*now = now.Add(RefreshEvery + time.Second)
	fc.session = "good"
	if err := run(); err != nil {
		t.Errorf("after a minute: %v", err)
	}
	if fc.reads != 3 {
		t.Errorf("reads = %d, want 3", fc.reads)
	}
}

func TestManualNeverRefreshes(t *testing.T) {
	s, fc, _, _ := newAuthService(t, `cookie_source = "manual"`+"\n"+`leetcode_session = "old"`+"\n"+`csrftoken = "csrf-old"`, "good")
	fc.session = "good"
	if _, err := s.Run(context.Background(), testQ, "python3", "code", "[1]"); err != leetcode.ErrRejected {
		t.Errorf("manual run: %v", err)
	}
	if _, err := s.Profile(context.Background(), true); err != leetcode.ErrRejected {
		t.Errorf("manual profile: %v", err)
	}
	if fc.reads != 0 || s.Config().LeetcodeSession != "old" || s.SignInSource() != "" {
		t.Errorf("manual mode touched the browser (%d reads)", fc.reads)
	}

	s2, fc2, _, _ := newAuthService(t, `cookie_source = "manual"`, "good")
	if _, err := s2.Run(context.Background(), testQ, "python3", "code", "[1]"); err != leetcode.ErrSignedOut {
		t.Errorf("manual, no cookies: %v", err)
	}
	if fc2.reads != 0 {
		t.Error("manual mode read the browser")
	}
}

func TestMissingCookiesReadBrowser(t *testing.T) {
	s, fc, _, _ := newAuthService(t, "", "good")
	if s.SignInSource() != "Chrome" || s.SignedIn() {
		t.Fatalf("source %q signed in %v", s.SignInSource(), s.SignedIn())
	}
	fc.session = "good"
	p, err := s.Profile(context.Background(), false)
	if err != nil || !p.SignedIn || p.Username != "rohit" {
		t.Fatalf("profile %+v err %v", p, err)
	}
	if !s.SignedIn() || fc.reads != 1 {
		t.Errorf("signed in %v reads %d", s.SignedIn(), fc.reads)
	}
	if _, err := s.Run(context.Background(), testQ, "python3", "code", "[1]"); err != nil || fc.reads != 1 {
		t.Errorf("run: %v (reads %d)", err, fc.reads)
	}
}

func TestBrowserSignedOut(t *testing.T) {
	s, fc, _, now := newAuthService(t, "", "good")
	fc.err = fmt.Errorf("%w (Chrome)", browser.ErrNoCookies)
	p, err := s.Profile(context.Background(), false)
	if err != nil || p.SignedIn {
		t.Errorf("not signed in to Chrome should be a quiet signed-out profile: %+v %v", p, err)
	}
	_, err = s.Run(context.Background(), testQ, "python3", "code", "[1]")
	var se *SignInError
	if !errors.As(err, &se) || se.Message != "Sign in to leetcode.com in Chrome, then press r again." || !errors.Is(err, leetcode.ErrSignedOut) {
		t.Errorf("run: %v", err)
	}

	*now = now.Add(2 * RefreshEvery)
	fc.err = fmt.Errorf("%w: macOS could not show its prompt here (run leet signin once in a terminal and choose Always Allow)", browser.ErrKeychain)
	_, err = s.Profile(context.Background(), false)
	if !errors.As(err, &se) || !strings.Contains(se.Message, "Keychain") || !strings.Contains(se.Message, "leet signin") {
		t.Errorf("keychain: %v", err)
	}
	if strings.Count(se.Message, "leet signin") != 1 {
		t.Errorf("hint repeated: %q", se.Message)
	}
}

func TestProactiveRefreshWhenExpired(t *testing.T) {
	s, fc, _, _ := newAuthService(t, `leetcode_session = "good"`+"\n"+`csrftoken = "csrf-good"`, "good", "good2")
	if err := s.saveSignIn(browser.Result{Browser: browser.Browsers[0], Profile: "Default",
		Session: browser.Cookie{Expires: signinNow.Add(-time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	fc.session = "good2"
	fc.expires = signinNow.Add(14 * 24 * time.Hour)
	if _, err := s.Profile(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if fc.reads != 1 || s.Config().LeetcodeSession != "good2" {
		t.Errorf("expired session not refreshed (reads %d)", fc.reads)
	}
	if s.sessionExpired() {
		t.Error("new expiry not stored")
	}
	if _, err := s.Profile(context.Background(), true); err != nil || fc.reads != 1 {
		t.Errorf("valid session re-read the browser (reads %d, %v)", fc.reads, err)
	}
}

func TestSignInCommand(t *testing.T) {
	s, fc, _, _ := newAuthService(t, `cookie_source = "manual"`+"\n"+`chrome_profile = "Profile 1"`, "good")
	fc.session = "bad"
	if _, err := s.SignIn(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "does not accept the sign-in from Chrome (Default profile)") {
		t.Errorf("refused cookies: %v", err)
	}
	if s.Config().SignedIn() {
		t.Error("refused cookies were saved")
	}
	if fc.profile != "Profile 1" {
		t.Errorf("chrome_profile not used: %q", fc.profile)
	}
	fc.session = "good"
	fc.expires = signinNow.Add(14 * 24 * time.Hour)
	res, err := s.SignIn(context.Background(), "Default")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Verified || res.Username != "rohit" || res.Browser != "Chrome" || res.Profile != "Default" || fc.profile != "Default" {
		t.Errorf("result %+v (profile asked %q)", res, fc.profile)
	}
	if c := s.Config(); c.LeetcodeSession != "good" || c.CookieSource != "manual" {
		t.Errorf("config after signin: source %q", c.CookieSource)
	}
	if got := ExpiryText(time.Time{}); got != "when the browser closes" {
		t.Errorf("ExpiryText(zero) = %q", got)
	}

	fc.err = fmt.Errorf("%w (Chrome)", browser.ErrNoCookies)
	if _, err := s.SignIn(context.Background(), ""); err == nil || err.Error() != "You are not signed in to leetcode.com in Chrome." {
		t.Errorf("no cookies: %v", err)
	}
}
