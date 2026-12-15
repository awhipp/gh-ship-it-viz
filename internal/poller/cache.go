package poller

import (
	"strings"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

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
}

// flowCache retains each discovered flow's last successful read in memory for the process lifetime.
type flowCache struct {
	entries map[discovery.Key]cacheEntry
}

func newFlowCache() *flowCache {
	return &flowCache{entries: make(map[discovery.Key]cacheEntry)}
}

// needsReread reports whether k must be reread given its latest discovered map and spec issues.
func (c *flowCache) needsReread(k discovery.Key, discovered []discovery.Issue) bool {
	entry, ok := c.entries[k]
	if !ok || !entry.settled || entry.flow.ReadError != "" {
		return true
	}
	return !stampsEqual(entry.stamps, buildStamps(discovered))
}

// get returns the cached flow snapshot and its warnings.
func (c *flowCache) get(k discovery.Key) (snapshot.Flow, []string, bool) {
	entry, ok := c.entries[k]
	if !ok {
		return snapshot.Flow{}, nil, false
	}
	return entry.flow, entry.warnings, true
}

// put stores a successful flow read alongside the discovery stamps seen when it was read.
func (c *flowCache) put(k discovery.Key, discovered []discovery.Issue, f snapshot.Flow, warnings []string) {
	c.entries[k] = cacheEntry{
		flow:     f,
		warnings: append([]string(nil), warnings...),
		stamps:   buildStamps(discovered),
		settled:  isSettled(f),
	}
}

// recordError returns the flow to publish after a read failure. When earlier data exists, it
// preserves that data with ReadError set and retains the last successful discovery stamps so
// the next poll retries; otherwise it lists the flow with a null stage and discovered links.
func (c *flowCache) recordError(k discovery.Key, discovered []discovery.Issue, err error) (snapshot.Flow, []string) {
	if entry, ok := c.entries[k]; ok {
		f := entry.flow
		f.ReadError = err.Error()
		entry.flow = f
		c.entries[k] = entry
		return f, entry.warnings
	}
	return snapshot.Flow{
		Key:        k.String(),
		Repository: k.Repository,
		Slug:       k.Slug,
		Badges:     []snapshot.Badge{},
		Artifacts:  discoveredArtifacts(discovered),
		ReadError:  err.Error(),
	}, nil
}

// prune drops cached entries for flow keys absent from the latest discovery result.
func (c *flowCache) prune(keys []discovery.Key) {
	keep := make(map[discovery.Key]struct{}, len(keys))
	for _, k := range keys {
		keep[k] = struct{}{}
	}
	for k := range c.entries {
		if _, ok := keep[k]; !ok {
			delete(c.entries, k)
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
