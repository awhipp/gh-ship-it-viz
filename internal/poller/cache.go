package poller

import (
	"strings"
	"sync"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/flow"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

// safetyNetInterval is how long an unsettled repository may rely on change probes before a full read.
const safetyNetInterval = 10 * time.Minute

type issueKey struct {
	number int
	label  string
}

type issueStamp struct {
	state     string
	updatedAt string
}

type cacheEntry struct {
	flow     snapshot.Flow
	warnings []string
	stamps   map[issueKey]issueStamp
	settled  bool
	readAt   time.Time
}

// flowCache retains each discovered flow's last read in memory for the process lifetime.
type flowCache struct {
	mu           sync.Mutex
	entries      map[discovery.Key]cacheEntry
	repoLastRead map[string]time.Time
}

func newFlowCache() *flowCache {
	return &flowCache{
		entries:      make(map[discovery.Key]cacheEntry),
		repoLastRead: make(map[string]time.Time),
	}
}

// repoLastReadAt returns the recorded start time of repo's last successful full read.
func (c *flowCache) repoLastReadAt(repo string) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	at, ok := c.repoLastRead[repo]
	return at, ok
}

// setRepoLastRead records the start time of repo's latest successful full read.
func (c *flowCache) setRepoLastRead(repo string, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.repoLastRead[repo] = at
}

// classifyRepo reports whether repo requires a direct full read or a lightweight change probe.
// Repositories whose flows are all settled with unchanged discovery stamps and no read error return (false, false).
func (c *flowCache) classifyRepo(repo string, keys []discovery.Key, discovered map[discovery.Key][]discovery.Issue, now time.Time) (directRead bool, needsProbe bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	hasUnsettled := false
	for _, k := range keys {
		entry, ok := c.entries[k]
		if !ok || entry.flow.ReadError != "" {
			return true, false
		}
		if entry.settled {
			if !stampsEqual(entry.stamps, buildStamps(discovered[k])) {
				return true, false
			}
			continue
		}
		hasUnsettled = true
	}
	if hasUnsettled {
		lastReadAt, ok := c.repoLastRead[repo]
		if !ok || now.Sub(lastReadAt) >= safetyNetInterval {
			return true, false
		}
		return false, true
	}
	return false, false
}

// needsReread reports whether k must be reread given its latest discovered map and spec issues.
func (c *flowCache) needsReread(k discovery.Key, discovered []discovery.Issue) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[k]
	if !ok || !entry.settled || entry.flow.ReadError != "" {
		return true
	}
	return !stampsEqual(entry.stamps, buildStamps(discovered))
}

// partitionRepo builds a flow.RepoRequest for repo and returns the keys requiring a reread.
// Cached settled flows with no ReadError and unchanged discovery stamps are placed in SkipSlugs.
func (c *flowCache) partitionRepo(repo string, keys []discovery.Key, discovered map[discovery.Key][]discovery.Issue) (flow.RepoRequest, []discovery.Key) {
	return c.partitionRepoForce(repo, keys, discovered, nil)
}

// partitionRepoForce builds a flow.RepoRequest for repo and returns the keys requiring a reread.
// Keys present in forceKeys are never placed in SkipSlugs and are always reread.
func (c *flowCache) partitionRepoForce(repo string, keys []discovery.Key, discovered map[discovery.Key][]discovery.Issue, forceKeys map[discovery.Key]bool) (flow.RepoRequest, []discovery.Key) {
	c.mu.Lock()
	defer c.mu.Unlock()
	req := flow.RepoRequest{
		Repository: repo,
		Slugs:      make([]string, 0, len(keys)),
	}
	var active []discovery.Key
	for _, k := range keys {
		req.Slugs = append(req.Slugs, k.Slug)
		if !forceKeys[k] {
			entry, ok := c.entries[k]
			if ok && entry.settled && entry.flow.ReadError == "" && stampsEqual(entry.stamps, buildStamps(discovered[k])) {
				if req.SkipSlugs == nil {
					req.SkipSlugs = map[string]bool{}
				}
				req.SkipSlugs[k.Slug] = true
				continue
			}
		}
		active = append(active, k)
	}
	return req, active
}

// get returns the cached flow snapshot and its warnings.
func (c *flowCache) get(k discovery.Key) (snapshot.Flow, []string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[k]
	if !ok {
		return snapshot.Flow{}, nil, false
	}
	return entry.flow, entry.warnings, true
}

// age reports how long before now k was last read. It returns false when k has no entry.
func (c *flowCache) age(k discovery.Key, now time.Time) (time.Duration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[k]
	return now.Sub(entry.readAt), ok
}

// put stores a successful flow read alongside the discovery stamps seen when it was read.
func (c *flowCache) put(k discovery.Key, discovered []discovery.Issue, f snapshot.Flow, warnings []string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[k] = cacheEntry{
		flow:     f,
		warnings: append([]string(nil), warnings...),
		stamps:   buildStamps(discovered),
		settled:  isSettled(f),
		readAt:   now,
	}
}

// recordError stores the flow to publish after a read failure. When earlier data exists, it keeps
// that data with ReadError set and its last successful discovery stamps, so the next read retries.
// Otherwise it stores the flow with a null stage and the discovered links.
func (c *flowCache) recordError(k discovery.Key, discovered []discovery.Issue, err error, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[k]
	if !ok {
		entry = cacheEntry{flow: snapshot.Flow{
			Key:        k.String(),
			Repository: k.Repository,
			Slug:       k.Slug,
			Badges:     []snapshot.Badge{},
			Artifacts:  discoveredArtifacts(discovered),
		}}
	}
	entry.flow.ReadError = err.Error()
	entry.readAt = now
	c.entries[k] = entry
}

// prune drops cached entries and repoLastRead timestamps absent from the latest discovery result.
func (c *flowCache) prune(keys []discovery.Key) {
	c.mu.Lock()
	defer c.mu.Unlock()
	keep := make(map[discovery.Key]struct{}, len(keys))
	keepRepos := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		keep[k] = struct{}{}
		keepRepos[k.Repository] = struct{}{}
	}
	for k := range c.entries {
		if _, ok := keep[k]; !ok {
			delete(c.entries, k)
		}
	}
	for repo := range c.repoLastRead {
		if _, ok := keepRepos[repo]; !ok {
			delete(c.repoLastRead, repo)
		}
	}
}

// isSettled reports whether a flow is Merged/Closed and its selected pull request is not OPEN.
func isSettled(f snapshot.Flow) bool {
	if f.Stage == nil || *f.Stage != stage.MergedClosed {
		return false
	}
	if f.PullRequest != nil && strings.EqualFold(f.PullRequest.State, "OPEN") {
		return false
	}
	return true
}

func buildStamps(issues []discovery.Issue) map[issueKey]issueStamp {
	stamps := make(map[issueKey]issueStamp, len(issues))
	for _, iss := range issues {
		stamps[issueKey{number: iss.Number, label: iss.Label}] = issueStamp{
			state:     iss.State,
			updatedAt: iss.UpdatedAt,
		}
	}
	return stamps
}

func stampsEqual(a, b map[issueKey]issueStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		if vb, ok := b[k]; !ok || va != vb {
			return false
		}
	}
	return true
}
