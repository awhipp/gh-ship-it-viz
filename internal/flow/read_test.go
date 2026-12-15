package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

type fakeRunner struct {
	calls     [][]string
	issueFile string
	prFile    string
	issueErr  error
	prErr     error
	issueExit int
	issueOut  string
}

func (f *fakeRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	f.calls = append(f.calls, args)
	if len(args) > 0 && args[0] == "issue" {
		if f.issueErr != nil {
			return ghrunner.Result{}, f.issueErr
		}
		if f.issueExit != 0 {
			return ghrunner.Result{ExitCode: f.issueExit, Stderr: []byte(f.issueOut)}, nil
		}
		body, err := os.ReadFile(filepath.Join("testdata", f.issueFile))
		if err != nil {
			return ghrunner.Result{}, err
		}
		return ghrunner.Result{Stdout: body}, nil
	}
	if len(args) > 0 && args[0] == "pr" {
		if f.prErr != nil {
			return ghrunner.Result{}, f.prErr
		}
		if f.prFile == "" {
			return ghrunner.Result{Stdout: []byte("[]")}, nil
		}
		body, err := os.ReadFile(filepath.Join("testdata", f.prFile))
		if err != nil {
			return ghrunner.Result{}, err
		}
		return ghrunner.Result{Stdout: body}, nil
	}
	return ghrunner.Result{}, errors.New("unexpected gh call")
}

func issueNumbers(issues []Issue) []int {
	nums := make([]int, 0, len(issues))
	for _, iss := range issues {
		nums = append(nums, iss.Number)
	}
	return nums
}

func TestReadFullFlowPartitionCountsAndCommands(t *testing.T) {
	runner := &fakeRunner{
		issueFile: "issues_full.json",
		prFile:    "prs_open_synced.json",
	}

	got, err := Read(context.Background(), runner, "acme/api", "flow-a")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if len(runner.calls) != 2 {
		t.Fatalf("gh calls = %d, want 2", len(runner.calls))
	}
	wantIssueArgs := []string{
		"issue", "list",
		"--repo", "acme/api",
		"--search", "[flow-a] in:title",
		"--state", "all",
		"--limit", "1000",
		"--json", "number,title,url,body,labels,state,stateReason,blockedBy",
	}
	if !reflect.DeepEqual(runner.calls[0], wantIssueArgs) {
		t.Errorf("issue list args = %q, want %q", runner.calls[0], wantIssueArgs)
	}
	wantPRArgs := []string{
		"pr", "list",
		"--repo", "acme/api",
		"--head", "feat/flow-a",
		"--state", "all",
		"--json", "number,state,url,body,headRefOid",
	}
	if !reflect.DeepEqual(runner.calls[1], wantPRArgs) {
		t.Errorf("pr list args = %q, want %q", runner.calls[1], wantPRArgs)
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

func TestReadMapAndSpecSelection(t *testing.T) {
	runner := &fakeRunner{
		issueFile: "issues_selection.json",
		prFile:    "prs_states.json",
	}

	got, err := Read(context.Background(), runner, "acme/api", "flow-sel")
	if err != nil {
		t.Fatalf("Read: %v", err)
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

func TestReadWithoutBranchSkipsPRList(t *testing.T) {
	runner := &fakeRunner{
		issueFile: "issues_no_branch.json",
	}

	got, err := Read(context.Background(), runner, "octocat/tools", "flow-nobranch")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if len(runner.calls) != 1 {
		t.Fatalf("gh calls = %d, want 1 (pr list must be skipped)", len(runner.calls))
	}
	if got.Branch != "" {
		t.Errorf("branch = %q, want empty", got.Branch)
	}
	if got.PullRequest != nil {
		t.Errorf("pullRequest = %+v, want nil", got.PullRequest)
	}
}

func TestReadPullRequestSelectionAndStale(t *testing.T) {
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
			runner := &fakeRunner{
				issueFile: "issues_full.json",
				prFile:    tt.prFile,
			}

			got, err := Read(context.Background(), runner, "acme/api", "flow-a")
			if err != nil {
				t.Fatalf("Read: %v", err)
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

func TestReadWarnsOnTruncatedIssueList(t *testing.T) {
	runner := &fakeRunner{
		issueFile: "issues_truncated.json",
	}

	got, err := Read(context.Background(), runner, "acme/big", "flow-big")
	if err != nil {
		t.Fatalf("Read: %v", err)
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

func TestReadReturnsErrors(t *testing.T) {
	t.Run("issue list runner error", func(t *testing.T) {
		_, err := Read(context.Background(), &fakeRunner{issueErr: errors.New("network down")}, "acme/api", "flow-a")
		if err == nil || !strings.Contains(err.Error(), "network down") {
			t.Errorf("err = %v, want network down", err)
		}
	})

	t.Run("issue list non-zero exit", func(t *testing.T) {
		_, err := Read(context.Background(), &fakeRunner{issueExit: 1, issueOut: "HTTP 500"}, "acme/api", "flow-a")
		if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Errorf("err = %v, want HTTP 500", err)
		}
	})

	t.Run("pr list error", func(t *testing.T) {
		_, err := Read(context.Background(), &fakeRunner{
			issueFile: "issues_full.json",
			prErr:     errors.New("pr query failed"),
		}, "acme/api", "flow-a")
		if err == nil || !strings.Contains(err.Error(), "pr query failed") {
			t.Errorf("err = %v, want pr query failed", err)
		}
	})
}
