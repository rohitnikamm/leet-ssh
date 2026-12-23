package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/browser"
	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

// RefreshEvery is the least time between two reads of the browser's cookies,
// unless the browser's cookie file changed in between.
const RefreshEvery = time.Minute

// CookieReader reads the leetcode.com cookies from a browser.
// *browser.Reader is the real one; tests fake it.
type CookieReader interface {
	Read(ctx context.Context, b browser.Browser, profile string) (browser.Result, error)
	Fingerprint(b browser.Browser) string
}

// SignInEvent is the latest automatic sign-in refresh, for the TUI's status line.
type SignInEvent struct {
	At      time.Time
	Message string
}

// SignInError means there is no working LeetCode sign-in, and says what to do.
// errors.Is(err, leetcode.ErrSignedOut) holds for it.
type SignInError struct {
	Message string // what to do, one or two sentences
	Hint    string // the fallback
	Cause   error
}

func (e *SignInError) Error() string        { return e.Message }
func (e *SignInError) Unwrap() error        { return e.Cause }
func (e *SignInError) Is(target error) bool { return target == leetcode.ErrSignedOut }

// ManualHint is the hand-paste fallback, shown under sign-in problems.
const ManualHint = `Or paste the cookies by hand: set cookie_source = "manual" in ~/.config/leet/config.toml; the steps are in that file.`

// errRejectedFromBrowser: the browser's cookies are the ones LeetCode refuses.
var errRejectedFromBrowser = errors.New("LeetCode did not accept the sign-in from the browser")

// signInState is ~/.config/leet/signin.json: where the cookies came from and
// when the session cookie expires. It never holds cookie values.
type signInState struct {
	Browser        string    `json:"browser"`
	Profile        string    `json:"profile"`
	SessionExpires time.Time `json:"session_expires,omitzero"`
	ReadAt         time.Time `json:"read_at"`
}

func (s *Service) loadSignIn() (signInState, bool) {
	var st signInState
	b, err := os.ReadFile(s.Paths.SignInFile)
	if err != nil || json.Unmarshal(b, &st) != nil {
		return signInState{}, false
	}
	return st, true
}

func (s *Service) saveSignIn(r browser.Result) error {
	st := signInState{Browser: r.Browser.Name, Profile: r.Profile, SessionExpires: r.Session.Expires, ReadAt: s.now()}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Paths.SignInFile), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.Paths.SignInFile, b, 0o600)
}

// sessionExpired reports whether the stored LEETCODE_SESSION is past its expiry.
func (s *Service) sessionExpired() bool {
	st, ok := s.loadSignIn()
	return ok && !st.SessionExpires.IsZero() && !st.SessionExpires.After(s.now())
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// SignInSource is the browser leet signs in from ("Chrome"), or "" when the
// cookies are pasted by hand.
func (s *Service) SignInSource() string {
	cfg := s.Config()
	if !cfg.AutoSignIn() {
		return ""
	}
	if b, ok := browser.Lookup(cfg.CookieSource); ok {
		return b.Name
	}
	return cfg.CookieSource
}

// SignInInfo is the sign-in as the Settings page shows it.
type SignInInfo struct {
	SignedIn bool      // both cookies are in config.toml
	Source   string    // "Chrome", or "" when pasted by hand
	Profile  string    // "Default profile", "Profile 1"; "" if unknown
	Expires  time.Time // the session cookie's expiry; zero if unknown
	ReadAt   time.Time // when leet last read the browser
}

// SignInInfo reads config.toml and signin.json; it returns no cookie values.
func (s *Service) SignInInfo() SignInInfo {
	in := SignInInfo{SignedIn: s.Config().SignedIn(), Source: s.SignInSource()}
	if st, ok := s.loadSignIn(); ok {
		if st.Profile != "" {
			in.Profile = browser.ProfileLabel(st.Profile)
		}
		in.Expires, in.ReadAt = st.SessionExpires, st.ReadAt
	}
	return in
}

// SignInStatus is the latest automatic refresh (zero if none yet).
func (s *Service) SignInStatus() SignInEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.event
}

func (s *Service) browserFor(cfg config.Config) (browser.Browser, error) {
	b, ok := browser.Lookup(cfg.CookieSource)
	if !ok {
		return browser.Browser{}, &SignInError{
			Message: fmt.Sprintf(`config.toml has cookie_source = %q; use "chrome" (or brave, edge, arc, chromium) or "manual".`, cfg.CookieSource),
			Hint:    ManualHint,
		}
	}
	return b, nil
}

// refresh reads the cookies from the browser again and saves them if they
// changed. used is the config the failed request had; changed reports
// whether the cookies are now different from it.
func (s *Service) refresh(ctx context.Context, used config.Config) (changed bool, err error) {
	b, err := s.browserFor(used)
	if err != nil {
		return false, err
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	cur := s.Config()
	if cur.SignedIn() && (cur.LeetcodeSession != used.LeetcodeSession || cur.CSRFToken != used.CSRFToken) {
		return true, nil // another session (or leet signin) got there first
	}
	now := s.now()
	fp := s.Cookies.Fingerprint(b)
	if !s.lastRead.IsZero() && now.Sub(s.lastRead) < RefreshEvery && fp == s.lastFP {
		return false, s.lastErr
	}
	s.lastRead, s.lastFP = now, fp
	res, err := s.Cookies.Read(ctx, b, cur.ChromeProfile)
	s.lastErr = err
	if err != nil {
		log.Warn("could not read the LeetCode sign-in from the browser", "browser", b.Name, "err", err)
		return false, err
	}
	_ = s.saveSignIn(res)
	if res.Session.Value == cur.LeetcodeSession && res.CSRF.Value == cur.CSRFToken {
		return false, nil
	}
	if err := config.SetCookies(s.Paths, res.Session.Value, res.CSRF.Value); err != nil {
		s.lastErr = err
		return false, err
	}
	s.forgetProfile()
	log.Info("refreshed the LeetCode sign-in", "browser", b.Name, "profile", res.Profile, "session_expires", ExpiryText(res.Session.Expires))
	s.mu.Lock()
	s.event = SignInEvent{At: now, Message: "Refreshed sign-in from " + b.Name}
	s.mu.Unlock()
	return true, nil
}

func (s *Service) forgetProfile() {
	for _, k := range []string{"profile_user", "profile_anon"} {
		_ = os.Remove(filepath.Join(s.Cache.Dir, k+".json"))
	}
}

// authFailed reports whether err looks like LeetCode not accepting the cookies.
func authFailed(err error) bool {
	if errors.Is(err, leetcode.ErrRejected) || errors.Is(err, leetcode.ErrSignedOut) {
		return true
	}
	var he *leetcode.HTTPError
	return errors.As(err, &he) && strings.Contains(strings.ToLower(he.Body), "csrf")
}

// withAuth runs f with a signed-in client. With a browser as cookie source it
// reads the browser when the cookies are missing or LeetCode refuses them,
// and retries f once if that gave new cookies.
func (s *Service) withAuth(ctx context.Context, f func(c *leetcode.Client) error) error {
	cfg := s.Config()
	if !cfg.SignedIn() {
		if !cfg.AutoSignIn() {
			return leetcode.ErrSignedOut
		}
		if _, err := s.refresh(ctx, cfg); err != nil {
			return s.signInError(cfg, err)
		}
		if cfg = s.Config(); !cfg.SignedIn() {
			return s.signInError(cfg, browser.ErrNoCookies)
		}
	}
	err := f(s.NewClient(cfg))
	if !cfg.AutoSignIn() || !authFailed(err) {
		return err
	}
	changed, rerr := s.refresh(ctx, cfg)
	if rerr != nil {
		return s.signInError(cfg, rerr)
	}
	if !changed {
		return s.signInError(cfg, errRejectedFromBrowser)
	}
	err = f(s.NewClient(s.Config()))
	if authFailed(err) {
		return s.signInError(cfg, errRejectedFromBrowser)
	}
	return err
}

// Describe says in one sentence what went wrong reading the browser.
func Describe(b browser.Browser, err error) string {
	var se *SignInError
	switch {
	case errors.As(err, &se):
		return se.Message
	case errors.Is(err, browser.ErrNotInstalled):
		return b.Name + " is not installed."
	case errors.Is(err, browser.ErrNoProfile):
		return strings.TrimPrefix(err.Error(), browser.ErrNoProfile.Error()+": ") + "."
	case errors.Is(err, browser.ErrNoCookies):
		return "You are not signed in to leetcode.com in " + b.Name + "."
	case errors.Is(err, browser.ErrExpired):
		return "Your leetcode.com sign-in in " + b.Name + " has expired."
	case errors.Is(err, browser.ErrKeychain):
		detail := strings.TrimPrefix(err.Error(), browser.ErrKeychain.Error())
		return "The macOS Keychain did not let leet read " + b.Name + "'s cookies" + strings.TrimSuffix(detail, ".") + "."
	case errors.Is(err, browser.ErrDecrypt):
		return "leet could not decrypt " + b.Name + "'s cookies."
	case errors.Is(err, errRejectedFromBrowser):
		return "LeetCode did not accept the sign-in from " + b.Name + "."
	}
	return "leet could not read " + b.Name + "'s cookies: " + err.Error()
}

// signInError turns a refresh failure into what the TUI shows.
func (s *Service) signInError(cfg config.Config, err error) error {
	var se *SignInError
	if errors.As(err, &se) {
		return se
	}
	b, berr := s.browserFor(cfg)
	if berr != nil {
		return berr
	}
	again := "Sign in to leetcode.com in " + b.Name + ", then press r again."
	out := &SignInError{Hint: ManualHint, Cause: err}
	switch {
	case errors.Is(err, browser.ErrNoCookies):
		out.Message = again
	case errors.Is(err, browser.ErrKeychain):
		out.Message = Describe(b, err)
		if !strings.Contains(out.Message, "leet signin") {
			out.Message = strings.TrimSuffix(out.Message, ".") + ". Run leet signin once in a terminal and choose Always Allow."
		}
	case errors.Is(err, browser.ErrNotInstalled), errors.Is(err, browser.ErrNoProfile):
		out.Message = Describe(b, err)
	case errors.Is(err, browser.ErrDecrypt):
		out.Message = Describe(b, err) + " Run leet signin in a terminal to see why."
	default:
		out.Message = Describe(b, err) + " " + again
	}
	return out
}

// quietSignedOut: reasons not to bother the user at session start.
func quietSignedOut(err error) bool {
	return errors.Is(err, browser.ErrNoCookies) || errors.Is(err, browser.ErrNotInstalled) || errors.Is(err, browser.ErrExpired)
}

// SignInResult is what leet signin reports.
type SignInResult struct {
	Username string
	Browser  string // Chrome
	Profile  string // Default
	Expires  time.Time
	Verified bool  // LeetCode confirmed the sign-in
	CheckErr error // why it could not confirm (the cookies are saved anyway)
}

// SignIn reads the cookies from the browser (cookie_source, or Chrome when it
// is "manual"), checks them with LeetCode and saves them in config.toml.
// profile overrides chrome_profile.
func (s *Service) SignIn(ctx context.Context, profile string) (SignInResult, error) {
	cfg := s.Config()
	if !cfg.AutoSignIn() {
		cfg.CookieSource = config.DefaultCookieSource
	}
	b, err := s.browserFor(cfg)
	if err != nil {
		return SignInResult{}, err
	}
	if profile == "" {
		profile = cfg.ChromeProfile
	}
	res, err := s.Cookies.Read(ctx, b, profile)
	if err != nil {
		return SignInResult{}, &SignInError{Message: Describe(b, err), Cause: err}
	}
	out := SignInResult{Browser: b.Name, Profile: res.Profile, Expires: res.Session.Expires}
	trial := cfg
	trial.LeetcodeSession, trial.CSRFToken = res.Session.Value, res.CSRF.Value
	me, err := s.NewClient(trial).Me(ctx)
	switch {
	case err == nil && me.IsSignedIn && me.Username != "":
		out.Username, out.Verified = me.Username, true
	case err == nil || authFailed(err):
		return out, &SignInError{
			Message: fmt.Sprintf("LeetCode does not accept the sign-in from %s (%s). Sign in to leetcode.com in %s again, then run leet signin.", b.Name, res.ProfileLabel(), b.Name),
			Cause:   errRejectedFromBrowser,
		}
	default:
		out.CheckErr = err
	}
	if err := config.SetCookies(s.Paths, res.Session.Value, res.CSRF.Value); err != nil {
		return out, err
	}
	_ = s.saveSignIn(res)
	s.forgetProfile()
	return out, nil
}

// ExpiryText is "Jan 6, 2027", or "when the browser closes" for a session cookie.
func ExpiryText(t time.Time) string {
	if t.IsZero() {
		return "when the browser closes"
	}
	return t.Local().Format("Jan 2, 2006")
}

// SignInCommand is `leet signin [--profile NAME]` (and `ssh leet signin`):
// it reads the browser, saves the cookies and writes one line about it to w.
func SignInCommand(ctx context.Context, s *Service, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("signin", flag.ContinueOnError)
	fs.SetOutput(w)
	profile := fs.String("profile", "", `Chrome profile folder to read ("Default", "Profile 1"); default: the one signed in to leetcode.com`)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("leet signin takes no arguments besides --profile (got %q)", fs.Arg(0))
	}
	cfg := s.Config()
	src := cfg.CookieSource
	if !cfg.AutoSignIn() {
		src = config.DefaultCookieSource
	}
	b, ok := browser.Lookup(src)
	if !ok {
		b = browser.Browsers[0]
	}
	fmt.Fprintf(w, "Reading your leetcode.com sign-in from %s. macOS may ask for access to %q in your\n", b.Name, b.Keychain)
	fmt.Fprintln(w, "Keychain: enter your Mac password and choose Always Allow.")
	res, err := s.SignIn(ctx, *profile)
	if err != nil {
		var se *SignInError
		if errors.As(err, &se) {
			return errors.New(se.Message + "\n" + "Or paste the cookies by hand: set cookie_source = \"manual\" in " + s.Paths.ConfigFile + " (the steps are in that file).")
		}
		return err
	}
	where := fmt.Sprintf("%s (%s)", res.Browser, browser.ProfileLabel(res.Profile))
	if res.Verified {
		fmt.Fprintf(w, "Signed in as %s from %s, session cookie expires %s.\n", res.Username, where, ExpiryText(res.Expires))
	} else {
		fmt.Fprintf(w, "Saved the sign-in from %s (session cookie expires %s), but could not check it with LeetCode: %v\n", where, ExpiryText(res.Expires), res.CheckErr)
	}
	if !cfg.AutoSignIn() {
		fmt.Fprintln(w, `cookie_source is "manual" in config.toml, so leet will not refresh these by itself; delete that line to let it.`)
	} else {
		fmt.Fprintln(w, "leet reads "+b.Name+" again by itself when LeetCode stops accepting the cookies.")
	}
	return nil
}
