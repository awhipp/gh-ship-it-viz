package stage

import "strings"

// Stage names produced by the pinned routing table.
const (
	Plan          = "Plan"
	Spec          = "Spec"
	Tickets       = "Tickets"
	Implement     = "Implement"
	Review        = "Review"
	AwaitingMerge = "Awaiting merge"
	MergedClosed  = "Merged/Closed"
)

const (
	labelChangesRequested = "ship-it:changes-requested"
	labelValidated        = "ship-it:validated"
	labelReviewed         = "ship-it:reviewed"
)

// Issue captures the state and labels of a flow's map or spec issue.
type Issue struct {
	State  string
	Labels []string
}

// PullRequest captures the selected branch pull request fields needed for stage derivation.
type PullRequest struct {
	State string
	URL   string
	Stale bool
}

// Input holds the parsed facts for one flow needed to derive its stage and badges.
type Input struct {
	Map                    *Issue
	Spec                   *Issue
	BranchReadable         bool
	PullRequest            *PullRequest
	TicketCount            int
	OpenTickets            int
	OpenUnvalidatedTickets int
	UnpreparedBugs         int
}

// Badge is one sub-state badge returned alongside a derived stage.
type Badge struct {
	Text string
	URL  string
}

// Result holds the derived stage name and any sub-state badges.
type Result struct {
	Stage  string
	Badges []Badge
}

// Derive maps one flow's parsed facts to its stage and badges using the pinned routing table.
// Rows apply in order, and the first match wins.
func Derive(in Input) Result {
	var pr *PullRequest
	if in.BranchReadable {
		pr = in.PullRequest
	}

	// Row 1: no map and no spec.
	if in.Map == nil && in.Spec == nil {
		return Result{Stage: Plan}
	}

	// Row 2: map is open.
	if in.Map != nil && strings.EqualFold(in.Map.State, "OPEN") {
		return Result{Stage: Plan}
	}

	// Row 3: spec is closed, or pull request is MERGED.
	if (in.Spec != nil && strings.EqualFold(in.Spec.State, "CLOSED")) ||
		(pr != nil && strings.EqualFold(pr.State, "MERGED")) {
		var badges []Badge
		if pr != nil && strings.EqualFold(pr.State, "OPEN") {
			badges = []Badge{{Text: "open PR", URL: pr.URL}}
		}
		return Result{Stage: MergedClosed, Badges: badges}
	}

	// Row 4: no spec.
	if in.Spec == nil {
		return Result{Stage: Plan}
	}

	// Row 5: spec has ship-it:changes-requested and ticket_set is empty.
	if hasLabel(in.Spec.Labels, labelChangesRequested) && in.TicketCount == 0 {
		return Result{Stage: Spec}
	}

	// Row 6: spec has ship-it:changes-requested and ticket_set is non-empty.
	if hasLabel(in.Spec.Labels, labelChangesRequested) && in.TicketCount > 0 {
		return Result{Stage: Tickets}
	}

	// Row 7: spec lacks ship-it:validated.
	if !hasLabel(in.Spec.Labels, labelValidated) {
		return Result{Stage: Spec}
	}

	// Row 8: ticket_set is empty.
	if in.TicketCount == 0 {
		return Result{Stage: Tickets}
	}

	// Row 9: an open ticket lacks ship-it:validated and unprepared_bugs is empty.
	if in.OpenUnvalidatedTickets > 0 && in.UnpreparedBugs == 0 {
		return Result{Stage: Tickets}
	}

	// Row 10: unprepared_bugs is non-empty.
	if in.UnpreparedBugs > 0 {
		return Result{Stage: Tickets}
	}

	// Row 11: an open ticket exists.
	if in.OpenTickets > 0 {
		return Result{Stage: Implement}
	}

	// Row 12: spec lacks ship-it:reviewed.
	if !hasLabel(in.Spec.Labels, labelReviewed) {
		return Result{Stage: Review}
	}

	// Row 13: no pull request for the branch.
	if pr == nil {
		return Result{
			Stage:  Review,
			Badges: []Badge{{Text: "close-out pending"}},
		}
	}

	// Row 14: pull request is OPEN and its body is stale.
	if strings.EqualFold(pr.State, "OPEN") && pr.Stale {
		return Result{
			Stage:  AwaitingMerge,
			Badges: []Badge{{Text: "PR body stale"}},
		}
	}

	// Row 15: pull request is OPEN.
	if strings.EqualFold(pr.State, "OPEN") {
		return Result{Stage: AwaitingMerge}
	}

	// Row 16: pull request is CLOSED.
	if strings.EqualFold(pr.State, "CLOSED") {
		return Result{
			Stage:  MergedClosed,
			Badges: []Badge{{Text: "closed unmerged"}},
		}
	}

	return Result{
		Stage:  Review,
		Badges: []Badge{{Text: "close-out pending"}},
	}
}

func hasLabel(labels []string, want string) bool {
	for _, l := range labels {
		if l == want {
			return true
		}
	}
	return false
}
