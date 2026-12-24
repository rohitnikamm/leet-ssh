// Command leet is a private LeetCode client served over SSH.
//
//	leet            run the TUI in this terminal
//	leet serve      run the SSH server (ssh leet)
//	leet signin     read the LeetCode sign-in from Chrome
//	leet sync       send queued submits (--offline: save problems for offline)
//	leet install    add `Host leet` to ~/.ssh/config (and, outside Homebrew, a LaunchAgent)
//	leet uninstall  undo leet install
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/log"

	"github.com/rohitnikamm/leet/internal/app"
	"github.com/rohitnikamm/leet/internal/config"
	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/install"
	"github.com/rohitnikamm/leet/internal/server"
	"github.com/rohitnikamm/leet/internal/tui"
)

const usage = `leet: LeetCode in your terminal, over SSH.

  leet             run the TUI here (--theme NAME for this run; , in leet picks one)
  leet serve       run the SSH server (then: ssh leet)
  leet signin      sign in to LeetCode with Chrome's cookies
                   (--profile "Profile 1" to pick a Chrome profile)
  leet sync        send the submits you queued offline
                   (--offline: also save NeetCode 150, Blind 75 and your
                   recent problems so they open with no network)
  leet install     add Host leet to ~/.ssh/config (built from source: also a LaunchAgent)
  leet uninstall   undo leet install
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
	theme, args, err := themeFlag(args)
	if err != nil {
		return err
	}
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "":
		return runLocal(paths, theme)
	case "serve":
		return serve(paths)
	case "signin":
		return signIn(paths, args[1:])
	case "sync":
		return syncCmd(paths, args[1:])
	case "install", "uninstall":
		return doInstall(paths, cmd == "install")
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", cmd)
}

// localLog sends the log to ~/.config/leet/leet.log while leet runs in
// this terminal. On the terminal it drew over the screen, and making the
// logger (on the first line it wrote, a sync's) asked the terminal for its
// colours while Bubble Tea was reading the keyboard: the reply arrived as
// keys and keys typed meanwhile were lost. leet serve keeps its log on
// stderr, which brew services writes to a file.
func localLog(paths config.Paths) func() {
	f, err := os.OpenFile(filepath.Join(paths.ConfigDir, "leet.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.SetDefault(log.New(io.Discard))
		return func() {}
	}
	log.SetDefault(log.NewWithOptions(f, log.Options{ReportTimestamp: true}))
	return func() { _ = f.Close() }
}

// themeFlag takes --theme NAME (or --theme=NAME) out of args.
func themeFlag(args []string) (string, []string, error) {
	var out []string
	theme := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--theme" || a == "-theme":
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("--theme needs a name: %s", strings.Join(tui.ThemeNames(), ", "))
			}
			theme = args[i+1]
			i++
		case strings.HasPrefix(a, "--theme="):
			theme = strings.TrimPrefix(a, "--theme=")
		default:
			out = append(out, a)
			continue
		}
		if _, ok := tui.LookupTheme(theme); !ok {
			return "", nil, fmt.Errorf("no theme %q; there are: %s", theme, strings.Join(tui.ThemeNames(), ", "))
		}
	}
	return theme, out, nil
}

func runLocal(paths config.Paths, theme string) error {
	closeLog := localLog(paths)
	defer closeLog()
	svc, err := app.NewService(paths)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.WatchQueue(ctx) // submits queued offline (leet serve sends them too)
	img := images.Detect(svc.Config().Images, os.Getenv("TERM"), os.Environ(), nil)
	out := tui.NewSyncOutput(os.Stdout)
	m := tui.New(tui.Options{Backend: svc, Images: img.Protocol, TrueColor: img.TrueColor, Send: out.Send, Theme: theme})
	_, err = tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(out)).Run()
	return err
}

func signIn(paths config.Paths, args []string) error {
	svc, err := app.NewService(paths)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	return app.SignInCommand(ctx, svc, args, os.Stdout)
}

func syncCmd(paths config.Paths, args []string) error {
	svc, err := app.NewService(paths)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.SyncCommand(ctx, svc, args, os.Stdout)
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
	go svc.WatchNew(ctx)     // new problems, once a day
	go svc.WatchOffline(ctx) // the offline lists, once a day
	go svc.WatchQueue(ctx)   // submits queued offline, once LeetCode answers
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
	o := install.Options{Home: paths.Home, Binary: bin, Listen: cfg.Listen, User: name, Launchctl: true,
		Homebrew: install.UnderHomebrew(bin, os.Getenv("HOMEBREW_PREFIX"))}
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
