package poller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/flow"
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
	searchGraphQLJSON          = mustReadFixture("..", "discovery", "testdata", "graphql_poll.json")
	searchMapSpecGraphQLJSON   = mustReadFixture("..", "discovery", "testdata", "graphql_map_spec.json")
	searchTruncatedGraphQLJSON = mustReadFixture("..", "discovery", "testdata", "graphql_truncated.json")
	issuesFullJSON             = mustReadFixture("..", "flow", "testdata", "issues_full.json")
	issuesClosedJSON           = mustReadFixture("..", "flow", "testdata", "issues_closed_merged.json")
	prsOpenSyncedJSON          = mustReadFixture("..", "flow", "testdata", "prs_open_synced.json")
	prsStatesJSON              = mustReadFixture("..", "flow", "testdata", "prs_states.json")
)

type fixtureIssueJSON struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Body   string `json:"body"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	State       string          `json:"state"`
	StateReason string          `json:"stateReason"`
	BlockedBy   json.RawMessage `json:"blockedBy"`
}

type gqlAliasRef struct {
	alias   string
	repo    string
	specNum int
	branch  string
}

var (
	reIssuesAlias = regexp.MustCompile(`(r\d+): repository\(owner: \$(\w+), name: \$(\w+)\)`)
	reSpecAlias   = regexp.MustCompile(`(s\d+): repository\(owner: \$(\w+), name: \$(\w+)\) \{ issue\(number: (\d+)\)`)
	rePRAlias     = regexp.MustCompile(`(p\d+): repository\(owner: \$(\w+), name: \$(\w+)\) \{ pullRequests\(headRefName: \$(\w+),`)
)

func graphqlVars(args []string) map[string]string {
	vars := map[string]string{}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-f" || args[i] == "--raw-field" {
			if k, v, ok := strings.Cut(args[i+1], "="); ok {
				vars[k] = v
			}
			i++
		}
	}
	return vars
}

func graphqlPhase(query string) string {
	switch {
	case strings.Contains(query, ": search("):
		return "discovery"
	case strings.Contains(query, "issues(filterBy: {since:"):
		return "probe"
	case strings.Contains(query, "issues(first:"):
		return "issues"
	case strings.Contains(query, "issue(number:"):
		return "specs"
	case strings.Contains(query, "pullRequests(headRefName:"):
		return "prs"
	default:
		return ""
	}
}

func parseIssueAliases(args []string) []gqlAliasRef {
	vars := graphqlVars(args)
	matches := reIssuesAlias.FindAllStringSubmatch(vars["query"], -1)
	refs := make([]gqlAliasRef, 0, len(matches))
	for _, m := range matches {
		refs = append(refs, gqlAliasRef{
			alias: m[1],
			repo:  vars[m[2]] + "/" + vars[m[3]],
		})
	}
	return refs
}

func parseSpecAliases(args []string) []gqlAliasRef {
	vars := graphqlVars(args)
	matches := reSpecAlias.FindAllStringSubmatch(vars["query"], -1)
	refs := make([]gqlAliasRef, 0, len(matches))
	for _, m := range matches {
		num, _ := strconv.Atoi(m[4])
		refs = append(refs, gqlAliasRef{
			alias:   m[1],
			repo:    vars[m[2]] + "/" + vars[m[3]],
			specNum: num,
		})
	}
	return refs
}

func parsePRAliases(args []string) []gqlAliasRef {
	vars := graphqlVars(args)
	matches := rePRAlias.FindAllStringSubmatch(vars["query"], -1)
	refs := make([]gqlAliasRef, 0, len(matches))
	for _, m := range matches {
		refs = append(refs, gqlAliasRef{
			alias:  m[1],
			repo:   vars[m[2]] + "/" + vars[m[3]],
			branch: vars[m[4]],
		})
	}
	return refs
}

func fixtureIssuesToNodes(raw []byte) ([]map[string]any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []map[string]any{}, nil
	}
	var items []fixtureIssueJSON
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	nodes := make([]map[string]any, 0, len(items))
	for _, iss := range items {
		var blockedBy any = map[string]any{"nodes": []any{}, "totalCount": 0}
		if len(iss.BlockedBy) > 0 && string(iss.BlockedBy) != "null" {
			var parsed any
			if err := json.Unmarshal(iss.BlockedBy, &parsed); err != nil {
				return nil, err
			}
			blockedBy = parsed
		}
		nodes = append(nodes, map[string]any{
			"number":      iss.Number,
			"title":       iss.Title,
			"url":         iss.URL,
			"state":       iss.State,
			"stateReason": iss.StateReason,
			"labels":      map[string]any{"nodes": iss.Labels},
			"blockedBy":   blockedBy,
		})
	}
	return nodes, nil
}

func respondIssuesBatch(aliases []gqlAliasRef, lookup func(repo string) ([]byte, *ghrunner.GraphQLError, error)) (ghrunner.Result, error) {
	data := map[string]any{}
	var gqlErrs []ghrunner.GraphQLError
	for _, a := range aliases {
		raw, gqlErr, err := lookup(a.repo)
		if err != nil {
			return ghrunner.Result{}, err
		}
		if gqlErr != nil {
			cp := *gqlErr
			cp.Path = []any{a.alias, "issues"}
			gqlErrs = append(gqlErrs, cp)
			data[a.alias] = nil
			continue
		}
		nodes, err := fixtureIssuesToNodes(raw)
		if err != nil {
			return ghrunner.Result{}, err
		}
		data[a.alias] = map[string]any{
			"issues": map[string]any{
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
				"nodes":    nodes,
			},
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
	return ghrunner.Result{Stdout: body}, nil
}

func respondSpecsBatch(aliases []gqlAliasRef, lookup func(repo string) ([]byte, error)) (ghrunner.Result, error) {
	data := map[string]any{}
	for _, a := range aliases {
		raw, err := lookup(a.repo)
		if err != nil {
			return ghrunner.Result{}, err
		}
		var items []fixtureIssueJSON
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &items); err != nil {
				return ghrunner.Result{}, err
			}
		}
		body := ""
		for _, iss := range items {
			if iss.Number == a.specNum {
				body = iss.Body
				break
			}
		}
		data[a.alias] = map[string]any{"issue": map[string]any{"body": body}}
	}
	out, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return ghrunner.Result{}, err
	}
	return ghrunner.Result{Stdout: out}, nil
}

func respondPRsBatch(aliases []gqlAliasRef, lookup func(repo, branch string) ([]byte, error)) (ghrunner.Result, error) {
	data := map[string]any{}
	for _, a := range aliases {
		raw, err := lookup(a.repo, a.branch)
		if err != nil {
			return ghrunner.Result{}, err
		}
		nodes := []json.RawMessage{}
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &nodes); err != nil {
				return ghrunner.Result{}, err
			}
		}
		data[a.alias] = map[string]any{"pullRequests": map[string]any{"nodes": nodes}}
	}
	out, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return ghrunner.Result{}, err
	}
	return ghrunner.Result{Stdout: out}, nil
}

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

// fakeRunner serves recorded fixtures for owners, GraphQL discovery, and batched GraphQL flow reads.
// The GraphQL discovery call advances the clock by cost, which models a slow poll.
type fakeRunner struct {
	clock              *fakeClock
	cost               time.Duration
	searchErr          error
	searchResult       *ghrunner.Result
	useMapSpec         bool
	useTruncatedSearch bool
	probeChanged       bool
	flowErrRepo        string
	flowErr            error
	rateLimitJSON      string
	rateLimitFails     bool
	orgCalls           atomic.Int32
	inFlight           atomic.Int32
	maxDiscoveryFlight atomic.Int32
}

func (f *fakeRunner) repoIssues(repo string) []byte {
	if repo == "acme/api" {
		return issuesFullJSON
	}
	return issuesClosedJSON
}

func (f *fakeRunner) repoPRs(repo string) []byte {
	if repo == "acme/api" {
		return prsOpenSyncedJSON
	}
	return prsStatesJSON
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

	if args[0] != "api" {
		return ghrunner.Result{}, errors.New("unexpected gh command")
	}
	if args[1] == "rate_limit" {
		if f.rateLimitFails {
			return ghrunner.Result{Stderr: []byte("HTTP 500"), ExitCode: 1}, nil
		}
		return ghrunner.Result{Stdout: []byte(f.rateLimitJSON)}, nil
	}
	if args[1] != "graphql" {
		f.orgCalls.Add(1)
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	}

	switch graphqlPhase(graphqlVars(args)["query"]) {
	case "discovery":
		if f.clock != nil {
			f.clock.now = f.clock.now.Add(f.cost)
		}
		if f.searchErr != nil {
			return ghrunner.Result{}, f.searchErr
		}
		if f.searchResult != nil {
			return *f.searchResult, nil
		}
		if f.useTruncatedSearch {
			return ghrunner.Result{Stdout: searchTruncatedGraphQLJSON}, nil
		}
		if f.useMapSpec {
			return ghrunner.Result{Stdout: searchMapSpecGraphQLJSON}, nil
		}
		return ghrunner.Result{Stdout: searchGraphQLJSON}, nil
	case "probe":
		return respondProbeBatch(parseProbeAliases(args), func(probeAliasRef) probeFixture {
			if f.probeChanged {
				return probeFixture{issueCount: 1}
			}
			return probeFixture{}
		}, 0)
	case "issues":
		return respondIssuesBatch(parseIssueAliases(args), func(repo string) ([]byte, *ghrunner.GraphQLError, error) {
			if repo == f.flowErrRepo && f.flowErr != nil {
				if ghrunner.IsRateLimitError(f.flowErr) {
					return nil, nil, f.flowErr
				}
				return nil, &ghrunner.GraphQLError{Type: "INTERNAL", Message: f.flowErr.Error()}, nil
			}
			return f.repoIssues(repo), nil, nil
		})
	case "specs":
		return respondSpecsBatch(parseSpecAliases(args), func(repo string) ([]byte, error) {
			return f.repoIssues(repo), nil
		})
	case "prs":
		return respondPRsBatch(parsePRAliases(args), func(repo, _ string) ([]byte, error) {
			return f.repoPRs(repo), nil
		})
	}
	return ghrunner.Result{}, errors.New("unexpected graphql query")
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

	fc := got.Flows[0]
	if fc.Key != "acme/api/flow-c" {
		t.Fatalf("flow 0 key = %q, want acme/api/flow-c", fc.Key)
	}
	if fc.ReadError != "" {
		t.Errorf("flow 0 readError = %q, want empty (sibling repo must succeed)", fc.ReadError)
	}
	if fc.Stage == nil {
		t.Errorf("flow 0 stage = nil, want derived stage for sibling repo")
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
	if fb.Key != "octocat/tools/flow-b" {
		t.Fatalf("flow 2 key = %q, want octocat/tools/flow-b", fb.Key)
	}
	if !strings.Contains(fb.ReadError, "timeout reading issues") {
		t.Errorf("flow 2 readError = %q, want timeout error for sibling flow in failed repo", fb.ReadError)
	}
	if fb.Stage != nil {
		t.Errorf("flow 2 stage = %v, want nil", fb.Stage)
	}
	if fb.Badges == nil || len(fb.Badges) != 0 {
		t.Errorf("flow 2 badges = %+v, want empty non-nil slice on failed read", fb.Badges)
	}
	if fb.TicketCounts != nil {
		t.Errorf("flow 2 ticketCounts = %+v, want nil on failed first read", fb.TicketCounts)
	}
	if len(fb.Artifacts) != 1 || fb.Artifacts[0].Kind != snapshot.KindSpec || fb.Artifacts[0].Number != 5 {
		t.Errorf("flow 2 artifacts = %+v, want discovered spec issue link", fb.Artifacts)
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
	if args[0] != "api" {
		return ghrunner.Result{}, errors.New("unexpected gh command")
	}
	if args[1] != "graphql" {
		return ghrunner.Result{Stdout: []byte("")}, nil
	}
	switch graphqlPhase(graphqlVars(args)["query"]) {
	case "discovery":
		return ghrunner.Result{Stdout: []byte(r.searchJSON)}, nil
	case "issues":
		return respondIssuesBatch(parseIssueAliases(args), func(string) ([]byte, *ghrunner.GraphQLError, error) {
			return []byte(r.issuesJSON), nil, nil
		})
	case "specs":
		return respondSpecsBatch(parseSpecAliases(args), func(string) ([]byte, error) {
			return []byte(r.issuesJSON), nil
		})
	case "prs":
		return respondPRsBatch(parsePRAliases(args), func(string, string) ([]byte, error) {
			return []byte(r.prsJSON), nil
		})
	}
	return ghrunner.Result{}, errors.New("unexpected graphql query")
}

func TestPollPropagatesDiscoveryTruncationWarning(t *testing.T) {
	r := &fakeRunner{useTruncatedSearch: true}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	p.poll(context.Background())

	got := p.Snapshot()
	if len(got.Warnings) != 1 {
		t.Fatalf("warnings = %q, want 1 discovery truncation warning", got.Warnings)
	}
	for _, want := range []string{"octocat", "acme", "1000"} {
		if !strings.Contains(got.Warnings[0], want) {
			t.Errorf("warning %q does not name %q", got.Warnings[0], want)
		}
	}
}

// repoSearchGraphQLJSON returns GraphQL discovery results for n repositories (acme/repo-01 through acme/repo-NN).
func repoSearchGraphQLJSON(n int) ([]byte, error) {
	nodes := make([]map[string]any, 0, n)
	for i := 1; i <= n; i++ {
		repo := fmt.Sprintf("acme/repo-%02d", i)
		nodes = append(nodes, map[string]any{
			"repository": map[string]string{"nameWithOwner": repo},
			"number":     i,
			"title":      "[f1] Map",
			"url":        fmt.Sprintf("https://github.com/%s/issues/%d", repo, i),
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

type batchedChunkRunner struct {
	mu          sync.Mutex
	repoCount   int
	phase1Calls int
	failChunk   int
}

func (r *batchedChunkRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	if args[0] != "api" {
		return ghrunner.Result{}, errors.New("unexpected gh command")
	}
	if args[1] != "graphql" {
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	}
	switch graphqlPhase(graphqlVars(args)["query"]) {
	case "discovery":
		body, err := repoSearchGraphQLJSON(r.repoCount)
		if err != nil {
			return ghrunner.Result{}, err
		}
		return ghrunner.Result{Stdout: body}, nil
	case "issues":
		r.mu.Lock()
		r.phase1Calls++
		call := r.phase1Calls
		failChunk := r.failChunk
		r.mu.Unlock()
		if failChunk > 0 && call == failChunk {
			return ghrunner.Result{
				ExitCode: 1,
				Stdout:   []byte(`{"errors":[{"type":"RATE_LIMITED","path":["r0"],"message":"API rate limit exceeded"}]}`),
			}, nil
		}
		return respondIssuesBatch(parseIssueAliases(args), func(string) ([]byte, *ghrunner.GraphQLError, error) {
			return []byte("[]"), nil, nil
		})
	}
	return ghrunner.Result{}, errors.New("unexpected graphql query")
}

func TestPollStopsSubsequentBatchChunkAfterRateLimit(t *testing.T) {
	r := &batchedChunkRunner{repoCount: 25, failChunk: 1}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	if !p.poll(context.Background()) {
		t.Fatal("poll() = false, want a rate-limited poll")
	}

	r.mu.Lock()
	calls := r.phase1Calls
	r.mu.Unlock()
	if calls != 1 {
		t.Errorf("Phase 1 calls = %d, want 1 (chunk 2 must not start after chunk 1 rate limit)", calls)
	}
	got := p.Snapshot()
	if got.BannerKind != snapshot.BannerRateLimit || !strings.Contains(got.Banner, "RATE_LIMITED") {
		t.Errorf("banner = %q kind %q, want rate-limit banner with RATE_LIMITED", got.Banner, got.BannerKind)
	}
	if !p.gateClosed() {
		t.Error("gateClosed() = false, want shared gate closed")
	}
	if len(got.Flows) != 25 {
		t.Fatalf("flows len = %d, want 25 retained unread placeholders after aborted chunk 1", len(got.Flows))
	}
	for _, f := range got.Flows {
		if f.Stage != nil || f.ReadError != "" || !f.Unread || f.Refreshing {
			t.Errorf("flow %s = (stage=%v readError=%q unread=%v refreshing=%v), want (nil, \"\", true, false)", f.Key, f.Stage, f.ReadError, f.Unread, f.Refreshing)
		}
	}
	if got.Progress != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
		t.Errorf("progress = %+v, want idle 0/0", got.Progress)
	}
}

func TestPollRateLimitKeepsCachedFlowData(t *testing.T) {
	clk := &fakeClock{now: t0}
	r := &fakeRunner{clock: clk}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())
	before := p.Snapshot()

	clk.now = clk.now.Add(safetyNetInterval)
	r.flowErrRepo = "acme/api"
	r.flowErr = errors.New("gh api graphql: API rate limit exceeded")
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
		flowErr:     errors.New("gh api graphql: API rate limit exceeded"),
	}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})

	if !p.poll(context.Background()) {
		t.Fatal("poll() = false, want a rate-limited poll")
	}

	got := p.Snapshot()
	if len(got.Flows) != 2 {
		t.Fatalf("flows len = %d, want 2 retained unread placeholders in aborted chunk", len(got.Flows))
	}
	for _, f := range got.Flows {
		if f.Stage != nil || f.ReadError != "" || !f.Unread || f.Refreshing {
			t.Errorf("flow %s = (stage=%v readError=%q unread=%v refreshing=%v), want (nil, \"\", true, false)", f.Key, f.Stage, f.ReadError, f.Unread, f.Refreshing)
		}
	}
	if got.Progress != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
		t.Errorf("progress = %+v, want idle 0/0", got.Progress)
	}
	if got.BannerKind != snapshot.BannerRateLimit {
		t.Errorf("bannerKind = %q, want %q", got.BannerKind, snapshot.BannerRateLimit)
	}
	if !p.gateClosed() {
		t.Error("gateClosed() = false, want shared gate closed")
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

func TestVersionMonotonicAcrossPublishSites(t *testing.T) {
	clk := &fakeClock{now: t0}
	r := &fakeRunner{clock: clk}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

	if got := p.Snapshot().Progress; got != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
		t.Fatalf("initial progress = %+v, want idle 0/0", got)
	}

	prev := p.Snapshot().Version
	checkBump := func(label string) int {
		t.Helper()
		got := p.Snapshot().Version
		if got <= prev {
			t.Fatalf("%s: version = %d, want > %d", label, got, prev)
		}
		prev = got
		return got
	}

	p.SetDrift(snapshot.Drift{Status: snapshot.DriftCurrent, PinnedVersion: "v1"})
	checkBump("SetDrift")

	p.poll(context.Background())
	checkBump("poll completion")

	if len(p.found.Keys) == 0 {
		t.Fatal("expected discovered keys after poll")
	}
	p.mu.Lock()
	p.publishFlowLocked(p.found.Keys[0])
	p.mu.Unlock()
	checkBump("publishFlowLocked")

	r.searchErr = errors.New("boom")
	p.poll(context.Background())
	checkBump("poll error")

	r.searchErr = errors.New("gh api graphql: HTTP 429")
	r.rateLimitJSON = fmt.Sprintf(`{"resources":{"graphql":{"remaining":0,"reset":%d}}}`, clk.now.Add(5*time.Minute).Unix())
	p.poll(context.Background())
	checkBump("rate-limit backoff")

	// Clear gate and verify Run's post-poll NextPollAt update bumps version past poll completion.
	r.searchErr = nil
	clk.now = clk.now.Add(10 * time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clk.stopAfter = 1
	clk.cancel = cancel
	ch, unsub := p.Subscribe()
	defer unsub()
	p.Run(ctx)
	checkBump("Run post-poll NextPollAt")
	if p.Snapshot().NextPollAt == nil {
		t.Error("NextPollAt = nil after Run")
	}
	select {
	case ev := <-ch:
		if ev.Version != prev {
			t.Errorf("subscriber event version = %d, want latest %d", ev.Version, prev)
		}
	default:
		t.Error("expected subscriber event after Run")
	}
}

func TestSubscribeCoalescesNonBlockingAndUnsubscribesCleanly(t *testing.T) {
	p := New(Config{Runner: &fakeRunner{}, Login: "octocat", Interval: 60 * time.Second})
	ch, unsub := p.Subscribe()
	activeCh, activeUnsub := p.Subscribe()
	defer activeUnsub()

	done := make(chan struct{})
	go func() {
		defer close(done)
		p.SetDrift(snapshot.Drift{Status: snapshot.DriftCurrent, PinnedVersion: "v1"})
		p.SetDrift(snapshot.Drift{Status: snapshot.DriftChanged, PinnedVersion: "v1", LatestVersion: "v2"})
		p.SetDrift(snapshot.Drift{Status: snapshot.DriftUnavailable, PinnedVersion: "v1"})
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SetDrift blocked on slow subscriber")
	}

	latest := p.Snapshot().Version
	select {
	case ev := <-ch:
		if ev.Version != latest {
			t.Errorf("coalesced event version = %d, want latest %d", ev.Version, latest)
		}
	default:
		t.Fatal("expected coalesced event on slow subscriber")
	}

	// Unsubscribe twice to confirm idempotence and ensure subsequent broadcasts do not panic or deliver.
	unsub()
	unsub()
	p.SetDrift(snapshot.Drift{Status: snapshot.DriftCurrent, PinnedVersion: "v2"})

	select {
	case ev := <-ch:
		t.Errorf("unsubscribed channel received event %+v", ev)
	default:
	}
	select {
	case ev := <-activeCh:
		if ev.Version != p.Snapshot().Version {
			t.Errorf("active subscriber version = %d, want %d", ev.Version, p.Snapshot().Version)
		}
	default:
		t.Error("active subscriber did not receive event after sibling unsubscribed")
	}
}

type progressRunner struct {
	mu            sync.Mutex
	base          ghrunner.Runner
	onPhase       func(phase string)
	failOwners    error
	failDiscovery error
	failProbe     error
	chunkCalls    int
	issueErrRepos map[string]error
	repoCount     int
	releaseIssues chan struct{}
	enteredIssues chan struct{}
	enterOnce     sync.Once
}

func (r *progressRunner) Run(ctx context.Context, args ...string) (ghrunner.Result, error) {
	if args[0] == "api" && args[1] != "graphql" && args[1] != "rate_limit" {
		if r.onPhase != nil {
			r.onPhase("owners")
		}
		if r.failOwners != nil {
			return ghrunner.Result{}, r.failOwners
		}
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	}
	if args[0] == "api" && args[1] == "graphql" {
		phase := graphqlPhase(graphqlVars(args)["query"])
		if r.onPhase != nil {
			r.onPhase(phase)
		}
		switch phase {
		case "discovery":
			if r.failDiscovery != nil {
				return ghrunner.Result{}, r.failDiscovery
			}
			if r.repoCount > 0 {
				body, err := repoSearchGraphQLJSON(r.repoCount)
				if err != nil {
					return ghrunner.Result{}, err
				}
				return ghrunner.Result{Stdout: body}, nil
			}
		case "probe":
			if r.failProbe != nil {
				return ghrunner.Result{}, r.failProbe
			}
		case "issues":
			r.mu.Lock()
			r.chunkCalls++
			r.mu.Unlock()
			if r.enteredIssues != nil {
				r.enterOnce.Do(func() { close(r.enteredIssues) })
			}
			if r.releaseIssues != nil {
				select {
				case <-r.releaseIssues:
				case <-ctx.Done():
					return ghrunner.Result{}, ctx.Err()
				}
			}
			if r.repoCount > 0 || len(r.issueErrRepos) > 0 {
				return respondIssuesBatch(parseIssueAliases(args), func(repo string) ([]byte, *ghrunner.GraphQLError, error) {
					if err := r.issueErrRepos[repo]; err != nil {
						return nil, &ghrunner.GraphQLError{Type: "INTERNAL", Message: err.Error()}, nil
					}
					if r.repoCount > 0 {
						return []byte("[]"), nil, nil
					}
					if repo == "acme/api" {
						return issuesFullJSON, nil, nil
					}
					return issuesClosedJSON, nil, nil
				})
			}
		}
	}
	return r.base.Run(ctx, args...)
}

func TestPollColdStartPhasesAndProgressivePlaceholders(t *testing.T) {
	clk := &fakeClock{now: t0}
	enteredIssues := make(chan struct{})
	releaseIssues := make(chan struct{})
	var p *Poller
	var seen []snapshot.Progress

	pr := &progressRunner{
		base:          &fakeRunner{clock: clk},
		enteredIssues: enteredIssues,
		releaseIssues: releaseIssues,
		onPhase: func(phase string) {
			if p != nil && (phase == "owners" || phase == "discovery" || phase == "issues") {
				seen = append(seen, p.Snapshot().Progress)
			}
		},
	}
	p = New(Config{Runner: pr, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

	done := make(chan struct{})
	go func() {
		defer close(done)
		p.poll(context.Background())
	}()

	<-enteredIssues
	mid := p.Snapshot()
	if mid.State != snapshot.StateReady {
		t.Fatalf("mid-poll state = %q, want %q", mid.State, snapshot.StateReady)
	}
	if want := []string{"acme/api", "octocat/tools"}; !reflect.DeepEqual(mid.Repositories, want) {
		t.Errorf("mid-poll repositories = %v, want %v", mid.Repositories, want)
	}
	if mid.Progress != (snapshot.Progress{Phase: snapshot.PhaseReading, Done: 0, Total: 2}) {
		t.Errorf("mid-poll progress = %+v, want reading 0/2", mid.Progress)
	}
	if len(mid.Flows) != 2 {
		t.Fatalf("mid-poll flows len = %d, want 2", len(mid.Flows))
	}
	for _, f := range mid.Flows {
		if f.Stage != nil || f.Badges == nil || len(f.Badges) != 0 || !f.Refreshing || !f.Unread || len(f.Artifacts) == 0 {
			t.Errorf("mid-poll placeholder %s = %+v, want nil stage, empty badges, discovered artifacts, refreshing+unread true", f.Key, f)
		}
	}

	close(releaseIssues)
	<-done

	wantSeen := []snapshot.Progress{
		{Phase: snapshot.PhaseOwners},
		{Phase: snapshot.PhaseDiscovery},
		{Phase: snapshot.PhaseReading, Done: 0, Total: 2},
	}
	if !reflect.DeepEqual(seen, wantSeen) {
		t.Errorf("observed phase progress = %+v, want %+v", seen, wantSeen)
	}

	after := p.Snapshot()
	if after.Progress != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
		t.Errorf("final progress = %+v, want idle 0/0", after.Progress)
	}
	for _, f := range after.Flows {
		if f.Refreshing || f.Unread || f.Stage == nil {
			t.Errorf("final flow %s = (stage=%v refreshing=%v unread=%v), want stage set and refreshing/unread false", f.Key, f.Stage, f.Refreshing, f.Unread)
		}
	}
}

func TestPollChunkedBatchPublishesOncePerChunkAndTracksDone(t *testing.T) {
	clk := &fakeClock{now: t0}
	var p *Poller
	var snapshotsBetweenChunks []snapshot.Snapshot
	var versionsAtIssueCall []int

	pr := &progressRunner{
		base:      &fakeRunner{clock: clk},
		repoCount: 25,
		issueErrRepos: map[string]error{
			"acme/repo-02": errors.New("repo read boom"),
		},
		onPhase: func(phase string) {
			if p != nil && phase == "issues" {
				s := p.Snapshot()
				snapshotsBetweenChunks = append(snapshotsBetweenChunks, s)
				versionsAtIssueCall = append(versionsAtIssueCall, s.Version)
			}
		},
	}
	p = New(Config{Runner: pr, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

	p.poll(context.Background())

	if len(snapshotsBetweenChunks) != 2 {
		t.Fatalf("issue batch calls = %d, want 2 (20 + 5)", len(snapshotsBetweenChunks))
	}
	if got := snapshotsBetweenChunks[0].Progress; got != (snapshot.Progress{Phase: snapshot.PhaseReading, Done: 0, Total: 25}) {
		t.Errorf("chunk 1 start progress = %+v, want reading 0/25", got)
	}
	if got := snapshotsBetweenChunks[1].Progress; got != (snapshot.Progress{Phase: snapshot.PhaseReading, Done: 20, Total: 25}) {
		t.Errorf("chunk 2 start progress = %+v, want reading 20/25 (including errored repo)", got)
	}
	if diff := versionsAtIssueCall[1] - versionsAtIssueCall[0]; diff != 1 {
		t.Errorf("version bump across chunk 1 = %d, want 1", diff)
	}
	completedInChunk1 := 0
	stillRefreshing := 0
	for _, f := range snapshotsBetweenChunks[1].Flows {
		if !f.Refreshing && !f.Unread {
			completedInChunk1++
		} else if f.Refreshing && f.Unread {
			stillRefreshing++
		}
	}
	if completedInChunk1 != 20 || stillRefreshing != 5 {
		t.Errorf("after chunk 1: completed=%d stillRefreshing=%d, want 20 and 5", completedInChunk1, stillRefreshing)
	}
	final := p.Snapshot()
	if final.Progress != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
		t.Errorf("final progress = %+v, want idle 0/0", final.Progress)
	}
	erroredFound := false
	for _, f := range final.Flows {
		if f.Repository == "acme/repo-02" {
			erroredFound = true
			if f.ReadError == "" || f.Refreshing || f.Unread {
				t.Errorf("errored flow = %+v, want readError set and refreshing/unread false", f)
			}
		}
	}
	if !erroredFound {
		t.Error("did not find acme/repo-02 in final flows")
	}
}

func TestPollProgressTotalExcludesSkippedAndUnchangedProbedRepos(t *testing.T) {
	clk := &fakeClock{now: t0}
	base := &fakeRunner{clock: clk, useMapSpec: true}
	p := New(Config{Runner: base, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())

	// Second poll runs immediately: acme/api is settled & skipped, octocat/tools is probed & unchanged.
	var seen []snapshot.Progress
	pr := &progressRunner{
		base: base,
		onPhase: func(phase string) {
			if phase == "issues" {
				seen = append(seen, p.Snapshot().Progress)
			}
		},
	}
	p.cfg.Runner = pr
	p.poll(context.Background())

	if len(seen) != 0 {
		t.Fatalf("unexpected issue reads when all repos skipped/unchanged: %+v", seen)
	}
	if got := p.Snapshot().Progress; got != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
		t.Errorf("progress = %+v, want idle 0/0", got)
	}

	// Mark probe changed: only unsettled octocat/tools (2 flows) should be counted, excluding settled acme/api (1 flow).
	base.probeChanged = true
	p.poll(context.Background())

	if len(seen) != 1 || seen[0] != (snapshot.Progress{Phase: snapshot.PhaseReading, Done: 0, Total: 2}) {
		t.Errorf("progress on changed probe = %+v, want [reading 0/2]", seen)
	}
}

func TestPollEarlyReturnErrorsResetProgressToIdle(t *testing.T) {
	t.Run("owners error", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		p := New(Config{
			Runner:   &progressRunner{base: &fakeRunner{clock: clk}, failOwners: errors.New("owners boom")},
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait:     clk.Wait,
		})
		p.poll(context.Background())
		if got := p.Snapshot().Progress; got != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
			t.Errorf("progress after owners error = %+v, want idle 0/0", got)
		}
	})

	t.Run("discovery error", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		p := New(Config{
			Runner:   &progressRunner{base: &fakeRunner{clock: clk}, failDiscovery: errors.New("discovery boom")},
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait:     clk.Wait,
		})
		p.poll(context.Background())
		if got := p.Snapshot().Progress; got != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
			t.Errorf("progress after discovery error = %+v, want idle 0/0", got)
		}
	})

	t.Run("probe rate-limit error", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		base := &fakeRunner{clock: clk}
		p := New(Config{Runner: base, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
		p.poll(context.Background())

		p.cfg.Runner = &progressRunner{
			base:      base,
			failProbe: errors.New("gh api graphql: API rate limit exceeded"),
		}
		if !p.poll(context.Background()) {
			t.Fatal("poll() = false, want rate-limited poll")
		}
		if got := p.Snapshot().Progress; got != (snapshot.Progress{Phase: snapshot.PhaseIdle}) {
			t.Errorf("progress after probe rate limit = %+v, want idle 0/0", got)
		}
		if !p.gateClosed() {
			t.Error("gateClosed() = false, want gate closed")
		}
	})
}

type syncClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *syncClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *syncClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type countingRunner struct {
	base  ghrunner.Runner
	polls atomic.Int32
	onOrg func()
}

func (r *countingRunner) Run(ctx context.Context, args ...string) (ghrunner.Result, error) {
	if len(args) >= 2 && args[0] == "api" && args[1] != "graphql" && args[1] != "rate_limit" {
		if r.onOrg != nil {
			r.onOrg()
		}
	}
	if len(args) >= 2 && args[0] == "api" && args[1] == "graphql" {
		if graphqlPhase(graphqlVars(args)["query"]) == "discovery" {
			r.polls.Add(1)
		}
	}
	return r.base.Run(ctx, args...)
}

func waitUntil(t *testing.T, label string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", label)
}

func TestRunPausesAfterIdleTimeoutAndMakesNoGitHubCalls(t *testing.T) {
	clk := &syncClock{now: t0}
	runner := &countingRunner{base: &fakeRunner{}}
	waits := make(chan time.Duration, 16)
	releaseWait := make(chan struct{}, 16)
	p := New(Config{
		Runner:   runner,
		Login:    "octocat",
		Interval: 60 * time.Second,
		Now:      clk.Now,
		Wait: func(ctx context.Context, d time.Duration) bool {
			waits <- d
			select {
			case <-ctx.Done():
				return false
			case <-releaseWait:
				clk.Advance(d)
				return true
			}
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	var versionBeforePause int
	for i := 0; i < 5; i++ {
		d := <-waits
		if d != 60*time.Second {
			t.Fatalf("wait %d = %v, want 60s", i, d)
		}
		versionBeforePause = p.Snapshot().Version
		releaseWait <- struct{}{}
	}

	waitUntil(t, "poller paused", func() bool { return p.Snapshot().Paused })
	snap := p.Snapshot()
	if snap.Version <= versionBeforePause {
		t.Errorf("paused version = %d, want > %d", snap.Version, versionBeforePause)
	}
	pollsAtPause := runner.polls.Load()
	if pollsAtPause != 5 {
		t.Errorf("polls at pause = %d, want 5", pollsAtPause)
	}

	// Advancing time further while paused must make zero additional GitHub calls.
	clk.Advance(30 * time.Minute)
	time.Sleep(20 * time.Millisecond)
	if got := runner.polls.Load(); got != pollsAtPause {
		t.Errorf("polls while paused = %d, want %d", got, pollsAtPause)
	}
	if !p.Snapshot().Paused {
		t.Error("poller unexpectedly cleared paused state without activity")
	}
}

func TestRunStaysActiveWhileSSEOpen(t *testing.T) {
	clk := &syncClock{now: t0}
	runner := &countingRunner{base: &fakeRunner{}}
	p := New(Config{
		Runner:   runner,
		Login:    "octocat",
		Interval: 60 * time.Second,
		Now:      clk.Now,
		Wait: func(ctx context.Context, d time.Duration) bool {
			clk.Advance(d)
			return ctx.Err() == nil
		},
	})
	_, unsub1 := p.Subscribe()
	_, unsub2 := p.Subscribe()
	defer unsub2()

	var waitCount atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	p.cfg.Wait = func(ctx context.Context, d time.Duration) bool {
		clk.Advance(d)
		n := waitCount.Add(1)
		if n == 6 {
			// Closing one of two streams keeps the poller active.
			unsub1()
		}
		if n == 12 {
			cancel()
		}
		return ctx.Err() == nil
	}
	p.Run(ctx)

	if p.Snapshot().Paused {
		t.Error("poller paused while at least one SSE stream remained open")
	}
	if got := runner.polls.Load(); got != 12 {
		t.Errorf("polls = %d, want 12", got)
	}
}

func TestSSEDisconnectStartsIdleTimerFromDisconnectTime(t *testing.T) {
	clk := &syncClock{now: t0}
	runner := &countingRunner{base: &fakeRunner{}}
	waits := make(chan time.Duration, 32)
	releaseWait := make(chan struct{}, 32)
	p := New(Config{
		Runner:   runner,
		Login:    "octocat",
		Interval: 60 * time.Second,
		Now:      clk.Now,
		Wait: func(ctx context.Context, d time.Duration) bool {
			waits <- d
			select {
			case <-ctx.Done():
				return false
			case <-releaseWait:
				clk.Advance(d)
				return true
			}
		},
	})
	_, unsub := p.Subscribe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	// Stay active for 8 minutes while SSE is open.
	for i := 0; i < 8; i++ {
		<-waits
		if p.Snapshot().Paused {
			t.Fatalf("poller paused while SSE was open at minute %d", i)
		}
		releaseWait <- struct{}{}
	}
	<-waits
	disconnectAt := clk.Now()
	unsub()
	p.mu.Lock()
	gotLast := p.lastActivity
	p.mu.Unlock()
	if !gotLast.Equal(disconnectAt) {
		t.Fatalf("lastActivity after disconnect = %v, want %v", gotLast, disconnectAt)
	}

	// Still active at 4m59s after disconnect.
	clk.Advance(4*time.Minute + 59*time.Second)
	p.mu.Lock()
	stillActive := !p.isIdleLocked(clk.Now())
	p.mu.Unlock()
	if !stillActive {
		t.Error("isIdleLocked at 4m59s after disconnect = true, want false")
	}

	// Idle at 5m00s after disconnect.
	clk.Advance(time.Second)
	releaseWait <- struct{}{}
	waitUntil(t, "poller paused 5m after disconnect", func() bool { return p.Snapshot().Paused })
}

func TestRecordActivityAndSubscribeWakePausedPoller(t *testing.T) {
	t.Run("stale data wakes immediately via RecordActivity", func(t *testing.T) {
		clk := &syncClock{now: t0}
		runner := &countingRunner{base: &fakeRunner{}}
		waits := make(chan time.Duration, 16)
		releaseWait := make(chan struct{}, 16)
		p := New(Config{
			Runner:   runner,
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait: func(ctx context.Context, d time.Duration) bool {
				waits <- d
				select {
				case <-ctx.Done():
					return false
				case <-releaseWait:
					clk.Advance(d)
					return true
				}
			},
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()

		for i := 0; i < 5; i++ {
			<-waits
			releaseWait <- struct{}{}
		}
		waitUntil(t, "paused", func() bool { return p.Snapshot().Paused })
		pausedVer := p.Snapshot().Version
		pollsBefore := runner.polls.Load()

		clk.Advance(2 * time.Minute)
		p.RecordActivity()
		if p.Snapshot().Paused {
			t.Fatal("RecordActivity did not clear Paused immediately")
		}
		if p.Snapshot().Version <= pausedVer {
			t.Errorf("version after RecordActivity = %d, want > %d", p.Snapshot().Version, pausedVer)
		}
		waitUntil(t, "immediate poll after wake", func() bool { return runner.polls.Load() == pollsBefore+1 })
	})

	t.Run("stale data wakes immediately via Subscribe", func(t *testing.T) {
		clk := &syncClock{now: t0}
		runner := &countingRunner{base: &fakeRunner{}}
		waits := make(chan time.Duration, 16)
		releaseWait := make(chan struct{}, 16)
		p := New(Config{
			Runner:   runner,
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait: func(ctx context.Context, d time.Duration) bool {
				waits <- d
				select {
				case <-ctx.Done():
					return false
				case <-releaseWait:
					clk.Advance(d)
					return true
				}
			},
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()

		for i := 0; i < 5; i++ {
			<-waits
			releaseWait <- struct{}{}
		}
		waitUntil(t, "paused", func() bool { return p.Snapshot().Paused })
		pollsBefore := runner.polls.Load()

		clk.Advance(2 * time.Minute)
		ch, unsub := p.Subscribe()
		defer unsub()
		if p.Snapshot().Paused {
			t.Fatal("Subscribe did not clear Paused immediately")
		}
		select {
		case ev := <-ch:
			if ev.Paused {
				t.Errorf("wake event paused = true, want false")
			}
		case <-time.After(time.Second):
			t.Fatal("expected wake event on subscriber channel")
		}
		waitUntil(t, "immediate poll after Subscribe wake", func() bool { return runner.polls.Load() == pollsBefore+1 })
	})

	t.Run("nil PollCompletedAt wakes immediately", func(t *testing.T) {
		clk := &syncClock{now: t0}
		runner := &countingRunner{base: &fakeRunner{}}
		enteredWait := make(chan struct{}, 1)
		p := New(Config{
			Runner:   runner,
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait: func(ctx context.Context, _ time.Duration) bool {
				select {
				case enteredWait <- struct{}{}:
				default:
				}
				<-ctx.Done()
				return false
			},
		})
		p.mu.Lock()
		p.lastActivity = t0.Add(-idleTimeout)
		p.mu.Unlock()

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()

		waitUntil(t, "paused with nil PollCompletedAt", func() bool { return p.Snapshot().Paused })
		if got := runner.polls.Load(); got != 0 {
			t.Fatalf("polls before wake = %d, want 0", got)
		}
		if p.Snapshot().PollCompletedAt != nil {
			t.Fatalf("PollCompletedAt = %v, want nil", p.Snapshot().PollCompletedAt)
		}

		p.RecordActivity()
		waitUntil(t, "first poll after wake", func() bool { return runner.polls.Load() == 1 })
		<-enteredWait
	})

	t.Run("fresh data waits until NextPollAt instead of polling early", func(t *testing.T) {
		clk := &syncClock{now: t0}
		runner := &countingRunner{base: &fakeRunner{}}
		waits := make(chan time.Duration, 16)
		releaseWait := make(chan struct{}, 16)
		p := New(Config{
			Runner:   runner,
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait: func(ctx context.Context, d time.Duration) bool {
				waits <- d
				select {
				case <-ctx.Done():
					return false
				case <-releaseWait:
					clk.Advance(d)
					return true
				}
			},
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()

		for i := 0; i < 5; i++ {
			<-waits
			releaseWait <- struct{}{}
		}
		waitUntil(t, "paused", func() bool { return p.Snapshot().Paused })
		pollsBefore := runner.polls.Load()

		completed := clk.Now().Add(-30 * time.Second)
		nextPoll := clk.Now().Add(30 * time.Second)
		p.mu.Lock()
		p.snap.PollCompletedAt = &completed
		p.snap.NextPollAt = &nextPoll
		p.mu.Unlock()

		p.RecordActivity()
		if p.Snapshot().Paused {
			t.Fatal("RecordActivity did not clear Paused")
		}
		select {
		case gotWait := <-waits:
			if gotWait != 30*time.Second {
				t.Errorf("fresh-wake wait = %v, want 30s until NextPollAt", gotWait)
			}
		case <-time.After(time.Second):
			t.Fatal("expected poller to wait until NextPollAt for fresh data")
		}
		if got := runner.polls.Load(); got != pollsBefore {
			t.Fatalf("polled early while data was fresh: polls = %d, want %d", got, pollsBefore)
		}

		releaseWait <- struct{}{}
		waitUntil(t, "poll after NextPollAt elapses", func() bool { return runner.polls.Load() == pollsBefore+1 })
	})
}

func TestManualRefreshOverviewForcesImmediatePoll(t *testing.T) {
	t.Run("wakes paused poller even when data is fresh", func(t *testing.T) {
		clk := &syncClock{now: t0}
		runner := &countingRunner{base: &fakeRunner{}}
		waits := make(chan time.Duration, 16)
		releaseWait := make(chan struct{}, 16)
		p := New(Config{
			Runner:   runner,
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait: func(ctx context.Context, d time.Duration) bool {
				waits <- d
				select {
				case <-ctx.Done():
					return false
				case <-releaseWait:
					clk.Advance(d)
					return true
				}
			},
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()

		for i := 0; i < 5; i++ {
			<-waits
			releaseWait <- struct{}{}
		}
		waitUntil(t, "paused", func() bool { return p.Snapshot().Paused })
		pollsBefore := runner.polls.Load()

		completed := clk.Now().Add(-10 * time.Second)
		nextPoll := clk.Now().Add(50 * time.Second)
		p.mu.Lock()
		p.snap.PollCompletedAt = &completed
		p.snap.NextPollAt = &nextPoll
		p.mu.Unlock()

		res := p.ManualRefresh("overview", "", "")
		if !res.Found || res.RateLimited {
			t.Fatalf("ManualRefresh(overview) = %+v, want Found=true RateLimited=false", res)
		}
		if p.Snapshot().Paused {
			t.Fatal("ManualRefresh(overview) did not clear Paused")
		}
		waitUntil(t, "forced poll while paused and fresh", func() bool { return runner.polls.Load() == pollsBefore+1 })
	})

	t.Run("interrupts inter-poll wait when data is fresh", func(t *testing.T) {
		clk := &syncClock{now: t0}
		runner := &countingRunner{base: &fakeRunner{}}
		waits := make(chan time.Duration, 16)
		p := New(Config{
			Runner:   runner,
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait: func(ctx context.Context, d time.Duration) bool {
				waits <- d
				<-ctx.Done()
				return false
			},
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()

		<-waits
		pollsBefore := runner.polls.Load()

		res := p.ManualRefresh("overview", "", "")
		if !res.Found || res.RateLimited {
			t.Fatalf("ManualRefresh(overview) = %+v, want Found=true RateLimited=false", res)
		}
		waitUntil(t, "forced poll during inter-poll wait", func() bool { return runner.polls.Load() == pollsBefore+1 })
	})
}

func TestManualRefreshRepoAndFlowBypassFreshnessAndSettledSkipping(t *testing.T) {
	initialIssues := `[
		{"number": 1, "title": "[alpha] Spec", "url": "https://github.com/acme/app/issues/1", "body": "## Source\n- **Branch**: feat/alpha\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 2, "title": "[done] Spec", "url": "https://github.com/acme/app/issues/2", "body": "## Source\n- **Branch**: feat/done\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`
	updatedIssues := `[
		{"number": 1, "title": "[alpha] Spec", "url": "https://github.com/acme/app/issues/1", "body": "## Source\n- **Branch**: feat/alpha\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "CLOSED", "stateReason": "NOT_PLANNED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 2, "title": "[done] Spec", "url": "https://github.com/acme/app/issues/2", "body": "## Source\n- **Branch**: feat/done\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "CLOSED", "stateReason": "NOT_PLANNED", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`

	t.Run("flow scope forces only targeted settled flow within 60s", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		r := &mixedRepoRunner{issues: initialIssues, prs: "[]"}
		p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
		p.poll(context.Background())

		r.mu.Lock()
		r.issues = updatedIssues
		r.specNums = nil
		r.prBranches = nil
		r.phase1Calls = 0
		r.mu.Unlock()

		// Only 1 second elapsed (well inside scopedMaxAge=60s).
		clk.now = clk.now.Add(time.Second)
		res := p.ManualRefresh("flow", "acme/app", "alpha")
		if !res.Found || res.RateLimited {
			t.Fatalf("ManualRefresh(flow) = %+v, want Found=true RateLimited=false", res)
		}
		p.wg.Wait()

		r.mu.Lock()
		phase1Calls := r.phase1Calls
		specNums := append([]int(nil), r.specNums...)
		r.mu.Unlock()
		if phase1Calls != 1 {
			t.Fatalf("Phase 1 calls = %d, want 1", phase1Calls)
		}
		sawAlpha := false
		for _, num := range specNums {
			if num == 1 {
				sawAlpha = true
			}
			if num == 2 {
				t.Errorf("untargeted settled sibling spec 2 was reread: specNums=%v", specNums)
			}
		}
		if !sawAlpha {
			t.Errorf("targeted settled spec 1 was not reread: specNums=%v", specNums)
		}
		if got := findFlow(t, p.Snapshot(), "acme/app/alpha").SpecStateReason; got != "NOT_PLANNED" {
			t.Errorf("alpha SpecStateReason = %q, want NOT_PLANNED", got)
		}
		if got := findFlow(t, p.Snapshot(), "acme/app/done").SpecStateReason; got != "COMPLETED" {
			t.Errorf("done SpecStateReason = %q, want preserved COMPLETED", got)
		}
	})

	t.Run("repo scope forces all settled flows within 60s", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		r := &mixedRepoRunner{issues: initialIssues, prs: "[]"}
		p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
		p.poll(context.Background())

		r.mu.Lock()
		r.issues = updatedIssues
		r.specNums = nil
		r.prBranches = nil
		r.phase1Calls = 0
		r.mu.Unlock()

		clk.now = clk.now.Add(time.Second)
		res := p.ManualRefresh("repo", "acme/app", "")
		if !res.Found || res.RateLimited {
			t.Fatalf("ManualRefresh(repo) = %+v, want Found=true RateLimited=false", res)
		}
		p.wg.Wait()

		if got := findFlow(t, p.Snapshot(), "acme/app/alpha").SpecStateReason; got != "NOT_PLANNED" {
			t.Errorf("alpha SpecStateReason = %q, want NOT_PLANNED", got)
		}
		if got := findFlow(t, p.Snapshot(), "acme/app/done").SpecStateReason; got != "NOT_PLANNED" {
			t.Errorf("done SpecStateReason = %q, want NOT_PLANNED", got)
		}
	})
}

func TestManualRefreshUnknownTargetRateLimitAndInflightDedup(t *testing.T) {
	t.Run("unknown target returns Found false when ready", func(t *testing.T) {
		p, _, _, _ := newRepoFixture(t)
		if res := p.ManualRefresh("repo", "acme/missing", ""); res.Found {
			t.Errorf("ManualRefresh(missing repo) = %+v, want Found=false", res)
		}
		if res := p.ManualRefresh("flow", "acme/api", "missing"); res.Found {
			t.Errorf("ManualRefresh(missing flow) = %+v, want Found=false", res)
		}
	})

	t.Run("unknown target returns Found true when pending", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		p := New(Config{Runner: &fakeRunner{}, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
		if res := p.ManualRefresh("repo", "acme/api", ""); !res.Found || res.RateLimited {
			t.Errorf("ManualRefresh(pending repo) = %+v, want Found=true RateLimited=false", res)
		}
		if res := p.ManualRefresh("flow", "acme/api", "flow-a"); !res.Found || res.RateLimited {
			t.Errorf("ManualRefresh(pending flow) = %+v, want Found=true RateLimited=false", res)
		}
	})

	t.Run("rate-limit gate returns RateLimited and RetryAt", func(t *testing.T) {
		p, rl, clk, _ := newRepoFixture(t)
		retryAt := clk.Now().Add(45 * time.Second)
		p.mu.Lock()
		p.retryAt = retryAt
		p.mu.Unlock()

		for _, tc := range []struct {
			scope, repo, slug string
		}{
			{"overview", "", ""},
			{"repo", "acme/api", ""},
			{"flow", "acme/api", "flow-a"},
		} {
			res := p.ManualRefresh(tc.scope, tc.repo, tc.slug)
			if !res.Found || !res.RateLimited || !res.RetryAt.Equal(retryAt) {
				t.Errorf("ManualRefresh(%s) = %+v, want Found=true RateLimited=true RetryAt=%v", tc.scope, res, retryAt)
			}
		}
		if n := rl.allCalls(); n != 0 {
			t.Errorf("calls while rate-limited = %d, want 0", n)
		}
	})

	t.Run("inflight dedup skips starting duplicate forced read", func(t *testing.T) {
		clk := &syncClock{now: t0}
		rl := newReadLogRunner(&fakeRunner{})
		p := New(Config{Runner: rl, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now})
		p.poll(context.Background())
		rl.reset()

		rl.mu.Lock()
		rl.holdRepo = "acme/api"
		rl.started = make(chan struct{}, 4)
		rl.gate = make(chan struct{})
		rl.mu.Unlock()

		if res := p.ManualRefresh("repo", "acme/api", ""); !res.Found || res.RateLimited {
			t.Fatalf("first ManualRefresh = %+v, want Found=true RateLimited=false", res)
		}
		<-rl.started

		if res := p.ManualRefresh("flow", "acme/api", "flow-a"); !res.Found || res.RateLimited {
			t.Fatalf("second ManualRefresh = %+v, want Found=true RateLimited=false", res)
		}
		close(rl.gate)
		p.wg.Wait()

		if got := rl.count("acme/api"); got != 1 {
			t.Errorf("acme/api read count = %d, want 1 (inflight dedup)", got)
		}
	})
}

func TestReadReposMarksCachedFlowsRefreshing(t *testing.T) {
	t.Run("cached poll sets refreshing with version bump, keeps scoped callers consistent, and clears on completion", func(t *testing.T) {
		clk := &syncClock{now: t0}
		fr := &fakeRunner{probeChanged: true}
		rl := newReadLogRunner(fr)
		p := New(Config{Runner: rl, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now})
		p.poll(context.Background())
		rl.reset()

		events, unsub := p.Subscribe()
		defer unsub()

		rl.mu.Lock()
		rl.holdRepo = "acme/api"
		rl.started = make(chan struct{}, 1)
		rl.gate = make(chan struct{})
		rl.mu.Unlock()

		beforeVer := p.Snapshot().Version
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.poll(context.Background())
		}()

		<-rl.started
		mid := p.Snapshot()
		if mid.Version != beforeVer+4 {
			t.Errorf("mid-poll version = %d, want %d (owners, discovery, reading, refreshing)", mid.Version, beforeVer+4)
		}
		flowA := findFlow(t, mid, "acme/api/flow-a")
		if !flowA.Refreshing {
			t.Errorf("acme/api/flow-a refreshing = false while readRepos holds batch, want true")
		}
		if f := findFlow(t, mid, "octocat/tools/flow-b"); f.Refreshing {
			t.Errorf("octocat/tools/flow-b refreshing = true for settled skipped repo, want false")
		}
		repoDoc := snapshot.BuildRepo("acme/api", []snapshot.Flow{flowA}, mid)
		if len(repoDoc.Groups) == 0 || len(repoDoc.Groups[0].Flows) == 0 || !repoDoc.Groups[0].Flows[0].Refreshing {
			t.Errorf("BuildRepo(acme/api) refreshing card missing or false: doc=%+v", repoDoc)
		}
		flowDoc := snapshot.BuildFlow(flowA, mid)
		if !flowDoc.Refreshing {
			t.Errorf("BuildFlow(acme/api, flow-a) refreshing = false, want true")
		}
		select {
		case ev := <-events:
			if ev.Version != mid.Version {
				t.Errorf("broadcast event version = %d, want %d", ev.Version, mid.Version)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for refreshing broadcast event")
		}

		if !p.RefreshRepo(context.Background(), "acme/api") {
			t.Error("RefreshRepo(acme/api) = false while inflight, want true")
		}
		if !p.RefreshFlow(context.Background(), "acme/api", "flow-a") {
			t.Error("RefreshFlow(acme/api, flow-a) = false while inflight, want true")
		}
		if res := p.ManualRefresh("repo", "acme/api", ""); !res.Found || res.RateLimited {
			t.Errorf("ManualRefresh(repo, acme/api) = %+v while inflight, want Found=true RateLimited=false", res)
		}
		if f := findFlow(t, p.Snapshot(), "acme/api/flow-a"); !f.Refreshing {
			t.Error("acme/api/flow-a refreshing = false after scoped calls during inflight poll read, want true")
		}

		close(rl.gate)
		<-done

		if got := rl.count("acme/api"); got != 1 {
			t.Errorf("acme/api read count = %d, want 1", got)
		}
		after := p.Snapshot()
		if after.Version <= mid.Version {
			t.Errorf("final version = %d, want > %d", after.Version, mid.Version)
		}
		for _, f := range after.Flows {
			if f.Refreshing {
				t.Errorf("flow %s refreshing = true after poll finished, want false", f.Key)
			}
		}
	})

	t.Run("cold start emits no extra version bump for unread placeholders", func(t *testing.T) {
		clk := &syncClock{now: t0}
		rl := newReadLogRunner(&fakeRunner{})
		rl.holdRepo = "acme/api"
		rl.started = make(chan struct{}, 1)
		rl.gate = make(chan struct{})
		p := New(Config{Runner: rl, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now})

		beforeVer := p.Snapshot().Version
		done := make(chan struct{})
		go func() {
			defer close(done)
			p.poll(context.Background())
		}()

		<-rl.started
		mid := p.Snapshot()
		if mid.Version != beforeVer+3 {
			t.Errorf("cold-start mid-poll version = %d, want %d (no extra bump from readRepos)", mid.Version, beforeVer+3)
		}
		for _, f := range mid.Flows {
			if !f.Refreshing || !f.Unread {
				t.Errorf("cold-start flow %s = (refreshing=%v unread=%v), want (true, true)", f.Key, f.Refreshing, f.Unread)
			}
		}

		close(rl.gate)
		<-done

		after := p.Snapshot()
		if after.Version <= mid.Version {
			t.Errorf("cold-start final version = %d, want > %d", after.Version, mid.Version)
		}
		for _, f := range after.Flows {
			if f.Refreshing {
				t.Errorf("cold-start flow %s refreshing = true after poll finished, want false", f.Key)
			}
		}
	})

	for _, tc := range []struct {
		name   string
		err    error
		cancel bool
	}{
		{name: "error", err: errors.New("gh api graphql: boom")},
		{name: "rate limit", err: errors.New("gh api graphql: API rate limit exceeded")},
		{name: "cancel", cancel: true},
	} {
		t.Run("clears refreshing with version bump on "+tc.name, func(t *testing.T) {
			clk := &syncClock{now: t0}
			fr := &fakeRunner{}
			rl := newReadLogRunner(fr)
			p := New(Config{Runner: rl, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now})
			p.poll(context.Background())
			rl.reset()

			if tc.err != nil {
				fr.flowErrRepo = "acme/api"
				fr.flowErr = tc.err
				fr.rateLimitJSON = fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())
			}

			rl.mu.Lock()
			rl.holdRepo = "acme/api"
			rl.started = make(chan struct{}, 1)
			rl.gate = make(chan struct{})
			rl.mu.Unlock()

			events, unsub := p.Subscribe()
			defer unsub()

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			beforeVer := p.Snapshot().Version
			p.mu.Lock()
			keys := append([]discovery.Key(nil), p.found.Keys...)
			issues := p.found.Issues
			p.mu.Unlock()

			done := make(chan struct{})
			go func() {
				defer close(done)
				p.readRepos(ctx, keys, issues, map[string]bool{"acme/api": true})
			}()

			<-rl.started
			mid := p.Snapshot()
			if mid.Version != beforeVer+1 {
				t.Errorf("mid version = %d, want %d", mid.Version, beforeVer+1)
			}
			if f := findFlow(t, mid, "acme/api/flow-a"); !f.Refreshing {
				t.Errorf("acme/api/flow-a refreshing = false while readRepos holds batch, want true")
			}
			if f := findFlow(t, mid, "octocat/tools/flow-b"); f.Refreshing {
				t.Errorf("octocat/tools/flow-b refreshing = true for unselected repo, want false")
			}
			select {
			case ev := <-events:
				if ev.Version != mid.Version {
					t.Errorf("start event version = %d, want %d", ev.Version, mid.Version)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for refreshing-start event")
			}

			if tc.cancel {
				cancel()
			}
			close(rl.gate)
			<-done

			after := p.Snapshot()
			if after.Version <= mid.Version {
				t.Errorf("end version = %d, want > %d", after.Version, mid.Version)
			}
			if f := findFlow(t, after, "acme/api/flow-a"); f.Refreshing {
				t.Errorf("acme/api/flow-a refreshing = true after %s, want false", tc.name)
			}
			select {
			case ev := <-events:
				if ev.Version <= mid.Version {
					t.Errorf("end event version = %d, want > %d", ev.Version, mid.Version)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for refreshing-end event")
			}
		})
	}
}

func TestIssueToArtifactCopiesBlockersForTicketsAndBugs(t *testing.T) {
	iss := flow.Issue{
		Number:   42,
		Title:    "[flow-a] Bug: crash",
		URL:      "https://github.com/acme/api/issues/42",
		State:    "OPEN",
		Labels:   []string{"ship-it:bug", "ship-it:ticket"},
		Frontier: true,
		Blockers: []flow.Blocker{
			{Number: 12, Title: "Upstream", URL: "https://github.com/acme/api/issues/12", State: "OPEN"},
		},
	}
	wantBlockers := []snapshot.Blocker{
		{Number: 12, Title: "Upstream", URL: "https://github.com/acme/api/issues/12", State: "OPEN"},
	}

	bug := issueToArtifact(iss, snapshot.KindBug)
	if bug.Frontier {
		t.Errorf("bug.Frontier = true, want false")
	}
	if !reflect.DeepEqual(bug.Blockers, wantBlockers) {
		t.Errorf("bug.Blockers = %+v, want %+v", bug.Blockers, wantBlockers)
	}

	ticket := issueToArtifact(iss, snapshot.KindTicket)
	if !ticket.Frontier {
		t.Errorf("ticket.Frontier = false, want true")
	}
	if !reflect.DeepEqual(ticket.Blockers, wantBlockers) {
		t.Errorf("ticket.Blockers = %+v, want %+v", ticket.Blockers, wantBlockers)
	}

	spec := issueToArtifact(iss, snapshot.KindSpec)
	if spec.Frontier || len(spec.Blockers) != 0 {
		t.Errorf("spec artifact = %+v, want no frontier and no blockers", spec)
	}

	preparedRes := flow.Result{
		Tickets: []flow.Issue{iss},
		Bugs:    []flow.Issue{{Number: 42, Title: iss.Title, URL: iss.URL, State: iss.State, Labels: iss.Labels, Blockers: iss.Blockers}},
	}
	snapFlow := flowToSnapshot(discovery.Key{Repository: "acme/api", Slug: "flow-a"}, preparedRes)
	if len(snapFlow.Artifacts) != 2 {
		t.Fatalf("artifacts len = %d, want 2 (raw ticket and bug entries)", len(snapFlow.Artifacts))
	}
	if snapFlow.Artifacts[0].Kind != snapshot.KindTicket || !snapFlow.Artifacts[0].Frontier || !reflect.DeepEqual(snapFlow.Artifacts[0].Blockers, wantBlockers) {
		t.Errorf("ticket entry = %+v, want kind=ticket frontier=true blockers=%+v", snapFlow.Artifacts[0], wantBlockers)
	}
	if snapFlow.Artifacts[1].Kind != snapshot.KindBug || snapFlow.Artifacts[1].Frontier || !reflect.DeepEqual(snapFlow.Artifacts[1].Blockers, wantBlockers) {
		t.Errorf("bug entry = %+v, want kind=bug frontier=false blockers=%+v", snapFlow.Artifacts[1], wantBlockers)
	}
}

