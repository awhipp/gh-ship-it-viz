package ghrunner

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestDecodeGraphQLErrors(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		want   []GraphQLError
		wantOK bool
	}{
		{
			name:   "empty stdout",
			stdout: "",
			wantOK: false,
		},
		{
			name:   "whitespace stdout",
			stdout: "  \n\t ",
			wantOK: false,
		},
		{
			name:   "invalid json",
			stdout: "not json",
			wantOK: false,
		},
		{
			name:   "json array",
			stdout: "[]",
			wantOK: false,
		},
		{
			name:   "data only",
			stdout: `{"data":{"c0":{"issueCount":0}}}`,
			wantOK: false,
		},
		{
			name:   "empty errors slice",
			stdout: `{"data":{"c0":null},"errors":[]}`,
			wantOK: false,
		},
		{
			name:   "decodes type path and message alongside data",
			stdout: `{"data":{"c0":null},"errors":[{"type":"RATE_LIMITED","path":["c0","nodes",0],"message":"API rate limit exceeded"},{"message":"cannot be searched"}]}`,
			want: []GraphQLError{
				{Type: "RATE_LIMITED", Path: []any{"c0", "nodes", float64(0)}, Message: "API rate limit exceeded"},
				{Message: "cannot be searched"},
			},
			wantOK: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := DecodeGraphQLErrors([]byte(tt.stdout))
			if ok != tt.wantOK {
				t.Fatalf("DecodeGraphQLErrors ok = %v, want %v (errs=%+v)", ok, tt.wantOK, got)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("DecodeGraphQLErrors = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestGraphQLErrorPathAlias(t *testing.T) {
	tests := []struct {
		name string
		path []any
		want string
	}{
		{"nil path", nil, ""},
		{"empty path", []any{}, ""},
		{"non-string first element", []any{float64(0), "c0"}, ""},
		{"single alias", []any{"c0"}, "c0"},
		{"nested path", []any{"c2", "nodes", float64(1)}, "c2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (GraphQLError{Path: tt.path}).PathAlias(); got != tt.want {
				t.Errorf("PathAlias() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGraphQLErrorsString(t *testing.T) {
	var nilErrs *GraphQLErrors
	if got := nilErrs.Error(); got != "" {
		t.Errorf("nil Error() = %q, want empty", got)
	}
	errs := &GraphQLErrors{
		Errors: []GraphQLError{
			{Type: "RATE_LIMITED", Message: "quota exhausted"},
			{Message: "secondary limit"},
			{Type: "NOT_FOUND"},
			{},
		},
	}
	want := "RATE_LIMITED: quota exhausted; secondary limit; NOT_FOUND"
	if got := errs.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestHasRateLimitGraphQLError(t *testing.T) {
	tests := []struct {
		name string
		errs []GraphQLError
		want bool
	}{
		{"empty", nil, false},
		{"not found", []GraphQLError{{Type: "NOT_FOUND", Message: "Could not resolve"}}, false},
		{"rate limited type uppercase", []GraphQLError{{Type: "RATE_LIMITED", Message: "slow down"}}, true},
		{"rate limited type lowercase", []GraphQLError{{Type: "rate_limited", Message: "slow down"}}, true},
		{"primary rate limit message", []GraphQLError{{Message: "API Rate Limit exceeded"}}, true},
		{"secondary rate limit message", []GraphQLError{{Message: "You have exceeded a secondary rate limit"}}, true},
		{"rate_limited message", []GraphQLError{{Message: "upstream RATE_LIMITED response"}}, true},
		{"abuse message", []GraphQLError{{Message: "You have triggered an Abuse detection mechanism"}}, true},
		{"HTTP 403", []GraphQLError{{Message: "HTTP 403: Forbidden"}}, true},
		{"HTTP 429", []GraphQLError{{Message: "HTTP 429: Too Many Requests"}}, true},
		{"HTTP 404", []GraphQLError{{Message: "HTTP 404: Not Found"}}, false},
		{"bare 403", []GraphQLError{{Message: "issue 403 missing"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HasRateLimitGraphQLError(tt.errs); got != tt.want {
				t.Errorf("HasRateLimitGraphQLError(%+v) = %v, want %v", tt.errs, got, tt.want)
			}
		})
	}
}

func TestIsRateLimitError(t *testing.T) {
	wrappedGQL := fmt.Errorf("gh api graphql: %w", &GraphQLErrors{
		Errors: []GraphQLError{{Type: "RATE_LIMITED", Message: "slow down"}},
	})
	wrappedNonLimitGQL := fmt.Errorf("gh api graphql: %w", &GraphQLErrors{
		Errors: []GraphQLError{{Type: "NOT_FOUND", Message: "missing owner"}},
	})
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"wrapped RATE_LIMITED GraphQLErrors", wrappedGQL, true},
		{"wrapped non-rate-limit GraphQLErrors", wrappedNonLimitGQL, false},
		{"rate limit text", errors.New("gh api graphql: API rate limit exceeded"), true},
		{"rate limit mixed case", errors.New("API RATE LIMIT exceeded"), true},
		{"rate_limited text", errors.New("gh api graphql: rate_limited"), true},
		{"abuse text", errors.New("secondary Abuse limit triggered"), true},
		{"HTTP 403", errors.New("gh api graphql: HTTP 403"), true},
		{"HTTP 429", errors.New("gh api graphql: HTTP 429"), true},
		{"HTTP 404", errors.New("gh api graphql: HTTP 404"), false},
		{"bare 403", errors.New("gh issue 403: not found"), false},
		{"unrelated", errors.New("timeout reading issues"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsRateLimitError(tt.err); got != tt.want {
				t.Errorf("IsRateLimitError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
	var target *GraphQLErrors
	if !errors.As(wrappedGQL, &target) {
		t.Fatal("errors.As failed to unwrap *GraphQLErrors")
	}
}
