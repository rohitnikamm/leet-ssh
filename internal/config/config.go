// Package config loads ~/.config/leet/config.toml and knows where leet keeps
// its files.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	ReviewFile   string // ~/.config/leet/review.json (the spaced-repetition deck)
	SignInFile   string // ~/.config/leet/signin.json (where the cookies came from, when they expire; no values)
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
		ReviewFile:   filepath.Join(cfg, "review.json"),
		SignInFile:   filepath.Join(cfg, "signin.json"),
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

	// CookieSource is where the cookies come from: "chrome" (the default;
	// also brave, edge, arc, chromium) reads them from the browser and
	// refreshes them when LeetCode stops accepting them; "manual" uses the
	// pasted values as they are.
	CookieSource  string `toml:"cookie_source"`
	ChromeProfile string `toml:"chrome_profile"` // force a browser profile ("Default", "Profile 1"); empty picks

	// Images is how problem diagrams are drawn: "auto" (ask the terminal),
	// "kitty", "iterm2", "sixel", "blocks" or "off".
	Images string `toml:"images"`

	// Theme is the colour theme ("leet", "rose-pine", "tokyo-night", …).
	Theme string `toml:"theme"`
	// Background: "auto" (the terminal's own, unless the theme is light on a
	// dark terminal or the other way round), "terminal", or "theme".
	Background string `toml:"background"`

	// Snow: "auto" (December 1 to January 6), "on" or "off".
	Snow string `toml:"snow"`
	// SnowSweep: "on" lets the mouse sweep snow off (leet then asks the
	// terminal for mouse reporting, which takes the trackpad's scrolling
	// over); "off" (the default) leaves the mouse to the terminal.
	SnowSweep string `toml:"snow_sweep"`
	// Mouse: "on" lets leet take the mouse everywhere but the split editor
	// (click tabs, hints, solutions and buttons; the wheel scrolls the pane
	// under the pointer). "off" (the default) leaves it to the terminal,
	// which keeps its own scrolling and text selection.
	Mouse string `toml:"mouse"`
	// PanelBackdrop: how the list panel (L) covers the page. "solid" (the
	// default) hides it; "frosted" lets its colours glow faintly through,
	// blurred, with no readable text.
	PanelBackdrop string `toml:"panel_backdrop"`
	// Animations: "on" or "off" (off shows every animation's last frame).
	Animations string `toml:"animations"`
	// Advent: "auto" (the December tree on Home) or "off".
	Advent string `toml:"advent"`

	// AskProvider is the tutor a (in a problem) asks: "claude" (the
	// default, through the claude CLI) or "chatgpt" (through codex).
	AskProvider string `toml:"ask_provider"`
	// AskModel picks the tutor's model ("" lets the CLI choose).
	AskModel string `toml:"ask_model"`

	// OfflineLists is what leet saves for offline (leet sync --offline,
	// Settings, and daily in leet serve): "neetcode150", "blind75",
	// "starred" (your LeetCode lists), "recent" (problems you have code or
	// settings for) and "review" (the Review deck). Unset means all five.
	OfflineLists []string `toml:"offline_lists"`

	// SyncInterval is how often leet checks leetcode.com for problems you
	// solved there: "1m", "2m" (the default), "5m", "15m" or "off".
	SyncInterval string `toml:"sync_interval"`

	// ReviewRetention is the share of reviews the Review deck aims for you
	// to get right (FSRS desired retention); 0.9 when unset.
	ReviewRetention float64 `toml:"review_retention"`
}

// Manual is the cookie_source value for hand-pasted cookies.
const Manual = "manual"

// DefaultCookieSource is used when cookie_source is not set.
const DefaultCookieSource = "chrome"

// AutoSignIn reports whether leet reads the cookies from a browser.
func (c Config) AutoSignIn() bool { return c.CookieSource != Manual }

// OfflineSets is offline_lists, or every set when it is unset.
func (c Config) OfflineSets() []string {
	if c.OfflineLists == nil {
		return []string{"neetcode150", "blind75", "starred", "recent", "review"}
	}
	return c.OfflineLists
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
	c.CookieSource = strings.ToLower(strings.TrimSpace(c.CookieSource))
	if c.CookieSource == "" {
		c.CookieSource = DefaultCookieSource
	}
	c.ChromeProfile = strings.TrimSpace(c.ChromeProfile)
}

// Template is written to config.toml the first time leet runs.
const Template = `# leet configuration
#
# LeetCode sign-in. leet talks to LeetCode as you, with two cookies
# (LEETCODE_SESSION and csrftoken). By default it reads them from Chrome:
# sign in to https://leetcode.com in Chrome, then run this once in a terminal:
#
#   leet signin
#
# macOS asks once for access to "Chrome Safe Storage" in your Keychain;
# choose Always Allow. leet writes the cookies below and reads Chrome again by
# itself when LeetCode stops accepting them (they last about two weeks).
#
# Other Chromium browsers work the same way: brave, edge, arc, chromium.
cookie_source = "chrome"

# Chrome profile to read ("Default", "Profile 1", ...). Empty picks the profile
# signed in to leetcode.com whose sign-in lasts longest.
chrome_profile = ""

# The cookies. leet fills these in; never share this file.
#
# To paste them by hand instead, set cookie_source = "manual" (leet then never
# changes them) and copy the two values from your browser:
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
# leet reads this file again for every new SSH session, so there is no need
# to restart it.
leetcode_session = ""
csrftoken = ""

# Address the SSH server listens on.
listen = "127.0.0.1:23234"

# Editor used by e and E. Empty (or "leet") is leet's own editor; "$EDITOR"
# is your SSH session's $EDITOR, then the server's, then vim; anything else
# is a command, such as "vim" or "nvim".
editor = ""

# Language for problems you have not picked one for (a LeetCode language slug:
# python3, cpp, java, golang, rust, javascript, typescript, ...).
default_language = "python3"

# Colours: leet, rose-pine, rose-pine-moon, rose-pine-dawn, tokyo-night,
# tokyo-night-storm, catppuccin-mocha, catppuccin-latte, gruvbox-dark, nord,
# kanagawa, everforest. Pick one live with , in leet.
theme = "leet"
# background: "auto", "terminal" (your terminal's own, see-through like a
# transparent nvim) or "theme" (paint the theme's base colour).
background = "auto"

# Seasonal touches. snow: "auto" (December 1 to January 6), "on", "off"; *
# toggles it for a session. animations: "on" or "off". advent: "auto" (the
# December tree on Home) or "off".
snow = "auto"
# snow_sweep: "on" sweeps snow away where the mouse moves. It needs mouse
# reporting, so your terminal stops scrolling by itself while it snows.
snow_sweep = "off"
# mouse: "on" lets you click tabs, hints, solutions and buttons, and the
# wheel scrolls the pane under the pointer. It needs mouse reporting, so the
# trackpad scrolls leet instead of your terminal and selecting text needs
# Option held. "off" (the default) leaves the mouse to the terminal.
mouse = "off"
# ask_provider: the tutor a asks in a problem: "claude" (the claude CLI) or
# "chatgpt" (the codex CLI), each signed in its own way; leet keeps no keys.
ask_provider = "claude"
# panel_backdrop: how the list panel (L) covers the page: "solid" or
# "frosted" (the page's colours show through blurred, no text).
panel_backdrop = "solid"
animations = "on"
advent = "auto"

# How often leet asks leetcode.com for problems you solved on the website:
# "1m", "2m", "5m", "15m" or "off".
sync_interval = "2m"

# What leet saves for offline (statements, examples, hints, templates,
# images, NeetCode's write-ups): daily in leet serve, or now with
# leet sync --offline. "neetcode150", "blind75", "starred" (your LeetCode
# lists), "recent" (problems you have code for) and "review" (your Review deck).
offline_lists = ["neetcode150", "blind75", "starred", "recent", "review"]

# Review (spaced repetition, FSRS like Anki): how likely you should be to
# solve a problem when it comes back. Higher means more frequent reviews.
review_retention = 0.9

# How diagrams in problem statements are drawn. "auto" asks the terminal:
# Ghostty and kitty get the kitty graphics protocol, iTerm2 and WezTerm inline
# images, sixel terminals sixel, everything else (Terminal.app included)
# coloured blocks. Or force one: "kitty", "iterm2", "sixel", "blocks", "off".
images = "auto"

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

// SetCookies writes new cookie values into config.toml, keeping everything
// else in the file (comments included), and leaves it mode 0600.
func SetCookies(p Paths, session, csrf string) error {
	err := SetValues(p, []string{"leetcode_session", "csrftoken"}, map[string]string{"leetcode_session": session, "csrftoken": csrf})
	if errors.Is(err, errWouldNotParse) {
		// Not the TOML error itself: it quotes the line, which may hold a cookie.
		return errors.New("config.toml would not parse with the new cookies in it; left it as it was")
	}
	return err
}

// Secret keys are never read or written through SetSetting.
var secret = map[string]bool{"leetcode_session": true, "csrftoken": true}

// Settable is every key the Settings page may change, with the values it
// accepts (nil: any value).
var Settable = map[string][]string{
	"theme":            nil,
	"background":       {"auto", "terminal", "theme"},
	"snow":             {"auto", "on", "off"},
	"snow_sweep":       {"on", "off"},
	"mouse":            {"on", "off"},
	"panel_backdrop":   {"solid", "frosted"},
	"animations":       {"on", "off"},
	"advent":           {"auto", "off"},
	"images":           {"auto", "kitty", "iterm2", "sixel", "blocks", "off"},
	"default_language": nil,
	"editor":           nil,
	"sync_interval":    {"1m", "2m", "5m", "15m", "off"},
	"ask_provider":     {"claude", "chatgpt"},
}

// SetSetting writes one key of config.toml, in place and atomically,
// leaving every other line (the cookies included) byte for byte as it
// was. Only the keys in Settable are allowed.
func SetSetting(p Paths, key, value string) error {
	allowed, ok := Settable[key]
	if !ok || secret[key] {
		return fmt.Errorf("%s can't be changed from leet's settings", key)
	}
	if allowed != nil && !slices.Contains(allowed, value) {
		return fmt.Errorf("%s can't be %q", key, value)
	}
	return SetValues(p, []string{key}, map[string]string{key: value})
}

var errWouldNotParse = errors.New("config.toml would not parse with the new values in it; left it as it was")

// SetValues sets top-level string keys in config.toml, in place (comments
// and other lines stay), adding missing ones in the order of keys.
func SetValues(p Paths, keys []string, set map[string]string) error {
	if _, err := Load(p); err != nil {
		return err
	}
	data, err := os.ReadFile(p.ConfigFile)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	done := map[string]bool{}
	for i, l := range lines {
		k, _, ok := strings.Cut(strings.TrimSpace(l), "=")
		k = strings.TrimSpace(k)
		if v, want := set[k]; ok && want && !done[k] {
			lines[i] = k + " = " + tomlString(v)
			done[k] = true
		}
	}
	var extra []string
	for _, k := range keys {
		if !done[k] {
			extra = append(extra, k+" = "+tomlString(set[k]))
		}
	}
	out := strings.Join(lines, "\n")
	if len(extra) > 0 {
		// Top-level keys must come before any [table]; leet's file has none,
		// so the end is fine unless someone added one.
		if strings.Contains(out, "\n[") {
			out = strings.Join(extra, "\n") + "\n" + out
		} else {
			out = strings.TrimRight(out, "\n") + "\n" + strings.Join(extra, "\n") + "\n"
		}
	}
	if _, err := Parse([]byte(out)); err != nil {
		return errWouldNotParse
	}
	tmp, err := os.CreateTemp(p.ConfigDir, ".config-*.toml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(out); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p.ConfigFile)
}

// tomlString quotes s as a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
