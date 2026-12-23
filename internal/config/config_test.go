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
