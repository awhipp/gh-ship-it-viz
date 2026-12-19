package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/drift"
	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/poller"
	"github.com/awhipp/gh-ship-it-viz/internal/server"
	"github.com/awhipp/gh-ship-it-viz/internal/web"
)

const minInterval = 60 * time.Second

type config struct {
	interval time.Duration
	noOpen   bool
}

// parseArgs validates flags before any gh call. flag already prints its own parse errors.
func parseArgs(args []string, stderr io.Writer) (config, error) {
	fs := flag.NewFlagSet("gh-ship-it-viz", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg config
	fs.DurationVar(&cfg.interval, "interval", minInterval, "poll interval, at least 60s")
	fs.BoolVar(&cfg.noOpen, "no-open", false, "print the URL without opening the browser")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if cfg.interval < minInterval {
		err := fmt.Errorf("--interval must be at least 60s, got %s", cfg.interval)
		fmt.Fprintln(stderr, err)
		return config{}, err
	}
	return cfg, nil
}

// checkLogin returns the authenticated login, or the gh error when no login is active.
func checkLogin(ctx context.Context, runner ghrunner.Runner) (string, error) {
	res, err := runner.Run(ctx, "api", "user", "--jq", ".login")
	if err == nil && res.ExitCode != 0 {
		err = fmt.Errorf("gh api user failed: %s", strings.TrimSpace(string(res.Stderr)))
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

// resolveCachePath returns the per-login cache-v1.json path under userCacheDir.
// On error, it warns on stderr and returns an empty string so startup continues without a disk cache.
func resolveCachePath(userCacheDir func() (string, error), login string, stderr io.Writer) string {
	dir, err := userCacheDir()
	if err != nil {
		fmt.Fprintf(stderr, "warning: could not resolve cache directory: %v\n", err)
		return ""
	}
	return filepath.Join(dir, "gh-ship-it-viz", login, "cache-v1.json")
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, runner ghrunner.Runner, open func(string) error) int {
	cfg, err := parseArgs(args, stderr)
	if err != nil {
		return 2
	}

	login, err := checkLogin(ctx, runner)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ln, err := server.Listen()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	url := "http://" + ln.Addr().String() + "/"
	fmt.Fprintln(stdout, url)

	if !cfg.noOpen {
		if err := open(url); err != nil {
			fmt.Fprintf(stderr, "warning: could not open browser: %v\n", err)
		}
	}

	cachePath := resolveCachePath(os.UserCacheDir, login, stderr)
	p := poller.New(poller.Config{Runner: runner, Login: login, Interval: cfg.interval, CachePath: cachePath})
	go p.Run(ctx)
	go func() { p.SetDrift(drift.Check(ctx, runner, drift.Pinned)) }()
	srv := &http.Server{Handler: server.Handler(p, web.UI)}
	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, ghrunner.ExecRunner{}, server.OpenBrowser)
	stop()
	os.Exit(code)
}
