package flow

import (
	"regexp"
	"strings"
)

var (
	slugPattern       = regexp.MustCompile(`^\[([a-z0-9-]+)\] `)
	syncMarkerPattern = regexp.MustCompile(`<!--\s*ship-it-synced:\s*([0-9a-fA-F]+)\s*-->`)
)

// SlugFromTitle returns the slug from a leading "[slug] " prefix, or false when absent.
func SlugFromTitle(title string) (string, bool) {
	m := slugPattern.FindStringSubmatch(title)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// HasSlugPrefix reports whether title begins with "[slug] ".
func HasSlugPrefix(title, slug string) bool {
	if slug == "" {
		return false
	}
	return strings.HasPrefix(title, "["+slug+"] ")
}

// BranchFromSpec reads the first "- **Branch**: <value>" line under "## Source",
// trimming surrounding whitespace and backticks.
func BranchFromSpec(body string) string {
	inSource := false
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if !inSource {
			if line == "## Source" {
				inSource = true
			}
			continue
		}
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ") {
			break
		}
		if strings.HasPrefix(line, "- **Branch**:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "- **Branch**:"))
			val = strings.Trim(val, "`")
			return strings.TrimSpace(val)
		}
	}
	return ""
}

// SyncMarkerSHA extracts the commit SHA from the last ship-it-synced HTML comment in body.
func SyncMarkerSHA(body string) (string, bool) {
	matches := syncMarkerPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return "", false
	}
	return matches[len(matches)-1][1], true
}

// IsPRBodyStale reports whether body lacks a sync marker or disagrees with headRefOid.
func IsPRBodyStale(body, headRefOid string) bool {
	sha, ok := SyncMarkerSHA(body)
	return !ok || headRefOid == "" || sha != headRefOid
}
