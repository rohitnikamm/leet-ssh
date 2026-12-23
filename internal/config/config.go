// Package config loads ~/.config/leet/config.toml and knows where leet keeps
// its files.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// DefaultListen is where `leet serve` listens unless config.toml says otherwise.
const DefaultListen = "127.0.0.1:23234"

// Paths are the files and folders leet reads and writes.
type Paths struct {
	Home         string // the user's home folder
	ConfigDir    string // ~/.config/leet
	ConfigFile   string // ~/.config/leet/config.toml
	CacheDir     string // ~/.config/leet/cache
	StateFile    string // ~/.config/leet/state.json (per-problem language, custom input)
	HostKey      string // ~/.config/leet/host_ed25519
	AuthKeys     string // ~/.config/leet/authorized_keys
	GitHubKeys   string // ~/.config/leet/github_keys (cached copy of github.com/<user>.keys)
	SolutionsDir string // ~/leet/solutions
	SSHPubKey    string // ~/.ssh/id_ed25519.pub
}

// PathsFor builds the paths under a home folder.
func PathsFor(home string) Paths {
	cfg := filepath.Join(home, ".config", "leet")
	return Paths{
		Home:         home,
		ConfigDir:    cfg,
		ConfigFile:   filepath.Join(cfg, "config.toml"),
		CacheDir:     filepath.Join(cfg, "cache"),
		StateFile:    filepath.Join(cfg, "state.json"),
		HostKey:      filepath.Join(cfg, "host_ed25519"),
		AuthKeys:     filepath.Join(cfg, "authorized_keys"),
		GitHubKeys:   filepath.Join(cfg, "github_keys"),
		SolutionsDir: filepath.Join(home, "leet", "solutions"),
		SSHPubKey:    filepath.Join(home, ".ssh", "id_ed25519.pub"),
	}
}

// DefaultPaths uses $LEET_HOME if set (handy for tests), else the user's home.
func DefaultPaths() (Paths, error) {
	if h := os.Getenv("LEET_HOME"); h != "" {
		return PathsFor(h), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	return PathsFor(home), nil
}

// Config is the contents of config.toml.
type Config struct {
	LeetcodeSession string `toml:"leetcode_session"`
	CSRFToken       string `toml:"csrftoken"`
	Listen          string `toml:"listen"`
	Editor          string `toml:"editor"`
	DefaultLanguage string `toml:"default_language"`
	GitHubKeysUser  string `toml:"github_keys_user"`
}

// SignedIn reports whether both LeetCode cookies are filled in.
func (c Config) SignedIn() bool {
	return strings.TrimSpace(c.LeetcodeSession) != "" && strings.TrimSpace(c.CSRFToken) != ""
}

func (c *Config) applyDefaults() {
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if c.DefaultLanguage == "" {
		c.DefaultLanguage = "python3"
	}
	c.LeetcodeSession = strings.TrimSpace(c.LeetcodeSession)
	c.CSRFToken = strings.TrimSpace(c.CSRFToken)
}

// Template is written to config.toml the first time leet runs.
const Template = `# leet configuration
#
# LeetCode sign-in: leet talks to LeetCode as you, using two cookies from your
# browser. Paste their values between the quotes below. Never share this file.
#
#   1. Open https://leetcode.com in Chrome or Safari and sign in.
#   2. Open the developer tools:
#        Chrome: View > Developer > Developer Tools (Cmd+Option+I),
#                then the Application tab > Storage > Cookies > https://leetcode.com
#        Safari: turn on Settings > Advanced > "Show features for web developers",
#                then Develop > Show Web Inspector (Cmd+Option+I),
#                then the Storage tab > Cookies > leetcode.com
#   3. Find the row named LEETCODE_SESSION, double-click its Value, copy it,
#      and paste it into leetcode_session below.
#   4. Do the same for the row named csrftoken, into csrftoken below.
#
# The cookies last a few weeks. When Run/Submit says you are signed out,
# copy them again. leet reads this file again for every new SSH session,
# so there is no need to restart it.
leetcode_session = ""
csrftoken = ""

# Address the SSH server listens on.
listen = "127.0.0.1:23234"

# Editor used by the e key. Empty means $EDITOR, then vim.
editor = ""

# Language for problems you have not picked one for (a LeetCode language slug:
# python3, cpp, java, golang, rust, javascript, typescript, ...).
default_language = "python3"

# Extra SSH keys allowed in: the public keys of this GitHub user, fetched at
# start-up and cached. Empty turns it off.
github_keys_user = "rohitnikamm"
`

// Load reads config.toml, creating it from Template (mode 0600) if missing.
func Load(p Paths) (Config, error) {
	if err := os.MkdirAll(p.ConfigDir, 0o700); err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(p.ConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(p.ConfigFile, []byte(Template), 0o600); err != nil {
			return Config{}, err
		}
		data = []byte(Template)
	} else if err != nil {
		return Config{}, err
	}
	return Parse(data)
}

// Parse decodes config.toml contents and fills in defaults.
func Parse(data []byte) (Config, error) {
	var c Config
	if _, err := toml.Decode(string(data), &c); err != nil {
		return Config{}, fmt.Errorf("config.toml: %w", err)
	}
	c.applyDefaults()
	return c, nil
}
