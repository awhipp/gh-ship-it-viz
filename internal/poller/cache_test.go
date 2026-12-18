package poller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

var (
	cacheIssuesSettledJSON          = mustReadFixture("testdata", "issues_settled.json")
	cacheIssuesSettledNoBranchJSON  = mustReadFixture("testdata", "issues_settled_no_branch.json")
	cacheIssuesSettledReopenedJSON  = mustReadFixture("testdata", "issues_settled_reopened.json")
	cacheIssuesUnsettledJSON        = mustReadFixture("testdata", "issues_unsettled.json")
	cacheIssuesUnsettledUpdatedJSON = mustReadFixture("testdata", "issues_unsettled_updated.json")
	cachePRsMergedJSON              = mustReadFixture("testdata", "prs_merged.json")
	cachePRsOpenJSON                = mustReadFixture("testdata", "prs_open.json")
	cachePRsClosedUnmergedJSON      = mustReadFixture("testdata", "prs_closed_unmerged.json")
)

type searchFixtureItem struct {
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	State     string `json:"state"`
	UpdatedAt string `json:"updatedAt"`
}

func makeSearchItem(repo string, number int, title, state, updatedAt string) searchFixtureItem {
	var item searchFixtureItem
	item.Repository.NameWithOwner = repo
	item.Number = number
	item.Title = title
	item.URL = fmt.Sprintf("https://github.com/%s/issues/%d", repo, number)
	item.State = state
	item.UpdatedAt = updatedAt
	return item
}

func mustMarshalGraphQLSearch(maps, specs []searchFixtureItem) []byte {
	nodes := make([]map[string]any, 0, len(maps)+len(specs))
	appendItems := func(items []searchFixtureItem, label string) {
		for _, item := range items {
			nodes = append(nodes, map[string]any{
				"repository": map[string]string{"nameWithOwner": item.Repository.NameWithOwner},
				"number":     item.Number,
				"title":      item.Title,
				"url":        item.URL,
				"state":      item.State,
				"updatedAt":  item.UpdatedAt,
				"labels":     map[string]any{"nodes": []map[string]string{{"name": label}}},
			})
		}
	}
	appendItems(maps, "ship-it:map")
	appendItems(specs, "ship-it:spec")
	b, err := json.Marshal(map[string]any{
		"data": map[string]any{
			"c0": map[string]any{
				"issueCount": len(nodes),
				"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
				"nodes":      nodes,
			},
		},
	})
	if err != nil {
		panic(err)
	}
	return b
}

type flowFixture struct {
	issues []byte
	prs    []byte
	err    error
}

// cacheFakeRunner serves programmable discovery search results and recorded flow fixtures over GraphQL,
// while tracking repository issue, spec-body, and PR read counts safely across goroutines.
type cacheFakeRunner struct {
	mu          sync.Mutex
	mapSearch   []searchFixtureItem
	specSearch  []searchFixtureItem
	flows       map[string]flowFixture
	probes      map[string]probeFixture
	repoReads   map[string]int
	specReads   map[string]int
	prReads     map[string]int
	probeCalls  int
	phase1Calls int
}

func newCacheFakeRunner() *cacheFakeRunner {
	return &cacheFakeRunner{
		flows:     map[string]flowFixture{},
		probes:    map[string]probeFixture{},
		repoReads: map[string]int{},
		specReads: map[string]int{},
		prReads:   map[string]int{},
	}
}

func (r *cacheFakeRunner) setProbe(repo string, f probeFixture) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.probes[repo] = f
}

func (r *cacheFakeRunner) probeCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.probeCalls
}

func (r *cacheFakeRunner) setSearch(maps, specs []searchFixtureItem) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mapSearch = append([]searchFixtureItem(nil), maps...)
	r.specSearch = append([]searchFixtureItem(nil), specs...)
}

func (r *cacheFakeRunner) setFlow(key string, f flowFixture) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flows[key] = f
}

func (r *cacheFakeRunner) fixtureForRepoLocked(repo string) (flowFixture, bool) {
	prefix := repo + "/"
	for k, f := range r.flows {
		if strings.HasPrefix(k, prefix) {
			return f, true
		}
	}
	return flowFixture{}, false
}

func (r *cacheFakeRunner) readCount(key string) int {
	repo := key
	if idx := strings.LastIndexByte(key, '/'); idx >= 0 {
		repo = key[:idx]
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.repoReads[repo]
}

func (r *cacheFakeRunner) prReadCount(key string) int {
	repo := key
	if idx := strings.LastIndexByte(key, '/'); idx >= 0 {
		repo = key[:idx]
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.prReads[repo]
}

func (r *cacheFakeRunner) phase1Count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.phase1Calls
}

func (r *cacheFakeRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	if args[0] != "api" {
		return ghrunner.Result{}, errors.New("unexpected gh command")
	}
	if args[1] != "graphql" {
		return ghrunner.Result{Stdout: []byte("")}, nil
	}
	switch graphqlPhase(graphqlVars(args)["query"]) {
	case "discovery":
		r.mu.Lock()
		maps := append([]searchFixtureItem(nil), r.mapSearch...)
		specs := append([]searchFixtureItem(nil), r.specSearch...)
		r.mu.Unlock()
		return ghrunner.Result{Stdout: mustMarshalGraphQLSearch(maps, specs)}, nil
	case "probe":
		r.mu.Lock()
		r.probeCalls++
		probes := make(map[string]probeFixture, len(r.probes))
		for k, v := range r.probes {
			probes[k] = v
		}
		r.mu.Unlock()
		return respondProbeBatch(parseProbeAliases(args), func(a probeAliasRef) probeFixture {
			return probes[a.repo]
		}, 0)
	case "issues":
		r.mu.Lock()
		r.phase1Calls++
		r.mu.Unlock()
		return respondIssuesBatch(parseIssueAliases(args), func(repo string) ([]byte, *ghrunner.GraphQLError, error) {
			r.mu.Lock()
			r.repoReads[repo]++
			f, ok := r.fixtureForRepoLocked(repo)
			r.mu.Unlock()
			if !ok {
				return nil, nil, fmt.Errorf("no issue fixture for %s", repo)
			}
			if f.err != nil {
				return nil, &ghrunner.GraphQLError{Type: "INTERNAL", Message: f.err.Error()}, nil
			}
			return f.issues, nil, nil
		})
	case "specs":
		return respondSpecsBatch(parseSpecAliases(args), func(repo string) ([]byte, error) {
			r.mu.Lock()
			r.specReads[repo]++
			f, ok := r.fixtureForRepoLocked(repo)
			r.mu.Unlock()
			if !ok {
				return nil, fmt.Errorf("no issue fixture for %s", repo)
			}
			return f.issues, nil
		})
	case "prs":
		return respondPRsBatch(parsePRAliases(args), func(repo, _ string) ([]byte, error) {
			r.mu.Lock()
			r.prReads[repo]++
			f, ok := r.fixtureForRepoLocked(repo)
			r.mu.Unlock()
			if !ok {
				return nil, fmt.Errorf("no pr fixture for %s", repo)
			}
			if len(f.prs) == 0 {
				return []byte("[]"), nil
			}
			return f.prs, nil
		})
	}
	return ghrunner.Result{}, errors.New("unexpected graphql query")
}

func findFlow(t *testing.T, snap snapshot.Snapshot, key string) snapshot.Flow {
	t.Helper()
	for _, f := range snap.Flows {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("flow %q not found in snapshot (%d flows)", key, len(snap.Flows))
	return snapshot.Flow{}
}

func TestCacheSkipsSettledFlowWhenDiscoveryUnchanged(t *testing.T) {
	tests := []struct {
		name            string
		repo            string
		slug            string
		mapItem         searchFixtureItem
		specItem        searchFixtureItem
		fixture         flowFixture
		wantPRState     string
		wantStateReason string
		wantBadges      []snapshot.Badge
	}{
		{
			name:            "merged PR",
			repo:            "acme/app",
			slug:            "alpha",
			mapItem:         makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z"),
			specItem:        makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z"),
			fixture:         flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON},
			wantPRState:     "MERGED",
			wantStateReason: "COMPLETED",
			wantBadges:      []snapshot.Badge{},
		},
		{
			name:            "no pull request",
			repo:            "acme/app",
			slug:            "alpha",
			mapItem:         makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z"),
			specItem:        makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z"),
			fixture:         flowFixture{issues: cacheIssuesSettledNoBranchJSON},
			wantPRState:     "",
			wantStateReason: "NOT_PLANNED",
			wantBadges:      []snapshot.Badge{},
		},
		{
			name:        "closed unmerged PR",
			repo:        "acme/svc",
			slug:        "beta",
			mapItem:     makeSearchItem("acme/svc", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z"),
			specItem:    makeSearchItem("acme/svc", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z"),
			fixture:     flowFixture{issues: cacheIssuesUnsettledUpdatedJSON, prs: cachePRsClosedUnmergedJSON},
			wantPRState: "CLOSED",
			wantBadges:  []snapshot.Badge{{Text: "closed unmerged"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key := tt.repo + "/" + tt.slug
			r := newCacheFakeRunner()
			r.setSearch([]searchFixtureItem{tt.mapItem}, []searchFixtureItem{tt.specItem})
			r.setFlow(key, tt.fixture)

			p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
			p.poll(context.Background())
			first := p.Snapshot()

			if got := r.readCount(key); got != 1 {
				t.Fatalf("poll 1 reads = %d, want 1", got)
			}
			f1 := findFlow(t, first, key)
			if f1.Stage == nil || *f1.Stage != stage.MergedClosed {
				t.Fatalf("poll 1 stage = %v, want %q", f1.Stage, stage.MergedClosed)
			}
			if !reflect.DeepEqual(f1.Badges, tt.wantBadges) {
				t.Errorf("poll 1 badges = %+v, want %+v", f1.Badges, tt.wantBadges)
			}
			if f1.SpecStateReason != tt.wantStateReason {
				t.Errorf("poll 1 specStateReason = %q, want %q", f1.SpecStateReason, tt.wantStateReason)
			}
			if tt.wantPRState == "" {
				if f1.PullRequest != nil {
					t.Errorf("poll 1 pullRequest = %+v, want nil", f1.PullRequest)
				}
			} else if f1.PullRequest == nil || f1.PullRequest.State != tt.wantPRState {
				t.Errorf("poll 1 pullRequest = %+v, want state %q", f1.PullRequest, tt.wantPRState)
			}

			// Second and third polls with unchanged discovery must skip rereads while keeping the flow listed.
			p.poll(context.Background())
			p.poll(context.Background())

			if got := r.readCount(key); got != 1 {
				t.Errorf("reads after unchanged polls = %d, want 1", got)
			}
			after := p.Snapshot()
			fAfter := findFlow(t, after, key)
			if !reflect.DeepEqual(fAfter, f1) {
				t.Errorf("settled flow changed across cached polls:\ngot  %+v\nwant %+v", fAfter, f1)
			}
		})
	}
}

func TestCacheRereadsSettledFlowOnDiscoveryChange(t *testing.T) {
	baseMap := makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z")
	baseSpec := makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z")

	tests := []struct {
		name     string
		nextMap  searchFixtureItem
		nextSpec searchFixtureItem
	}{
		{
			name:     "map state changed",
			nextMap:  makeSearchItem("acme/app", 1, "[alpha] Map", "OPEN", "2026-01-01T00:00:00Z"),
			nextSpec: baseSpec,
		},
		{
			name:     "map updatedAt changed",
			nextMap:  makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-03T00:00:00Z"),
			nextSpec: baseSpec,
		},
		{
			name:     "spec state changed",
			nextMap:  baseMap,
			nextSpec: makeSearchItem("acme/app", 2, "[alpha] Spec", "OPEN", "2026-01-02T00:00:00Z"),
		},
		{
			name:     "spec updatedAt changed",
			nextMap:  baseMap,
			nextSpec: makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-04T00:00:00Z"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const key = "acme/app/alpha"
			r := newCacheFakeRunner()
			r.setSearch([]searchFixtureItem{baseMap}, []searchFixtureItem{baseSpec})
			r.setFlow(key, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON})

			p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
			p.poll(context.Background())
			p.poll(context.Background())
			if got := r.readCount(key); got != 1 {
				t.Fatalf("reads before change = %d, want 1", got)
			}

			r.setSearch([]searchFixtureItem{tt.nextMap}, []searchFixtureItem{tt.nextSpec})
			r.setFlow(key, flowFixture{issues: cacheIssuesSettledReopenedJSON, prs: cachePRsOpenJSON})
			p.poll(context.Background())

			if got := r.readCount(key); got != 2 {
				t.Fatalf("reads after %s = %d, want 2", tt.name, got)
			}
			f := findFlow(t, p.Snapshot(), key)
			if f.Stage == nil || *f.Stage != stage.Implement {
				t.Errorf("stage after reread = %v, want %q", f.Stage, stage.Implement)
			}
			if f.TicketCounts == nil || f.TicketCounts.Open != 1 || f.TicketCounts.Closed != 1 {
				t.Errorf("ticketCounts after reread = %+v, want 1 open and 1 closed", f.TicketCounts)
			}
		})
	}
}

func TestCacheRereadsSettledFlowOnNewlyDiscoveredIssue(t *testing.T) {
	const key = "acme/app/alpha"
	baseMap := makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z")
	baseSpec := makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z")
	newSpec := makeSearchItem("acme/app", 9, "[alpha] Spec follow-up", "CLOSED", "2026-01-05T00:00:00Z")

	r := newCacheFakeRunner()
	r.setSearch([]searchFixtureItem{baseMap}, []searchFixtureItem{baseSpec})
	r.setFlow(key, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON})

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())
	p.poll(context.Background())
	if got := r.readCount(key); got != 1 {
		t.Fatalf("reads before new issue = %d, want 1", got)
	}

	// Discovery returns a new issue for the same flow key while keeping the map and spec issues identical.
	r.setSearch([]searchFixtureItem{baseMap}, []searchFixtureItem{baseSpec, newSpec})
	p.poll(context.Background())
	if got := r.readCount(key); got != 2 {
		t.Fatalf("reads after newly discovered issue = %d, want 2", got)
	}

	// Next poll keeps all three discovered issues unchanged, so the settled flow is not reread again.
	p.poll(context.Background())
	if got := r.readCount(key); got != 2 {
		t.Errorf("reads after re-settling = %d, want 2", got)
	}
}

func TestCacheProbesUnsettledFlowAndAppliesSafetyNet(t *testing.T) {
	const key = "acme/svc/beta"
	mapItem := makeSearchItem("acme/svc", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z")
	specItem := makeSearchItem("acme/svc", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z")

	clk := &fakeClock{now: t0}
	r := newCacheFakeRunner()
	r.setSearch([]searchFixtureItem{mapItem}, []searchFixtureItem{specItem})
	r.setFlow(key, flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON})

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())

	f1 := findFlow(t, p.Snapshot(), key)
	if f1.Stage == nil || *f1.Stage != stage.Implement {
		t.Fatalf("poll 1 stage = %v, want %q", f1.Stage, stage.Implement)
	}
	if got := r.probeCount(); got != 0 {
		t.Fatalf("poll 1 probes = %d, want 0", got)
	}

	// Poll 2 stays unchanged within the safety-net interval: probe only, zero flow reads.
	clk.now = clk.now.Add(time.Minute)
	p.poll(context.Background())
	if got := r.probeCount(); got != 1 {
		t.Fatalf("poll 2 probes = %d, want 1", got)
	}
	if got := r.readCount(key); got != 1 {
		t.Fatalf("poll 2 reads = %d, want 1", got)
	}

	// Poll 3 reports an issue change via probe and picks up ticket edits.
	clk.now = clk.now.Add(time.Minute)
	r.setProbe("acme/svc", probeFixture{issueCount: 1})
	r.setFlow(key, flowFixture{issues: cacheIssuesUnsettledUpdatedJSON, prs: cachePRsOpenJSON})
	p.poll(context.Background())

	if got := r.readCount(key); got != 2 {
		t.Fatalf("poll 3 reads = %d, want 2", got)
	}
	f3 := findFlow(t, p.Snapshot(), key)
	if f3.Stage == nil || *f3.Stage != stage.AwaitingMerge {
		t.Errorf("poll 3 stage = %v, want %q", f3.Stage, stage.AwaitingMerge)
	}

	// Poll 4 stays unchanged before 10m since poll 3's read-start timestamp: probe only.
	r.setProbe("acme/svc", probeFixture{})
	clk.now = t0.Add(12*time.Minute - time.Second)
	p.poll(context.Background())
	if got := r.probeCount(); got != 3 {
		t.Fatalf("poll 4 probes = %d, want 3", got)
	}
	if got := r.readCount(key); got != 2 {
		t.Fatalf("poll 4 reads = %d, want 2", got)
	}

	// Poll 5 reaches the 10-minute safety-net interval and forces a full read without probing.
	clk.now = t0.Add(12 * time.Minute)
	p.poll(context.Background())
	if got := r.probeCount(); got != 3 {
		t.Errorf("poll 5 probes = %d, want 3 (safety net reads directly)", got)
	}
	if got := r.readCount(key); got != 3 {
		t.Errorf("poll 5 reads = %d, want 3", got)
	}
}

func TestCacheProbesMergedClosedFlowWithOpenPR(t *testing.T) {
	const key = "acme/app/alpha"
	mapItem := makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z")
	specItem := makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z")

	clk := &fakeClock{now: t0}
	r := newCacheFakeRunner()
	r.setSearch([]searchFixtureItem{mapItem}, []searchFixtureItem{specItem})
	r.setFlow(key, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsOpenJSON})

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())

	f1 := findFlow(t, p.Snapshot(), key)
	if f1.Stage == nil || *f1.Stage != stage.MergedClosed {
		t.Fatalf("poll 1 stage = %v, want %q", f1.Stage, stage.MergedClosed)
	}
	if f1.PullRequest == nil || f1.PullRequest.State != "OPEN" {
		t.Fatalf("poll 1 pullRequest = %+v, want OPEN", f1.PullRequest)
	}
	if len(f1.Badges) != 1 || f1.Badges[0].Text != "open PR" {
		t.Errorf("poll 1 badges = %+v, want open PR badge", f1.Badges)
	}

	// Unchanged probe skips the flow read while Merged/Closed with an OPEN PR remains unsettled.
	clk.now = clk.now.Add(time.Minute)
	p.poll(context.Background())
	if got := r.probeCount(); got != 1 {
		t.Fatalf("poll 2 probes = %d, want 1", got)
	}
	if got := r.readCount(key); got != 1 {
		t.Fatalf("poll 2 reads = %d, want 1 when probe reports no change", got)
	}

	// Once the PR updates at or after repoLastRead and merges, poll 3 reads the merged state.
	clk.now = clk.now.Add(time.Minute)
	r.setProbe("acme/app", probeFixture{prUpdates: []string{t0.Format(time.RFC3339)}})
	r.setFlow(key, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON})
	p.poll(context.Background())
	if got := r.readCount(key); got != 2 {
		t.Fatalf("poll 3 reads = %d, want 2", got)
	}
	f3 := findFlow(t, p.Snapshot(), key)
	if f3.PullRequest == nil || f3.PullRequest.State != "MERGED" {
		t.Fatalf("poll 3 pullRequest = %+v, want MERGED", f3.PullRequest)
	}

	// Now settled with unchanged discovery: poll 4 neither probes nor reads.
	r.setProbe("acme/app", probeFixture{})
	clk.now = clk.now.Add(time.Minute)
	p.poll(context.Background())
	if got := r.probeCount(); got != 2 {
		t.Errorf("poll 4 probes = %d, want 2 after PR merged and flow settled", got)
	}
	if got := r.readCount(key); got != 2 {
		t.Errorf("poll 4 reads = %d, want 2 after PR merged and flow settled", got)
	}
}

func TestCacheFailedRereadKeepsPreviousDataAndContinues(t *testing.T) {
	t.Run("unsettled flow preserves prior data while sibling continues", func(t *testing.T) {
		const alphaKey = "acme/app/alpha"
		const betaKey = "acme/svc/beta"
		alphaMap := makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z")
		alphaSpec := makeSearchItem("acme/app", 2, "[alpha] Spec", "OPEN", "2026-01-02T00:00:00Z")
		betaMap := makeSearchItem("acme/svc", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z")
		betaSpec := makeSearchItem("acme/svc", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z")

		r := newCacheFakeRunner()
		r.setSearch([]searchFixtureItem{alphaMap, betaMap}, []searchFixtureItem{alphaSpec, betaSpec})
		r.setFlow(alphaKey, flowFixture{issues: cacheIssuesSettledReopenedJSON, prs: cachePRsOpenJSON})
		r.setFlow(betaKey, flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON})

		p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
		p.poll(context.Background())
		beforeBeta := findFlow(t, p.Snapshot(), betaKey)

		// Poll 2 probes both repos as changed; beta fails while alpha transitions to Merged/Closed.
		r.setProbe("acme/app", probeFixture{issueCount: 1})
		r.setProbe("acme/svc", probeFixture{issueCount: 1})
		r.setFlow(alphaKey, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON})
		r.setFlow(betaKey, flowFixture{err: errors.New("502 bad gateway")})
		p.poll(context.Background())

		snap2 := p.Snapshot()
		alpha2 := findFlow(t, snap2, alphaKey)
		if alpha2.ReadError != "" {
			t.Errorf("alpha readError = %q, want empty (poll must continue)", alpha2.ReadError)
		}
		if alpha2.Stage == nil || *alpha2.Stage != stage.MergedClosed {
			t.Errorf("alpha stage = %v, want %q", alpha2.Stage, stage.MergedClosed)
		}

		beta2 := findFlow(t, snap2, betaKey)
		if !strings.Contains(beta2.ReadError, "502 bad gateway") {
			t.Errorf("beta readError = %q, want 502 error", beta2.ReadError)
		}
		wantBeta := beforeBeta
		wantBeta.ReadError = beta2.ReadError
		if !reflect.DeepEqual(beta2, wantBeta) {
			t.Errorf("beta did not preserve prior data on failed reread:\ngot  %+v\nwant %+v", beta2, wantBeta)
		}

		// Poll 3 resets probes to unchanged; beta still retries directly because of its ReadError.
		r.setProbe("acme/app", probeFixture{})
		r.setProbe("acme/svc", probeFixture{})
		r.setFlow(betaKey, flowFixture{issues: cacheIssuesUnsettledUpdatedJSON, prs: cachePRsOpenJSON})
		p.poll(context.Background())

		beta3 := findFlow(t, p.Snapshot(), betaKey)
		if beta3.ReadError != "" {
			t.Errorf("beta readError after recovery = %q, want empty", beta3.ReadError)
		}
		if beta3.Stage == nil || *beta3.Stage != stage.AwaitingMerge {
			t.Errorf("beta stage after recovery = %v, want %q", beta3.Stage, stage.AwaitingMerge)
		}
	})

	t.Run("settled flow retries on next poll after triggered reread fails", func(t *testing.T) {
		const key = "acme/app/alpha"
		mapItem := makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z")
		specV1 := makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z")
		specV2 := makeSearchItem("acme/app", 2, "[alpha] Spec", "OPEN", "2026-01-05T00:00:00Z")

		r := newCacheFakeRunner()
		r.setSearch([]searchFixtureItem{mapItem}, []searchFixtureItem{specV1})
		r.setFlow(key, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON})

		p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
		p.poll(context.Background())
		before := findFlow(t, p.Snapshot(), key)

		// Discovery changes on poll 2, triggering a reread that fails.
		r.setSearch([]searchFixtureItem{mapItem}, []searchFixtureItem{specV2})
		r.setFlow(key, flowFixture{err: errors.New("temporary error")})
		p.poll(context.Background())

		f2 := findFlow(t, p.Snapshot(), key)
		if !strings.Contains(f2.ReadError, "temporary error") {
			t.Fatalf("poll 2 readError = %q, want temporary error", f2.ReadError)
		}
		if f2.Stage == nil || *f2.Stage != *before.Stage {
			t.Errorf("poll 2 stage = %v, want preserved %q", f2.Stage, *before.Stage)
		}

		// Poll 3 keeps specV2; because poll 2 failed, the flow must retry and recover.
		r.setFlow(key, flowFixture{issues: cacheIssuesSettledReopenedJSON, prs: cachePRsOpenJSON})
		p.poll(context.Background())

		if got := r.readCount(key); got != 3 {
			t.Fatalf("poll 3 reads = %d, want 3 (retry after failed reread)", got)
		}
		f3 := findFlow(t, p.Snapshot(), key)
		if f3.ReadError != "" {
			t.Errorf("poll 3 readError = %q, want empty", f3.ReadError)
		}
		if f3.Stage == nil || *f3.Stage != stage.Implement {
			t.Errorf("poll 3 stage = %v, want %q", f3.Stage, stage.Implement)
		}
	})
}

func TestCacheFirstReadFailureListsFlowWithNullStageAndDiscoveredLinks(t *testing.T) {
	const alphaKey = "acme/app/alpha"
	const betaKey = "acme/svc/beta"
	alphaMap := makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z")
	alphaSpec := makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z")
	betaMap := makeSearchItem("acme/svc", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z")
	betaSpec := makeSearchItem("acme/svc", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z")

	r := newCacheFakeRunner()
	r.setSearch([]searchFixtureItem{alphaMap, betaMap}, []searchFixtureItem{alphaSpec, betaSpec})
	r.setFlow(alphaKey, flowFixture{err: errors.New("connection reset")})
	r.setFlow(betaKey, flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON})

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())

	snap1 := p.Snapshot()
	alpha1 := findFlow(t, snap1, alphaKey)
	if !strings.Contains(alpha1.ReadError, "connection reset") {
		t.Errorf("alpha readError = %q, want connection reset", alpha1.ReadError)
	}
	if alpha1.Stage != nil {
		t.Errorf("alpha stage = %v, want nil on first-read failure", alpha1.Stage)
	}
	if alpha1.Badges == nil || len(alpha1.Badges) != 0 {
		t.Errorf("alpha badges = %+v, want empty non-nil slice", alpha1.Badges)
	}
	if alpha1.TicketCounts != nil || alpha1.PullRequest != nil {
		t.Errorf("alpha ticketCounts=%+v pullRequest=%+v, want both nil", alpha1.TicketCounts, alpha1.PullRequest)
	}
	wantArtifacts := []snapshot.Artifact{
		{
			Number: 1,
			Title:  "[alpha] Map",
			URL:    "https://github.com/acme/app/issues/1",
			State:  "CLOSED",
			Kind:   snapshot.KindMap,
			Labels: []string{"ship-it:map"},
		},
		{
			Number: 2,
			Title:  "[alpha] Spec",
			URL:    "https://github.com/acme/app/issues/2",
			State:  "CLOSED",
			Kind:   snapshot.KindSpec,
			Labels: []string{"ship-it:spec"},
		},
	}
	if !reflect.DeepEqual(alpha1.Artifacts, wantArtifacts) {
		t.Errorf("alpha artifacts =\n%+v\nwant\n%+v", alpha1.Artifacts, wantArtifacts)
	}

	beta1 := findFlow(t, snap1, betaKey)
	if beta1.ReadError != "" || beta1.Stage == nil || *beta1.Stage != stage.Implement {
		t.Errorf("beta = (stage=%v, err=%q), want Implement with no error", beta1.Stage, beta1.ReadError)
	}

	// Poll 2 recovers alpha.
	r.setFlow(alphaKey, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON})
	p.poll(context.Background())

	alpha2 := findFlow(t, p.Snapshot(), alphaKey)
	if alpha2.ReadError != "" || alpha2.Stage == nil || *alpha2.Stage != stage.MergedClosed {
		t.Errorf("alpha after recovery = (stage=%v, err=%q), want Merged/Closed with no error", alpha2.Stage, alpha2.ReadError)
	}
}

func TestCacheDropsMissingFlowFromSnapshot(t *testing.T) {
	const alphaKey = "acme/app/alpha"
	const betaKey = "acme/svc/beta"
	alphaMap := makeSearchItem("acme/app", 1, "[alpha] Map", "CLOSED", "2026-01-01T00:00:00Z")
	alphaSpec := makeSearchItem("acme/app", 2, "[alpha] Spec", "CLOSED", "2026-01-02T00:00:00Z")
	betaMap := makeSearchItem("acme/svc", 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z")
	betaSpec := makeSearchItem("acme/svc", 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z")

	r := newCacheFakeRunner()
	r.setSearch([]searchFixtureItem{alphaMap, betaMap}, []searchFixtureItem{alphaSpec, betaSpec})
	r.setFlow(alphaKey, flowFixture{issues: cacheIssuesSettledJSON, prs: cachePRsMergedJSON})
	r.setFlow(betaKey, flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON})

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())
	p.poll(context.Background())

	if len(p.Snapshot().Flows) != 2 {
		t.Fatalf("flows len before drop = %d, want 2", len(p.Snapshot().Flows))
	}
	if got := r.readCount(alphaKey); got != 1 {
		t.Fatalf("alpha reads before drop = %d, want 1", got)
	}

	// Omit alpha from discovery.
	r.setSearch([]searchFixtureItem{betaMap}, []searchFixtureItem{betaSpec})
	p.poll(context.Background())

	snapAfterDrop := p.Snapshot()
	if len(snapAfterDrop.Flows) != 1 || snapAfterDrop.Flows[0].Key != betaKey {
		t.Fatalf("flows after drop = %+v, want only %s", snapAfterDrop.Flows, betaKey)
	}
	if want := []string{"acme/svc"}; !reflect.DeepEqual(snapAfterDrop.Repositories, want) {
		t.Errorf("repositories after drop = %v, want %v", snapAfterDrop.Repositories, want)
	}

	// Re-add alpha with the original stamps; it was dropped from cache so it must be reread.
	r.setSearch([]searchFixtureItem{alphaMap, betaMap}, []searchFixtureItem{alphaSpec, betaSpec})
	p.poll(context.Background())

	if got := r.readCount(alphaKey); got != 2 {
		t.Errorf("reads for re-added alpha = %d, want 2", got)
	}
	if len(p.Snapshot().Flows) != 2 {
		t.Errorf("flows len after re-add = %d, want 2", len(p.Snapshot().Flows))
	}
}

func TestPollerBatchesSixteenReposInOnePhase1Call(t *testing.T) {
	const totalRepos = 16

	r := newCacheFakeRunner()
	maps := make([]searchFixtureItem, 0, totalRepos)
	specs := make([]searchFixtureItem, 0, totalRepos)
	for i := 1; i <= totalRepos; i++ {
		repo := fmt.Sprintf("acme/repo-%02d", i)
		key := repo + "/beta"
		maps = append(maps, makeSearchItem(repo, 10, "[beta] Map", "CLOSED", "2026-01-01T00:00:00Z"))
		specs = append(specs, makeSearchItem(repo, 11, "[beta] Spec", "OPEN", "2026-01-02T00:00:00Z"))
		r.setFlow(key, flowFixture{issues: cacheIssuesUnsettledJSON, prs: cachePRsOpenJSON})
	}
	r.setSearch(maps, specs)

	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())

	if got := r.phase1Count(); got != 1 {
		t.Errorf("Phase 1 GraphQL calls = %d, want 1 for %d repositories", got, totalRepos)
	}

	snap := p.Snapshot()
	if len(snap.Flows) != totalRepos {
		t.Fatalf("flows len = %d, want %d", len(snap.Flows), totalRepos)
	}
	for i, f := range snap.Flows {
		wantRepo := fmt.Sprintf("acme/repo-%02d", i+1)
		wantKey := wantRepo + "/beta"
		if f.Key != wantKey {
			t.Errorf("flow %d key = %q, want %q", i, f.Key, wantKey)
		}
		if f.Stage == nil || *f.Stage != stage.Implement {
			t.Errorf("flow %d stage = %v, want %q", i, f.Stage, stage.Implement)
		}
		if got := r.readCount(wantKey); got != 1 {
			t.Errorf("flow %s issue reads = %d, want 1", wantKey, got)
		}
		if got := r.prReadCount(wantKey); got != 1 {
			t.Errorf("flow %s pr reads = %d, want 1", wantKey, got)
		}
	}
}
