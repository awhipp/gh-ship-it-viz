package flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

const (
	repoIssuePageSize = 100
	// MaxRepoAliases is the maximum number of repositories queried per aliased GraphQL batch.
	MaxRepoAliases   = 20
	maxDetailAliases = 50
)

var shipItLabels = []string{
	labelMap,
	labelSpec,
	labelTicket,
	labelBug,
	labelResearch,
	labelPrototype,
	labelGrilling,
	labelTask,
}

var graphQLLabelFilter = formatGraphQLLabels(shipItLabels)

// RepoRequest selects which flow slugs to read for one repository.
type RepoRequest struct {
	Repository string
	Slugs      []string
	SkipSlugs  map[string]bool
}

// RepoResult holds the classified flows for one repository, or Err when its read failed.
type RepoResult struct {
	Repository string
	Flows      map[string]Result
	Err        error
}

type repoState struct {
	req         RepoRequest
	owner       string
	name        string
	alias       string
	activeSlugs []string
	issues      []Issue
	after       string
	failed      bool
	flows       map[string]Result
}

type specTarget struct {
	alias   string
	repo    *repoState
	slug    string
	specNum int
}

type repoBranch struct {
	repo   string
	branch string
}

type prTarget struct {
	alias  string
	repo   *repoState
	branch string
	slugs  []string
}

type repoVarSet struct {
	defs   []string
	fields []string
	index  map[string][2]string
}

func newRepoVarSet() *repoVarSet {
	return &repoVarSet{index: map[string][2]string{}}
}

func (v *repoVarSet) add(repo, owner, name string) (string, string) {
	if pair, ok := v.index[repo]; ok {
		return pair[0], pair[1]
	}
	n := len(v.index)
	oVar := fmt.Sprintf("owner%d", n)
	nVar := fmt.Sprintf("name%d", n)
	v.defs = append(v.defs, "$"+oVar+": String!", "$"+nVar+": String!")
	v.fields = append(v.fields, "-f", oVar+"="+owner, "-f", nVar+"="+name)
	v.index[repo] = [2]string{oVar, nVar}
	return oVar, nVar
}

type gqlRepoIssues struct {
	Issues *struct {
		PageInfo struct {
			HasNextPage bool   `json:"hasNextPage"`
			EndCursor   string `json:"endCursor"`
		} `json:"pageInfo"`
		Nodes []*gqlIssueNode `json:"nodes"`
	} `json:"issues"`
}

type gqlIssueNode struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	State       string `json:"state"`
	StateReason string `json:"stateReason"`
	Labels      struct {
		Nodes []*rawLabel `json:"nodes"`
	} `json:"labels"`
	BlockedBy struct {
		Nodes      []*rawBlocker `json:"nodes"`
		TotalCount int           `json:"totalCount"`
	} `json:"blockedBy"`
}

func (n *gqlIssueNode) toIssue() Issue {
	labels := make([]string, 0, len(n.Labels.Nodes))
	for _, l := range n.Labels.Nodes {
		if l != nil {
			labels = append(labels, l.Name)
		}
	}
	var blockers []Blocker
	if len(n.BlockedBy.Nodes) > 0 {
		blockers = make([]Blocker, 0, len(n.BlockedBy.Nodes))
		for _, b := range n.BlockedBy.Nodes {
			if b == nil {
				continue
			}
			blockers = append(blockers, Blocker{
				Number: b.Number,
				Title:  b.Title,
				URL:    b.URL,
				State:  b.State,
			})
		}
		if len(blockers) == 0 {
			blockers = nil
		}
	}
	return Issue{
		Number:      n.Number,
		Title:       n.Title,
		URL:         n.URL,
		State:       n.State,
		StateReason: n.StateReason,
		Labels:      labels,
		Blockers:    blockers,
	}
}

type gqlSpecBody struct {
	Issue *struct {
		Body string `json:"body"`
	} `json:"issue"`
}

type gqlPullRequests struct {
	PullRequests *struct {
		Nodes []*rawPR `json:"nodes"`
	} `json:"pullRequests"`
}

// ReadBatch fetches and classifies flows across repositories in three aliased GraphQL phases:
// issue metadata, selected spec bodies, and deduplicated per-branch pull requests.
func ReadBatch(ctx context.Context, runner ghrunner.Runner, reqs []RepoRequest) (map[string]RepoResult, error) {
	results := make(map[string]RepoResult, len(reqs))
	if len(reqs) == 0 {
		return results, nil
	}

	var repos []*repoState
	for _, req := range reqs {
		owner, name, ok := strings.Cut(req.Repository, "/")
		if !ok || owner == "" || name == "" || strings.Contains(name, "/") || strings.ContainsAny(req.Repository, " \t\r\n") {
			results[req.Repository] = RepoResult{
				Repository: req.Repository,
				Err:        fmt.Errorf("invalid repository %q: expected owner/name", req.Repository),
			}
			continue
		}
		results[req.Repository] = RepoResult{
			Repository: req.Repository,
			Flows:      map[string]Result{},
		}
		activeSlugs := filterActiveSlugs(req.Slugs, req.SkipSlugs)
		if len(activeSlugs) == 0 {
			continue
		}
		repos = append(repos, &repoState{
			req:         req,
			owner:       owner,
			name:        name,
			alias:       fmt.Sprintf("r%d", len(repos)),
			activeSlugs: activeSlugs,
		})
	}

	if err := runIssuesPhase(ctx, runner, repos, results); err != nil {
		return nil, err
	}
	classifyRepoIssues(repos)
	if err := runSpecBodiesPhase(ctx, runner, repos, results); err != nil {
		return nil, err
	}
	if err := runPullRequestsPhase(ctx, runner, repos, results); err != nil {
		return nil, err
	}
	for _, rs := range repos {
		if !rs.failed {
			results[rs.req.Repository] = RepoResult{
				Repository: rs.req.Repository,
				Flows:      rs.flows,
			}
		}
	}
	return results, nil
}

func runIssuesPhase(ctx context.Context, runner ghrunner.Runner, repos []*repoState, results map[string]RepoResult) error {
	pending := repos
	for len(pending) > 0 {
		var next []*repoState
		for start := 0; start < len(pending); start += MaxRepoAliases {
			end := min(start+MaxRepoAliases, len(pending))
			chunk := pending[start:end]
			args, aliasToRepo := buildIssuesArgs(chunk)
			raw, aliasErrs, err := runGraphQLBatch(ctx, runner, args, aliasToRepo)
			if err != nil {
				return err
			}
			var env struct {
				Data map[string]*gqlRepoIssues `json:"data"`
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				return fmt.Errorf("gh api graphql: decode: %w", err)
			}
			for _, rs := range chunk {
				if aliasErr, failed := aliasErrs[rs.alias]; failed {
					failRepo(rs, results, aliasErr)
					continue
				}
				conn := env.Data[rs.alias]
				if conn == nil {
					return fmt.Errorf("gh api graphql: missing repository result for %s", rs.alias)
				}
				if conn.Issues == nil {
					return fmt.Errorf("gh api graphql: missing issues result for %s", rs.alias)
				}
				for _, node := range conn.Issues.Nodes {
					if node != nil {
						rs.issues = append(rs.issues, node.toIssue())
					}
				}
				if conn.Issues.PageInfo.HasNextPage && conn.Issues.PageInfo.EndCursor != "" {
					rs.after = conn.Issues.PageInfo.EndCursor
					next = append(next, rs)
				}
			}
		}
		pending = next
	}
	return nil
}

func classifyRepoIssues(repos []*repoState) {
	for _, rs := range repos {
		if rs.failed {
			continue
		}
		flows := make(map[string]Result, len(rs.activeSlugs))
		for _, slug := range rs.activeSlugs {
			var matched []Issue
			for _, iss := range rs.issues {
				if HasSlugPrefix(iss.Title, slug) {
					matched = append(matched, iss)
				}
			}
			// Paginated repository reads exhaust every cursor, so never emit a fixed-limit warning.
			flows[slug] = classifyIssues(rs.req.Repository, slug, matched, false)
		}
		rs.flows = flows
	}
}

func runSpecBodiesPhase(ctx context.Context, runner ghrunner.Runner, repos []*repoState, results map[string]RepoResult) error {
	var targets []specTarget
	for _, rs := range repos {
		if rs.failed {
			continue
		}
		for _, slug := range rs.activeSlugs {
			if res := rs.flows[slug]; res.Spec != nil {
				targets = append(targets, specTarget{
					alias:   fmt.Sprintf("s%d", len(targets)),
					repo:    rs,
					slug:    slug,
					specNum: res.Spec.Number,
				})
			}
		}
	}
	for start := 0; start < len(targets); start += maxDetailAliases {
		end := min(start+maxDetailAliases, len(targets))
		chunk := make([]specTarget, 0, end-start)
		for _, t := range targets[start:end] {
			if !t.repo.failed {
				chunk = append(chunk, t)
			}
		}
		if len(chunk) == 0 {
			continue
		}
		args, aliasToRepo := buildSpecBodiesArgs(chunk)
		raw, aliasErrs, err := runGraphQLBatch(ctx, runner, args, aliasToRepo)
		if err != nil {
			return err
		}
		var env struct {
			Data map[string]*gqlSpecBody `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return fmt.Errorf("gh api graphql: decode: %w", err)
		}
		for _, t := range chunk {
			if aliasErr, failed := aliasErrs[t.alias]; failed {
				failRepo(t.repo, results, aliasErr)
			}
		}
		for _, t := range chunk {
			if t.repo.failed {
				continue
			}
			repoData := env.Data[t.alias]
			if repoData == nil {
				return fmt.Errorf("gh api graphql: missing spec result for %s", t.alias)
			}
			if repoData.Issue == nil {
				failRepo(t.repo, results, fmt.Errorf("gh api graphql: missing spec issue %d", t.specNum))
				continue
			}
			flowRes := t.repo.flows[t.slug]
			specCopy := *flowRes.Spec
			specCopy.Body = repoData.Issue.Body
			flowRes.Spec = &specCopy
			flowRes.Branch = BranchFromSpec(specCopy.Body)
			t.repo.flows[t.slug] = flowRes
		}
	}
	return nil
}

func runPullRequestsPhase(ctx context.Context, runner ghrunner.Runner, repos []*repoState, results map[string]RepoResult) error {
	var targets []prTarget
	byKey := map[repoBranch]int{}
	for _, rs := range repos {
		if rs.failed {
			continue
		}
		for _, slug := range rs.activeSlugs {
			branch := rs.flows[slug].Branch
			if branch == "" {
				continue
			}
			key := repoBranch{repo: rs.req.Repository, branch: branch}
			if idx, ok := byKey[key]; ok {
				targets[idx].slugs = append(targets[idx].slugs, slug)
				continue
			}
			byKey[key] = len(targets)
			targets = append(targets, prTarget{
				alias:  fmt.Sprintf("p%d", len(targets)),
				repo:   rs,
				branch: branch,
				slugs:  []string{slug},
			})
		}
	}
	for start := 0; start < len(targets); start += maxDetailAliases {
		end := min(start+maxDetailAliases, len(targets))
		chunk := make([]prTarget, 0, end-start)
		for _, t := range targets[start:end] {
			if !t.repo.failed {
				chunk = append(chunk, t)
			}
		}
		if len(chunk) == 0 {
			continue
		}
		args, aliasToRepo := buildPullRequestsArgs(chunk)
		raw, aliasErrs, err := runGraphQLBatch(ctx, runner, args, aliasToRepo)
		if err != nil {
			return err
		}
		var env struct {
			Data map[string]*gqlPullRequests `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return fmt.Errorf("gh api graphql: decode: %w", err)
		}
		for _, t := range chunk {
			if aliasErr, failed := aliasErrs[t.alias]; failed {
				failRepo(t.repo, results, aliasErr)
			}
		}
		for _, t := range chunk {
			if t.repo.failed {
				continue
			}
			repoData := env.Data[t.alias]
			if repoData == nil {
				return fmt.Errorf("gh api graphql: missing pull request result for %s", t.alias)
			}
			if repoData.PullRequests == nil {
				failRepo(t.repo, results, fmt.Errorf("gh api graphql: missing pull requests for branch %s", t.branch))
				continue
			}
			rawPRs := make([]rawPR, 0, len(repoData.PullRequests.Nodes))
			for _, node := range repoData.PullRequests.Nodes {
				if node != nil {
					rawPRs = append(rawPRs, *node)
				}
			}
			pr := selectPR(rawPRs)
			for _, slug := range t.slugs {
				flowRes := t.repo.flows[slug]
				if pr != nil {
					cp := *pr
					flowRes.PullRequest = &cp
				}
				t.repo.flows[slug] = flowRes
			}
		}
	}
	return nil
}

func buildIssuesArgs(chunk []*repoState) ([]string, map[string]*repoState) {
	vars := newRepoVarSet()
	aliasToRepo := make(map[string]*repoState, len(chunk))
	var body strings.Builder
	for _, rs := range chunk {
		aliasToRepo[rs.alias] = rs
		oVar, nVar := vars.add(rs.req.Repository, rs.owner, rs.name)
		afterArg := ""
		if rs.after != "" {
			suffix := strings.TrimPrefix(rs.alias, "r")
			aVar := "after" + suffix
			vars.defs = append(vars.defs, "$"+aVar+": String!")
			vars.fields = append(vars.fields, "-f", aVar+"="+rs.after)
			afterArg = ", after: $" + aVar
		}
		fmt.Fprintf(&body, "%s: repository(owner: $%s, name: $%s) { issues(first: %d%s, labels: %s, states: [OPEN, CLOSED]) { pageInfo { hasNextPage endCursor } nodes { number title url state stateReason labels(first: 25) { nodes { name } } blockedBy(first: 50) { nodes { number title url state } totalCount } } } } ",
			rs.alias, oVar, nVar, repoIssuePageSize, afterArg, graphQLLabelFilter)
	}
	return buildGraphQLArgs(vars, body.String()), aliasToRepo
}

func buildSpecBodiesArgs(chunk []specTarget) ([]string, map[string]*repoState) {
	vars := newRepoVarSet()
	aliasToRepo := make(map[string]*repoState, len(chunk))
	var body strings.Builder
	for _, t := range chunk {
		aliasToRepo[t.alias] = t.repo
		oVar, nVar := vars.add(t.repo.req.Repository, t.repo.owner, t.repo.name)
		fmt.Fprintf(&body, "%s: repository(owner: $%s, name: $%s) { issue(number: %d) { body } } ",
			t.alias, oVar, nVar, t.specNum)
	}
	return buildGraphQLArgs(vars, body.String()), aliasToRepo
}

func buildPullRequestsArgs(chunk []prTarget) ([]string, map[string]*repoState) {
	vars := newRepoVarSet()
	aliasToRepo := make(map[string]*repoState, len(chunk))
	var body strings.Builder
	for i, t := range chunk {
		aliasToRepo[t.alias] = t.repo
		oVar, nVar := vars.add(t.repo.req.Repository, t.repo.owner, t.repo.name)
		bVar := fmt.Sprintf("b%d", i)
		vars.defs = append(vars.defs, "$"+bVar+": String!")
		vars.fields = append(vars.fields, "-f", bVar+"="+t.branch)
		fmt.Fprintf(&body, "%s: repository(owner: $%s, name: $%s) { pullRequests(headRefName: $%s, states: [OPEN, CLOSED, MERGED], first: 100, orderBy: {field: CREATED_AT, direction: DESC}) { nodes { number state url body headRefOid } } } ",
			t.alias, oVar, nVar, bVar)
	}
	return buildGraphQLArgs(vars, body.String()), aliasToRepo
}

func buildGraphQLArgs(vars *repoVarSet, body string) []string {
	doc := fmt.Sprintf("query(%s) { %s}", strings.Join(vars.defs, ", "), body)
	args := make([]string, 0, 4+len(vars.fields))
	args = append(args, "api", "graphql", "-f", "query="+doc)
	args = append(args, vars.fields...)
	return args
}

func runGraphQLBatch(ctx context.Context, runner ghrunner.Runner, args []string, aliasToRepo map[string]*repoState) ([]byte, map[string]error, error) {
	out, err := runner.Run(ctx, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("gh api graphql: %w", err)
	}
	gqlErrs, hasGQLErrs := ghrunner.DecodeGraphQLErrors(out.Stdout)
	if hasGQLErrs && ghrunner.HasRateLimitGraphQLError(gqlErrs) {
		return nil, nil, fmt.Errorf("gh api graphql: %w", &ghrunner.GraphQLErrors{Errors: gqlErrs})
	}
	stderr := strings.TrimSpace(string(out.Stderr))
	if stderr != "" && ghrunner.IsRateLimitError(errors.New(stderr)) {
		if hasGQLErrs {
			return nil, nil, fmt.Errorf("gh api graphql: %s: %w", stderr, &ghrunner.GraphQLErrors{Errors: gqlErrs})
		}
		return nil, nil, fmt.Errorf("gh api graphql: %s", stderr)
	}
	if out.ExitCode != 0 && !hasGQLErrs {
		if stderr == "" {
			stderr = fmt.Sprintf("exit code %d", out.ExitCode)
		}
		return nil, nil, fmt.Errorf("gh api graphql: %s", stderr)
	}
	aliasErrs := map[string]error{}
	if hasGQLErrs {
		grouped := map[string][]ghrunner.GraphQLError{}
		for _, ge := range gqlErrs {
			alias := ge.PathAlias()
			if _, ok := aliasToRepo[alias]; !ok {
				return nil, nil, fmt.Errorf("gh api graphql: %w", &ghrunner.GraphQLErrors{Errors: gqlErrs})
			}
			grouped[alias] = append(grouped[alias], ge)
		}
		for alias, errs := range grouped {
			aliasErrs[alias] = fmt.Errorf("gh api graphql: %w", &ghrunner.GraphQLErrors{Errors: errs})
		}
	}
	return out.Stdout, aliasErrs, nil
}

func failRepo(rs *repoState, results map[string]RepoResult, err error) {
	rs.failed = true
	rs.flows = nil
	prev := results[rs.req.Repository]
	if prev.Err != nil {
		err = errors.Join(prev.Err, err)
	}
	results[rs.req.Repository] = RepoResult{
		Repository: rs.req.Repository,
		Err:        err,
	}
}

func filterActiveSlugs(slugs []string, skip map[string]bool) []string {
	seen := make(map[string]bool, len(slugs))
	active := make([]string, 0, len(slugs))
	for _, slug := range slugs {
		if skip[slug] || seen[slug] {
			continue
		}
		seen[slug] = true
		active = append(active, slug)
	}
	return active
}

func formatGraphQLLabels(labels []string) string {
	quoted := make([]string, len(labels))
	for i, l := range labels {
		quoted[i] = strconv.Quote(l)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
