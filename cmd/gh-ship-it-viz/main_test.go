package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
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

func TestResolveCachePathPerLoginAndFallbackOnError(t *testing.T) {
	base := t.TempDir()
	okDir := func() (string, error) { return base, nil }
	var stderr bytes.Buffer

	alice := resolveCachePath(okDir, "alice", &stderr)
	bob := resolveCachePath(okDir, "bob", &stderr)
	wantAlice := filepath.Join(base, "gh-ship-it-viz", "alice", "cache-v1.json")
	wantBob := filepath.Join(base, "gh-ship-it-viz", "bob", "cache-v1.json")
	if alice != wantAlice || bob != wantBob || alice == bob {
		t.Errorf("paths = %q, %q; want %q, %q", alice, bob, wantAlice, wantBob)
	}
	if stderr.Len() != 0 {
		t.Errorf("unexpected stderr = %q", stderr.String())
	}

	failDir := func() (string, error) { return "", errors.New("no cache dir") }
	got := resolveCachePath(failDir, "alice", &stderr)
	if got != "" {
		t.Errorf("fallback path = %q, want empty string", got)
	}
	if !strings.Contains(stderr.String(), "warning") || !strings.Contains(stderr.String(), "no cache dir") {
		t.Errorf("stderr = %q, want warning with error text", stderr.String())
	}
}

func TestRunStartsCleanlyWhenCacheMissingOrCorrupt(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", base)
	t.Setenv("LOCALAPPDATA", base)
	t.Setenv("HOME", base)

	runner := &fakeRunner{res: ghrunner.Result{Stdout: []byte("octocat\n")}}

	// Missing cache file.
	var stderr bytes.Buffer
	code := run(canceledCtx(), []string{"--no-open"}, io.Discard, &stderr, runner, nil)
	if code != 0 {
		t.Fatalf("exit code with missing cache = %d, want 0 (stderr=%s)", code, stderr.String())
	}

	// Corrupt cache file.
	cachePath := filepath.Join(base, "gh-ship-it-viz", "octocat", "cache-v1.json")
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o700); err != nil {
		t.Fatalf("mkdir cache dir: %v", err)
	}
	if err := os.WriteFile(cachePath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}
	stderr.Reset()
	code = run(canceledCtx(), []string{"--no-open"}, io.Discard, &stderr, runner, nil)
	if code != 0 {
		t.Fatalf("exit code with corrupt cache = %d, want 0 (stderr=%s)", code, stderr.String())
	}
}
