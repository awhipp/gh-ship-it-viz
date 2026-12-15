package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

type fakeRunner struct {
	calls [][]string
	res   ghrunner.Result
	err   error
}

func (f *fakeRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	f.calls = append(f.calls, args)
	return f.res, f.err
}

// canceledCtx makes run return once the server has started.
func canceledCtx() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestParseArgsDefaultInterval(t *testing.T) {
	cfg, err := parseArgs(nil, io.Discard)
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if cfg.interval != 60*time.Second {
		t.Errorf("interval = %s, want 60s", cfg.interval)
	}
}

func TestParseArgsAcceptsFloor(t *testing.T) {
	cfg, err := parseArgs([]string{"--interval", "60s"}, io.Discard)
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if cfg.interval != 60*time.Second {
		t.Errorf("interval = %s, want 60s", cfg.interval)
	}
}

func TestRunRejectsIntervalBelowFloorBeforeGH(t *testing.T) {
	runner := &fakeRunner{}
	var stderr bytes.Buffer

	code := run(canceledCtx(), []string{"--interval", "30s"}, io.Discard, &stderr, runner, nil)

	if code == 0 {
		t.Errorf("exit code = 0, want non-zero")
	}
	if len(runner.calls) != 0 {
		t.Errorf("gh called %d times, want 0", len(runner.calls))
	}
	if !strings.Contains(stderr.String(), "at least 60s") {
		t.Errorf("stderr = %q, want the interval floor message", stderr.String())
	}
}

func TestCheckLoginReturnsTrimmedLogin(t *testing.T) {
	runner := &fakeRunner{res: ghrunner.Result{Stdout: []byte("octocat\n")}}

	login, err := checkLogin(canceledCtx(), runner)

	if err != nil {
		t.Fatalf("checkLogin: %v", err)
	}
	if login != "octocat" {
		t.Errorf("login = %q, want %q", login, "octocat")
	}
}

func TestRunExitsOnLoginFailure(t *testing.T) {
	runner := &fakeRunner{res: ghrunner.Result{ExitCode: 1, Stderr: []byte("To get started, run: gh auth login")}}
	var stderr bytes.Buffer

	code := run(canceledCtx(), []string{"--no-open"}, io.Discard, &stderr, runner, nil)

	if code == 0 {
		t.Errorf("exit code = 0, want non-zero")
	}
	if !strings.Contains(stderr.String(), "gh auth login") {
		t.Errorf("stderr = %q, want the gh error text", stderr.String())
	}
}

func TestRunNoOpenPrintsURLWithoutBrowser(t *testing.T) {
	runner := &fakeRunner{}
	var stdout bytes.Buffer
	var opened []string

	code := run(canceledCtx(), []string{"--no-open"}, &stdout, io.Discard, runner, func(url string) error {
		opened = append(opened, url)
		return nil
	})

	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.HasPrefix(stdout.String(), "http://127.0.0.1:") {
		t.Errorf("stdout = %q, want the loopback URL", stdout.String())
	}
	if len(opened) != 0 {
		t.Errorf("browser opened %d times, want 0", len(opened))
	}
}

func TestRunOpensBrowserWithURL(t *testing.T) {
	runner := &fakeRunner{}
	var stdout bytes.Buffer
	var opened []string

	code := run(canceledCtx(), nil, &stdout, io.Discard, runner, func(url string) error {
		opened = append(opened, url)
		return nil
	})

	if code != 0 {
		t.Fatalf("exit code = 0, want 0; got %d", code)
	}
	url := strings.TrimSpace(stdout.String())
	if len(opened) != 1 || opened[0] != url {
		t.Errorf("opened = %q, want [%q]", opened, url)
	}
}

func TestRunBrowserFailureKeepsGoing(t *testing.T) {
	runner := &fakeRunner{}
	var stderr bytes.Buffer

	code := run(canceledCtx(), nil, io.Discard, &stderr, runner, func(string) error {
		return io.ErrUnexpectedEOF
	})

	if code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "warning") {
		t.Errorf("stderr = %q, want a browser warning", stderr.String())
	}
}
