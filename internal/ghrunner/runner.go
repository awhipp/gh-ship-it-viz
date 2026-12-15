package ghrunner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ErrNotAllowed reports an invocation outside the read-only allowlist.
var ErrNotAllowed = errors.New("gh invocation not in read-only allowlist")

// Result is the captured output and exit status of one gh call.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Runner runs gh with the given arguments.
type Runner interface {
	Run(ctx context.Context, args ...string) (Result, error)
}

// ExecRunner is the only code that starts gh.
type ExecRunner struct{}

// Run checks the allowlist before starting gh, so a rejected call never runs a process.
func (ExecRunner) Run(ctx context.Context, args ...string) (Result, error) {
	if !allowed(args) {
		return Result{}, fmt.Errorf("%w: %s", ErrNotAllowed, strings.Join(args, " "))
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	res := Result{}
	err := cmd.Run()
	res.Stdout = stdout.Bytes()
	res.Stderr = stderr.Bytes()

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, err
}

func allowed(args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch args[0] {
	case "api":
		return apiReadOnly(args[1:])
	case "issue", "pr":
		return args[1] == "list"
	case "search":
		return args[1] == "issues"
	}
	return false
}

// apiReadOnly rejects method flags other than GET and field flags, which make gh send a POST.
// Prefix matches also cover the attached (-ftitle=x) and equals (--field=x) forms.
func apiReadOnly(args []string) bool {
	for i, a := range args {
		switch {
		case (a == "-X" || a == "--method") && i+1 < len(args) && strings.EqualFold(args[i+1], "GET"):
			continue
		case strings.HasPrefix(a, "-X"), strings.HasPrefix(a, "--method"):
			return false
		case strings.HasPrefix(a, "-f"), strings.HasPrefix(a, "-F"),
			strings.HasPrefix(a, "--field"), strings.HasPrefix(a, "--raw-field"),
			strings.HasPrefix(a, "--input"):
			return false
		}
	}
	return true
}
