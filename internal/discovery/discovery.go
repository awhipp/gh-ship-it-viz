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

// Result holds the flow keys and truncation warnings from one discovery pass.
type Result struct {
	Keys     []Key
	Warnings []string
}

type searchItem struct {
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	Title string `json:"title"`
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
	res := Result{Keys: []Key{}, Warnings: []string{}}
	seen := make(map[Key]bool)
	for _, owner := range owners {
		for _, label := range labels {
			out, err := runner.Run(ctx, "search", "issues", "--owner", owner, "--label", label,
				"--limit", strconv.Itoa(searchLimit), "--json", "repository,number,title,url,state,updatedAt")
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
			}
		}
	}
	sort.Slice(res.Keys, func(i, j int) bool {
		if res.Keys[i].Repository != res.Keys[j].Repository {
			return res.Keys[i].Repository < res.Keys[j].Repository
		}
		return res.Keys[i].Slug < res.Keys[j].Slug
	})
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
