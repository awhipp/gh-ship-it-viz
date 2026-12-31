package snapshot

import (
	"encoding/json"
	"reflect"
	"strings"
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
	if o.Attention == nil {
		t.Errorf("attention is nil, want an empty slice")
	}
	if o.Flows == nil {
		t.Errorf("flows is nil, want an empty slice")
	}

	body, err := json.Marshal(o)
	if err != nil {
		t.Fatalf("marshal pending overview: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal pending overview: %v", err)
	}
	for _, key := range []string{"attention", "flows", "repositories"} {
		arr, ok := raw[key].([]any)
		if !ok || len(arr) != 0 {
			t.Errorf("pending JSON %s = %#v, want empty array", key, raw[key])
		}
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

func TestBuildOverviewDerivesAllAttentionReasonsMultiReasonAndSorting(t *testing.T) {
	s := Snapshot{
		State:        StateReady,
		Repositories: []string{"acme/alpha", "acme/beta"},
		Flows: []Flow{
			{
				// Matches all 6 attention reasons on one active flow.
				Repository:   "acme/beta",
				Slug:         "multi",
				Stage:        strPtr(stage.AwaitingMerge),
				ReadError:    "timeout",
				PullRequest:  &PullRequest{Number: 42, State: "open", URL: "https://github.com/acme/beta/pull/42", Stale: true},
				Badges:       []Badge{{Text: "close-out pending"}, {Text: "close-out pending"}},
				TicketCounts: &TicketCounts{Open: 2, Closed: 1},
				Artifacts: []Artifact{
					{Kind: KindSpec, State: "open", URL: "https://github.com/acme/beta/issues/10", Labels: []string{labelChangesRequested}},
					{Kind: KindTicket, State: "OPEN", URL: "https://github.com/acme/beta/issues/11", Blockers: []Blocker{{Number: 99, State: "OPEN"}}},
					{Kind: KindTicket, State: "OPEN", URL: "https://github.com/acme/beta/issues/12", Blockers: []Blocker{{Number: 98, State: "OPEN"}}},
				},
			},
			{
				// Same severity tie-break check: acme/alpha sorts before acme/beta, and slug a before b.
				Repository:  "acme/alpha",
				Slug:        "b-merge",
				Stage:       strPtr(stage.AwaitingMerge),
				PullRequest: &PullRequest{Number: 7, State: "OPEN", URL: "https://github.com/acme/alpha/pull/7"},
			},
			{
				Repository:  "acme/alpha",
				Slug:        "a-merge",
				Stage:       strPtr(stage.AwaitingMerge),
				PullRequest: &PullRequest{Number: 5, State: "OPEN", URL: "https://github.com/acme/alpha/pull/5"},
			},
			{
				// pr-body-stale matches on non-Awaiting-merge stage.
				Repository:  "acme/alpha",
				Slug:        "impl-stale",
				Stage:       strPtr(stage.Implement),
				PullRequest: &PullRequest{Number: 12, State: "OPEN", URL: "https://github.com/acme/alpha/pull/12", Stale: true},
			},
			{
				// Closed spec with changes-requested must not emit changes-requested.
				Repository: "acme/alpha",
				Slug:       "closed-spec-label",
				Stage:      strPtr(stage.Spec),
				Artifacts: []Artifact{
					{Kind: KindSpec, State: "CLOSED", URL: "https://github.com/acme/alpha/issues/20", Labels: []string{labelChangesRequested}},
				},
			},
			{
				// Merged/Closed flow must emit zero attention items even when matching every condition.
				Repository:   "acme/alpha",
				Slug:         "done",
				Stage:        strPtr(stage.MergedClosed),
				ReadError:    "old error",
				PullRequest:  &PullRequest{Number: 99, State: "OPEN", URL: "https://github.com/acme/alpha/pull/99", Stale: true},
				Badges:       []Badge{{Text: "close-out pending"}},
				TicketCounts: &TicketCounts{Open: 1, Closed: 5},
				Artifacts: []Artifact{
					{Kind: KindSpec, State: "OPEN", URL: "https://github.com/acme/alpha/issues/30", Labels: []string{labelChangesRequested}},
					{Kind: KindTicket, State: "OPEN", URL: "https://github.com/acme/alpha/issues/31", Blockers: []Blocker{{Number: 88, State: "OPEN"}}},
				},
			},
		},
	}

	o := BuildOverview(s)

	want := []AttentionItem{
		{
			Repository: "acme/alpha",
			Slug:       "a-merge",
			Reason:     "awaiting-merge",
			Detail:     "PR #5 is ready to merge",
			URL:        "https://github.com/acme/alpha/pull/5",
		},
		{
			Repository: "acme/alpha",
			Slug:       "b-merge",
			Reason:     "awaiting-merge",
			Detail:     "PR #7 is ready to merge",
			URL:        "https://github.com/acme/alpha/pull/7",
		},
		{
			Repository: "acme/beta",
			Slug:       "multi",
			Reason:     "awaiting-merge",
			Detail:     "PR #42 is ready to merge",
			URL:        "https://github.com/acme/beta/pull/42",
		},
		{
			Repository: "acme/beta",
			Slug:       "multi",
			Reason:     "read-error",
			Detail:     "Could not read flow: timeout",
			URL:        "https://github.com/acme/beta/issues/10",
		},
		{
			Repository: "acme/alpha",
			Slug:       "impl-stale",
			Reason:     "pr-body-stale",
			Detail:     "PR #12 description is out of date",
			URL:        "https://github.com/acme/alpha/pull/12",
		},
		{
			Repository: "acme/beta",
			Slug:       "multi",
			Reason:     "pr-body-stale",
			Detail:     "PR #42 description is out of date",
			URL:        "https://github.com/acme/beta/pull/42",
		},
		{
			Repository: "acme/beta",
			Slug:       "multi",
			Reason:     "changes-requested",
			Detail:     "Spec has changes requested",
			URL:        "https://github.com/acme/beta/issues/10",
		},
		{
			Repository: "acme/beta",
			Slug:       "multi",
			Reason:     "blocked",
			Detail:     "2 blocked tickets",
			URL:        "https://github.com/acme/beta/issues/10",
		},
		{
			Repository: "acme/beta",
			Slug:       "multi",
			Reason:     "close-out-pending",
			Detail:     "Close-out is pending before a PR is opened",
			URL:        "https://github.com/acme/beta/issues/10",
		},
	}

	if !reflect.DeepEqual(o.Attention, want) {
		t.Fatalf("attention =\n%+v\nwant\n%+v", o.Attention, want)
	}
}

func TestBuildOverviewAttentionDetailsAndURLFallbacks(t *testing.T) {
	s := Snapshot{
		State: StateReady,
		Flows: []Flow{
			{
				// awaiting-merge with no PR -> spec URL; read-error with map URL -> map URL.
				Repository: "acme/r1",
				Slug:       "merge-spec",
				Stage:      strPtr(stage.AwaitingMerge),
				ReadError:  "boom",
				Artifacts: []Artifact{
					{Kind: KindSpec, State: "OPEN", URL: "https://github.com/acme/r1/issues/2"},
				},
			},
			{
				// read-error with map URL only; awaiting-merge fallback to repo URL.
				Repository: "acme/r2",
				Slug:       "err-map",
				Stage:      strPtr(stage.AwaitingMerge),
				ReadError:  "bad json",
				Artifacts: []Artifact{
					{Kind: KindMap, State: "OPEN", URL: "https://github.com/acme/r2/issues/1"},
				},
			},
			{
				// All fallbacks land on repo URL, PR without positive number uses fallback details, 1 blocked ticket singular.
				Repository:   "acme/r3",
				Slug:         "fallbacks",
				Stage:        strPtr(stage.Review),
				ReadError:    "net",
				PullRequest:  &PullRequest{Number: 0, State: "OPEN", URL: "", Stale: true},
				Badges:       []Badge{{Text: "close-out pending"}},
				TicketCounts: &TicketCounts{Open: 1},
				Artifacts: []Artifact{
					{Kind: KindSpec, State: "OPEN", Labels: []string{labelChangesRequested}},
					{Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{Number: 1, State: "OPEN"}}},
				},
			},
			{
				// Blocked without spec URL prefers first blocked open ticket URL.
				Repository:   "acme/r4",
				Slug:         "blocked-ticket-url",
				Stage:        strPtr(stage.Implement),
				TicketCounts: &TicketCounts{Open: 1},
				Artifacts: []Artifact{
					{Kind: KindTicket, State: "OPEN", URL: "https://github.com/acme/r4/issues/77", Blockers: []Blocker{{Number: 5, State: "OPEN"}}},
				},
			},
		},
	}

	o := BuildOverview(s)

	got := map[string]AttentionItem{}
	for _, item := range o.Attention {
		got[item.Slug+":"+item.Reason] = item
	}

	checks := []struct {
		key    string
		detail string
		url    string
	}{
		{"merge-spec:awaiting-merge", "Flow is awaiting merge", "https://github.com/acme/r1/issues/2"},
		{"merge-spec:read-error", "Could not read flow: boom", "https://github.com/acme/r1/issues/2"},
		{"err-map:awaiting-merge", "Flow is awaiting merge", "https://github.com/acme/r2"},
		{"err-map:read-error", "Could not read flow: bad json", "https://github.com/acme/r2/issues/1"},
		{"fallbacks:read-error", "Could not read flow: net", "https://github.com/acme/r3"},
		{"fallbacks:pr-body-stale", "PR description is out of date", "https://github.com/acme/r3"},
		{"fallbacks:changes-requested", "Spec has changes requested", "https://github.com/acme/r3"},
		{"fallbacks:blocked", "1 blocked ticket", "https://github.com/acme/r3"},
		{"fallbacks:close-out-pending", "Close-out is pending before a PR is opened", "https://github.com/acme/r3"},
		{"blocked-ticket-url:blocked", "1 blocked ticket", "https://github.com/acme/r4/issues/77"},
	}

	for _, c := range checks {
		item, ok := got[c.key]
		if !ok {
			t.Errorf("missing attention item %s", c.key)
			continue
		}
		if item.Detail != c.detail || item.URL != c.url {
			t.Errorf("%s = (%q, %q), want (%q, %q)", c.key, item.Detail, item.URL, c.detail, c.url)
		}
	}
}

func TestBuildOverviewFlowsSummarySortingAndJSONContract(t *testing.T) {
	s := Snapshot{
		State:        StateReady,
		Repositories: []string{"acme/api", "acme/web"},
		Flows: []Flow{
			{
				Repository: "acme/web", Slug: "unknown-flow",
				Badges: []Badge{{Text: "note"}},
			},
			{
				Repository: "acme/api", Slug: "loading-flow",
				Unread: true, Refreshing: true,
			},
			{
				Repository: "acme/api", Slug: "errored-flow",
				Unread: true, ReadError: "boom",
			},
			{
				Repository:   "acme/api",
				Slug:         "done-flow",
				Stage:        strPtr(stage.MergedClosed),
				TicketCounts: &TicketCounts{Closed: 4, Open: 0, OpenValidated: 0},
				PullRequest:  &PullRequest{Number: 9, State: "MERGED", URL: "https://github.com/acme/api/pull/9"},
				Artifacts: []Artifact{
					{Number: 1, Kind: KindTicket, State: "CLOSED", Labels: []string{"ship-it:ticket"}, Blockers: []Blocker{{Number: 2, State: "CLOSED"}}},
				},
			},
			{
				Repository:   "acme/web",
				Slug:         "plan-flow",
				Stage:        strPtr(stage.Plan),
				TicketCounts: &TicketCounts{Closed: 1, Open: 2, OpenValidated: 1},
				PullRequest:  &PullRequest{Number: 3, State: "OPEN", URL: ""},
				Artifacts: []Artifact{
					{Number: 10, Kind: KindTicket, State: "OPEN", Labels: []string{"ship-it:ticket"}, Blockers: []Blocker{{Number: 20, State: "OPEN"}}},
				},
			},
		},
	}

	o := BuildOverview(s)

	var gotOrder []string
	for _, f := range o.Flows {
		gotOrder = append(gotOrder, f.GroupStage+":"+f.Repository+"/"+f.Slug)
	}
	wantOrder := []string{
		stage.Plan + ":acme/web/plan-flow",
		stage.MergedClosed + ":acme/api/done-flow",
		loadingStage + ":acme/api/loading-flow",
		unknownStage + ":acme/api/errored-flow",
		unknownStage + ":acme/web/unknown-flow",
	}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("flows order = %v, want %v", gotOrder, wantOrder)
	}

	plan := o.Flows[0]
	if plan.BlockedTickets != 1 || !plan.OpenPullRequest || plan.PullRequestURL != "" {
		t.Errorf("plan summary = %+v, want blockedTickets=1 openPullRequest=true empty pullRequestUrl", plan)
	}
	done := o.Flows[1]
	if done.PullRequestURL != "https://github.com/acme/api/pull/9" || done.TicketCounts == nil || done.TicketCounts.Closed != 4 {
		t.Errorf("done summary = %+v, want pullRequestUrl and closed=4", done)
	}

	body, err := json.Marshal(o)
	if err != nil {
		t.Fatalf("marshal overview: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal overview: %v", err)
	}
	totals, ok := raw["totals"].(map[string]any)
	if !ok {
		t.Fatalf("totals missing in JSON: %s", body)
	}
	if _, exists := totals["awaitingHumanGate"]; !exists {
		t.Errorf("totals.awaitingHumanGate missing in JSON: %s", body)
	}
	if _, exists := raw["repositories"]; !exists {
		t.Errorf("repositories missing in JSON: %s", body)
	}

	flowsRaw := raw["flows"].([]any)
	planRaw := flowsRaw[0].(map[string]any)
	if _, exists := planRaw["pullRequestUrl"]; exists {
		t.Errorf("empty pullRequestUrl should be omitted: %v", planRaw)
	}
	doneRaw := flowsRaw[1].(map[string]any)
	if doneRaw["pullRequestUrl"] != "https://github.com/acme/api/pull/9" {
		t.Errorf("done pullRequestUrl = %v, want PR url", doneRaw["pullRequestUrl"])
	}

	for _, key := range []string{"attention", "flows"} {
		sub, err := json.Marshal(raw[key])
		if err != nil {
			t.Fatalf("marshal %s: %v", key, err)
		}
		for _, forbidden := range []string{`"artifacts"`, `"issues"`, `"labels"`, `"blockers"`, `"edges"`, `"unread"`} {
			if strings.Contains(string(sub), forbidden) {
				t.Errorf("overview %s JSON carries forbidden field %s: %s", key, forbidden, sub)
			}
		}
	}
}
