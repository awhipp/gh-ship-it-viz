package discovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

// fakeRunner serves recorded output from testdata and records every call.
type fakeRunner struct {
	calls [][]string
	err   error
}

func (f *fakeRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	f.calls = append(f.calls, args)
	if f.err != nil {
		return ghrunner.Result{}, f.err
	}
	name := "user_orgs.txt"
	if args[0] == "search" && argValue(args, "--owner") == "ghost" {
		return ghrunner.Result{ExitCode: 1, Stderr: []byte(`Invalid search query "label:ship-it:map type:issue user:ghost". The listed users and repositories cannot be searched either because the resources do not exist or you do not have permission to view them.`)}, nil
	}
	if args[0] == "search" {
		name = "search_" + strings.TrimPrefix(argValue(args, "--label"), "ship-it:") + ".json"
		if argValue(args, "--owner") == "beta-labs" && argValue(args, "--label") == "ship-it:map" {
			name = "search_truncated.json"
		}
	}
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		return ghrunner.Result{}, err
	}
	return ghrunner.Result{Stdout: body}, nil
}

func argValue(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func TestSlugFromTitle(t *testing.T) {
	tests := []struct {
		title string
		slug  string
		ok    bool
	}{
		{"[flow-a] Map for tools", "flow-a", true},
		{"[a1] Spec", "a1", true},
		{"Plain title", "", false},
		{"[Flow-a] Map", "", false},
		{"[flow-a]Map", "", false},
		{" [flow-a] Map", "", false},
	}
	for _, tt := range tests {
		slug, ok := SlugFromTitle(tt.title)
		if slug != tt.slug || ok != tt.ok {
			t.Errorf("SlugFromTitle(%q) = %q, %v; want %q, %v", tt.title, slug, ok, tt.slug, tt.ok)
		}
	}
}

func TestOwnersAddsLoginAndOrgs(t *testing.T) {
	runner := &fakeRunner{}

	owners, err := Owners(context.Background(), runner, "octocat")
	if err != nil {
		t.Fatalf("Owners: %v", err)
	}

	if want := []string{"octocat", "acme", "beta-labs"}; !reflect.DeepEqual(owners, want) {
		t.Errorf("owners = %q, want %q", owners, want)
	}
	wantArgs := []string{"api", "--paginate", "user/orgs", "--jq", ".[].login"}
	if !reflect.DeepEqual(runner.calls[0], wantArgs) {
		t.Errorf("args = %q, want %q", runner.calls[0], wantArgs)
	}
}

func TestDiscoverSearchesEachOwnerAndLabel(t *testing.T) {
	runner := &fakeRunner{}

	if _, err := Discover(context.Background(), runner, []string{"octocat", "acme"}); err != nil {
		t.Fatalf("Discover: %v", err)
	}

	if len(runner.calls) != 4 {
		t.Fatalf("searches = %d, want 4", len(runner.calls))
	}
	want := []string{"search", "issues", "--owner", "octocat", "--label", "ship-it:map",
		"--limit", "1000", "--json", "repository,number,title,url,state,updatedAt"}
	if !reflect.DeepEqual(runner.calls[0], want) {
		t.Errorf("first search = %q, want %q", runner.calls[0], want)
	}
}

func TestDiscoverKeysAreDedupedSortedAndPrefixed(t *testing.T) {
	res, err := Discover(context.Background(), &fakeRunner{}, []string{"octocat"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	want := []Key{
		{Repository: "acme/api", Slug: "flow-c"},
		{Repository: "octocat/tools", Slug: "flow-a"},
		{Repository: "octocat/tools", Slug: "flow-b"},
	}
	if !reflect.DeepEqual(res.Keys, want) {
		t.Errorf("keys = %v, want %v", res.Keys, want)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", res.Warnings)
	}
}

func TestDiscoverWarnsWhenSearchIsTruncated(t *testing.T) {
	res, err := Discover(context.Background(), &fakeRunner{}, []string{"beta-labs"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	if len(res.Warnings) != 1 {
		t.Fatalf("warnings = %q, want one truncation warning", res.Warnings)
	}
	for _, want := range []string{"beta-labs", "ship-it:map"} {
		if !strings.Contains(res.Warnings[0], want) {
			t.Errorf("warning %q does not name %q", res.Warnings[0], want)
		}
	}
}

func TestDiscoverReturnsSearchError(t *testing.T) {
	_, err := Discover(context.Background(), &fakeRunner{err: errors.New("boom")}, []string{"octocat"})
	if err == nil {
		t.Fatal("Discover returned no error for a failed search")
	}
}

func TestDiscoverSkipsUnsearchableOwner(t *testing.T) {
	runner := &fakeRunner{}

	res, err := Discover(context.Background(), runner, []string{"ghost", "octocat"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	if len(res.Keys) == 0 {
		t.Error("keys are empty, want the searchable owner's flows")
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "ghost") {
		t.Errorf("warnings = %q, want one warning naming ghost", res.Warnings)
	}
	if len(runner.calls) != 3 {
		t.Errorf("searches = %d, want 3 (one for ghost, two for octocat)", len(runner.calls))
	}
}

func TestDiscoverRetainsDiscoveredMapAndSpecIssues(t *testing.T) {
	res, err := Discover(context.Background(), &fakeRunner{}, []string{"octocat"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	k := Key{Repository: "octocat/tools", Slug: "flow-a"}
	got := res.Issues[k]
	if len(got) != 2 {
		t.Fatalf("issues for %v = %+v, want map and spec", k, got)
	}
	if got[0].Label != "ship-it:map" || got[0].Number != 3 || got[0].URL != "https://github.com/octocat/tools/issues/3" {
		t.Errorf("first discovered issue = %+v, want map issue", got[0])
	}
	if got[1].Label != "ship-it:spec" || got[1].Number != 4 || got[1].URL != "https://github.com/octocat/tools/issues/4" {
		t.Errorf("second discovered issue = %+v, want spec issue", got[1])
	}
}
