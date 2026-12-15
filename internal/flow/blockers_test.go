package flow

import (
	"context"
	"reflect"
	"testing"
)

func TestParseBlockedBy(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []Blocker
		wantErr bool
	}{
		{
			name:  "empty nodes list",
			input: `{"nodes": [], "totalCount": 0}`,
			want:  nil,
		},
		{
			name:  "missing nodes field",
			input: `{"totalCount": 0}`,
			want:  nil,
		},
		{
			name:  "null nodes field",
			input: `{"nodes": null, "totalCount": 0}`,
			want:  nil,
		},
		{
			name:  "empty object",
			input: `{}`,
			want:  nil,
		},
		{
			name:  "null value",
			input: `null`,
			want:  nil,
		},
		{
			name:  "empty input",
			input: ``,
			want:  nil,
		},
		{
			name: "closed, open, and cross-repo blockers",
			input: `{
				"nodes": [
					{"number": 10, "title": "[flow-blk] Ticket: base", "url": "https://github.com/acme/api/issues/10", "state": "CLOSED"},
					{"number": 42, "title": "Shared auth middleware", "url": "https://github.com/otherorg/shared/issues/42", "state": "OPEN"}
				],
				"totalCount": 2
			}`,
			want: []Blocker{
				{Number: 10, Title: "[flow-blk] Ticket: base", URL: "https://github.com/acme/api/issues/10", State: "CLOSED"},
				{Number: 42, Title: "Shared auth middleware", URL: "https://github.com/otherorg/shared/issues/42", State: "OPEN"},
			},
		},
		{
			name:  "skips null node entries",
			input: `{"nodes": [null, {"number": 5, "title": "Publish shared schema", "url": "https://github.com/otherorg/shared/issues/5", "state": "CLOSED"}], "totalCount": 2}`,
			want: []Blocker{
				{Number: 5, Title: "Publish shared schema", URL: "https://github.com/otherorg/shared/issues/5", State: "CLOSED"},
			},
		},
		{
			name:    "invalid json",
			input:   `{"nodes": "bad"}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseBlockedBy([]byte(tt.input))
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseBlockedBy err = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseBlockedBy = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestReadBlockersAndFrontierFixtures(t *testing.T) {
	t.Run("lowest open ticket with all blockers closed wins over blocked lower open ticket", func(t *testing.T) {
		got, err := Read(context.Background(), &fakeRunner{issueFile: "issues_blockers.json"}, "acme/api", "flow-blk")
		if err != nil {
			t.Fatalf("Read: %v", err)
		}

		if want := []int{10, 11, 12, 13, 14}; !reflect.DeepEqual(issueNumbers(got.Tickets), want) {
			t.Fatalf("tickets = %v, want %v", issueNumbers(got.Tickets), want)
		}

		// Closed base ticket: no blockers, never frontier.
		if len(got.Tickets[0].Blockers) != 0 {
			t.Errorf("closed base ticket blockers = %+v, want none", got.Tickets[0].Blockers)
		}
		if got.Tickets[0].Frontier {
			t.Errorf("closed base ticket has Frontier = true, want false")
		}

		// Lowest open ticket, but blocked by an open cross-repo issue.
		want11 := []Blocker{
			{Number: 10, Title: "[flow-blk] Ticket: base", URL: "https://github.com/acme/api/issues/10", State: "CLOSED"},
			{Number: 42, Title: "Shared auth middleware", URL: "https://github.com/otherorg/shared/issues/42", State: "OPEN"},
		}
		if !reflect.DeepEqual(got.Tickets[1].Blockers, want11) {
			t.Errorf("blocked ticket blockers = %+v, want %+v", got.Tickets[1].Blockers, want11)
		}
		if got.Tickets[1].Frontier {
			t.Errorf("blocked ticket has Frontier = true, want false")
		}

		// Open ticket with all blockers closed (including cross-repo blocker) -> frontier.
		want12 := []Blocker{
			{Number: 10, Title: "[flow-blk] Ticket: base", URL: "https://github.com/acme/api/issues/10", State: "CLOSED"},
			{Number: 5, Title: "Publish shared schema", URL: "https://github.com/otherorg/shared/issues/5", State: "CLOSED"},
		}
		if !reflect.DeepEqual(got.Tickets[2].Blockers, want12) {
			t.Errorf("all-closed ticket blockers = %+v, want %+v", got.Tickets[2].Blockers, want12)
		}
		if !got.Tickets[2].Frontier {
			t.Errorf("all-closed ticket Frontier = false, want true")
		}

		// Empty-nodes and missing-blockedBy tickets: no blockers, not frontier.
		for _, role := range []struct {
			idx  int
			name string
		}{{3, "empty-nodes ticket"}, {4, "missing-blockedBy ticket"}} {
			if len(got.Tickets[role.idx].Blockers) != 0 {
				t.Errorf("%s blockers = %+v, want none", role.name, got.Tickets[role.idx].Blockers)
			}
			if got.Tickets[role.idx].Frontier {
				t.Errorf("%s Frontier = true, want false", role.name)
			}
		}

		if n := frontierCount(got.Tickets); n != 1 {
			t.Errorf("frontier count = %d, want 1", n)
		}
	})

	t.Run("no frontier when every open ticket has an open blocker", func(t *testing.T) {
		got, err := Read(context.Background(), &fakeRunner{issueFile: "issues_all_blocked.json"}, "acme/api", "flow-stuck")
		if err != nil {
			t.Fatalf("Read: %v", err)
		}

		if n := frontierCount(got.Tickets); n != 0 {
			t.Errorf("frontier count = %d, want 0", n)
		}
		if len(got.Tickets) != 3 {
			t.Fatalf("tickets len = %d, want 3", len(got.Tickets))
		}
		wantExt := []Blocker{
			{Number: 7, Title: "Export client hook", URL: "https://github.com/upstream/lib/issues/7", State: "OPEN"},
		}
		if !reflect.DeepEqual(got.Tickets[2].Blockers, wantExt) {
			t.Errorf("externally blocked ticket blockers = %+v, want %+v", got.Tickets[2].Blockers, wantExt)
		}
	})

	t.Run("ticket with no blockers qualifies as frontier when lowest open", func(t *testing.T) {
		got, err := Read(context.Background(), &fakeRunner{issueFile: "issues_unblocked_first.json"}, "acme/api", "flow-open")
		if err != nil {
			t.Fatalf("Read: %v", err)
		}

		if n := frontierCount(got.Tickets); n != 1 {
			t.Errorf("frontier count = %d, want 1", n)
		}
		if got.Tickets[0].Frontier || !got.Tickets[1].Frontier || got.Tickets[2].Frontier {
			t.Errorf("frontier flags = [%v %v %v], want [false true false]",
				got.Tickets[0].Frontier, got.Tickets[1].Frontier, got.Tickets[2].Frontier)
		}
	})

	t.Run("closed tickets never carry frontier", func(t *testing.T) {
		got, err := Read(context.Background(), &fakeRunner{issueFile: "issues_closed_merged.json", prFile: "prs_states.json"}, "octocat/tools", "flow-b")
		if err != nil {
			t.Fatalf("Read: %v", err)
		}

		if n := frontierCount(got.Tickets); n != 0 {
			t.Errorf("frontier count = %d, want 0 for all-closed flow", n)
		}
	})
}

func TestMarkFrontier(t *testing.T) {
	tests := []struct {
		name       string
		tickets    []Issue
		wantNumber int
	}{
		{
			name:       "no tickets",
			tickets:    nil,
			wantNumber: 0,
		},
		{
			name: "closed tickets cleared and never frontier",
			tickets: []Issue{
				{Number: 1, State: "CLOSED", Frontier: true},
				{Number: 2, State: "CLOSED"},
			},
			wantNumber: 0,
		},
		{
			name: "unsorted tickets pick lowest numbered eligible open",
			tickets: []Issue{
				{Number: 20, State: "OPEN"},
				{Number: 5, State: "OPEN", Blockers: []Blocker{{Number: 1, State: "OPEN"}}},
				{Number: 12, State: "OPEN", Blockers: []Blocker{{Number: 2, State: "CLOSED"}}},
				{Number: 3, State: "CLOSED"},
			},
			wantNumber: 12,
		},
		{
			name: "mixed closed and open blockers disqualify ticket",
			tickets: []Issue{
				{Number: 4, State: "OPEN", Blockers: []Blocker{{Number: 1, State: "CLOSED"}, {Number: 2, State: "OPEN"}}},
				{Number: 9, State: "OPEN", Blockers: []Blocker{{Number: 1, State: "CLOSED"}, {Number: 3, State: "CLOSED"}}},
			},
			wantNumber: 9,
		},
		{
			name: "case insensitive open and closed states",
			tickets: []Issue{
				{Number: 6, State: "open", Blockers: []Blocker{{Number: 1, State: "closed"}}},
			},
			wantNumber: 6,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx := MarkFrontier(tt.tickets)
			gotNumber := 0
			count := 0
			for i, tk := range tt.tickets {
				if tk.Frontier {
					count++
					gotNumber = tk.Number
					if i != idx {
						t.Errorf("frontier at index %d, returned idx = %d", i, idx)
					}
				}
			}
			if tt.wantNumber == 0 {
				if idx != -1 || count != 0 {
					t.Errorf("got idx=%d count=%d, want -1 and 0", idx, count)
				}
				return
			}
			if count != 1 || gotNumber != tt.wantNumber {
				t.Errorf("frontier ticket number = %d (count %d), want %d (count 1)", gotNumber, count, tt.wantNumber)
			}
		})
	}
}

func frontierCount(tickets []Issue) int {
	n := 0
	for _, tk := range tickets {
		if tk.Frontier {
			n++
		}
	}
	return n
}
