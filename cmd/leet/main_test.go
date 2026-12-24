package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/config"
)

// Running in this terminal, the log goes to a file: never to the screen,
// where it drew over leet and its colour check raced the keyboard.
func TestLocalLogGoesToAFile(t *testing.T) {
	old := log.Default()
	defer log.SetDefault(old)
	dir := t.TempDir()
	closeLog := localLog(config.Paths{ConfigDir: dir})
	log.Info("synced", "solved", 3)
	closeLog()
	b, err := os.ReadFile(filepath.Join(dir, "leet.log"))
	if err != nil || !strings.Contains(string(b), "synced") {
		t.Fatalf("log file %q, %v", b, err)
	}
	if st, err := os.Stat(filepath.Join(dir, "leet.log")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", st.Mode().Perm(), err)
	}
	// No folder to write to: the log is dropped, never sent to the terminal.
	closeLog = localLog(config.Paths{ConfigDir: filepath.Join(dir, "missing", "dir")})
	defer closeLog()
	if w := log.Default(); w == old {
		t.Fatal("still the default logger on stderr")
	}
}
