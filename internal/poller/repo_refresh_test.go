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

// readLogRunner records each flow read, keyed by repository and slug, and delegates to fakeRunner.
type readLogRunner struct {
	*fakeRunner
	mu    sync.Mutex
	reads map[string]int
	calls int
	// gate, when set, holds each read of the flow named by holdSlug until it is closed.
	holdSlug string
	started  chan struct{}
	gate     chan struct{}
	// statusHold, when set, holds the next rate_limit status call until it is closed.
	statusHold    chan struct{}
	statusStarted chan struct{}
}

func newReadLogRunner(r *fakeRunner) *readLogRunner {
	return &readLogRunner{fakeRunner: r, reads: map[string]int{}}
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
	if args[0] == "issue" {
		search := argValue(args, "--search")
		slug := search[1:strings.Index(search, "]")]
		r.mu.Lock()
		r.reads[argValue(args, "--repo")+"/"+slug]++
		r.mu.Unlock()
		if r.holdSlug != "" && slug == r.holdSlug {
			r.started <- struct{}{}
			<-r.gate
		}
	}
	return r.fakeRunner.Run(ctx, args...)
}

func (r *readLogRunner) count(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads[key]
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
		t.Errorf("flow reads = %d, want 0", n)
	}
}

func TestRefreshRepoReadsOnlyItsOwnFlows(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)

	if !p.RefreshRepo(context.Background(), "acme/api") {
		t.Fatal("RefreshRepo(acme/api) = false, want true")
	}
	if rl.count("acme/api/flow-a") != 1 {
		t.Errorf("acme/api/flow-a reads = %d, want 1", rl.count("acme/api/flow-a"))
	}
	if n := rl.count("octocat/tools/flow-b"); n != 0 {
		t.Errorf("octocat/tools/flow-b reads = %d, want 0", n)
	}
}

func TestRefreshRepoReadsOnlyFlowsOlderThanSixtySeconds(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)

	clk.now = clk.now.Add(30 * time.Second)
	p.RefreshRepo(context.Background(), "acme/api")
	if n := rl.total(); n != 0 {
		t.Errorf("reads at 30s = %d, want 0 for a fresh cache entry", n)
	}

	clk.now = clk.now.Add(31 * time.Second)
	p.RefreshRepo(context.Background(), "acme/api")
	if n := rl.count("acme/api/flow-a"); n != 1 {
		t.Errorf("reads at 61s = %d, want 1 once the entry is older than 60s", n)
	}
}

func TestRefreshRepoPublishesReadErrorToSnapshot(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo, fr.flowErrSlug = "acme/api", "flow-a"
	fr.flowErr = errors.New("gh issue list: boom")

	p.RefreshRepo(context.Background(), "acme/api")

	for _, f := range p.Snapshot().Flows {
		if f.Key == "acme/api/flow-a" && !strings.Contains(f.ReadError, "boom") {
			t.Errorf("flow-a readError = %q, want the scoped read error", f.ReadError)
		}
	}
}

func TestConcurrentRepoRequestsShareOneReadPerFlow(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdSlug = "flow-a"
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

	if n := rl.count("acme/api/flow-a"); n != 1 {
		t.Errorf("flow-a reads = %d, want 1 for two concurrent repo requests", n)
	}
}

func TestBackgroundPollAndRepoRequestShareOneRead(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdSlug = "flow-a"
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

	if n := rl.count("acme/api/flow-a"); n != 1 {
		t.Errorf("flow-a reads = %d, want 1 for an overlapping poll and repo request", n)
	}
}

func TestRepoRateLimitClosesSharedGateUntilRetry(t *testing.T) {
	p, rl, clk, fr := newRepoFixture(t)
	fr.rateLimitJSON = fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo, fr.flowErrSlug = "acme/api", "flow-a"
	fr.flowErr = errors.New("gh issue list: API rate limit exceeded")

	p.RefreshRepo(context.Background(), "acme/api")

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
	fr.flowErrRepo, fr.flowErrSlug = "acme/api", "flow-a"
	fr.flowErr = errors.New("gh issue list: API rate limit exceeded")
	hold := make(chan struct{})
	rl.statusHold = hold
	rl.statusStarted = make(chan struct{}, 1)

	done := make(chan struct{})
	go func() {
		defer close(done)
		p.RefreshRepo(context.Background(), "acme/api")
	}()
	<-rl.statusStarted
	before := rl.allCalls()

	p.RefreshRepo(context.Background(), "acme/api")
	p.poll(context.Background())
	if n := rl.allCalls() - before; n != 0 {
		t.Errorf("gh calls started while the rate_limit status call ran = %d, want 0", n)
	}
	close(hold)
	<-done
}

func TestReadCycleAfterRetryClearsRateLimitBannerOnly(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	fr.rateLimitJSON = fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d}}}`, t0.Add(10*time.Minute).Unix())
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo, fr.flowErrSlug = "acme/api", "flow-a"
	fr.flowErr = errors.New("gh issue list: API rate limit exceeded")
	p.RefreshRepo(context.Background(), "acme/api")

	fr.flowErr = nil
	clk.now = t0.Add(10*time.Minute + time.Second)
	p.RefreshRepo(context.Background(), "acme/api")

	if got := p.Snapshot(); got.Banner != "" || got.BannerKind != "" {
		t.Errorf("banner = %q kind %q, want the rate-limit banner cleared", got.Banner, got.BannerKind)
	}
}

func TestReadCycleLeavesDiscoveryErrorBannerUnchanged(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	fr.searchErr = errors.New("gh search issues: network down")
	p.poll(context.Background())
	banner := p.Snapshot().Banner
	fr.searchErr = nil

	clk.now = clk.now.Add(61 * time.Second)
	p.RefreshRepo(context.Background(), "acme/api")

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
	if n := rl.count("octocat/tools/flow-b"); n != 0 {
		t.Errorf("settled flow reads = %d, want 0 while discovery is unchanged", n)
	}
}

func TestRefreshFlowUnknownFlowMakesNoCalls(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(2 * time.Minute)

	if p.RefreshFlow(context.Background(), "acme/api", "missing") {
		t.Errorf("RefreshFlow(acme/api, missing) = true, want false for a flow with no discovered key")
	}
	if n := rl.total(); n != 0 {
		t.Errorf("flow reads = %d, want 0", n)
	}
}

func TestRefreshFlowReadsOnlyItsOwnFlow(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)

	if !p.RefreshFlow(context.Background(), "acme/api", "flow-a") {
		t.Fatal("RefreshFlow(acme/api, flow-a) = false, want true")
	}
	if n := rl.total(); n != 1 {
		t.Errorf("flow reads = %d, want 1", n)
	}
	if n := rl.count("acme/api/flow-a"); n != 1 {
		t.Errorf("acme/api/flow-a reads = %d, want 1", n)
	}
}

func TestRefreshFlowReadsOnlyFlowsOlderThanSixtySeconds(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)

	clk.now = clk.now.Add(30 * time.Second)
	p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	if n := rl.total(); n != 0 {
		t.Errorf("reads at 30s = %d, want 0 for a fresh cache entry", n)
	}

	clk.now = clk.now.Add(31 * time.Second)
	p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	if n := rl.count("acme/api/flow-a"); n != 1 {
		t.Errorf("reads at 61s = %d, want 1 once the entry is older than 60s", n)
	}
}

func TestRefreshFlowPublishesReadErrorToSnapshot(t *testing.T) {
	p, _, clk, fr := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	fr.flowErrRepo, fr.flowErrSlug = "acme/api", "flow-a"
	fr.flowErr = errors.New("gh issue list: boom")

	p.RefreshFlow(context.Background(), "acme/api", "flow-a")

	for _, f := range p.Snapshot().Flows {
		if f.Key == "acme/api/flow-a" && !strings.Contains(f.ReadError, "boom") {
			t.Errorf("flow-a readError = %q, want the scoped read error", f.ReadError)
		}
	}
}

func TestFlowRequestAndRepoRequestShareOneRead(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	rl.holdSlug = "flow-a"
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

	if n := rl.count("acme/api/flow-a"); n != 1 {
		t.Errorf("flow-a reads = %d, want 1 for an overlapping flow and repo request", n)
	}
}

func TestRefreshFlowMakesNoCallWhileGateIsClosed(t *testing.T) {
	p, rl, clk, _ := newRepoFixture(t)
	clk.now = clk.now.Add(61 * time.Second)
	p.mu.Lock()
	p.retryAt = clk.now.Add(10 * time.Minute)
	p.mu.Unlock()

	p.RefreshFlow(context.Background(), "acme/api", "flow-a")
	if n := rl.allCalls(); n != 0 {
		t.Errorf("gh calls while the gate is closed = %d, want 0", n)
	}
}
