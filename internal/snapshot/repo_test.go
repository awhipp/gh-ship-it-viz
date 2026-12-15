package snapshot

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

func TestBuildRepoGroupsCardsInStageOrderThenUnknownThenSlug(t *testing.T) {
	flows := []Flow{
		{Repository: "acme/api", Slug: "z-unknown"},
		{Repository: "acme/api", Slug: "b-plan", Stage: strPtr(stage.Plan)},
		{Repository: "acme/api", Slug: "a-review", Stage: strPtr(stage.Review)},
		{Repository: "acme/api", Slug: "c-plan", Stage: strPtr(stage.Plan)},
		{Repository: "acme/api", Slug: "d-done", Stage: strPtr(stage.MergedClosed)},
		{Repository: "acme/api", Slug: "a-unknown"},
		{Repository: "acme/web", Slug: "other", Stage: strPtr(stage.Plan)},
	}

	d := BuildRepo("acme/api", flows, Snapshot{State: StateReady})

	var gotGroups []string
	var gotSlugs [][]string
	for _, g := range d.Groups {
		gotGroups = append(gotGroups, g.Stage)
		var slugs []string
		for _, c := range g.Flows {
			slugs = append(slugs, c.Slug)
		}
		gotSlugs = append(gotSlugs, slugs)
	}
	wantGroups := []string{stage.Plan, stage.Review, stage.MergedClosed, unknownStage}
	wantSlugs := [][]string{{"b-plan", "c-plan"}, {"a-review"}, {"d-done"}, {"a-unknown", "z-unknown"}}
	if !reflect.DeepEqual(gotGroups, wantGroups) || !reflect.DeepEqual(gotSlugs, wantSlugs) {
		t.Errorf("groups = %v with slugs %v, want %v with slugs %v", gotGroups, gotSlugs, wantGroups, wantSlugs)
	}
}

func TestBuildRepoOmitsPerIssueRecords(t *testing.T) {
	d := BuildRepo("acme/api", []Flow{{
		Repository: "acme/api", Slug: "a", Stage: strPtr(stage.Plan),
		Artifacts: []Artifact{{Number: 1, Kind: KindTicket, Labels: []string{"ship-it:ticket"}, Blockers: []Blocker{{Number: 2}}}},
	}}, Snapshot{State: StateReady})

	body, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, field := range []string{`"artifacts"`, `"labels"`, `"blockers"`, `"edges"`} {
		if strings.Contains(string(body), field) {
			t.Errorf("repo document carries %s: %s", field, body)
		}
	}
}

func TestBuildRepoNilTicketCountsAddNoTickets(t *testing.T) {
	d := BuildRepo("acme/api", []Flow{{
		Repository: "acme/api", Slug: "a", ReadError: "boom",
		Artifacts: []Artifact{{Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{State: "OPEN"}}}},
	}}, Snapshot{State: StateReady})

	card := d.Groups[0].Flows[0]
	if card.TicketCounts != nil {
		t.Errorf("card ticketCounts = %+v, want nil", card.TicketCounts)
	}
	if card.ReadError != "boom" || card.Stage != nil {
		t.Errorf("card = %+v, want read error boom and no stage", card)
	}
	if d.Groups[0].Stage != unknownStage {
		t.Errorf("group stage = %q, want %q", d.Groups[0].Stage, unknownStage)
	}
	if d.Totals.OpenTickets != 0 || d.Totals.ClosedTickets != 0 || d.Totals.BlockedTickets != 0 {
		t.Errorf("totals = %+v, want zero tickets", d.Totals)
	}
}

func TestBuildRepoTotalsCountEveryFlowAndTickets(t *testing.T) {
	flows := []Flow{
		{
			Repository: "acme/api", Slug: "a", Stage: strPtr(stage.Tickets),
			TicketCounts: &TicketCounts{Closed: 2, Open: 3},
			PullRequest:  &PullRequest{State: "open"},
			Artifacts: []Artifact{
				{Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{State: "OPEN"}}},
				{Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{State: "CLOSED"}}},
			},
		},
		{
			Repository: "acme/api", Slug: "b", Stage: strPtr(stage.MergedClosed),
			TicketCounts: &TicketCounts{Closed: 1},
			PullRequest:  &PullRequest{State: "MERGED"},
		},
	}

	d := BuildRepo("acme/api", flows, Snapshot{State: StateReady})

	want := RepoTotals{
		FlowsByStage:     map[string]int{stage.Tickets: 1, stage.MergedClosed: 1},
		OpenTickets:      3,
		ClosedTickets:    3,
		BlockedTickets:   1,
		OpenPullRequests: 1,
	}
	if !reflect.DeepEqual(d.Totals, want) {
		t.Errorf("totals = %+v, want %+v", d.Totals, want)
	}
	if !d.Groups[0].Flows[0].OpenPullRequest || d.Groups[0].Flows[0].BlockedTickets != 1 {
		t.Errorf("card 0 = %+v, want open pull request and one blocked ticket", d.Groups[0].Flows[0])
	}
}

func TestBuildRepoPendingHasNoNilCollections(t *testing.T) {
	d := BuildRepo("acme/api", nil, Pending{}.Snapshot())

	if d.Totals.FlowsByStage == nil {
		t.Errorf("flowsByStage is nil, want an empty map")
	}
	if d.Groups == nil {
		t.Errorf("groups is nil, want an empty slice")
	}
	if d.State != StatePending {
		t.Errorf("state = %q, want %q", d.State, StatePending)
	}
}
