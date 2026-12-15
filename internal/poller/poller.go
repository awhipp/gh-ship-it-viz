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

// Config holds the inputs for a Poller. Nil Now and Wait use the real clock.
type Config struct {
	Runner   ghrunner.Runner
	Login    string
	Interval time.Duration
	Now      func() time.Time
	Wait     func(ctx context.Context, d time.Duration) bool
}

// Poller runs discovery and flow reads on an interval and publishes the latest snapshot.
type Poller struct {
	cfg   Config
	cache *flowCache
	mu    sync.Mutex
	snap  snapshot.Snapshot
	// rateLimitStreak counts consecutive rate-limited polls. Only Run touches it.
	rateLimitStreak int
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
	return &Poller{cfg: cfg, cache: newFlowCache(), snap: snap}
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
		if limited {
			next = p.nextAfterRateLimit(ctx)
		} else {
			p.rateLimitStreak = 0
		}
		p.mu.Lock()
		p.snap.NextPollAt = &next
		p.mu.Unlock()
		if !p.cfg.Wait(ctx, next.Sub(p.cfg.Now())) {
			return
		}
	}
}

// nextStart returns one interval after the previous start, or now when that moment has passed.
func nextStart(prevStart, now time.Time, interval time.Duration) time.Time {
	next := prevStart.Add(interval)
	if now.After(next) {
		return now
	}
	return next
}

type readJob struct {
	index int
	key   discovery.Key
}

type readOutcome struct {
	ran bool
	res flow.Result
	err error
}

// poll runs discovery, reads flows that need a reread through a bounded worker pool, and
// publishes one snapshot. A discovery failure keeps the previous snapshot and sets the banner;
// a flow read failure preserves previous flow data (or discovered links on a first read) with
// readError set and continues. A rate-limit error stops new reads, publishes the partial
// snapshot with a rate-limit banner, and makes poll return true.
func (p *Poller) poll(ctx context.Context) bool {
	owners, err := discovery.Owners(ctx, p.cfg.Runner, p.cfg.Login)
	var found discovery.Result
	if err == nil {
		found, err = discovery.Discover(ctx, p.cfg.Runner, owners)
	}
	if err != nil {
		completed := p.cfg.Now()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.snap.PollCompletedAt = &completed
		p.snap.Banner = err.Error()
		p.snap.BannerKind = bannerKind(err)
		return isRateLimit(err)
	}

	p.cache.prune(found.Keys)

	outcomes := make([]readOutcome, len(found.Keys))
	var jobs []readJob
	for i, k := range found.Keys {
		if p.cache.needsReread(k, found.Issues[k]) {
			jobs = append(jobs, readJob{index: i, key: k})
		}
	}

	if len(jobs) > 0 {
		// Only this loop starts reads and records the stop, so no read starts after a
		// rate-limit error reaches it.
		done := make(chan error)
		next, inFlight, stopped := 0, 0, false
		for {
			for !stopped && next < len(jobs) && inFlight < maxConcurrentReads {
				job := jobs[next]
				next++
				inFlight++
				go func() {
					res, readErr := flow.Read(ctx, p.cfg.Runner, job.key.Repository, job.key.Slug)
					outcomes[job.index] = readOutcome{ran: true, res: res, err: readErr}
					done <- readErr
				}()
			}
			if inFlight == 0 {
				break
			}
			if isRateLimit(<-done) {
				stopped = true
			}
			inFlight--
		}
	}

	warnings := append([]string{}, found.Warnings...)
	flows := make([]snapshot.Flow, 0, len(found.Keys))
	repos := []string{}
	var limitErr error
	for i, k := range found.Keys {
		if len(repos) == 0 || repos[len(repos)-1] != k.Repository {
			repos = append(repos, k.Repository)
		}
		o := outcomes[i]
		if isRateLimit(o.err) && limitErr == nil {
			limitErr = o.err
		}
		if !o.ran || isRateLimit(o.err) {
			if cached, cachedWarnings, ok := p.cache.get(k); ok {
				warnings = append(warnings, cachedWarnings...)
				flows = append(flows, cached)
			}
			continue
		}
		if o.err != nil {
			f, cachedWarnings := p.cache.recordError(k, found.Issues[k], o.err)
			warnings = append(warnings, cachedWarnings...)
			flows = append(flows, f)
			continue
		}
		f := flowToSnapshot(k, o.res)
		p.cache.put(k, found.Issues[k], f, o.res.Warnings)
		warnings = append(warnings, o.res.Warnings...)
		flows = append(flows, f)
	}

	completed := p.cfg.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.snap.PollCompletedAt = &completed
	p.snap.State = snapshot.StateReady
	p.snap.Banner = ""
	p.snap.BannerKind = ""
	if limitErr != nil {
		p.snap.Banner = limitErr.Error()
		p.snap.BannerKind = bannerKind(limitErr)
	}
	p.snap.Owners = owners
	p.snap.Warnings = warnings
	p.snap.Flows = flows
	p.snap.Repositories = repos
	return limitErr != nil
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
