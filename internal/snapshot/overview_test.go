package snapshot

import (
	"reflect"
	"testing"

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
	s := Snapshot{
		State:      StateReady,
		Banner:     "rate limited",
		BannerKind: BannerRateLimit,
		Owners:     []string{"acme"},
		Warnings:   []string{"w1"},
		Drift:      Drift{Status: DriftChanged, PinnedVersion: "v1", LatestVersion: "v2"},
	}

	o := BuildOverview(s)

	if o.State != s.State || o.Banner != s.Banner || o.BannerKind != s.BannerKind {
		t.Errorf("state or banner = %q %q %q, want %q %q %q", o.State, o.Banner, o.BannerKind, s.State, s.Banner, s.BannerKind)
	}
	if !reflect.DeepEqual(o.Owners, s.Owners) || !reflect.DeepEqual(o.Warnings, s.Warnings) || o.Drift != s.Drift {
		t.Errorf("owners, warnings, or drift not passed through: %+v", o)
	}
}

func TestBuildOverviewPendingHasNoNilCollections(t *testing.T) {
	o := BuildOverview(Pending{}.Snapshot())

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
