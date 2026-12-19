package poller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

var reProbeAlias = regexp.MustCompile(`(q\d+): repository\(owner: \$(\w+), name: \$(\w+)\) \{ issues\(filterBy: \{since: \$(\w+)\}\) \{ totalCount \} pullRequests\(first: 1, orderBy: \{field: UPDATED_AT, direction: DESC\}\) \{ nodes \{ updatedAt \} \} \}`)

type probeAliasRef struct {
	alias string
	repo  string
	since string
}

func isProbeQuery(query string) bool {
	return strings.Contains(query, "issues(filterBy: {since:")
}

func parseProbeAliases(args []string) []probeAliasRef {
	vars := graphqlVars(args)
	matches := reProbeAlias.FindAllStringSubmatch(vars["query"], -1)
	refs := make([]probeAliasRef, 0, len(matches))
	for _, m := range matches {
		refs = append(refs, probeAliasRef{
			alias: m[1],
			repo:  vars[m[2]] + "/" + vars[m[3]],
			since: vars[m[4]],
		})
	}
	return refs
}

type probeFixture struct {
	issueCount int
	prUpdates  []string
	gqlErr     *ghrunner.GraphQLError
}

func respondProbeBatch(aliases []probeAliasRef, lookup func(probeAliasRef) probeFixture, exitCode int) (ghrunner.Result, error) {
	data := map[string]any{}
	var gqlErrs []ghrunner.GraphQLError
	for _, a := range aliases {
		f := lookup(a)
		if f.gqlErr != nil {
			cp := *f.gqlErr
			cp.Path = []any{a.alias}
			gqlErrs = append(gqlErrs, cp)
			data[a.alias] = nil
			continue
		}
		nodes := make([]map[string]any, 0, len(f.prUpdates))
		for _, ts := range f.prUpdates {
			nodes = append(nodes, map[string]any{"updatedAt": ts})
		}
		data[a.alias] = map[string]any{
			"issues":       map[string]any{"totalCount": f.issueCount},
			"pullRequests": map[string]any{"nodes": nodes},
		}
	}
	payload := map[string]any{"data": data}
	if len(gqlErrs) > 0 {
		payload["errors"] = gqlErrs
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return ghrunner.Result{}, err
	}
	return ghrunner.Result{Stdout: body, ExitCode: exitCode}, nil
}

type funcRunner struct {
	fn func(ctx context.Context, args ...string) (ghrunner.Result, error)
}

func (f funcRunner) Run(ctx context.Context, args ...string) (ghrunner.Result, error) {
	return f.fn(ctx, args...)
}

func TestProbeReposEmptyTargetsMakesNoCalls(t *testing.T) {
	calls := 0
	runner := funcRunner{fn: func(context.Context, ...string) (ghrunner.Result, error) {
		calls++
		return ghrunner.Result{}, errors.New("should not be called")
	}}

	changed, err := probeRepos(context.Background(), runner, nil)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if len(changed) != 0 {
		t.Errorf("changed = %v, want empty map", changed)
	}
	if calls != 0 {
		t.Errorf("gh calls = %d, want 0", calls)
	}
}

func TestProbeReposQueryShapeChunkingAndInvalidRepos(t *testing.T) {
	since := time.Date(2026, 1, 2, 15, 4, 5, 0, time.FixedZone("UTC+2", 2*3600))
	wantSince := since.UTC().Format(time.RFC3339)

	targets := make([]probeTarget, 0, 52)
	for i := 0; i < 51; i++ {
		targets = append(targets, probeTarget{
			Repository: fmt.Sprintf("acme/repo-%02d", i),
			Since:      since,
		})
	}
	targets = append(targets, probeTarget{Repository: "invalid-repo", Since: since})

	var calls [][]string
	runner := funcRunner{fn: func(_ context.Context, args ...string) (ghrunner.Result, error) {
		calls = append(calls, append([]string(nil), args...))
		if args[0] != "api" || args[1] != "graphql" {
			t.Fatalf("command = %v, want gh api graphql", args)
		}
		vars := graphqlVars(args)
		q := vars["query"]
		if strings.Contains(strings.ToLower(q), "mutation") || strings.Contains(strings.ToLower(q), "subscription") {
			t.Errorf("query must be read-only: %s", q)
		}
		if strings.Contains(q, "labels:") {
			t.Errorf("issues probe must not filter by labels: %s", q)
		}
		aliases := parseProbeAliases(args)
		for _, a := range aliases {
			if a.since != wantSince {
				t.Errorf("alias %s since = %q, want %q", a.alias, a.since, wantSince)
			}
		}
		return respondProbeBatch(aliases, func(probeAliasRef) probeFixture { return probeFixture{} }, 0)
	}}

	changed, err := probeRepos(context.Background(), runner, targets)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if len(calls) != 2 {
		t.Fatalf("probe calls = %d, want 2 (50 + 1)", len(calls))
	}
	if got := len(parseProbeAliases(calls[0])); got != maxProbeAliases {
		t.Errorf("chunk 0 aliases = %d, want %d", got, maxProbeAliases)
	}
	if got := len(parseProbeAliases(calls[1])); got != 1 {
		t.Errorf("chunk 1 aliases = %d, want 1", got)
	}
	if !changed["invalid-repo"] {
		t.Errorf("invalid-repo changed = %v, want true", changed["invalid-repo"])
	}
	for i := 0; i < 51; i++ {
		repo := fmt.Sprintf("acme/repo-%02d", i)
		if changed[repo] {
			t.Errorf("%s changed = true, want false", repo)
		}
	}

	// All invalid targets must emit zero gh calls.
	calls = nil
	badOnly := []probeTarget{
		{Repository: "noslash", Since: since},
		{Repository: "/name", Since: since},
		{Repository: "owner/", Since: since},
		{Repository: "a/b/c", Since: since},
		{Repository: "owner/bad name", Since: since},
	}
	changed, err = probeRepos(context.Background(), runner, badOnly)
	if err != nil {
		t.Fatalf("badOnly err = %v, want nil", err)
	}
	if len(calls) != 0 {
		t.Errorf("badOnly gh calls = %d, want 0", len(calls))
	}
	for _, tgt := range badOnly {
		if !changed[tgt.Repository] {
			t.Errorf("%q changed = false, want true", tgt.Repository)
		}
	}
}

func TestProbeReposChangeDetection(t *testing.T) {
	since := t0
	tests := []struct {
		name    string
		fixture probeFixture
		want    bool
	}{
		{"no issues and no PRs", probeFixture{issueCount: 0}, false},
		{"issue update detected", probeFixture{issueCount: 1}, true},
		{"PR strictly before since", probeFixture{prUpdates: []string{since.Add(-time.Second).Format(time.RFC3339)}}, false},
		{"PR equal to since", probeFixture{prUpdates: []string{since.Format(time.RFC3339)}}, true},
		{"PR after since", probeFixture{prUpdates: []string{since.Add(time.Second).Format(time.RFC3339)}}, true},
		{"PR invalid RFC3339", probeFixture{prUpdates: []string{"not-a-timestamp"}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := funcRunner{fn: func(_ context.Context, args ...string) (ghrunner.Result, error) {
				return respondProbeBatch(parseProbeAliases(args), func(probeAliasRef) probeFixture { return tt.fixture }, 0)
			}}
			got, err := probeRepos(context.Background(), runner, []probeTarget{{Repository: "acme/app", Since: since}})
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if got["acme/app"] != tt.want {
				t.Errorf("changed = %v, want %v", got["acme/app"], tt.want)
			}
		})
	}
}

func TestProbeReposPartialVsWholeProbeErrors(t *testing.T) {
	t.Run("alias-scoped error marks only failing repo even with non-zero exit", func(t *testing.T) {
		for _, exitCode := range []int{0, 1} {
			t.Run(fmt.Sprintf("exit_%d", exitCode), func(t *testing.T) {
				runner := funcRunner{fn: func(_ context.Context, args ...string) (ghrunner.Result, error) {
					return respondProbeBatch(parseProbeAliases(args), func(a probeAliasRef) probeFixture {
						if a.repo == "acme/bad" {
							return probeFixture{gqlErr: &ghrunner.GraphQLError{Type: "NOT_FOUND", Message: "Could not resolve"}}
						}
						return probeFixture{}
					}, exitCode)
				}}
				got, err := probeRepos(context.Background(), runner, []probeTarget{
					{Repository: "acme/bad", Since: t0},
					{Repository: "acme/good", Since: t0},
				})
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				if !got["acme/bad"] || got["acme/good"] {
					t.Errorf("changed = %v, want bad=true good=false", got)
				}
			})
		}
	})

	targets := make([]probeTarget, 0, 102)
	for i := 0; i < 102; i++ {
		targets = append(targets, probeTarget{Repository: fmt.Sprintf("acme/r%02d", i), Since: t0})
	}
	wholeErrors := []struct {
		name string
		run  func(call int) (ghrunner.Result, error)
	}{
		{
			name: "runner error",
			run: func(int) (ghrunner.Result, error) {
				return ghrunner.Result{}, errors.New("connection reset")
			},
		},
		{
			name: "invalid JSON",
			run: func(int) (ghrunner.Result, error) {
				return ghrunner.Result{Stdout: []byte("{bad")}, nil
			},
		},
		{
			name: "unscoped GraphQL error",
			run: func(int) (ghrunner.Result, error) {
				return ghrunner.Result{
					Stdout: []byte(`{"errors":[{"type":"INTERNAL","message":"boom"}]}`),
				}, nil
			},
		},
		{
			name: "non-zero exit without stdout errors",
			run: func(int) (ghrunner.Result, error) {
				return ghrunner.Result{ExitCode: 1, Stderr: []byte("HTTP 502")}, nil
			},
		},
		{
			name: "second chunk whole-probe error routes all targets including chunk 1",
			run: func(call int) (ghrunner.Result, error) {
				if call == 1 {
					return ghrunner.Result{Stdout: []byte(`{"data":{}}`)}, nil
				}
				return ghrunner.Result{ExitCode: 1, Stderr: []byte("HTTP 503")}, nil
			},
		},
	}
	for _, tt := range wholeErrors {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			runner := funcRunner{fn: func(_ context.Context, args ...string) (ghrunner.Result, error) {
				calls++
				if tt.name == "second chunk whole-probe error routes all targets including chunk 1" && calls == 1 {
					return respondProbeBatch(parseProbeAliases(args), func(probeAliasRef) probeFixture { return probeFixture{} }, 0)
				}
				return tt.run(calls)
			}}
			got, err := probeRepos(context.Background(), runner, targets)
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			wantCalls := 1
			if tt.name == "second chunk whole-probe error routes all targets including chunk 1" {
				wantCalls = 2
			}
			if calls != wantCalls {
				t.Errorf("calls = %d, want %d (must abort remaining chunks)", calls, wantCalls)
			}
			for _, tgt := range targets {
				if !got[tgt.Repository] {
					t.Errorf("%s changed = false, want true", tgt.Repository)
				}
			}
		})
	}
}

func TestProbeReposRateLimitAbortsRemainingChunks(t *testing.T) {
	targets := make([]probeTarget, 0, 102)
	for i := 0; i < 102; i++ {
		targets = append(targets, probeTarget{Repository: fmt.Sprintf("acme/r%02d", i), Since: t0})
	}

	t.Run("stdout RATE_LIMITED wraps GraphQLErrors", func(t *testing.T) {
		calls := 0
		runner := funcRunner{fn: func(context.Context, ...string) (ghrunner.Result, error) {
			calls++
			return ghrunner.Result{
				ExitCode: 1,
				Stdout:   []byte(`{"errors":[{"type":"RATE_LIMITED","path":["q0"],"message":"API rate limit exceeded"}]}`),
			}, nil
		}}
		_, err := probeRepos(context.Background(), runner, targets)
		if err == nil {
			t.Fatal("err = nil, want rate-limit error")
		}
		if calls != 1 {
			t.Errorf("calls = %d, want 1 (must abort remaining chunks)", calls)
		}
		var gqlErrs *ghrunner.GraphQLErrors
		if !errors.As(err, &gqlErrs) {
			t.Errorf("err %v does not wrap *ghrunner.GraphQLErrors", err)
		}
		if !isRateLimit(err) {
			t.Errorf("isRateLimit(%v) = false, want true", err)
		}
	})

	t.Run("stderr secondary rate limit aborts immediately", func(t *testing.T) {
		calls := 0
		runner := funcRunner{fn: func(context.Context, ...string) (ghrunner.Result, error) {
			calls++
			return ghrunner.Result{
				ExitCode: 1,
				Stderr:   []byte("You have exceeded a secondary rate limit"),
			}, nil
		}}
		_, err := probeRepos(context.Background(), runner, targets)
		if err == nil {
			t.Fatal("err = nil, want rate-limit error")
		}
		if calls != 1 {
			t.Errorf("calls = %d, want 1", calls)
		}
		if !isRateLimit(err) {
			t.Errorf("isRateLimit(%v) = false, want true", err)
		}
	})
}

func TestFlowCacheClassifyAndPrune(t *testing.T) {
	c := newFlowCache()
	settledStage := stage.MergedClosed
	openStage := stage.Implement
	kSettled := discovery.Key{Repository: "acme/settled", Slug: "s"}
	kUnsettled := discovery.Key{Repository: "acme/active", Slug: "a"}
	kErr := discovery.Key{Repository: "acme/err", Slug: "e"}
	baseIssues := []discovery.Issue{{Number: 1, Label: "ship-it:spec", State: "CLOSED", UpdatedAt: "2026-01-01T00:00:00Z"}}
	changedIssues := []discovery.Issue{{Number: 1, Label: "ship-it:spec", State: "OPEN", UpdatedAt: "2026-01-02T00:00:00Z"}}

	// Uncached repo -> directRead.
	if dr, np := c.classifyRepo("acme/active", []discovery.Key{kUnsettled}, nil, t0); !dr || np {
		t.Errorf("uncached = (%v, %v), want (true, false)", dr, np)
	}

	c.put(kSettled, baseIssues, snapshot.Flow{Key: kSettled.String(), Stage: &settledStage}, nil, t0)
	c.setRepoLastRead("acme/settled", t0)
	c.put(kUnsettled, baseIssues, snapshot.Flow{Key: kUnsettled.String(), Stage: &openStage}, nil, t0)
	c.recordError(kErr, baseIssues, errors.New("boom"), t0)
	c.setRepoLastRead("acme/err", t0)

	// All-settled unchanged repo without read error -> skip.
	if dr, np := c.classifyRepo("acme/settled", []discovery.Key{kSettled}, map[discovery.Key][]discovery.Issue{kSettled: baseIssues}, t0); dr || np {
		t.Errorf("settled unchanged = (%v, %v), want (false, false)", dr, np)
	}
	// Settled changed discovery stamps -> directRead.
	if dr, np := c.classifyRepo("acme/settled", []discovery.Key{kSettled}, map[discovery.Key][]discovery.Issue{kSettled: changedIssues}, t0); !dr || np {
		t.Errorf("settled changed = (%v, %v), want (true, false)", dr, np)
	}
	// ReadError -> directRead.
	if dr, np := c.classifyRepo("acme/err", []discovery.Key{kErr}, map[discovery.Key][]discovery.Issue{kErr: baseIssues}, t0); !dr || np {
		t.Errorf("readError = (%v, %v), want (true, false)", dr, np)
	}
	// Unsettled without repoLastRead -> directRead.
	if dr, np := c.classifyRepo("acme/active", []discovery.Key{kUnsettled}, map[discovery.Key][]discovery.Issue{kUnsettled: baseIssues}, t0); !dr || np {
		t.Errorf("missing repoLastRead = (%v, %v), want (true, false)", dr, np)
	}

	c.setRepoLastRead("acme/active", t0)
	// Just before 10m -> needsProbe.
	if dr, np := c.classifyRepo("acme/active", []discovery.Key{kUnsettled}, map[discovery.Key][]discovery.Issue{kUnsettled: baseIssues}, t0.Add(safetyNetInterval-time.Second)); dr || !np {
		t.Errorf("before safety net = (%v, %v), want (false, true)", dr, np)
	}
	// At 10m -> directRead.
	if dr, np := c.classifyRepo("acme/active", []discovery.Key{kUnsettled}, map[discovery.Key][]discovery.Issue{kUnsettled: baseIssues}, t0.Add(safetyNetInterval)); !dr || np {
		t.Errorf("at safety net = (%v, %v), want (true, false)", dr, np)
	}

	// Mixed settled unchanged + unsettled within safety net -> needsProbe.
	kSettledSibling := discovery.Key{Repository: "acme/active", Slug: "done"}
	c.put(kSettledSibling, baseIssues, snapshot.Flow{Key: kSettledSibling.String(), Stage: &settledStage}, nil, t0)
	if dr, np := c.classifyRepo("acme/active", []discovery.Key{kSettledSibling, kUnsettled}, map[discovery.Key][]discovery.Issue{kSettledSibling: baseIssues, kUnsettled: baseIssues}, t0.Add(time.Minute)); dr || !np {
		t.Errorf("mixed repo = (%v, %v), want (false, true)", dr, np)
	}

	// prune removes absent repositories from repoLastRead and keeps present ones.
	c.prune([]discovery.Key{kUnsettled})
	if _, ok := c.repoLastReadAt("acme/settled"); ok {
		t.Errorf("acme/settled remained in repoLastRead after prune")
	}
	if _, ok := c.repoLastReadAt("acme/err"); ok {
		t.Errorf("acme/err remained in repoLastRead after prune")
	}
	if got, ok := c.repoLastReadAt("acme/active"); !ok || !got.Equal(t0) {
		t.Errorf("acme/active repoLastRead = (%v, %v), want (%v, true)", got, ok, t0)
	}
}

type probePollerRunner struct {
	mu             sync.Mutex
	clock          *fakeClock
	readCost       time.Duration
	maps           []searchFixtureItem
	specs          []searchFixtureItem
	flows          map[string]flowFixture
	probes         map[string]probeFixture
	probeResult    *ghrunner.Result
	probeErr       error
	rateLimitJSON  string
	discoveryCalls int
	probeCalls     int
	flowCalls      int
	probedRepos    []string
	readRepos      []string
	holdIssues     chan struct{}
	issuesStarted  chan struct{}
}

func newProbePollerRunner(clk *fakeClock) *probePollerRunner {
	return &probePollerRunner{
		clock:  clk,
		flows:  map[string]flowFixture{},
		probes: map[string]probeFixture{},
	}
}

func (r *probePollerRunner) resetCounts() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.discoveryCalls = 0
	r.probeCalls = 0
	r.flowCalls = 0
	r.probedRepos = nil
	r.readRepos = nil
}

func (r *probePollerRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	if args[0] != "api" {
		return ghrunner.Result{}, errors.New("unexpected gh command")
	}
	if args[1] == "rate_limit" {
		return ghrunner.Result{Stdout: []byte(r.rateLimitJSON)}, nil
	}
	if args[1] != "graphql" {
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	}
	q := graphqlVars(args)["query"]
	if isProbeQuery(q) {
		r.mu.Lock()
		r.probeCalls++
		aliases := parseProbeAliases(args)
		for _, a := range aliases {
			r.probedRepos = append(r.probedRepos, a.repo)
		}
		overrideRes := r.probeResult
		overrideErr := r.probeErr
		probes := make(map[string]probeFixture, len(r.probes))
		for k, v := range r.probes {
			probes[k] = v
		}
		r.mu.Unlock()
		if overrideErr != nil {
			return ghrunner.Result{}, overrideErr
		}
		if overrideRes != nil {
			return *overrideRes, nil
		}
		return respondProbeBatch(aliases, func(a probeAliasRef) probeFixture {
			return probes[a.repo]
		}, 0)
	}
	switch graphqlPhase(q) {
	case "discovery":
		r.mu.Lock()
		r.discoveryCalls++
		maps := append([]searchFixtureItem(nil), r.maps...)
		specs := append([]searchFixtureItem(nil), r.specs...)
		r.mu.Unlock()
		return ghrunner.Result{Stdout: mustMarshalGraphQLSearch(maps, specs)}, nil
	case "issues":
		r.mu.Lock()
		r.flowCalls++
		aliases := parseIssueAliases(args)
		for _, a := range aliases {
			r.readRepos = append(r.readRepos, a.repo)
		}
		if r.clock != nil && r.readCost > 0 {
			r.clock.now = r.clock.now.Add(r.readCost)
		}
		hold := r.holdIssues
		started := r.issuesStarted
		r.mu.Unlock()
		if hold != nil {
			if started != nil {
				select {
				case started <- struct{}{}:
				default:
				}
			}
			<-hold
		}
		return respondIssuesBatch(aliases, func(repo string) ([]byte, *ghrunner.GraphQLError, error) {
			r.mu.Lock()
			f := r.flows[repo]
			r.mu.Unlock()
			if f.err != nil {
				return nil, &ghrunner.GraphQLError{Type: "INTERNAL", Message: f.err.Error()}, nil
			}
			return f.issues, nil, nil
		})
	case "specs":
		return respondSpecsBatch(parseSpecAliases(args), func(repo string) ([]byte, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.flows[repo].issues, nil
		})
	case "prs":
		return respondPRsBatch(parsePRAliases(args), func(repo, _ string) ([]byte, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(r.flows[repo].prs) == 0 {
				return []byte("[]"), nil
			}
			return r.flows[repo].prs, nil
		})
	}
	return ghrunner.Result{}, errors.New("unexpected graphql query")
}

func TestPollerWarmPollProbesAndHandlesChangesAndSafetyNet(t *testing.T) {
	clk := &fakeClock{now: t0}
	r := newProbePollerRunner(clk)
	r.maps = []searchFixtureItem{
		makeSearchItem("acme/done", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z"),
		makeSearchItem("acme/active", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z"),
	}
	r.specs = []searchFixtureItem{
		makeSearchItem("acme/done", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z"),
		makeSearchItem("acme/active", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z"),
	}
	r.flows["acme/done"] = flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON}
	r.flows["acme/active"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	// Cold poll: reads both repos, no probe.
	p.poll(context.Background())
	if r.probeCalls != 0 || r.flowCalls != 1 {
		t.Fatalf("cold poll calls: probe=%d flow=%d, want 0 and 1", r.probeCalls, r.flowCalls)
	}

	// Warm unchanged poll: 1 discovery + 1 probe (only acme/active) + 0 flow reads.
	r.resetCounts()
	clk.now = clk.now.Add(time.Minute)
	r.probes["acme/active"] = probeFixture{
		issueCount: 0,
		prUpdates:  []string{t0.Add(-time.Second).Format(time.RFC3339)},
	}
	p.poll(context.Background())
	if r.discoveryCalls != 1 || r.probeCalls != 1 || r.flowCalls != 0 {
		t.Fatalf("warm unchanged calls: discovery=%d probe=%d flow=%d, want 1, 1, 0", r.discoveryCalls, r.probeCalls, r.flowCalls)
	}
	if !reflect.DeepEqual(r.probedRepos, []string{"acme/active"}) {
		t.Errorf("probedRepos = %v, want [acme/active] (settled repo must be skipped)", r.probedRepos)
	}

	// Issue change triggers batched re-read and snapshot update.
	r.resetCounts()
	clk.now = clk.now.Add(time.Minute)
	r.probes["acme/active"] = probeFixture{issueCount: 1}
	r.flows["acme/active"] = flowFixture{issues: cacheIssuesUnsettledUpdatedJSON, prs: cachePRsOpenJSON}
	p.poll(context.Background())
	if r.flowCalls != 1 || !reflect.DeepEqual(r.readRepos, []string{"acme/active"}) {
		t.Fatalf("issue-changed poll: flowCalls=%d readRepos=%v, want 1 and [acme/active]", r.flowCalls, r.readRepos)
	}
	if f := findFlow(t, p.Snapshot(), "acme/active/beta"); f.Stage == nil || *f.Stage != stage.AwaitingMerge {
		t.Errorf("updated stage = %v, want %q", f.Stage, stage.AwaitingMerge)
	}

	// PR updatedAt equal to repoLastRead (t0+2m) triggers re-read.
	r.resetCounts()
	clk.now = clk.now.Add(time.Minute)
	r.probes["acme/active"] = probeFixture{prUpdates: []string{t0.Add(2 * time.Minute).Format(time.RFC3339)}}
	p.poll(context.Background())
	if r.flowCalls != 1 {
		t.Fatalf("PR-changed poll flowCalls = %d, want 1", r.flowCalls)
	}

	// Just before 10m since t0+3m: probe only, zero flow reads.
	r.resetCounts()
	clk.now = t0.Add(13*time.Minute - time.Second)
	r.probes["acme/active"] = probeFixture{}
	p.poll(context.Background())
	if r.probeCalls != 1 || r.flowCalls != 0 {
		t.Fatalf("just before safety net: probe=%d flow=%d, want 1 and 0", r.probeCalls, r.flowCalls)
	}

	// At 10m since t0+3m: safety-net direct full read without probing.
	r.resetCounts()
	clk.now = t0.Add(13 * time.Minute)
	p.poll(context.Background())
	if r.probeCalls != 0 || r.flowCalls != 1 || !reflect.DeepEqual(r.readRepos, []string{"acme/active"}) {
		t.Fatalf("at safety net: probe=%d flow=%d readRepos=%v, want 0, 1, [acme/active]", r.probeCalls, r.flowCalls, r.readRepos)
	}
}

func TestPollerCommitsRepoLastReadStartTimestampOnlyOnSuccess(t *testing.T) {
	start := time.Date(2026, 1, 1, 14, 0, 0, 750_000_000, time.FixedZone("UTC+2", 2*3600))
	wantStartUTC := start.UTC().Truncate(time.Second)

	clk := &fakeClock{now: start}
	r := newProbePollerRunner(clk)
	r.readCost = 25 * time.Second
	r.maps = []searchFixtureItem{makeSearchItem("acme/active", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z")}
	r.specs = []searchFixtureItem{makeSearchItem("acme/active", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z")}
	r.flows["acme/active"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())

	gotLastRead, ok := p.cache.repoLastReadAt("acme/active")
	if !ok || !gotLastRead.Equal(wantStartUTC) {
		t.Fatalf("repoLastRead after poll = (%v, %v), want (%v, true)", gotLastRead, ok, wantStartUTC)
	}
	// cache.age uses completion time (start + 25s), so scopedMaxAge is measured from completion.
	if age, ok := p.cache.age(discovery.Key{Repository: "acme/active", Slug: "beta"}, clk.now); !ok || age != 0 {
		t.Errorf("cache age at completion = (%v, %v), want (0, true)", age, ok)
	}
	r.resetCounts()
	clk.now = start.Add(62 * time.Second)
	p.RefreshRepo(context.Background(), "acme/active")
	p.wg.Wait()
	if r.flowCalls != 0 {
		t.Fatalf("flowCalls at start+62s (age=37s) = %d, want 0", r.flowCalls)
	}

	// Failed RefreshRepo preserves prior repoLastRead.
	r.resetCounts()
	clk.now = start.Add(25*time.Second + 61*time.Second)
	r.flows["acme/active"] = flowFixture{err: errors.New("boom")}
	p.RefreshRepo(context.Background(), "acme/active")
	p.wg.Wait()
	if r.flowCalls != 1 {
		t.Fatalf("failed RefreshRepo flowCalls = %d, want 1", r.flowCalls)
	}
	if got, ok := p.cache.repoLastReadAt("acme/active"); !ok || !got.Equal(wantStartUTC) {
		t.Errorf("repoLastRead after failed RefreshRepo = (%v, %v), want preserved %v", got, ok, wantStartUTC)
	}

	// Successful RefreshRepo commits new read-start timestamp truncated to UTC seconds.
	r.resetCounts()
	clk.now = clk.now.Add(61 * time.Second)
	wantRepoStart := clk.now.UTC().Truncate(time.Second)
	r.flows["acme/active"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}
	p.RefreshRepo(context.Background(), "acme/active")
	p.wg.Wait()
	if r.flowCalls != 1 {
		t.Fatalf("RefreshRepo flowCalls = %d, want 1", r.flowCalls)
	}
	if got, ok := p.cache.repoLastReadAt("acme/active"); !ok || !got.Equal(wantRepoStart) {
		t.Errorf("repoLastRead after RefreshRepo = (%v, %v), want %v", got, ok, wantRepoStart)
	}

	// Successful RefreshFlow commits new read-start timestamp; failed RefreshFlow keeps it.
	r.resetCounts()
	clk.now = clk.now.Add(61 * time.Second)
	wantFlowStart := clk.now.UTC().Truncate(time.Second)
	p.RefreshFlow(context.Background(), "acme/active", "beta")
	p.wg.Wait()
	if r.flowCalls != 1 {
		t.Fatalf("RefreshFlow flowCalls = %d, want 1", r.flowCalls)
	}
	if got, ok := p.cache.repoLastReadAt("acme/active"); !ok || !got.Equal(wantFlowStart) {
		t.Errorf("repoLastRead after RefreshFlow = (%v, %v), want %v", got, ok, wantFlowStart)
	}

	r.resetCounts()
	clk.now = clk.now.Add(61 * time.Second)
	r.flows["acme/active"] = flowFixture{err: errors.New("still broken")}
	p.RefreshFlow(context.Background(), "acme/active", "beta")
	p.wg.Wait()
	if r.flowCalls != 1 {
		t.Fatalf("failed RefreshFlow flowCalls = %d, want 1", r.flowCalls)
	}
	if got, ok := p.cache.repoLastReadAt("acme/active"); !ok || !got.Equal(wantFlowStart) {
		t.Errorf("repoLastRead after failed RefreshFlow = (%v, %v), want preserved %v", got, ok, wantFlowStart)
	}

	// Canceled Run context must not commit repoLastRead even if runner returned nil error.
	inWait := make(chan struct{})
	runDone := make(chan struct{})
	p2 := New(Config{
		Runner:   r,
		Login:    "octocat",
		Interval: 60 * time.Second,
		Now:      clk.Now,
		Wait: func(ctx context.Context, _ time.Duration) bool {
			close(inWait)
			<-ctx.Done()
			return false
		},
	})
	r.mu.Lock()
	r.flows["acme/active"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}
	r.mu.Unlock()
	runCtx, cancel := context.WithCancel(context.Background())
	go func() {
		defer close(runDone)
		p2.Run(runCtx)
	}()
	<-inWait
	afterPollStart, ok := p2.cache.repoLastReadAt("acme/active")
	if !ok {
		t.Fatal("expected repoLastRead after initial Run poll")
	}
	r.resetCounts()
	r.mu.Lock()
	r.holdIssues = make(chan struct{})
	r.issuesStarted = make(chan struct{}, 1)
	r.mu.Unlock()
	clk.now = clk.now.Add(25*time.Second + 61*time.Second)
	p2.RefreshFlow(context.Background(), "acme/active", "beta")
	<-r.issuesStarted
	cancel()
	close(r.holdIssues)
	<-runDone
	if r.flowCalls != 1 {
		t.Fatalf("canceled RefreshFlow flowCalls = %d, want 1", r.flowCalls)
	}
	if got, ok := p2.cache.repoLastReadAt("acme/active"); !ok || !got.Equal(afterPollStart) {
		t.Errorf("repoLastRead with canceled Run ctx = (%v, %v), want preserved %v", got, ok, afterPollStart)
	}
}

func TestPollerProbeRateLimitClosesGateAndKeepsPreviousFlows(t *testing.T) {
	t.Run("primary RATE_LIMITED uses rate_limit reset", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		r := newProbePollerRunner(clk)
		r.maps = []searchFixtureItem{makeSearchItem("acme/active", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z")}
		r.specs = []searchFixtureItem{makeSearchItem("acme/active", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z")}
		r.flows["acme/active"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}
		r.rateLimitJSON = fmt.Sprintf(`{"resources":{"graphql":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())

		p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
		p.poll(context.Background())
		before := p.Snapshot()

		r.resetCounts()
		clk.now = t0.Add(time.Minute)
		r.probeResult = &ghrunner.Result{
			ExitCode: 1,
			Stdout:   []byte(`{"errors":[{"type":"RATE_LIMITED","path":["q0"],"message":"API rate limit exceeded"}]}`),
		}
		if !p.poll(context.Background()) {
			t.Fatal("poll() = false, want true on probe rate limit")
		}
		if r.flowCalls != 0 {
			t.Errorf("flowCalls = %d, want 0 (must abort before flow.ReadBatch)", r.flowCalls)
		}
		got := p.Snapshot()
		if got.BannerKind != snapshot.BannerRateLimit || !strings.Contains(got.Banner, "RATE_LIMITED") {
			t.Errorf("banner = %q kind %q, want rate-limit banner with RATE_LIMITED", got.Banner, got.BannerKind)
		}
		if !reflect.DeepEqual(got.Flows, before.Flows) {
			t.Errorf("flows changed after probe rate limit")
		}
		if got.PollCompletedAt == nil || !got.PollCompletedAt.Equal(clk.now) {
			t.Errorf("pollCompletedAt = %v, want %v", got.PollCompletedAt, clk.now)
		}
		wantRetry := t0.Add(10*time.Minute + time.Second)
		if !p.gateClosed() || got.NextPollAt == nil || !got.NextPollAt.Equal(wantRetry) {
			t.Errorf("gateClosed=%v nextPollAt=%v, want true and %v", p.gateClosed(), got.NextPollAt, wantRetry)
		}
		p.mu.Lock()
		streak := p.rateLimitStreak
		p.mu.Unlock()
		if streak != 1 {
			t.Errorf("rateLimitStreak = %d, want 1", streak)
		}
	})

	t.Run("secondary rate limit doubles backoff", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		r := newProbePollerRunner(clk)
		r.maps = []searchFixtureItem{makeSearchItem("acme/active", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z")}
		r.specs = []searchFixtureItem{makeSearchItem("acme/active", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z")}
		r.flows["acme/active"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}
		r.rateLimitJSON = `{"resources":{"graphql":{"remaining":4000,"reset":0}}}`

		p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
		p.poll(context.Background())

		// Pre-seed streak=1 to verify probe rate limit does not reset streak.
		p.mu.Lock()
		p.rateLimitStreak = 1
		p.mu.Unlock()

		r.resetCounts()
		clk.now = t0.Add(time.Minute)
		r.probeResult = &ghrunner.Result{
			ExitCode: 1,
			Stderr:   []byte("You have exceeded a secondary rate limit"),
		}
		if !p.poll(context.Background()) {
			t.Fatal("poll() = false, want true on secondary probe rate limit")
		}
		if r.flowCalls != 0 {
			t.Errorf("flowCalls = %d, want 0", r.flowCalls)
		}
		wantRetry := clk.now.Add(4 * time.Minute)
		if got := p.Snapshot(); got.NextPollAt == nil || !got.NextPollAt.Equal(wantRetry) {
			t.Errorf("nextPollAt = %v, want %v (doubled for streak=2)", got.NextPollAt, wantRetry)
		}
	})
}

func TestPollerProbeErrorRouting(t *testing.T) {
	setup := func(t *testing.T) (*Poller, *probePollerRunner, *fakeClock) {
		t.Helper()
		clk := &fakeClock{now: t0}
		r := newProbePollerRunner(clk)
		r.maps = []searchFixtureItem{
			makeSearchItem("acme/one", 1, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z"),
			makeSearchItem("acme/two", 2, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z"),
		}
		r.specs = []searchFixtureItem{
			makeSearchItem("acme/one", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z"),
			makeSearchItem("acme/two", 12, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z"),
		}
		r.flows["acme/one"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}
		r.flows["acme/two"] = flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON}
		p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
		p.poll(context.Background())
		r.resetCounts()
		clk.now = t0.Add(time.Minute)
		return p, r, clk
	}

	t.Run("single repo probe error routes only failing repo", func(t *testing.T) {
		p, r, _ := setup(t)
		wrapped := funcRunner{fn: func(ctx context.Context, args ...string) (ghrunner.Result, error) {
			if args[0] == "api" && args[1] == "graphql" && isProbeQuery(graphqlVars(args)["query"]) {
				aliases := parseProbeAliases(args)
				return respondProbeBatch(aliases, func(a probeAliasRef) probeFixture {
					if a.repo == "acme/one" {
						return probeFixture{gqlErr: &ghrunner.GraphQLError{Type: "NOT_FOUND", Message: "missing"}}
					}
					return probeFixture{}
				}, 1)
			}
			return r.Run(ctx, args...)
		}}
		p.cfg.Runner = wrapped
		p.poll(context.Background())
		if !reflect.DeepEqual(r.readRepos, []string{"acme/one"}) {
			t.Errorf("readRepos = %v, want [acme/one]", r.readRepos)
		}
	})

	t.Run("whole probe error routes all probed repos", func(t *testing.T) {
		p, r, _ := setup(t)
		r.probeResult = &ghrunner.Result{Stdout: []byte("{invalid json")}
		p.poll(context.Background())
		if !reflect.DeepEqual(r.readRepos, []string{"acme/one", "acme/two"}) {
			t.Errorf("readRepos = %v, want [acme/one acme/two]", r.readRepos)
		}
	})
}
