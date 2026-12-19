package poller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

// readLogRunner records each batched GraphQL repository issue read, spec-body read, and PR read,
// and delegates to fakeRunner.
type readLogRunner struct {
	*fakeRunner
	mu        sync.Mutex
	reads     map[string]int
	specReads map[string]int
	prReads   map[string]int
	calls     int
	// holdRepo, when set, holds each Phase 1 read containing holdRepo until gate is closed.
	holdRepo string
	started  chan struct{}
	gate     chan struct{}
	// statusHold, when set, holds the next rate_limit status call until it is closed.
	statusHold    chan struct{}
	statusStarted chan struct{}
}

func newReadLogRunner(r *fakeRunner) *readLogRunner {
	return &readLogRunner{
		fakeRunner: r,
		reads:      map[string]int{},
		specReads:  map[string]int{},
		prReads:    map[string]int{},
	}
}

func (r *readLogRunner) Run(ctx context.Context, args ...string) (ghrunner.Result, error) {
	r.mu.Lock()
	r.calls++
	var hold chan struct{}
	if r.statusHold != nil && args[0] == "api" && args[1] == "rate_limit" {
		hold, r.statusHold = r.statusHold, nil
	}
	r.mu.Unlock()
	if hold != nil {
		r.statusStarted <- struct{}{}
		<-hold
	}
	if args[0] == "api" && args[1] == "graphql" {
		switch graphqlPhase(graphqlVars(args)["query"]) {
		case "issues":
			held := false
			r.mu.Lock()
			for _, a := range parseIssueAliases(args) {
				r.reads[a.repo]++
				if r.holdRepo != "" && a.repo == r.holdRepo {
					held = true
				}
			}
			r.mu.Unlock()
			if held {
				r.started <- struct{}{}
				<-r.gate
			}
		case "specs":
			r.mu.Lock()
			for _, a := range parseSpecAliases(args) {
				r.specReads[a.repo]++
			}
			r.mu.Unlock()
		case "prs":
			r.mu.Lock()
			for _, a := range parsePRAliases(args) {
				r.prReads[a.repo]++
			}
			r.mu.Unlock()
		}
	}
	return r.fakeRunner.Run(ctx, args...)
}

func (r *readLogRunner) count(repo string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads[repo]
}

func (r *readLogRunner) specCount(repo string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.specReads[repo]
}

func (r *readLogRunner) prCount(repo string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.prReads[repo]
}

func (r *readLogRunner) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.reads {
		n += c
	}
	return n
}

func (r *readLogRunner) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads = map[string]int{}
	r.specReads = map[string]int{}
	r.prReads = map[string]int{}
	r.calls = 0
}

// allCalls returns the number of gh calls of any kind since the last reset.
func (r *readLogRunner) allCalls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func newRepoFixture(t *testing.T) (*Poller, *readLogRunner, *fakeClock, *fakeRunner) {
	t.Helper()
	clk := &fakeClock{now: t0}
	fr := &fakeRunner{clock: clk}
	rl := newReadLogRunner(fr)
	p := New(Config{Runner: rl, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())
	rl.reset()
	return p, rl, clk, fr
}

func TestRefreshRepoUnknownRepoMakesNoCalls(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(2 * time.Minute)

	if p.RefreshRepo(context.Background(), "acme/missing") {
		t.Errorf("RefreshRepo(acme/missing) = true, want false for a repo with no discovered flow")
	}
	if n := rl.total(); n != 0 {
		t.Errorf("repo reads = %d, want 0", n)
	}
}

func TestRefreshRepoReadsOnlyItsOwnFlows(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)

	if !p.RefreshRepo(context.Background(), "acme/api") {
		t.Fatal("RefreshRepo(acme/api) = false, want true")
	}
	p.wg.Wait()
	if rl.count("acme/api") != 1 {
		t.Errorf("acme/api reads = %d, want 1", rl.count("acme/api"))
	}
	if n := rl.count("octocat/tools"); n != 0 {
		t.Errorf("octocat/tools reads = %d, want 0", n)
	}
}

func TestRefreshRepoReadsOnlyFlowsOlderThanSixtySeconds(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)

	clk.now = clk.now.Add(30 * time.Second)
	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()
	if n := rl.total(); n != 0 {
		t.Errorf("reads at 30s = %d, want 0 for a fresh cache entry", n)
	}

	clk.now = clk.now.Add(31 * time.Second)
	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()
	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("reads at 61s = %d, want 1 once the entry is older than 60s", n)
	}
}

func TestRefreshRepoPublishesReadErrorToSnapshot(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo = "acme/api"
	fr.flowErr = errors.New("gh api graphql: boom")

	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()

	for _, f := range p.Snapshot().Flows {
		if f.Key == "acme/api/flow-a" && !strings.Contains(f.ReadError, "boom") {
			t.Errorf("flow-a readError = %q, want the scoped read error", f.ReadError)
		}
	}
}

func TestConcurrentRepoRequestsShareOneReadPerRepo(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdRepo = "acme/api"
	rl.started = make(chan struct{}, 2)
	rl.gate = make(chan struct{})

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.RefreshRepo(context.Background(), "acme/api")
		}()
	}
	<-rl.started
	time.Sleep(50 * time.Millisecond)
	close(rl.gate)
	wg.Wait()
	p.wg.Wait()

	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("acme/api reads = %d, want 1 for two concurrent repo requests", n)
	}
}

func TestBackgroundPollAndRepoRequestShareOneRead(t *testing.T) {
	p, rl, clk, fr := newRepoFixture(t)
	fr.probeChanged = true
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdRepo = "acme/api"
	rl.started = make(chan struct{}, 2)
	rl.gate = make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		p.poll(context.Background())
	}()
	<-rl.started
	go func() {
		defer wg.Done()
		p.RefreshRepo(context.Background(), "acme/api")
	}()
	time.Sleep(50 * time.Millisecond)
	close(rl.gate)
	wg.Wait()
	p.wg.Wait()

	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("acme/api reads = %d, want 1 for an overlapping poll and repo request", n)
	}
}

func TestBackgroundPollAndFlowRequestShareOneRead(t *testing.T) {
	p, rl, clk, fr := newRepoFixture(t)
	fr.probeChanged = true
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdRepo = "acme/api"
	rl.started = make(chan struct{}, 2)
	rl.gate = make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		p.poll(context.Background())
	}()
	<-rl.started
	go func() {
		defer wg.Done()
		p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	}()
	time.Sleep(50 * time.Millisecond)
	close(rl.gate)
	wg.Wait()
	p.wg.Wait()

	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("acme/api reads = %d, want 1 for an overlapping poll and flow request", n)
	}
}

func TestConcurrentFlowRequestsShareOneRead(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdRepo = "acme/api"
	rl.started = make(chan struct{}, 2)
	rl.gate = make(chan struct{})

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.RefreshFlow(context.Background(), "acme/api", "flow-a")
		}()
	}
	<-rl.started
	time.Sleep(50 * time.Millisecond)
	close(rl.gate)
	wg.Wait()
	p.wg.Wait()

	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("acme/api reads = %d, want 1 for two concurrent flow requests", n)
	}
}

func TestRepoRateLimitClosesSharedGateUntilRetry(t *testing.T) {
	p, rl, clk, fr := newRepoFixture(t)
	fr.rateLimitJSON = fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo = "acme/api"
	fr.flowErr = errors.New("gh api graphql: API rate limit exceeded")

	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()

	got := p.Snapshot()
	wantRetry := t0.Add(10*time.Minute + time.Second)
	if got.BannerKind != snapshot.BannerRateLimit || got.NextPollAt == nil || !got.NextPollAt.Equal(wantRetry) {
		t.Fatalf("banner kind %q nextPollAt %v, want rate-limit banner and retry at %v", got.BannerKind, got.NextPollAt, wantRetry)
	}

	rl.reset()
	fr.flowErr = nil
	clk.now = clk.now.Add(time.Minute)
	p.poll(context.Background())
	p.RefreshRepo(context.Background(), "octocat")
	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()
	if n := rl.allCalls(); n != 0 {
		t.Errorf("gh calls during the closed gate = %d, want 0", n)
	}
	if got := p.Snapshot(); len(got.Flows) != 2 || got.BannerKind != snapshot.BannerRateLimit {
		t.Errorf("closed-gate request: flows = %d banner kind %q, want last data with the rate-limit banner", len(got.Flows), got.BannerKind)
	}
	if p.Snapshot().BannerKind != snapshot.BannerRateLimit {
		t.Errorf("banner cleared before retry time")
	}
}

func TestRateLimitStatusCallStartsNoRead(t *testing.T) {
	p, rl, clk, fr := newRepoFixture(t)
	fr.rateLimitJSON = fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo = "acme/api"
	fr.flowErr = errors.New("gh api graphql: API rate limit exceeded")
	hold := make(chan struct{})
	rl.statusHold = hold
	rl.statusStarted = make(chan struct{}, 1)

	p.RefreshRepo(context.Background(), "acme/api")
	<-rl.statusStarted
	before := rl.allCalls()

	p.RefreshRepo(context.Background(), "acme/api")
	p.poll(context.Background())
	if n := rl.allCalls() - before; n != 0 {
		t.Errorf("gh calls started while the rate_limit status call ran = %d, want 0", n)
	}
	close(hold)
	p.wg.Wait()
}

func TestReadCycleAfterRetryClearsRateLimitBannerOnly(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	fr.rateLimitJSON = fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo = "acme/api"
	fr.flowErr = errors.New("gh api graphql: API rate limit exceeded")
	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()

	fr.flowErr = nil
	clk.now = t0.Add(10*time.Minute + time.Second)
	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()

	if got := p.Snapshot(); got.Banner != "" || got.BannerKind != "" {
		t.Errorf("banner = %q kind %q, want the rate-limit banner cleared", got.Banner, got.BannerKind)
	}
}

func TestReadCycleLeavesDiscoveryErrorBannerUnchanged(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	fr.searchErr = errors.New("gh api graphql: network down")
	p.poll(context.Background())
	banner := p.Snapshot().Banner
	fr.searchErr = nil

	clk.now = clk.now.Add(61 * time.Second)
	p.RefreshRepo(context.Background(), "acme/api")
	p.wg.Wait()

	if got := p.Snapshot(); got.Banner != banner || got.BannerKind != "" {
		t.Errorf("banner = %q kind %q, want the discovery error %q kept", got.Banner, got.BannerKind, banner)
	}
}

func TestRefreshRepoSkipsSettledFlowWithUnchangedDiscovery(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)

	var settled bool
	for _, f := range p.Snapshot().Flows {
		if f.Key == "octocat/tools/flow-b" {
			settled = f.Stage != nil && *f.Stage == stage.MergedClosed && (f.PullRequest == nil || !strings.EqualFold(f.PullRequest.State, "OPEN"))
		}
	}
	if !settled {
		t.Fatal("precondition: octocat/tools/flow-b must be a settled flow")
	}

	p.RefreshRepo(context.Background(), "octocat/tools")
	p.wg.Wait()
	if n := rl.count("octocat/tools"); n != 0 {
		t.Errorf("settled repo reads = %d, want 0 while discovery is unchanged", n)
	}
}

func TestRefreshFlowUnknownFlowMakesNoCalls(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(2 * time.Minute)

	if p.RefreshFlow(context.Background(), "acme/api", "missing") {
		t.Errorf("RefreshFlow(acme/api, missing) = true, want false for a flow with no discovered key")
	}
	if n := rl.total(); n != 0 {
		t.Errorf("repo reads = %d, want 0", n)
	}
}

func TestRefreshFlowReadsOnlyItsOwnRepo(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)

	if !p.RefreshFlow(context.Background(), "acme/api", "flow-a") {
		t.Fatal("RefreshFlow(acme/api, flow-a) = false, want true")
	}
	p.wg.Wait()
	if n := rl.total(); n != 1 {
		t.Errorf("repo reads = %d, want 1", n)
	}
	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("acme/api reads = %d, want 1", n)
	}
}

func TestRefreshFlowReadsOnlyFlowsOlderThanSixtySeconds(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)

	clk.now = clk.now.Add(30 * time.Second)
	p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	p.wg.Wait()
	if n := rl.total(); n != 0 {
		t.Errorf("reads at 30s = %d, want 0 for a fresh cache entry", n)
	}

	clk.now = clk.now.Add(31 * time.Second)
	p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	p.wg.Wait()
	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("reads at 61s = %d, want 1 once the entry is older than 60s", n)
	}
}

func TestRefreshFlowPublishesReadErrorToSnapshot(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo = "acme/api"
	fr.flowErr = errors.New("gh api graphql: boom")

	p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	p.wg.Wait()

	for _, f := range p.Snapshot().Flows {
		if f.Key == "acme/api/flow-a" && !strings.Contains(f.ReadError, "boom") {
			t.Errorf("flow-a readError = %q, want the scoped read error", f.ReadError)
		}
	}
}

func TestFlowRequestAndRepoRequestShareOneRead(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdRepo = "acme/api"
	rl.started = make(chan struct{}, 2)
	rl.gate = make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	}()
	<-rl.started
	go func() {
		defer wg.Done()
		p.RefreshRepo(context.Background(), "acme/api")
	}()
	time.Sleep(50 * time.Millisecond)
	close(rl.gate)
	wg.Wait()
	p.wg.Wait()

	if n := rl.count("acme/api"); n != 1 {
		t.Errorf("acme/api reads = %d, want 1 for an overlapping flow and repo request", n)
	}
}

func TestRefreshFlowMakesNoCallWhileGateIsClosed(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	p.mu.Lock()
	p.retryAt = clk.now.Add(10 * time.Minute)
	p.mu.Unlock()

	p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	p.wg.Wait()
	if n := rl.allCalls(); n != 0 {
		t.Errorf("gh calls while the gate is closed = %d, want 0", n)
	}
}

type mixedRepoRunner struct {
	mu           sync.Mutex
	issues       string
	prs          string
	specNums     []int
	prBranches   []string
	phase1Calls  int
}

func (m *mixedRepoRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	if args[0] != "api" {
		return ghrunner.Result{}, errors.New("unexpected gh command")
	}
	if args[1] != "graphql" {
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	}
	switch graphqlPhase(graphqlVars(args)["query"]) {
	case "discovery":
		items := []searchFixtureItem{
			makeSearchItem("acme/app", 1, "[alpha] Map", "OPEN", "2026-01-01T00:00:00Z"),
			makeSearchItem("acme/app", 2, "[beta] Map", "OPEN", "2026-01-01T00:00:00Z"),
			makeSearchItem("acme/app", 3, "[done] Spec", "CLOSED", "2026-01-01T00:00:00Z"),
		}
		return ghrunner.Result{Stdout: mustMarshalGraphQLSearch(items[:2], items[2:])}, nil
	case "issues":
		m.mu.Lock()
		m.phase1Calls++
		raw := m.issues
		m.mu.Unlock()
		return respondIssuesBatch(parseIssueAliases(args), func(string) ([]byte, *ghrunner.GraphQLError, error) {
			return []byte(raw), nil, nil
		})
	case "specs":
		m.mu.Lock()
		for _, a := range parseSpecAliases(args) {
			m.specNums = append(m.specNums, a.specNum)
		}
		raw := m.issues
		m.mu.Unlock()
		return respondSpecsBatch(parseSpecAliases(args), func(string) ([]byte, error) {
			return []byte(raw), nil
		})
	case "prs":
		m.mu.Lock()
		for _, a := range parsePRAliases(args) {
			m.prBranches = append(m.prBranches, a.branch)
		}
		raw := m.prs
		m.mu.Unlock()
		return respondPRsBatch(parsePRAliases(args), func(string, string) ([]byte, error) {
			return []byte(raw), nil
		})
	}
	return ghrunner.Result{}, errors.New("unexpected graphql query")
}

func TestRefreshFlowUpdatesNonSettledSiblingAndSkipsUnchangedSettled(t *testing.T) {
	initialIssues := `[
		{"number": 1, "title": "[alpha] Map", "url": "https://github.com/acme/app/issues/1", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 11, "title": "[alpha] Spec", "url": "https://github.com/acme/app/issues/11", "body": "## Source\n- **Branch**: feat/alpha\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 2, "title": "[beta] Map", "url": "https://github.com/acme/app/issues/2", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 12, "title": "[beta] Spec", "url": "https://github.com/acme/app/issues/12", "body": "## Source\n- **Branch**: feat/beta\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 22, "title": "[beta] Ticket: work", "url": "https://github.com/acme/app/issues/22", "body": "", "labels": [{"name": "ship-it:ticket"}, {"name": "ship-it:validated"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 3, "title": "[done] Spec", "url": "https://github.com/acme/app/issues/3", "body": "## Source\n- **Branch**: feat/done\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`
	updatedIssues := `[
		{"number": 1, "title": "[alpha] Map", "url": "https://github.com/acme/app/issues/1", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 11, "title": "[alpha] Spec", "url": "https://github.com/acme/app/issues/11", "body": "## Source\n- **Branch**: feat/alpha\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 2, "title": "[beta] Map", "url": "https://github.com/acme/app/issues/2", "body": "", "labels": [{"name": "ship-it:map"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 12, "title": "[beta] Spec", "url": "https://github.com/acme/app/issues/12", "body": "## Source\n- **Branch**: feat/beta\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "OPEN", "stateReason": "", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 22, "title": "[beta] Ticket: work", "url": "https://github.com/acme/app/issues/22", "body": "", "labels": [{"name": "ship-it:ticket"}, {"name": "ship-it:validated"}], "state": "CLOSED", "stateReason": "COMPLETED", "blockedBy": {"nodes": [], "totalCount": 0}},
		{"number": 3, "title": "[done] Spec", "url": "https://github.com/acme/app/issues/3", "body": "## Source\n- **Branch**: feat/done\n", "labels": [{"name": "ship-it:spec"}, {"name": "ship-it:validated"}, {"name": "ship-it:reviewed"}], "state": "CLOSED", "stateReason": "NOT_PLANNED", "blockedBy": {"nodes": [], "totalCount": 0}}
	]`
	clk := &fakeClock{now: t0}
	r := &mixedRepoRunner{issues: initialIssues, prs: "[]"}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})
	p.poll(context.Background())

	doneBefore := findFlow(t, p.Snapshot(), "acme/app/done")
	if doneBefore.Stage == nil || *doneBefore.Stage != stage.MergedClosed {
		t.Fatalf("precondition: done stage = %v, want %q", doneBefore.Stage, stage.MergedClosed)
	}

	r.mu.Lock()
	r.issues = updatedIssues
	r.specNums = nil
	r.prBranches = nil
	r.phase1Calls = 0
	r.mu.Unlock()

	clk.now = clk.now.Add(61 * time.Second)
	if !p.RefreshFlow(context.Background(), "acme/app", "alpha") {
		t.Fatal("RefreshFlow(acme/app, alpha) = false, want true")
	}
	p.wg.Wait()

	r.mu.Lock()
	phase1Calls := r.phase1Calls
	specNums := append([]int(nil), r.specNums...)
	prBranches := append([]string(nil), r.prBranches...)
	r.mu.Unlock()

	if phase1Calls != 1 {
		t.Errorf("Phase 1 calls = %d, want 1", phase1Calls)
	}
	for _, num := range specNums {
		if num == 3 {
			t.Errorf("settled spec 3 was fetched during RefreshFlow: specNums=%v", specNums)
		}
	}
	for _, br := range prBranches {
		if br == "feat/done" {
			t.Errorf("settled branch feat/done was fetched during RefreshFlow: prBranches=%v", prBranches)
		}
	}

	snap := p.Snapshot()
	beta := findFlow(t, snap, "acme/app/beta")
	if beta.Stage == nil || *beta.Stage != stage.Review {
		gotStage := "<nil>"
		if beta.Stage != nil {
			gotStage = *beta.Stage
		}
		t.Errorf("sibling non-settled beta stage = %q, want %q", gotStage, stage.Review)
	}
	doneAfter := findFlow(t, snap, "acme/app/done")
	if doneAfter.SpecStateReason != "COMPLETED" {
		t.Errorf("settled done specStateReason = %q, want preserved %q", doneAfter.SpecStateReason, "COMPLETED")
	}
}

func TestRefreshRepoReturnsImmediatelyAndFlipsRefreshingWithVersionBumps(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdRepo = "acme/api"
	rl.started = make(chan struct{}, 1)
	rl.gate = make(chan struct{})

	events, unsub := p.Subscribe()
	defer unsub()
	beforeSnap := p.Snapshot()
	beforeVer := beforeSnap.Version

	start := time.Now()
	if !p.RefreshRepo(context.Background(), "acme/api") {
		t.Fatal("RefreshRepo(acme/api) = false, want true")
	}
	if elapsed := time.Since(start); elapsed >= 100*time.Millisecond {
		t.Fatalf("RefreshRepo blocked for %v, want immediate return", elapsed)
	}

	var startEv snapshot.Event
	select {
	case startEv = <-events:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for refreshing-start event")
	}
	if startEv.Version <= beforeVer {
		t.Fatalf("start event version = %d, want > %d", startEv.Version, beforeVer)
	}
	startedSnap := p.Snapshot()
	if f := findFlow(t, startedSnap, "acme/api/flow-a"); !f.Refreshing {
		t.Errorf("acme/api/flow-a refreshing = false while read is in flight, want true")
	}
	if f := findFlow(t, startedSnap, "octocat/tools/flow-b"); f.Refreshing {
		t.Errorf("octocat/tools/flow-b refreshing = true, want false for unrelated repo")
	}
	// Earlier snapshot slice must remain untouched by setRepoRefreshingLocked.
	if f := findFlow(t, beforeSnap, "acme/api/flow-a"); f.Refreshing {
		t.Errorf("previous snapshot flow-a was mutated to refreshing=true")
	}

	<-rl.started
	close(rl.gate)
	p.wg.Wait()

	var endEv snapshot.Event
	select {
	case endEv = <-events:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for refreshing-end event")
	}
	if endEv.Version <= startEv.Version {
		t.Fatalf("end event version = %d, want > %d", endEv.Version, startEv.Version)
	}
	if f := findFlow(t, p.Snapshot(), "acme/api/flow-a"); f.Refreshing {
		t.Errorf("acme/api/flow-a refreshing = true after batch finished, want false")
	}
}

func TestRefreshRepoClearsRefreshingOnErrorRateLimitAndShutdown(t *testing.T) {
	t.Run("non-rate-limit error", func(t *testing.T) {
		p, _, clk, fr := newRepoFixture(t)
		events, unsub := p.Subscribe()
		defer unsub()

		clk.now = clk.now.Add(61 * time.Second)
		fr.flowErrRepo = "acme/api"
		fr.flowErr = errors.New("gh api graphql: boom")
		before := p.Snapshot().Version

		p.RefreshRepo(context.Background(), "acme/api")
		startVer := (<-events).Version
		if startVer <= before {
			t.Fatalf("start version = %d, want > %d", startVer, before)
		}
		p.wg.Wait()
		endSnap := p.Snapshot()
		if endSnap.Version <= startVer {
			t.Errorf("end version = %d, want > %d", endSnap.Version, startVer)
		}
		if f := findFlow(t, endSnap, "acme/api/flow-a"); f.Refreshing {
			t.Errorf("flow-a refreshing = true after error, want false")
		}
	})

	t.Run("rate-limit error", func(t *testing.T) {
		p, _, clk, fr := newRepoFixture(t)
		events, unsub := p.Subscribe()
		defer unsub()

		fr.rateLimitJSON = fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())
		clk.now = clk.now.Add(61 * time.Second)
		fr.flowErrRepo = "acme/api"
		fr.flowErr = errors.New("gh api graphql: API rate limit exceeded")
		before := p.Snapshot().Version

		p.RefreshRepo(context.Background(), "acme/api")
		startVer := (<-events).Version
		if startVer <= before {
			t.Fatalf("start version = %d, want > %d", startVer, before)
		}
		p.wg.Wait()
		endSnap := p.Snapshot()
		if endSnap.Version <= startVer {
			t.Errorf("end version = %d, want > %d", endSnap.Version, startVer)
		}
		if f := findFlow(t, endSnap, "acme/api/flow-a"); f.Refreshing {
			t.Errorf("flow-a refreshing = true after rate-limit error, want false")
		}
	})

	t.Run("Run cancel waits and rejects subsequent reads", func(t *testing.T) {
		clk := &fakeClock{now: t0}
		fr := &fakeRunner{clock: clk}
		rl := newReadLogRunner(fr)
		inWait := make(chan struct{})
		p := New(Config{
			Runner:   rl,
			Login:    "octocat",
			Interval: 60 * time.Second,
			Now:      clk.Now,
			Wait: func(ctx context.Context, _ time.Duration) bool {
				close(inWait)
				<-ctx.Done()
				return false
			},
		})
		runCtx, cancelRun := context.WithCancel(context.Background())
		runDone := make(chan struct{})
		go func() {
			defer close(runDone)
			p.Run(runCtx)
		}()
		<-inWait

		rl.reset()
		rl.holdRepo = "acme/api"
		rl.started = make(chan struct{}, 1)
		rl.gate = make(chan struct{})
		clk.now = clk.now.Add(61 * time.Second)

		before := p.Snapshot().Version
		if !p.RefreshRepo(context.Background(), "acme/api") {
			t.Fatal("RefreshRepo(acme/api) = false, want true")
		}
		<-rl.started
		startVer := p.Snapshot().Version
		if startVer <= before {
			t.Fatalf("start version = %d, want > %d", startVer, before)
		}
		if f := findFlow(t, p.Snapshot(), "acme/api/flow-a"); !f.Refreshing {
			t.Fatalf("flow-a refreshing = false while read is held, want true")
		}

		// Cancel Run while read is still held; Run must wait for the background read to finish.
		cancelRun()
		select {
		case <-runDone:
			t.Fatal("Run exited before active background scoped read finished")
		case <-time.After(15 * time.Millisecond):
		}

		close(rl.gate)
		select {
		case <-runDone:
		case <-time.After(time.Second):
			t.Fatal("Run did not exit after releasing held background read")
		}

		endSnap := p.Snapshot()
		if endSnap.Version <= startVer {
			t.Errorf("end version = %d, want > %d after canceled read", endSnap.Version, startVer)
		}
		if f := findFlow(t, endSnap, "acme/api/flow-a"); f.Refreshing {
			t.Errorf("flow-a refreshing = true after canceled read, want false")
		}

		// Calling RefreshRepo/RefreshFlow after shutdown must not panic or issue calls.
		rl.reset()
		clk.now = clk.now.Add(61 * time.Second)
		if !p.RefreshRepo(context.Background(), "acme/api") {
			t.Errorf("RefreshRepo after shutdown = false, want true for known repo")
		}
		if !p.RefreshFlow(context.Background(), "acme/api", "flow-a") {
			t.Errorf("RefreshFlow after shutdown = false, want true for known flow")
		}
		if n := rl.allCalls(); n != 0 {
			t.Errorf("gh calls after shutdown = %d, want 0", n)
		}
	})
}

func TestPollPreservesRefreshingForConcurrentUnselectedRepoRead(t *testing.T) {
	p, rl, clk, fr := newRepoFixture(t)
	fr.probeChanged = false
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdRepo = "acme/api"
	rl.started = make(chan struct{}, 1)
	rl.gate = make(chan struct{})

	if !p.RefreshRepo(context.Background(), "acme/api") {
		t.Fatal("RefreshRepo(acme/api) = false, want true")
	}
	<-rl.started
	if f := findFlow(t, p.Snapshot(), "acme/api/flow-a"); !f.Refreshing {
		t.Fatalf("flow-a refreshing = false before poll, want true")
	}

	// poll probes acme/api, sees unchanged, skips it in readRepos, and publishes its final snapshot.
	p.poll(context.Background())

	afterPoll := p.Snapshot()
	if f := findFlow(t, afterPoll, "acme/api/flow-a"); !f.Refreshing {
		t.Errorf("flow-a refreshing = false after poll skipped unselected inflight repo, want true")
	}

	close(rl.gate)
	p.wg.Wait()

	afterDone := p.Snapshot()
	if afterDone.Version <= afterPoll.Version {
		t.Errorf("end version = %d, want > %d after background read finished", afterDone.Version, afterPoll.Version)
	}
	if f := findFlow(t, afterDone, "acme/api/flow-a"); f.Refreshing {
		t.Errorf("flow-a refreshing = true after background read finished, want false")
	}
}
