package browser

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testPassword = "test-keychain-password"

var testNow = time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)

// fixtureCookie is a row to put in a fixture Cookies database.
type fixtureCookie struct {
	host, name, value string
	expires           time.Time
	plain             bool // store in value, not encrypted_value
}

// makeDB builds a Chrome-like Cookies file at path with the given meta version.
// With wal set, the rows stay in the -wal file: the returned func closes the
// database (and so checkpoints it) and must be called after the copy is read.
func makeDB(t *testing.T, path string, version int, wal bool, cookies ...fixtureCookie) func() {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if wal {
		exec(`PRAGMA journal_mode=WAL`)
		exec(`PRAGMA wal_autocheckpoint=0`)
	}
	exec(`CREATE TABLE meta(key LONGVARCHAR NOT NULL UNIQUE PRIMARY KEY, value LONGVARCHAR)`)
	exec(`CREATE TABLE cookies(creation_utc INTEGER NOT NULL, host_key TEXT NOT NULL, top_frame_site_key TEXT NOT NULL DEFAULT '',
		name TEXT NOT NULL, value TEXT NOT NULL, encrypted_value BLOB NOT NULL DEFAULT '', path TEXT NOT NULL DEFAULT '/',
		expires_utc INTEGER NOT NULL, is_secure INTEGER NOT NULL DEFAULT 1, is_httponly INTEGER NOT NULL DEFAULT 0,
		last_access_utc INTEGER NOT NULL DEFAULT 0, has_expires INTEGER NOT NULL DEFAULT 1)`)
	exec(`INSERT INTO meta(key, value) VALUES ('version', ?)`, version)
	key, err := DeriveKey(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	add := func(c fixtureCookie) {
		if c.plain {
			exec(`INSERT INTO cookies(creation_utc, host_key, name, value, encrypted_value, expires_utc) VALUES (1, ?, ?, ?, x'', ?)`,
				c.host, c.name, c.value, ToChromeTime(c.expires))
			return
		}
		plain := []byte(c.value)
		if version >= 24 {
			h := sha256.Sum256([]byte(c.host))
			plain = append(h[:], plain...)
		}
		enc, err := Encrypt(key, plain)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO cookies(creation_utc, host_key, name, value, encrypted_value, expires_utc) VALUES (1, ?, ?, '', ?, ?)`,
			c.host, c.name, append([]byte("v10"), enc...), ToChromeTime(c.expires))
	}
	// Noise: another site's cookie with the same name.
	add(fixtureCookie{host: ".example.com", name: SessionCookie, value: "not-leetcode", expires: testNow.Add(999 * time.Hour)})
	for _, c := range cookies {
		add(c)
	}
	if wal {
		return func() { db.Close() }
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return func() {}
}

func leetCookies(session, csrf string, exp time.Time) []fixtureCookie {
	return []fixtureCookie{
		{host: ".leetcode.com", name: SessionCookie, value: session, expires: exp},
		{host: ".leetcode.com", name: CSRFCookie, value: csrf, expires: exp.Add(300 * 24 * time.Hour)},
	}
}

type pwCounter struct{ calls int }

func (p *pwCounter) fn(_ context.Context, service string) (string, error) {
	p.calls++
	if service != "Chrome Safe Storage" {
		return "", ErrKeychain
	}
	return testPassword, nil
}

func newReader(t *testing.T) (*Reader, *pwCounter, string) {
	home := t.TempDir()
	r := New(home)
	pc := &pwCounter{}
	r.Password = pc.fn
	r.Now = func() time.Time { return testNow }
	return r, pc, filepath.Join(r.Root, "Google", "Chrome")
}

var chrome, _ = Lookup("chrome")

func TestReadVersions(t *testing.T) {
	for _, v := range []int{23, 24} {
		t.Run("meta"+string(rune('0'+v/10))+string(rune('0'+v%10)), func(t *testing.T) {
			r, pc, dir := newReader(t)
			exp := testNow.Add(14 * 24 * time.Hour)
			makeDB(t, filepath.Join(dir, "Default", "Cookies"), v, false, leetCookies("sess-value", "csrf-value", exp)...)()
			res, err := r.Read(context.Background(), chrome, "")
			if err != nil {
				t.Fatal(err)
			}
			if res.Session.Value != "sess-value" || res.CSRF.Value != "csrf-value" {
				t.Errorf("wrong values (lengths %d, %d)", len(res.Session.Value), len(res.CSRF.Value))
			}
			if !res.Session.Expires.Equal(exp) || res.Profile != "Default" || res.ProfileLabel() != "Default profile" {
				t.Errorf("expires %v profile %q", res.Session.Expires, res.Profile)
			}
			if pc.calls != 1 {
				t.Errorf("keychain asked %d times, want 1", pc.calls)
			}
			if strings.Contains(res.Session.String(), "sess-value") {
				t.Error("Cookie.String shows the value")
			}
		})
	}
}

func TestWrongHashPrefixIsDecryptError(t *testing.T) {
	// A version-23 database read as 24 has no hash prefix: must not pass silently.
	r, _, dir := newReader(t)
	db := filepath.Join(dir, "Default", "Cookies")
	makeDB(t, db, 23, false, leetCookies("a-session-value-long-enough-to-fill-32-bytes-of-hash", "c", testNow.Add(time.Hour))...)()
	conn, _ := sql.Open("sqlite", "file:"+db)
	if _, err := conn.Exec(`UPDATE meta SET value = '24' WHERE key = 'version'`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if _, err := r.Read(context.Background(), chrome, ""); !errors.Is(err, ErrDecrypt) {
		t.Errorf("err = %v, want ErrDecrypt", err)
	}
}

func TestPlainValueNeedsNoKeychain(t *testing.T) {
	r, pc, dir := newReader(t)
	exp := testNow.Add(time.Hour)
	makeDB(t, filepath.Join(dir, "Default", "Network", "Cookies"), 24, false,
		fixtureCookie{host: ".leetcode.com", name: SessionCookie, value: "plain-sess", expires: exp, plain: true},
		fixtureCookie{host: "leetcode.com", name: CSRFCookie, value: "plain-csrf", plain: true}, // session cookie: no expiry
	)()
	res, err := r.Read(context.Background(), chrome, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Session.Value != "plain-sess" || res.CSRF.Value != "plain-csrf" || !res.CSRF.Expires.IsZero() || pc.calls != 0 {
		t.Errorf("plain read wrong (keychain calls %d)", pc.calls)
	}
}

func TestProfileSelection(t *testing.T) {
	r, _, dir := newReader(t)
	makeDB(t, filepath.Join(dir, "Default", "Cookies"), 24, false, leetCookies("old", "c1", testNow.Add(2*24*time.Hour))...)()
	makeDB(t, filepath.Join(dir, "Profile 1", "Cookies"), 24, false, leetCookies("new", "c2", testNow.Add(10*24*time.Hour))...)()
	makeDB(t, filepath.Join(dir, "Profile 2", "Cookies"), 24, false)() // no leetcode cookies
	_ = os.MkdirAll(filepath.Join(dir, "System Profile"), 0o700)
	if got := r.Profiles(chrome); strings.Join(got, ",") != "Default,Profile 1,Profile 2" {
		t.Errorf("profiles = %v", got)
	}
	res, err := r.Read(context.Background(), chrome, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "Profile 1" || res.Session.Value != "new" || res.ProfileLabel() != "Profile 1" {
		t.Errorf("picked %q", res.Profile)
	}
	res, err = r.Read(context.Background(), chrome, "Default")
	if err != nil || res.Session.Value != "old" {
		t.Errorf("forced profile: %v", err)
	}
	if _, err := r.Read(context.Background(), chrome, "Profile 2"); !errors.Is(err, ErrNoCookies) {
		t.Errorf("Profile 2: %v, want ErrNoCookies", err)
	}
	if _, err := r.Read(context.Background(), chrome, "Profile 9"); !errors.Is(err, ErrNoProfile) {
		t.Errorf("Profile 9: %v, want ErrNoProfile", err)
	}
}

func TestExpiredAndMissing(t *testing.T) {
	r, pc, dir := newReader(t)
	makeDB(t, filepath.Join(dir, "Default", "Cookies"), 24, false, leetCookies("gone", "c", testNow.Add(-time.Hour))...)()
	if _, err := r.Read(context.Background(), chrome, ""); !errors.Is(err, ErrExpired) {
		t.Errorf("expired: %v", err)
	}
	if pc.calls != 0 {
		t.Error("expired cookies should not need the keychain")
	}

	r2, _, dir2 := newReader(t)
	makeDB(t, filepath.Join(dir2, "Default", "Cookies"), 24, false,
		fixtureCookie{host: ".leetcode.com", name: CSRFCookie, value: "only-csrf", expires: testNow.Add(time.Hour)})()
	if _, err := r2.Read(context.Background(), chrome, ""); !errors.Is(err, ErrNoCookies) {
		t.Errorf("missing session: %v", err)
	}

	r3, _, _ := newReader(t)
	if _, err := r3.Read(context.Background(), chrome, ""); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("no chrome: %v", err)
	}
}

func TestKeychainDenied(t *testing.T) {
	r, _, dir := newReader(t)
	makeDB(t, filepath.Join(dir, "Default", "Cookies"), 24, false, leetCookies("s", "c", testNow.Add(time.Hour))...)()
	r.Password = func(context.Context, string) (string, error) { return "", errors.New("user said no") }
	if _, err := r.Read(context.Background(), chrome, ""); !errors.Is(err, ErrKeychain) {
		t.Errorf("err = %v, want ErrKeychain", err)
	}
	r.Password = func(context.Context, string) (string, error) { return "a-different-password", nil }
	if _, err := r.Read(context.Background(), chrome, ""); !errors.Is(err, ErrDecrypt) {
		t.Errorf("wrong password: %v, want ErrDecrypt", err)
	}
}

func TestWALCopy(t *testing.T) {
	r, _, dir := newReader(t)
	db := filepath.Join(dir, "Default", "Cookies")
	closeDB := makeDB(t, db, 24, true, leetCookies("in-wal", "c", testNow.Add(time.Hour))...)
	defer closeDB()
	if fi, err := os.Stat(db + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("fixture has no WAL: %v", err)
	}
	// The main file alone does not have the rows yet.
	alone := filepath.Join(t.TempDir(), "Cookies")
	if err := copyFile(db, alone); err != nil {
		t.Fatal(err)
	}
	if pr, err := queryRows(alone); err == nil && pr.session != nil {
		t.Fatal("rows reached the main file; the test would prove nothing")
	}
	res, err := r.Read(context.Background(), chrome, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Session.Value != "in-wal" {
		t.Error("WAL rows not read")
	}
	fp := r.Fingerprint(chrome)
	if fp == "" || !strings.Contains(fp, "Cookies-wal") {
		t.Errorf("fingerprint = %q", fp)
	}
}

func TestChromeTime(t *testing.T) {
	if !ChromeTime(0).IsZero() {
		t.Error("0 should be a session cookie")
	}
	// 2027-01-06 00:00:00 UTC
	want := time.Date(2027, 1, 6, 0, 0, 0, 0, time.UTC)
	if got := ChromeTime(13443667200000000); !got.Equal(want) {
		t.Errorf("ChromeTime = %v, want %v", got, want)
	}
	if ToChromeTime(want) != 13443667200000000 {
		t.Errorf("ToChromeTime = %d", ToChromeTime(want))
	}
}

func TestKeychainPasswordErrors(t *testing.T) {
	// A stand-in for /usr/bin/security; the real Keychain is never touched.
	dir := t.TempDir()
	stub := filepath.Join(dir, "security")
	old := SecurityPath
	t.Cleanup(func() { SecurityPath = old })
	SecurityPath = stub
	write := func(script string) {
		if err := os.WriteFile(stub, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(`[ "$1 $2 $3 $4" = "find-generic-password -w -s Chrome Safe Storage" ] || exit 9; echo "pw-from-stub"`)
	if pw, err := KeychainPassword(context.Background(), "Chrome Safe Storage"); err != nil || pw != "pw-from-stub" {
		t.Errorf("stub password: err %v", err)
	}
	for code, want := range map[string]string{
		`echo "The specified item could not be found in the keychain." >&2; exit 44`: "no \"Chrome Safe Storage\" item",
		`echo "User interaction is not allowed." >&2; exit 51`:                       "leet signin",
		`exit 128`: "denied",
		`exit 3`:   "status 3",
	} {
		write(code)
		_, err := KeychainPassword(context.Background(), "Chrome Safe Storage")
		if !errors.Is(err, ErrKeychain) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", code, err, want)
		}
	}
}
