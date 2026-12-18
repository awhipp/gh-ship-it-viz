package flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

func loadRawIssuesFixture(t *testing.T, name string) []rawIssue {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var items []rawIssue
	if err := json.Unmarshal(data, &items); err != nil {
		t.Fatalf("unmarshal fixture %s: %v", name, err)
	}
	return items
}

func loadRawPRsFixture(t *testing.T, name string) []rawPR {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var items []rawPR
	if err := json.Unmarshal(data, &items); err != nil {
		t.Fatalf("unmarshal fixture %s: %v", name, err)
	}
	return items
}

func TestClassifyFlowFixturesParity(t *testing.T) {
	t.Run("full flow with synced open PR", func(t *testing.T) {
		rawIssues := loadRawIssuesFixture(t, "issues_full.json")
		rawPRs := loadRawPRsFixture(t, "prs_open_synced.json")
		got, err := classifyFlow("acme/api", "flow-a", rawIssues, rawPRs, false)
		if err != nil {
			t.Fatalf("classifyFlow: %v", err)
		}
		if got.Map == nil || got.Map.Number != 1 {
			t.Errorf("map = %v, want 1", got.Map)
		}
		if got.Spec == nil || got.Spec.Number != 6 {
			t.Errorf("spec = %v, want 6", got.Spec)
		}
		if want := []int{2, 3, 4, 5}; !reflect.DeepEqual(issueNumbers(got.DecisionTickets), want) {
			t.Errorf("decision tickets = %v, want %v", issueNumbers(got.DecisionTickets), want)
		}
		if want := []int{7, 8, 9, 11}; !reflect.DeepEqual(issueNumbers(got.Tickets), want) {
			t.Errorf("tickets = %v, want %v", issueNumbers(got.Tickets), want)
		}
		if want := []int{10, 11}; !reflect.DeepEqual(issueNumbers(got.Bugs), want) {
			t.Errorf("bugs = %v, want %v", issueNumbers(got.Bugs), want)
		}
		wantCounts := TicketCounts{Closed: 1, Open: 3, OpenValidated: 2}
		if got.TicketCounts != wantCounts {
			t.Errorf("ticketCounts = %+v, want %+v", got.TicketCounts, wantCounts)
		}
		if got.Branch != "feat/flow-a" {
			t.Errorf("branch = %q, want feat/flow-a", got.Branch)
		}
		if got.PullRequest == nil || got.PullRequest.Number != 16 || got.PullRequest.Stale {
			t.Errorf("pullRequest = %+v, want PR 16 synced", got.PullRequest)
		}
		if len(got.Tickets[1].Blockers) != 1 || got.Tickets[1].Blockers[0].Number != 7 {
			t.Errorf("ticket 8 blockers = %+v, want blocker 7", got.Tickets[1].Blockers)
		}
		if len(got.Warnings) != 0 {
			t.Errorf("warnings = %q, want none", got.Warnings)
		}
	})

	t.Run("map and spec selection", func(t *testing.T) {
		rawIssues := loadRawIssuesFixture(t, "issues_selection.json")
		rawPRs := loadRawPRsFixture(t, "prs_states.json")
		got, err := classifyFlow("acme/api", "flow-sel", rawIssues, rawPRs, false)
		if err != nil {
			t.Fatalf("classifyFlow: %v", err)
		}
		if got.Map == nil || got.Map.Number != 6 {
			t.Errorf("map = %v, want 6", got.Map)
		}
		if got.Spec == nil || got.Spec.Number != 9 {
			t.Errorf("spec = %v, want 9", got.Spec)
		}
		if got.SpecStateReason != "NOT_PLANNED" {
			t.Errorf("specStateReason = %q, want NOT_PLANNED", got.SpecStateReason)
		}
		if got.Branch != "feat/earlier" {
			t.Errorf("branch = %q, want feat/earlier", got.Branch)
		}
		if got.PullRequest == nil || got.PullRequest.Number != 11 || got.PullRequest.State != "MERGED" {
			t.Errorf("pullRequest = %+v, want PR 11 MERGED", got.PullRequest)
		}
	})

	t.Run("no branch ignores PRs", func(t *testing.T) {
		rawIssues := loadRawIssuesFixture(t, "issues_no_branch.json")
		rawPRs := loadRawPRsFixture(t, "prs_open_synced.json")
		got, err := classifyFlow("octocat/tools", "flow-nobranch", rawIssues, rawPRs, false)
		if err != nil {
			t.Fatalf("classifyFlow: %v", err)
		}
		if got.Branch != "" || got.PullRequest != nil {
			t.Errorf("branch=%q pullRequest=%+v, want empty and nil", got.Branch, got.PullRequest)
		}
	})

	t.Run("blockers and frontier fixtures", func(t *testing.T) {
		blk, err := classifyFlow("acme/api", "flow-blk", loadRawIssuesFixture(t, "issues_blockers.json"), nil, false)
		if err != nil {
			t.Fatalf("issues_blockers: %v", err)
		}
		if frontierCount(blk.Tickets) != 1 || !blk.Tickets[2].Frontier {
			t.Errorf("issues_blockers frontier = %+v, want ticket 12", blk.Tickets)
		}

		stuck, err := classifyFlow("acme/api", "flow-stuck", loadRawIssuesFixture(t, "issues_all_blocked.json"), nil, false)
		if err != nil {
			t.Fatalf("issues_all_blocked: %v", err)
		}
		if frontierCount(stuck.Tickets) != 0 {
			t.Errorf("issues_all_blocked frontier count = %d, want 0", frontierCount(stuck.Tickets))
		}

		open, err := classifyFlow("acme/api", "flow-open", loadRawIssuesFixture(t, "issues_unblocked_first.json"), nil, false)
		if err != nil {
			t.Fatalf("issues_unblocked_first: %v", err)
		}
		if frontierCount(open.Tickets) != 1 || !open.Tickets[1].Frontier {
			t.Errorf("issues_unblocked_first frontier = %+v, want middle ticket", open.Tickets)
		}

		closed, err := classifyFlow("octocat/tools", "flow-b", loadRawIssuesFixture(t, "issues_closed_merged.json"), loadRawPRsFixture(t, "prs_states.json"), false)
		if err != nil {
			t.Fatalf("issues_closed_merged: %v", err)
		}
		if frontierCount(closed.Tickets) != 0 || closed.Branch != "feat/flow-b" || closed.PullRequest == nil || closed.PullRequest.Number != 11 {
			t.Errorf("issues_closed_merged got = %+v, want 0 frontier and PR 11", closed)
		}
	})

	t.Run("truncation warning controlled by flag", func(t *testing.T) {
		rawIssues := loadRawIssuesFixture(t, "issues_truncated.json")
		warned, err := classifyFlow("acme/big", "flow-big", rawIssues, nil, true)
		if err != nil {
			t.Fatalf("classifyFlow(truncated=true): %v", err)
		}
		if len(warned.Warnings) != 1 || !strings.Contains(warned.Warnings[0], "acme/big") || !strings.Contains(warned.Warnings[0], "flow-big") {
			t.Errorf("warnings = %q, want truncation warning naming acme/big and flow-big", warned.Warnings)
		}

		clean, err := classifyFlow("acme/big", "flow-big", rawIssues, nil, false)
		if err != nil {
			t.Fatalf("classifyFlow(truncated=false): %v", err)
		}
		if len(clean.Warnings) != 0 {
			t.Errorf("warnings = %q, want none when truncated=false", clean.Warnings)
		}
	})

	t.Run("all PR fixtures selection and staleness", func(t *testing.T) {
		rawIssues := loadRawIssuesFixture(t, "issues_full.json")
		tests := []struct {
			file      string
			wantNum   int
			wantState string
			wantStale bool
		}{
			{"prs_states.json", 11, "MERGED", false},
			{"prs_open_stale.json", 18, "OPEN", true},
			{"prs_open_mismatch.json", 15, "OPEN", true},
			{"prs_open_synced.json", 16, "OPEN", false},
			{"prs_closed_only.json", 9, "CLOSED", false},
		}
		for _, tt := range tests {
			t.Run(tt.file, func(t *testing.T) {
				got, err := classifyFlow("acme/api", "flow-a", rawIssues, loadRawPRsFixture(t, tt.file), false)
				if err != nil {
					t.Fatalf("classifyFlow: %v", err)
				}
				if got.PullRequest == nil || got.PullRequest.Number != tt.wantNum || got.PullRequest.State != tt.wantState || got.PullRequest.Stale != tt.wantStale {
					t.Errorf("pullRequest = %+v, want {%d %s stale=%v}", got.PullRequest, tt.wantNum, tt.wantState, tt.wantStale)
				}
			})
		}
	})
}

type recordedCall struct {
	args  []string
	query string
	vars  map[string]string
}

type scriptRunner struct {
	calls   []recordedCall
	handler func(callIndex int, call recordedCall) (ghrunner.Result, error)
}

func (s *scriptRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	cp := append([]string(nil), args...)
	call := recordedCall{args: cp, vars: map[string]string{}}
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-f" {
			k, v, ok := strings.Cut(args[i+1], "=")
			if ok {
				if k == "query" {
					call.query = v
				} else {
					call.vars[k] = v
				}
			}
			i++
		}
	}
	idx := len(s.calls)
	s.calls = append(s.calls, call)
	return s.handler(idx, call)
}

type parsedAlias struct {
	alias   string
	owner   string
	name    string
	specNum int
	branch  string
	after   string
}

func parseAliases(call recordedCall) []parsedAlias {
	var out []parsedAlias
	issueAliasRe := regexp.MustCompile(`(r(\d+)):\s*repository\(owner:\s*\$(owner\d+),\s*name:\s*\$(name\d+)\)\s*\{\s*issues\(([^)]*)\)`)
	for _, m := range issueAliasRe.FindAllStringSubmatch(call.query, -1) {
		after := ""
		if am := regexp.MustCompile(`after:\s*\$(after\d+)`).FindStringSubmatch(m[5]); am != nil {
			after = call.vars[am[1]]
		}
		out = append(out, parsedAlias{
			alias: m[1],
			owner: call.vars[m[3]],
			name:  call.vars[m[4]],
			after: after,
		})
	}
	if len(out) > 0 {
		return out
	}
	specAliasRe := regexp.MustCompile(`(s\d+):\s*repository\(owner:\s*\$(owner\d+),\s*name:\s*\$(name\d+)\)\s*\{\s*issue\(number:\s*(\d+)\)`)
	for _, m := range specAliasRe.FindAllStringSubmatch(call.query, -1) {
		var num int
		fmt.Sscanf(m[4], "%d", &num)
		out = append(out, parsedAlias{
			alias:   m[1],
			owner:   call.vars[m[2]],
			name:    call.vars[m[3]],
			specNum: num,
		})
	}
	if len(out) > 0 {
		return out
	}
	prAliasRe := regexp.MustCompile(`(p\d+):\s*repository\(owner:\s*\$(owner\d+),\s*name:\s*\$(name\d+)\)\s*\{\s*pullRequests\(headRefName:\s*\$(b\d+)`)
	for _, m := range prAliasRe.FindAllStringSubmatch(call.query, -1) {
		out = append(out, parsedAlias{
			alias:  m[1],
			owner:  call.vars[m[2]],
			name:   call.vars[m[3]],
			branch: call.vars[m[4]],
		})
	}
	return out
}

func jsonResult(v any, exitCode int, stderr string) ghrunner.Result {
	b, _ := json.Marshal(v)
	return ghrunner.Result{Stdout: b, ExitCode: exitCode, Stderr: []byte(stderr)}
}

func makeGQLIssue(num int, title, state, stateReason string, labels []string, blockers []Blocker) map[string]any {
	labelNodes := make([]map[string]any, 0, len(labels))
	for _, l := range labels {
		labelNodes = append(labelNodes, map[string]any{"name": l})
	}
	blockerNodes := make([]map[string]any, 0, len(blockers))
	for _, b := range blockers {
		blockerNodes = append(blockerNodes, map[string]any{
			"number": b.Number,
			"title":  b.Title,
			"url":    b.URL,
			"state":  b.State,
		})
	}
	return map[string]any{
		"number":      num,
		"title":       title,
		"url":         fmt.Sprintf("https://github.com/example/repo/issues/%d", num),
		"state":       state,
		"stateReason": stateReason,
		"labels":      map[string]any{"nodes": labelNodes},
		"blockedBy":   map[string]any{"nodes": blockerNodes, "totalCount": len(blockerNodes)},
	}
}

func rawIssuesToGQL(raw []rawIssue) []map[string]any {
	out := make([]map[string]any, 0, len(raw))
	for _, ri := range raw {
		labels := make([]string, 0, len(ri.Labels))
		for _, l := range ri.Labels {
			labels = append(labels, l.Name)
		}
		blockers, _ := ParseBlockedBy(ri.BlockedBy)
		node := makeGQLIssue(ri.Number, ri.Title, ri.State, ri.StateReason, labels, blockers)
		node["url"] = ri.URL
		out = append(out, node)
	}
	return out
}

func TestReadBatchEmptyRequests(t *testing.T) {
	runner := &scriptRunner{
		handler: func(int, recordedCall) (ghrunner.Result, error) {
			t.Fatal("unexpected gh call for empty requests")
			return ghrunner.Result{}, nil
		},
	}
	got, err := ReadBatch(context.Background(), runner, nil)
	if err != nil {
		t.Fatalf("ReadBatch: %v", err)
	}
	if len(got) != 0 || got == nil {
		t.Errorf("got = %#v, want empty non-nil map", got)
	}
	if len(runner.calls) != 0 {
		t.Errorf("calls = %d, want 0", len(runner.calls))
	}
}

func TestReadBatchMalformedRepository(t *testing.T) {
	runner := &scriptRunner{
		handler: func(_ int, call recordedCall) (ghrunner.Result, error) {
			aliases := parseAliases(call)
			if len(aliases) != 1 || aliases[0].owner != "acme" || aliases[0].name != "ok" {
				t.Fatalf("unexpected aliases: %+v", aliases)
			}
			return jsonResult(map[string]any{
				"data": map[string]any{
					aliases[0].alias: map[string]any{
						"issues": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes": []map[string]any{
								makeGQLIssue(1, "[ok-flow] Ticket: ready", "OPEN", "", []string{labelTicket}, nil),
							},
						},
					},
				},
			}, 0, ""), nil
		},
	}

	reqs := []RepoRequest{
		{Repository: "no-slash", Slugs: []string{"x"}},
		{Repository: "/missing-owner", Slugs: []string{"x"}},
		{Repository: "missing-name/", Slugs: []string{"x"}},
		{Repository: "a/b/c", Slugs: []string{"x"}},
		{Repository: "acme/bad name", Slugs: []string{"x"}},
		{Repository: "acme/ok", Slugs: []string{"ok-flow"}},
	}
	got, err := ReadBatch(context.Background(), runner, reqs)
	if err != nil {
		t.Fatalf("ReadBatch: %v", err)
	}
	for _, bad := range []string{"no-slash", "/missing-owner", "missing-name/", "a/b/c", "acme/bad name"} {
		if got[bad].Err == nil {
			t.Errorf("repo %q: Err = nil, want malformed repo error", bad)
		}
	}
	if got["acme/ok"].Err != nil || len(got["acme/ok"].Flows["ok-flow"].Tickets) != 1 {
		t.Errorf("acme/ok = %+v, want success with 1 ticket", got["acme/ok"])
	}
	if len(runner.calls) != 1 {
		t.Errorf("calls = %d, want 1", len(runner.calls))
	}
}

func TestReadBatchThreePhaseGroupingAndDedup(t *testing.T) {
	fullIssues := loadRawIssuesFixture(t, "issues_full.json")
	syncedPRs := loadRawPRsFixture(t, "prs_open_synced.json")
	mergedPRs := loadRawPRsFixture(t, "prs_states.json")

	runner := &scriptRunner{
		handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
			aliases := parseAliases(call)
			switch idx {
			case 0:
				// Verify Phase 1 query contract.
				for _, wantLabel := range []string{
					"ship-it:map", "ship-it:spec", "ship-it:ticket", "ship-it:bug",
					"ship-it:research", "ship-it:prototype", "ship-it:grilling", "ship-it:task",
				} {
					if !strings.Contains(call.query, `"`+wantLabel+`"`) {
						t.Errorf("phase 1 query missing label %q: %s", wantLabel, call.query)
					}
				}
				if strings.Contains(call.query, "body") {
					t.Errorf("phase 1 query must not request body: %s", call.query)
				}
				for _, want := range []string{"states: [OPEN, CLOSED]", "first: 100", "labels(first: 25)", "blockedBy(first: 50)", "pageInfo { hasNextPage endCursor }"} {
					if !strings.Contains(call.query, want) {
						t.Errorf("phase 1 query missing %q: %s", want, call.query)
					}
				}
				for _, arg := range call.args {
					if arg == "-F" || arg == "--field" || arg == "-X" || arg == "--method" || arg == "--input" {
						t.Errorf("unexpected flag %q in %v", arg, call.args)
					}
				}
				if len(aliases) != 2 {
					t.Fatalf("phase 1 aliases = %+v, want 2 repos", aliases)
				}
				data := map[string]any{}
				for _, a := range aliases {
					repo := a.owner + "/" + a.name
					var nodes []map[string]any
					if repo == "acme/api" {
						nodes = rawIssuesToGQL(fullIssues)
						nodes = append(nodes,
							makeGQLIssue(50, "[flow-a-extra] Spec: wrong prefix", "OPEN", "", []string{labelSpec}, nil),
							makeGQLIssue(51, "[flow-shared] Spec: shared branch", "OPEN", "", []string{labelSpec}, nil),
							makeGQLIssue(52, "[unrequested] Spec: ignore me", "OPEN", "", []string{labelSpec}, nil),
						)
					} else {
						nodes = []map[string]any{
							makeGQLIssue(20, "[other-flow] Spec: same branch name", "OPEN", "", []string{labelSpec}, nil),
							makeGQLIssue(21, "[other-flow] Spec: closed lower priority", "CLOSED", "COMPLETED", []string{labelSpec}, nil),
						}
					}
					data[a.alias] = map[string]any{
						"issues": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes":    nodes,
						},
					}
				}
				return jsonResult(map[string]any{"data": data}, 0, ""), nil
			case 1:
				// Phase 2: only selected specs (6 and 51 in acme/api, 20 in octocat/tools; not 21 or 52).
				if len(aliases) != 3 {
					t.Fatalf("phase 2 aliases = %+v, want 3 selected specs", aliases)
				}
				wantBodies := map[string]string{
					"acme/api#6":       "## Source\n- **Branch**: feat/flow-a\n",
					"acme/api#51":      "## Source\n- **Branch**: feat/flow-a\n",
					"octocat/tools#20": "## Source\n- **Branch**: feat/flow-a\n",
				}
				data := map[string]any{}
				for _, a := range aliases {
					key := fmt.Sprintf("%s/%s#%d", a.owner, a.name, a.specNum)
					body, ok := wantBodies[key]
					if !ok {
						t.Fatalf("unexpected spec body fetch for %s", key)
					}
					data[a.alias] = map[string]any{"issue": map[string]any{"body": body}}
				}
				return jsonResult(map[string]any{"data": data}, 0, ""), nil
			case 2:
				// Phase 3: deduplicated (acme/api, feat/flow-a) + separate (octocat/tools, feat/flow-a).
				if !strings.Contains(call.query, "states: [OPEN, CLOSED, MERGED], first: 100, orderBy: {field: CREATED_AT, direction: DESC}") {
					t.Errorf("phase 3 query missing pullRequests arguments: %s", call.query)
				}
				if len(aliases) != 2 {
					t.Fatalf("phase 3 aliases = %+v, want 2 unique (repo, branch) pairs", aliases)
				}
				data := map[string]any{}
				for _, a := range aliases {
					if a.branch != "feat/flow-a" {
						t.Fatalf("unexpected branch %q", a.branch)
					}
					if a.owner+"/"+a.name == "acme/api" {
						data[a.alias] = map[string]any{"pullRequests": map[string]any{"nodes": syncedPRs}}
					} else {
						data[a.alias] = map[string]any{"pullRequests": map[string]any{"nodes": mergedPRs}}
					}
				}
				return jsonResult(map[string]any{"data": data}, 0, ""), nil
			default:
				t.Fatalf("unexpected call %d: %v", idx, call.args)
				return ghrunner.Result{}, nil
			}
		},
	}

	reqs := []RepoRequest{
		{Repository: "acme/api", Slugs: []string{"flow-a", "flow-shared"}},
		{Repository: "octocat/tools", Slugs: []string{"other-flow"}},
	}
	got, err := ReadBatch(context.Background(), runner, reqs)
	if err != nil {
		t.Fatalf("ReadBatch: %v", err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("calls = %d, want 3 (phase 1, 2, 3)", len(runner.calls))
	}

	// Verify parity with classifyFlow for flow-a.
	legacy, err := classifyFlow("acme/api", "flow-a", loadRawIssuesFixture(t, "issues_full.json"), loadRawPRsFixture(t, "prs_open_synced.json"), false)
	if err != nil {
		t.Fatalf("classifyFlow: %v", err)
	}
	flowA := got["acme/api"].Flows["flow-a"]
	if flowA.Map == nil || flowA.Map.Number != legacy.Map.Number ||
		flowA.Spec == nil || flowA.Spec.Number != legacy.Spec.Number ||
		!reflect.DeepEqual(issueNumbers(flowA.DecisionTickets), issueNumbers(legacy.DecisionTickets)) ||
		!reflect.DeepEqual(issueNumbers(flowA.Tickets), issueNumbers(legacy.Tickets)) ||
		!reflect.DeepEqual(issueNumbers(flowA.Bugs), issueNumbers(legacy.Bugs)) ||
		flowA.TicketCounts != legacy.TicketCounts ||
		flowA.Branch != legacy.Branch ||
		!reflect.DeepEqual(flowA.PullRequest, legacy.PullRequest) {
		t.Errorf("flow-a mismatch\ngot:  %+v\nwant: %+v", flowA, legacy)
	}
	if _, exists := got["acme/api"].Flows["unrequested"]; exists {
		t.Errorf("unrequested slug included in Flows")
	}
	if got["acme/api"].Flows["flow-shared"].PullRequest == nil || got["acme/api"].Flows["flow-shared"].PullRequest.Number != 16 {
		t.Errorf("flow-shared PR = %+v, want PR 16", got["acme/api"].Flows["flow-shared"].PullRequest)
	}
	if got["octocat/tools"].Flows["other-flow"].PullRequest == nil || got["octocat/tools"].Flows["other-flow"].PullRequest.Number != 11 {
		t.Errorf("other-flow PR = %+v, want PR 11 MERGED", got["octocat/tools"].Flows["other-flow"].PullRequest)
	}
	if got["acme/api"].Flows["flow-a"].PullRequest == got["acme/api"].Flows["flow-shared"].PullRequest {
		t.Errorf("flows sharing (repo, branch) should not alias the same PullRequest pointer")
	}
	// Verify all three phase commands pass ghrunner's read-only allowlist.
	t.Setenv("PATH", "")
	execRunner := ghrunner.ExecRunner{}
	for i, c := range runner.calls {
		_, err := execRunner.Run(context.Background(), c.args...)
		if errors.Is(err, ghrunner.ErrNotAllowed) {
			t.Errorf("call %d rejected by ghrunner allowlist: %v", i, c.args)
		}
	}
}

func TestReadBatchPagination1000IssuesNoWarning(t *testing.T) {
	runner := &scriptRunner{
		handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
			aliases := parseAliases(call)
			data := map[string]any{}
			if idx == 0 {
				if len(aliases) != 2 {
					t.Fatalf("page 1 aliases = %d, want 2", len(aliases))
				}
			} else {
				if len(aliases) != 1 || aliases[0].owner+"/"+aliases[0].name != "acme/big" {
					t.Fatalf("page %d aliases = %+v, want only acme/big", idx+1, aliases)
				}
				wantAfter := fmt.Sprintf("cur-%d", idx)
				if aliases[0].after != wantAfter {
					t.Fatalf("page %d after = %q, want %q", idx+1, aliases[0].after, wantAfter)
				}
			}
			for _, a := range aliases {
				repo := a.owner + "/" + a.name
				if repo == "acme/small" {
					data[a.alias] = map[string]any{
						"issues": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes": []map[string]any{
								makeGQLIssue(1, "[small] Ticket: only", "OPEN", "", []string{labelTicket}, nil),
							},
						},
					}
					continue
				}
				nodes := make([]map[string]any, 0, repoIssuePageSize)
				base := idx * repoIssuePageSize
				for i := 1; i <= repoIssuePageSize; i++ {
					num := base + i
					nodes = append(nodes, makeGQLIssue(num, fmt.Sprintf("[big] Ticket: item %d", num), "OPEN", "", []string{labelTicket}, nil))
				}
				hasNext := idx < 9
				endCursor := ""
				if hasNext {
					endCursor = fmt.Sprintf("cur-%d", idx+1)
				}
				data[a.alias] = map[string]any{
					"issues": map[string]any{
						"pageInfo": map[string]any{"hasNextPage": hasNext, "endCursor": endCursor},
						"nodes":    nodes,
					},
				}
			}
			return jsonResult(map[string]any{"data": data}, 0, ""), nil
		},
	}

	got, err := ReadBatch(context.Background(), runner, []RepoRequest{
		{Repository: "acme/big", Slugs: []string{"big"}},
		{Repository: "acme/small", Slugs: []string{"small"}},
	})
	if err != nil {
		t.Fatalf("ReadBatch: %v", err)
	}
	if len(runner.calls) != 10 {
		t.Fatalf("calls = %d, want 10 paginated phase 1 calls", len(runner.calls))
	}
	big := got["acme/big"].Flows["big"]
	if len(big.Tickets) != 1000 {
		t.Errorf("big tickets = %d, want 1000", len(big.Tickets))
	}
	if len(big.Warnings) != 0 {
		t.Errorf("big warnings = %q, want none for exact 1000 paginated issues", big.Warnings)
	}
}

func TestReadBatchChunksPhase1AndDetails(t *testing.T) {
	t.Run("phase 1 chunks at maxRepoAliases", func(t *testing.T) {
		var sizes []int
		runner := &scriptRunner{
			handler: func(_ int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				sizes = append(sizes, len(aliases))
				data := map[string]any{}
				for _, a := range aliases {
					data[a.alias] = map[string]any{
						"issues": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes":    []map[string]any{},
						},
					}
				}
				return jsonResult(map[string]any{"data": data}, 0, ""), nil
			},
		}
		reqs := make([]RepoRequest, 25)
		for i := range reqs {
			reqs[i] = RepoRequest{Repository: fmt.Sprintf("org/repo-%d", i), Slugs: []string{"s"}}
		}
		if _, err := ReadBatch(context.Background(), runner, reqs); err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if want := []int{20, 5}; !reflect.DeepEqual(sizes, want) {
			t.Errorf("phase 1 chunk sizes = %v, want %v", sizes, want)
		}
	})

	t.Run("phase 2 and phase 3 chunk at maxDetailAliases", func(t *testing.T) {
		var sizes []int
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				sizes = append(sizes, len(aliases))
				data := map[string]any{}
				if idx == 0 {
					nodes := make([]map[string]any, 55)
					for i := 0; i < 55; i++ {
						nodes[i] = makeGQLIssue(i+1, fmt.Sprintf("[s%d] Spec: spec %d", i, i), "OPEN", "", []string{labelSpec}, nil)
					}
					data[aliases[0].alias] = map[string]any{
						"issues": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes":    nodes,
						},
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				}
				if aliases[0].specNum > 0 {
					for _, a := range aliases {
						data[a.alias] = map[string]any{
							"issue": map[string]any{
								"body": fmt.Sprintf("## Source\n- **Branch**: feat/b-%d\n", a.specNum),
							},
						}
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				}
				for _, a := range aliases {
					data[a.alias] = map[string]any{"pullRequests": map[string]any{"nodes": []any{}}}
				}
				return jsonResult(map[string]any{"data": data}, 0, ""), nil
			},
		}
		slugs := make([]string, 55)
		for i := range slugs {
			slugs[i] = fmt.Sprintf("s%d", i)
		}
		if _, err := ReadBatch(context.Background(), runner, []RepoRequest{{Repository: "acme/many", Slugs: slugs}}); err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if want := []int{1, 50, 5, 50, 5}; !reflect.DeepEqual(sizes, want) {
			t.Errorf("chunk sizes = %v, want %v", sizes, want)
		}
	})
}

func TestReadBatchSkipsUnneededPhasesAndSkipSlugs(t *testing.T) {
	t.Run("no selected spec skips phase 2 and phase 3", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(_ int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				return jsonResult(map[string]any{
					"data": map[string]any{
						aliases[0].alias: map[string]any{
							"issues": map[string]any{
								"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
								"nodes": []map[string]any{
									makeGQLIssue(1, "[only-map] Map: root", "OPEN", "", []string{labelMap}, nil),
								},
							},
						},
					},
				}, 0, ""), nil
			},
		}
		got, err := ReadBatch(context.Background(), runner, []RepoRequest{{Repository: "acme/api", Slugs: []string{"only-map"}}})
		if err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if len(runner.calls) != 1 {
			t.Fatalf("calls = %d, want 1", len(runner.calls))
		}
		if got["acme/api"].Flows["only-map"].Map == nil {
			t.Errorf("expected map issue")
		}
	})

	t.Run("spec without branch skips phase 3", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				if idx == 0 {
					return jsonResult(map[string]any{
						"data": map[string]any{
							aliases[0].alias: map[string]any{
								"issues": map[string]any{
									"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
									"nodes": []map[string]any{
										makeGQLIssue(5, "[nobranch] Spec: draft", "OPEN", "", []string{labelSpec}, nil),
									},
								},
							},
						},
					}, 0, ""), nil
				}
				return jsonResult(map[string]any{
					"data": map[string]any{
						aliases[0].alias: map[string]any{"issue": map[string]any{"body": "## Problem\nNo branch.\n"}},
					},
				}, 0, ""), nil
			},
		}
		if _, err := ReadBatch(context.Background(), runner, []RepoRequest{{Repository: "acme/api", Slugs: []string{"nobranch"}}}); err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if len(runner.calls) != 2 {
			t.Fatalf("calls = %d, want 2", len(runner.calls))
		}
	})

	t.Run("skip slugs omitted from Flows and detail phases", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				switch idx {
				case 0:
					return jsonResult(map[string]any{
						"data": map[string]any{
							aliases[0].alias: map[string]any{
								"issues": map[string]any{
									"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
									"nodes": []map[string]any{
										makeGQLIssue(1, "[active] Spec: keep", "OPEN", "", []string{labelSpec}, nil),
										makeGQLIssue(2, "[settled] Spec: skip", "CLOSED", "COMPLETED", []string{labelSpec}, nil),
									},
								},
							},
						},
					}, 0, ""), nil
				case 1:
					if len(aliases) != 1 || aliases[0].specNum != 1 {
						t.Fatalf("phase 2 aliases = %+v, want only spec 1", aliases)
					}
					return jsonResult(map[string]any{
						"data": map[string]any{
							aliases[0].alias: map[string]any{"issue": map[string]any{"body": "## Source\n- **Branch**: feat/active\n"}},
						},
					}, 0, ""), nil
				case 2:
					if len(aliases) != 1 || aliases[0].branch != "feat/active" {
						t.Fatalf("phase 3 aliases = %+v, want only feat/active", aliases)
					}
					return jsonResult(map[string]any{
						"data": map[string]any{
							aliases[0].alias: map[string]any{"pullRequests": map[string]any{"nodes": []any{}}},
						},
					}, 0, ""), nil
				default:
					t.Fatalf("unexpected call %d", idx)
					return ghrunner.Result{}, nil
				}
			},
		}
		got, err := ReadBatch(context.Background(), runner, []RepoRequest{
			{Repository: "acme/api", Slugs: []string{"active", "settled"}, SkipSlugs: map[string]bool{"settled": true}},
		})
		if err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if _, ok := got["acme/api"].Flows["settled"]; ok {
			t.Errorf("settled slug should be omitted from Flows")
		}
		if _, ok := got["acme/api"].Flows["active"]; !ok {
			t.Errorf("active slug missing from Flows")
		}
	})

	t.Run("all slugs skipped makes zero calls", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				t.Fatal("unexpected call when all slugs are skipped")
				return ghrunner.Result{}, nil
			},
		}
		got, err := ReadBatch(context.Background(), runner, []RepoRequest{
			{Repository: "acme/api", Slugs: []string{"settled"}, SkipSlugs: map[string]bool{"settled": true}},
		})
		if err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if len(got["acme/api"].Flows) != 0 || got["acme/api"].Err != nil {
			t.Errorf("got = %+v, want empty Flows and nil Err", got["acme/api"])
		}
	})
}

func TestReadBatchPartialAliasErrors(t *testing.T) {
	baseReqs := []RepoRequest{
		{Repository: "acme/bad", Slugs: []string{"s"}},
		{Repository: "acme/good", Slugs: []string{"s"}},
	}

	t.Run("phase 1 alias error on exit 0 and exit 1", func(t *testing.T) {
		for _, exitCode := range []int{0, 1} {
			t.Run(fmt.Sprintf("exit_%d", exitCode), func(t *testing.T) {
				runner := &scriptRunner{
					handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
						aliases := parseAliases(call)
						if idx == 0 {
							var badAlias string
							data := map[string]any{}
							for _, a := range aliases {
								if a.owner+"/"+a.name == "acme/bad" {
									badAlias = a.alias
									data[a.alias] = nil
								} else {
									data[a.alias] = map[string]any{
										"issues": map[string]any{
											"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
											"nodes": []map[string]any{
												makeGQLIssue(1, "[s] Spec: good", "OPEN", "", []string{labelSpec}, nil),
											},
										},
									}
								}
							}
							return jsonResult(map[string]any{
								"data": data,
								"errors": []map[string]any{
									{"type": "NOT_FOUND", "path": []any{badAlias}, "message": "Could not resolve to a Repository"},
								},
							}, exitCode, "gh: Could not resolve to a Repository"), nil
						}
						if len(aliases) != 1 || aliases[0].owner+"/"+aliases[0].name != "acme/good" {
							t.Fatalf("call %d aliases = %+v, want only acme/good", idx, aliases)
						}
						return jsonResult(map[string]any{
							"data": map[string]any{
								aliases[0].alias: map[string]any{"issue": map[string]any{"body": ""}},
							},
						}, 0, ""), nil
					},
				}
				got, err := ReadBatch(context.Background(), runner, baseReqs)
				if err != nil {
					t.Fatalf("ReadBatch: %v", err)
				}
				if got["acme/bad"].Err == nil || got["acme/bad"].Flows != nil {
					t.Errorf("acme/bad = %+v, want Err and nil Flows", got["acme/bad"])
				}
				if got["acme/good"].Err != nil || got["acme/good"].Flows["s"].Spec == nil {
					t.Errorf("acme/good = %+v, want success", got["acme/good"])
				}
			})
		}
	})

	t.Run("phase 1 page 2 alias error drops partial issues", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				switch idx {
				case 0:
					data := map[string]any{}
					for _, a := range aliases {
						hasNext := a.owner+"/"+a.name == "acme/bad"
						data[a.alias] = map[string]any{
							"issues": map[string]any{
								"pageInfo": map[string]any{"hasNextPage": hasNext, "endCursor": "c2"},
								"nodes": []map[string]any{
									makeGQLIssue(1, "[s] Spec: p1", "OPEN", "", []string{labelSpec}, nil),
								},
							},
						}
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				case 1:
					return jsonResult(map[string]any{
						"data": map[string]any{aliases[0].alias: nil},
						"errors": []map[string]any{
							{"type": "FORBIDDEN", "path": []any{aliases[0].alias}, "message": "Resource not accessible"},
						},
					}, 1, "forbidden"), nil
				case 2:
					if len(aliases) != 1 || aliases[0].owner+"/"+aliases[0].name != "acme/good" {
						t.Fatalf("phase 2 aliases = %+v, want only acme/good", aliases)
					}
					return jsonResult(map[string]any{
						"data": map[string]any{
							aliases[0].alias: map[string]any{"issue": map[string]any{"body": ""}},
						},
					}, 0, ""), nil
				default:
					t.Fatalf("unexpected call %d", idx)
					return ghrunner.Result{}, nil
				}
			},
		}
		got, err := ReadBatch(context.Background(), runner, baseReqs)
		if err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if got["acme/bad"].Err == nil || got["acme/bad"].Flows != nil {
			t.Errorf("acme/bad = %+v, want Err and nil Flows", got["acme/bad"])
		}
		if got["acme/good"].Err != nil || got["acme/good"].Flows["s"].Spec == nil {
			t.Errorf("acme/good = %+v, want success", got["acme/good"])
		}
	})

	t.Run("phase 2 alias error drops repo from phase 3", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				switch idx {
				case 0:
					data := map[string]any{}
					for _, a := range aliases {
						data[a.alias] = map[string]any{
							"issues": map[string]any{
								"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
								"nodes": []map[string]any{
									makeGQLIssue(1, "[s] Spec: spec", "OPEN", "", []string{labelSpec}, nil),
								},
							},
						}
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				case 1:
					var badAlias string
					data := map[string]any{}
					for _, a := range aliases {
						if a.owner+"/"+a.name == "acme/bad" {
							badAlias = a.alias
							data[a.alias] = nil
						} else {
							data[a.alias] = map[string]any{"issue": map[string]any{"body": "## Source\n- **Branch**: feat/good\n"}}
						}
					}
					return jsonResult(map[string]any{
						"data": data,
						"errors": []map[string]any{
							{"type": "FORBIDDEN", "path": []any{badAlias, "issue"}, "message": "forbidden"},
						},
					}, 1, "forbidden"), nil
				case 2:
					if len(aliases) != 1 || aliases[0].owner+"/"+aliases[0].name != "acme/good" {
						t.Fatalf("phase 3 aliases = %+v, want only acme/good", aliases)
					}
					return jsonResult(map[string]any{
						"data": map[string]any{
							aliases[0].alias: map[string]any{"pullRequests": map[string]any{"nodes": loadRawPRsFixture(t, "prs_open_synced.json")}},
						},
					}, 0, ""), nil
				default:
					t.Fatalf("unexpected call %d", idx)
					return ghrunner.Result{}, nil
				}
			},
		}
		got, err := ReadBatch(context.Background(), runner, baseReqs)
		if err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if got["acme/bad"].Err == nil || got["acme/bad"].Flows != nil {
			t.Errorf("acme/bad = %+v, want Err and nil Flows", got["acme/bad"])
		}
		if got["acme/good"].Err != nil || got["acme/good"].Flows["s"].PullRequest == nil {
			t.Errorf("acme/good = %+v, want success with PR", got["acme/good"])
		}
	})

	t.Run("phase 3 alias error drops affected repo only", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				switch idx {
				case 0:
					data := map[string]any{}
					for _, a := range aliases {
						data[a.alias] = map[string]any{
							"issues": map[string]any{
								"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
								"nodes": []map[string]any{
									makeGQLIssue(1, "[s] Spec: spec", "OPEN", "", []string{labelSpec}, nil),
								},
							},
						}
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				case 1:
					data := map[string]any{}
					for _, a := range aliases {
						data[a.alias] = map[string]any{"issue": map[string]any{"body": "## Source\n- **Branch**: feat/x\n"}}
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				case 2:
					var badAlias string
					data := map[string]any{}
					for _, a := range aliases {
						if a.owner+"/"+a.name == "acme/bad" {
							badAlias = a.alias
							data[a.alias] = nil
						} else {
							data[a.alias] = map[string]any{"pullRequests": map[string]any{"nodes": loadRawPRsFixture(t, "prs_closed_only.json")}}
						}
					}
					return jsonResult(map[string]any{
						"data": data,
						"errors": []map[string]any{
							{"type": "FORBIDDEN", "path": []any{badAlias, "pullRequests"}, "message": "forbidden"},
						},
					}, 1, "forbidden"), nil
				default:
					t.Fatalf("unexpected call %d", idx)
					return ghrunner.Result{}, nil
				}
			},
		}
		got, err := ReadBatch(context.Background(), runner, baseReqs)
		if err != nil {
			t.Fatalf("ReadBatch: %v", err)
		}
		if got["acme/bad"].Err == nil || got["acme/bad"].Flows != nil {
			t.Errorf("acme/bad = %+v, want Err and nil Flows", got["acme/bad"])
		}
		if got["acme/good"].Err != nil || got["acme/good"].Flows["s"].PullRequest == nil || got["acme/good"].Flows["s"].PullRequest.Number != 9 {
			t.Errorf("acme/good = %+v, want success with PR 9", got["acme/good"])
		}
	})
}

func TestReadBatchWholeBatchErrors(t *testing.T) {
	reqs := []RepoRequest{{Repository: "acme/api", Slugs: []string{"s"}}}

	t.Run("runner error", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				return ghrunner.Result{}, errors.New("network down")
			},
		}
		if _, err := ReadBatch(context.Background(), runner, reqs); err == nil || !strings.Contains(err.Error(), "network down") {
			t.Errorf("err = %v, want network down", err)
		}
	})

	t.Run("non-zero exit without GraphQL errors", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				return ghrunner.Result{ExitCode: 1, Stderr: []byte("HTTP 502 Bad Gateway")}, nil
			},
		}
		if _, err := ReadBatch(context.Background(), runner, reqs); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
			t.Errorf("err = %v, want HTTP 502", err)
		}
	})

	t.Run("unscoped non-rate-limit GraphQL error", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				return jsonResult(map[string]any{
					"errors": []map[string]any{
						{"type": "INTERNAL", "message": "something broke"},
					},
				}, 0, ""), nil
			},
		}
		_, err := ReadBatch(context.Background(), runner, reqs)
		var gqlErrs *ghrunner.GraphQLErrors
		if !errors.As(err, &gqlErrs) {
			t.Fatalf("err = %v, want wrapped *ghrunner.GraphQLErrors", err)
		}
	})

	t.Run("mixed scoped and unknown alias errors", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				return jsonResult(map[string]any{
					"errors": []map[string]any{
						{"type": "NOT_FOUND", "path": []any{"r0"}, "message": "missing"},
						{"type": "INTERNAL", "path": []any{"unknown"}, "message": "boom"},
					},
				}, 0, ""), nil
			},
		}
		_, err := ReadBatch(context.Background(), runner, reqs)
		var gqlErrs *ghrunner.GraphQLErrors
		if !errors.As(err, &gqlErrs) {
			t.Fatalf("err = %v, want wrapped *ghrunner.GraphQLErrors", err)
		}
	})
}

func TestReadBatchRateLimitAbortsImmediately(t *testing.T) {
	manyReqs := make([]RepoRequest, 25)
	for i := range manyReqs {
		manyReqs[i] = RepoRequest{Repository: fmt.Sprintf("org/repo-%d", i), Slugs: []string{"s"}}
	}

	t.Run("phase 1 chunk 1 stdout RATE_LIMITED aborts before chunk 2", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				return jsonResult(map[string]any{
					"errors": []map[string]any{
						{"type": "RATE_LIMITED", "path": []any{"r0"}, "message": "API rate limit already exceeded"},
					},
				}, 0, ""), nil
			},
		}
		_, err := ReadBatch(context.Background(), runner, manyReqs)
		var gqlErrs *ghrunner.GraphQLErrors
		if !errors.As(err, &gqlErrs) || !ghrunner.IsRateLimitError(err) {
			t.Fatalf("err = %v, want wrapped rate-limit *ghrunner.GraphQLErrors", err)
		}
		if len(runner.calls) != 1 {
			t.Errorf("calls = %d, want 1 (must abort immediately)", len(runner.calls))
		}
	})

	t.Run("phase 1 stdout secondary rate limit with exit 1", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				return jsonResult(map[string]any{
					"errors": []map[string]any{
						{"type": "FORBIDDEN", "message": "You have exceeded a secondary rate limit"},
					},
				}, 1, "gh: HTTP 403"), nil
			},
		}
		_, err := ReadBatch(context.Background(), runner, manyReqs)
		var gqlErrs *ghrunner.GraphQLErrors
		if !errors.As(err, &gqlErrs) || !ghrunner.IsRateLimitError(err) {
			t.Fatalf("err = %v, want wrapped rate-limit *ghrunner.GraphQLErrors", err)
		}
		if len(runner.calls) != 1 {
			t.Errorf("calls = %d, want 1", len(runner.calls))
		}
	})

	t.Run("phase 1 stderr HTTP 429 aborts immediately", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(int, recordedCall) (ghrunner.Result, error) {
				return ghrunner.Result{ExitCode: 1, Stderr: []byte("HTTP 429: Too Many Requests")}, nil
			},
		}
		_, err := ReadBatch(context.Background(), runner, manyReqs)
		if !ghrunner.IsRateLimitError(err) {
			t.Fatalf("err = %v, want rate-limit error", err)
		}
		if len(runner.calls) != 1 {
			t.Errorf("calls = %d, want 1", len(runner.calls))
		}
	})

	t.Run("phase 2 stdout RATE_LIMITED aborts before phase 3", func(t *testing.T) {
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				if idx == 0 {
					aliases := parseAliases(call)
					return jsonResult(map[string]any{
						"data": map[string]any{
							aliases[0].alias: map[string]any{
								"issues": map[string]any{
									"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
									"nodes": []map[string]any{
										makeGQLIssue(1, "[s] Spec: spec", "OPEN", "", []string{labelSpec}, nil),
									},
								},
							},
						},
					}, 0, ""), nil
				}
				return jsonResult(map[string]any{
					"errors": []map[string]any{
						{"type": "RATE_LIMITED", "message": "API rate limit exceeded"},
					},
				}, 0, ""), nil
			},
		}
		_, err := ReadBatch(context.Background(), runner, []RepoRequest{{Repository: "acme/api", Slugs: []string{"s"}}})
		var gqlErrs *ghrunner.GraphQLErrors
		if !errors.As(err, &gqlErrs) || !ghrunner.IsRateLimitError(err) {
			t.Fatalf("err = %v, want wrapped rate-limit *ghrunner.GraphQLErrors", err)
		}
		if len(runner.calls) != 2 {
			t.Errorf("calls = %d, want 2 (must abort before phase 3)", len(runner.calls))
		}
	})

	t.Run("phase 3 chunk 1 RATE_LIMITED aborts before chunk 2", func(t *testing.T) {
		slugs := make([]string, 55)
		for i := range slugs {
			slugs[i] = fmt.Sprintf("s%d", i)
		}
		runner := &scriptRunner{
			handler: func(idx int, call recordedCall) (ghrunner.Result, error) {
				aliases := parseAliases(call)
				data := map[string]any{}
				if idx == 0 {
					nodes := make([]map[string]any, 55)
					for i := 0; i < 55; i++ {
						nodes[i] = makeGQLIssue(i+1, fmt.Sprintf("[s%d] Spec: spec %d", i, i), "OPEN", "", []string{labelSpec}, nil)
					}
					data[aliases[0].alias] = map[string]any{
						"issues": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes":    nodes,
						},
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				}
				if aliases[0].specNum > 0 {
					for _, a := range aliases {
						data[a.alias] = map[string]any{"issue": map[string]any{"body": fmt.Sprintf("## Source\n- **Branch**: feat/b-%d\n", a.specNum)}}
					}
					return jsonResult(map[string]any{"data": data}, 0, ""), nil
				}
				return jsonResult(map[string]any{
					"errors": []map[string]any{
						{"type": "RATE_LIMITED", "message": "secondary rate limit"},
					},
				}, 0, ""), nil
			},
		}
		_, err := ReadBatch(context.Background(), runner, []RepoRequest{{Repository: "acme/many", Slugs: slugs}})
		var gqlErrs *ghrunner.GraphQLErrors
		if !errors.As(err, &gqlErrs) || !ghrunner.IsRateLimitError(err) {
			t.Fatalf("err = %v, want wrapped rate-limit *ghrunner.GraphQLErrors", err)
		}
		// 1 (phase 1) + 2 (phase 2 chunks: 50, 5) + 1 (phase 3 chunk 1 only).
		if len(runner.calls) != 4 {
			t.Errorf("calls = %d, want 4 (must abort before phase 3 chunk 2)", len(runner.calls))
		}
	})
}
