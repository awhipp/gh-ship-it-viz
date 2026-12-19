package poller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

const diskCacheVersion = 1

type diskCache struct {
	Version         int                  `json:"version"`
	SavedAt         time.Time            `json:"savedAt"`
	Owners          []string             `json:"owners"`
	Discovery       diskDiscovery        `json:"discovery"`
	Flows           []diskFlowEntry      `json:"flows"`
	RepoLastRead    map[string]time.Time `json:"repoLastRead"`
	PollCompletedAt *time.Time           `json:"pollCompletedAt"`
	Warnings        []string             `json:"warnings"`
}

type diskDiscovery struct {
	Keys   []discovery.Key              `json:"keys"`
	Issues map[string][]discovery.Issue `json:"issues"`
}

type diskIssueStamp struct {
	Number    int    `json:"number"`
	Label     string `json:"label"`
	State     string `json:"state"`
	UpdatedAt string `json:"updatedAt"`
}

type diskFlowEntry struct {
	Key      discovery.Key    `json:"key"`
	Flow     snapshot.Flow    `json:"flow"`
	Warnings []string         `json:"warnings"`
	Stamps   []diskIssueStamp `json:"stamps"`
	Settled  bool             `json:"settled"`
	ReadAt   time.Time        `json:"readAt"`
}

func saveDiskCache(path string, data diskCache) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "cache-v1-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(payload); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func loadDiskCache(path string) (diskCache, bool) {
	body, err := os.ReadFile(path)
	if err != nil {
		return diskCache{}, false
	}
	var dc diskCache
	if err := json.Unmarshal(body, &dc); err != nil {
		return diskCache{}, false
	}
	if dc.Version != diskCacheVersion {
		return diskCache{}, false
	}
	return dc, true
}

func buildDiskCache(now time.Time, snap snapshot.Snapshot, found discovery.Result, cache *flowCache) diskCache {
	keys := make([]discovery.Key, len(found.Keys))
	copy(keys, found.Keys)

	issues := make(map[string][]discovery.Issue, len(found.Issues))
	for k, list := range found.Issues {
		cp := make([]discovery.Issue, len(list))
		copy(cp, list)
		issues[k.String()] = cp
	}

	cache.mu.Lock()
	flows := make([]diskFlowEntry, 0, len(cache.entries))
	for k, entry := range cache.entries {
		f := entry.flow
		f.Refreshing = false
		stamps := make([]diskIssueStamp, 0, len(entry.stamps))
		for ik, st := range entry.stamps {
			stamps = append(stamps, diskIssueStamp{
				Number:    ik.number,
				Label:     ik.label,
				State:     st.state,
				UpdatedAt: st.updatedAt,
			})
		}
		flows = append(flows, diskFlowEntry{
			Key:      k,
			Flow:     f,
			Warnings: append([]string{}, entry.warnings...),
			Stamps:   stamps,
			Settled:  entry.settled,
			ReadAt:   entry.readAt,
		})
	}
	repoLastRead := make(map[string]time.Time, len(cache.repoLastRead))
	for repo, at := range cache.repoLastRead {
		repoLastRead[repo] = at
	}
	cache.mu.Unlock()

	var pollCompletedAt *time.Time
	if snap.PollCompletedAt != nil {
		cp := *snap.PollCompletedAt
		pollCompletedAt = &cp
	}

	owners := make([]string, len(snap.Owners))
	copy(owners, snap.Owners)
	warnings := make([]string, len(snap.Warnings))
	copy(warnings, snap.Warnings)

	return diskCache{
		Version: diskCacheVersion,
		SavedAt: now,
		Owners:  owners,
		Discovery: diskDiscovery{
			Keys:   keys,
			Issues: issues,
		},
		Flows:           flows,
		RepoLastRead:    repoLastRead,
		PollCompletedAt: pollCompletedAt,
		Warnings:        warnings,
	}
}

func hydrateDiskCache(dc diskCache) (discovery.Result, *flowCache, snapshot.Snapshot) {
	keys := make([]discovery.Key, len(dc.Discovery.Keys))
	copy(keys, dc.Discovery.Keys)

	issues := make(map[discovery.Key][]discovery.Issue, len(keys))
	for _, k := range keys {
		if list, ok := dc.Discovery.Issues[k.String()]; ok {
			cp := make([]discovery.Issue, len(list))
			copy(cp, list)
			issues[k] = cp
		}
	}
	found := discovery.Result{
		Keys:     keys,
		Issues:   issues,
		Warnings: []string{},
	}

	cache := newFlowCache()
	for _, entry := range dc.Flows {
		f := entry.Flow
		f.Refreshing = false
		f.Unread = false
		if f.Badges == nil {
			f.Badges = []snapshot.Badge{}
		}
		if f.Artifacts == nil {
			f.Artifacts = []snapshot.Artifact{}
		}
		stamps := make(map[issueKey]issueStamp, len(entry.Stamps))
		for _, st := range entry.Stamps {
			stamps[issueKey{number: st.Number, label: st.Label}] = issueStamp{
				state:     st.State,
				updatedAt: st.UpdatedAt,
			}
		}
		cache.entries[entry.Key] = cacheEntry{
			flow:     f,
			warnings: append([]string{}, entry.Warnings...),
			stamps:   stamps,
			settled:  entry.Settled,
			readAt:   entry.ReadAt,
		}
	}
	for repo, at := range dc.RepoLastRead {
		cache.repoLastRead[repo] = at
	}

	repos := []string{}
	seenRepo := make(map[string]bool)
	flows := make([]snapshot.Flow, 0, len(keys))
	for _, k := range keys {
		if !seenRepo[k.Repository] {
			seenRepo[k.Repository] = true
			repos = append(repos, k.Repository)
		}
		if f, _, ok := cache.get(k); ok {
			f.Refreshing = false
			f.Unread = false
			flows = append(flows, f)
		} else {
			flows = append(flows, placeholderFlow(k, found.Issues[k], false))
		}
	}

	savedAt := dc.SavedAt
	var pollCompletedAt *time.Time
	if dc.PollCompletedAt != nil {
		cp := *dc.PollCompletedAt
		pollCompletedAt = &cp
	}
	owners := make([]string, len(dc.Owners))
	copy(owners, dc.Owners)
	warnings := make([]string, len(dc.Warnings))
	copy(warnings, dc.Warnings)

	snap := snapshot.Snapshot{
		Version:         1,
		Progress:        snapshot.Progress{Phase: snapshot.PhaseIdle},
		State:           snapshot.StateReady,
		Source:          snapshot.SourceCache,
		CachedAt:        &savedAt,
		PollCompletedAt: pollCompletedAt,
		Owners:          owners,
		Repositories:    repos,
		Warnings:        warnings,
		Flows:           flows,
	}
	return found, cache, snap
}
