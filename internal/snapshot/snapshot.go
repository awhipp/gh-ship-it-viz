package snapshot

// StatePending is served until the first poll completes.
const StatePending = "pending"

// Snapshot is the document served at the snapshot endpoint.
type Snapshot struct {
	State string `json:"state"`
}

// Source supplies the current snapshot.
type Source interface {
	Snapshot() Snapshot
}

// Pending is the Source used before the first poll completes.
type Pending struct{}

// Snapshot reports the pending state.
func (Pending) Snapshot() Snapshot {
	return Snapshot{State: StatePending}
}
