package snapshot

import (
	"sort"
	"strings"

	"github.com/awhipp/gh-ship-it-viz/internal/stage"
)

// stagePipeline orders repo cards and groups. Stages outside it sort after Unknown.
var stagePipeline = []string{
	stage.Plan, stage.Spec, stage.Tickets, stage.Implement, stage.Review,
	stage.AwaitingMerge, stage.MergedClosed, loadingStage, unknownStage,
}

// FlowCard summarises one flow on the repo view. It carries no per-issue records.
type FlowCard struct {
	Slug            string        `json:"slug"`
	Stage           *string       `json:"stage"`
	Badges          []Badge       `json:"badges"`
	TicketCounts    *TicketCounts `json:"ticketCounts"`
	BlockedTickets  int           `json:"blockedTickets"`
	OpenPullRequest bool          `json:"openPullRequest"`
	ReadError       string        `json:"readError"`
	Refreshing      bool          `json:"refreshing"`
}

// StageGroup holds the cards for one stage in card order.
type StageGroup struct {
	Stage string     `json:"stage"`
	Flows []FlowCard `json:"flows"`
}

// RepoTotals are the repo statistics. Every flow counts, including Merged/Closed flows.
type RepoTotals struct {
	FlowsByStage     map[string]int `json:"flowsByStage"`
	OpenTickets      int            `json:"openTickets"`
	ClosedTickets    int            `json:"closedTickets"`
	BlockedTickets   int            `json:"blockedTickets"`
	OpenPullRequests int            `json:"openPullRequests"`
}

// RepoDocument is the document served for one repository. It carries summaries only.
type RepoDocument struct {
	Envelope
	Repository string       `json:"repository"`
	Totals     RepoTotals   `json:"totals"`
	Groups     []StageGroup `json:"groups"`
}

// BuildRepo derives the document for repo from the flows in base, ignoring flows of other repositories.
func BuildRepo(repo string, flows []Flow, base Snapshot) RepoDocument {
	d := RepoDocument{
		Envelope:   envelopeOf(base),
		Repository: repo,
		Totals:     RepoTotals{FlowsByStage: map[string]int{}},
		Groups:     []StageGroup{},
	}
	type groupedCard struct {
		card  FlowCard
		group string
	}
	var cards []groupedCard
	for _, f := range flows {
		if f.Repository != repo {
			continue
		}
		cards = append(cards, groupedCard{
			card:  cardOf(f),
			group: groupStageName(f),
		})
		d.Totals.add(f)
	}
	sort.SliceStable(cards, func(i, j int) bool {
		ri, rj := groupRank(cards[i].group), groupRank(cards[j].group)
		if ri != rj {
			return ri < rj
		}
		return cards[i].card.Slug < cards[j].card.Slug
	})
	for _, gc := range cards {
		if n := len(d.Groups); n == 0 || d.Groups[n-1].Stage != gc.group {
			d.Groups = append(d.Groups, StageGroup{Stage: gc.group, Flows: []FlowCard{}})
		}
		last := &d.Groups[len(d.Groups)-1]
		last.Flows = append(last.Flows, gc.card)
	}
	return d
}

func cardOf(f Flow) FlowCard {
	return FlowCard{
		Slug:            f.Slug,
		Stage:           f.Stage,
		Badges:          f.Badges,
		TicketCounts:    f.TicketCounts,
		BlockedTickets:  blockedTickets(f),
		OpenPullRequest: isOpenPullRequest(f),
		ReadError:       f.ReadError,
		Refreshing:      f.Refreshing,
	}
}

// add folds one flow into the repo totals. A flow without ticket counts adds no tickets.
func (t *RepoTotals) add(f Flow) {
	t.FlowsByStage[groupStageName(f)]++
	if isOpenPullRequest(f) {
		t.OpenPullRequests++
	}
	if f.TicketCounts == nil {
		return
	}
	t.OpenTickets += f.TicketCounts.Open
	t.ClosedTickets += f.TicketCounts.Closed
	t.BlockedTickets += blockedTickets(f)
}

func isOpenPullRequest(f Flow) bool {
	return f.PullRequest != nil && strings.EqualFold(f.PullRequest.State, "OPEN")
}

func stageName(s *string) string {
	if s == nil {
		return unknownStage
	}
	return *s
}

func groupRank(name string) int {
	for i, known := range stagePipeline {
		if known == name {
			return i
		}
	}
	return len(stagePipeline)
}
