package poller

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/discovery"
	"github.com/awhipp/gh-ship-it-viz/internal/flow"
	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

func TestSaveAndLoadDiskCacheRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "octocat", "cache-v1.json")
	savedAt := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	completedAt := savedAt.Add(-time.Minute)
	readAt := savedAt.Add(-30 * time.Second)
	stageName := stage.Implement
	key := discovery.Key{Repository: "acme/api", Slug: "alpha"}

	want := diskCache{
		Version: 1,
		SavedAt: savedAt,
		Owners:  []string{"octocat", "acme"},
		Discovery: diskDiscovery{
			Keys: []discovery.Key{key},
			Issues: map[string][]discovery.Issue{
				key.String(): {
					{Number: 10, Title: "[alpha] Spec", URL: "https://example.com/10", State: "OPEN", UpdatedAt: "2026-12-18T11:00:00Z", Label: "ship-it:spec"},
				},
			},
		},
		Flows: []diskFlowEntry{
			{
				Key: key,
				Flow: snapshot.Flow{
					Key:        key.String(),
					Repository: key.Repository,
					Slug:       key.Slug,
					Stage:      &stageName,
					Badges:     []snapshot.Badge{{Text: "PR open"}},
					Artifacts:  []snapshot.Artifact{{Number: 10, Title: "[alpha] Spec", State: "OPEN", Kind: snapshot.KindSpec, Labels: []string{"ship-it:spec"}}},
				},
				Warnings: []string{"w-flow"},
				Stamps: []diskIssueStamp{
					{Number: 10, Label: "ship-it:spec", State: "OPEN", UpdatedAt: "2026-12-18T11:00:00Z"},
				},
				Settled: false,
				ReadAt:  readAt,
			},
		},
		RepoLastRead:    map[string]time.Time{"acme/api": readAt},
		PollCompletedAt: &completedAt,
		Warnings:        []string{"w-top"},
	}

	if err := saveDiskCache(path, want); err != nil {
		t.Fatalf("saveDiskCache: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat cache file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("cache file mode = %o, want 0600", mode)
		}
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("readdir cache dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "cache-v1.json" {
		t.Errorf("cache dir entries = %v, want only cache-v1.json (no leftover temp files)", entries)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read cache file: %v", err)
	}
	lower := strings.ToLower(string(raw))
	for _, forbidden := range []string{`"token"`, `"credential"`, `"authorization"`, `"ghp_"`, `"gho_"`} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("cache JSON contains forbidden field/value %s: %s", forbidden, raw)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal raw JSON: %v", err)
	}
	for _, wantKey := range []string{"version", "savedAt", "owners", "discovery", "flows", "repoLastRead", "pollCompletedAt", "warnings"} {
		if _, ok := fields[wantKey]; !ok {
			t.Errorf("cache JSON missing key %q: %s", wantKey, raw)
		}
	}

	got, ok := loadDiskCache(path)
	if !ok {
		t.Fatal("loadDiskCache returned false, want true")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("loaded cache = %+v, want %+v", got, want)
	}
}

func TestLoadDiskCacheIgnoresMissingCorruptUnreadableAndWrongVersion(t *testing.T) {
	dir := t.TempDir()

	if _, ok := loadDiskCache(filepath.Join(dir, "missing.json")); ok {
		t.Error("missing file returned ok=true, want false")
	}

	if _, ok := loadDiskCache(dir); ok {
		t.Error("unreadable directory path returned ok=true, want false")
	}

	corrupt := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corrupt, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, ok := loadDiskCache(corrupt); ok {
		t.Error("corrupt JSON returned ok=true, want false")
	}

	wrongVersion := filepath.Join(dir, "v2.json")
	if err := os.WriteFile(wrongVersion, []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatalf("write wrong version file: %v", err)
	}
	if _, ok := loadDiskCache(wrongVersion); ok {
		t.Error("wrong version returned ok=true, want false")
	}

	zeroVersion := filepath.Join(dir, "v0.json")
	if err := os.WriteFile(zeroVersion, []byte(`{"savedAt":"2026-12-18T12:00:00Z"}`), 0o600); err != nil {
		t.Fatalf("write missing version file: %v", err)
	}
	if _, ok := loadDiskCache(zeroVersion); ok {
		t.Error("missing version returned ok=true, want false")
	}
}

func TestPollerWarmStartHydrationAndLiveTransition(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "alice", "cache-v1.json")
	otherPath := filepath.Join(dir, "bob", "cache-v1.json")

	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: t0}
	runner := &fakeRunner{clock: clock}

	cold := New(Config{
		Runner:    runner,
		Login:     "alice",
		Interval:  60 * time.Second,
		CachePath: cachePath,
		Now:       clock.Now,
		Wait:      clock.Wait,
	})
	if initSnap := cold.Snapshot(); initSnap.State != snapshot.StatePending || initSnap.Source != snapshot.SourceLive || initSnap.CachedAt != nil {
		t.Fatalf("cold initial snapshot = state:%q source:%q cachedAt:%v, want pending/live/nil", initSnap.State, initSnap.Source, initSnap.CachedAt)
	}

	cold.poll(context.Background())

	coldSnap := cold.Snapshot()
	if coldSnap.State != snapshot.StateReady || coldSnap.Source != snapshot.SourceLive || coldSnap.CachedAt != nil {
		t.Fatalf("cold post-poll snapshot = state:%q source:%q cachedAt:%v, want ready/live/nil", coldSnap.State, coldSnap.Source, coldSnap.CachedAt)
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("expected cache file at %s after cold poll: %v", cachePath, err)
	}
	if _, err := os.Stat(otherPath); !os.IsNotExist(err) {
		t.Fatalf("expected no cache file for other login at %s", otherPath)
	}

	// Second login with its own empty cache path starts cold.
	other := New(Config{
		Runner:    runner,
		Login:     "bob",
		Interval:  60 * time.Second,
		CachePath: otherPath,
		Now:       clock.Now,
		Wait:      clock.Wait,
	})
	if otherSnap := other.Snapshot(); otherSnap.State != snapshot.StatePending || otherSnap.Source != snapshot.SourceLive {
		t.Fatalf("other login snapshot = state:%q source:%q, want pending/live", otherSnap.State, otherSnap.Source)
	}

	// Warm start for alice hydrates immediately before any GitHub call.
	t1 := t0.Add(2 * time.Hour)
	warmClock := &fakeClock{now: t1}
	blockingRunner := &gateRunner{inner: &fakeRunner{clock: warmClock}, entered: make(chan struct{}), release: make(chan struct{})}
	warm := New(Config{
		Runner:    blockingRunner,
		Login:     "alice",
		Interval:  60 * time.Second,
		CachePath: cachePath,
		Now:       warmClock.Now,
		Wait:      warmClock.Wait,
	})

	warmSnap := warm.Snapshot()
	if warmSnap.State != snapshot.StateReady {
		t.Fatalf("warm state = %q, want ready", warmSnap.State)
	}
	if warmSnap.Source != snapshot.SourceCache {
		t.Fatalf("warm source = %q, want cache", warmSnap.Source)
	}
	if warmSnap.CachedAt == nil || !warmSnap.CachedAt.Equal(t0) {
		t.Fatalf("warm cachedAt = %v, want %v", warmSnap.CachedAt, t0)
	}
	if warmSnap.Version != 1 {
		t.Fatalf("warm version = %d, want 1", warmSnap.Version)
	}
	if !reflect.DeepEqual(warmSnap.Repositories, coldSnap.Repositories) || len(warmSnap.Flows) != len(coldSnap.Flows) {
		t.Fatalf("warm repos/flows = %v/%d, want %v/%d", warmSnap.Repositories, len(warmSnap.Flows), coldSnap.Repositories, len(coldSnap.Flows))
	}
	for _, f := range warmSnap.Flows {
		if f.Refreshing {
			t.Errorf("warm flow %s has refreshing=true, want false", f.Key)
		}
	}

	// Start the first live poll and verify source stays "cache" until completion.
	done := make(chan struct{})
	go func() {
		warm.poll(context.Background())
		close(done)
	}()

	<-blockingRunner.entered
	during := warm.Snapshot()
	if during.Source != snapshot.SourceCache || during.CachedAt == nil || !during.CachedAt.Equal(t0) {
		t.Errorf("snapshot during first live poll = source:%q cachedAt:%v, want cache/%v", during.Source, during.CachedAt, t0)
	}

	close(blockingRunner.release)
	<-done

	after := warm.Snapshot()
	if after.Source != snapshot.SourceLive || after.CachedAt != nil {
		t.Errorf("snapshot after first live poll = source:%q cachedAt:%v, want live/nil", after.Source, after.CachedAt)
	}
}

func TestPollerSavesCacheAfterRepoBatchUpdate(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "alice", "cache-v1.json")
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: t0}
	nodes := make([]map[string]any, flow.MaxRepoAliases+1)
	for i := range nodes {
		repo := fmt.Sprintf("acme/repo-%02d", i)
		nodes[i] = map[string]any{
			"repository": map[string]string{"nameWithOwner": repo},
			"number":     i + 1,
			"title":      "[alpha] Spec",
			"url":        fmt.Sprintf("https://github.com/%s/issues/%d", repo, i+1),
			"state":      "OPEN",
			"updatedAt":  "2026-12-18T09:00:00Z",
			"labels":     map[string]any{"nodes": []map[string]string{{"name": "ship-it:spec"}}},
		}
	}
	searchBody, err := json.Marshal(map[string]any{
		"data": map[string]any{
			"c0": map[string]any{
				"issueCount": len(nodes),
				"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
				"nodes":      nodes,
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal search fixture: %v", err)
	}
	inner := &fakeRunner{
		clock:        clock,
		searchResult: &ghrunner.Result{Stdout: searchBody},
	}
	waitSecondRepo := &batchSaveRunner{inner: inner, cachePath: cachePath, t: t}

	p := New(Config{
		Runner:    waitSecondRepo,
		Login:     "alice",
		Interval:  60 * time.Second,
		CachePath: cachePath,
		Now:       clock.Now,
		Wait:      clock.Wait,
	})
	p.poll(context.Background())

	if waitSecondRepo.issueCalls < 2 {
		t.Fatalf("issue batch calls = %d, want at least 2", waitSecondRepo.issueCalls)
	}
	if !waitSecondRepo.sawCacheAfterFirstBatch {
		t.Fatal("expected disk cache file to be saved immediately after the first successful repo batch")
	}
}

type gateRunner struct {
	inner   ghrunner.Runner
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gateRunner) Run(ctx context.Context, args ...string) (ghrunner.Result, error) {
	g.once.Do(func() {
		close(g.entered)
		<-g.release
	})
	return g.inner.Run(ctx, args...)
}

type batchSaveRunner struct {
	inner                   ghrunner.Runner
	cachePath               string
	t                       *testing.T
	issueCalls              int
	sawCacheAfterFirstBatch bool
}

func (b *batchSaveRunner) Run(ctx context.Context, args ...string) (ghrunner.Result, error) {
	if args[0] == "api" && len(args) > 1 && args[1] == "graphql" {
		if graphqlPhase(graphqlVars(args)["query"]) == "issues" {
			b.issueCalls++
			if b.issueCalls == 2 {
				if _, ok := loadDiskCache(b.cachePath); ok {
					b.sawCacheAfterFirstBatch = true
				}
			}
		}
	}
	return b.inner.Run(ctx, args...)
}
