package poller

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/flow"
	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

const maxConcurrentReads = 8

// scopedMaxAge is how old a cached read must be before a scoped request reads its flow again.
const scopedMaxAge = 60 * time.Second

// Config holds the inputs for a Poller. Nil Now and Wait use the real clock.
type Config struct {
	Runner   ghrunner.Runner
	Login    string
	Interval time.Duration
	Now      func() time.Time
	Wait     func(ctx context.Context, d time.Duration) bool
}

// Poller runs discovery and flow reads on an interval, serves scoped reads, and publishes the latest snapshot.
type Poller struct {
	cfg        Config
	cache      *flowCache
	ownerCache *discovery.OwnerCache
	mu         sync.Mutex
	snap  snapshot.Snapshot
	// found is the latest discovery result. Guarded by mu.
	found discovery.Result
	// inflight holds the read running for each flow key. Guarded by mu.
	inflight map[discovery.Key]*flowRead
	// rateLimitStreak counts consecutive rate-limit errors. Guarded by mu.
	rateLimitStreak int
	// retryAt closes the shared rate-limit gate until this time. Guarded by mu.
	retryAt time.Time
}

// flowRead is one flow read in progress. Callers that share it wait on done and then read err.
type flowRead struct {
	done chan struct{}
	err  error
}

// New returns a Poller that serves the pending snapshot until its first poll completes.
func New(cfg Config) *Poller {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Wait == nil {
		cfg.Wait = sleep
	}
	snap := snapshot.Pending{}.Snapshot()
	snap.IntervalSeconds = int(cfg.Interval / time.Second)
	return &Poller{
		cfg:        cfg,
		cache:      newFlowCache(),
		ownerCache: discovery.NewOwnerCache(cfg.Now),
		snap:       snap,
		inflight:   map[discovery.Key]*flowRead{},
	}
}

// Snapshot returns the latest published snapshot.
func (p *Poller) Snapshot() snapshot.Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snap
}

// SetDrift publishes the routing drift check result. Polls leave it unchanged.
func (p *Poller) SetDrift(d snapshot.Drift) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.snap.Drift = d
}

// Run polls until ctx is done. A single goroutine runs every poll, so polls never overlap.
func (p *Poller) Run(ctx context.Context) {
	for ctx.Err() == nil {
		start := p.cfg.Now()
		limited := p.poll(ctx)
		next := nextStart(start, p.cfg.Now(), p.cfg.Interval)
		p.mu.Lock()
		if limited || p.retryAt.After(next) {
			next = p.retryAt
		}
		p.snap.NextPollAt = &next
		p.mu.Unlock()
		if !p.cfg.Wait(ctx, next.Sub(p.cfg.Now())) {
			return
		}
	}
}

// RefreshRepo re-reads the flows of repo whose cached reads are due. It reports whether repo has a
// discovered flow. A closed gate or an unknown repo makes no GitHub call.
func (p *Poller) RefreshRepo(ctx context.Context, repo string) bool {
	return p.refreshScope(ctx, func(k discovery.Key) bool { return k.Repository == repo })
}

// RefreshFlow re-reads the flow repo/slug when its cached read is due. It reports whether that flow
// is discovered. A closed gate or an unknown flow makes no GitHub call.
func (p *Poller) RefreshFlow(ctx context.Context, repo, slug string) bool {
	return p.refreshScope(ctx, func(k discovery.Key) bool { return k.Repository == repo && k.Slug == slug })
}

// refreshScope re-reads the discovered flows that match scope when their cached reads are due. It
// reports whether any flow matches.
func (p *Poller) refreshScope(ctx context.Context, scope func(discovery.Key) bool) bool {
	keys := []discovery.Key{}
	issues := map[discovery.Key][]discovery.Issue{}
	p.mu.Lock()
	for _, k := range p.found.Keys {
		if scope(k) {
			keys = append(keys, k)
			issues[k] = p.found.Issues[k]
		}
	}
	p.mu.Unlock()
	if len(keys) == 0 {
		return false
	}

	limitErr := p.readAll(ctx, keys, issues, p.scopedDue)
	p.mu.Lock()
	defer p.mu.Unlock()
	if limitErr == nil {
		p.clearExpiredBannerLocked(p.cfg.Now())
	}
	return true
}

// nextStart returns one interval after the previous start, or now when that moment has passed.
func nextStart(prevStart, now time.Time, interval time.Duration) time.Time {
	next := prevStart.Add(interval)
	if now.After(next) {
		return now
	}
	return next
}

// poll runs discovery, reads each flow that needs a reread, and publishes one snapshot. A
// discovery failure keeps the previous flows and sets the banner. A flow read failure keeps that
// flow's previous data (or its discovered links on a first read) with readError set and continues.
// A rate-limit error closes the shared gate, and poll returns true. While the gate is closed, poll
// makes no GitHub call.
func (p *Poller) poll(ctx context.Context) bool {
	if p.gateClosed() {
		return false
	}
	owners, err := p.ownerCache.Get(ctx, p.cfg.Runner, p.cfg.Login)
	var found discovery.Result
	if err == nil {
		found, err = discovery.Discover(ctx, p.cfg.Runner, owners)
	}
	if err != nil {
		p.mu.Lock()
		completed := p.cfg.Now()
		p.snap.PollCompletedAt = &completed
		p.snap.Banner = err.Error()
		p.snap.BannerKind = bannerKind(err)
		if isRateLimit(err) {
			p.closeGateLocked()
		} else {
			p.rateLimitStreak = 0
		}
		p.mu.Unlock()
		if isRateLimit(err) {
			p.nextAfterRateLimit(ctx)
		}
		return isRateLimit(err)
	}

	p.mu.Lock()
	p.found = found
	p.cache.prune(found.Keys)
	p.mu.Unlock()

	limitErr := p.readAll(ctx, found.Keys, found.Issues, p.cache.needsReread)

	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.cfg.Now()
	warnings := append([]string{}, found.Warnings...)
	flows := make([]snapshot.Flow, 0, len(found.Keys))
	repos := []string{}
	for _, k := range found.Keys {
		if len(repos) == 0 || repos[len(repos)-1] != k.Repository {
			repos = append(repos, k.Repository)
		}
		if f, cachedWarnings, ok := p.cache.get(k); ok {
			warnings = append(warnings, cachedWarnings...)
			flows = append(flows, f)
		}
	}
	p.snap.PollCompletedAt = &now
	p.snap.State = snapshot.StateReady
	p.snap.Owners = owners
	p.snap.Warnings = warnings
	p.snap.Flows = flows
	p.snap.Repositories = repos
	if limitErr == nil {
		p.rateLimitStreak = 0
		if p.snap.BannerKind == "" {
			p.snap.Banner = ""
		}
		p.clearExpiredBannerLocked(now)
	}
	return limitErr != nil
}

// readAll reads the keys that due accepts through a bounded worker pool. It starts no read after a
// rate-limit error and returns the first rate-limit error, or nil.
func (p *Poller) readAll(ctx context.Context, keys []discovery.Key, issues map[discovery.Key][]discovery.Issue, due func(discovery.Key, []discovery.Issue) bool) error {
	results := make(chan error)
	var limitErr error
	next, inFlight := 0, 0
	for {
		for limitErr == nil && next < len(keys) && inFlight < maxConcurrentReads {
			k := keys[next]
			next++
			inFlight++
			go func() { results <- p.read(ctx, k, issues[k], due) }()
		}
		if inFlight == 0 {
			return limitErr
		}
		err := <-results
		inFlight--
		if isRateLimit(err) && limitErr == nil {
			limitErr = err
		}
	}
}

// read runs one flow read when the gate is open and due accepts the flow. A read already in flight
// for the flow is shared: the caller waits for it and starts no second read. The owner of a read
// caches its result, publishes the flow, and trips the gate on a rate-limit error.
func (p *Poller) read(ctx context.Context, k discovery.Key, issues []discovery.Issue, due func(discovery.Key, []discovery.Issue) bool) error {
	p.mu.Lock()
	if r, ok := p.inflight[k]; ok {
		p.mu.Unlock()
		<-r.done
		return r.err
	}
	if p.cfg.Now().Before(p.retryAt) || !due(k, issues) {
		p.mu.Unlock()
		return nil
	}
	r := &flowRead{done: make(chan struct{})}
	p.inflight[k] = r
	p.mu.Unlock()

	res, err := flow.Read(ctx, p.cfg.Runner, k.Repository, k.Slug)

	p.mu.Lock()
	now := p.cfg.Now()
	switch {
	case err == nil:
		p.cache.put(k, issues, flowToSnapshot(k, res), res.Warnings, now)
		p.publishFlowLocked(k)
	case isRateLimit(err):
		p.snap.Banner = err.Error()
		p.snap.BannerKind = snapshot.BannerRateLimit
		p.closeGateLocked()
	case ctx.Err() == nil:
		p.cache.recordError(k, issues, err, now)
		p.publishFlowLocked(k)
	}
	delete(p.inflight, k)
	r.err = err
	p.mu.Unlock()
	close(r.done)

	if isRateLimit(err) {
		p.nextAfterRateLimit(ctx)
	}
	return err
}

// publishFlowLocked replaces the published entry for k with its cached data. Caller holds mu.
// It builds a new slice so readers of an earlier Snapshot never see a change.
func (p *Poller) publishFlowLocked(k discovery.Key) {
	f, _, ok := p.cache.get(k)
	if !ok {
		return
	}
	flows := make([]snapshot.Flow, 0, len(p.snap.Flows)+1)
	replaced := false
	for _, old := range p.snap.Flows {
		if old.Key == k.String() {
			flows = append(flows, f)
			replaced = true
		} else {
			flows = append(flows, old)
		}
	}
	if !replaced {
		flows = append(flows, f)
	}
	p.snap.Flows = flows
}

// gateClosed reports whether the shared rate-limit gate is closed.
func (p *Poller) gateClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg.Now().Before(p.retryAt)
}

// scopedDue reports whether a scoped read of k is due: k has no cache entry, or its cached read is
// older than scopedMaxAge and its flow needs a reread. Caller holds mu.
func (p *Poller) scopedDue(k discovery.Key, issues []discovery.Issue) bool {
	age, ok := p.cache.age(k, p.cfg.Now())
	return !ok || (age > scopedMaxAge && p.cache.needsReread(k, issues))
}

// clearExpiredBannerLocked clears a rate-limit banner once its retry time has passed. Caller holds mu.
func (p *Poller) clearExpiredBannerLocked(now time.Time) {
	if p.snap.BannerKind == snapshot.BannerRateLimit && !now.Before(p.retryAt) {
		p.snap.Banner = ""
		p.snap.BannerKind = ""
	}
}

func flowToSnapshot(k discovery.Key, res flow.Result) snapshot.Flow {
	artifacts := []snapshot.Artifact{}
	if res.Map != nil {
		artifacts = append(artifacts, issueToArtifact(*res.Map, snapshot.KindMap))
	}
	for _, d := range res.DecisionTickets {
		artifacts = append(artifacts, issueToArtifact(d, snapshot.KindDecision))
	}
	if res.Spec != nil {
		artifacts = append(artifacts, issueToArtifact(*res.Spec, snapshot.KindSpec))
	}
	for _, t := range res.Tickets {
		artifacts = append(artifacts, issueToArtifact(t, snapshot.KindTicket))
	}
	for _, b := range res.Bugs {
		artifacts = append(artifacts, issueToArtifact(b, snapshot.KindBug))
	}

	counts := &snapshot.TicketCounts{
		Closed:        res.TicketCounts.Closed,
		Open:          res.TicketCounts.Open,
		OpenValidated: res.TicketCounts.OpenValidated,
	}
	var pr *snapshot.PullRequest
	if res.PullRequest != nil {
		pr = &snapshot.PullRequest{
			Number: res.PullRequest.Number,
			State:  res.PullRequest.State,
			URL:    res.PullRequest.URL,
			Stale:  res.PullRequest.Stale,
		}
	}

	derived := stage.Derive(stageInput(res))
	stageName := derived.Stage
	badges := make([]snapshot.Badge, 0, len(derived.Badges))
	for _, b := range derived.Badges {
		badges = append(badges, snapshot.Badge{
			Text: b.Text,
			URL:  b.URL,
		})
	}

	return snapshot.Flow{
		Key:             k.String(),
		Repository:      k.Repository,
		Slug:            k.Slug,
		Stage:           &stageName,
		Badges:          badges,
		Branch:          res.Branch,
		Artifacts:       artifacts,
		TicketCounts:    counts,
		PullRequest:     pr,
		SpecStateReason: res.SpecStateReason,
	}
}

func stageInput(res flow.Result) stage.Input {
	in := stage.Input{
		BranchReadable:         res.Branch != "",
		TicketCount:            len(res.Tickets),
		OpenTickets:            res.TicketCounts.Open,
		OpenUnvalidatedTickets: res.TicketCounts.Open - res.TicketCounts.OpenValidated,
		UnpreparedBugs:         countUnpreparedBugs(res.Bugs),
	}
	if res.Map != nil {
		in.Map = &stage.Issue{State: res.Map.State, Labels: res.Map.Labels}
	}
	if res.Spec != nil {
		in.Spec = &stage.Issue{State: res.Spec.State, Labels: res.Spec.Labels}
	}
	if res.PullRequest != nil {
		in.PullRequest = &stage.PullRequest{
			State: res.PullRequest.State,
			URL:   res.PullRequest.URL,
			Stale: res.PullRequest.Stale,
		}
	}
	return in
}

func countUnpreparedBugs(bugs []flow.Issue) int {
	n := 0
	for _, b := range bugs {
		if !strings.EqualFold(b.State, "OPEN") {
			continue
		}
		if !hasLabel(b.Labels, "ship-it:ticket") {
			n++
		}
	}
	return n
}

func hasLabel(labels []string, want string) bool {
	for _, l := range labels {
		if l == want {
			return true
		}
	}
	return false
}

func issueToArtifact(iss flow.Issue, kind string) snapshot.Artifact {
	labels := append([]string{}, iss.Labels...)
	a := snapshot.Artifact{
		Number: iss.Number,
		Title:  iss.Title,
		URL:    iss.URL,
		State:  iss.State,
		Kind:   kind,
		Labels: labels,
	}
	if kind == snapshot.KindTicket {
		a.Frontier = iss.Frontier
		if len(iss.Blockers) > 0 {
			a.Blockers = make([]snapshot.Blocker, 0, len(iss.Blockers))
			for _, b := range iss.Blockers {
				a.Blockers = append(a.Blockers, snapshot.Blocker{
					Number: b.Number,
					Title:  b.Title,
					URL:    b.URL,
					State:  b.State,
				})
			}
		}
	}
	return a
}

func discoveredArtifacts(issues []discovery.Issue) []snapshot.Artifact {
	artifacts := make([]snapshot.Artifact, 0, len(issues))
	for _, iss := range issues {
		kind := snapshot.KindSpec
		if iss.Label == "ship-it:map" {
			kind = snapshot.KindMap
		}
		artifacts = append(artifacts, snapshot.Artifact{
			Number: iss.Number,
			Title:  iss.Title,
			URL:    iss.URL,
			State:  iss.State,
			Kind:   kind,
			Labels: []string{iss.Label},
		})
	}
	return artifacts
}

func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
