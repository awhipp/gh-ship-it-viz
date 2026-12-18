package flow

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

const issueLimit = 1000

const (
	labelMap       = "ship-it:map"
	labelSpec      = "ship-it:spec"
	labelTicket    = "ship-it:ticket"
	labelBug       = "ship-it:bug"
	labelResearch  = "ship-it:research"
	labelPrototype = "ship-it:prototype"
	labelGrilling  = "ship-it:grilling"
	labelTask      = "ship-it:task"
	labelValidated = "ship-it:validated"
)

// Issue is one parsed GitHub issue belonging to a flow.
type Issue struct {
	Number      int
	Title       string
	URL         string
	Body        string
	State       string
	StateReason string
	Labels      []string
	Blockers    []Blocker
	Frontier    bool
}

// PullRequest is the selected pull request for a flow's branch.
type PullRequest struct {
	Number     int
	State      string
	URL        string
	Body       string
	HeadRefOid string
	Stale      bool
}

// TicketCounts tallies closed, open, and open validated tickets in a flow.
type TicketCounts struct {
	Closed        int
	Open          int
	OpenValidated int
}

// Result holds the parsed issues, pull request, counts, and warnings from one flow read.
type Result struct {
	Repository      string
	Slug            string
	Map             *Issue
	DecisionTickets []Issue
	Spec            *Issue
	Tickets         []Issue
	Bugs            []Issue
	Branch          string
	PullRequest     *PullRequest
	TicketCounts    TicketCounts
	SpecStateReason string
	Warnings        []string
}

type rawLabel struct {
	Name string `json:"name"`
}

type rawIssue struct {
	Number      int             `json:"number"`
	Title       string          `json:"title"`
	URL         string          `json:"url"`
	Body        string          `json:"body"`
	Labels      []rawLabel      `json:"labels"`
	State       string          `json:"state"`
	StateReason string          `json:"stateReason"`
	BlockedBy   json.RawMessage `json:"blockedBy"`
}

type rawPR struct {
	Number     int    `json:"number"`
	State      string `json:"state"`
	URL        string `json:"url"`
	Body       string `json:"body"`
	HeadRefOid string `json:"headRefOid"`
}

// Read fetches a flow's issues and, when its spec names a branch, its branch pull request.
func Read(ctx context.Context, runner ghrunner.Runner, repo, slug string) (Result, error) {
	out, err := runner.Run(ctx,
		"issue", "list",
		"--repo", repo,
		"--search", fmt.Sprintf("[%s] in:title", slug),
		"--state", "all",
		"--limit", strconv.Itoa(issueLimit),
		"--json", "number,title,url,body,labels,state,stateReason,blockedBy",
	)
	if err := commandError("gh issue list", out, err); err != nil {
		return Result{}, err
	}
	var rawIssues []rawIssue
	if err := json.Unmarshal(out.Stdout, &rawIssues); err != nil {
		return Result{}, fmt.Errorf("gh issue list: decode: %w", err)
	}

	res, err := classifyFlow(repo, slug, rawIssues, nil, len(rawIssues) == issueLimit)
	if err != nil {
		return Result{}, err
	}
	if res.Branch == "" {
		return res, nil
	}

	prOut, err := runner.Run(ctx,
		"pr", "list",
		"--repo", repo,
		"--head", res.Branch,
		"--state", "all",
		"--json", "number,state,url,body,headRefOid",
	)
	if err := commandError("gh pr list", prOut, err); err != nil {
		return Result{}, err
	}
	var rawPRs []rawPR
	if err := json.Unmarshal(prOut.Stdout, &rawPRs); err != nil {
		return Result{}, fmt.Errorf("gh pr list: decode: %w", err)
	}
	return classifyFlow(repo, slug, rawIssues, rawPRs, len(rawIssues) == issueLimit)
}

func classifyFlow(repo, slug string, rawIssues []rawIssue, rawPRs []rawPR, truncated bool) (Result, error) {
	issues := make([]Issue, 0, len(rawIssues))
	for _, ri := range rawIssues {
		if !HasSlugPrefix(ri.Title, slug) {
			continue
		}
		iss, err := toIssue(ri)
		if err != nil {
			return Result{}, fmt.Errorf("gh issue list: issue %d blockedBy: %w", ri.Number, err)
		}
		issues = append(issues, iss)
	}
	res := classifyIssues(repo, slug, issues, truncated)
	if res.Spec != nil {
		res.Branch = BranchFromSpec(res.Spec.Body)
	}
	if res.Branch != "" {
		res.PullRequest = selectPR(rawPRs)
	}
	return res, nil
}

func classifyIssues(repo, slug string, issues []Issue, truncated bool) Result {
	res := Result{
		Repository:      repo,
		Slug:            slug,
		DecisionTickets: []Issue{},
		Tickets:         []Issue{},
		Bugs:            []Issue{},
		Warnings:        []string{},
	}
	if truncated {
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"issue list for flow %s/%s returned %d results; results may be truncated",
			repo, slug, issueLimit))
	}

	var maps, specs []Issue
	for _, iss := range issues {
		if !HasSlugPrefix(iss.Title, slug) {
			continue
		}
		if hasLabel(iss.Labels, labelMap) {
			maps = append(maps, iss)
		}
		if hasLabel(iss.Labels, labelSpec) {
			specs = append(specs, iss)
		}
		if hasLabel(iss.Labels, labelTicket) {
			res.Tickets = append(res.Tickets, iss)
		}
		if hasLabel(iss.Labels, labelBug) {
			res.Bugs = append(res.Bugs, iss)
		}
		if hasDecisionLabel(iss.Labels) {
			res.DecisionTickets = append(res.DecisionTickets, iss)
		}
	}

	sortByNumber(res.DecisionTickets)
	sortByNumber(res.Tickets)
	MarkFrontier(res.Tickets)
	sortByNumber(res.Bugs)
	res.Map = selectPrimary(maps)
	res.Spec = selectPrimary(specs)

	for _, t := range res.Tickets {
		if strings.EqualFold(t.State, "CLOSED") {
			res.TicketCounts.Closed++
			continue
		}
		res.TicketCounts.Open++
		if hasLabel(t.Labels, labelValidated) {
			res.TicketCounts.OpenValidated++
		}
	}

	if res.Spec != nil {
		res.SpecStateReason = res.Spec.StateReason
	}
	return res
}

func toIssue(ri rawIssue) (Issue, error) {
	labels := make([]string, 0, len(ri.Labels))
	for _, l := range ri.Labels {
		labels = append(labels, l.Name)
	}
	blockers, err := ParseBlockedBy(ri.BlockedBy)
	if err != nil {
		return Issue{}, err
	}
	return Issue{
		Number:      ri.Number,
		Title:       ri.Title,
		URL:         ri.URL,
		Body:        ri.Body,
		State:       ri.State,
		StateReason: ri.StateReason,
		Labels:      labels,
		Blockers:    blockers,
	}, nil
}

func hasLabel(labels []string, want string) bool {
	for _, l := range labels {
		if l == want {
			return true
		}
	}
	return false
}

func hasDecisionLabel(labels []string) bool {
	for _, l := range labels {
		switch l {
		case labelResearch, labelPrototype, labelGrilling, labelTask:
			return true
		}
	}
	return false
}

func sortByNumber(issues []Issue) {
	sort.Slice(issues, func(i, j int) bool {
		return issues[i].Number < issues[j].Number
	})
}

// selectPrimary picks an open issue over a closed one, breaking ties by lowest number.
func selectPrimary(issues []Issue) *Issue {
	if len(issues) == 0 {
		return nil
	}
	best := issues[0]
	for _, cand := range issues[1:] {
		bestOpen := strings.EqualFold(best.State, "OPEN")
		candOpen := strings.EqualFold(cand.State, "OPEN")
		if candOpen != bestOpen {
			if candOpen {
				best = cand
			}
			continue
		}
		if cand.Number < best.Number {
			best = cand
		}
	}
	return &best
}

// selectPR picks MERGED, then OPEN, then CLOSED, breaking ties by highest number.
func selectPR(prs []rawPR) *PullRequest {
	if len(prs) == 0 {
		return nil
	}
	best := prs[0]
	for _, cand := range prs[1:] {
		bestRank := prStateRank(best.State)
		candRank := prStateRank(cand.State)
		if candRank != bestRank {
			if candRank > bestRank {
				best = cand
			}
			continue
		}
		if cand.Number > best.Number {
			best = cand
		}
	}
	return &PullRequest{
		Number:     best.Number,
		State:      best.State,
		URL:        best.URL,
		Body:       best.Body,
		HeadRefOid: best.HeadRefOid,
		Stale:      IsPRBodyStale(best.Body, best.HeadRefOid),
	}
}

func prStateRank(state string) int {
	switch strings.ToUpper(state) {
	case "MERGED":
		return 3
	case "OPEN":
		return 2
	case "CLOSED":
		return 1
	default:
		return 0
	}
}

func commandError(name string, out ghrunner.Result, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if out.ExitCode != 0 {
		return fmt.Errorf("%s: %s", name, strings.TrimSpace(string(out.Stderr)))
	}
	return nil
}
