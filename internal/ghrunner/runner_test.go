package ghrunner

import (
	"context"
	"errors"
	"testing"
)

func TestAllowed(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{"api user login", []string{"api", "user", "--jq", ".login"}, true},
		{"api rate limit", []string{"api", "rate_limit"}, true},
		{"api explicit GET", []string{"api", "-X", "GET", "repos/a/b"}, true},
		{"api paginated read", []string{"api", "--paginate", "user/orgs"}, true},
		{"api POST", []string{"api", "-X", "POST", "repos/a/b/issues"}, false},
		{"api method attached", []string{"api", "--method=PATCH", "repos/a/b"}, false},
		{"api method compact", []string{"api", "-XDELETE", "repos/a/b"}, false},
		{"api field implies POST", []string{"api", "-f", "title=x", "repos/a/b/issues"}, false},
		{"api input body", []string{"api", "--input", "body.json", "repos/a/b"}, false},
		{"api input equals", []string{"api", "--input=body.json", "repos/a/b"}, false},
		{"api field upper", []string{"api", "-F", "title=x", "repos/a/b/issues"}, false},
		{"api field attached", []string{"api", "-ftitle=x", "repos/a/b/issues"}, false},
		{"api field upper attached", []string{"api", "-Ftitle=x", "repos/a/b/issues"}, false},
		{"api field long", []string{"api", "--field", "title=x", "repos/a/b/issues"}, false},
		{"api field long equals", []string{"api", "--field=title=x", "repos/a/b/issues"}, false},
		{"api raw field", []string{"api", "--raw-field", "title=x", "repos/a/b/issues"}, false},
		{"api raw field equals", []string{"api", "--raw-field=title=x", "repos/a/b/issues"}, false},
		{"issue list", []string{"issue", "list", "--repo", "a/b"}, true},
		{"search issues", []string{"search", "issues", "--owner", "a"}, true},
		{"pr list", []string{"pr", "list", "--head", "feat/x"}, true},
		{"issue create", []string{"issue", "create", "--title", "x"}, false},
		{"issue edit", []string{"issue", "edit", "1", "--add-label", "x"}, false},
		{"pr merge", []string{"pr", "merge", "1"}, false},
		{"pr list as prefix only", []string{"pr"}, false},
		{"no args", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := allowed(tt.args); got != tt.want {
				t.Errorf("allowed(%q) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

func TestRunRejectsWithoutStartingGH(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := ExecRunner{}.Run(context.Background(), "issue", "create", "--title", "x")
	if !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("Run error = %v, want ErrNotAllowed", err)
	}
}

func TestRunAllowedInvocationReachesExec(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := ExecRunner{}.Run(context.Background(), "api", "user")
	if err == nil || errors.Is(err, ErrNotAllowed) {
		t.Fatalf("Run error = %v, want an exec failure that is not ErrNotAllowed", err)
	}
}
