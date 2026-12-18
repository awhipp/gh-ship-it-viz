package poller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

const maxProbeAliases = 50

// probeTarget identifies a repository and the UTC timestamp of its last successful full read.
type probeTarget struct {
	Repository string
	Since      time.Time
}

type probeAliasItem struct {
	alias  string
	owner  string
	name   string
	target probeTarget
}

type gqlProbeRepo struct {
	Issues *struct {
		TotalCount int `json:"totalCount"`
	} `json:"issues"`
	PullRequests *struct {
		Nodes []*struct {
			UpdatedAt string `json:"updatedAt"`
		} `json:"nodes"`
	} `json:"pullRequests"`
}

// probeRepos checks whether any target repository has issue updates since its last read or a latest
// pull request updated at or after that timestamp. Non-rate-limit errors route either the failing
// repository (for alias-scoped GraphQL errors) or all targets (for whole-probe errors) into the
// returned changed map. Rate-limit errors abort remaining chunks and return the wrapped error.
func probeRepos(ctx context.Context, runner ghrunner.Runner, targets []probeTarget) (map[string]bool, error) {
	changed := make(map[string]bool, len(targets))
	if len(targets) == 0 {
		return changed, nil
	}

	var valid []probeAliasItem
	for _, t := range targets {
		owner, name, ok := strings.Cut(t.Repository, "/")
		if !ok || owner == "" || name == "" || strings.Contains(name, "/") || strings.ContainsAny(t.Repository, " \t\r\n") {
			changed[t.Repository] = true
			continue
		}
		valid = append(valid, probeAliasItem{
			alias:  fmt.Sprintf("q%d", len(valid)),
			owner:  owner,
			name:   name,
			target: t,
		})
	}

	for start := 0; start < len(valid); start += maxProbeAliases {
		end := min(start+maxProbeAliases, len(valid))
		chunk := valid[start:end]
		args, aliasToItem := buildProbeArgs(chunk)

		out, err := runner.Run(ctx, args...)
		if err != nil {
			if ghrunner.IsRateLimitError(err) {
				return nil, fmt.Errorf("gh api graphql: %w", err)
			}
			return markAllChanged(targets), nil
		}

		gqlErrs, hasGQLErrs := ghrunner.DecodeGraphQLErrors(out.Stdout)
		if hasGQLErrs && ghrunner.HasRateLimitGraphQLError(gqlErrs) {
			return nil, fmt.Errorf("gh api graphql: %w", &ghrunner.GraphQLErrors{Errors: gqlErrs})
		}
		stderr := strings.TrimSpace(string(out.Stderr))
		if stderr != "" && ghrunner.IsRateLimitError(errors.New(stderr)) {
			if hasGQLErrs {
				return nil, fmt.Errorf("gh api graphql: %s: %w", stderr, &ghrunner.GraphQLErrors{Errors: gqlErrs})
			}
			return nil, fmt.Errorf("gh api graphql: %s", stderr)
		}
		if out.ExitCode != 0 && !hasGQLErrs {
			return markAllChanged(targets), nil
		}

		aliasFailed := map[string]bool{}
		if hasGQLErrs {
			for _, ge := range gqlErrs {
				alias := ge.PathAlias()
				if _, ok := aliasToItem[alias]; !ok {
					return markAllChanged(targets), nil
				}
				aliasFailed[alias] = true
			}
		}

		var env struct {
			Data map[string]*gqlProbeRepo `json:"data"`
		}
		if err := json.Unmarshal(out.Stdout, &env); err != nil {
			return markAllChanged(targets), nil
		}

		for _, item := range chunk {
			if aliasFailed[item.alias] {
				changed[item.target.Repository] = true
				continue
			}
			repoData := env.Data[item.alias]
			if repoData == nil || repoData.Issues == nil || repoData.PullRequests == nil {
				changed[item.target.Repository] = true
				continue
			}
			changed[item.target.Repository] = probeRepoChanged(repoData, item.target.Since)
		}
	}

	return changed, nil
}

func buildProbeArgs(chunk []probeAliasItem) ([]string, map[string]probeAliasItem) {
	defs := make([]string, 0, len(chunk)*3)
	fields := make([]string, 0, len(chunk)*6)
	aliasToItem := make(map[string]probeAliasItem, len(chunk))
	var body strings.Builder
	for i, item := range chunk {
		aliasToItem[item.alias] = item
		oVar := fmt.Sprintf("owner%d", i)
		nVar := fmt.Sprintf("name%d", i)
		sVar := fmt.Sprintf("since%d", i)
		defs = append(defs, "$"+oVar+": String!", "$"+nVar+": String!", "$"+sVar+": DateTime!")
		fields = append(fields,
			"-f", oVar+"="+item.owner,
			"-f", nVar+"="+item.name,
			"-f", sVar+"="+item.target.Since.UTC().Format(time.RFC3339),
		)
		fmt.Fprintf(&body, "%s: repository(owner: $%s, name: $%s) { issues(filterBy: {since: $%s}) { totalCount } pullRequests(first: 1, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes { updatedAt } } } ",
			item.alias, oVar, nVar, sVar)
	}
	doc := fmt.Sprintf("query(%s) { %s}", strings.Join(defs, ", "), body.String())
	args := make([]string, 0, 4+len(fields))
	args = append(args, "api", "graphql", "-f", "query="+doc)
	args = append(args, fields...)
	return args, aliasToItem
}

func probeRepoChanged(repoData *gqlProbeRepo, since time.Time) bool {
	if repoData.Issues.TotalCount > 0 {
		return true
	}
	if len(repoData.PullRequests.Nodes) == 0 {
		return false
	}
	node := repoData.PullRequests.Nodes[0]
	if node == nil {
		return true
	}
	updatedAt, err := time.Parse(time.RFC3339, node.UpdatedAt)
	if err != nil {
		return true
	}
	return !updatedAt.Before(since)
}

func markAllChanged(targets []probeTarget) map[string]bool {
	changed := make(map[string]bool, len(targets))
	for _, t := range targets {
		changed[t.Repository] = true
	}
	return changed
}
