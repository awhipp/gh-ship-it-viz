package snapshot

import "time"

// StatePending is served until the first poll completes.
const StatePending = "pending"

// StateReady is served once a poll has completed without error.
const StateReady = "ready"

// Flow is one flow key. Stage and artifacts arrive in a later slice.
type Flow struct {
	Repository string `json:"repository"`
	Slug       string `json:"slug"`
}

// Snapshot is the document served at the snapshot endpoint.
type Snapshot struct {
	State           string     `json:"state"`
	PollCompletedAt *time.Time `json:"pollCompletedAt"`
	NextPollAt      *time.Time `json:"nextPollAt"`
	IntervalSeconds int        `json:"intervalSeconds"`
	Owners          []string   `json:"owners"`
	Repositories    []string   `json:"repositories"`
	Warnings        []string   `json:"warnings"`
	Banner          string     `json:"banner"`
	Flows           []Flow     `json:"flows"`
}

// Source supplies the current snapshot.
type Source interface {
	Snapshot() Snapshot
}

// Pending is the Source used before the first poll completes.
type Pending struct{}

// Snapshot reports the pending state with empty lists, so the JSON carries arrays rather than null.
func (Pending) Snapshot() Snapshot {
	return Snapshot{
		State:        StatePending,
		Owners:       []string{},
		Repositories: []string{},
		Warnings:     []string{},
		Flows:        []Flow{},
	}
}
