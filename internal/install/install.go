// Package install sets leet up as a macOS LaunchAgent and adds `Host leet`
// to ~/.ssh/config, and takes both away again.
package install

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
)

// Label is the LaunchAgent's name.
const Label = "com.rohit.leet"

const (
	beginMarker = "# >>> leet (added by `leet install`) >>>"
	endMarker   = "# <<< leet <<<"
)

// Options say where things go.
type Options struct {
	Home      string // home folder
	Binary    string // absolute path to the leet binary
	Listen    string // host:port the server listens on
	User      string // SSH user name for the Host block
	Launchctl bool   // actually run launchctl (false in tests)
	Homebrew  bool   // installed by Homebrew: brew services runs the server, no LaunchAgent
}

// UnderHomebrew reports whether bin (symlinks resolved) is a Homebrew install:
// in a Cellar, or under $HOMEBREW_PREFIX/opt/leet.
func UnderHomebrew(bin, prefix string) bool {
	if strings.Contains(bin, "/Cellar/leet/") {
		return true
	}
	for _, p := range []string{prefix, "/opt/homebrew", "/usr/local"} {
		if p != "" && strings.HasPrefix(bin, strings.TrimRight(p, "/")+"/opt/leet/") {
			return true
		}
	}
	return false
}

func (o Options) plistPath() string {
	return filepath.Join(o.Home, "Library", "LaunchAgents", Label+".plist")
}
func (o Options) logPath() string   { return filepath.Join(o.Home, "Library", "Logs", "leet.log") }
func (o Options) sshConfig() string { return filepath.Join(o.Home, ".ssh", "config") }

var plistTmpl = template.Must(template.New("plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{.Label}}</string>
	<key>ProgramArguments</key>
	<array>
		<string>{{.Binary}}</string>
		<string>serve</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	<string>{{.Log}}</string>
	<key>StandardErrorPath</key>
	<string>{{.Log}}</string>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
		<key>HOME</key>
		<string>{{.Home}}</string>
		<key>LANG</key>
		<string>en_US.UTF-8</string>
	</dict>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`))

// Plist renders the LaunchAgent file.
func Plist(o Options) (string, error) {
	var b bytes.Buffer
	err := plistTmpl.Execute(&b, map[string]string{
		"Label": Label, "Binary": xmlEscape(o.Binary), "Log": xmlEscape(o.logPath()), "Home": xmlEscape(o.Home),
	})
	return b.String(), err
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// HostBlock is what gets added to ~/.ssh/config.
func HostBlock(o Options) string {
	host, port, err := net.SplitHostPort(o.Listen)
	if err != nil {
		host, port = "127.0.0.1", "23234"
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf(`%s
Host leet
  HostName %s
  Port %s
  User %s
  IdentityFile ~/.ssh/id_ed25519
  RequestTTY yes
%s
`, beginMarker, host, port, o.User, endMarker)
}

// hasHostLeet reports whether config already has a `Host leet` entry.
func hasHostLeet(cfg string) bool {
	for _, line := range strings.Split(cfg, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.EqualFold(f[0], "host") {
			for _, h := range f[1:] {
				if h == "leet" {
					return true
				}
			}
		}
	}
	return false
}

// Install writes the LaunchAgent, loads it, and adds Host leet if absent.
// It returns what it did, line by line.
func Install(o Options) ([]string, error) {
	var did []string
	if o.Homebrew {
		if _, err := os.Stat(o.plistPath()); err == nil {
			did = append(did, "an older LaunchAgent is at "+o.plistPath()+" and would clash with brew services; remove it with: "+
				"launchctl unload -w "+o.plistPath()+" && rm "+o.plistPath())
		}
		did, err := addHostBlock(o, did)
		if err == nil {
			did = append(did, "start the server (and at every login) with: brew services start leet")
		}
		return did, err
	}
	plist, err := Plist(o)
	if err != nil {
		return did, err
	}
	if err := os.MkdirAll(filepath.Dir(o.plistPath()), 0o755); err != nil {
		return did, err
	}
	if err := os.MkdirAll(filepath.Dir(o.logPath()), 0o755); err != nil {
		return did, err
	}
	if err := os.WriteFile(o.plistPath(), []byte(plist), 0o644); err != nil {
		return did, err
	}
	did = append(did, "wrote "+o.plistPath())
	if o.Launchctl {
		_ = exec.Command("launchctl", "unload", o.plistPath()).Run()
		if out, err := exec.Command("launchctl", "load", "-w", o.plistPath()).CombinedOutput(); err != nil {
			return did, fmt.Errorf("launchctl load: %v: %s", err, out)
		}
		did = append(did, "loaded "+Label+" (logs: "+o.logPath()+")")
	}
	return addHostBlock(o, did)
}

// addHostBlock adds Host leet to ~/.ssh/config unless there is one.
func addHostBlock(o Options, did []string) ([]string, error) {
	cfgPath := o.sshConfig()
	cur, err := os.ReadFile(cfgPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return did, err
	}
	if hasHostLeet(string(cur)) {
		did = append(did, "left "+cfgPath+" alone: it already has a Host leet entry")
		return did, nil
	}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		return did, err
	}
	next := string(cur)
	if next != "" && !strings.HasSuffix(next, "\n") {
		next += "\n"
	}
	if next != "" {
		next += "\n"
	}
	next += HostBlock(o)
	mode := fs.FileMode(0o600)
	if fi, err := os.Stat(cfgPath); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.WriteFile(cfgPath, []byte(next), mode); err != nil {
		return did, err
	}
	did = append(did, "added Host leet to "+cfgPath+" (connect with: ssh leet)")
	return did, nil
}

// RemoveHostBlock takes leet's block (between the markers) out of an ssh config.
func RemoveHostBlock(cfg string) (string, bool) {
	start := strings.Index(cfg, beginMarker)
	if start < 0 {
		return cfg, false
	}
	end := strings.Index(cfg[start:], endMarker)
	if end < 0 {
		return cfg, false
	}
	end = start + end + len(endMarker)
	if end < len(cfg) && cfg[end] == '\n' {
		end++
	}
	before := strings.TrimRight(cfg[:start], "\n")
	after := cfg[end:]
	out := before
	if before != "" && after != "" {
		out += "\n\n" + strings.TrimLeft(after, "\n")
	} else if before != "" {
		out += "\n"
	} else {
		out = strings.TrimLeft(after, "\n")
	}
	return out, true
}

// Uninstall unloads and removes the LaunchAgent and leet's Host block.
func Uninstall(o Options) ([]string, error) {
	var did []string
	if _, err := os.Stat(o.plistPath()); err == nil {
		if o.Launchctl {
			_ = exec.Command("launchctl", "unload", "-w", o.plistPath()).Run()
			did = append(did, "unloaded "+Label)
		}
		if err := os.Remove(o.plistPath()); err != nil {
			return did, err
		}
		did = append(did, "removed "+o.plistPath())
	}
	cfgPath := o.sshConfig()
	cur, err := os.ReadFile(cfgPath)
	if err == nil {
		if next, ok := RemoveHostBlock(string(cur)); ok {
			fi, _ := os.Stat(cfgPath)
			if err := os.WriteFile(cfgPath, []byte(next), fi.Mode().Perm()); err != nil {
				return did, err
			}
			did = append(did, "removed Host leet from "+cfgPath)
		} else if hasHostLeet(string(cur)) {
			did = append(did, "a Host leet entry in "+cfgPath+" was not added by leet; left it alone")
		}
	}
	if len(did) == 0 {
		did = append(did, "nothing to remove")
	}
	if o.Homebrew {
		did = append(did, "stop the server with: brew services stop leet (then brew uninstall leet)")
	}
	return did, nil
}
