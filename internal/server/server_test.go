package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/web"
)

func TestListenBindsLoopback(t *testing.T) {
	ln, err := Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("Addr type = %T, want *net.TCPAddr", ln.Addr())
	}
	if !addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Errorf("bound to %v, want 127.0.0.1", addr.IP)
	}
	if addr.Port == 0 {
		t.Errorf("port = 0, want a free port assigned by the OS")
	}
}

const appShell = `<!doctype html><div id="root"></div>`

var testUI = fstest.MapFS{
	"index.html":           {Data: []byte(appShell)},
	"assets/app-abc123.js": {Data: []byte("console.log('app')")},
}

func assertAppShell(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", cc)
	}
	if rec.Body.String() != appShell {
		t.Errorf("body = %q, want the app shell", rec.Body.String())
	}
}

func TestRootServesAppShell(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	assertAppShell(t, rec)
}

func TestLevelRoutesWithoutBuildServePlaceholder(t *testing.T) {
	for _, path := range []string{"/", "/repos/acme/api", "/repos/acme/api/flows/flow-a"} {
		rec := httptest.NewRecorder()
		Handler(staticSource{}, fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

		if rec.Code != http.StatusOK {
			t.Errorf("GET %s status = %d, want 200", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "npm --prefix web run build") {
			t.Errorf("GET %s placeholder does not explain the UI build", path)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want no-cache", path, cc)
		}
	}
}

func TestAssetServesHashedFileImmutable(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct == "" {
		t.Errorf("Content-Type is empty, want a type for the asset")
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q, want immutable", cc)
	}
	if rec.Body.String() != "console.log('app')" {
		t.Errorf("body does not match the embedded asset")
	}
}

func TestAssetUnknownFileIsNotFound(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestOverviewPendingBeforeFirstPoll(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got snapshot.Overview
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.State != snapshot.StatePending {
		t.Errorf("state = %q, want %q", got.State, snapshot.StatePending)
	}
}

func TestSnapshotRouteIsRemoved(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/snapshot", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

type staticSource struct {
	snap          snapshot.Snapshot
	known         bool
	refreshed     *string
	flowKnown     bool
	flowRefreshed *string
}

func (s staticSource) Snapshot() snapshot.Snapshot { return s.snap }

func (s staticSource) RefreshRepo(_ context.Context, repo string) bool {
	if s.refreshed != nil {
		*s.refreshed = repo
	}
	return s.known
}

func (s staticSource) RefreshFlow(_ context.Context, repo, slug string) bool {
	if s.flowRefreshed != nil {
		*s.flowRefreshed = repo + "/" + slug
	}
	return s.flowKnown
}

func TestOverviewReadyEncodesEnvelopeAndSummaries(t *testing.T) {
	mergedStage := "Merged/Closed"
	src := staticSource{snap: snapshot.Snapshot{
		State:        snapshot.StateReady,
		Owners:       []string{"acme"},
		Repositories: []string{"acme/api"},
		Warnings:     []string{},
		Drift:        snapshot.Drift{Status: snapshot.DriftCurrent, PinnedVersion: "v1"},
		Flows: []snapshot.Flow{
			{
				Key:          "acme/api/flow-a",
				Repository:   "acme/api",
				Slug:         "flow-a",
				Badges:       []snapshot.Badge{},
				Branch:       "feat/flow-a",
				Artifacts:    []snapshot.Artifact{{Number: 8, Kind: snapshot.KindTicket, State: "OPEN", Labels: []string{"ship-it:ticket"}, Blockers: []snapshot.Blocker{{Number: 5, State: "OPEN"}}}},
				TicketCounts: &snapshot.TicketCounts{Closed: 1, Open: 1},
			},
			{
				Key:        "acme/api/flow-b",
				Repository: "acme/api",
				Slug:       "flow-b",
				Stage:      &mergedStage,
				Branch:     "feat/flow-b",
				Artifacts:  []snapshot.Artifact{},
			},
		},
	}}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, key := range []string{`"artifacts"`, `"labels"`, `"blockers"`, `"flows"`} {
		if strings.Contains(body, key) {
			t.Errorf("overview JSON contains per-issue or flow key %s", key)
		}
	}

	var got snapshot.Overview
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Totals.Repos != 1 || got.Totals.ActiveFlows != 1 || got.Totals.OpenTickets != 1 {
		t.Errorf("totals = %+v, want 1 repo, 1 active flow, 1 open ticket", got.Totals)
	}
	if len(got.Repositories) != 1 || got.Repositories[0].Repository != "acme/api" {
		t.Errorf("repositories = %+v, want one summary for acme/api", got.Repositories)
	}
	if len(got.Owners) != 1 || got.Owners[0] != "acme" {
		t.Errorf("owners = %v, want [acme]", got.Owners)
	}
	if got.Drift.Status != snapshot.DriftCurrent {
		t.Errorf("drift status = %q, want %q", got.Drift.Status, snapshot.DriftCurrent)
	}
}

func TestBrowserCommand(t *testing.T) {
	const url = "http://127.0.0.1:9/"
	tests := []struct {
		goos     string
		wantName string
		wantArgs []string
	}{
		{"windows", "rundll32", []string{"url.dll,FileProtocolHandler", url}},
		{"darwin", "open", []string{url}},
		{"linux", "xdg-open", []string{url}},
	}
	for _, tt := range tests {
		t.Run(tt.goos, func(t *testing.T) {
			name, args, err := BrowserCommand(tt.goos, url)
			if err != nil {
				t.Fatalf("BrowserCommand: %v", err)
			}
			if name != tt.wantName || strings.Join(args, " ") != strings.Join(tt.wantArgs, " ") {
				t.Errorf("got %s %q, want %s %q", name, args, tt.wantName, tt.wantArgs)
			}
		})
	}

	if _, _, err := BrowserCommand("plan9", url); err == nil {
		t.Errorf("BrowserCommand(plan9) returned no error")
	}
}

func TestRepoPageServesEmbeddedPageAtRepoPath(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/repos/acme/api", nil))

	assertAppShell(t, rec)
}

func TestRepoAPIRefreshesRepoAndEncodesDocument(t *testing.T) {
	refreshed := ""
	planStage := "Plan"
	src := staticSource{known: true, refreshed: &refreshed, snap: snapshot.Snapshot{
		State:        snapshot.StateReady,
		Repositories: []string{"acme/api"},
		Flows: []snapshot.Flow{{
			Key: "acme/api/flow-a", Repository: "acme/api", Slug: "flow-a",
			Stage: &planStage, Badges: []snapshot.Badge{}, Artifacts: []snapshot.Artifact{{Number: 8}},
		}},
	}}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/repos/acme/api", nil))

	if refreshed != "acme/api" {
		t.Errorf("refreshed repo = %q, want acme/api", refreshed)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `"artifacts"`) {
		t.Errorf("repo JSON carries artifacts")
	}
	var got snapshot.RepoDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Repository != "acme/api" || len(got.Groups) != 1 || got.Groups[0].Flows[0].Slug != "flow-a" {
		t.Errorf("document = %+v, want one flow-a card in acme/api", got)
	}
}

func TestRepoAPIUnknownRepoIsNotFoundOnceReady(t *testing.T) {
	src := staticSource{snap: snapshot.Snapshot{State: snapshot.StateReady}}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/repos/acme/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestRepoAPIUnknownRepoIsPendingBeforeFirstPoll(t *testing.T) {
	src := staticSource{snap: snapshot.Pending{}.Snapshot()}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/repos/acme/api", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got snapshot.RepoDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.State != snapshot.StatePending {
		t.Errorf("state = %q, want %q", got.State, snapshot.StatePending)
	}
}

func TestFlowPageServesEmbeddedPageAtFlowPath(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/repos/acme/api/flows/flow-a", nil))

	assertAppShell(t, rec)
}

func TestFlowAPIRefreshesOnlyRequestedFlowAndEncodesDocument(t *testing.T) {
	refreshed := ""
	implementStage := "Implement"
	src := staticSource{flowKnown: true, flowRefreshed: &refreshed, snap: snapshot.Snapshot{
		State: snapshot.StateReady,
		Flows: []snapshot.Flow{{
			Key: "acme/api/flow-a", Repository: "acme/api", Slug: "flow-a", Stage: &implementStage,
			Artifacts:    []snapshot.Artifact{{Number: 8, Kind: snapshot.KindTicket, State: "OPEN", Labels: []string{"ship-it:ticket"}}},
			TicketCounts: &snapshot.TicketCounts{Open: 1},
		}},
	}}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/repos/acme/api/flows/flow-a", nil))

	if refreshed != "acme/api/flow-a" {
		t.Errorf("refreshed flow = %q, want acme/api/flow-a", refreshed)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got snapshot.FlowDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Repository != "acme/api" || got.Slug != "flow-a" || len(got.Issues) != 1 || len(got.Graph.Nodes) != 1 {
		t.Errorf("document = %+v, want flow-a with one issue and one graph node", got)
	}
}

func TestFlowAPIUnknownFlowIsNotFoundOnceReady(t *testing.T) {
	src := staticSource{snap: snapshot.Snapshot{State: snapshot.StateReady}}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/repos/acme/api/flows/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestFlowAPIUnknownFlowIsPendingBeforeFirstPoll(t *testing.T) {
	src := staticSource{snap: snapshot.Pending{}.Snapshot()}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/repos/acme/api/flows/flow-a", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got snapshot.FlowDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.State != snapshot.StatePending {
		t.Errorf("state = %q, want %q", got.State, snapshot.StatePending)
	}
}

func TestVendorDagreServesBrowserBuildAsJavaScript(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/vendor/dagre/dagre.min.js", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("Content-Type = %q, want text/javascript", ct)
	}
	want, err := fs.ReadFile(web.Vendor, "vendor/dagre/dagre.min.js")
	if err != nil {
		t.Fatalf("read vendored file: %v", err)
	}
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Errorf("body does not match the vendored file")
	}
}

func TestVendorDagreUnknownFileIsNotFound(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/vendor/dagre/missing.js", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestVendorDagreDoesNotServePackageFiles(t *testing.T) {
	for _, name := range []string{"LICENSE", "dagre.min.js.LEGAL.txt"} {
		rec := httptest.NewRecorder()
		Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/vendor/dagre/"+name, nil))

		if rec.Code != http.StatusNotFound {
			t.Errorf("GET /vendor/dagre/%s status = %d, want 404", name, rec.Code)
		}
	}
}

func TestVendorDagreKeepsPackageLicense(t *testing.T) {
	if _, err := fs.Stat(web.Vendor, "vendor/dagre/LICENSE"); err != nil {
		t.Errorf("vendored package has no LICENSE: %v", err)
	}
}
