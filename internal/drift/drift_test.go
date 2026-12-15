package drift

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

const skillFixture = "# ship-it\n\n" +
	"## 2. Query state\nquery text\n\n" +
	"## 3. Route: the first matching row wins\n\n" +
	"| row | action |\n| a | b |\n\n" +
	"## 4. Dispatch and verdicts\ndispatch text\n"

const preflightFixture = "# Preflight\n\n" +
	"## Checklist\ncheck text\n\n" +
	"## Label set\n\n" +
	"- ship-it:spec\n- ship-it:ticket\n"

const routeSection = "## 3. Route: the first matching row wins\n\n| row | action |\n| a | b |\n\n"
const labelSection = "## Label set\n\n- ship-it:spec\n- ship-it:ticket\n"

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestHashIsSHA256OfSectionsJoinedByLF(t *testing.T) {
	got, err := Hash(skillFixture, preflightFixture)
	if err != nil {
		t.Fatal(err)
	}
	want := sha256Hex(routeSection + "\n" + labelSection)
	if got != want {
		t.Errorf("Hash = %s, want %s", got, want)
	}
}

func TestHashIgnoresCRLF(t *testing.T) {
	crlf, err := Hash(strings.ReplaceAll(skillFixture, "\n", "\r\n"), strings.ReplaceAll(preflightFixture, "\n", "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	lf, err := Hash(skillFixture, preflightFixture)
	if err != nil {
		t.Fatal(err)
	}
	if crlf != lf {
		t.Errorf("CRLF hash %s differs from LF hash %s", crlf, lf)
	}
}

func TestHashRouteSectionStopsAtNextHeading(t *testing.T) {
	base, _ := Hash(skillFixture, preflightFixture)
	edited := strings.Replace(skillFixture, "dispatch text", "changed dispatch text", 1)
	got, _ := Hash(edited, preflightFixture)
	if got != base {
		t.Error("text after the next ## heading changed the hash")
	}
}

func TestHashLabelSectionRunsToEndOfFile(t *testing.T) {
	base, _ := Hash(skillFixture, preflightFixture)
	edited := preflightFixture + "- ship-it:bug\n"
	got, _ := Hash(skillFixture, edited)
	if got == base {
		t.Error("text at the end of the label section did not change the hash")
	}
}

func TestHashRejectsMissingHeading(t *testing.T) {
	if _, err := Hash("no route here\n", preflightFixture); err == nil {
		t.Error("Hash accepted SKILL.md without the route heading")
	}
	if _, err := Hash(skillFixture, "no labels here\n"); err == nil {
		t.Error("Hash accepted preflight.md without the label heading")
	}
}

// fakeGH answers the two gh api reads that Check makes.
type fakeGH struct {
	tag      string
	tagErr   bool
	files    map[string]string
	failPath string
}

func (f *fakeGH) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	if args[0] != "api" {
		return ghrunner.Result{}, errors.New("unexpected command")
	}
	path := args[1]
	if path == "repos/awhipp/ship-it/releases/latest" {
		if f.tagErr {
			return ghrunner.Result{ExitCode: 1, Stderr: []byte("boom")}, nil
		}
		return ghrunner.Result{Stdout: []byte(f.tag)}, nil
	}
	if path == f.failPath {
		return ghrunner.Result{ExitCode: 1, Stderr: []byte("boom")}, nil
	}
	name, ok := strings.CutPrefix(path, "repos/awhipp/ship-it/contents/")
	if !ok {
		return ghrunner.Result{}, errors.New("unexpected path " + path)
	}
	file := strings.SplitN(name, "?", 2)[0]
	return ghrunner.Result{Stdout: []byte(base64.StdEncoding.EncodeToString([]byte(f.files[file])))}, nil
}

var fixtureFiles = map[string]string{
	"skills/ship-it/SKILL.md":                skillFixture,
	"skills/ship-it/references/preflight.md": preflightFixture,
}

func fixturePin(t *testing.T) Pin {
	t.Helper()
	hash, err := Hash(skillFixture, preflightFixture)
	if err != nil {
		t.Fatal(err)
	}
	return Pin{Version: "v2.0.0", Hash: hash}
}

func TestCheckCurrentWhenHashMatches(t *testing.T) {
	gh := &fakeGH{tag: "v2.0.0", files: fixtureFiles}
	got := Check(context.Background(), gh, fixturePin(t))
	want := snapshot.Drift{Status: snapshot.DriftCurrent, PinnedVersion: "v2.0.0", LatestVersion: "v2.0.0"}
	if got != want {
		t.Errorf("Check = %+v, want %+v", got, want)
	}
}

func TestCheckChangedWhenHashDiffers(t *testing.T) {
	gh := &fakeGH{tag: "v2.1.0", files: map[string]string{
		"skills/ship-it/SKILL.md":                strings.Replace(skillFixture, "row", "rows", 1),
		"skills/ship-it/references/preflight.md": preflightFixture,
	}}
	got := Check(context.Background(), gh, fixturePin(t))
	want := snapshot.Drift{Status: snapshot.DriftChanged, PinnedVersion: "v2.0.0", LatestVersion: "v2.1.0"}
	if got != want {
		t.Errorf("Check = %+v, want %+v", got, want)
	}
}

func TestCheckUnavailableWhenLookupFails(t *testing.T) {
	gh := &fakeGH{tagErr: true, files: fixtureFiles}
	got := Check(context.Background(), gh, fixturePin(t))
	want := snapshot.Drift{Status: snapshot.DriftUnavailable, PinnedVersion: "v2.0.0"}
	if got != want {
		t.Errorf("Check = %+v, want %+v", got, want)
	}
}

func TestCheckUnavailableWhenFileFetchFails(t *testing.T) {
	gh := &fakeGH{tag: "v2.1.0", files: fixtureFiles, failPath: "repos/awhipp/ship-it/contents/skills/ship-it/references/preflight.md?ref=v2.1.0"}
	got := Check(context.Background(), gh, fixturePin(t))
	if got.Status != snapshot.DriftUnavailable {
		t.Errorf("Status = %q, want %q", got.Status, snapshot.DriftUnavailable)
	}
}
