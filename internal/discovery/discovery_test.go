package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

// fakeRunner serves scripted responses or recorded fixtures and records every call.
type fakeRunner struct {
	calls [][]string
	err   error
	run   func(call int, args []string) (ghrunner.Result, error)
}

func (f *fakeRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	call := len(f.calls)
	f.calls = append(f.calls, append([]string(nil), args...))
	if f.err != nil {
		return ghrunner.Result{}, f.err
	}
	if f.run != nil {
		return f.run(call, args)
	}
	name := "user_orgs.txt"
	if args[0] == "api" && len(args) > 1 && args[1] == "graphql" {
		name = "graphql_search.json"
		if strings.Contains(argValue(args, "-f", "q0="), "user:beta-labs") {
			name = "graphql_truncated.json"
		}
	}
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		return ghrunner.Result{}, err
	}
	return ghrunner.Result{Stdout: body}, nil
}

func argValue(args []string, flag, prefix string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && strings.HasPrefix(args[i+1], prefix) {
			return strings.TrimPrefix(args[i+1], prefix)
		}
	}
	return ""
}

func queryVars(args []string) map[string]string {
	vars := map[string]string{}
	for i := 0; i+1 < len(args); i++ {
		if args[i] != "-f" {
			continue
		}
		k, v, ok := strings.Cut(args[i+1], "=")
		if ok && k != "query" {
			vars[k] = v
		}
	}
	return vars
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

func TestOwnerCacheCachesForTenMinutesAndSkipsErrors(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cache := NewOwnerCache(func() time.Time { return now })
	runner := &fakeRunner{}

	got1, err := cache.Get(context.Background(), runner, "octocat")
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	want := []string{"octocat", "acme", "beta-labs"}
	if !reflect.DeepEqual(got1, want) {
		t.Fatalf("first owners = %q, want %q", got1, want)
	}
	// Mutating the returned slice must not corrupt the cached copy.
	got1[0] = "mutated"

	now = now.Add(10*time.Minute - time.Second)
	got2, err := cache.Get(context.Background(), runner, "octocat")
	if err != nil {
		t.Fatalf("cached Get: %v", err)
	}
	if !reflect.DeepEqual(got2, want) {
		t.Errorf("cached owners = %q, want %q", got2, want)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("calls within TTL = %d, want 1", len(runner.calls))
	}

	// Exact 10-minute boundary expires and triggers a fresh lookup.
	now = now.Add(time.Second)
	if _, err := cache.Get(context.Background(), runner, "octocat"); err != nil {
		t.Fatalf("expired Get: %v", err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("calls after TTL = %d, want 2", len(runner.calls))
	}

	// Login change misses the cache.
	if _, err := cache.Get(context.Background(), runner, "hubot"); err != nil {
		t.Fatalf("login-change Get: %v", err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls after login change = %d, want 3", len(runner.calls))
	}

	// Failed lookups must not be cached.
	failRunner := &fakeRunner{err: errors.New("boom")}
	if _, err := cache.Get(context.Background(), failRunner, "other"); err == nil {
		t.Fatal("expected error from failing runner")
	}
	if _, err := cache.Get(context.Background(), failRunner, "other"); err == nil {
		t.Fatal("expected error from repeated failing lookup")
	}
	if len(failRunner.calls) != 2 {
		t.Errorf("calls for failed lookups = %d, want 2 (errors must not be cached)", len(failRunner.calls))
	}
	// Previous valid entry for "hubot" remains usable until replaced by a successful lookup.
	if _, err := cache.Get(context.Background(), runner, "hubot"); err != nil {
		t.Fatalf("hubot Get after unrelated error: %v", err)
	}
	if len(runner.calls) != 3 {
		t.Errorf("calls after unrelated error = %d, want 3", len(runner.calls))
	}
}

func TestNewOwnerCacheDefaultsNilClock(t *testing.T) {
	cache := NewOwnerCache(nil)
	runner := &fakeRunner{}
	if _, err := cache.Get(context.Background(), runner, "octocat"); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if _, err := cache.Get(context.Background(), runner, "octocat"); err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if len(runner.calls) != 1 {
		t.Errorf("calls = %d, want 1", len(runner.calls))
	}
}

func TestOwnerCacheSeedReusesMatchingLoginRespectsExpiryAndMissesDifferentLogin(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cache := NewOwnerCache(func() time.Time { return now })
	runner := &fakeRunner{}

	// Seeding empty owners is ignored.
	cache.Seed("octocat", nil, now)
	if _, err := cache.Get(context.Background(), runner, "octocat"); err != nil {
		t.Fatalf("Get after empty Seed: %v", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("calls after empty Seed = %d, want 1", len(runner.calls))
	}

	seeded := []string{"octocat", "seeded-org"}
	cache.Seed("octocat", seeded, now)
	// Mutating the caller's slice must not mutate the cache.
	seeded[1] = "mutated"

	now = now.Add(orgCacheTTL - time.Second)
	got, err := cache.Get(context.Background(), runner, "octocat")
	if err != nil {
		t.Fatalf("Get from seeded cache: %v", err)
	}
	if want := []string{"octocat", "seeded-org"}; !reflect.DeepEqual(got, want) {
		t.Errorf("seeded owners = %q, want %q", got, want)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("calls for matching seeded login = %d, want 1", len(runner.calls))
	}

	// Different login misses the seeded cache.
	if _, err := cache.Get(context.Background(), runner, "hubot"); err != nil {
		t.Fatalf("Get for different login: %v", err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("calls after login mismatch = %d, want 2", len(runner.calls))
	}

	// Re-seed and verify TTL expiry triggers a fresh lookup.
	cache.Seed("octocat", []string{"octocat", "seeded-org"}, now)
	now = now.Add(orgCacheTTL)
	if _, err := cache.Get(context.Background(), runner, "octocat"); err != nil {
		t.Fatalf("Get after seeded TTL expiry: %v", err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls after seeded TTL expiry = %d, want 3", len(runner.calls))
	}
}

func TestDiscoverEmptyOwnersMakesNoCalls(t *testing.T) {
	runner := &fakeRunner{}

	res, err := Discover(context.Background(), runner, nil)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("calls = %d, want 0", len(runner.calls))
	}
	if res.Keys == nil || len(res.Keys) != 0 || res.Issues == nil || len(res.Issues) != 0 || res.Warnings == nil || len(res.Warnings) != 0 {
		t.Errorf("result = %+v, want initialized empty collections", res)
	}
}

func TestDiscoverFiveOwnersUsesOneGraphQLCall(t *testing.T) {
	runner := &fakeRunner{}
	owners := []string{"octocat", "acme", "beta-labs", "gamma", "delta"}
	runner.run = func(_ int, _ []string) (ghrunner.Result, error) {
		body, err := os.ReadFile(filepath.Join("testdata", "graphql_search.json"))
		return ghrunner.Result{Stdout: body}, err
	}

	res, err := Discover(context.Background(), runner, owners)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(runner.calls))
	}
	call := runner.calls[0]
	if call[0] != "api" || call[1] != "graphql" {
		t.Fatalf("command = %q, want api graphql", call[:2])
	}
	wantQ := "is:issue label:ship-it:map,ship-it:spec user:octocat user:acme user:beta-labs user:gamma user:delta"
	if gotQ := argValue(call, "-f", "q0="); gotQ != wantQ {
		t.Errorf("q0 = %q, want %q", gotQ, wantQ)
	}
	doc := argValue(call, "-f", "query=")
	for _, want := range []string{"c0: search(", "first: 100", "issueCount", "pageInfo", "hasNextPage", "endCursor", "labels(first: 20)"} {
		if !strings.Contains(doc, want) {
			t.Errorf("query %q missing %q", doc, want)
		}
	}
	if len(res.Keys) != 3 {
		t.Errorf("keys = %v, want 3 flows", res.Keys)
	}
}

func TestDiscoverChunksOwnersWithin256CharsAndPaginatesOnlyUnfinishedChunks(t *testing.T) {
	owners := make([]string, 0, 12)
	for i := 0; i < 12; i++ {
		owners = append(owners, fmt.Sprintf("organization-with-a-long-name-%02d", i))
	}

	runner := &fakeRunner{}
	runner.run = func(call int, args []string) (ghrunner.Result, error) {
		vars := queryVars(args)
		if call == 0 {
			if len(vars) < 2 {
				t.Errorf("call 0 vars = %v, want at least 2 chunks", vars)
			}
			for k, v := range vars {
				if strings.HasPrefix(k, "q") && len(v) > 256 {
					t.Errorf("query %s length = %d, want <= 256 (%q)", k, len(v), v)
				}
			}
			doc := argValue(args, "-f", "query=")
			data := map[string]any{}
			for i := 0; i < len(vars); i++ {
				alias := fmt.Sprintf("c%d", i)
				if !strings.Contains(doc, alias+": search(") {
					t.Errorf("call 0 query missing alias %s", alias)
				}
				conn := map[string]any{
					"issueCount": 1,
					"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
					"nodes": []map[string]any{
						{
							"repository": map[string]string{"nameWithOwner": fmt.Sprintf("acme/repo-%d", i)},
							"number":     i + 1,
							"title":      fmt.Sprintf("[flow-%d] Map", i),
							"url":        fmt.Sprintf("https://github.com/acme/repo-%d/issues/%d", i, i+1),
							"state":      "OPEN",
							"updatedAt":  "2026-01-01T00:00:00Z",
							"labels":     map[string]any{"nodes": []map[string]string{{"name": "ship-it:map"}}},
						},
					},
				}
				if i == 1 {
					conn["issueCount"] = 1000
					conn["pageInfo"] = map[string]any{"hasNextPage": true, "endCursor": "cursor-1"}
				}
				data[alias] = conn
			}
			b, err := json.Marshal(map[string]any{"data": data})
			return ghrunner.Result{Stdout: b}, err
		}

		// Second call must include only c1 with after1=cursor-1.
		doc := argValue(args, "-f", "query=")
		if strings.Contains(doc, "c0:") || strings.Contains(doc, "c2:") {
			t.Errorf("pagination call requested finished chunk: %s", doc)
		}
		if !strings.Contains(doc, "c1: search(") || !strings.Contains(doc, "after: $after1") {
			t.Errorf("pagination call missing c1 cursor argument: %s", doc)
		}
		if got := vars["after1"]; got != "cursor-1" {
			t.Errorf("after1 = %q, want cursor-1", got)
		}
		b, err := json.Marshal(map[string]any{
			"data": map[string]any{
				"c1": map[string]any{
					"issueCount": 1000,
					"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
					"nodes": []map[string]any{
						{
							"repository": map[string]string{"nameWithOwner": "acme/repo-1"},
							"number":     2,
							"title":      "[flow-1] Map",
							"url":        "https://github.com/acme/repo-1/issues/2",
							"state":      "OPEN",
							"updatedAt":  "2026-01-01T00:00:00Z",
							"labels":     map[string]any{"nodes": []map[string]string{{"name": "ship-it:map"}}},
						},
						{
							"repository": map[string]string{"nameWithOwner": "acme/repo-page2"},
							"number":     99,
							"title":      "[flow-page2] Spec",
							"url":        "https://github.com/acme/repo-page2/issues/99",
							"state":      "OPEN",
							"updatedAt":  "2026-01-02T00:00:00Z",
							"labels":     map[string]any{"nodes": []map[string]string{{"name": "ship-it:spec"}}},
						},
					},
				},
			},
		})
		return ghrunner.Result{Stdout: b}, err
	}

	res, err := Discover(context.Background(), runner, owners)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(runner.calls))
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q, want none at issueCount == 1000", res.Warnings)
	}
	page2Key := Key{Repository: "acme/repo-page2", Slug: "flow-page2"}
	if len(res.Issues[page2Key]) != 1 {
		t.Errorf("page 2 flow issues = %+v, want 1", res.Issues[page2Key])
	}
	dupKey := Key{Repository: "acme/repo-1", Slug: "flow-1"}
	if len(res.Issues[dupKey]) != 1 {
		t.Errorf("duplicate issue across pages = %+v, want deduplicated len 1", res.Issues[dupKey])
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

func TestDiscoverRetainsDiscoveredMapAndSpecIssuesIncludingMultiLabel(t *testing.T) {
	runner := &fakeRunner{}
	runner.run = func(_ int, _ []string) (ghrunner.Result, error) {
		b := `{
			"data": {
				"c0": {
					"issueCount": 2,
					"pageInfo": {"hasNextPage": false, "endCursor": ""},
					"nodes": [
						{
							"repository": {"nameWithOwner": "octocat/tools"},
							"number": 4,
							"title": "[flow-a] Combined map and spec",
							"url": "https://github.com/octocat/tools/issues/4",
							"state": "OPEN",
							"updatedAt": "2026-01-03T00:00:00Z",
							"labels": {"nodes": [{"name": "ship-it:spec"}, {"name": "ship-it:map"}, {"name": "ship-it:validated"}]}
						},
						{
							"repository": {"nameWithOwner": "octocat/tools"},
							"number": 3,
							"title": "[flow-a] Map for tools",
							"url": "https://github.com/octocat/tools/issues/3",
							"state": "OPEN",
							"updatedAt": "2026-01-01T00:00:00Z",
							"labels": {"nodes": [{"name": "ship-it:map"}]}
						},
						{
							"repository": {"nameWithOwner": "octocat/tools"},
							"number": 9,
							"title": "[flow-only-ticket] Not a map or spec",
							"url": "https://github.com/octocat/tools/issues/9",
							"state": "OPEN",
							"updatedAt": "2026-01-01T00:00:00Z",
							"labels": {"nodes": [{"name": "ship-it:ticket"}]}
						}
					]
				}
			}
		}`
		return ghrunner.Result{Stdout: []byte(b)}, nil
	}

	res, err := Discover(context.Background(), runner, []string{"octocat"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	wantKeys := []Key{{Repository: "octocat/tools", Slug: "flow-a"}}
	if !reflect.DeepEqual(res.Keys, wantKeys) {
		t.Fatalf("keys = %v, want %v", res.Keys, wantKeys)
	}
	got := res.Issues[wantKeys[0]]
	if len(got) != 3 {
		t.Fatalf("issues = %+v, want 3 sorted entries", got)
	}
	if got[0].Label != "ship-it:map" || got[0].Number != 3 ||
		got[1].Label != "ship-it:map" || got[1].Number != 4 ||
		got[2].Label != "ship-it:spec" || got[2].Number != 4 {
		t.Errorf("issues = %+v, want (map #3, map #4, spec #4)", got)
	}
}

func TestDiscoverWarnsWhenIssueCountExceeds1000(t *testing.T) {
	t.Run("warns once across pages when issueCount > 1000", func(t *testing.T) {
		runner := &fakeRunner{}
		runner.run = func(call int, _ []string) (ghrunner.Result, error) {
			hasNext := call == 0
			cursor := ""
			if hasNext {
				cursor = "p2"
			}
			b, err := json.Marshal(map[string]any{
				"data": map[string]any{
					"c0": map[string]any{
						"issueCount": 1001,
						"pageInfo":   map[string]any{"hasNextPage": hasNext, "endCursor": cursor},
						"nodes":      []any{},
					},
				},
			})
			return ghrunner.Result{Stdout: b}, err
		}

		res, err := Discover(context.Background(), runner, []string{"beta-labs", "gamma"})
		if err != nil {
			t.Fatalf("Discover: %v", err)
		}
		if len(res.Warnings) != 1 {
			t.Fatalf("warnings = %q, want 1 warning", res.Warnings)
		}
		for _, want := range []string{"beta-labs", "gamma", "1000"} {
			if !strings.Contains(res.Warnings[0], want) {
				t.Errorf("warning %q missing %q", res.Warnings[0], want)
			}
		}
	})

	t.Run("no warning at exactly 1000", func(t *testing.T) {
		runner := &fakeRunner{}
		runner.run = func(_ int, _ []string) (ghrunner.Result, error) {
			b := `{"data":{"c0":{"issueCount":1000,"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[]}}}`
			return ghrunner.Result{Stdout: []byte(b)}, nil
		}

		res, err := Discover(context.Background(), runner, []string{"beta-labs"})
		if err != nil {
			t.Fatalf("Discover: %v", err)
		}
		if len(res.Warnings) != 0 {
			t.Errorf("warnings = %q, want none", res.Warnings)
		}
	})

	t.Run("fixture over 1000 emits warning", func(t *testing.T) {
		res, err := Discover(context.Background(), &fakeRunner{}, []string{"beta-labs"})
		if err != nil {
			t.Fatalf("Discover: %v", err)
		}
		if len(res.Warnings) != 1 {
			t.Fatalf("warnings = %q, want 1 warning", res.Warnings)
		}
		for _, want := range []string{"beta-labs", "1000"} {
			if !strings.Contains(res.Warnings[0], want) {
				t.Errorf("warning %q missing %q", res.Warnings[0], want)
			}
		}
	})
}

func TestDiscoverSkipsUnsearchableSingleOwner(t *testing.T) {
	tests := []struct {
		name     string
		exitCode int
		errObj   map[string]any
	}{
		{
			name:     "cannot be searched with exit 1",
			exitCode: 1,
			errObj:   map[string]any{"type": "INVALID", "path": []string{"c0"}, "message": "The listed users and repositories cannot be searched"},
		},
		{
			name:     "NOT_FOUND with exit 0",
			exitCode: 0,
			errObj:   map[string]any{"type": "not_found", "path": []string{"c0"}, "message": "Could not resolve owner"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{}
			runner.run = func(_ int, _ []string) (ghrunner.Result, error) {
				b, err := json.Marshal(map[string]any{
					"data":   map[string]any{"c0": nil},
					"errors": []any{tt.errObj},
				})
				return ghrunner.Result{ExitCode: tt.exitCode, Stdout: b}, err
			}

			res, err := Discover(context.Background(), runner, []string{"ghost"})
			if err != nil {
				t.Fatalf("Discover: %v", err)
			}
			if len(runner.calls) != 1 {
				t.Errorf("calls = %d, want 1", len(runner.calls))
			}
			if len(res.Keys) != 0 {
				t.Errorf("keys = %v, want empty", res.Keys)
			}
			if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "ghost") {
				t.Errorf("warnings = %q, want 1 warning naming ghost", res.Warnings)
			}
		})
	}
}

func TestDiscoverIsolatesUnsearchableOwnerInMultiOwnerChunk(t *testing.T) {
	runner := &fakeRunner{}
	runner.run = func(call int, args []string) (ghrunner.Result, error) {
		switch call {
		case 0:
			b := `{
				"data": {"c0": null},
				"errors": [{"type": "INVALID", "path": ["c0"], "message": "The listed users and repositories cannot be searched"}]
			}`
			return ghrunner.Result{ExitCode: 1, Stdout: []byte(b)}, nil
		case 1:
			vars := queryVars(args)
			if len(vars) != 2 {
				t.Errorf("follow-up vars = %v, want 2 single-owner queries", vars)
			}
			if vars["q0"] != "is:issue label:ship-it:map,ship-it:spec user:ghost" ||
				vars["q1"] != "is:issue label:ship-it:map,ship-it:spec user:octocat" {
				t.Errorf("follow-up vars = %v, want ghost and octocat", vars)
			}
			b := `{
				"data": {
					"c0": null,
					"c1": {
						"issueCount": 1,
						"pageInfo": {"hasNextPage": false, "endCursor": ""},
						"nodes": [{
							"repository": {"nameWithOwner": "octocat/tools"},
							"number": 3,
							"title": "[flow-a] Map for tools",
							"url": "https://github.com/octocat/tools/issues/3",
							"state": "OPEN",
							"updatedAt": "2026-01-01T00:00:00Z",
							"labels": {"nodes": [{"name": "ship-it:map"}]}
						}]
					}
				},
				"errors": [{"type": "NOT_FOUND", "path": ["c0"], "message": "Could not resolve"}]
			}`
			return ghrunner.Result{ExitCode: 1, Stdout: []byte(b)}, nil
		default:
			t.Fatalf("unexpected call %d: %v", call, args)
			return ghrunner.Result{}, nil
		}
	}

	res, err := Discover(context.Background(), runner, []string{"ghost", "octocat"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(runner.calls))
	}
	if want := []Key{{Repository: "octocat/tools", Slug: "flow-a"}}; !reflect.DeepEqual(res.Keys, want) {
		t.Errorf("keys = %v, want %v", res.Keys, want)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "ghost") {
		t.Errorf("warnings = %q, want 1 warning naming ghost", res.Warnings)
	}
}

func TestDiscoverIsolatesRetryWithSiblingPaginationWithoutAliasCollision(t *testing.T) {
	longA := "organization-with-a-long-name-alpha-01"
	longB := "organization-with-a-long-name-beta-02"
	longC := "organization-with-a-long-name-gamma-03"
	longD := "organization-with-a-long-name-delta-04"
	longE := "organization-with-a-long-name-epsil-05"
	longF := "organization-with-a-long-name-zeta-006"
	owners := []string{longA, longB, longC, longD, longE, longF}

	runner := &fakeRunner{}
	runner.run = func(call int, args []string) (ghrunner.Result, error) {
		switch call {
		case 0:
			// Force c0 to fail as multi-owner unsearchable while c1 survives and has a second page.
			b := `{
				"data": {
					"c0": null,
					"c1": {
						"issueCount": 2,
						"pageInfo": {"hasNextPage": true, "endCursor": "sib-p2"},
						"nodes": []
					}
				},
				"errors": [{"type": "NOT_FOUND", "path": ["c0"], "message": "cannot be searched"}]
			}`
			return ghrunner.Result{ExitCode: 1, Stdout: []byte(b)}, nil
		case 1:
			vars := queryVars(args)
			data := map[string]any{}
			for k := range vars {
				alias := "c" + strings.TrimPrefix(k, "q")
				hasNext := alias == "c1"
				cursor := ""
				if hasNext {
					cursor = "retry-p2"
				}
				data[alias] = map[string]any{
					"issueCount": 1,
					"pageInfo":   map[string]any{"hasNextPage": hasNext, "endCursor": cursor},
					"nodes":      []any{},
				}
			}
			b, err := json.Marshal(map[string]any{"data": data})
			return ghrunner.Result{Stdout: b}, err
		case 2:
			vars := queryVars(args)
			seenCursors := map[string]bool{}
			data := map[string]any{}
			for k, v := range vars {
				if strings.HasPrefix(k, "after") {
					seenCursors[v] = true
					alias := "c" + strings.TrimPrefix(k, "after")
					data[alias] = map[string]any{
						"issueCount": 1,
						"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
						"nodes":      []any{},
					}
				}
			}
			if !seenCursors["sib-p2"] || !seenCursors["retry-p2"] {
				t.Errorf("page 2 cursors = %v, want both sib-p2 and retry-p2", seenCursors)
			}
			b, err := json.Marshal(map[string]any{"data": data})
			return ghrunner.Result{Stdout: b}, err
		default:
			t.Fatalf("unexpected call %d", call)
			return ghrunner.Result{}, nil
		}
	}

	if _, err := Discover(context.Background(), runner, owners); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls = %d, want 3", len(runner.calls))
	}
}

func TestDiscoverAbortsImmediatelyOnRateLimit(t *testing.T) {
	tests := []struct {
		name         string
		calls        []ghrunner.Result
		wantCalls    int
		wantGQLTyped bool
	}{
		{
			name: "RATE_LIMITED stdout with exit 0",
			calls: []ghrunner.Result{
				{ExitCode: 0, Stdout: []byte(`{"errors":[{"type":"RATE_LIMITED","path":["c0"],"message":"API rate limit already exceeded"}]}`)},
			},
			wantCalls:    1,
			wantGQLTyped: true,
		},
		{
			name: "RATE_LIMITED stdout with exit 1",
			calls: []ghrunner.Result{
				{ExitCode: 1, Stdout: []byte(`{"errors":[{"type":"RATE_LIMITED","path":["c0"],"message":"quota exceeded"}]}`)},
			},
			wantCalls:    1,
			wantGQLTyped: true,
		},
		{
			name: "secondary rate limit stdout with exit 1",
			calls: []ghrunner.Result{
				{ExitCode: 1, Stdout: []byte(`{"errors":[{"type":"INTERNAL","path":["c0"],"message":"You have exceeded a secondary rate limit"}]}`)},
			},
			wantCalls:    1,
			wantGQLTyped: true,
		},
		{
			name: "HTTP 429 stderr with non-json stdout",
			calls: []ghrunner.Result{
				{ExitCode: 1, Stdout: []byte("plain error"), Stderr: []byte("HTTP 429: too many requests")},
			},
			wantCalls:    1,
			wantGQLTyped: false,
		},
		{
			name: "HTTP 403 stderr alongside NOT_FOUND stdout",
			calls: []ghrunner.Result{
				{ExitCode: 1, Stdout: []byte(`{"errors":[{"type":"NOT_FOUND","path":["c0"],"message":"cannot be searched"}]}`), Stderr: []byte("HTTP 403: abuse detection")},
			},
			wantCalls:    1,
			wantGQLTyped: true,
		},
		{
			name: "RATE_LIMITED during follow-up retry batch",
			calls: []ghrunner.Result{
				{ExitCode: 1, Stdout: []byte(`{"errors":[{"type":"INVALID","path":["c0"],"message":"cannot be searched"}]}`)},
				{ExitCode: 1, Stdout: []byte(`{"errors":[{"type":"RATE_LIMITED","path":["c0"],"message":"API rate limit exceeded"}]}`)},
			},
			wantCalls:    2,
			wantGQLTyped: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{}
			runner.run = func(call int, _ []string) (ghrunner.Result, error) {
				return tt.calls[call], nil
			}
			res, err := Discover(context.Background(), runner, []string{"ghost", "octocat"})
			if err == nil {
				t.Fatal("expected rate-limit error, got nil")
			}
			if !ghrunner.IsRateLimitError(err) {
				t.Errorf("IsRateLimitError(%v) = false, want true", err)
			}
			var gqlErrs *ghrunner.GraphQLErrors
			if got := errors.As(err, &gqlErrs); got != tt.wantGQLTyped {
				t.Errorf("errors.As(*GraphQLErrors) = %v, want %v (err=%v)", got, tt.wantGQLTyped, err)
			}
			if len(runner.calls) != tt.wantCalls {
				t.Errorf("calls = %d, want %d", len(runner.calls), tt.wantCalls)
			}
			if len(res.Warnings) != 0 {
				t.Errorf("warnings = %q, want none on rate limit abort", res.Warnings)
			}
		})
	}
}

func TestDiscoverReturnsSearchError(t *testing.T) {
	t.Run("runner error", func(t *testing.T) {
		if _, err := Discover(context.Background(), &fakeRunner{err: errors.New("boom")}, []string{"octocat"}); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("non-zero exit with non-json stderr", func(t *testing.T) {
		runner := &fakeRunner{run: func(_ int, _ []string) (ghrunner.Result, error) {
			return ghrunner.Result{ExitCode: 1, Stderr: []byte("network timeout")}, nil
		}}
		if _, err := Discover(context.Background(), runner, []string{"octocat"}); err == nil || !strings.Contains(err.Error(), "network timeout") {
			t.Fatalf("err = %v, want network timeout", err)
		}
	})
	t.Run("non-alias-scoped NOT_FOUND returns error", func(t *testing.T) {
		runner := &fakeRunner{run: func(_ int, _ []string) (ghrunner.Result, error) {
			return ghrunner.Result{ExitCode: 1, Stdout: []byte(`{"errors":[{"type":"NOT_FOUND","message":"cannot be searched"}]}`)}, nil
		}}
		if _, err := Discover(context.Background(), runner, []string{"ghost", "octocat"}); err == nil {
			t.Fatal("expected error for non-alias-scoped error")
		}
		if len(runner.calls) != 1 {
			t.Errorf("calls = %d, want 1", len(runner.calls))
		}
	})
	t.Run("non-unsearchable alias-scoped error returns error", func(t *testing.T) {
		runner := &fakeRunner{run: func(_ int, _ []string) (ghrunner.Result, error) {
			return ghrunner.Result{ExitCode: 1, Stdout: []byte(`{"errors":[{"type":"INTERNAL","path":["c0"],"message":"boom"}]}`)}, nil
		}}
		if _, err := Discover(context.Background(), runner, []string{"octocat"}); err == nil {
			t.Fatal("expected error for INTERNAL GraphQL error")
		}
	})
}
