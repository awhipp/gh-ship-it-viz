package snapshot

import (
	"strings"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

// unknownStage keys active flows that have no derived stage.
const unknownStage = "Unknown"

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

// Overview is the document served at the overview endpoint. It carries aggregate counts only, never per-issue records.
type Overview struct {
	State           string        `json:"state"`
	PollCompletedAt *time.Time    `json:"pollCompletedAt"`
	NextPollAt      *time.Time    `json:"nextPollAt"`
	IntervalSeconds int           `json:"intervalSeconds"`
	Banner          string        `json:"banner"`
	BannerKind      string        `json:"bannerKind"`
	Warnings        []string      `json:"warnings"`
	Drift           Drift         `json:"drift"`
	Owners          []string      `json:"owners"`
	Repositories    []RepoSummary `json:"repositories"`
	Totals          Totals        `json:"totals"`
}

// BuildOverview derives the overview document from a snapshot.
func BuildOverview(s Snapshot) Overview {
	o := Overview{
		State:           s.State,
		PollCompletedAt: s.PollCompletedAt,
		NextPollAt:      s.NextPollAt,
		IntervalSeconds: s.IntervalSeconds,
		Banner:          s.Banner,
		BannerKind:      s.BannerKind,
		Warnings:        s.Warnings,
		Drift:           s.Drift,
		Owners:          s.Owners,
		Repositories:    make([]RepoSummary, 0, len(s.Repositories)),
		Totals:          Totals{Repos: len(s.Repositories), Counts: newCounts()},
	}
	for _, f := range s.Flows {
		o.Totals.add(f)
	}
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

func newCounts() Counts {
	return Counts{FlowsByStage: map[string]int{}}
}

// add folds one flow into the counts. A flow without ticket counts adds no tickets.
func (c *Counts) add(f Flow) {
	name := unknownStage
	if f.Stage != nil {
		name = *f.Stage
	}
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
	for _, a := range f.Artifacts {
		if a.Kind == KindTicket && strings.EqualFold(a.State, "OPEN") && hasOpenBlocker(a) {
			c.BlockedTickets++
		}
	}
}

func hasOpenBlocker(a Artifact) bool {
	for _, b := range a.Blockers {
		if strings.EqualFold(b.State, "OPEN") {
			return true
		}
	}
	return false
}
