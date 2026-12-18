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
		{"api graphql raw query", []string{"api", "graphql", "-f", "query={ viewer { login } }"}, true},
		{"api graphql raw query attached", []string{"api", "graphql", "-fquery={ viewer { login } }"}, true},
		{"api graphql raw field query", []string{"api", "graphql", "--raw-field", "query={ viewer { login } }"}, true},
		{"api graphql raw field equals query", []string{"api", "graphql", "--raw-field=query={ viewer { login } }"}, true},
		{"api graphql flags before endpoint with paginate and vars", []string{"api", "--paginate", "-f", "query=query($first: Int!) { viewer { login } }", "-f", "owner=octocat", "--raw-field=repo=hello", "-F", "first=50", "-Finclude=true", "--field", "after=cursor", "--field=label=bug", "graphql"}, true},
		{"api graphql endpoint after double dash", []string{"api", "-f", "query={ viewer { login } }", "--", "graphql"}, true},
		{"api graphql substring identifiers allowed", []string{"api", "graphql", "-f", `query={ search(query: "mutations_enabled myMutation subscriptions resubscription") { issueCount } }`}, true},
		{"api graphql non-leading at sign in typed field", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-F", "expr=a=@b"}, true},
		{"api graphql raw field leading at sign", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-f", "raw=@literal"}, true},
		{"api graphql header value containing method flag", []string{"api", "graphql", "-H", "X-Test: -XPOST", "-f", "query={ viewer { login } }"}, true},
		{"api graphql mutation lowercase", []string{"api", "graphql", "-f", "query=mutation { addStar { id } }"}, false},
		{"api graphql mutation uppercase", []string{"api", "graphql", "-f", "query=MUTATION { addStar { id } }"}, false},
		{"api graphql mutation mixed case after query", []string{"api", "graphql", "-f", "query=query { viewer { login } } Mutation { addStar { id } }"}, false},
		{"api graphql subscription lowercase", []string{"api", "graphql", "-f", "query=subscription { issues { id } }"}, false},
		{"api graphql subscription mixed case", []string{"api", "graphql", "-f", "query=Subscription OnIssue { issues { id } }"}, false},
		{"api graphql missing query", []string{"api", "graphql"}, false},
		{"api graphql only variables", []string{"api", "graphql", "--paginate", "-f", "owner=octocat"}, false},
		{"api graphql duplicate query", []string{"api", "graphql", "-f", "query={ a }", "--raw-field=query={ b }"}, false},
		{"api graphql query via short typed field", []string{"api", "graphql", "-F", "query={ viewer { login } }"}, false},
		{"api graphql query via attached typed field", []string{"api", "graphql", "-Fquery={ viewer { login } }"}, false},
		{"api graphql query via long typed field", []string{"api", "graphql", "--field", "query={ viewer { login } }"}, false},
		{"api graphql query via equals typed field", []string{"api", "graphql", "--field=query={ viewer { login } }"}, false},
		{"api graphql dangling short raw field", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-f"}, false},
		{"api graphql dangling long raw field", []string{"api", "graphql", "-f", "query={ viewer { login } }", "--raw-field"}, false},
		{"api graphql dangling short typed field", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-F"}, false},
		{"api graphql dangling long typed field", []string{"api", "graphql", "-f", "query={ viewer { login } }", "--field"}, false},
		{"api graphql empty raw field equals", []string{"api", "graphql", "-f", "query={ viewer { login } }", "--raw-field="}, false},
		{"api graphql empty typed field equals", []string{"api", "graphql", "-f", "query={ viewer { login } }", "--field="}, false},
		{"api graphql typed field file path separate", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-F", "path=@secret.txt"}, false},
		{"api graphql typed field stdin separate", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-F", "body=@-"}, false},
		{"api graphql typed field file path attached", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-Fpath=@secret.txt"}, false},
		{"api graphql typed field stdin long", []string{"api", "graphql", "-f", "query={ viewer { login } }", "--field", "body=@-"}, false},
		{"api graphql typed field file path equals", []string{"api", "graphql", "-f", "query={ viewer { login } }", "--field=path=@/etc/passwd"}, false},
		{"api graphql method GET", []string{"api", "graphql", "-X", "GET", "-f", "query={ viewer { login } }"}, false},
		{"api graphql method POST", []string{"api", "graphql", "-X", "POST", "-f", "query={ viewer { login } }"}, false},
		{"api graphql method compact", []string{"api", "graphql", "-XPOST", "-f", "query={ viewer { login } }"}, false},
		{"api graphql long method GET", []string{"api", "graphql", "--method", "GET", "-f", "query={ viewer { login } }"}, false},
		{"api graphql long method equals POST", []string{"api", "graphql", "--method=POST", "-f", "query={ viewer { login } }"}, false},
		{"api graphql dangling method flag", []string{"api", "graphql", "-f", "query={ viewer { login } }", "-X"}, false},
		{"api graphql input flag", []string{"api", "graphql", "--input", "body.json", "-f", "query={ viewer { login } }"}, false},
		{"api graphql input equals before endpoint", []string{"api", "--input=body.json", "graphql", "-f", "query={ viewer { login } }"}, false},
		{"api graphql extra positional", []string{"api", "graphql", "extra", "-f", "query={ viewer { login } }"}, false},
		{"api rest jq graphql decoy with field", []string{"api", "--jq", "graphql", "-f", "query={ viewer { login } }"}, false},
		{"api rest jq graphql decoy with POST", []string{"api", "--jq", "graphql", "-X", "POST"}, false},
		{"api rest jq graphql decoy with repo GET", []string{"api", "--jq", "graphql", "repos/a/b"}, true},
		{"api rest jq graphql decoy with repo field", []string{"api", "--jq", "graphql", "repos/a/b", "--raw-field", "title=x"}, false},
		{"api rest field value graphql", []string{"api", "-f", "graphql"}, false},
		{"api rest path with graphql segment and field", []string{"api", "repos/a/graphql/b", "-f", "query={ viewer { login } }"}, false},
		{"api rest path with graphql segment and POST", []string{"api", "repos/a/graphql/b", "-X", "POST"}, false},
		{"api rest path ending in graphql with field", []string{"api", "repos/a/b/graphql", "--field=title=x"}, false},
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

	tests := []struct {
		name string
		args []string
	}{
		{"issue create", []string{"issue", "create", "--title", "x"}},
		{"graphql mutation", []string{"api", "graphql", "-f", "query=mutation { addStar { id } }"}},
		{"graphql subscription", []string{"api", "graphql", "-f", "query=subscription { issues { id } }"}},
		{"graphql missing query", []string{"api", "graphql"}},
		{"graphql duplicate query", []string{"api", "graphql", "-f", "query={ a }", "-f", "query={ b }"}},
		{"graphql typed query", []string{"api", "graphql", "-F", "query={ viewer { login } }"}},
		{"graphql typed file var", []string{"api", "graphql", "-f", "query={ viewer { login } }", "--field=body=@-"}},
		{"graphql method GET", []string{"api", "graphql", "-X", "GET", "-f", "query={ viewer { login } }"}},
		{"graphql input", []string{"api", "graphql", "--input", "body.json", "-f", "query={ viewer { login } }"}},
		{"rest input equals", []string{"api", "--input=body.json", "repos/a/b"}},
		{"rest jq graphql decoy", []string{"api", "--jq", "graphql", "-f", "query={ viewer { login } }"}},
		{"rest graphql segment", []string{"api", "repos/a/graphql/b", "-f", "query={ viewer { login } }"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ExecRunner{}.Run(context.Background(), tt.args...)
			if !errors.Is(err, ErrNotAllowed) {
				t.Fatalf("Run(%q) error = %v, want ErrNotAllowed", tt.args, err)
			}
		})
	}
}

func TestRunAllowedInvocationReachesExec(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	tests := []struct {
		name string
		args []string
	}{
		{"rest api user", []string{"api", "user"}},
		{"graphql read query", []string{"api", "--paginate", "graphql", "-f", "query={ viewer { login } }", "-F", "first=10"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ExecRunner{}.Run(context.Background(), tt.args...)
			if err == nil || errors.Is(err, ErrNotAllowed) {
				t.Fatalf("Run(%q) error = %v, want an exec failure that is not ErrNotAllowed", tt.args, err)
			}
		})
	}
}
