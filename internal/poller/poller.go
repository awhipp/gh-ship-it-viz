package poller

import (
	"context"
	"sync"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

// Config holds the inputs for a Poller. Nil Now and Wait use the real clock.
type Config struct {
	Runner   ghrunner.Runner
	Login    string
	Interval time.Duration
	Now      func() time.Time
	Wait     func(ctx context.Context, d time.Duration) bool
}

// Poller runs discovery on an interval and publishes the latest snapshot.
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

// poll runs one discovery pass. A failure keeps the previous data and sets the banner.
func (p *Poller) poll(ctx context.Context) {
	owners, err := discovery.Owners(ctx, p.cfg.Runner, p.cfg.Login)
	var found discovery.Result
	if err == nil {
		found, err = discovery.Discover(ctx, p.cfg.Runner, owners)
	}
	completed := p.cfg.Now()

	p.mu.Lock()
	defer p.mu.Unlock()
	p.snap.PollCompletedAt = &completed
	if err != nil {
		p.snap.Banner = err.Error()
		return
	}
	p.snap.State = snapshot.StateReady
	p.snap.Banner = ""
	p.snap.Owners = owners
	p.snap.Warnings = found.Warnings
	p.snap.Flows, p.snap.Repositories = flowsFrom(found.Keys)
}

// flowsFrom converts sorted keys. Keys arrive sorted by repository, so a repository
// repeats only as the last entry.
func flowsFrom(keys []discovery.Key) ([]snapshot.Flow, []string) {
	flows := make([]snapshot.Flow, 0, len(keys))
	repos := []string{}
	for _, k := range keys {
		flows = append(flows, snapshot.Flow{Repository: k.Repository, Slug: k.Slug})
		if len(repos) == 0 || repos[len(repos)-1] != k.Repository {
			repos = append(repos, k.Repository)
		}
	}
	return flows, repos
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
