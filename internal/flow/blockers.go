package flow

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Blocker is one blocking issue node returned in blockedBy.
type Blocker struct {
	Number int
	Title  string
	URL    string
	State  string
}

type rawBlocker struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	State  string `json:"state"`
}

type rawBlockedBy struct {
	Nodes      []*rawBlocker `json:"nodes"`
	TotalCount int           `json:"totalCount"`
}

// ParseBlockedBy decodes a GitHub blockedBy JSON object ({nodes, totalCount}).
// A missing, null, or empty node list produces no blockers.
func ParseBlockedBy(data []byte) ([]Blocker, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var raw rawBlockedBy
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, err
	}
	if len(raw.Nodes) == 0 {
		return nil, nil
	}
	blockers := make([]Blocker, 0, len(raw.Nodes))
	for _, n := range raw.Nodes {
		if n == nil {
			continue
		}
		blockers = append(blockers, Blocker{
			Number: n.Number,
			Title:  n.Title,
			URL:    n.URL,
			State:  n.State,
		})
	}
	if len(blockers) == 0 {
		return nil, nil
	}
	return blockers, nil
}

// MarkFrontier sets Frontier on the lowest-numbered open ticket whose blockers
// all have state CLOSED, clearing Frontier on every other ticket.
// Returns the index of the frontier ticket, or -1 when no ticket qualifies.
func MarkFrontier(tickets []Issue) int {
	best := -1
	for i := range tickets {
		tickets[i].Frontier = false
		if !strings.EqualFold(tickets[i].State, "OPEN") {
			continue
		}
		if !allBlockersClosed(tickets[i].Blockers) {
			continue
		}
		if best == -1 || tickets[i].Number < tickets[best].Number {
			best = i
		}
	}
	if best >= 0 {
		tickets[best].Frontier = true
	}
	return best
}

func allBlockersClosed(blockers []Blocker) bool {
	for _, b := range blockers {
		if !strings.EqualFold(b.State, "CLOSED") {
			return false
		}
	}
	return true
}
