package stage

import (
	"reflect"
	"testing"
)

func TestDeriveRoutingRows(t *testing.T) {
	const prURL = "https://github.com/acme/api/pull/42"

	closedMap := &Issue{State: "CLOSED"}
	openMap := &Issue{State: "OPEN"}
	openSpecValidatedReviewed := &Issue{
		State:  "OPEN",
		Labels: []string{"ship-it:spec", "ship-it:validated", "ship-it:reviewed"},
	}

	tests := []struct {
		name       string
		in         Input
		wantStage  string
		wantBadges []Badge
	}{
		{
			name:      "row 1: no map and no spec",
			in:        Input{},
			wantStage: Plan,
		},
		{
			name: "row 2: open map",
			in: Input{
				Map: openMap,
			},
			wantStage: Plan,
		},
		{
			name: "row 3: closed spec without pull request",
			in: Input{
				Map:            closedMap,
				Spec:           &Issue{State: "CLOSED"},
				BranchReadable: true,
			},
			wantStage: MergedClosed,
		},
		{
			name: "row 3: open spec with MERGED pull request",
			in: Input{
				Map:            closedMap,
				Spec:           openSpecValidatedReviewed,
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "MERGED", URL: prURL},
			},
			wantStage: MergedClosed,
		},
		{
			name: "row 3: closed spec with OPEN pull request links open PR badge",
			in: Input{
				Map:            closedMap,
				Spec:           &Issue{State: "CLOSED"},
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "OPEN", URL: prURL},
			},
			wantStage:  MergedClosed,
			wantBadges: []Badge{{Text: "open PR", URL: prURL}},
		},
		{
			name: "row 4: closed map and no spec",
			in: Input{
				Map: closedMap,
			},
			wantStage: Plan,
		},
		{
			name: "row 5: spec has changes-requested and ticket set is empty",
			in: Input{
				Map:  closedMap,
				Spec: &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:changes-requested", "ship-it:validated"}},
			},
			wantStage: Spec,
		},
		{
			name: "row 6: spec has changes-requested and ticket set is non-empty",
			in: Input{
				Map:         closedMap,
				Spec:        &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:changes-requested"}},
				TicketCount: 2,
			},
			wantStage: Tickets,
		},
		{
			name: "row 7: spec lacks validated",
			in: Input{
				Map:         closedMap,
				Spec:        &Issue{State: "OPEN", Labels: []string{"ship-it:spec"}},
				TicketCount: 1,
			},
			wantStage: Spec,
		},
		{
			name: "row 8: ticket set is empty",
			in: Input{
				Map:  closedMap,
				Spec: &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:validated"}},
			},
			wantStage: Tickets,
		},
		{
			name: "row 9: open ticket lacks validated and unprepared bugs empty",
			in: Input{
				Map:                    closedMap,
				Spec:                   &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:validated"}},
				TicketCount:            2,
				OpenTickets:            1,
				OpenUnvalidatedTickets: 1,
				UnpreparedBugs:         0,
			},
			wantStage: Tickets,
		},
		{
			name: "row 10: unprepared bugs non-empty",
			in: Input{
				Map:                    closedMap,
				Spec:                   &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:validated"}},
				TicketCount:            2,
				OpenTickets:            0,
				OpenUnvalidatedTickets: 0,
				UnpreparedBugs:         1,
			},
			wantStage: Tickets,
		},
		{
			name: "row 11: open ticket exists",
			in: Input{
				Map:         closedMap,
				Spec:        &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:validated"}},
				TicketCount: 3,
				OpenTickets: 1,
			},
			wantStage: Implement,
		},
		{
			name: "row 12: spec lacks reviewed",
			in: Input{
				Map:         closedMap,
				Spec:        &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:validated"}},
				TicketCount: 2,
				OpenTickets: 0,
			},
			wantStage: Review,
		},
		{
			name: "row 13: no pull request for the branch",
			in: Input{
				Map:            closedMap,
				Spec:           openSpecValidatedReviewed,
				BranchReadable: true,
				TicketCount:    2,
			},
			wantStage:  Review,
			wantBadges: []Badge{{Text: "close-out pending"}},
		},
		{
			name: "row 14: pull request OPEN with stale body",
			in: Input{
				Map:            closedMap,
				Spec:           openSpecValidatedReviewed,
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "OPEN", URL: prURL, Stale: true},
				TicketCount:    2,
			},
			wantStage:  AwaitingMerge,
			wantBadges: []Badge{{Text: "PR body stale"}},
		},
		{
			name: "row 15: pull request OPEN with fresh body",
			in: Input{
				Map:            closedMap,
				Spec:           openSpecValidatedReviewed,
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "OPEN", URL: prURL, Stale: false},
				TicketCount:    2,
			},
			wantStage: AwaitingMerge,
		},
		{
			name: "row 16: pull request CLOSED",
			in: Input{
				Map:            closedMap,
				Spec:           openSpecValidatedReviewed,
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "CLOSED", URL: prURL},
				TicketCount:    2,
			},
			wantStage:  MergedClosed,
			wantBadges: []Badge{{Text: "closed unmerged"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Derive(tt.in)
			if got.Stage != tt.wantStage {
				t.Errorf("Stage = %q, want %q", got.Stage, tt.wantStage)
			}
			if !reflect.DeepEqual(got.Badges, tt.wantBadges) {
				t.Errorf("Badges = %+v, want %+v", got.Badges, tt.wantBadges)
			}
		})
	}
}

func TestDerivePrecedence(t *testing.T) {
	const prURL = "https://github.com/acme/api/pull/99"

	tests := []struct {
		name       string
		in         Input
		wantStage  string
		wantBadges []Badge
	}{
		{
			name: "row 2 precedes row 3: open map with closed spec derives Plan",
			in: Input{
				Map:            &Issue{State: "OPEN"},
				Spec:           &Issue{State: "CLOSED"},
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "MERGED", URL: prURL},
			},
			wantStage: Plan,
		},
		{
			name: "row 3 precedes row 15: closed spec with OPEN PR derives Merged/Closed with open PR badge",
			in: Input{
				Map:            &Issue{State: "CLOSED"},
				Spec:           &Issue{State: "CLOSED", Labels: []string{"ship-it:spec", "ship-it:validated", "ship-it:reviewed"}},
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "OPEN", URL: prURL, Stale: false},
				TicketCount:    1,
			},
			wantStage:  MergedClosed,
			wantBadges: []Badge{{Text: "open PR", URL: prURL}},
		},
		{
			name: "row 3 precedes row 14: closed spec with stale OPEN PR derives Merged/Closed with open PR badge",
			in: Input{
				Map:            &Issue{State: "CLOSED"},
				Spec:           &Issue{State: "CLOSED", Labels: []string{"ship-it:spec", "ship-it:validated", "ship-it:reviewed"}},
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "OPEN", URL: prURL, Stale: true},
				TicketCount:    1,
			},
			wantStage:  MergedClosed,
			wantBadges: []Badge{{Text: "open PR", URL: prURL}},
		},
		{
			name: "row 9 and row 10: open unvalidated ticket with unprepared bugs still derives Tickets",
			in: Input{
				Map:                    &Issue{State: "CLOSED"},
				Spec:                   &Issue{State: "OPEN", Labels: []string{"ship-it:spec", "ship-it:validated"}},
				TicketCount:            1,
				OpenTickets:            1,
				OpenUnvalidatedTickets: 1,
				UnpreparedBugs:         2,
			},
			wantStage: Tickets,
		},
		{
			name: "lowercase state names match case-insensitively",
			in: Input{
				Map:            &Issue{State: "closed"},
				Spec:           &Issue{State: "closed"},
				BranchReadable: true,
				PullRequest:    &PullRequest{State: "open", URL: prURL},
			},
			wantStage:  MergedClosed,
			wantBadges: []Badge{{Text: "open PR", URL: prURL}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Derive(tt.in)
			if got.Stage != tt.wantStage {
				t.Errorf("Stage = %q, want %q", got.Stage, tt.wantStage)
			}
			if !reflect.DeepEqual(got.Badges, tt.wantBadges) {
				t.Errorf("Badges = %+v, want %+v", got.Badges, tt.wantBadges)
			}
		})
	}
}

func TestDeriveUnreadableBranchIgnoresPullRequest(t *testing.T) {
	const prURL = "https://github.com/acme/api/pull/77"

	readySpec := &Issue{
		State:  "OPEN",
		Labels: []string{"ship-it:spec", "ship-it:validated", "ship-it:reviewed"},
	}

	tests := []struct {
		name       string
		spec       *Issue
		pr         *PullRequest
		wantStage  string
		wantBadges []Badge
	}{
		{
			name:       "MERGED pull request ignored for row 3 when branch unreadable",
			spec:       readySpec,
			pr:         &PullRequest{State: "MERGED", URL: prURL},
			wantStage:  Review,
			wantBadges: []Badge{{Text: "close-out pending"}},
		},
		{
			name:       "stale OPEN pull request ignored for row 14 when branch unreadable",
			spec:       readySpec,
			pr:         &PullRequest{State: "OPEN", URL: prURL, Stale: true},
			wantStage:  Review,
			wantBadges: []Badge{{Text: "close-out pending"}},
		},
		{
			name:       "fresh OPEN pull request ignored for row 15 when branch unreadable",
			spec:       readySpec,
			pr:         &PullRequest{State: "OPEN", URL: prURL, Stale: false},
			wantStage:  Review,
			wantBadges: []Badge{{Text: "close-out pending"}},
		},
		{
			name:       "CLOSED pull request ignored for row 16 when branch unreadable",
			spec:       readySpec,
			pr:         &PullRequest{State: "CLOSED", URL: prURL},
			wantStage:  Review,
			wantBadges: []Badge{{Text: "close-out pending"}},
		},
		{
			name:      "closed spec with unreadable branch derives Merged/Closed without open PR badge",
			spec:      &Issue{State: "CLOSED"},
			pr:        &PullRequest{State: "OPEN", URL: prURL},
			wantStage: MergedClosed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Derive(Input{
				Map:            &Issue{State: "CLOSED"},
				Spec:           tt.spec,
				BranchReadable: false,
				PullRequest:    tt.pr,
				TicketCount:    1,
			})
			if got.Stage != tt.wantStage {
				t.Errorf("Stage = %q, want %q", got.Stage, tt.wantStage)
			}
			if !reflect.DeepEqual(got.Badges, tt.wantBadges) {
				t.Errorf("Badges = %+v, want %+v", got.Badges, tt.wantBadges)
			}
		})
	}
}
