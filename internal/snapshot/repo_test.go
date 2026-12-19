package snapshot

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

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
	if d.Progress != (Progress{Phase: PhaseIdle}) {
		t.Errorf("progress = %+v, want idle 0/0", d.Progress)
	}
}

func TestBuildRepoPassesVersionProgressAndPaused(t *testing.T) {
	cachedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := Snapshot{
		State:    StateReady,
		Version:  12,
		Progress: Progress{Phase: PhaseReading, Done: 3, Total: 4},
		Paused:   true,
		Source:   SourceCache,
		CachedAt: &cachedAt,
	}
	d := BuildRepo("acme/api", nil, s)

	if d.Version != 12 || d.Progress != s.Progress || !d.Paused || d.Source != SourceCache || d.CachedAt != &cachedAt {
		t.Errorf("repo envelope metadata = %d %+v %v %q %v, want 12 %+v true cache %v", d.Version, d.Progress, d.Paused, d.Source, d.CachedAt, s.Progress, &cachedAt)
	}
	body, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal repo: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal repo: %v", err)
	}
	if raw["version"] != float64(12) || raw["paused"] != true || raw["source"] != SourceCache || raw["cachedAt"] != "2026-01-02T03:04:05Z" {
		t.Errorf("repo JSON version/paused/source/cachedAt = %v/%v/%v/%v, want 12/true/cache/2026-01-02T03:04:05Z", raw["version"], raw["paused"], raw["source"], raw["cachedAt"])
	}
	prog, ok := raw["progress"].(map[string]any)
	if !ok || prog["phase"] != PhaseReading || prog["done"] != float64(3) || prog["total"] != float64(4) {
		t.Errorf("repo JSON progress = %v, want reading 3/4", raw["progress"])
	}
}

func TestBuildRepoGroupsUnreadPlaceholdersUnderLoadingAndExposesRefreshing(t *testing.T) {
	flows := []Flow{
		{
			Repository: "acme/api",
			Slug:       "unread-a",
			Badges:     []Badge{},
			Refreshing: true,
			Unread:     true,
			Artifacts:  []Artifact{{Number: 1, Title: "[unread-a] Spec", Kind: KindSpec, Labels: []string{"ship-it:spec"}}},
		},
		{
			Repository: "acme/api",
			Slug:       "errored-b",
			Badges:     []Badge{},
			ReadError:  "timeout",
			Unread:     true,
		},
		{
			Repository: "acme/api",
			Slug:       "unknown-c",
			Badges:     []Badge{},
		},
		{
			Repository: "acme/api",
			Slug:       "ready-d",
			Stage:      strPtr(stage.Implement),
			Badges:     []Badge{},
			Refreshing: true,
		},
	}

	d := BuildRepo("acme/api", flows, Snapshot{State: StateReady})

	wantGroups := []string{stage.Implement, loadingStage, unknownStage}
	var gotGroups []string
	for _, g := range d.Groups {
		gotGroups = append(gotGroups, g.Stage)
	}
	if !reflect.DeepEqual(gotGroups, wantGroups) {
		t.Fatalf("groups = %v, want %v", gotGroups, wantGroups)
	}
	if d.Groups[0].Flows[0].Slug != "ready-d" || !d.Groups[0].Flows[0].Refreshing {
		t.Errorf("ready card = %+v, want ready-d with refreshing true", d.Groups[0].Flows[0])
	}
	if d.Groups[1].Flows[0].Slug != "unread-a" || !d.Groups[1].Flows[0].Refreshing {
		t.Errorf("loading card = %+v, want unread-a with refreshing true", d.Groups[1].Flows[0])
	}
	wantTotals := map[string]int{stage.Implement: 1, loadingStage: 1, unknownStage: 2}
	if !reflect.DeepEqual(d.Totals.FlowsByStage, wantTotals) {
		t.Errorf("totals flowsByStage = %v, want %v", d.Totals.FlowsByStage, wantTotals)
	}

	body, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal repo: %v", err)
	}
	for _, forbidden := range []string{`"artifacts"`, `"issues"`, `"labels"`, `"blockers"`, `"unread"`} {
		if strings.Contains(string(body), forbidden) {
			t.Errorf("repo JSON carries %s: %s", forbidden, body)
		}
	}
}
