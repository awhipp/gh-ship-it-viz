package snapshot

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

func nodeByNumber(t *testing.T, g Graph, n int) GraphNode {
	t.Helper()
	for _, node := range g.Nodes {
		if node.Number == n {
			return node
		}
	}
	t.Fatalf("graph has no node %d", n)
	return GraphNode{}
}

func TestBuildGraphMarksEachNodeWithOneStatePerPrecedence(t *testing.T) {
	open := []Blocker{{Number: 99, State: "OPEN"}}
	g := BuildGraph([]Artifact{
		{Number: 1, Kind: KindTicket, State: "CLOSED", Blockers: open, Labels: []string{"ship-it:validated"}},
		{Number: 2, Kind: KindTicket, State: "OPEN", Blockers: open, Labels: []string{"ship-it:validated"}},
		{Number: 3, Kind: KindTicket, State: "OPEN", Labels: []string{"ship-it:reviewed", "ship-it:validated"}},
		{Number: 4, Kind: KindTicket, State: "OPEN", Labels: []string{"ship-it:validated"}},
		{Number: 5, Kind: KindTicket, State: "OPEN", Labels: []string{"ship-it:ticket"}},
		{Number: 6, Kind: KindSpec, State: "CLOSED"},
	}, nil)

	want := map[int]string{1: "closed", 2: "blocked", 3: "reviewed", 4: "validated", 5: "open", 6: "closed"}
	for n, mark := range want {
		if got := nodeByNumber(t, g, n).Mark; got != mark {
			t.Errorf("node %d mark = %q, want %q", n, got, mark)
		}
	}
}

func TestBuildGraphEdgesRunFromBlockerToBlockedAndAreDistinct(t *testing.T) {
	g := BuildGraph([]Artifact{
		{Number: 10, Kind: KindTicket, State: "CLOSED"},
		{Number: 11, Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{Number: 10, State: "CLOSED"}, {Number: 10, State: "CLOSED"}}},
	}, nil)

	want := []GraphEdge{{From: 10, To: 11, Kind: EdgeBlocks}}
	if !reflect.DeepEqual(g.Edges, want) {
		t.Errorf("edges = %+v, want %+v", g.Edges, want)
	}
}

func TestBuildGraphExternalBlockerIsOneMarklessNode(t *testing.T) {
	ext := Blocker{Number: 42, Title: "Shared auth", URL: "https://github.com/otherorg/shared/issues/42", State: "OPEN"}
	g := BuildGraph([]Artifact{
		{Number: 11, Kind: KindTicket, State: "OPEN", Blockers: []Blocker{ext}},
		{Number: 12, Kind: KindTicket, State: "OPEN", Blockers: []Blocker{ext}},
	}, nil)

	var externals []GraphNode
	for _, n := range g.Nodes {
		if n.External {
			externals = append(externals, n)
		}
	}
	want := []GraphNode{{Number: 42, Title: "Shared auth", URL: ext.URL, State: "OPEN", Kind: "external", External: true, Repo: "otherorg/shared"}}
	if !reflect.DeepEqual(externals, want) {
		t.Errorf("external nodes = %+v, want %+v", externals, want)
	}
	if len(g.Edges) != 2 {
		t.Errorf("edges = %d, want 2 (one per blocked ticket)", len(g.Edges))
	}
}

func TestBuildGraphFrontierFlagOnlyOnFrontierTicket(t *testing.T) {
	g := BuildGraph([]Artifact{
		{Number: 1, Kind: KindTicket, State: "OPEN", Frontier: true},
		{Number: 2, Kind: KindTicket, State: "OPEN"},
	}, nil)

	if !nodeByNumber(t, g, 1).Frontier || nodeByNumber(t, g, 2).Frontier {
		t.Errorf("frontier flags = %v and %v, want true only on node 1", nodeByNumber(t, g, 1).Frontier, nodeByNumber(t, g, 2).Frontier)
	}
}

func TestBuildFlowTotalsCountsFrontierAndDistinctOpenBlockers(t *testing.T) {
	stageName := stage.Implement
	d := BuildFlow(Flow{
		Repository:   "acme/api",
		Slug:         "flow-a",
		Stage:        &stageName,
		TicketCounts: &TicketCounts{Closed: 1, Open: 2, OpenValidated: 1},
		Artifacts: []Artifact{
			{Number: 10, Kind: KindTicket, State: "CLOSED"},
			{Number: 11, Kind: KindTicket, State: "OPEN", Frontier: true, Blockers: []Blocker{{Number: 10, State: "CLOSED"}, {Number: 42, Title: "Shared", State: "OPEN"}}},
			{Number: 12, Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{Number: 42, Title: "Shared", State: "OPEN"}}},
		},
	}, Snapshot{State: StateReady})

	if d.Totals.Closed != 1 || d.Totals.Open != 2 || d.Totals.OpenValidated != 1 {
		t.Errorf("counts = %d/%d/%d, want 1/2/1", d.Totals.Closed, d.Totals.Open, d.Totals.OpenValidated)
	}
	if d.Totals.FrontierTicket == nil || *d.Totals.FrontierTicket != 11 {
		t.Errorf("frontierTicket = %v, want 11", d.Totals.FrontierTicket)
	}
	if d.Totals.CurrentStage == nil || *d.Totals.CurrentStage != stage.Implement {
		t.Errorf("currentStage = %v, want %q", d.Totals.CurrentStage, stage.Implement)
	}
	wantBlockers := []Blocker{{Number: 42, Title: "Shared", State: "OPEN"}}
	if !reflect.DeepEqual(d.Totals.OpenBlockers, wantBlockers) {
		t.Errorf("openBlockers = %+v, want %+v", d.Totals.OpenBlockers, wantBlockers)
	}
}

func TestBuildFlowNoFrontierTicketIsNull(t *testing.T) {
	d := BuildFlow(Flow{Repository: "acme/api", Slug: "flow-a", TicketCounts: &TicketCounts{Open: 1},
		Artifacts: []Artifact{{Number: 5, Kind: KindTicket, State: "OPEN"}}}, Snapshot{State: StateReady})

	body, err := json.Marshal(d.Totals)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(body), `"frontierTicket":null`) {
		t.Errorf("totals = %s, want frontierTicket null", body)
	}
}

func TestBuildFlowNilTicketCountsReportsZeroTotals(t *testing.T) {
	d := BuildFlow(Flow{Repository: "acme/api", Slug: "flow-a", ReadError: "gh issue list: boom",
		Artifacts: []Artifact{{Number: 5, Kind: KindTicket, State: "OPEN", Frontier: true, Blockers: []Blocker{{Number: 6, State: "OPEN"}}}}},
		Snapshot{State: StateReady})

	if d.Totals.Closed != 0 || d.Totals.Open != 0 || d.Totals.OpenValidated != 0 {
		t.Errorf("counts = %d/%d/%d, want zeros", d.Totals.Closed, d.Totals.Open, d.Totals.OpenValidated)
	}
	if d.Totals.FrontierTicket != nil || len(d.Totals.OpenBlockers) != 0 {
		t.Errorf("frontierTicket %v openBlockers %v, want null and none", d.Totals.FrontierTicket, d.Totals.OpenBlockers)
	}
	if d.ReadError != "gh issue list: boom" {
		t.Errorf("readError = %q, want the flow read error", d.ReadError)
	}
}

func TestBuildFlowPendingDocumentHasEmptyLists(t *testing.T) {
	d := BuildFlow(Flow{Repository: "acme/api", Slug: "flow-a"}, Pending{}.Snapshot())

	body, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, field := range []string{`"issues":null`, `"badges":null`, `"nodes":null`, `"edges":null`} {
		if strings.Contains(string(body), field) {
			t.Errorf("document carries %s: %s", field, body)
		}
	}
	if d.State != StatePending {
		t.Errorf("state = %q, want %q", d.State, StatePending)
	}
	if d.Progress != (Progress{Phase: PhaseIdle}) {
		t.Errorf("progress = %+v, want idle 0/0", d.Progress)
	}
}

func TestBuildFlowPassesVersionProgressAndPaused(t *testing.T) {
	cachedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := Snapshot{
		State:    StateReady,
		Version:  9,
		Progress: Progress{Phase: PhaseDiscovery, Done: 0, Total: 0},
		Paused:   true,
		Source:   SourceCache,
		CachedAt: &cachedAt,
	}
	d := BuildFlow(Flow{Repository: "acme/api", Slug: "flow-a"}, s)

	if d.Version != 9 || d.Progress != s.Progress || !d.Paused || d.Source != SourceCache || d.CachedAt != &cachedAt {
		t.Errorf("flow envelope metadata = %d %+v %v %q %v, want 9 %+v true cache %v", d.Version, d.Progress, d.Paused, d.Source, d.CachedAt, s.Progress, &cachedAt)
	}
	body, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal flow: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal flow: %v", err)
	}
	if raw["version"] != float64(9) || raw["paused"] != true || raw["source"] != SourceCache || raw["cachedAt"] != "2026-01-02T03:04:05Z" {
		t.Errorf("flow JSON version/paused/source/cachedAt = %v/%v/%v/%v, want 9/true/cache/2026-01-02T03:04:05Z", raw["version"], raw["paused"], raw["source"], raw["cachedAt"])
	}
	prog, ok := raw["progress"].(map[string]any)
	if !ok || prog["phase"] != PhaseDiscovery || prog["done"] != float64(0) || prog["total"] != float64(0) {
		t.Errorf("flow JSON progress = %v, want discovery 0/0", raw["progress"])
	}
}

func TestBuildFlowExposesRefreshingAndDiscoveredPlaceholderLinks(t *testing.T) {
	d := BuildFlow(Flow{
		Repository: "acme/api",
		Slug:       "cold-flow",
		Badges:     []Badge{},
		Refreshing: true,
		Unread:     true,
		Artifacts: []Artifact{
			{Number: 10, Title: "[cold-flow] Map", URL: "https://github.com/acme/api/issues/10", State: "OPEN", Kind: KindMap, Labels: []string{"ship-it:map"}},
			{Number: 11, Title: "[cold-flow] Spec", URL: "https://github.com/acme/api/issues/11", State: "OPEN", Kind: KindSpec, Labels: []string{"ship-it:spec"}},
		},
	}, Snapshot{State: StateReady})

	if !d.Refreshing {
		t.Error("refreshing = false, want true")
	}
	if d.Stage != nil {
		t.Errorf("stage = %v, want nil", d.Stage)
	}
	if len(d.Issues) != 2 || d.Issues[0].Number != 10 || d.Issues[1].Number != 11 {
		t.Fatalf("issues = %+v, want discovered issues 10 and 11", d.Issues)
	}
	if d.Issues[0].URL != "https://github.com/acme/api/issues/10" || d.Issues[1].Kind != KindSpec {
		t.Errorf("issues metadata = %+v, want URL and kind preserved", d.Issues)
	}
	body, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal flow: %v", err)
	}
	if !strings.Contains(string(body), `"refreshing":true`) {
		t.Errorf("flow JSON = %s, want refreshing true", body)
	}
}

func TestBuildFlowEmitsBranchAndNullablePullRequest(t *testing.T) {
	withoutPR := BuildFlow(Flow{
		Repository: "acme/api",
		Slug:       "flow-a",
		Branch:     "feat/flow-a",
	}, Snapshot{State: StateReady})
	body, err := json.Marshal(withoutPR)
	if err != nil {
		t.Fatalf("marshal without PR: %v", err)
	}
	if !strings.Contains(string(body), `"branch":"feat/flow-a"`) {
		t.Errorf("flow JSON = %s, want branch feat/flow-a", body)
	}
	if !strings.Contains(string(body), `"pullRequest":null`) {
		t.Errorf("flow JSON = %s, want pullRequest null", body)
	}

	inputPR := &PullRequest{Number: 99, State: "OPEN", URL: "https://github.com/acme/api/pull/99", Stale: true}
	withPR := BuildFlow(Flow{
		Repository:  "acme/api",
		Slug:        "flow-a",
		Branch:      "feat/flow-a",
		PullRequest: inputPR,
	}, Snapshot{State: StateReady})
	if withPR.PullRequest == nil || *withPR.PullRequest != *inputPR {
		t.Fatalf("pullRequest = %+v, want %+v", withPR.PullRequest, inputPR)
	}
	withPR.PullRequest.State = "CLOSED"
	if inputPR.State != "OPEN" {
		t.Errorf("mutating document PR mutated input PR: got %q, want OPEN", inputPR.State)
	}
}

func TestBuildFlowDeduplicatesMultiLabelArtifactsPreferringBug(t *testing.T) {
	b1 := Blocker{Number: 30, Title: "First", URL: "https://github.com/acme/api/issues/30", State: "OPEN"}
	b2 := Blocker{Number: 31, Title: "Second", URL: "https://github.com/acme/api/issues/31", State: "OPEN"}
	b3 := Blocker{Number: 32, Title: "Bug only", URL: "https://github.com/acme/api/issues/32", State: "OPEN"}

	ticketLabels := []string{"ship-it:ticket", "ship-it:validated"}
	bugLabels := []string{"ship-it:bug", "ship-it:ticket", "priority:high"}
	ticketBlockers := []Blocker{b1, b2}
	bugBlockers := []Blocker{b2, b3}

	cases := []struct {
		name         string
		artifacts    []Artifact
		wantOrder    []int
		wantLabels   []string
		wantBlockers []Blocker
	}{
		{
			name: "ticket before bug",
			artifacts: []Artifact{
				{Number: 7, Title: "Setup", State: "CLOSED", Kind: KindTicket, Labels: []string{"ship-it:ticket"}},
				{Number: 12, Title: "Prepared bug", State: "OPEN", Kind: KindTicket, Labels: ticketLabels, Blockers: ticketBlockers, Frontier: true},
				{Number: 12, Title: "Prepared bug", State: "OPEN", Kind: KindBug, Labels: bugLabels, Blockers: bugBlockers},
			},
			wantOrder:    []int{7, 12},
			wantLabels:   []string{"ship-it:ticket", "ship-it:validated", "ship-it:bug", "priority:high"},
			wantBlockers: []Blocker{b1, b2, b3},
		},
		{
			name: "bug before ticket",
			artifacts: []Artifact{
				{Number: 12, Title: "Prepared bug", State: "OPEN", Kind: KindBug, Labels: bugLabels, Blockers: bugBlockers},
				{Number: 12, Title: "Prepared bug", State: "OPEN", Kind: KindTicket, Labels: ticketLabels, Blockers: ticketBlockers, Frontier: true},
				{Number: 7, Title: "Setup", State: "CLOSED", Kind: KindTicket, Labels: []string{"ship-it:ticket"}},
			},
			wantOrder:    []int{12, 7},
			wantLabels:   []string{"ship-it:bug", "ship-it:ticket", "priority:high", "ship-it:validated"},
			wantBlockers: []Blocker{b2, b3, b1},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := BuildFlow(Flow{
				Repository:   "acme/api",
				Slug:         "flow-a",
				TicketCounts: &TicketCounts{Closed: 1, Open: 1, OpenValidated: 1},
				Artifacts:    tc.artifacts,
			}, Snapshot{State: StateReady})

			var gotOrder []int
			for _, iss := range d.Issues {
				gotOrder = append(gotOrder, iss.Number)
			}
			if !reflect.DeepEqual(gotOrder, tc.wantOrder) {
				t.Fatalf("issue numbers = %v, want %v", gotOrder, tc.wantOrder)
			}

			var iss12 Issue
			for _, iss := range d.Issues {
				if iss.Number == 12 {
					iss12 = iss
				}
			}
			if iss12.Kind != KindBug {
				t.Errorf("issue 12 kind = %q, want %q", iss12.Kind, KindBug)
			}
			if !iss12.Frontier {
				t.Errorf("issue 12 frontier = false, want true")
			}
			if !reflect.DeepEqual(iss12.Labels, tc.wantLabels) {
				t.Errorf("issue 12 labels = %v, want %v", iss12.Labels, tc.wantLabels)
			}
			if !reflect.DeepEqual(iss12.Blockers, tc.wantBlockers) {
				t.Errorf("issue 12 blockers = %+v, want %+v", iss12.Blockers, tc.wantBlockers)
			}

			if d.Totals.FrontierTicket == nil || *d.Totals.FrontierTicket != 12 {
				t.Errorf("frontierTicket = %v, want 12", d.Totals.FrontierTicket)
			}
			if len(d.Totals.OpenBlockers) != 3 {
				t.Errorf("openBlockers len = %d (%+v), want 3", len(d.Totals.OpenBlockers), d.Totals.OpenBlockers)
			}

			inFlow12 := 0
			for _, n := range d.Graph.Nodes {
				if n.Number == 12 {
					inFlow12++
					if !n.Frontier {
						t.Errorf("graph node 12 frontier = false, want true")
					}
				}
			}
			if inFlow12 != 1 {
				t.Errorf("graph node 12 count = %d, want 1", inFlow12)
			}

			if len(ticketLabels) != 2 || len(bugLabels) != 3 || len(ticketBlockers) != 2 || len(bugBlockers) != 2 {
				t.Errorf("input slices mutated during dedupe")
			}
		})
	}
}

func TestOpenBlockersExcludesUnpreparedBug(t *testing.T) {
	d := BuildFlow(Flow{
		Repository:   "acme/api",
		Slug:         "flow-a",
		TicketCounts: &TicketCounts{Open: 0},
		Artifacts: []Artifact{
			{
				Number:   15,
				State:    "OPEN",
				Kind:     KindBug,
				Labels:   []string{"ship-it:bug"},
				Blockers: []Blocker{{Number: 40, Title: "External", State: "OPEN"}},
			},
		},
	}, Snapshot{State: StateReady})
	if len(d.Totals.OpenBlockers) != 0 {
		t.Errorf("openBlockers = %+v, want empty for unprepared bug", d.Totals.OpenBlockers)
	}
}

func TestBuildGraphDeduplicatesDirectCallPreferringBug(t *testing.T) {
	g := BuildGraph([]Artifact{
		{Number: 12, Title: "Bug fix", State: "OPEN", Kind: KindTicket, Frontier: true, Labels: []string{"ship-it:ticket"}},
		{Number: 12, Title: "Bug fix", State: "OPEN", Kind: KindBug, Labels: []string{"ship-it:bug"}},
	}, nil)

	if len(g.Nodes) != 1 {
		t.Fatalf("nodes len = %d, want 1", len(g.Nodes))
	}
	n := g.Nodes[0]
	if n.Kind != KindBug || !n.Frontier {
		t.Errorf("node = %+v, want kind %q and frontier true", n, KindBug)
	}
}

func TestBuildGraphCreatesPullRequestNodeWithMarksAndInFlowPrecedence(t *testing.T) {
	cases := []struct {
		name     string
		state    string
		wantMark string
	}{
		{name: "merged lowercase", state: "merged", wantMark: MarkMerged},
		{name: "closed uppercase", state: "CLOSED", wantMark: MarkClosed},
		{name: "open mixed", state: "Open", wantMark: MarkOpen},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pr := &PullRequest{Number: 55, State: tc.state, URL: "https://github.com/acme/api/pull/55", Stale: true}
			g := BuildGraph([]Artifact{
				{
					Number:   10,
					Kind:     KindTicket,
					State:    "CLOSED",
					Blockers: []Blocker{{Number: 55, Title: "Colliding external", URL: "https://github.com/other/repo/issues/55", State: "OPEN"}},
				},
			}, pr)

			count := 0
			for _, n := range g.Nodes {
				if n.Number == 55 {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("node 55 count = %d, want 1", count)
			}
			got := nodeByNumber(t, g, 55)
			want := GraphNode{
				Number:   55,
				Title:    "Pull request #55",
				URL:      pr.URL,
				State:    pr.State,
				Kind:     "pr",
				Mark:     tc.wantMark,
				Frontier: false,
				External: false,
			}
			if got != want {
				t.Errorf("pr node = %+v, want %+v", got, want)
			}
		})
	}
}

func TestBuildGraphParsesExternalRepoAndOmitsInvalidURLs(t *testing.T) {
	blockers := []Blocker{
		{Number: 101, Title: "Issue URL", URL: "https://github.com/org-a/repo-a/issues/101", State: "CLOSED"},
		{Number: 102, Title: "PR URL", URL: "https://github.com/org-b/repo-b/pull/102/files", State: "OPEN"},
		{Number: 103, Title: "Empty URL", URL: "", State: "OPEN"},
		{Number: 104, Title: "No host", URL: "/org-c/repo-c/issues/104", State: "OPEN"},
		{Number: 105, Title: "Blob URL", URL: "https://github.com/org-d/repo-d/blob/main/file.go", State: "OPEN"},
		{Number: 106, Title: "Trailing slash", URL: "https://github.com/org-e/repo-e/issues/", State: "OPEN"},
	}
	g := BuildGraph([]Artifact{{Number: 10, Kind: KindTicket, State: "OPEN", Blockers: blockers}}, nil)

	wantRepo := map[int]string{
		101: "org-a/repo-a",
		102: "org-b/repo-b",
		103: "",
		104: "",
		105: "",
		106: "",
	}
	for num, want := range wantRepo {
		node := nodeByNumber(t, g, num)
		if node.Kind != "external" || !node.External || node.Mark != "" {
			t.Errorf("external node %d = %+v, want kind=external, external=true, empty mark", num, node)
		}
		if node.Repo != want {
			t.Errorf("external node %d repo = %q, want %q", num, node.Repo, want)
		}
		raw, err := json.Marshal(node)
		if err != nil {
			t.Fatalf("marshal node %d: %v", num, err)
		}
		hasRepo := strings.Contains(string(raw), `"repo":`)
		if (want != "") != hasRepo {
			t.Errorf("node %d JSON = %s, want repo present=%v", num, raw, want != "")
		}
		if strings.Contains(string(raw), `"mark":`) {
			t.Errorf("node %d JSON unexpectedly includes mark: %s", num, raw)
		}
	}
}

func TestBuildGraphAppendsProcessEdgesAcrossTiersAndSkipsShadows(t *testing.T) {
	t.Run("full tier chain with external blocker and ticket-to-bug blocker", func(t *testing.T) {
		pr := &PullRequest{Number: 90, State: "OPEN", URL: "https://github.com/acme/api/pull/90"}
		g := BuildGraph([]Artifact{
			{Number: 1, Kind: KindMap, State: "CLOSED"},
			{Number: 2, Kind: KindDecision, State: "CLOSED"},
			{Number: 3, Kind: KindSpec, State: "OPEN"},
			{
				Number:   10,
				Kind:     KindTicket,
				State:    "OPEN",
				Blockers: []Blocker{{Number: 99, Title: "External", URL: "https://github.com/ext/lib/issues/99", State: "OPEN"}},
			},
			{
				Number:   11,
				Kind:     KindBug,
				State:    "OPEN",
				Blockers: []Blocker{{Number: 10, State: "OPEN"}},
			},
			{
				Number:   12,
				Kind:     KindTicket,
				State:    "OPEN",
				Blockers: []Blocker{{Number: 3, State: "OPEN"}},
			},
		}, pr)

		want := []GraphEdge{
			{From: 99, To: 10, Kind: EdgeBlocks},
			{From: 10, To: 11, Kind: EdgeBlocks},
			{From: 3, To: 12, Kind: EdgeBlocks},
			{From: 1, To: 2, Kind: EdgeProcess},
			{From: 2, To: 3, Kind: EdgeProcess},
			{From: 3, To: 10, Kind: EdgeProcess},
			{From: 11, To: 90, Kind: EdgeProcess},
			{From: 12, To: 90, Kind: EdgeProcess},
		}
		if !reflect.DeepEqual(g.Edges, want) {
			t.Errorf("edges = %+v, want %+v", g.Edges, want)
		}
	})

	t.Run("skips empty intermediate tiers and shadows existing blocks edge", func(t *testing.T) {
		pr := &PullRequest{Number: 91, State: "MERGED", URL: "https://github.com/acme/api/pull/91"}
		g := BuildGraph([]Artifact{
			{Number: 1, Kind: KindMap, State: "OPEN"},
			{Number: 10, Kind: KindTicket, State: "OPEN", Blockers: []Blocker{{Number: 1, State: "OPEN"}}},
			{Number: 11, Kind: KindTicket, State: "OPEN"},
		}, pr)

		want := []GraphEdge{
			{From: 1, To: 10, Kind: EdgeBlocks},
			{From: 1, To: 11, Kind: EdgeProcess},
			{From: 10, To: 91, Kind: EdgeProcess},
			{From: 11, To: 91, Kind: EdgeProcess},
		}
		if !reflect.DeepEqual(g.Edges, want) {
			t.Errorf("edges = %+v, want %+v", g.Edges, want)
		}
	})

	t.Run("connects last non-empty pre-ticket tier to pr when no ticket or bug exists", func(t *testing.T) {
		pr := &PullRequest{Number: 92, State: "OPEN", URL: "https://github.com/acme/api/pull/92"}
		g := BuildGraph([]Artifact{
			{Number: 1, Kind: KindMap, State: "CLOSED"},
			{Number: 2, Kind: KindDecision, State: "CLOSED"},
		}, pr)

		want := []GraphEdge{
			{From: 1, To: 2, Kind: EdgeProcess},
			{From: 2, To: 92, Kind: EdgeProcess},
		}
		if !reflect.DeepEqual(g.Edges, want) {
			t.Errorf("edges = %+v, want %+v", g.Edges, want)
		}
	})

	t.Run("skips self-edges", func(t *testing.T) {
		pr := &PullRequest{Number: 10, State: "OPEN", URL: "https://github.com/acme/api/pull/10"}
		g := BuildGraph([]Artifact{
			{Number: 10, Kind: KindTicket, State: "OPEN"},
		}, pr)

		if len(g.Edges) != 0 {
			t.Errorf("edges = %+v, want none when ticket shares pr number", g.Edges)
		}
	})
}

func TestBuildFlowPassesPullRequestToGraph(t *testing.T) {
	pr := &PullRequest{Number: 88, State: "OPEN", URL: "https://github.com/acme/api/pull/88", Stale: true}
	d := BuildFlow(Flow{
		Repository:  "acme/api",
		Slug:        "flow-a",
		PullRequest: pr,
		Artifacts:   []Artifact{{Number: 10, Kind: KindTicket, State: "CLOSED"}},
	}, Snapshot{State: StateReady})

	node := nodeByNumber(t, d.Graph, 88)
	if node.Kind != "pr" || node.Mark != MarkOpen {
		t.Errorf("flow graph pr node = %+v, want kind=pr mark=open", node)
	}
	wantEdge := GraphEdge{From: 10, To: 88, Kind: EdgeProcess}
	if !reflect.DeepEqual(d.Graph.Edges, []GraphEdge{wantEdge}) {
		t.Errorf("flow graph edges = %+v, want %+v", d.Graph.Edges, []GraphEdge{wantEdge})
	}
}


