package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCreatesTemplate(t *testing.T) {
	p := PathsFor(t.TempDir())
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.SignedIn() || c.LeetcodeSession != "" || c.CSRFToken != "" {
		t.Errorf("fresh config should be signed out: %+v", c)
	}
	if c.Listen != DefaultListen || c.DefaultLanguage != "python3" || c.GitHubKeysUser != "rohitnikamm" {
		t.Errorf("defaults = %+v", c)
	}
	fi, err := os.Stat(p.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("config.toml mode = %v, want 0600", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(p.ConfigFile)
	for _, want := range []string{"LEETCODE_SESSION", "csrftoken", "Developer Tools", "Web Inspector", `leetcode_session = ""`, `cookie_source = "chrome"`, "leet signin", "Always Allow"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("template is missing %q", want)
		}
	}
}

func TestLoadKeepsExisting(t *testing.T) {
	p := PathsFor(t.TempDir())
	if err := os.MkdirAll(p.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := "leetcode_session = \"  abc \"\ncsrftoken = \"def\"\nlisten = \"127.0.0.1:2222\"\neditor = \"nvim\"\n"
	if err := os.WriteFile(p.ConfigFile, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !c.SignedIn() || c.LeetcodeSession != "abc" || c.Listen != "127.0.0.1:2222" || c.Editor != "nvim" || c.DefaultLanguage != "python3" {
		t.Errorf("config = %+v", c)
	}
	if c.GitHubKeysUser != "" {
		t.Errorf("a removed github_keys_user line should mean off, got %q", c.GitHubKeysUser)
	}
}

func TestParseTemplateAndErrors(t *testing.T) {
	c, err := Parse([]byte(Template))
	if err != nil {
		t.Fatal(err)
	}
	if c.SignedIn() {
		t.Error("template should be signed out")
	}
	if _, err := Parse([]byte("leetcode_session = ")); err == nil {
		t.Error("broken toml should fail")
	}
	half, _ := Parse([]byte(`leetcode_session = "x"`))
	if half.SignedIn() {
		t.Error("one cookie is not signed in")
	}
}

func TestPaths(t *testing.T) {
	p := PathsFor("/h")
	if p.ConfigFile != filepath.FromSlash("/h/.config/leet/config.toml") || p.HostKey != filepath.FromSlash("/h/.config/leet/host_ed25519") ||
		p.SolutionsDir != filepath.FromSlash("/h/leet/solutions") || p.CacheDir != filepath.FromSlash("/h/.config/leet/cache") {
		t.Errorf("paths = %+v", p)
	}
	t.Setenv("LEET_HOME", "/x")
	if d, _ := DefaultPaths(); d.Home != "/x" {
		t.Errorf("LEET_HOME ignored: %v", d.Home)
	}
}

func TestCookieSource(t *testing.T) {
	c, _ := Parse([]byte(Template))
	if c.CookieSource != "chrome" || !c.AutoSignIn() || c.ChromeProfile != "" {
		t.Errorf("template: source %q profile %q", c.CookieSource, c.ChromeProfile)
	}
	old, _ := Parse([]byte(`leetcode_session = "a"` + "\n" + `csrftoken = "b"`))
	if old.CookieSource != "chrome" {
		t.Errorf("a config from before cookie_source should default to chrome, got %q", old.CookieSource)
	}
	m, _ := Parse([]byte(`cookie_source = " Manual "` + "\n" + `chrome_profile = "Profile 1"`))
	if m.AutoSignIn() || m.ChromeProfile != "Profile 1" {
		t.Errorf("manual: %+v", m)
	}
}

func TestSetCookies(t *testing.T) {
	p := PathsFor(t.TempDir())
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
	cfg := strings.Replace(Template, `editor = ""`, `editor = "nvim"`, 1)
	if err := os.WriteFile(p.ConfigFile, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetCookies(p, `se"ss\ion`, "csrf1"); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.LeetcodeSession != `se"ss\ion` || c.CSRFToken != "csrf1" || c.Editor != "nvim" || c.CookieSource != "chrome" {
		t.Errorf("after SetCookies: session ok=%v csrf ok=%v editor %q", c.LeetcodeSession == `se"ss\ion`, c.CSRFToken == "csrf1", c.Editor)
	}
	b, _ := os.ReadFile(p.ConfigFile)
	if !strings.Contains(string(b), "leet signin") || strings.Count(string(b), "leetcode_session =") != 1 {
		t.Error("comments lost or key duplicated")
	}
	if fi, _ := os.Stat(p.ConfigFile); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
	// A file without the cookie lines gets them added.
	if err := os.WriteFile(p.ConfigFile, []byte("editor = \"hx\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetCookies(p, "s2", "c2"); err != nil {
		t.Fatal(err)
	}
	c, _ = Load(p)
	if c.LeetcodeSession != "s2" || c.CSRFToken != "c2" || c.Editor != "hx" {
		t.Errorf("appended: editor %q signed in %v", c.Editor, c.SignedIn())
	}
	entries, _ := os.ReadDir(p.ConfigDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".config-") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
}

// Settings round trip: every key the Settings page can change, written
// one at a time, leaves the cookie lines (and every other line) byte for
// byte as they were, the file 0600, and reads back what was written.
func TestSetSettingKeepsSecrets(t *testing.T) {
	p := PathsFor(t.TempDir())
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
	// Test values only, with characters TOML must escape.
	if err := SetCookies(p, `sess"io\n=n`, "csrf-tok=en"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(p.ConfigFile)
	secretLines := func(b []byte) []string {
		var out []string
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "leetcode_session") || strings.HasPrefix(l, "csrftoken") {
				out = append(out, l)
			}
		}
		return out
	}
	want := map[string]string{
		"theme": "rose-pine", "background": "terminal", "snow": "off", "snow_sweep": "on", "panel_backdrop": "frosted",
		"animations": "off", "advent": "off", "images": "blocks", "default_language": "golang", "editor": `nvim -u "my init.lua"`,
		"sync_interval": "5m", "mouse": "on", "ask_provider": "chatgpt",
	}
	for k := range Settable {
		if _, ok := want[k]; !ok {
			t.Errorf("no round trip for %s", k)
		}
	}
	for k, v := range want {
		if err := SetSetting(p, k, v); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
	}
	after, _ := os.ReadFile(p.ConfigFile)
	if a, b := strings.Join(secretLines(before), "\n"), strings.Join(secretLines(after), "\n"); a != b || len(secretLines(after)) != 2 {
		t.Errorf("cookie lines changed:\n%s\n%s", a, b)
	}
	// Only the changed lines differ.
	bl, al := strings.Split(string(before), "\n"), strings.Split(string(after), "\n")
	if len(bl) != len(al) {
		t.Fatalf("%d lines became %d", len(bl), len(al))
	}
	for i := range bl {
		k, _, _ := strings.Cut(bl[i], " =")
		if _, changed := want[k]; !changed && bl[i] != al[i] {
			t.Errorf("line %d changed: %q → %q", i+1, bl[i], al[i])
		}
	}
	if fi, _ := os.Stat(p.ConfigFile); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.LeetcodeSession != `sess"io\n=n` || c.CSRFToken != "csrf-tok=en" || c.Theme != "rose-pine" || c.Editor != `nvim -u "my init.lua"` || c.SyncInterval != "5m" || c.SnowSweep != "on" {
		t.Errorf("read back %q %q %q %q %q", c.Theme, c.Editor, c.SyncInterval, c.SnowSweep, c.Images)
	}
	// Doing it all again changes nothing.
	for k, v := range want {
		_ = SetSetting(p, k, v)
	}
	if again, _ := os.ReadFile(p.ConfigFile); string(again) != string(after) {
		t.Error("a second round trip changed the file")
	}
	// The cookies, other keys and bad values are refused, and the file stays.
	for _, kv := range [][2]string{{"leetcode_session", "x"}, {"csrftoken", "x"}, {"listen", "0.0.0.0:22"}, {"snow", "blizzard"}, {"sync_interval", "1s"}} {
		if err := SetSetting(p, kv[0], kv[1]); err == nil {
			t.Errorf("%s = %s was allowed", kv[0], kv[1])
		} else if strings.Contains(err.Error(), `sess"io`) || strings.Contains(err.Error(), "csrf-tok") {
			t.Errorf("the error shows a cookie: %v", err)
		}
	}
	if again, _ := os.ReadFile(p.ConfigFile); string(again) != string(after) {
		t.Error("a refused write changed the file")
	}
	// No temporary files left behind.
	ents, _ := os.ReadDir(p.ConfigDir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".config-") {
			t.Errorf("left %s", e.Name())
		}
	}
}
