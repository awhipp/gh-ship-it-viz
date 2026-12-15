package flow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func loadFixtureIssues(t *testing.T, name string) []struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
} {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	var items []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("unmarshal %s: %v", name, err)
	}
	return items
}

func loadFixturePRs(t *testing.T, name string) []struct {
	Number     int    `json:"number"`
	Body       string `json:"body"`
	HeadRefOid string `json:"headRefOid"`
} {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	var items []struct {
		Number     int    `json:"number"`
		Body       string `json:"body"`
		HeadRefOid string `json:"headRefOid"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("unmarshal %s: %v", name, err)
	}
	return items
}

func TestHasSlugPrefix(t *testing.T) {
	issues := loadFixtureIssues(t, "issues_full.json")
	wantMatch := map[int]bool{
		1: true, 2: true, 3: true, 4: true, 5: true, 6: true,
		7: true, 8: true, 9: true, 10: true, 11: true,
		12: false, 13: false, 14: false,
	}
	for _, iss := range issues {
		got := HasSlugPrefix(iss.Title, "flow-a")
		if got != wantMatch[iss.Number] {
			t.Errorf("HasSlugPrefix(%q, %q) = %v, want %v", iss.Title, "flow-a", got, wantMatch[iss.Number])
		}
	}

	if HasSlugPrefix("[flow-a] Title", "") {
		t.Errorf("HasSlugPrefix with empty slug returned true")
	}
}

func TestSlugFromTitle(t *testing.T) {
	tests := []struct {
		title string
		slug  string
		ok    bool
	}{
		{"[flow-a] Map", "flow-a", true},
		{"[v2-beta] Spec", "v2-beta", true},
		{"[flow-a]Missing space", "", false},
		{"[Flow-A] Uppercase", "", false},
		{" [flow-a] Leading space", "", false},
		{"Mentions [flow-a] later", "", false},
	}
	for _, tt := range tests {
		slug, ok := SlugFromTitle(tt.title)
		if slug != tt.slug || ok != tt.ok {
			t.Errorf("SlugFromTitle(%q) = %q, %v; want %q, %v", tt.title, slug, ok, tt.slug, tt.ok)
		}
	}
}

func TestBranchFromSpec(t *testing.T) {
	fullIssues := loadFixtureIssues(t, "issues_full.json")
	var specWithBranch string
	for _, iss := range fullIssues {
		if iss.Number == 6 {
			specWithBranch = iss.Body
		}
	}
	if got := BranchFromSpec(specWithBranch); got != "feat/flow-a" {
		t.Errorf("BranchFromSpec(issues_full spec) = %q, want %q", got, "feat/flow-a")
	}

	noBranchIssues := loadFixtureIssues(t, "issues_no_branch.json")
	if got := BranchFromSpec(noBranchIssues[0].Body); got != "" {
		t.Errorf("BranchFromSpec(issues_no_branch spec) = %q, want empty", got)
	}

	closedIssues := loadFixtureIssues(t, "issues_closed_merged.json")
	if got := BranchFromSpec(closedIssues[1].Body); got != "feat/flow-b" {
		t.Errorf("BranchFromSpec(CRLF spec) = %q, want %q", got, "feat/flow-b")
	}

	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "plain value with surrounding spaces",
			body: "## Source\n- **Branch**:   fix/login-bug   \n",
			want: "fix/login-bug",
		},
		{
			name: "backticks with inner spaces",
			body: "## Source\n- **Branch**: ` feat/spaced ` \n",
			want: "feat/spaced",
		},
		{
			name: "branch line before source heading ignored",
			body: "- **Branch**: feat/too-early\n## Source\n- **Branch**: feat/right\n",
			want: "feat/right",
		},
		{
			name: "empty branch value",
			body: "## Source\n- **Branch**: ``\n",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BranchFromSpec(tt.body); got != tt.want {
				t.Errorf("BranchFromSpec = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsPRBodyStale(t *testing.T) {
	synced := loadFixturePRs(t, "prs_open_synced.json")[0]
	if IsPRBodyStale(synced.Body, synced.HeadRefOid) {
		t.Errorf("synced PR body reported stale")
	}

	mismatch := loadFixturePRs(t, "prs_open_mismatch.json")[0]
	if !IsPRBodyStale(mismatch.Body, mismatch.HeadRefOid) {
		t.Errorf("mismatched sha PR body reported fresh")
	}

	missing := loadFixturePRs(t, "prs_open_stale.json")[2]
	if !IsPRBodyStale(missing.Body, missing.HeadRefOid) {
		t.Errorf("PR body without marker reported fresh")
	}

	if !IsPRBodyStale("<!-- ship-it-synced: aaaa -->", "") {
		t.Errorf("empty headRefOid reported fresh")
	}
}
