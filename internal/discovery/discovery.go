package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

// searchLimit is the largest page gh search returns. A full page may hide further results.
const searchLimit = 1000

// labels mark the map and spec issues that name a flow.
var labels = []string{"ship-it:map", "ship-it:spec"}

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

// Result holds the flow keys, discovered map and spec issues, and truncation warnings.
type Result struct {
	Keys     []Key
	Issues   map[Key][]Issue
	Warnings []string
}

type searchItem struct {
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	State     string `json:"state"`
	UpdatedAt string `json:"updatedAt"`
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

// Discover searches each owner for each ship-it label and returns the flow keys found.
func Discover(ctx context.Context, runner ghrunner.Runner, owners []string) (Result, error) {
	res := Result{
		Keys:     []Key{},
		Issues:   map[Key][]Issue{},
		Warnings: []string{},
	}
	seen := make(map[Key]bool)
	type issueKey struct {
		key    Key
		label  string
		number int
	}
	seenIssues := make(map[issueKey]bool)
	for _, owner := range owners {
		for _, label := range labels {
			out, err := runner.Run(ctx, "search", "issues", "--owner", owner, "--label", label,
				"--limit", strconv.Itoa(searchLimit), "--json", "repository,number,title,url,state,updatedAt")
			// One owner search can't reach (EMU namespace, unauthorized SAML org) must not blank every flow.
			if err == nil && out.ExitCode != 0 && strings.Contains(string(out.Stderr), "cannot be searched") {
				res.Warnings = append(res.Warnings, fmt.Sprintf(
					"owner %s cannot be searched (missing, or the gh token lacks access); its flows are skipped", owner))
				break
			}
			if err := commandError("gh search issues", out, err); err != nil {
				return Result{}, err
			}
			var items []searchItem
			if err := json.Unmarshal(out.Stdout, &items); err != nil {
				return Result{}, fmt.Errorf("gh search issues: decode: %w", err)
			}
			if len(items) == searchLimit {
				res.Warnings = append(res.Warnings, fmt.Sprintf(
					"search for owner %s and label %s returned %d results; results may be truncated",
					owner, label, searchLimit))
			}
			for _, item := range items {
				slug, ok := SlugFromTitle(item.Title)
				if !ok {
					continue
				}
				k := Key{Repository: item.Repository.NameWithOwner, Slug: slug}
				if !seen[k] {
					seen[k] = true
					res.Keys = append(res.Keys, k)
				}
				ik := issueKey{key: k, label: label, number: item.Number}
				if !seenIssues[ik] {
					seenIssues[ik] = true
					res.Issues[k] = append(res.Issues[k], Issue{
						Number:    item.Number,
						Title:     item.Title,
						URL:       item.URL,
						State:     item.State,
						UpdatedAt: item.UpdatedAt,
						Label:     label,
					})
				}
			}
		}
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

func commandError(name string, out ghrunner.Result, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if out.ExitCode != 0 {
		return fmt.Errorf("%s: %s", name, strings.TrimSpace(string(out.Stderr)))
	}
	return nil
}
