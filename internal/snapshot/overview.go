package snapshot

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

// loadingStage keys unread placeholder flows before their first read finishes.
const loadingStage = "Loading"

// unknownStage keys active flows that have no derived stage.
const unknownStage = "Unknown"

const labelChangesRequested = "ship-it:changes-requested"

// Attention reason codes ordered from highest to lowest severity.
const (
	AttentionAwaitingMerge    = "awaiting-merge"
	AttentionReadError        = "read-error"
	AttentionPRBodyStale      = "pr-body-stale"
	AttentionChangesRequested = "changes-requested"
	AttentionBlocked          = "blocked"
	AttentionCloseOutPending  = "close-out-pending"
)

var attentionSeverity = []string{
	AttentionAwaitingMerge,
	AttentionReadError,
	AttentionPRBodyStale,
	AttentionChangesRequested,
	AttentionBlocked,
	AttentionCloseOutPending,
}

func isUnreadPlaceholder(f Flow) bool {
	return f.Stage == nil && f.ReadError == "" && f.Unread
}

func groupStageName(f Flow) string {
	if isUnreadPlaceholder(f) {
		return loadingStage
	}
	return stageName(f.Stage)
}

// Counts are the flow and ticket statistics shared by the totals and each repository summary.
type Counts struct {
	ActiveFlows       int            `json:"activeFlows"`
	FlowsByStage      map[string]int `json:"flowsByStage"`
	OpenTickets       int            `json:"openTickets"`
	BlockedTickets    int            `json:"blockedTickets"`
	AwaitingHumanGate int            `json:"awaitingHumanGate"`
}

// RepoSummary is one repository's row on the overview.
type RepoSummary struct {
	Repository string `json:"repository"`
	Counts
}

// Totals are the overview statistics across all repositories.
type Totals struct {
	Repos int `json:"repos"`
	Counts
}

// Envelope holds the poll status, banners, and drift that every document carries.
type Envelope struct {
	Version         int        `json:"version"`
	Progress        Progress   `json:"progress"`
	Paused          bool       `json:"paused"`
	State           string     `json:"state"`
	Source          string     `json:"source"`
	CachedAt        *time.Time `json:"cachedAt"`
	PollCompletedAt *time.Time `json:"pollCompletedAt"`
	NextPollAt      *time.Time `json:"nextPollAt"`
	IntervalSeconds int        `json:"intervalSeconds"`
	Banner          string     `json:"banner"`
	BannerKind      string     `json:"bannerKind"`
	Warnings        []string   `json:"warnings"`
	Drift           Drift      `json:"drift"`
	Owners          []string   `json:"owners"`
}

func envelopeOf(s Snapshot) Envelope {
	return Envelope{
		Version:         s.Version,
		Progress:        s.Progress,
		Paused:          s.Paused,
		State:           s.State,
		Source:          s.Source,
		CachedAt:        s.CachedAt,
		PollCompletedAt: s.PollCompletedAt,
		NextPollAt:      s.NextPollAt,
		IntervalSeconds: s.IntervalSeconds,
		Banner:          s.Banner,
		BannerKind:      s.BannerKind,
		Warnings:        s.Warnings,
		Drift:           s.Drift,
		Owners:          s.Owners,
	}
}

// AttentionItem describes one active flow condition that needs attention.
type AttentionItem struct {
	Repository string `json:"repository"`
	Slug       string `json:"slug"`
	Reason     string `json:"reason"`
	Detail     string `json:"detail"`
	URL        string `json:"url"`
}

// FlowSummary holds one flow's summary fields for the overview without per-issue records.
type FlowSummary struct {
	FlowCard
	Repository     string `json:"repository"`
	GroupStage     string `json:"groupStage"`
	PullRequestURL string `json:"pullRequestUrl,omitempty"`
}

// Overview is the document served at the overview endpoint. It carries aggregate counts and flow summaries only, never per-issue records.
type Overview struct {
	Envelope
	Repositories []RepoSummary   `json:"repositories"`
	Totals       Totals          `json:"totals"`
	Attention    []AttentionItem `json:"attention"`
	Flows        []FlowSummary   `json:"flows"`
}

// BuildOverview derives the overview document from a snapshot.
func BuildOverview(s Snapshot) Overview {
	o := Overview{
		Envelope:     envelopeOf(s),
		Repositories: make([]RepoSummary, 0, len(s.Repositories)),
		Totals:       Totals{Repos: len(s.Repositories), Counts: newCounts()},
		Attention:    make([]AttentionItem, 0),
		Flows:        make([]FlowSummary, 0, len(s.Flows)),
	}
	for _, f := range s.Flows {
		o.Totals.add(f)
		summary := FlowSummary{
			FlowCard:   cardOf(f),
			Repository: f.Repository,
			GroupStage: groupStageName(f),
		}
		if f.PullRequest != nil {
			summary.PullRequestURL = f.PullRequest.URL
		}
		o.Flows = append(o.Flows, summary)
		o.Attention = append(o.Attention, attentionItems(f)...)
	}
	sort.SliceStable(o.Attention, func(i, j int) bool {
		ri, rj := attentionRank(o.Attention[i].Reason), attentionRank(o.Attention[j].Reason)
		if ri != rj {
			return ri < rj
		}
		if o.Attention[i].Repository != o.Attention[j].Repository {
			return o.Attention[i].Repository < o.Attention[j].Repository
		}
		return o.Attention[i].Slug < o.Attention[j].Slug
	})
	sort.SliceStable(o.Flows, func(i, j int) bool {
		ri, rj := groupRank(o.Flows[i].GroupStage), groupRank(o.Flows[j].GroupStage)
		if ri != rj {
			return ri < rj
		}
		if o.Flows[i].Repository != o.Flows[j].Repository {
			return o.Flows[i].Repository < o.Flows[j].Repository
		}
		return o.Flows[i].Slug < o.Flows[j].Slug
	})
	for _, name := range s.Repositories {
		r := RepoSummary{Repository: name, Counts: newCounts()}
		for _, f := range s.Flows {
			if f.Repository == name {
				r.add(f)
			}
		}
		o.Repositories = append(o.Repositories, r)
	}
	return o
}

func attentionItems(f Flow) []AttentionItem {
	if f.Stage != nil && *f.Stage == stage.MergedClosed {
		return nil
	}
	repoURL := "https://github.com/" + f.Repository
	specURL := firstArtifactURL(f.Artifacts, func(a Artifact) bool {
		return a.Kind == KindSpec
	})
	mapURL := firstArtifactURL(f.Artifacts, func(a Artifact) bool {
		return a.Kind == KindMap
	})
	openPR := isOpenPullRequest(f)
	openPRURL := ""
	if openPR {
		openPRURL = f.PullRequest.URL
	}

	var items []AttentionItem
	add := func(reason, detail, url string) {
		items = append(items, AttentionItem{
			Repository: f.Repository,
			Slug:       f.Slug,
			Reason:     reason,
			Detail:     detail,
			URL:        url,
		})
	}

	if f.Stage != nil && *f.Stage == stage.AwaitingMerge {
		detail := "Flow is awaiting merge"
		if openPR && f.PullRequest.Number > 0 {
			detail = fmt.Sprintf("PR #%d is ready to merge", f.PullRequest.Number)
		}
		add(AttentionAwaitingMerge, detail, firstNonEmpty(openPRURL, specURL, repoURL))
	}
	if f.ReadError != "" {
		add(AttentionReadError, "Could not read flow: "+f.ReadError, firstNonEmpty(specURL, mapURL, repoURL))
	}
	if openPR && f.PullRequest.Stale {
		detail := "PR description is out of date"
		if f.PullRequest.Number > 0 {
			detail = fmt.Sprintf("PR #%d description is out of date", f.PullRequest.Number)
		}
		add(AttentionPRBodyStale, detail, firstNonEmpty(openPRURL, specURL, repoURL))
	}
	if spec, ok := firstArtifact(f.Artifacts, func(a Artifact) bool {
		return a.Kind == KindSpec && strings.EqualFold(a.State, "OPEN") && slices.Contains(a.Labels, labelChangesRequested)
	}); ok {
		add(AttentionChangesRequested, "Spec has changes requested", firstNonEmpty(spec.URL, repoURL))
	}
	if n := blockedTickets(f); n > 0 {
		detail := "1 blocked ticket"
		if n > 1 {
			detail = fmt.Sprintf("%d blocked tickets", n)
		}
		blockedURL := firstArtifactURL(f.Artifacts, func(a Artifact) bool {
			return a.Kind == KindTicket && strings.EqualFold(a.State, "OPEN") && hasOpenBlocker(a)
		})
		add(AttentionBlocked, detail, firstNonEmpty(specURL, blockedURL, repoURL))
	}
	if hasBadgeText(f.Badges, "close-out pending") {
		add(AttentionCloseOutPending, "Close-out is pending before a PR is opened", firstNonEmpty(specURL, repoURL))
	}
	return items
}

func attentionRank(reason string) int {
	for i, known := range attentionSeverity {
		if known == reason {
			return i
		}
	}
	return len(attentionSeverity)
}

func firstArtifact(artifacts []Artifact, match func(Artifact) bool) (Artifact, bool) {
	for _, a := range artifacts {
		if match(a) {
			return a, true
		}
	}
	return Artifact{}, false
}

func firstArtifactURL(artifacts []Artifact, match func(Artifact) bool) string {
	for _, a := range artifacts {
		if match(a) && a.URL != "" {
			return a.URL
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func hasBadgeText(badges []Badge, want string) bool {
	for _, b := range badges {
		if b.Text == want {
			return true
		}
	}
	return false
}

func newCounts() Counts {
	return Counts{FlowsByStage: map[string]int{}}
}

// add folds one flow into the counts. A flow without ticket counts adds no tickets.
func (c *Counts) add(f Flow) {
	name := groupStageName(f)
	if f.Stage == nil || *f.Stage != stage.MergedClosed {
		c.ActiveFlows++
		c.FlowsByStage[name]++
	}
	if f.Stage != nil && *f.Stage == stage.AwaitingMerge {
		c.AwaitingHumanGate++
	}
	if f.TicketCounts == nil {
		return
	}
	c.OpenTickets += f.TicketCounts.Open
	c.BlockedTickets += blockedTickets(f)
}

// blockedTickets counts open tickets with at least one open blocker. A flow without ticket counts has none.
func blockedTickets(f Flow) int {
	if f.TicketCounts == nil {
		return 0
	}
	n := 0
	for _, a := range f.Artifacts {
		if a.Kind == KindTicket && strings.EqualFold(a.State, "OPEN") && hasOpenBlocker(a) {
			n++
		}
	}
	return n
}

func hasOpenBlocker(a Artifact) bool {
	for _, b := range a.Blockers {
		if strings.EqualFold(b.State, "OPEN") {
			return true
		}
	}
	return false
}
