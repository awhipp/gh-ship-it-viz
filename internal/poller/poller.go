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
	cfg  Config
	mu   sync.Mutex
	snap snapshot.Snapshot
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
	return &Poller{cfg: cfg, snap: snap}
}

// Snapshot returns the latest published snapshot.
func (p *Poller) Snapshot() snapshot.Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snap
}

// Run polls until ctx is done. A single goroutine runs every poll, so polls never overlap.
func (p *Poller) Run(ctx context.Context) {
	for ctx.Err() == nil {
		start := p.cfg.Now()
		p.poll(ctx)
		next := nextStart(start, p.cfg.Now(), p.cfg.Interval)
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

// poll runs discovery and reads each discovered flow sequentially. A discovery failure keeps
// the previous snapshot and sets the banner; a flow read failure records readError on that
// flow and continues.
func (p *Poller) poll(ctx context.Context) {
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
		return
	}

	warnings := append([]string{}, found.Warnings...)
	flows := make([]snapshot.Flow, 0, len(found.Keys))
	repos := []string{}
	for _, k := range found.Keys {
		if len(repos) == 0 || repos[len(repos)-1] != k.Repository {
			repos = append(repos, k.Repository)
		}
		res, readErr := flow.Read(ctx, p.cfg.Runner, k.Repository, k.Slug)
		if readErr != nil {
			flows = append(flows, snapshot.Flow{
				Key:        k.String(),
				Repository: k.Repository,
				Slug:       k.Slug,
				Badges:     []snapshot.Badge{},
				Artifacts:  discoveredArtifacts(found.Issues[k]),
				ReadError:  readErr.Error(),
			})
			continue
		}
		warnings = append(warnings, res.Warnings...)
		flows = append(flows, flowToSnapshot(k, res))
	}

	completed := p.cfg.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.snap.PollCompletedAt = &completed
	p.snap.State = snapshot.StateReady
	p.snap.Banner = ""
	p.snap.Owners = owners
	p.snap.Warnings = warnings
	p.snap.Flows = flows
	p.snap.Repositories = repos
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
