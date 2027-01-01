package snapshot

import (
	"slices"
	"strings"
)

// State marks a node carries in the flow graph. External nodes carry none.
const (
	MarkOpen      = "open"
	MarkClosed    = "closed"
	MarkValidated = "validated"
	MarkReviewed  = "reviewed"
	MarkBlocked   = "blocked"
)

const (
	labelTicket    = "ship-it:ticket"
	labelValidated = "ship-it:validated"
	labelReviewed  = "ship-it:reviewed"
)

// Issue is one flow issue on the slug view, with its labels and blockers.
type Issue struct {
	Number   int       `json:"number"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
	State    string    `json:"state"`
	Kind     string    `json:"kind"`
	Labels   []string  `json:"labels"`
	Blockers []Blocker `json:"blockers"`
	Frontier bool      `json:"frontier"`
}

// GraphNode is one diagram node. Blocking issues outside the flow are external and carry no mark.
type GraphNode struct {
	Number   int    `json:"number"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	State    string `json:"state"`
	Mark     string `json:"mark,omitempty"`
	Frontier bool   `json:"frontier"`
	External bool   `json:"external"`
}

// GraphEdge runs from a blocking issue to the ticket it blocks.
type GraphEdge struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Graph is the diagram data for a flow.
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// FlowTotals are the slug statistics. Ticket counts are zero and frontierTicket is null without ticket counts.
type FlowTotals struct {
	Closed         int       `json:"closed"`
	Open           int       `json:"open"`
	OpenValidated  int       `json:"openValidated"`
	CurrentStage   *string   `json:"currentStage"`
	FrontierTicket *int      `json:"frontierTicket"`
	OpenBlockers   []Blocker `json:"openBlockers"`
}

// FlowDocument is the document served for one flow. It carries the per-issue records the slug view draws.
type FlowDocument struct {
	Envelope
	Repository  string       `json:"repository"`
	Slug        string       `json:"slug"`
	Stage       *string      `json:"stage"`
	Badges      []Badge      `json:"badges"`
	Branch      string       `json:"branch"`
	PullRequest *PullRequest `json:"pullRequest"`
	ReadError   string       `json:"readError"`
	Refreshing  bool         `json:"refreshing"`
	Totals      FlowTotals   `json:"totals"`
	Issues      []Issue      `json:"issues"`
	Graph       Graph        `json:"graph"`
}

// BuildFlow derives the document for f. A flow missing from the snapshot, such as f in a pending snapshot, yields empty lists.
func BuildFlow(f Flow, base Snapshot) FlowDocument {
	deduped := dedupeArtifacts(f.Artifacts)
	var pr *PullRequest
	if f.PullRequest != nil {
		cp := *f.PullRequest
		pr = &cp
	}
	d := FlowDocument{
		Envelope:    envelopeOf(base),
		Repository:  f.Repository,
		Slug:        f.Slug,
		Stage:       f.Stage,
		Badges:      append([]Badge{}, f.Badges...),
		Branch:      f.Branch,
		PullRequest: pr,
		ReadError:   f.ReadError,
		Refreshing:  f.Refreshing,
		Totals:      FlowTotals{CurrentStage: f.Stage, OpenBlockers: []Blocker{}},
		Issues:      make([]Issue, 0, len(deduped)),
		Graph:       BuildGraph(deduped),
	}
	for _, a := range deduped {
		d.Issues = append(d.Issues, Issue{
			Number:   a.Number,
			Title:    a.Title,
			URL:      a.URL,
			State:    a.State,
			Kind:     a.Kind,
			Labels:   append([]string{}, a.Labels...),
			Blockers: append([]Blocker{}, a.Blockers...),
			Frontier: a.Frontier,
		})
	}
	if f.TicketCounts != nil {
		d.Totals.Closed = f.TicketCounts.Closed
		d.Totals.Open = f.TicketCounts.Open
		d.Totals.OpenValidated = f.TicketCounts.OpenValidated
		d.Totals.FrontierTicket = frontierTicket(deduped)
		d.Totals.OpenBlockers = openBlockers(deduped)
	}
	return d
}

// dedupeArtifacts returns at most one artifact per issue number in first-seen order.
// Duplicate entries preserve KindBug, OR Frontier, and union labels and blockers without mutating inputs.
func dedupeArtifacts(artifacts []Artifact) []Artifact {
	out := make([]Artifact, 0, len(artifacts))
	indexByNumber := make(map[int]int, len(artifacts))
	for _, a := range artifacts {
		if idx, exists := indexByNumber[a.Number]; exists {
			merged := out[idx]
			if a.Kind == KindBug {
				merged.Kind = KindBug
			}
			merged.Frontier = merged.Frontier || a.Frontier
			merged.Labels = unionStrings(merged.Labels, a.Labels)
			merged.Blockers = unionBlockers(merged.Blockers, a.Blockers)
			out[idx] = merged
			continue
		}
		cp := a
		if a.Labels != nil {
			cp.Labels = make([]string, len(a.Labels))
			copy(cp.Labels, a.Labels)
		}
		if a.Blockers != nil {
			cp.Blockers = make([]Blocker, len(a.Blockers))
			copy(cp.Blockers, a.Blockers)
		}
		indexByNumber[a.Number] = len(out)
		out = append(out, cp)
	}
	return out
}

func unionStrings(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]bool, len(base))
	for _, s := range base {
		seen[s] = true
	}
	out := base
	for _, s := range extra {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func unionBlockers(base, extra []Blocker) []Blocker {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[int]bool, len(base))
	for _, b := range base {
		seen[b.Number] = true
	}
	out := base
	for _, b := range extra {
		if !seen[b.Number] {
			seen[b.Number] = true
			out = append(out, b)
		}
	}
	return out
}

// BuildGraph derives the diagram nodes and blocker edges from artifacts. Each blocker outside the
// artifacts becomes one external node, and each blocker-to-ticket pair becomes one edge.
func BuildGraph(artifacts []Artifact) Graph {
	g := Graph{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	inFlow := make(map[int]bool, len(artifacts))
	for _, a := range artifacts {
		inFlow[a.Number] = true
		g.Nodes = append(g.Nodes, GraphNode{
			Number:   a.Number,
			Title:    a.Title,
			URL:      a.URL,
			State:    a.State,
			Mark:     markOf(a),
			Frontier: a.Frontier,
		})
	}
	external := make(map[int]bool)
	edges := make(map[GraphEdge]bool)
	for _, a := range artifacts {
		for _, b := range a.Blockers {
			if !inFlow[b.Number] && !external[b.Number] {
				external[b.Number] = true
				g.Nodes = append(g.Nodes, GraphNode{Number: b.Number, Title: b.Title, URL: b.URL, State: b.State, External: true})
			}
			e := GraphEdge{From: b.Number, To: a.Number}
			if !edges[e] {
				edges[e] = true
				g.Edges = append(g.Edges, e)
			}
		}
	}
	return g
}

// markOf picks the one state mark for an issue. Closed takes precedence over blocked, then reviewed,
// then validated.
func markOf(a Artifact) string {
	switch {
	case strings.EqualFold(a.State, "CLOSED"):
		return MarkClosed
	case hasOpenBlocker(a):
		return MarkBlocked
	case slices.Contains(a.Labels, labelReviewed):
		return MarkReviewed
	case slices.Contains(a.Labels, labelValidated):
		return MarkValidated
	default:
		return MarkOpen
	}
}

func frontierTicket(artifacts []Artifact) *int {
	for _, a := range artifacts {
		if a.Frontier {
			n := a.Number
			return &n
		}
	}
	return nil
}

// openBlockers lists each blocker once that is OPEN and blocks an OPEN ticket or prepared bug.
func openBlockers(artifacts []Artifact) []Blocker {
	out := []Blocker{}
	seen := make(map[int]bool)
	for _, a := range artifacts {
		isTicket := a.Kind == KindTicket || slices.Contains(a.Labels, labelTicket)
		if !isTicket || !strings.EqualFold(a.State, "OPEN") {
			continue
		}
		for _, b := range a.Blockers {
			if strings.EqualFold(b.State, "OPEN") && !seen[b.Number] {
				seen[b.Number] = true
				out = append(out, b)
			}
		}
	}
	return out
}
