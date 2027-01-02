package snapshot

import (
	"fmt"
	"net/url"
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
	MarkMerged    = "merged"
)

// Edge kinds distinguish explicit blocker links from implicit process tier links.
const (
	EdgeBlocks  = "blocks"
	EdgeProcess = "process"
)

const (
	kindPR         = "pr"
	kindExternal   = "external"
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
	Kind     string `json:"kind"`
	Mark     string `json:"mark,omitempty"`
	Frontier bool   `json:"frontier"`
	External bool   `json:"external"`
	Repo     string `json:"repo,omitempty"`
}

// GraphEdge runs between diagram nodes as either a blocks or process relationship.
type GraphEdge struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Kind string `json:"kind"`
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
		Graph:       BuildGraph(deduped, f.PullRequest),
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

// BuildGraph derives the diagram nodes, blocker edges, optional pull request node, and implicit
// process edges from artifacts. It deduplicates multi-label artifacts preferring KindBug.
func BuildGraph(artifacts []Artifact, pr *PullRequest) Graph {
	deduped := dedupeArtifacts(artifacts)
	g := Graph{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	inFlow := make(map[int]bool, len(deduped)+1)
	nodeKind := make(map[int]string, len(deduped))
	for _, a := range deduped {
		inFlow[a.Number] = true
		nodeKind[a.Number] = a.Kind
		g.Nodes = append(g.Nodes, GraphNode{
			Number:   a.Number,
			Title:    a.Title,
			URL:      a.URL,
			State:    a.State,
			Kind:     a.Kind,
			Mark:     markOf(a),
			Frontier: a.Frontier,
		})
	}
	if pr != nil {
		inFlow[pr.Number] = true
		g.Nodes = append(g.Nodes, GraphNode{
			Number:   pr.Number,
			Title:    fmt.Sprintf("Pull request #%d", pr.Number),
			URL:      pr.URL,
			State:    pr.State,
			Kind:     kindPR,
			Mark:     prMark(pr.State),
			Frontier: false,
			External: false,
		})
	}

	external := make(map[int]bool)
	blockEdges := make(map[[2]int]bool)
	hasIncomingInFlow := make(map[int]bool)
	hasOutgoingTicketBug := make(map[int]bool)
	for _, a := range deduped {
		for _, b := range a.Blockers {
			if !inFlow[b.Number] && !external[b.Number] {
				external[b.Number] = true
				g.Nodes = append(g.Nodes, GraphNode{
					Number:   b.Number,
					Title:    b.Title,
					URL:      b.URL,
					State:    b.State,
					Kind:     kindExternal,
					External: true,
					Repo:     parseExternalRepo(b.URL),
				})
			}
			pair := [2]int{b.Number, a.Number}
			if !blockEdges[pair] {
				blockEdges[pair] = true
				g.Edges = append(g.Edges, GraphEdge{From: b.Number, To: a.Number, Kind: EdgeBlocks})
				if inFlow[b.Number] {
					hasIncomingInFlow[a.Number] = true
				}
				if isTicketOrBug(nodeKind[b.Number]) && isTicketOrBug(a.Kind) {
					hasOutgoingTicketBug[b.Number] = true
				}
			}
		}
	}

	g.Edges = appendProcessEdges(g.Edges, g.Nodes, pr, blockEdges, hasIncomingInFlow, hasOutgoingTicketBug)
	return g
}

func prMark(state string) string {
	switch {
	case strings.EqualFold(state, "MERGED"):
		return MarkMerged
	case strings.EqualFold(state, "CLOSED"):
		return MarkClosed
	default:
		return MarkOpen
	}
}

func parseExternalRepo(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[0] == "" || parts[1] == "" || parts[3] == "" {
		return ""
	}
	if parts[2] != "issues" && parts[2] != "pull" {
		return ""
	}
	return parts[0] + "/" + parts[1]
}

func isTicketOrBug(kind string) bool {
	return kind == KindTicket || kind == KindBug
}

func appendProcessEdges(
	edges []GraphEdge,
	nodes []GraphNode,
	pr *PullRequest,
	blockEdges map[[2]int]bool,
	hasIncomingInFlow map[int]bool,
	hasOutgoingTicketBug map[int]bool,
) []GraphEdge {
	var maps, decisions, specs, rootTicketBug, leafTicketBug []int
	hasTicketBug := false
	for _, n := range nodes {
		switch n.Kind {
		case KindMap:
			maps = append(maps, n.Number)
		case KindDecision:
			decisions = append(decisions, n.Number)
		case KindSpec:
			specs = append(specs, n.Number)
		case KindTicket, KindBug:
			hasTicketBug = true
			if !hasIncomingInFlow[n.Number] {
				rootTicketBug = append(rootTicketBug, n.Number)
			}
			if !hasOutgoingTicketBug[n.Number] {
				leafTicketBug = append(leafTicketBug, n.Number)
			}
		}
	}

	processEdges := make(map[[2]int]bool)
	addEdge := func(from, to int) {
		if from == to {
			return
		}
		pair := [2]int{from, to}
		if blockEdges[pair] || processEdges[pair] {
			return
		}
		processEdges[pair] = true
		edges = append(edges, GraphEdge{From: from, To: to, Kind: EdgeProcess})
	}

	var tiers [][]int
	for _, tier := range [][]int{maps, decisions, specs, rootTicketBug} {
		if len(tier) > 0 {
			tiers = append(tiers, tier)
		}
	}
	for i := 0; i+1 < len(tiers); i++ {
		for _, from := range tiers[i] {
			for _, to := range tiers[i+1] {
				addEdge(from, to)
			}
		}
	}

	if pr != nil {
		if hasTicketBug {
			for _, from := range leafTicketBug {
				addEdge(from, pr.Number)
			}
		} else {
			var lastPreTicket []int
			for _, tier := range [][]int{maps, decisions, specs} {
				if len(tier) > 0 {
					lastPreTicket = tier
				}
			}
			for _, from := range lastPreTicket {
				addEdge(from, pr.Number)
			}
		}
	}
	return edges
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
