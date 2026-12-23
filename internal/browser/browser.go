// Package browser reads the leetcode.com sign-in cookies (LEETCODE_SESSION and
// csrftoken) out of a Chromium-based browser on macOS: Chrome first, and Brave,
// Edge, Arc and Chromium, which keep their cookies the same way.
//
// Chrome keeps cookies in an SQLite file per profile,
// ~/Library/Application Support/Google/Chrome/<Profile>/Cookies, with values
// encrypted by a key derived from the "Chrome Safe Storage" password in the
// login Keychain. Reading that password makes macOS ask once ("Always Allow").
//
// Nothing in this package logs or prints cookie values.
package browser

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite" // pure-Go SQLite, so leet stays cgo-free
)

// Names of the two cookies leet needs.
const (
	SessionCookie = "LEETCODE_SESSION"
	CSRFCookie    = "csrftoken"
)

// Browser says where a Chromium-based browser keeps its profiles and which
// Keychain item holds its cookie password.
type Browser struct {
	ID       string // chrome, brave, edge, arc, chromium (the cookie_source value)
	Name     string // Chrome
	Dir      string // under ~/Library/Application Support
	Keychain string // Keychain service, "Chrome Safe Storage"
}

// Browsers are the ones leet knows, Chrome first.
var Browsers = []Browser{
	{ID: "chrome", Name: "Chrome", Dir: "Google/Chrome", Keychain: "Chrome Safe Storage"},
	{ID: "brave", Name: "Brave", Dir: "BraveSoftware/Brave-Browser", Keychain: "Brave Safe Storage"},
	{ID: "edge", Name: "Edge", Dir: "Microsoft Edge", Keychain: "Microsoft Edge Safe Storage"},
	{ID: "arc", Name: "Arc", Dir: "Arc/User Data", Keychain: "Arc Safe Storage"},
	{ID: "chromium", Name: "Chromium", Dir: "Chromium", Keychain: "Chromium Safe Storage"},
}

// Lookup finds a browser by its cookie_source id.
func Lookup(id string) (Browser, bool) {
	for _, b := range Browsers {
		if b.ID == strings.ToLower(strings.TrimSpace(id)) {
			return b, true
		}
	}
	return Browser{}, false
}

// Errors, so callers can say what to do. They never contain cookie values.
var (
	ErrNotInstalled = errors.New("browser not installed")
	ErrNoProfile    = errors.New("no such browser profile")
	ErrNoCookies    = errors.New("not signed in to leetcode.com in the browser")
	ErrExpired      = errors.New("the leetcode.com sign-in in the browser has expired")
	ErrKeychain     = errors.New("the macOS Keychain did not hand over the browser's cookie password")
	ErrDecrypt      = errors.New("could not decrypt the browser's cookies")
)

// Cookie is one decrypted cookie. Expires is zero for a session cookie.
type Cookie struct {
	Name    string
	Value   string
	Expires time.Time
}

// String never shows the value.
func (c Cookie) String() string { return c.Name + " (value hidden)" }

// Result is what Read found.
type Result struct {
	Browser Browser
	Profile string // "Default", "Profile 1"
	Session Cookie
	CSRF    Cookie
}

// ProfileLabel is "Default profile" or "Profile 1".
func (r Result) ProfileLabel() string { return ProfileLabel(r.Profile) }

// ProfileLabel is "Default profile" for Default, else the folder name.
func ProfileLabel(p string) string {
	if p == "Default" {
		return "Default profile"
	}
	return p
}

// PasswordFunc returns the Keychain password for a service ("Chrome Safe Storage").
type PasswordFunc func(ctx context.Context, service string) (string, error)

// Reader reads cookies. The zero value is not usable; use New.
type Reader struct {
	Root     string // ~/Library/Application Support
	Password PasswordFunc
	Now      func() time.Time
}

// New returns a Reader for the user's home folder that asks the real Keychain.
func New(home string) *Reader {
	return &Reader{
		Root:     filepath.Join(home, "Library", "Application Support"),
		Password: KeychainPassword,
		Now:      time.Now,
	}
}

// SecurityPath is the macOS Keychain command line tool (tests swap it).
var SecurityPath = "/usr/bin/security"

// KeychainPassword asks the login Keychain for a generic password with
// `security find-generic-password -w -s <service>`. The first time, macOS
// shows a prompt; "Always Allow" makes later reads silent.
func KeychainPassword(ctx context.Context, service string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, SecurityPath, "find-generic-password", "-w", "-s", service)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		switch {
		case errors.As(err, &ee) && ee.ExitCode() == 44, strings.Contains(stderr.String(), "could not be found"):
			return "", fmt.Errorf("%w: there is no %q item in the login Keychain", ErrKeychain, service)
		case errors.As(err, &ee) && (ee.ExitCode() == 51 || ee.ExitCode() == 36 || strings.Contains(stderr.String(), "nteraction")):
			return "", fmt.Errorf("%w: macOS could not show its prompt here (run leet signin once in a terminal and choose Always Allow)", ErrKeychain)
		case errors.As(err, &ee) && ee.ExitCode() == 128:
			return "", fmt.Errorf("%w: the prompt was denied", ErrKeychain)
		case errors.As(err, &ee):
			return "", fmt.Errorf("%w: security exited with status %d", ErrKeychain, ee.ExitCode())
		}
		return "", fmt.Errorf("%w: %v", ErrKeychain, err)
	}
	pw := strings.TrimRight(string(out), "\r\n")
	if pw == "" {
		return "", fmt.Errorf("%w: the %q item is empty", ErrKeychain, service)
	}
	return pw, nil
}

// browserDir is where b keeps its profiles.
func (r *Reader) browserDir(b Browser) string {
	return filepath.Join(r.Root, filepath.FromSlash(b.Dir))
}

// Installed reports whether b has a profile folder.
func (r *Reader) Installed(b Browser) bool {
	fi, err := os.Stat(r.browserDir(b))
	return err == nil && fi.IsDir()
}

// Profiles lists b's profile folders that have a cookie file: Default, Profile 1, ...
func (r *Reader) Profiles(b Browser) []string {
	entries, err := os.ReadDir(r.browserDir(b))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() || (n != "Default" && !strings.HasPrefix(n, "Profile ")) {
			continue
		}
		if r.cookieFile(b, n) != "" {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i] == "Default") != (out[j] == "Default") {
			return out[i] == "Default"
		}
		return out[i] < out[j]
	})
	return out
}

// cookieFile is <profile>/Network/Cookies or <profile>/Cookies, the newer if both exist.
func (r *Reader) cookieFile(b Browser, profile string) string {
	best, bestT := "", time.Time{}
	for _, p := range []string{
		filepath.Join(r.browserDir(b), profile, "Network", "Cookies"),
		filepath.Join(r.browserDir(b), profile, "Cookies"),
	} {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		mt := latestMTime(p, fi.ModTime())
		if best == "" || mt.After(bestT) {
			best, bestT = p, mt
		}
	}
	return best
}

func latestMTime(db string, t time.Time) time.Time {
	if fi, err := os.Stat(db + "-wal"); err == nil && fi.ModTime().After(t) {
		return fi.ModTime()
	}
	return t
}

// Fingerprint changes whenever any of b's cookie files change. Callers use it
// to skip re-reading when nothing could have changed.
func (r *Reader) Fingerprint(b Browser) string {
	var parts []string
	for _, p := range r.Profiles(b) {
		f := r.cookieFile(b, p)
		for _, x := range []string{f, f + "-wal", f + "-journal"} {
			if fi, err := os.Stat(x); err == nil {
				parts = append(parts, fmt.Sprintf("%s:%d:%d", x, fi.Size(), fi.ModTime().UnixNano()))
			}
		}
	}
	return strings.Join(parts, "|")
}

// row is one cookie row, still encrypted.
type row struct {
	host      string
	name      string
	value     string
	encrypted []byte
	expires   time.Time // zero: session cookie
}

type profileRows struct {
	profile string
	version int
	session *row
	csrf    *row
}

// Read finds the leetcode.com cookies in b. With profile empty it picks the
// profile whose LEETCODE_SESSION expires last; otherwise only that profile.
func (r *Reader) Read(ctx context.Context, b Browser, profile string) (Result, error) {
	if !r.Installed(b) {
		return Result{}, fmt.Errorf("%w: %s (no %s)", ErrNotInstalled, b.Name, r.browserDir(b))
	}
	profiles := r.Profiles(b)
	if profile != "" {
		found := false
		for _, p := range profiles {
			found = found || p == profile
		}
		if !found {
			return Result{}, fmt.Errorf("%w: %s has no profile %q with cookies (found: %s)", ErrNoProfile, b.Name, profile, strings.Join(profiles, ", "))
		}
		profiles = []string{profile}
	}
	now := r.Now()
	var best *profileRows
	expired := false
	var readErrs []error
	for _, p := range profiles {
		pr, err := r.readProfile(b, p)
		if err != nil {
			readErrs = append(readErrs, fmt.Errorf("%s: %w", p, err))
			continue
		}
		if pr.session == nil || pr.csrf == nil {
			continue
		}
		if isExpired(pr.session, now) || isExpired(pr.csrf, now) {
			expired = true
			continue
		}
		if best == nil || laterExpiry(pr.session.expires, best.session.expires) {
			best = pr
		}
	}
	if best == nil {
		switch {
		case expired:
			return Result{}, fmt.Errorf("%w (%s)", ErrExpired, b.Name)
		case len(readErrs) > 0 && len(readErrs) == len(profiles):
			return Result{}, fmt.Errorf("could not read %s's cookie file: %w", b.Name, errors.Join(readErrs...))
		}
		return Result{}, fmt.Errorf("%w (%s)", ErrNoCookies, b.Name)
	}

	var key []byte
	keyFor := func() ([]byte, error) {
		if key != nil {
			return key, nil
		}
		pw, err := r.Password(ctx, b.Keychain)
		if err != nil {
			if !errors.Is(err, ErrKeychain) {
				err = fmt.Errorf("%w: %v", ErrKeychain, err)
			}
			return nil, err
		}
		key, err = DeriveKey(pw)
		return key, err
	}
	res := Result{Browser: b, Profile: best.profile}
	for _, c := range []struct {
		row *row
		out *Cookie
	}{{best.session, &res.Session}, {best.csrf, &res.CSRF}} {
		v, err := decryptRow(c.row, best.version, keyFor)
		if err != nil {
			return Result{}, err
		}
		*c.out = Cookie{Name: c.row.name, Value: v, Expires: c.row.expires}
	}
	return res, nil
}

func isExpired(r *row, now time.Time) bool { return !r.expires.IsZero() && !r.expires.After(now) }

// laterExpiry: a session cookie (zero) counts as later than any date.
func laterExpiry(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return a.IsZero() && !b.IsZero()
	}
	return a.After(b)
}

// readProfile copies the profile's cookie file (Chrome keeps it locked) and
// reads the leetcode.com rows from the copy.
func (r *Reader) readProfile(b Browser, profile string) (*profileRows, error) {
	src := r.cookieFile(b, profile)
	if src == "" {
		return nil, errors.New("no cookie file")
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ { // Chrome may write mid-copy; try once more
		pr, err := readCopy(src)
		if err == nil {
			pr.profile = profile
			return pr, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func readCopy(src string) (*profileRows, error) {
	dir, err := os.MkdirTemp("", "leet-cookies-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	dst := filepath.Join(dir, "Cookies")
	if err := copyFile(src, dst); err != nil {
		return nil, err
	}
	for _, sfx := range []string{"-wal", "-journal"} {
		if _, err := os.Stat(src + sfx); err == nil {
			if err := copyFile(src+sfx, dst+sfx); err != nil {
				return nil, err
			}
		}
	}
	return queryRows(dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func queryRows(path string) (*profileRows, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(2000)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	pr := &profileRows{}
	var ver string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'version'`).Scan(&ver); err == nil {
		fmt.Sscan(ver, &pr.version)
	}
	rows, err := db.Query(`SELECT host_key, name, value, encrypted_value, expires_utc FROM cookies
		WHERE host_key IN ('.leetcode.com', 'leetcode.com') AND name IN (?, ?)`, SessionCookie, CSRFCookie)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rw row
		var exp int64
		if err := rows.Scan(&rw.host, &rw.name, &rw.value, &rw.encrypted, &exp); err != nil {
			return nil, err
		}
		rw.expires = ChromeTime(exp)
		slot := &pr.session
		if rw.name == CSRFCookie {
			slot = &pr.csrf
		}
		if *slot == nil || laterExpiry(rw.expires, (*slot).expires) {
			cp := rw
			*slot = &cp
		}
	}
	return pr, rows.Err()
}

// ChromeTime converts Chrome's expires_utc (microseconds since 1601-01-01 UTC)
// to a time; 0 (a session cookie) is the zero time.
func ChromeTime(us int64) time.Time {
	if us <= 0 {
		return time.Time{}
	}
	const epochDelta = 11644473600 // seconds from 1601-01-01 to 1970-01-01
	return time.Unix(us/1e6-epochDelta, (us%1e6)*1e3).UTC()
}

// ToChromeTime is the inverse of ChromeTime (tests build fixtures with it).
func ToChromeTime(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return (t.Unix()+11644473600)*1e6 + int64(t.Nanosecond()/1e3)
}

// DeriveKey turns the Keychain password into the AES key, as Chrome does on macOS.
func DeriveKey(password string) ([]byte, error) {
	return pbkdf2.Key(sha1.New, password, []byte("saltysalt"), 1003, 16)
}

var iv = []byte("                ") // 16 spaces

func decryptRow(r *row, version int, key func() ([]byte, error)) (string, error) {
	if len(r.encrypted) == 0 {
		return r.value, nil
	}
	if !strings.HasPrefix(string(r.encrypted), "v10") {
		return "", fmt.Errorf("%w: %s uses an encryption format leet does not know", ErrDecrypt, r.name)
	}
	k, err := key()
	if err != nil {
		return "", err
	}
	plain, err := Decrypt(k, r.encrypted[3:])
	if err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrDecrypt, r.name, err)
	}
	if version >= 24 {
		// Since meta version 24 the plaintext starts with SHA256(host_key).
		if len(plain) < sha256.Size {
			return "", fmt.Errorf("%w: %s is too short", ErrDecrypt, r.name)
		}
		h := sha256.Sum256([]byte(r.host))
		if string(plain[:sha256.Size]) != string(h[:]) {
			return "", fmt.Errorf("%w: %s does not belong to %s (wrong key?)", ErrDecrypt, r.name, r.host)
		}
		plain = plain[sha256.Size:]
	}
	if !utf8.Valid(plain) || strings.ContainsAny(string(plain), "\x00\r\n") {
		return "", fmt.Errorf("%w: %s decrypted to garbage (wrong key?)", ErrDecrypt, r.name)
	}
	return string(plain), nil
}

// Decrypt is AES-128-CBC with Chrome's fixed IV and PKCS#7 padding.
func Decrypt(key, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, errors.New("not a whole number of AES blocks")
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	n := int(out[len(out)-1])
	if n == 0 || n > aes.BlockSize || n > len(out) {
		return nil, errors.New("bad padding (wrong key?)")
	}
	for _, b := range out[len(out)-n:] {
		if int(b) != n {
			return nil, errors.New("bad padding (wrong key?)")
		}
	}
	return out[:len(out)-n], nil
}

// Encrypt is the inverse of Decrypt (tests build fixtures with it).
func Encrypt(key, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	n := aes.BlockSize - len(plain)%aes.BlockSize
	buf := append(append([]byte{}, plain...), make([]byte, n)...)
	for i := len(plain); i < len(buf); i++ {
		buf[i] = byte(n)
	}
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(buf, buf)
	return buf, nil
}
