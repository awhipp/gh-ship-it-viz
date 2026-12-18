package ghrunner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// ErrNotAllowed reports an invocation outside the read-only allowlist.
var ErrNotAllowed = errors.New("gh invocation not in read-only allowlist")

var disallowedGraphQLKeyword = regexp.MustCompile(`(?i)\b(mutation|subscription)\b`)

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

// apiReadOnly rejects --input on all api calls, delegates graphql calls to graphqlReadOnly,
// and on REST api calls rejects method flags other than GET and all field flags (including attached and equals forms).
func apiReadOnly(args []string) bool {
	for _, a := range args {
		if a == "--input" || strings.HasPrefix(a, "--input=") {
			return false
		}
	}
	if endpoint, ok := apiEndpoint(args); ok && endpoint == "graphql" {
		return graphqlReadOnly(args)
	}
	for i, a := range args {
		a = normalizeShortFlag(a)
		switch {
		case (a == "-X" || a == "--method") && i+1 < len(args) && strings.EqualFold(args[i+1], "GET"):
			continue
		case strings.HasPrefix(a, "-X"), strings.HasPrefix(a, "--method"):
			return false
		case strings.HasPrefix(a, "-f"), strings.HasPrefix(a, "-F"),
			strings.HasPrefix(a, "--field"), strings.HasPrefix(a, "--raw-field"):
			return false
		}
	}
	return true
}

func apiEndpoint(args []string) (string, bool) {
	var endpoint string
	found := false
	for i := 0; i < len(args); i++ {
		a := normalizeShortFlag(args[i])
		if a == "--" {
			rest := args[i+1:]
			if len(rest) == 1 && !found {
				return rest[0], true
			}
			if len(rest) == 0 && found {
				return endpoint, true
			}
			return "", false
		}
		if isValueFlag(a) {
			i++
			continue
		}
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			continue
		}
		if found {
			return "", false
		}
		endpoint = a
		found = true
	}
	return endpoint, found
}

// gh api graphql sends POST, which remains read-only here because mutation and subscription documents are rejected.
func graphqlReadOnly(args []string) bool {
	queryCount := 0
	for i := 0; i < len(args); i++ {
		a := normalizeShortFlag(args[i])
		if a == "--" {
			break
		}
		if val, typed, next, matched, ok := fieldValue(args, i); matched {
			if !ok {
				return false
			}
			if typed {
				if strings.HasPrefix(val, "query=") {
					return false
				}
				if _, v, hasEq := strings.Cut(val, "="); hasEq && strings.HasPrefix(v, "@") {
					return false
				}
			} else if doc, isQuery := strings.CutPrefix(val, "query="); isQuery {
				queryCount++
				if queryCount > 1 || disallowedGraphQLKeyword.MatchString(doc) {
					return false
				}
			}
			i = next
			continue
		}
		if a == "--method" || strings.HasPrefix(a, "-X") || strings.HasPrefix(a, "--method=") {
			return false
		}
		if isValueFlag(a) {
			i++
			continue
		}
	}
	return queryCount == 1
}

func isValueFlag(a string) bool {
	switch a {
	case "-f", "-F", "--raw-field", "--field",
		"-X", "--method", "--input",
		"-H", "--header",
		"-q", "--jq",
		"-t", "--template",
		"--cache", "--hostname",
		"-p", "--preview":
		return true
	}
	return false
}

// normalizeShortFlag strips leading -i boolean shorthand runs so bundled forms like -if or -iX match -f or -X.
func normalizeShortFlag(a string) string {
	if len(a) < 2 || a[0] != '-' || a[1] == '-' {
		return a
	}
	rest := strings.TrimLeft(a[1:], "i")
	if rest == "" {
		return a
	}
	return "-" + rest
}

func fieldValue(args []string, i int) (val string, typed bool, next int, matched bool, ok bool) {
	a := normalizeShortFlag(args[i])
	switch {
	case a == "-f" || a == "--raw-field":
		if i+1 >= len(args) || args[i+1] == "" {
			return "", false, i, true, false
		}
		return args[i+1], false, i + 1, true, true
	case strings.HasPrefix(a, "-f"):
		v := strings.TrimPrefix(strings.TrimPrefix(a, "-f"), "=")
		return v, false, i, true, v != ""
	case strings.HasPrefix(a, "--raw-field="):
		v := strings.TrimPrefix(a, "--raw-field=")
		return v, false, i, true, v != ""
	case a == "-F" || a == "--field":
		if i+1 >= len(args) || args[i+1] == "" {
			return "", true, i, true, false
		}
		return args[i+1], true, i + 1, true, true
	case strings.HasPrefix(a, "-F"):
		v := strings.TrimPrefix(strings.TrimPrefix(a, "-F"), "=")
		return v, true, i, true, v != ""
	case strings.HasPrefix(a, "--field="):
		v := strings.TrimPrefix(a, "--field=")
		return v, true, i, true, v != ""
	}
	return "", false, i, false, false
}
