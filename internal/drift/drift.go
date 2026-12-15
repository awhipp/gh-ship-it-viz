// Package drift compares the routing table this build ships with against the latest ship-it release.
package drift

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

const (
	shipItRepo   = "repos/awhipp/ship-it"
	skillPath    = "skills/ship-it/SKILL.md"
	labelPath    = "skills/ship-it/references/preflight.md"
	routeHeading = "## 3. Route"
	labelHeading = "## Label set"
)

// Pin is a ship-it release and the routing hash this build was checked against.
type Pin struct {
	Version string
	Hash    string
}

// Pinned is the ship-it release this build routes for. Update it with the routing table, fixtures, and version together.
var Pinned = Pin{
	Version: "v2.11.0",
	Hash:    "e139e5dbf8437c3137a84f1c436dae4e8d55b7a786fea56eec7146d2047ebaed",
}

// Hash returns the SHA-256 hex digest of the route section of SKILL.md and the label section of
// preflight.md, joined by one LF. CRLF is normalised first, so a Windows checkout hashes the same as LF text.
func Hash(skill, preflight string) (string, error) {
	route, err := section(skill, routeHeading)
	if err != nil {
		return "", err
	}
	labels, err := section(preflight, labelHeading)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(route + "\n" + labels))
	return hex.EncodeToString(sum[:]), nil
}

// section returns the lines from the heading line up to the next "## " heading, or to the end of text.
func section(text, heading string) (string, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var b strings.Builder
	in := false
	for _, line := range strings.SplitAfter(text, "\n") {
		if !in && strings.HasPrefix(line, heading) {
			in = true
		} else if in && strings.HasPrefix(line, "## ") {
			break
		}
		if in {
			b.WriteString(line)
		}
	}
	if !in {
		return "", fmt.Errorf("heading %q not found", heading)
	}
	return b.String(), nil
}

// Check compares the routing hash at the latest ship-it release with pin. Any failed gh call reports
// the check as unavailable.
func Check(ctx context.Context, runner ghrunner.Runner, pin Pin) snapshot.Drift {
	unavailable := snapshot.Drift{Status: snapshot.DriftUnavailable, PinnedVersion: pin.Version}
	tag, err := apiGet(ctx, runner, shipItRepo+"/releases/latest", "--jq", ".tag_name")
	if err != nil {
		return unavailable
	}
	skill, err := fetch(ctx, runner, skillPath, tag)
	if err != nil {
		return unavailable
	}
	labels, err := fetch(ctx, runner, labelPath, tag)
	if err != nil {
		return unavailable
	}
	hash, err := Hash(skill, labels)
	if err != nil {
		return unavailable
	}
	d := snapshot.Drift{Status: snapshot.DriftCurrent, PinnedVersion: pin.Version, LatestVersion: tag}
	if hash != pin.Hash {
		d.Status = snapshot.DriftChanged
	}
	return d
}

// fetch reads one file at tag through the contents API and decodes its base64 content.
func fetch(ctx context.Context, runner ghrunner.Runner, path, tag string) (string, error) {
	encoded, err := apiGet(ctx, runner, fmt.Sprintf("%s/contents/%s?ref=%s", shipItRepo, path, tag), "--jq", ".content")
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	return string(raw), err
}

// apiGet runs a read-only gh api call and returns its trimmed stdout.
func apiGet(ctx context.Context, runner ghrunner.Runner, args ...string) (string, error) {
	res, err := runner.Run(ctx, append([]string{"api"}, args...)...)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("gh api %s: %s", args[0], strings.TrimSpace(string(res.Stderr)))
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}
