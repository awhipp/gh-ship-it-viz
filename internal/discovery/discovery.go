package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

const (
	orgCacheTTL        = 10 * time.Minute
	searchPageSize     = 100
	searchQueryMaxLen  = 256
	searchResultCap    = 1000
	searchLabelsPrefix = "is:issue label:ship-it:map,ship-it:spec"
)

var slugPattern = regexp.MustCompile(`^\[([a-z0-9-]+)\] `)

// Key identifies one flow by its repository and slug.
type Key struct {
	Repository string
	Slug       string
}

// String returns the canonical "<repository>/<slug>" key string.
func (k Key) String() string {
	return k.Repository + "/" + k.Slug
}

// Issue is one map or spec issue returned by discovery search.
type Issue struct {
	Number    int
	Title     string
	URL       string
	State     string
	UpdatedAt string
	Label     string
}

// Result holds the flow keys, discovered map and spec issues, and warnings.
type Result struct {
	Keys     []Key
	Issues   map[Key][]Issue
	Warnings []string
}

type issueKey struct {
	key    Key
	label  string
	number int
}

type searchChunk struct {
	alias     string
	owners    []string
	query     string
	after     string
	firstPage bool
}

type searchConnection struct {
	IssueCount int `json:"issueCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []searchNode `json:"nodes"`
}

type searchNode struct {
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	State     string `json:"state"`
	UpdatedAt string `json:"updatedAt"`
	Labels    struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
}

// OwnerCache caches organization membership lookups for one login for orgCacheTTL.
type OwnerCache struct {
	now       func() time.Time
	mu        sync.Mutex
	login     string
	owners    []string
	fetchedAt time.Time
	cached    bool
}

// NewOwnerCache returns an OwnerCache using now as its clock, defaulting nil to time.Now.
func NewOwnerCache(now func() time.Time) *OwnerCache {
	if now == nil {
		now = time.Now
	}
	return &OwnerCache{now: now}
}

// Get returns a defensive copy of the login and its organizations, refreshing on miss or expiry.
func (c *OwnerCache) Get(ctx context.Context, runner ghrunner.Runner, login string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cached && c.login == login && c.now().Sub(c.fetchedAt) < orgCacheTTL {
		return append([]string(nil), c.owners...), nil
	}
	owners, err := Owners(ctx, runner, login)
	if err != nil {
		return nil, err
	}
	c.login = login
	c.owners = append([]string(nil), owners...)
	c.fetchedAt = c.now()
	c.cached = true
	return append([]string(nil), owners...), nil
}

// Seed populates the cache for login with a defensive copy of owners and fetchedAt when owners is non-empty.
func (c *OwnerCache) Seed(login string, owners []string, fetchedAt time.Time) {
	if len(owners) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.login = login
	c.owners = append([]string(nil), owners...)
	c.fetchedAt = fetchedAt
	c.cached = true
}

// SlugFromTitle returns the slug in a leading "[slug] " prefix, or false when the title has none.
func SlugFromTitle(title string) (string, bool) {
	m := slugPattern.FindStringSubmatch(title)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Owners returns the login followed by every organization login.
func Owners(ctx context.Context, runner ghrunner.Runner, login string) ([]string, error) {
	out, err := runner.Run(ctx, "api", "--paginate", "user/orgs", "--jq", ".[].login")
	if err := commandError("gh api user/orgs", out, err); err != nil {
		return nil, err
	}
	owners := []string{login}
	for _, line := range strings.Split(string(out.Stdout), "\n") {
		if org := strings.TrimSpace(line); org != "" {
			owners = append(owners, org)
		}
	}
	return owners, nil
}

// Discover searches owners in batched, chunked, cursor-paginated GraphQL requests for map and spec issues.
func Discover(ctx context.Context, runner ghrunner.Runner, owners []string) (Result, error) {
	res := Result{
		Keys:     []Key{},
		Issues:   map[Key][]Issue{},
		Warnings: []string{},
	}
	if len(owners) == 0 {
		return res, nil
	}

	seen := make(map[Key]bool)
	seenIssues := make(map[issueKey]bool)
	ownerChunks := chunkOwners(owners)
	pending := make([]searchChunk, len(ownerChunks))
	for i, chunk := range ownerChunks {
		pending[i] = searchChunk{
			alias:     fmt.Sprintf("c%d", i),
			owners:    chunk,
			query:     formatSearchQuery(chunk),
			firstPage: true,
		}
	}
	nextID := len(ownerChunks)

	for len(pending) > 0 {
		data, failedAliases, err := runSearchBatch(ctx, runner, pending)
		if err != nil {
			return Result{}, err
		}
		next, retryOwners, err := processBatch(pending, data, failedAliases, &res, seen, seenIssues)
		if err != nil {
			return Result{}, err
		}
		if len(retryOwners) > 0 {
			retryChunks := make([]searchChunk, len(retryOwners))
			for i, owner := range retryOwners {
				single := []string{owner}
				retryChunks[i] = searchChunk{
					alias:     fmt.Sprintf("c%d", i),
					owners:    single,
					query:     formatSearchQuery(single),
					firstPage: true,
				}
			}
			retryData, retryFailed, err := runSearchBatch(ctx, runner, retryChunks)
			if err != nil {
				return Result{}, err
			}
			retryNext, _, err := processBatch(retryChunks, retryData, retryFailed, &res, seen, seenIssues)
			if err != nil {
				return Result{}, err
			}
			used := make(map[string]bool, len(next)+len(retryNext))
			for _, c := range next {
				used[c.alias] = true
			}
			for _, rc := range retryNext {
				for used[rc.alias] {
					rc.alias = fmt.Sprintf("c%d", nextID)
					nextID++
				}
				used[rc.alias] = true
				next = append(next, rc)
			}
		}
		pending = next
	}

	sort.Slice(res.Keys, func(i, j int) bool {
		if res.Keys[i].Repository != res.Keys[j].Repository {
			return res.Keys[i].Repository < res.Keys[j].Repository
		}
		return res.Keys[i].Slug < res.Keys[j].Slug
	})
	for k := range res.Issues {
		issues := res.Issues[k]
		sort.Slice(issues, func(i, j int) bool {
			if issues[i].Label != issues[j].Label {
				return issues[i].Label < issues[j].Label
			}
			return issues[i].Number < issues[j].Number
		})
	}
	return res, nil
}

func chunkOwners(owners []string) [][]string {
	var chunks [][]string
	var cur []string
	curLen := len(searchLabelsPrefix)
	for _, owner := range owners {
		ownerLen := len(" user:") + len(owner)
		if len(cur) > 0 && curLen+ownerLen > searchQueryMaxLen {
			chunks = append(chunks, cur)
			cur = nil
			curLen = len(searchLabelsPrefix)
		}
		cur = append(cur, owner)
		curLen += ownerLen
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}

func formatSearchQuery(owners []string) string {
	return searchLabelsPrefix + " user:" + strings.Join(owners, " user:")
}

func buildSearchArgs(chunks []searchChunk) []string {
	varDefs := make([]string, 0, len(chunks)*2)
	varFields := make([]string, 0, len(chunks)*2)
	var body strings.Builder
	for _, c := range chunks {
		suffix := strings.TrimPrefix(c.alias, "c")
		qVar := "q" + suffix
		varDefs = append(varDefs, "$"+qVar+": String!")
		varFields = append(varFields, "-f", qVar+"="+c.query)
		afterArg := ""
		if c.after != "" {
			aVar := "after" + suffix
			varDefs = append(varDefs, "$"+aVar+": String!")
			varFields = append(varFields, "-f", aVar+"="+c.after)
			afterArg = ", after: $" + aVar
		}
		fmt.Fprintf(&body, "%s: search(query: $%s, type: ISSUE, first: %d%s) { issueCount pageInfo { hasNextPage endCursor } nodes { ... on Issue { repository { nameWithOwner } number title url state updatedAt labels(first: 20) { nodes { name } } } } } ",
			c.alias, qVar, searchPageSize, afterArg)
	}
	doc := fmt.Sprintf("query(%s) { %s}", strings.Join(varDefs, ", "), body.String())
	args := make([]string, 0, 4+len(varFields))
	args = append(args, "api", "graphql", "-f", "query="+doc)
	args = append(args, varFields...)
	return args
}

func runSearchBatch(ctx context.Context, runner ghrunner.Runner, chunks []searchChunk) (map[string]*searchConnection, map[string]bool, error) {
	out, err := runner.Run(ctx, buildSearchArgs(chunks)...)
	if err != nil {
		return nil, nil, fmt.Errorf("gh api graphql: %w", err)
	}
	gqlErrs, hasGQLErrs := ghrunner.DecodeGraphQLErrors(out.Stdout)
	if hasGQLErrs && ghrunner.HasRateLimitGraphQLError(gqlErrs) {
		return nil, nil, fmt.Errorf("gh api graphql: %w", &ghrunner.GraphQLErrors{Errors: gqlErrs})
	}
	if out.ExitCode != 0 {
		stderr := strings.TrimSpace(string(out.Stderr))
		if ghrunner.IsRateLimitError(errors.New(stderr)) {
			if hasGQLErrs {
				return nil, nil, fmt.Errorf("gh api graphql: %s: %w", stderr, &ghrunner.GraphQLErrors{Errors: gqlErrs})
			}
			return nil, nil, fmt.Errorf("gh api graphql: %s", stderr)
		}
		if !hasGQLErrs {
			return nil, nil, fmt.Errorf("gh api graphql: %s", stderr)
		}
	}
	failedAliases := map[string]bool{}
	if hasGQLErrs {
		known := make(map[string]bool, len(chunks))
		for _, c := range chunks {
			known[c.alias] = true
		}
		for _, ge := range gqlErrs {
			alias := ge.PathAlias()
			if !known[alias] || !isUnsearchableError(ge) {
				return nil, nil, fmt.Errorf("gh api graphql: %w", &ghrunner.GraphQLErrors{Errors: gqlErrs})
			}
			failedAliases[alias] = true
		}
	}
	var env struct {
		Data map[string]*searchConnection `json:"data"`
	}
	if err := json.Unmarshal(out.Stdout, &env); err != nil {
		return nil, nil, fmt.Errorf("gh api graphql: decode: %w", err)
	}
	return env.Data, failedAliases, nil
}

func processBatch(chunks []searchChunk, data map[string]*searchConnection, failedAliases map[string]bool, res *Result, seen map[Key]bool, seenIssues map[issueKey]bool) ([]searchChunk, []string, error) {
	var next []searchChunk
	var retryOwners []string
	for _, chunk := range chunks {
		if failedAliases[chunk.alias] {
			if len(chunk.owners) == 1 {
				res.Warnings = append(res.Warnings, unsearchableWarning(chunk.owners[0]))
			} else {
				retryOwners = append(retryOwners, chunk.owners...)
			}
			continue
		}
		conn := data[chunk.alias]
		if conn == nil {
			return nil, nil, fmt.Errorf("gh api graphql: missing search result for %s", chunk.alias)
		}
		if chunk.firstPage && conn.IssueCount > searchResultCap {
			res.Warnings = append(res.Warnings, truncationWarning(chunk.owners, conn.IssueCount))
		}
		for _, node := range conn.Nodes {
			addDiscoveredNode(res, seen, seenIssues, node)
		}
		if conn.PageInfo.HasNextPage && conn.PageInfo.EndCursor != "" {
			next = append(next, searchChunk{
				alias:     chunk.alias,
				owners:    chunk.owners,
				query:     chunk.query,
				after:     conn.PageInfo.EndCursor,
				firstPage: false,
			})
		}
	}
	return next, retryOwners, nil
}

func addDiscoveredNode(res *Result, seen map[Key]bool, seenIssues map[issueKey]bool, node searchNode) {
	slug, ok := SlugFromTitle(node.Title)
	if !ok {
		return
	}
	k := Key{Repository: node.Repository.NameWithOwner, Slug: slug}
	for _, l := range node.Labels.Nodes {
		if l.Name != "ship-it:map" && l.Name != "ship-it:spec" {
			continue
		}
		if !seen[k] {
			seen[k] = true
			res.Keys = append(res.Keys, k)
		}
		ik := issueKey{key: k, label: l.Name, number: node.Number}
		if !seenIssues[ik] {
			seenIssues[ik] = true
			res.Issues[k] = append(res.Issues[k], Issue{
				Number:    node.Number,
				Title:     node.Title,
				URL:       node.URL,
				State:     node.State,
				UpdatedAt: node.UpdatedAt,
				Label:     l.Name,
			})
		}
	}
}

func isUnsearchableError(e ghrunner.GraphQLError) bool {
	return strings.EqualFold(e.Type, "NOT_FOUND") ||
		strings.Contains(strings.ToLower(e.Message), "cannot be searched")
}

func truncationWarning(owners []string, count int) string {
	noun := "owners"
	if len(owners) == 1 {
		noun = "owner"
	}
	return fmt.Sprintf(
		"search for %s %s returned %d results (GitHub caps search results at %d); results may be truncated",
		noun, strings.Join(owners, ", "), count, searchResultCap)
}

func unsearchableWarning(owner string) string {
	return fmt.Sprintf(
		"owner %s cannot be searched (missing, or the gh token lacks access); its flows are skipped",
		owner)
}

func commandError(name string, out ghrunner.Result, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if out.ExitCode != 0 {
		return fmt.Errorf("%s: %s", name, strings.TrimSpace(string(out.Stderr)))
	}
	return nil
}
