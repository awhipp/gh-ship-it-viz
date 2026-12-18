package flow

import (
	"reflect"
	"strings"
	"testing"
)

func issueNumbers(issues []Issue) []int {
	nums := make([]int, 0, len(issues))
	for _, iss := range issues {
		nums = append(nums, iss.Number)
	}
	return nums
}

func TestClassifyFlowFullPartitionCounts(t *testing.T) {
	got, err := classifyFlow("acme/api", "flow-a", loadRawIssuesFixture(t, "issues_full.json"), loadRawPRsFixture(t, "prs_open_synced.json"), false)
	if err != nil {
		t.Fatalf("classifyFlow: %v", err)
	}

	if got.Map == nil || got.Map.Number != 1 {
		t.Errorf("map = %v, want map issue", got.Map)
	}
	if got.Spec == nil || got.Spec.Number != 6 {
		t.Errorf("spec = %v, want spec issue", got.Spec)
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
		t.Errorf("branch = %q, want %q", got.Branch, "feat/flow-a")
	}
	if got.PullRequest == nil || got.PullRequest.Number != 16 || got.PullRequest.Stale {
		t.Errorf("pullRequest = %+v, want PR 16 synced", got.PullRequest)
	}
	if len(got.Tickets[1].Blockers) != 1 || got.Tickets[1].Blockers[0].Number != 7 {
		t.Errorf("second ticket blockers = %+v, want its single open blocker", got.Tickets[1].Blockers)
	}
	if len(got.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", got.Warnings)
	}
}

func TestClassifyFlowMapAndSpecSelection(t *testing.T) {
	got, err := classifyFlow("acme/api", "flow-sel", loadRawIssuesFixture(t, "issues_selection.json"), loadRawPRsFixture(t, "prs_states.json"), false)
	if err != nil {
		t.Fatalf("classifyFlow: %v", err)
	}

	if got.Map == nil || got.Map.Number != 6 {
		t.Errorf("map = %v, want open lowest number 6", got.Map)
	}
	if got.Spec == nil || got.Spec.Number != 9 {
		t.Errorf("spec = %v, want closed lowest number 9", got.Spec)
	}
	if got.SpecStateReason != "NOT_PLANNED" {
		t.Errorf("specStateReason = %q, want %q", got.SpecStateReason, "NOT_PLANNED")
	}
	if got.Branch != "feat/earlier" {
		t.Errorf("branch = %q, want %q", got.Branch, "feat/earlier")
	}
}

func TestClassifyFlowWithoutBranchSkipsPR(t *testing.T) {
	got, err := classifyFlow("octocat/tools", "flow-nobranch", loadRawIssuesFixture(t, "issues_no_branch.json"), nil, false)
	if err != nil {
		t.Fatalf("classifyFlow: %v", err)
	}

	if got.Branch != "" {
		t.Errorf("branch = %q, want empty", got.Branch)
	}
	if got.PullRequest != nil {
		t.Errorf("pullRequest = %+v, want nil", got.PullRequest)
	}
}

func TestClassifyFlowPullRequestSelectionAndStale(t *testing.T) {
	rawIssues := loadRawIssuesFixture(t, "issues_full.json")
	tests := []struct {
		name      string
		prFile    string
		wantNum   int
		wantState string
		wantStale bool
	}{
		{"merged beats open and closed with highest number", "prs_states.json", 11, "MERGED", false},
		{"open beats closed and missing marker is stale", "prs_open_stale.json", 18, "OPEN", true},
		{"mismatched sync sha is stale", "prs_open_mismatch.json", 15, "OPEN", true},
		{"matching sync sha is fresh", "prs_open_synced.json", 16, "OPEN", false},
		{"closed selects highest number", "prs_closed_only.json", 9, "CLOSED", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := classifyFlow("acme/api", "flow-a", rawIssues, loadRawPRsFixture(t, tt.prFile), false)
			if err != nil {
				t.Fatalf("classifyFlow: %v", err)
			}

			if got.PullRequest == nil {
				t.Fatalf("pullRequest = nil, want PR %d", tt.wantNum)
			}
			if got.PullRequest.Number != tt.wantNum || got.PullRequest.State != tt.wantState || got.PullRequest.Stale != tt.wantStale {
				t.Errorf("pullRequest = {Number:%d State:%s Stale:%v}, want {Number:%d State:%s Stale:%v}",
					got.PullRequest.Number, got.PullRequest.State, got.PullRequest.Stale,
					tt.wantNum, tt.wantState, tt.wantStale)
			}
		})
	}
}

func TestClassifyFlowWarnsOnTruncatedIssueList(t *testing.T) {
	rawIssues := loadRawIssuesFixture(t, "issues_truncated.json")
	got, err := classifyFlow("acme/big", "flow-big", rawIssues, nil, true)
	if err != nil {
		t.Fatalf("classifyFlow: %v", err)
	}

	if len(got.Warnings) != 1 {
		t.Fatalf("warnings = %q, want 1 truncation warning", got.Warnings)
	}
	for _, want := range []string{"acme/big", "flow-big"} {
		if !strings.Contains(got.Warnings[0], want) {
			t.Errorf("warning %q does not name %q", got.Warnings[0], want)
		}
	}
}
