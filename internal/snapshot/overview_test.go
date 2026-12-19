package snapshot

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

func strPtr(s string) *string { return &s }

func TestBuildOverviewCountsPerRepoAndTotals(t *testing.T) {
	s := Snapshot{
		State:        StateReady,
		Repositories: []string{"acme/api", "acme/web"},
		Flows: []Flow{
			{
				Repository: "acme/api", Slug: "a", Stage: strPtr(stage.Plan),
				TicketCounts: &TicketCounts{Open: 2},
				Artifacts: []Artifact{
					{Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{State: "OPEN"}}},
					{Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{State: "CLOSED"}}},
				},
			},
			{
				Repository: "acme/api", Slug: "b", Stage: strPtr(stage.MergedClosed),
				TicketCounts: &TicketCounts{Open: 1},
			},
			{
				Repository: "acme/web", Slug: "c",
				Artifacts: []Artifact{{Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{State: "OPEN"}}}},
			},
			{
				Repository: "acme/web", Slug: "d", Stage: strPtr(stage.AwaitingMerge),
				TicketCounts: &TicketCounts{Open: 3},
			},
		},
	}

	o := BuildOverview(s)

	wantTotals := Counts{
		ActiveFlows:       3,
		FlowsByStage:      map[string]int{stage.Plan: 1, unknownStage: 1, stage.AwaitingMerge: 1},
		OpenTickets:       6,
		BlockedTickets:    1,
		AwaitingHumanGate: 1,
	}
	if o.Totals.Repos != 2 || !reflect.DeepEqual(o.Totals.Counts, wantTotals) {
		t.Errorf("totals = %+v, want repos 2 and counts %+v", o.Totals, wantTotals)
	}

	wantRepos := []RepoSummary{
		{Repository: "acme/api", Counts: Counts{
			ActiveFlows:    1,
			FlowsByStage:   map[string]int{stage.Plan: 1},
			OpenTickets:    3,
			BlockedTickets: 1,
		}},
		{Repository: "acme/web", Counts: Counts{
			ActiveFlows:       2,
			FlowsByStage:      map[string]int{unknownStage: 1, stage.AwaitingMerge: 1},
			OpenTickets:       3,
			AwaitingHumanGate: 1,
		}},
	}
	if !reflect.DeepEqual(o.Repositories, wantRepos) {
		t.Errorf("repositories = %+v, want %+v", o.Repositories, wantRepos)
	}
}

func TestBuildOverviewPassesEnvelopeThrough(t *testing.T) {
	completed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	next := completed.Add(time.Minute)
	s := Snapshot{
		Version:         7,
		Progress:        Progress{Phase: PhaseReading, Done: 2, Total: 5},
		Paused:          true,
		State:           StateReady,
		Source:          SourceCache,
		CachedAt:        &completed,
		PollCompletedAt: &completed,
		NextPollAt:      &next,
		Banner:          "rate limited",
		BannerKind:      BannerRateLimit,
		Owners:          []string{"acme"},
		Warnings:        []string{"w1"},
		Drift:           Drift{Status: DriftChanged, PinnedVersion: "v1", LatestVersion: "v2"},
	}

	o := BuildOverview(s)

	if o.Version != s.Version || o.Progress != s.Progress || o.Paused != s.Paused || o.Source != s.Source || o.CachedAt != s.CachedAt {
		t.Errorf("version/progress/paused/source/cachedAt = %d %+v %v %q %v, want %d %+v %v %q %v", o.Version, o.Progress, o.Paused, o.Source, o.CachedAt, s.Version, s.Progress, s.Paused, s.Source, s.CachedAt)
	}
	if o.State != s.State || o.Banner != s.Banner || o.BannerKind != s.BannerKind {
		t.Errorf("state or banner = %q %q %q, want %q %q %q", o.State, o.Banner, o.BannerKind, s.State, s.Banner, s.BannerKind)
	}
	if !reflect.DeepEqual(o.Owners, s.Owners) || !reflect.DeepEqual(o.Warnings, s.Warnings) || o.Drift != s.Drift {
		t.Errorf("owners, warnings, or drift not passed through: %+v", o)
	}
	ev := EventOf(s)
	if ev.Version != 7 || ev.Progress != s.Progress || !ev.Paused || ev.Banner != s.Banner || ev.BannerKind != s.BannerKind || ev.PollCompletedAt != &completed || ev.NextPollAt != &next {
		t.Errorf("EventOf = %+v, want matching snapshot metadata", ev)
	}
	body, err := json.Marshal(o)
	if err != nil {
		t.Fatalf("marshal overview: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal overview: %v", err)
	}
	if raw["version"] != float64(7) || raw["paused"] != true || raw["source"] != SourceCache || raw["cachedAt"] != "2026-01-02T03:04:05Z" {
		t.Errorf("overview JSON version/paused/source/cachedAt = %v/%v/%v/%v, want 7/true/cache/2026-01-02T03:04:05Z", raw["version"], raw["paused"], raw["source"], raw["cachedAt"])
	}
	prog, ok := raw["progress"].(map[string]any)
	if !ok || prog["phase"] != PhaseReading || prog["done"] != float64(2) || prog["total"] != float64(5) {
		t.Errorf("overview JSON progress = %v, want reading 2/5", raw["progress"])
	}
}

func TestBuildOverviewPendingHasNoNilCollections(t *testing.T) {
	p := Pending{}.Snapshot()
	if p.Progress != (Progress{Phase: PhaseIdle}) {
		t.Errorf("pending progress = %+v, want idle 0/0", p.Progress)
	}
	if p.Source != SourceLive || p.CachedAt != nil {
		t.Errorf("pending source/cachedAt = %q/%v, want live/nil", p.Source, p.CachedAt)
	}
	o := BuildOverview(p)

	if o.Repositories == nil {
		t.Errorf("repositories is nil, want an empty slice")
	}
	if o.Totals.FlowsByStage == nil {
		t.Errorf("flowsByStage is nil, want an empty map")
	}
}

func TestBuildOverviewComparesStatesCaseInsensitively(t *testing.T) {
	o := BuildOverview(Snapshot{
		State: StateReady,
		Flows: []Flow{{
			Repository: "acme/api", Slug: "a", Stage: strPtr(stage.Plan),
			TicketCounts: &TicketCounts{Open: 1},
			Artifacts: []Artifact{
				{Kind: KindTicket, State: "open", Blockers: []Blocker{{State: "open"}}},
			},
		}},
	})

	if o.Totals.BlockedTickets != 1 {
		t.Errorf("blocked tickets = %d, want 1 for lowercase open states", o.Totals.BlockedTickets)
	}
}

func TestBuildOverviewCountsUnreadPlaceholdersUnderLoading(t *testing.T) {
	o := BuildOverview(Snapshot{
		State:        StateReady,
		Repositories: []string{"acme/api"},
		Flows: []Flow{
			{Repository: "acme/api", Slug: "unread-flow", Unread: true, Refreshing: true},
			{Repository: "acme/api", Slug: "errored-flow", ReadError: "boom", Unread: true},
			{Repository: "acme/api", Slug: "unknown-flow"},
		},
	})

	wantStages := map[string]int{loadingStage: 1, unknownStage: 2}
	if !reflect.DeepEqual(o.Totals.FlowsByStage, wantStages) {
		t.Errorf("totals flowsByStage = %v, want %v", o.Totals.FlowsByStage, wantStages)
	}
	if o.Totals.ActiveFlows != 3 {
		t.Errorf("activeFlows = %d, want 3", o.Totals.ActiveFlows)
	}
	if !reflect.DeepEqual(o.Repositories[0].FlowsByStage, wantStages) {
		t.Errorf("repo flowsByStage = %v, want %v", o.Repositories[0].FlowsByStage, wantStages)
	}
}
