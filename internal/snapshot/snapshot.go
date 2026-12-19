package snapshot

import "time"

// StatePending is served until the first poll completes.
const StatePending = "pending"

// StateReady is served once a poll has completed without error.
const StateReady = "ready"

// SourceCache marks a snapshot served from the persisted disk cache.
const SourceCache = "cache"

// SourceLive marks a snapshot produced from live GitHub polls.
const SourceLive = "live"

// BannerRateLimit marks a banner raised by a GitHub rate-limit error; nextPollAt gives the retry time.
const BannerRateLimit = "rate-limit"

// Progress phases reported by the poller while refreshing snapshots.
const (
	PhaseOwners    = "owners"
	PhaseDiscovery = "discovery"
	PhaseReading   = "reading"
	PhaseIdle      = "idle"
)

// Progress describes the current poll phase and flow reading progress.
type Progress struct {
	Phase string `json:"phase"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// Event is the compact snapshot update payload streamed over server-sent events.
type Event struct {
	Version         int        `json:"version"`
	Progress        Progress   `json:"progress"`
	PollCompletedAt *time.Time `json:"pollCompletedAt"`
	NextPollAt      *time.Time `json:"nextPollAt"`
	Banner          string     `json:"banner"`
	BannerKind      string     `json:"bannerKind"`
	Paused          bool       `json:"paused"`
}

// EventOf extracts the event payload corresponding to s.
func EventOf(s Snapshot) Event {
	return Event{
		Version:         s.Version,
		Progress:        s.Progress,
		PollCompletedAt: s.PollCompletedAt,
		NextPollAt:      s.NextPollAt,
		Banner:          s.Banner,
		BannerKind:      s.BannerKind,
		Paused:          s.Paused,
	}
}

// Drift statuses reported by the routing drift check. An empty status means the check has not finished.
const (
	DriftCurrent     = "current"
	DriftChanged     = "changed"
	DriftUnavailable = "unavailable"
)

// Drift is the routing drift check result, comparing the pinned ship-it release with the latest one.
type Drift struct {
	Status        string `json:"status"`
	PinnedVersion string `json:"pinnedVersion"`
	LatestVersion string `json:"latestVersion,omitempty"`
}

// Artifact kinds used to group flow links in the snapshot and UI.
const (
	KindMap      = "map"
	KindDecision = "decision"
	KindSpec     = "spec"
	KindTicket   = "ticket"
	KindBug      = "bug"
)

// Blocker is one blocking issue attached to a ticket artifact.
type Blocker struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	State  string `json:"state"`
}

// Artifact is one issue belonging to a flow, tagged with its artifact kind.
type Artifact struct {
	Number   int       `json:"number"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
	State    string    `json:"state"`
	Kind     string    `json:"kind"`
	Labels   []string  `json:"labels"`
	Blockers []Blocker `json:"blockers,omitempty"`
	Frontier bool      `json:"frontier,omitempty"`
}

// TicketCounts tallies closed, open, and open validated tickets in a flow.
type TicketCounts struct {
	Closed        int `json:"closed"`
	Open          int `json:"open"`
	OpenValidated int `json:"openValidated"`
}

// PullRequest describes the selected branch pull request for a flow.
type PullRequest struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	URL    string `json:"url"`
	Stale  bool   `json:"stale"`
}

// Badge is one sub-state badge attached to a flow's stage, with an optional link URL.
type Badge struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

// Flow holds one discovered flow's metadata, stage, badges, artifacts, ticket counts, pull request, and read error.
type Flow struct {
	Key             string        `json:"key"`
	Repository      string        `json:"repository"`
	Slug            string        `json:"slug"`
	Stage           *string       `json:"stage"`
	Badges          []Badge       `json:"badges"`
	Branch          string        `json:"branch"`
	Artifacts       []Artifact    `json:"artifacts"`
	TicketCounts    *TicketCounts `json:"ticketCounts"`
	PullRequest     *PullRequest  `json:"pullRequest"`
	SpecStateReason string        `json:"specStateReason"`
	ReadError       string        `json:"readError"`
	Refreshing      bool          `json:"refreshing"`
	Unread          bool          `json:"-"`
}

// Snapshot is the poller's published state, from which overview documents are built.
type Snapshot struct {
	Version         int        `json:"version"`
	Progress        Progress   `json:"progress"`
	Paused          bool       `json:"paused"`
	State           string     `json:"state"`
	Source          string     `json:"source"`
	CachedAt        *time.Time `json:"cachedAt"`
	PollCompletedAt *time.Time `json:"pollCompletedAt"`
	NextPollAt      *time.Time `json:"nextPollAt"`
	IntervalSeconds int        `json:"intervalSeconds"`
	Owners          []string   `json:"owners"`
	Repositories    []string   `json:"repositories"`
	Warnings        []string   `json:"warnings"`
	Banner          string     `json:"banner"`
	BannerKind      string     `json:"bannerKind"`
	Drift           Drift      `json:"drift"`
	Flows           []Flow     `json:"flows"`
}

// Source supplies the current snapshot.
type Source interface {
	Snapshot() Snapshot
}

// RefreshResult describes the outcome of a manual refresh request.
type RefreshResult struct {
	Found       bool
	RateLimited bool
	RetryAt     time.Time
}

// Pending is the Source used before the first poll completes.
type Pending struct{}

// Snapshot reports the pending state with empty lists, so the JSON carries arrays rather than null.
func (Pending) Snapshot() Snapshot {
	return Snapshot{
		Progress:     Progress{Phase: PhaseIdle},
		State:        StatePending,
		Source:       SourceLive,
		Owners:       []string{},
		Repositories: []string{},
		Warnings:     []string{},
		Flows:        []Flow{},
	}
}
