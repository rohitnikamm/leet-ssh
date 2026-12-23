// Command leet is a private LeetCode client served over SSH.
//
//	leet            run the TUI in this terminal
//	leet serve      run the SSH server (ssh leet)
//	leet signin     read the LeetCode sign-in from Chrome
//	leet install    set up the LaunchAgent and `Host leet` in ~/.ssh/config
//	leet uninstall  undo leet install
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/browser"
	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/install"
	"github.com/rohitnikamm/leet/internal/server"
	"github.com/rohitnikamm/leet/internal/tui"
)

const usage = `leet: LeetCode in your terminal, over SSH.

  leet             run the TUI here
  leet serve       run the SSH server (then: ssh leet)
  leet signin      sign in to LeetCode with Chrome's cookies
                   (--profile "Profile 1" to pick a Chrome profile)
  leet install     install the LaunchAgent and add Host leet to ~/.ssh/config
  leet uninstall   remove both again
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "leet:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	paths, err := config.DefaultPaths()
	if err != nil {
		return err
	}
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "":
		return runLocal(paths)
	case "serve":
		return serve(paths)
	case "signin":
		return signIn(paths, args[1:])
	case "install", "uninstall":
		return doInstall(paths, cmd == "install")
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", cmd)
}

func runLocal(paths config.Paths) error {
	svc, err := app.NewService(paths)
	if err != nil {
		return err
	}
	m := tui.New(tui.Options{Backend: svc})
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func signIn(paths config.Paths, args []string) error {
	fs := flag.NewFlagSet("signin", flag.ContinueOnError)
	profile := fs.String("profile", "", `Chrome profile folder to read ("Default", "Profile 1"); default: the one signed in to leetcode.com`)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("leet signin takes no arguments besides --profile (got %q)", fs.Arg(0))
	}
	svc, err := app.NewService(paths)
	if err != nil {
		return err
	}
	cfg := svc.Config()
	src := cfg.CookieSource
	if !cfg.AutoSignIn() {
		src = config.DefaultCookieSource
	}
	b, ok := browser.Lookup(src)
	if !ok {
		b = browser.Browsers[0]
	}
	fmt.Printf("Reading your leetcode.com sign-in from %s. macOS may ask for access to %q in your\n", b.Name, b.Keychain)
	fmt.Println("Keychain: enter your Mac password and choose Always Allow.")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	res, err := svc.SignIn(ctx, *profile)
	if err != nil {
		var se *app.SignInError
		if errors.As(err, &se) {
			return errors.New(se.Message + "\n" + "Or paste the cookies by hand: set cookie_source = \"manual\" in " + paths.ConfigFile + " (the steps are in that file).")
		}
		return err
	}
	where := fmt.Sprintf("%s (%s)", res.Browser, browser.ProfileLabel(res.Profile))
	if res.Verified {
		fmt.Printf("Signed in as %s from %s, session cookie expires %s.\n", res.Username, where, app.ExpiryText(res.Expires))
	} else {
		fmt.Printf("Saved the sign-in from %s (session cookie expires %s), but could not check it with LeetCode: %v\n", where, app.ExpiryText(res.Expires), res.CheckErr)
	}
	if !cfg.AutoSignIn() {
		fmt.Println(`cookie_source is "manual" in config.toml, so leet will not refresh these by itself; delete that line to let it.`)
	} else {
		fmt.Println("leet reads " + b.Name + " again by itself when LeetCode stops accepting the cookies.")
	}
	return nil
}

func serve(paths config.Paths) error {
	cfg, err := config.Load(paths)
	if err != nil {
		return err
	}
	svc, err := app.NewService(paths)
	if err != nil {
		return err
	}
	srv, err := server.New(paths, svc, cfg.Listen)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := srv.Keys.FetchGitHubKeys(ctx, "https://github.com", cfg.GitHubKeysUser); err != nil {
			log.Warn("could not refresh GitHub keys; using the cached copy if any", "err", err)
		}
	}()
	log.Info("leet is listening", "addr", cfg.Listen, "host_key", paths.HostKey)
	return srv.ListenAndServe(ctx)
}

func doInstall(paths config.Paths, on bool) error {
	cfg, err := config.Load(paths)
	if err != nil {
		return err
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	if b, err := filepath.EvalSymlinks(bin); err == nil {
		bin = b
	}
	name := "rohit"
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
	}
	o := install.Options{Home: paths.Home, Binary: bin, Listen: cfg.Listen, User: name, Launchctl: true}
	var did []string
	if on {
		did, err = install.Install(o)
	} else {
		did, err = install.Uninstall(o)
	}
	for _, d := range did {
		fmt.Println("•", d)
	}
	return err
}
