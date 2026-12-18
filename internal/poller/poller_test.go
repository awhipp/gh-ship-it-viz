package poller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

func mustReadFixture(parts ...string) []byte {
	body, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		panic(err)
	}
	return body
}

var (
	searchGraphQLJSON        = mustReadFixture("..", "discovery", "testdata", "graphql_poll.json")
	searchMapSpecGraphQLJSON = mustReadFixture("..", "discovery", "testdata", "graphql_map_spec.json")
	issuesFullJSON           = mustReadFixture("..", "flow", "testdata", "issues_full.json")
	issuesClosedJSON         = mustReadFixture("..", "flow", "testdata", "issues_closed_merged.json")
	issuesTruncJSON          = mustReadFixture("..", "flow", "testdata", "issues_truncated.json")
	prsOpenSyncedJSON        = mustReadFixture("..", "flow", "testdata", "prs_open_synced.json")
	prsStatesJSON            = mustReadFixture("..", "flow", "testdata", "prs_states.json")
)

// fakeClock is a fake Now and Wait. Each Wait advances it and stops Run after stopAfter waits.
type fakeClock struct {
	now       time.Time
	waits     []time.Duration
	stopAfter int
	cancel    context.CancelFunc
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Wait(ctx context.Context, d time.Duration) bool {
	c.waits = append(c.waits, d)
	c.now = c.now.Add(d)
	if len(c.waits) == c.stopAfter {
		c.cancel()
	}
	return ctx.Err() == nil
}

// fakeRunner serves recorded fixtures for owners, GraphQL discovery, flow issue list, and pr list.
// The GraphQL discovery call advances the clock by cost, which models a slow poll.
type fakeRunner struct {
	clock              *fakeClock
	cost               time.Duration
	searchErr          error
	searchResult       *ghrunner.Result
	useMapSpec         bool
	flowErrRepo        string
	flowErrSlug        string
	flowErr            error
	truncateRepo       string
	rateLimitJSON      string
	rateLimitFails     bool
	orgCalls           atomic.Int32
	inFlight           atomic.Int32
	maxDiscoveryFlight atomic.Int32
}

func argValue(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func (f *fakeRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	if args[0] == "api" {
		for {
			m := f.maxDiscoveryFlight.Load()
			if n <= m || f.maxDiscoveryFlight.CompareAndSwap(m, n) {
				break
			}
		}
	}

	switch args[0] {
	case "api":
		if args[1] == "rate_limit" {
			if f.rateLimitFails {
				return ghrunner.Result{Stderr: []byte("HTTP 500"), ExitCode: 1}, nil
			}
			return ghrunner.Result{Stdout: []byte(f.rateLimitJSON)}, nil
		}
		if args[1] == "graphql" {
			if f.clock != nil {
				f.clock.now = f.clock.now.Add(f.cost)
			}
			if f.searchErr != nil {
				return ghrunner.Result{}, f.searchErr
			}
			if f.searchResult != nil {
				return *f.searchResult, nil
			}
			if f.useMapSpec {
				return ghrunner.Result{Stdout: searchMapSpecGraphQLJSON}, nil
			}
			return ghrunner.Result{Stdout: searchGraphQLJSON}, nil
		}
		f.orgCalls.Add(1)
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	case "issue":
		repo := argValue(args, "--repo")
		search := argValue(args, "--search")
		if f.flowErr != nil && repo == f.flowErrRepo && (f.flowErrSlug == "" || strings.HasPrefix(search, "["+f.flowErrSlug+"]")) {
			return ghrunner.Result{}, f.flowErr
		}
		if f.truncateRepo != "" && repo == f.truncateRepo {
			return ghrunner.Result{Stdout: issuesTruncJSON}, nil
		}
		if repo == "acme/api" {
			return ghrunner.Result{Stdout: issuesFullJSON}, nil
		}
		return ghrunner.Result{Stdout: issuesClosedJSON}, nil
	case "pr":
		if argValue(args, "--repo") == "acme/api" {
			return ghrunner.Result{Stdout: prsOpenSyncedJSON}, nil
		}
		return ghrunner.Result{Stdout: prsStatesJSON}, nil
	}
	return ghrunner.Result{}, errors.New("unexpected gh command")
}

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestPollPublishesSnapshot(t *testing.T) {
	clk := &fakeClock{now: t0}
	p := New(Config{Runner: &fakeRunner{}, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

	p.poll(context.Background())

	got := p.Snapshot()
	if got.State != snapshot.StateReady {
		t.Errorf("state = %q, want %q", got.State, snapshot.StateReady)
	}
	if want := []string{"octocat", "acme"}; !reflect.DeepEqual(got.Owners, want) {
		t.Errorf("owners = %q, want %q", got.Owners, want)
	}
	if want := []string{"acme/api", "octocat/tools"}; !reflect.DeepEqual(got.Repositories, want) {
		t.Errorf("repositories = %q, want %q", got.Repositories, want)
	}
	if len(got.Flows) != 2 {
		t.Fatalf("flows len = %d, want 2", len(got.Flows))
	}

	fa := got.Flows[0]
	if fa.Key != "acme/api/flow-a" || fa.Repository != "acme/api" || fa.Slug != "flow-a" {
		t.Errorf("flow 0 identity = (%q, %q, %q)", fa.Key, fa.Repository, fa.Slug)
	}
	if fa.Stage == nil || *fa.Stage != stage.Plan {
		t.Errorf("flow 0 stage = %v, want %q", fa.Stage, stage.Plan)
	}
	if fa.Badges == nil || len(fa.Badges) != 0 {
		t.Errorf("flow 0 badges = %+v, want empty non-nil slice", fa.Badges)
	}
	if fa.Branch != "feat/flow-a" {
		t.Errorf("flow 0 branch = %q, want %q", fa.Branch, "feat/flow-a")
	}
	wantCountsA := snapshot.TicketCounts{Closed: 1, Open: 3, OpenValidated: 2}
	if fa.TicketCounts == nil || *fa.TicketCounts != wantCountsA {
		t.Errorf("flow 0 ticketCounts = %+v, want %+v", fa.TicketCounts, wantCountsA)
	}
	if fa.PullRequest == nil || fa.PullRequest.Number != 16 || fa.PullRequest.State != "OPEN" || fa.PullRequest.Stale {
		t.Errorf("flow 0 pullRequest = %+v, want PR 16 OPEN fresh", fa.PullRequest)
	}
	if fa.ReadError != "" {
		t.Errorf("flow 0 readError = %q, want empty", fa.ReadError)
	}
	kindCounts := map[string]int{}
	for _, a := range fa.Artifacts {
		kindCounts[a.Kind]++
	}
	wantKinds := map[string]int{
		snapshot.KindMap:      1,
		snapshot.KindDecision: 4,
		snapshot.KindSpec:     1,
		snapshot.KindTicket:   4,
		snapshot.KindBug:      2,
	}
	if !reflect.DeepEqual(kindCounts, wantKinds) {
		t.Errorf("flow 0 artifact kind counts = %v, want %v", kindCounts, wantKinds)
	}

	frontierTickets := []int{}
	for _, a := range fa.Artifacts {
		if a.Frontier {
			if a.Kind != snapshot.KindTicket {
				t.Errorf("non-ticket artifact %+v carries Frontier = true", a)
			}
			frontierTickets = append(frontierTickets, a.Number)
		}
		if a.Kind == snapshot.KindTicket && a.Number == 8 {
			wantBlockers := []snapshot.Blocker{
				{Number: 7, Title: "[flow-a] Ticket: setup", URL: "https://github.com/acme/api/issues/7", State: "CLOSED"},
			}
			if !reflect.DeepEqual(a.Blockers, wantBlockers) {
				t.Errorf("blocked ticket blockers = %+v, want %+v", a.Blockers, wantBlockers)
			}
		}
	}
	if want := []int{8}; !reflect.DeepEqual(frontierTickets, want) {
		t.Errorf("flow 0 frontier tickets = %v, want %v", frontierTickets, want)
	}

	fb := got.Flows[1]
	for _, a := range fb.Artifacts {
		if a.Frontier {
			t.Errorf("closed flow 1 artifact %+v carries Frontier = true", a)
		}
	}
	if fb.Key != "octocat/tools/flow-b" || fb.SpecStateReason != "COMPLETED" {
		t.Errorf("flow 1 = (%q, specStateReason=%q), want octocat/tools/flow-b COMPLETED", fb.Key, fb.SpecStateReason)
	}
	if fb.Stage == nil || *fb.Stage != stage.MergedClosed {
		t.Errorf("flow 1 stage = %v, want %q", fb.Stage, stage.MergedClosed)
	}
	if fb.Badges == nil || len(fb.Badges) != 0 {
		t.Errorf("flow 1 badges = %+v, want empty non-nil slice", fb.Badges)
	}
	if fb.PullRequest == nil || fb.PullRequest.State != "MERGED" {
		t.Errorf("flow 1 pullRequest = %+v, want MERGED PR kept for provenance", fb.PullRequest)
	}

	if got.IntervalSeconds != 60 {
		t.Errorf("intervalSeconds = %d, want 60", got.IntervalSeconds)
	}
	if got.PollCompletedAt == nil || !got.PollCompletedAt.Equal(t0) {
		t.Errorf("pollCompletedAt = %v, want %v", got.PollCompletedAt, t0)
	}
	if got.Banner != "" {
		t.Errorf("banner = %q, want empty", got.Banner)
	}
}

func TestPollKeepsDriftStatus(t *testing.T) {
	clk := &fakeClock{now: t0}
	p := New(Config{Runner: &fakeRunner{}, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	want := snapshot.Drift{Status: snapshot.DriftChanged, PinnedVersion: "v2.11.0", LatestVersion: "v2.12.0"}

	p.SetDrift(want)
	p.poll(context.Background())

	if got := p.Snapshot().Drift; got != want {
		t.Errorf("drift = %+v, want %+v", got, want)
	}
}

func TestPollRecordsFlowReadErrorAndContinues(t *testing.T) {
	r := &fakeRunner{
		useMapSpec:  true,
		flowErrRepo: "octocat/tools",
		flowErrSlug: "flow-a",
		flowErr:     errors.New("timeout reading issues"),
	}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	p.poll(context.Background())

	got := p.Snapshot()
	if got.State != snapshot.StateReady {
		t.Fatalf("state = %q, want %q", got.State, snapshot.StateReady)
	}
	if len(got.Flows) != 3 {
		t.Fatalf("flows len = %d, want 3", len(got.Flows))
	}

	fa := got.Flows[1]
	if fa.Key != "octocat/tools/flow-a" {
		t.Fatalf("flow 1 key = %q, want octocat/tools/flow-a", fa.Key)
	}
	if !strings.Contains(fa.ReadError, "timeout reading issues") {
		t.Errorf("flow 1 readError = %q, want timeout error", fa.ReadError)
	}
	if fa.Stage != nil {
		t.Errorf("flow 1 stage = %v, want nil", fa.Stage)
	}
	if fa.Badges == nil || len(fa.Badges) != 0 {
		t.Errorf("flow 1 badges = %+v, want empty non-nil slice on failed read", fa.Badges)
	}
	if fa.TicketCounts != nil {
		t.Errorf("flow 1 ticketCounts = %+v, want nil on failed first read", fa.TicketCounts)
	}
	if len(fa.Artifacts) != 2 ||
		fa.Artifacts[0].Kind != snapshot.KindMap || fa.Artifacts[0].Number != 3 ||
		fa.Artifacts[1].Kind != snapshot.KindSpec || fa.Artifacts[1].Number != 4 {
		t.Errorf("flow 1 artifacts = %+v, want discovered map and spec issue links", fa.Artifacts)
	}

	fb := got.Flows[2]
	if fb.ReadError != "" {
		t.Errorf("flow 2 readError = %q, want empty (poll must continue)", fb.ReadError)
	}
	if fb.Stage == nil || *fb.Stage != stage.MergedClosed {
		t.Errorf("flow 2 stage = %v, want %q", fb.Stage, stage.MergedClosed)
	}
	if fb.PullRequest == nil || fb.PullRequest.State != "MERGED" {
		t.Errorf("flow 2 pullRequest = %+v, want MERGED PR", fb.PullRequest)
	}
}

func TestPollDerivesStageBadgesAndSpecStateReason(t *testing.T) {
	issuesClosedSpec := `[
		{"number": 5, "title": "[flow-a] Map", "url": "https://github.com/acme/api/issues/5", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 6, "title": "[flow-a] Spec", "url": "https://github.com/acme/api/issues/6", "body": "## Source\n- **Branch**: feat/flow-a\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "CLOSED", "stateReason": "NOT_PLANNED", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`
	issuesUnpreparedBug := `[
		{"number": 5, "title": "[flow-a] Map", "url": "https://github.com/acme/api/issues/5", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 6, "title": "[flow-a] Spec", "url": "https://github.com/acme/api/issues/6", "body": "## Source\n- **Branch**: feat/flow-a\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 7, "title": "[flow-a] Ticket: done", "url": "https://github.com/acme/api/issues/7", "body": "", "labels": [{"name": "ship-it:ticket"}, {"name": "ship-it:validated"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 8, "title": "[flow-a] Bug: crash", "url": "https://github.com/acme/api/issues/8", "body": "", "labels": [{"name": "ship-it:bug"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`
	issuesNoBranch := `[
		{"number": 5, "title": "[flow-a] Map", "url": "https://github.com/acme/api/issues/5", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 6, "title": "[flow-a] Spec", "url": "https://github.com/acme/api/issues/6", "body": "## Problem\nNo branch line.\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 7, "title": "[flow-a] Ticket: done", "url": "https://github.com/acme/api/issues/7", "body": "", "labels": [{"name": "ship-it:ticket"}, {"name": "ship-it:validated"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`
	issuesPreparedBug := `[
		{"number": 5, "title": "[flow-a] Map", "url": "https://github.com/acme/api/issues/5", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 6, "title": "[flow-a] Spec", "url": "https://github.com/acme/api/issues/6", "body": "## Source\n- **Branch**: feat/flow-a\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 7, "title": "[flow-a] Bug: closed", "url": "https://github.com/acme/api/issues/7", "body": "", "labels": [{"name": "ship-it:bug"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 8, "title": "[flow-a] Bug: prepared", "url": "https://github.com/acme/api/issues/8", "body": "", "labels": [{"name": "ship-it:bug"}, {"name": "ship-it:ticket"}, {"name": "ship-it:validated"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`

	searchOne := `{"data":{"c0":{"issueCount":1,"pageInfo":{"hasNextPage":false,"endCursor":""},"nodes":[{"repository":{"nameWithOwner":"acme/api"},"number":5,"title":"[flow-a] Map","url":"https://github.com/acme/api/issues/5","state":"CLOSED","updatedAt":"2026-01-01T00:00:00Z","labels":{"nodes":[{"name":"ship-it:map"}]}}]}}}`

	tests := []struct {
		name            string
		issuesJSON      string
		prsJSON         string
		wantStage       string
		wantBadges      []snapshot.Badge
		wantStateReason string
	}{
		{
			name:            "closed spec with OPEN PR emits Merged/Closed, open PR link badge, and spec stateReason",
			issuesJSON:      issuesClosedSpec,
			prsJSON:         string(prsOpenSyncedJSON),
			wantStage:       stage.MergedClosed,
			wantBadges:      []snapshot.Badge{{Text: "open PR", URL: "https://github.com/acme/api/pull/16"}},
			wantStateReason: "NOT_PLANNED",
		},
		{
			name:       "open bug lacking ship-it:ticket routes to Tickets",
			issuesJSON: issuesUnpreparedBug,
			prsJSON:    "[]",
			wantStage:  stage.Tickets,
			wantBadges: []snapshot.Badge{},
		},
		{
			name:       "closed bug and prepared validated bug route to Implement",
			issuesJSON: issuesPreparedBug,
			prsJSON:    "[]",
			wantStage:  stage.Implement,
			wantBadges: []snapshot.Badge{},
		},
		{
			name:       "open reviewed spec with no readable branch routes to Review close-out pending",
			issuesJSON: issuesNoBranch,
			prsJSON:    string(prsOpenSyncedJSON),
			wantStage:  stage.Review,
			wantBadges: []snapshot.Badge{{Text: "close-out pending"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &stageFixtureRunner{
				searchJSON: searchOne,
				issuesJSON: tt.issuesJSON,
				prsJSON:    tt.prsJSON,
			}
			p := New(Config{Runner: runner, Login: "octocat", Interval: 60 * time.Second})
			p.poll(context.Background())

			got := p.Snapshot()
			if len(got.Flows) != 1 {
				t.Fatalf("flows len = %d, want 1", len(got.Flows))
			}
			f := got.Flows[0]
			if f.Stage == nil || *f.Stage != tt.wantStage {
				t.Errorf("stage = %v, want %q", f.Stage, tt.wantStage)
			}
			if !reflect.DeepEqual(f.Badges, tt.wantBadges) {
				t.Errorf("badges = %+v, want %+v", f.Badges, tt.wantBadges)
			}
			if f.SpecStateReason != tt.wantStateReason {
				t.Errorf("specStateReason = %q, want %q", f.SpecStateReason, tt.wantStateReason)
			}
		})
	}
}

type stageFixtureRunner struct {
	searchJSON string
	issuesJSON string
	prsJSON    string
}

func (r *stageFixtureRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	switch args[0] {
	case "api":
		if args[1] == "graphql" {
			return ghrunner.Result{Stdout: []byte(r.searchJSON)}, nil
		}
		return ghrunner.Result{Stdout: []byte("")}, nil
	case "issue":
		return ghrunner.Result{Stdout: []byte(r.issuesJSON)}, nil
	case "pr":
		return ghrunner.Result{Stdout: []byte(r.prsJSON)}, nil
	}
	return ghrunner.Result{}, errors.New("unexpected gh command")
}

func TestPollPropagatesFlowTruncationWarning(t *testing.T) {
	r := &fakeRunner{truncateRepo: "acme/api"}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	p.poll(context.Background())

	got := p.Snapshot()
	if len(got.Warnings) != 1 {
		t.Fatalf("warnings = %q, want 1 flow truncation warning", got.Warnings)
	}
	for _, want := range []string{"acme/api", "flow-a"} {
		if !strings.Contains(got.Warnings[0], want) {
			t.Errorf("warning %q does not name %q", got.Warnings[0], want)
		}
	}
}

// flowSearchGraphQLJSON returns GraphQL discovery results for flows f1 through fn in acme/api.
func flowSearchGraphQLJSON(n int) ([]byte, error) {
	nodes := make([]map[string]any, 0, n)
	for i := 1; i <= n; i++ {
		nodes = append(nodes, map[string]any{
			"repository": map[string]string{"nameWithOwner": "acme/api"},
			"number":     i,
			"title":      fmt.Sprintf("[f%d] Map", i),
			"url":        fmt.Sprintf("https://github.com/acme/api/issues/%d", i),
			"state":      "OPEN",
			"updatedAt":  "2026-01-01T00:00:00Z",
			"labels":     map[string]any{"nodes": []map[string]string{{"name": "ship-it:map"}}},
		})
	}
	return json.Marshal(map[string]any{
		"data": map[string]any{
			"c0": map[string]any{
				"issueCount": n,
				"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
				"nodes":      nodes,
			},
		},
	})
}

// gatedReadRunner serves eight flows. The read for f1 fails with a rate-limit error only after
// seven other reads have started, so all eight reads run concurrently in the pool.
type gatedReadRunner struct {
	started chan struct{}
	gate    chan struct{}
	others  atomic.Int32
}

func (g *gatedReadRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	switch args[0] {
	case "api":
		if args[1] == "graphql" {
			body, err := flowSearchGraphQLJSON(8)
			if err != nil {
				return ghrunner.Result{}, err
			}
			return ghrunner.Result{Stdout: body}, nil
		}
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	case "issue":
		if strings.HasPrefix(argValue(args, "--search"), "[f1] ") {
			<-g.started
			close(g.gate)
			return ghrunner.Result{Stderr: []byte("API rate limit exceeded"), ExitCode: 1}, nil
		}
		if g.others.Add(1) == 7 {
			close(g.started)
		}
		<-g.gate
		return ghrunner.Result{Stdout: []byte("[]")}, nil
	}
	return ghrunner.Result{}, errors.New("unexpected gh command")
}

func TestPollStopsNewReadsAfterRateLimit(t *testing.T) {
	r := &gatedReadRunner{started: make(chan struct{}), gate: make(chan struct{})}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	if !p.poll(context.Background()) {
		t.Fatal("poll() = false, want a rate-limited poll")
	}

	got := p.Snapshot()
	if got.BannerKind != snapshot.BannerRateLimit || !strings.Contains(got.Banner, "rate limit") {
		t.Errorf("banner = %q kind %q, want rate-limit banner", got.Banner, got.BannerKind)
	}
	published := map[string]bool{}
	for _, f := range got.Flows {
		published[f.Key] = true
	}
	for i := 2; i <= 8; i++ {
		if key := fmt.Sprintf("acme/api/f%d", i); !published[key] {
			t.Errorf("in-flight flow %s missing from snapshot", key)
		}
	}
	if published["acme/api/f1"] {
		t.Errorf("rate-limited flow acme/api/f1 published without cached data")
	}
}

// rateLimitEveryReadRunner serves nine flows. The read for f1 fails with a rate-limit error once the
// pool is full. The other reads block at their issue call until the test releases them.
type rateLimitEveryReadRunner struct {
	mu         sync.Mutex
	searches   []string
	allStarted chan struct{}
	release    chan struct{}
}

func (r *rateLimitEveryReadRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	switch args[0] {
	case "api":
		if args[1] == "graphql" {
			body, err := flowSearchGraphQLJSON(9)
			if err != nil {
				return ghrunner.Result{}, err
			}
			return ghrunner.Result{Stdout: body}, nil
		}
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	case "issue":
		search := argValue(args, "--search")
		r.mu.Lock()
		r.searches = append(r.searches, search)
		n := len(r.searches)
		r.mu.Unlock()
		if n == maxConcurrentReads {
			close(r.allStarted)
		}
		if strings.HasPrefix(search, "[f1] ") {
			<-r.allStarted
			return ghrunner.Result{Stderr: []byte("API rate limit exceeded"), ExitCode: 1}, nil
		}
		<-r.release
		return ghrunner.Result{Stdout: []byte("[]")}, nil
	}
	return ghrunner.Result{}, errors.New("unexpected gh command")
}

func TestPollStartsNoReadAfterRateLimit(t *testing.T) {
	r := &rateLimitEveryReadRunner{allStarted: make(chan struct{}), release: make(chan struct{})}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	polled := make(chan bool, 1)
	go func() { polled <- p.poll(context.Background()) }()
	<-r.allStarted
	for !p.gateClosed() {
		time.Sleep(time.Millisecond)
	}
	close(r.release)
	if !<-polled {
		t.Fatal("poll() = false, want a rate-limited poll")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if n := len(r.searches); n != maxConcurrentReads {
		t.Errorf("flow reads = %d, want exactly the pool size %d", n, maxConcurrentReads)
	}
	for _, s := range r.searches {
		if strings.HasPrefix(s, "[f9] ") {
			t.Errorf("ninth flow was read after a rate-limit error: %s", s)
		}
	}
}

func TestPollRateLimitKeepsCachedFlowData(t *testing.T) {
	r := &fakeRunner{}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())
	before := p.Snapshot()

	r.flowErrRepo, r.flowErrSlug = "acme/api", "flow-a"
	r.flowErr = errors.New("gh issue list: API rate limit exceeded")
	if !p.poll(context.Background()) {
		t.Fatal("poll() = false, want a rate-limited poll")
	}

	got := p.Snapshot()
	if len(got.Flows) != len(before.Flows) {
		t.Fatalf("flows len = %d, want %d", len(got.Flows), len(before.Flows))
	}
	fa := got.Flows[0]
	if fa.Key != "acme/api/flow-a" || fa.ReadError != "" || fa.Stage == nil || !reflect.DeepEqual(fa, before.Flows[0]) {
		t.Errorf("flow 0 = %+v, want its last good data kept", fa)
	}
}

func TestPollRateLimitOmitsUnreadFlow(t *testing.T) {
	r := &fakeRunner{
		flowErrRepo: "acme/api",
		flowErrSlug: "flow-a",
		flowErr:     errors.New("gh issue list: API rate limit exceeded"),
	}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	p.poll(context.Background())

	got := p.Snapshot()
	if len(got.Flows) != 1 || got.Flows[0].Key != "octocat/tools/flow-b" {
		t.Errorf("flows = %+v, want only octocat/tools/flow-b", got.Flows)
	}
}

func TestDiscoveryRateLimitKeepsPreviousSnapshot(t *testing.T) {
	r := &fakeRunner{}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())
	before := p.Snapshot()

	r.searchErr = errors.New("gh api graphql: HTTP 429")
	if !p.poll(context.Background()) {
		t.Fatal("poll() = false, want a rate-limited poll")
	}

	got := p.Snapshot()
	if !reflect.DeepEqual(got.Flows, before.Flows) {
		t.Errorf("flows changed on a rate-limited discovery")
	}
	if got.BannerKind != snapshot.BannerRateLimit {
		t.Errorf("bannerKind = %q, want %q", got.BannerKind, snapshot.BannerRateLimit)
	}
}

func TestDiscoveryFailureKeepsPreviousSnapshot(t *testing.T) {
	r := &fakeRunner{}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())
	before := p.Snapshot()

	r.searchErr = errors.New("rate exceeded")
	p.poll(context.Background())

	got := p.Snapshot()
	if got.State != snapshot.StateReady || !reflect.DeepEqual(got.Flows, before.Flows) {
		t.Errorf("snapshot changed on failure: state %q, flows %v", got.State, got.Flows)
	}
	if !strings.Contains(got.Banner, "rate exceeded") {
		t.Errorf("banner = %q, want the error text", got.Banner)
	}

	r.searchErr = nil
	p.poll(context.Background())
	if got := p.Snapshot(); got.Banner != "" {
		t.Errorf("banner = %q after recovery, want empty", got.Banner)
	}
}

func TestFirstPollFailureStaysPending(t *testing.T) {
	p := New(Config{Runner: &fakeRunner{searchErr: errors.New("offline")}, Login: "octocat", Interval: 60 * time.Second})

	p.poll(context.Background())

	got := p.Snapshot()
	if got.State != snapshot.StatePending {
		t.Errorf("state = %q, want %q", got.State, snapshot.StatePending)
	}
	if !strings.Contains(got.Banner, "offline") {
		t.Errorf("banner = %q, want the error text", got.Banner)
	}
}

func TestRunStartsNextPollOneIntervalAfterStartOrImmediately(t *testing.T) {
	tests := []struct {
		name      string
		cost      time.Duration
		wantWaits []time.Duration
	}{
		{"fast poll waits the rest of the interval", 10 * time.Second, []time.Duration{50 * time.Second, 50 * time.Second}},
		{"overrunning poll starts the next at once", 90 * time.Second, []time.Duration{0, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			clk := &fakeClock{now: t0, stopAfter: 2, cancel: cancel}
			r := &fakeRunner{clock: clk, cost: tt.cost}
			p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

			p.Run(ctx)

			if !reflect.DeepEqual(clk.waits, tt.wantWaits) {
				t.Errorf("waits = %v, want %v", clk.waits, tt.wantWaits)
			}
			if p.Snapshot().NextPollAt == nil {
				t.Errorf("nextPollAt not set after a poll")
			}
			if n := r.maxDiscoveryFlight.Load(); n != 1 {
				t.Errorf("max concurrent gh calls during discovery = %d, want 1 (polls must not overlap)", n)
			}
		})
	}
}

func TestPollCachesOrganizationsForTenMinutes(t *testing.T) {
	clk := &fakeClock{now: t0}
	r := &fakeRunner{clock: clk}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

	p.poll(context.Background())
	if got := r.orgCalls.Load(); got != 1 {
		t.Fatalf("org calls after first poll = %d, want 1", got)
	}

	clk.now = clk.now.Add(10*time.Minute - time.Second)
	p.poll(context.Background())
	if got := r.orgCalls.Load(); got != 1 {
		t.Errorf("org calls within 10m TTL = %d, want 1", got)
	}

	clk.now = clk.now.Add(time.Second)
	p.poll(context.Background())
	if got := r.orgCalls.Load(); got != 2 {
		t.Errorf("org calls after 10m TTL = %d, want 2", got)
	}
}

func TestDiscoveryGraphQLRateLimitClosesGateAndSetsBanner(t *testing.T) {
	clk := &fakeClock{now: t0}
	r := &fakeRunner{clock: clk}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())

	r.searchResult = &ghrunner.Result{
		ExitCode: 1,
		Stdout:   []byte(`{"errors":[{"type":"RATE_LIMITED","path":["c0"],"message":"API rate limit exceeded"}]}`),
	}
	if !p.poll(context.Background()) {
		t.Fatal("poll() = false, want a rate-limited poll")
	}
	got := p.Snapshot()
	if got.BannerKind != snapshot.BannerRateLimit || !strings.Contains(got.Banner, "RATE_LIMITED") {
		t.Errorf("banner = %q kind %q, want rate-limit banner with RATE_LIMITED", got.Banner, got.BannerKind)
	}
	if !p.gateClosed() {
		t.Error("gateClosed() = false, want shared gate closed")
	}
}
