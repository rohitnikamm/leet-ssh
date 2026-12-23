package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func opts(t *testing.T) Options {
	return Options{Home: t.TempDir(), Binary: "/Users/rohit/Developer/leet-ssh/bin/leet", Listen: "127.0.0.1:23234", User: "rohit"}
}

func TestPlist(t *testing.T) {
	o := opts(t)
	p, err := Plist(o)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<string>com.rohit.leet</string>", "<string>/Users/rohit/Developer/leet-ssh/bin/leet</string>",
		"<string>serve</string>", "<key>RunAtLoad</key>\n\t<true/>", "<key>KeepAlive</key>\n\t<true/>", "Library/Logs/leet.log"} {
		if !strings.Contains(p, want) {
			t.Errorf("plist missing %q", want)
		}
	}
}

func TestInstallUninstall(t *testing.T) {
	o := opts(t)
	ssh := filepath.Join(o.Home, ".ssh")
	if err := os.MkdirAll(ssh, 0o700); err != nil {
		t.Fatal(err)
	}
	orig := "Host github.com\n  User git\n"
	cfg := filepath.Join(ssh, "config")
	if err := os.WriteFile(cfg, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(o); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(cfg)
	got := string(b)
	for _, want := range []string{"Host leet", "HostName 127.0.0.1", "Port 23234", "User rohit", "IdentityFile ~/.ssh/id_ed25519", "RequestTTY yes", "Host github.com"} {
		if !strings.Contains(got, want) {
			t.Errorf("ssh config missing %q:\n%s", want, got)
		}
	}
	if fi, _ := os.Stat(cfg); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode changed to %v", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(o.Home, "Library", "LaunchAgents", Label+".plist")); err != nil {
		t.Errorf("plist not written: %v", err)
	}
	// A second install must not add a second block.
	if _, err := Install(o); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(cfg)
	if strings.Count(string(b), "Host leet") != 1 {
		t.Errorf("Host leet added twice:\n%s", b)
	}
	if _, err := Uninstall(o); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(cfg)
	if string(b) != orig {
		t.Errorf("uninstall left:\n%q\nwant:\n%q", b, orig)
	}
	if _, err := os.Stat(filepath.Join(o.Home, "Library", "LaunchAgents", Label+".plist")); !os.IsNotExist(err) {
		t.Error("plist still there")
	}
}

func TestExistingHostLeetLeftAlone(t *testing.T) {
	o := opts(t)
	ssh := filepath.Join(o.Home, ".ssh")
	_ = os.MkdirAll(ssh, 0o700)
	mine := "Host leet\n  HostName example.org\n"
	cfg := filepath.Join(ssh, "config")
	_ = os.WriteFile(cfg, []byte(mine), 0o600)
	if _, err := Install(o); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall(o); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(cfg)
	if string(b) != mine {
		t.Errorf("user's own Host leet was changed:\n%s", b)
	}
}

func TestNoSSHConfigYet(t *testing.T) {
	o := opts(t)
	if _, err := Install(o); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(o.Home, ".ssh", "config")
	b, err := os.ReadFile(cfg)
	if err != nil || !strings.HasPrefix(string(b), beginMarker) {
		t.Fatalf("config = %q err=%v", b, err)
	}
	if _, err := Uninstall(o); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(cfg)
	if strings.TrimSpace(string(b)) != "" {
		t.Errorf("left %q", b)
	}
}
