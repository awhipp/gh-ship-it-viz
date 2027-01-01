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

// scopedMaxAge is how old a cached read must be before a scoped request reads its flow again.
const scopedMaxAge = 60 * time.Second

// idleTimeout is how long the poller waits with no SSE streams and no API activity before pausing.
const idleTimeout = 5 * time.Minute

// Config holds the inputs for a Poller. Nil Now and Wait use the real clock.
type Config struct {
	Runner    ghrunner.Runner
	Login     string
	Interval  time.Duration
	CachePath string
	Now       func() time.Time
	Wait      func(ctx context.Context, d time.Duration) bool
}

// Poller runs discovery and flow reads on an interval, serves scoped reads, and publishes the latest snapshot.
type Poller struct {
	cfg        Config
	cache      *flowCache
	ownerCache *discovery.OwnerCache
	mu         sync.Mutex
	snap       snapshot.Snapshot
	// found is the latest discovery result. Guarded by mu.
	found discovery.Result
	// inflight holds the read running for each repository. Guarded by mu.
	inflight map[string]*repoRead
	// rateLimitStreak counts consecutive rate-limit errors. Guarded by mu.
	rateLimitStreak int
	// retryAt closes the shared rate-limit gate until this time. Guarded by mu.
	retryAt time.Time
	// subscribers receives coalesced events on each snapshot publish. Guarded by mu.
	subscribers map[chan snapshot.Event]struct{}
	// lastActivity records the latest API request or SSE connect/disconnect time. Guarded by mu.
	lastActivity time.Time
	// activeSSE counts open SSE subscriptions. Guarded by mu.
	activeSSE int
	// wake interrupts idle pause or inter-poll wait when client activity resumes polling.
	wake chan struct{}
	// forceWake bypasses the freshness check after an explicit overview manual refresh. Guarded by mu.
	forceWake bool
	// bgCtx is the context owned by Run for background scoped reads. Guarded by mu.
	bgCtx context.Context
	// stopped prevents new background scoped reads once Run begins shutting down. Guarded by mu.
	stopped bool
	// wg tracks active background scoped reads so Run waits for them on exit.
	wg sync.WaitGroup
	// saveMu serializes disk cache writes so older snapshots never overwrite newer ones.
	saveMu sync.Mutex
}

// repoRead is one repository read in progress. Callers that share it wait on done and then read err.
type repoRead struct {
	done chan struct{}
	err  error
}

type repoBatchItem struct {
	repo   string
	req    flow.RepoRequest
	active []discovery.Key
	issues map[discovery.Key][]discovery.Issue
	read   *repoRead
}

// New returns a Poller initialized from cfg.CachePath when a valid disk cache exists, or pending otherwise.
func New(cfg Config) *Poller {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Wait == nil {
		cfg.Wait = sleep
	}
	ownerCache := discovery.NewOwnerCache(cfg.Now)
	cache := newFlowCache()
	var found discovery.Result
	snap := snapshot.Pending{}.Snapshot()
	if cfg.CachePath != "" {
		if dc, ok := loadDiskCache(cfg.CachePath); ok {
			ownerCache.Seed(cfg.Login, dc.Owners, dc.SavedAt)
			found, cache, snap = hydrateDiskCache(dc)
		}
	}
	snap.IntervalSeconds = int(cfg.Interval / time.Second)
	return &Poller{
		cfg:          cfg,
		cache:        cache,
		ownerCache:   ownerCache,
		snap:         snap,
		found:        found,
		inflight:     map[string]*repoRead{},
		subscribers:  map[chan snapshot.Event]struct{}{},
		lastActivity: cfg.Now(),
		wake:         make(chan struct{}, 1),
		bgCtx:        context.Background(),
	}
}

func (p *Poller) saveCache() {
	if p.cfg.CachePath == "" {
		return
	}
	p.saveMu.Lock()
	defer p.saveMu.Unlock()
	p.mu.Lock()
	dc := buildDiskCache(p.cfg.Now(), p.snap, p.found, p.cache)
	p.mu.Unlock()
	_ = saveDiskCache(p.cfg.CachePath, dc)
}

// RecordActivity updates the last client activity timestamp and wakes the poller when paused.
func (p *Poller) RecordActivity() {
	p.mu.Lock()
	p.recordActivityLocked()
	p.mu.Unlock()
}

// recordActivityLocked updates lastActivity and clears paused state, waking Run if paused.
// Caller holds mu.
func (p *Poller) recordActivityLocked() {
	p.lastActivity = p.cfg.Now()
	if p.snap.Paused {
		p.snap.Paused = false
		p.bumpAndNotifyLocked()
		p.signalWake()
	}
}

func (p *Poller) signalWake() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Poller) isIdleLocked(now time.Time) bool {
	return p.activeSSE == 0 && now.Sub(p.lastActivity) >= idleTimeout
}

func (p *Poller) isIdle() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.isIdleLocked(p.cfg.Now())
}

func (p *Poller) dataStaleLocked(now time.Time) bool {
	return p.snap.PollCompletedAt == nil || now.Sub(*p.snap.PollCompletedAt) >= p.cfg.Interval
}

// Subscribe registers a listener that receives coalesced snapshot events on each publish.
// The returned unsubscribe function is idempotent and removes the subscriber cleanly.
func (p *Poller) Subscribe() (<-chan snapshot.Event, func()) {
	ch := make(chan snapshot.Event, 1)
	p.mu.Lock()
	if p.subscribers == nil {
		p.subscribers = map[chan snapshot.Event]struct{}{}
	}
	p.subscribers[ch] = struct{}{}
	p.activeSSE++
	p.recordActivityLocked()
	p.mu.Unlock()
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			p.mu.Lock()
			delete(p.subscribers, ch)
			p.activeSSE--
			p.lastActivity = p.cfg.Now()
			p.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// bumpAndNotifyLocked increments the snapshot version and performs a coalescing non-blocking
// send to every subscriber so slow clients never block polls and always see the latest version.
// Caller holds mu.
func (p *Poller) bumpAndNotifyLocked() {
	p.snap.Version++
	ev := snapshot.EventOf(p.snap)
	for ch := range p.subscribers {
		select {
		case ch <- ev:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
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
	p.bumpAndNotifyLocked()
}

// Run polls until ctx is done. A single goroutine runs every poll, so polls never overlap.
// On exit, Run stops accepting new background scoped reads and waits for active ones to finish.
func (p *Poller) Run(ctx context.Context) {
	p.mu.Lock()
	p.bgCtx = ctx
	p.stopped = false
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.stopped = true
		p.mu.Unlock()
		p.wg.Wait()
	}()
	for ctx.Err() == nil {
		if woken := p.pauseIfIdle(ctx); woken {
			if ctx.Err() != nil {
				return
			}
			p.mu.Lock()
			now := p.cfg.Now()
			force := p.forceWake
			p.forceWake = false
			stale := p.dataStaleLocked(now)
			var next time.Time
			if p.snap.NextPollAt != nil {
				next = *p.snap.NextPollAt
			} else if p.snap.PollCompletedAt != nil {
				next = p.snap.PollCompletedAt.Add(p.cfg.Interval)
			}
			if p.retryAt.After(next) {
				next = p.retryAt
			}
			p.mu.Unlock()
			if !force && !stale {
				if waitDur := next.Sub(now); waitDur > 0 {
					if _, ok := p.waitWithWake(ctx, waitDur); !ok {
						return
					}
				}
				continue
			}
		}
		if ctx.Err() != nil {
			return
		}
		p.mu.Lock()
		p.forceWake = false
		p.mu.Unlock()
		start := p.cfg.Now()
		limited := p.poll(ctx)
		next := nextStart(start, p.cfg.Now(), p.cfg.Interval)
		p.mu.Lock()
		if limited || p.retryAt.After(next) {
			next = p.retryAt
		}
		p.snap.NextPollAt = &next
		p.bumpAndNotifyLocked()
		p.mu.Unlock()
		if p.isIdle() {
			continue
		}
		if _, ok := p.waitWithWake(ctx, next.Sub(p.cfg.Now())); !ok {
			return
		}
	}
}

func (p *Poller) pauseIfIdle(ctx context.Context) bool {
	p.mu.Lock()
	if !p.isIdleLocked(p.cfg.Now()) {
		p.mu.Unlock()
		return false
	}
	p.snap.Paused = true
	p.bumpAndNotifyLocked()
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return false
	case <-p.wake:
		return true
	}
}

func (p *Poller) waitWithWake(ctx context.Context, d time.Duration) (woken bool, ok bool) {
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		done <- p.cfg.Wait(waitCtx, d)
	}()
	select {
	case <-ctx.Done():
		cancel()
		<-done
		return false, false
	case <-p.wake:
		cancel()
		<-done
		return true, ctx.Err() == nil
	case cont := <-done:
		return false, cont && ctx.Err() == nil
	}
}

// RefreshRepo schedules a background re-read of the flows of repo whose cached reads are due and
// returns immediately. It reports whether repo has a discovered flow. A closed gate, shutdown, or
// an unknown repo makes no GitHub call.
func (p *Poller) RefreshRepo(ctx context.Context, repo string) bool {
	return p.refreshScope(ctx, func(k discovery.Key) bool { return k.Repository == repo })
}

// RefreshFlow schedules a background re-read of the repository owning repo/slug when its cached
// read is due and returns immediately. It reports whether that flow is discovered. A closed gate,
// shutdown, or an unknown flow makes no GitHub call.
func (p *Poller) RefreshFlow(ctx context.Context, repo, slug string) bool {
	return p.refreshScope(ctx, func(k discovery.Key) bool { return k.Repository == repo && k.Slug == slug })
}

// ManualRefresh triggers an immediate refresh for scope ("overview", "repo", or "flow").
// For "repo" and "flow", it returns Found: false when state is ready and no discovered key matches.
// While the rate-limit gate is closed, it returns RateLimited: true with RetryAt without starting a read.
func (p *Poller) ManualRefresh(scope, repo, slug string) snapshot.RefreshResult {
	switch scope {
	case "overview":
		p.mu.Lock()
		if p.cfg.Now().Before(p.retryAt) {
			retryAt := p.retryAt
			p.mu.Unlock()
			return snapshot.RefreshResult{Found: true, RateLimited: true, RetryAt: retryAt}
		}
		p.forceWake = true
		if p.snap.Paused {
			p.snap.Paused = false
			p.bumpAndNotifyLocked()
		}
		p.signalWake()
		p.mu.Unlock()
		return snapshot.RefreshResult{Found: true}
	case "repo":
		return p.manualRefreshScope(func(k discovery.Key) bool { return k.Repository == repo })
	case "flow":
		return p.manualRefreshScope(func(k discovery.Key) bool { return k.Repository == repo && k.Slug == slug })
	default:
		return snapshot.RefreshResult{}
	}
}

func (p *Poller) manualRefreshScope(scope func(discovery.Key) bool) snapshot.RefreshResult {
	p.mu.Lock()
	var repo string
	var scopeKeys []discovery.Key
	for _, k := range p.found.Keys {
		if scope(k) {
			repo = k.Repository
			scopeKeys = append(scopeKeys, k)
		}
	}
	if len(scopeKeys) == 0 {
		found := p.snap.State != snapshot.StateReady
		retryAt := p.retryAt
		rateLimited := found && p.cfg.Now().Before(retryAt)
		p.mu.Unlock()
		return snapshot.RefreshResult{Found: found, RateLimited: rateLimited, RetryAt: retryAt}
	}
	if p.cfg.Now().Before(p.retryAt) {
		retryAt := p.retryAt
		p.mu.Unlock()
		return snapshot.RefreshResult{Found: true, RateLimited: true, RetryAt: retryAt}
	}
	if p.stopped || p.bgCtx.Err() != nil {
		p.mu.Unlock()
		return snapshot.RefreshResult{Found: true}
	}
	if _, ok := p.inflight[repo]; ok {
		p.mu.Unlock()
		return snapshot.RefreshResult{Found: true}
	}
	forceKeys := make(map[discovery.Key]bool, len(scopeKeys))
	for _, k := range scopeKeys {
		forceKeys[k] = true
	}
	p.scheduleScopeReadLocked(repo, forceKeys)
	p.mu.Unlock()
	return snapshot.RefreshResult{Found: true}
}

// refreshScope schedules a background read for the repository matching scope when any flow in scope
// is due and returns immediately. It reports whether any discovered flow matches.
func (p *Poller) refreshScope(_ context.Context, scope func(discovery.Key) bool) bool {
	p.mu.Lock()
	var repo string
	var scopeKeys []discovery.Key
	for _, k := range p.found.Keys {
		if scope(k) {
			repo = k.Repository
			scopeKeys = append(scopeKeys, k)
		}
	}
	if len(scopeKeys) == 0 {
		p.mu.Unlock()
		return false
	}
	if p.stopped || p.bgCtx.Err() != nil {
		p.mu.Unlock()
		return true
	}
	if _, ok := p.inflight[repo]; ok {
		p.mu.Unlock()
		return true
	}
	if p.cfg.Now().Before(p.retryAt) {
		p.mu.Unlock()
		return true
	}
	due := false
	for _, k := range scopeKeys {
		if p.scopedDue(k, p.found.Issues[k]) {
			due = true
			break
		}
	}
	if !due {
		p.mu.Unlock()
		return true
	}
	p.scheduleScopeReadLocked(repo, nil)
	p.mu.Unlock()
	return true
}

// scheduleScopeReadLocked reserves repo in inflight, marks its flows refreshing, publishes a version
// bump, and launches a detached background batch read. Caller holds mu.
func (p *Poller) scheduleScopeReadLocked(repo string, forceKeys map[discovery.Key]bool) {
	var repoKeys []discovery.Key
	for _, k := range p.found.Keys {
		if k.Repository == repo {
			repoKeys = append(repoKeys, k)
		}
	}
	issues := make(map[discovery.Key][]discovery.Issue, len(repoKeys))
	for _, k := range repoKeys {
		issues[k] = p.found.Issues[k]
	}
	req, active := p.cache.partitionRepoForce(repo, repoKeys, issues, forceKeys)
	r := &repoRead{done: make(chan struct{})}
	p.inflight[repo] = r
	p.setRepoRefreshingLocked(repo, true)
	p.bumpAndNotifyLocked()
	bgCtx := p.bgCtx
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		p.executeRepoBatch(bgCtx, []repoBatchItem{{
			repo:   repo,
			req:    req,
			active: active,
			issues: issues,
			read:   r,
		}}, false)
	}()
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
	p.mu.Lock()
	p.snap.Progress = snapshot.Progress{Phase: snapshot.PhaseOwners}
	p.bumpAndNotifyLocked()
	p.mu.Unlock()

	owners, err := p.ownerCache.Get(ctx, p.cfg.Runner, p.cfg.Login)
	var found discovery.Result
	if err == nil {
		p.mu.Lock()
		p.snap.Progress = snapshot.Progress{Phase: snapshot.PhaseDiscovery}
		p.bumpAndNotifyLocked()
		p.mu.Unlock()

		found, err = discovery.Discover(ctx, p.cfg.Runner, owners)
	}
	if err != nil {
		p.mu.Lock()
		completed := p.cfg.Now()
		p.snap.PollCompletedAt = &completed
		p.snap.Progress = snapshot.Progress{Phase: snapshot.PhaseIdle}
		p.snap.Banner = err.Error()
		p.snap.BannerKind = bannerKind(err)
		if isRateLimit(err) {
			p.closeGateLocked()
		} else {
			p.rateLimitStreak = 0
			p.bumpAndNotifyLocked()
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
	order, grouped := groupByRepo(found.Keys)
	classifyAt := p.cfg.Now()
	fullRead := map[string]bool{}
	var probeTargets []probeTarget
	for _, repo := range order {
		directRead, needsProbe := p.cache.classifyRepo(repo, grouped[repo], found.Issues, classifyAt)
		switch {
		case directRead:
			fullRead[repo] = true
		case needsProbe:
			since, _ := p.cache.repoLastReadAt(repo)
			probeTargets = append(probeTargets, probeTarget{
				Repository: repo,
				Since:      since,
			})
		}
	}
	p.mu.Unlock()

	if len(probeTargets) > 0 && !p.gateClosed() {
		changed, err := probeRepos(ctx, p.cfg.Runner, probeTargets)
		if err != nil {
			if isRateLimit(err) {
				p.mu.Lock()
				completed := p.cfg.Now()
				p.snap.PollCompletedAt = &completed
				p.snap.Progress = snapshot.Progress{Phase: snapshot.PhaseIdle}
				p.snap.Banner = err.Error()
				p.snap.BannerKind = snapshot.BannerRateLimit
				p.closeGateLocked()
				p.mu.Unlock()
				p.nextAfterRateLimit(ctx)
				return true
			}
			for _, t := range probeTargets {
				fullRead[t.Repository] = true
			}
		} else {
			for repo, didChange := range changed {
				if didChange {
					fullRead[repo] = true
				}
			}
		}
	}

	p.mu.Lock()
	selectedTotal := 0
	for _, repo := range order {
		if !fullRead[repo] {
			continue
		}
		_, active := p.cache.partitionRepo(repo, grouped[repo], found.Issues)
		selectedTotal += len(active)
	}
	initialWarnings := append([]string{}, found.Warnings...)
	initialFlows := make([]snapshot.Flow, 0, len(found.Keys))
	initialRepos := []string{}
	for _, k := range found.Keys {
		if len(initialRepos) == 0 || initialRepos[len(initialRepos)-1] != k.Repository {
			initialRepos = append(initialRepos, k.Repository)
		}
		if f, cachedWarnings, ok := p.cache.get(k); ok {
			f.Unread = false
			_, inflight := p.inflight[k.Repository]
			f.Refreshing = inflight
			initialWarnings = append(initialWarnings, cachedWarnings...)
			initialFlows = append(initialFlows, f)
		} else {
			initialFlows = append(initialFlows, placeholderFlow(k, found.Issues[k], true))
		}
	}
	p.snap.State = snapshot.StateReady
	p.snap.Owners = owners
	p.snap.Warnings = initialWarnings
	p.snap.Flows = initialFlows
	p.snap.Repositories = initialRepos
	if selectedTotal > 0 {
		p.snap.Progress = snapshot.Progress{Phase: snapshot.PhaseReading, Done: 0, Total: selectedTotal}
	} else {
		p.snap.Progress = snapshot.Progress{Phase: snapshot.PhaseIdle}
	}
	p.bumpAndNotifyLocked()
	p.mu.Unlock()

	limitErr := p.readRepos(ctx, found.Keys, found.Issues, fullRead)

	p.mu.Lock()
	now := p.cfg.Now()
	warnings := append([]string{}, found.Warnings...)
	flows := make([]snapshot.Flow, 0, len(found.Keys))
	repos := []string{}
	for _, k := range found.Keys {
		if len(repos) == 0 || repos[len(repos)-1] != k.Repository {
			repos = append(repos, k.Repository)
		}
		_, inflight := p.inflight[k.Repository]
		if f, cachedWarnings, ok := p.cache.get(k); ok {
			f.Unread = false
			f.Refreshing = inflight
			warnings = append(warnings, cachedWarnings...)
			flows = append(flows, f)
		} else {
			flows = append(flows, placeholderFlow(k, found.Issues[k], inflight))
		}
	}
	p.snap.PollCompletedAt = &now
	p.snap.State = snapshot.StateReady
	p.snap.Source = snapshot.SourceLive
	p.snap.CachedAt = nil
	p.snap.Owners = owners
	p.snap.Warnings = warnings
	p.snap.Flows = flows
	p.snap.Repositories = repos
	p.snap.Progress = snapshot.Progress{Phase: snapshot.PhaseIdle}
	if limitErr == nil && !now.Before(p.retryAt) {
		p.rateLimitStreak = 0
		if p.snap.BannerKind == "" {
			p.snap.Banner = ""
		}
		p.clearExpiredBannerLocked(now)
	}
	p.bumpAndNotifyLocked()
	shouldSave := limitErr == nil && ctx.Err() == nil
	p.mu.Unlock()
	if shouldSave {
		p.saveCache()
	}
	return limitErr != nil
}

// groupByRepo groups keys by repository while preserving the input order of repositories and keys.
func groupByRepo(keys []discovery.Key) ([]string, map[string][]discovery.Key) {
	var order []string
	grouped := map[string][]discovery.Key{}
	for _, k := range keys {
		if _, ok := grouped[k.Repository]; !ok {
			order = append(order, k.Repository)
		}
		grouped[k.Repository] = append(grouped[k.Repository], k)
	}
	return order, grouped
}

// readRepos reads every repository selected in fullRead that has at least one flow needing a reread
// via flow.ReadBatch. It waits on any existing in-flight read for a repository before starting
// remaining reads, skips starting new calls while the gate is closed, and returns the first
// rate-limit error observed.
func (p *Poller) readRepos(ctx context.Context, keys []discovery.Key, issues map[discovery.Key][]discovery.Issue, fullRead map[string]bool) error {
	order, grouped := groupByRepo(keys)
	waited := map[string]bool{}
	attempted := map[string]bool{}
	for {
		p.mu.Lock()
		var waitOn []*repoRead
		var items []repoBatchItem
		for _, repo := range order {
			if waited[repo] || attempted[repo] || !fullRead[repo] {
				continue
			}
			repoKeys := grouped[repo]
			req, active := p.cache.partitionRepo(repo, repoKeys, issues)
			if len(active) == 0 {
				continue
			}
			if r, ok := p.inflight[repo]; ok {
				waited[repo] = true
				waitOn = append(waitOn, r)
				continue
			}
			repoIssues := make(map[discovery.Key][]discovery.Issue, len(repoKeys))
			for _, k := range repoKeys {
				repoIssues[k] = issues[k]
			}
			items = append(items, repoBatchItem{
				repo:   repo,
				req:    req,
				active: active,
				issues: repoIssues,
			})
		}
		if len(waitOn) > 0 {
			p.mu.Unlock()
			var limitErr error
			for _, r := range waitOn {
				<-r.done
				if isRateLimit(r.err) && limitErr == nil {
					limitErr = r.err
				}
			}
			if limitErr != nil {
				return limitErr
			}
			continue
		}
		if p.cfg.Now().Before(p.retryAt) || len(items) == 0 {
			p.mu.Unlock()
			return nil
		}
		chunk := items
		if len(chunk) > flow.MaxRepoAliases {
			chunk = chunk[:flow.MaxRepoAliases]
		}
		markedRefreshing := false
		for i := range chunk {
			r := &repoRead{done: make(chan struct{})}
			chunk[i].read = r
			p.inflight[chunk[i].repo] = r
			attempted[chunk[i].repo] = true
			if p.setRepoRefreshingLocked(chunk[i].repo, true) {
				markedRefreshing = true
			}
		}
		if markedRefreshing {
			p.bumpAndNotifyLocked()
		}
		p.mu.Unlock()
		if limitErr := p.executeRepoBatch(ctx, chunk, true); limitErr != nil {
			return limitErr
		}
	}
}

// executeRepoBatch runs one flow.ReadBatch call for items, caches results or errors, clears every
// item's inflight entry and closes its done channel unconditionally, publishes one bumped version
// for the completed chunk, and triggers rate-limit backoff when needed. Callers must already hold
// an inflight reservation for every item.
func (p *Poller) executeRepoBatch(ctx context.Context, items []repoBatchItem, advanceProgress bool) error {
	reqs := make([]flow.RepoRequest, len(items))
	for i, item := range items {
		reqs[i] = item.req
	}
	startedAt := p.cfg.Now().UTC().Truncate(time.Second)
	results, err := flow.ReadBatch(ctx, p.cfg.Runner, reqs)
	limited := isRateLimit(err)

	p.mu.Lock()
	now := p.cfg.Now()
	var updated []snapshot.Flow
	completed := 0
	batchSaved := false
	switch {
	case limited:
		p.snap.Banner = err.Error()
		p.snap.BannerKind = snapshot.BannerRateLimit
	case err != nil && ctx.Err() == nil:
		for _, item := range items {
			for _, k := range item.active {
				p.cache.recordError(k, item.issues[k], err, now)
				if f, _, ok := p.cache.get(k); ok {
					f.Refreshing = false
					f.Unread = false
					updated = append(updated, f)
				}
				completed++
			}
		}
	case err == nil:
		for _, item := range items {
			res, ok := results[item.repo]
			if !ok {
				continue
			}
			if res.Err != nil {
				for _, k := range item.active {
					p.cache.recordError(k, item.issues[k], res.Err, now)
					if f, _, ok := p.cache.get(k); ok {
						f.Refreshing = false
						f.Unread = false
						updated = append(updated, f)
					}
					completed++
				}
				continue
			}
			if ctx.Err() == nil {
				p.cache.setRepoLastRead(item.repo, startedAt)
				batchSaved = true
			}
			for _, k := range item.active {
				fres, exists := res.Flows[k.Slug]
				if !exists {
					continue
				}
				snapFlow := flowToSnapshot(k, fres)
				snapFlow.Refreshing = false
				snapFlow.Unread = false
				p.cache.put(k, item.issues[k], snapFlow, fres.Warnings, now)
				updated = append(updated, snapFlow)
				completed++
			}
		}
	}
	if len(updated) > 0 {
		p.replaceFlowsLocked(updated)
		if advanceProgress && p.snap.Progress.Phase == snapshot.PhaseReading {
			p.snap.Progress.Done += completed
		}
	}
	clearedRefreshing := false
	for _, item := range items {
		if p.setRepoRefreshingLocked(item.repo, false) {
			clearedRefreshing = true
		}
	}
	clearedBanner := false
	if !limited && ctx.Err() == nil {
		clearedBanner = p.clearExpiredBannerLocked(now)
	}
	for _, item := range items {
		item.read.err = err
		if err == nil {
			if res, ok := results[item.repo]; ok && res.Err != nil {
				item.read.err = res.Err
			}
		}
		delete(p.inflight, item.repo)
	}
	if limited {
		p.closeGateLocked()
	} else if len(updated) > 0 || clearedRefreshing || clearedBanner {
		p.bumpAndNotifyLocked()
	}
	p.mu.Unlock()
	for _, item := range items {
		close(item.read.done)
	}
	if batchSaved && !limited {
		p.saveCache()
	}

	if limited {
		p.nextAfterRateLimit(ctx)
		return err
	}
	return nil
}

// setRepoRefreshingLocked updates Refreshing for every flow belonging to repo by building a new
// p.snap.Flows slice so readers of earlier snapshots never observe mutations. Caller holds mu.
func (p *Poller) setRepoRefreshingLocked(repo string, refreshing bool) bool {
	changed := false
	for _, f := range p.snap.Flows {
		if f.Repository == repo && f.Refreshing != refreshing {
			changed = true
			break
		}
	}
	if !changed {
		return false
	}
	flows := make([]snapshot.Flow, len(p.snap.Flows))
	for i, f := range p.snap.Flows {
		if f.Repository == repo {
			f.Refreshing = refreshing
		}
		flows[i] = f
	}
	p.snap.Flows = flows
	return true
}

// replaceFlowsLocked updates p.snap.Flows with every entry in updated, preserving existing order
// and appending any missing keys. It builds a new slice so readers of an earlier Snapshot never
// see a change. Caller holds mu.
func (p *Poller) replaceFlowsLocked(updated []snapshot.Flow) {
	if len(updated) == 0 {
		return
	}
	byKey := make(map[string]snapshot.Flow, len(updated))
	for _, f := range updated {
		byKey[f.Key] = f
	}
	seen := make(map[string]bool, len(updated))
	flows := make([]snapshot.Flow, 0, len(p.snap.Flows)+len(updated))
	for _, old := range p.snap.Flows {
		if next, ok := byKey[old.Key]; ok {
			flows = append(flows, next)
			seen[old.Key] = true
		} else {
			flows = append(flows, old)
		}
	}
	for _, next := range updated {
		if !seen[next.Key] {
			flows = append(flows, next)
		}
	}
	p.snap.Flows = flows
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
	p.bumpAndNotifyLocked()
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
func (p *Poller) clearExpiredBannerLocked(now time.Time) bool {
	if p.snap.BannerKind == snapshot.BannerRateLimit && !now.Before(p.retryAt) {
		p.snap.Banner = ""
		p.snap.BannerKind = ""
		return true
	}
	return false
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
	}
	if (kind == snapshot.KindTicket || kind == snapshot.KindBug) && len(iss.Blockers) > 0 {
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
	return a
}

func placeholderFlow(k discovery.Key, issues []discovery.Issue, refreshing bool) snapshot.Flow {
	return snapshot.Flow{
		Key:        k.String(),
		Repository: k.Repository,
		Slug:       k.Slug,
		Badges:     []snapshot.Badge{},
		Artifacts:  discoveredArtifacts(issues),
		Refreshing: refreshing,
		Unread:     true,
	}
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
