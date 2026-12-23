// Package editortest is a stand-in editor for tests: a test binary that
// calls MaybeRun in TestMain becomes the editor when started with Env.
package editortest

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
)

// Env turns the test binary into the fake editor.
const Env = "LEET_FAKE_EDITOR=1"

// MaybeRun runs the fake editor and exits, when Env is set.
func MaybeRun() {
	if os.Getenv("LEET_FAKE_EDITOR") == "1" {
		run(os.Args[len(os.Args)-1])
		os.Exit(0)
	}
}

var reWritefile = regexp.MustCompile(`writefile\(\[\], '([^']+)'\)`)

// run draws a known screen (a red word, the file name, its size), shows the
// bytes it gets, answers the two commands leet sends vim (save: writes
// "saved" to the file and the marker; save-and-quit) and quits on Q.
func run(path string) {
	st, err := term.MakeRaw(os.Stdin.Fd())
	if err == nil {
		defer term.Restore(os.Stdin.Fd(), st)
	}
	size := func() {
		w, h, _ := term.GetSize(os.Stdout.Fd())
		fmt.Printf("\x1b7\x1b[2;1H\x1b[Ksize %dx%d\x1b8", w, h)
	}
	fmt.Printf("\x1b[2J\x1b[H\x1b[1;31mRED\x1b[0m hello %s", filepath.Base(path))
	size()
	fmt.Print("\x1b[3;1H")
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		for range winch {
			size()
		}
	}()
	buf := make([]byte, 1024)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		in := string(buf[:n])
		if m := reWritefile.FindStringSubmatch(in); m != nil {
			_ = os.WriteFile(path, []byte("saved\n"), 0o600)
			_ = os.WriteFile(m[1], nil, 0o600)
			continue
		}
		if strings.Contains(in, "qa!") || strings.Contains(in, "Q") {
			if strings.Contains(in, "wall") {
				_ = os.WriteFile(path, []byte("saved\n"), 0o600)
			}
			return
		}
		fmt.Printf("\x1b[3;1H\x1b[Kgot %q", in)
	}
}
