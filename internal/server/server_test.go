package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/poller"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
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
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/", nil))

	assertAppShell(t, rec)
}

func TestLevelRoutesWithoutBuildServePlaceholder(t *testing.T) {
	for _, path := range []string{"/", "/repos/acme/api", "/repos/acme/api/flows/flow-a"} {
		rec := httptest.NewRecorder()
		Handler(staticSource{}, fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil))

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
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/assets/app-abc123.js", nil))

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
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/assets/missing.js", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestOverviewPendingBeforeFirstPoll(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/overview", nil))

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
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/snapshot", nil))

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
	activityCount *int
	manualResult  *snapshot.RefreshResult
	manualCall    *string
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

func (s staticSource) ManualRefresh(scope, repo, slug string) snapshot.RefreshResult {
	if s.manualCall != nil {
		*s.manualCall = scope + "|" + repo + "|" + slug
	}
	if s.manualResult != nil {
		return *s.manualResult
	}
	return snapshot.RefreshResult{Found: true}
}

func (s staticSource) Subscribe() (<-chan snapshot.Event, func()) {
	return make(chan snapshot.Event), func() {}
}

func (s staticSource) RecordActivity() {
	if s.activityCount != nil {
		*s.activityCount++
	}
}

type eventSource struct {
	mu           sync.Mutex
	snap         snapshot.Snapshot
	subscribers  map[chan snapshot.Event]struct{}
	unsubscribed atomic.Int32
}

func newEventSource(snap snapshot.Snapshot) *eventSource {
	return &eventSource{
		snap:        snap,
		subscribers: map[chan snapshot.Event]struct{}{},
	}
}

func (s *eventSource) Snapshot() snapshot.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap
}

func (s *eventSource) RefreshRepo(context.Context, string) bool         { return false }
func (s *eventSource) RefreshFlow(context.Context, string, string) bool { return false }
func (s *eventSource) ManualRefresh(string, string, string) snapshot.RefreshResult {
	return snapshot.RefreshResult{Found: true}
}
func (s *eventSource) RecordActivity() {}

func (s *eventSource) Subscribe() (<-chan snapshot.Event, func()) {
	ch := make(chan snapshot.Event, 4)
	s.mu.Lock()
	s.subscribers[ch] = struct{}{}
	s.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subscribers, ch)
			s.mu.Unlock()
			s.unsubscribed.Add(1)
		})
	}
}

func (s *eventSource) emit(ev snapshot.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subscribers {
		ch <- ev
	}
}

func (s *eventSource) subscriberCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subscribers)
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
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/overview", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, key := range []string{`"artifacts"`, `"issues"`, `"labels"`, `"blockers"`, `"edges"`, `"unread"`} {
		if strings.Contains(body, key) {
			t.Errorf("overview JSON contains forbidden per-issue key %s", key)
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
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/repos/acme/api", nil))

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
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/repos/acme/api", nil))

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
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/repos/acme/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestRepoAPIUnknownRepoIsPendingBeforeFirstPoll(t *testing.T) {
	src := staticSource{snap: snapshot.Pending{}.Snapshot()}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/repos/acme/api", nil))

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
	Handler(staticSource{}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/repos/acme/api/flows/flow-a", nil))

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
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/repos/acme/api/flows/flow-a", nil))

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
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/repos/acme/api/flows/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestFlowAPIUnknownFlowIsPendingBeforeFirstPoll(t *testing.T) {
	src := staticSource{snap: snapshot.Pending{}.Snapshot()}

	rec := httptest.NewRecorder()
	Handler(src, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/repos/acme/api/flows/flow-a", nil))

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

func TestVendorDagreRouteIsRemoved(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/vendor/dagre/dagre.min.js", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestSecurityRejectsNonLoopbackAndEmptyHost(t *testing.T) {
	h := Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI)
	hosts := []string{
		"",
		":8080",
		"example.com",
		"example.com:8080",
		"127.0.0.2:8080",
		"localhost.evil.com:8080",
		"0.0.0.0:8080",
		"[::2]:8080",
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, target := range []string{"/", "/api/overview"} {
			for _, host := range hosts {
				req := httptest.NewRequest(method, "http://127.0.0.1:8080"+target, nil)
				req.Host = host
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Errorf("%s %s Host=%q: status = %d, want 403", method, target, host, rec.Code)
				}
			}
		}
	}
}

func TestSecurityAllowsLoopbackHosts(t *testing.T) {
	h := Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI)
	hosts := []string{
		"127.0.0.1",
		"127.0.0.1:8080",
		"::1",
		"[::1]",
		"[::1]:8080",
		"localhost",
		"localhost:8080",
		"LOCALHOST:8080",
		"LocalHost",
	}
	for _, host := range hosts {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/overview", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET /api/overview Host=%q: status = %d, want 200", host, rec.Code)
		}
	}
}

func TestSecurityRejectsCrossSitePost(t *testing.T) {
	h := Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI)
	tests := []struct {
		name         string
		host         string
		secFetchSite *string
		origin       *string
	}{
		{name: "cross-site", host: "127.0.0.1:8080", secFetchSite: strPtr("cross-site")},
		{name: "same-site", host: "127.0.0.1:8080", secFetchSite: strPtr("same-site")},
		{name: "empty sec-fetch-site", host: "127.0.0.1:8080", secFetchSite: strPtr("")},
		{name: "https origin", host: "127.0.0.1:8080", origin: strPtr("https://127.0.0.1:8080")},
		{name: "foreign origin host", host: "127.0.0.1:8080", origin: strPtr("http://example.com:8080")},
		{name: "mismatched port", host: "127.0.0.1:8080", origin: strPtr("http://127.0.0.1:9090")},
		{name: "mismatched loopback alias", host: "127.0.0.1:8080", origin: strPtr("http://localhost:8080")},
		{name: "null origin", host: "127.0.0.1:8080", origin: strPtr("null")},
		{name: "omitted origin port vs non-80 host", host: "127.0.0.1:8080", origin: strPtr("http://127.0.0.1")},
		{name: "non-http scheme", host: "127.0.0.1:8080", origin: strPtr("ftp://127.0.0.1:8080")},
		{name: "bad origin with allowed sec-fetch-site", host: "127.0.0.1:8080", secFetchSite: strPtr("same-origin"), origin: strPtr("http://evil.test")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/overview", nil)
			req.Host = tt.host
			if tt.secFetchSite != nil {
				req.Header.Set("Sec-Fetch-Site", *tt.secFetchSite)
			}
			if tt.origin != nil {
				req.Header.Set("Origin", *tt.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("status = %d, want 403", rec.Code)
			}
		})
	}
}

func TestSecurityAllowsSameOriginPost(t *testing.T) {
	h := Handler(staticSource{snap: snapshot.Pending{}.Snapshot()}, testUI)
	tests := []struct {
		name         string
		host         string
		secFetchSite string
		origin       string
	}{
		{name: "absent headers", host: "127.0.0.1:8080"},
		{name: "sec-fetch-site same-origin", host: "127.0.0.1:8080", secFetchSite: "same-origin"},
		{name: "sec-fetch-site none", host: "127.0.0.1:8080", secFetchSite: "none"},
		{name: "matching origin", host: "127.0.0.1:8080", origin: "http://127.0.0.1:8080"},
		{name: "matching origin and sec-fetch-site", host: "127.0.0.1:8080", secFetchSite: "same-origin", origin: "http://127.0.0.1:8080"},
		{name: "default port 80 on origin", host: "127.0.0.1:80", origin: "http://127.0.0.1"},
		{name: "default port 80 on host", host: "127.0.0.1", origin: "http://127.0.0.1:80"},
		{name: "case-insensitive localhost and scheme", host: "localhost:8080", origin: "HTTP://LOCALHOST:8080"},
		{name: "ipv6 loopback", host: "[::1]:8080", origin: "http://[::1]:8080"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/overview", nil)
			req.Host = tt.host
			if tt.secFetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tt.secFetchSite)
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("status = %d, want 405 (allowed past security middleware)", rec.Code)
			}
		})
	}
}

func TestConditionalGETOverviewRepoFlow(t *testing.T) {
	stage := "Plan"
	src := staticSource{
		known:     true,
		flowKnown: true,
		snap: snapshot.Snapshot{
			State:        snapshot.StateReady,
			Owners:       []string{"acme"},
			Repositories: []string{"acme/api"},
			Flows: []snapshot.Flow{{
				Key:        "acme/api/flow-a",
				Repository: "acme/api",
				Slug:       "flow-a",
				Stage:      &stage,
				Badges:     []snapshot.Badge{},
				Artifacts:  []snapshot.Artifact{},
			}},
		},
	}
	h := Handler(src, testUI)
	endpoints := []string{
		"/api/overview",
		"/api/repos/acme/api",
		"/api/repos/acme/api/flows/flow-a",
	}
	for _, endpoint := range endpoints {
		t.Run(endpoint, func(t *testing.T) {
			first := httptest.NewRecorder()
			h.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+endpoint, nil))
			if first.Code != http.StatusOK {
				t.Fatalf("first status = %d, want 200", first.Code)
			}
			if cc := first.Header().Get("Cache-Control"); cc != "no-cache" {
				t.Errorf("Cache-Control = %q, want no-cache", cc)
			}
			sum := sha256.Sum256(first.Body.Bytes())
			wantETag := fmt.Sprintf("\"%x\"", sum)
			gotETag := first.Header().Get("ETag")
			if gotETag != wantETag {
				t.Fatalf("ETag = %q, want %q", gotETag, wantETag)
			}

			exact := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+endpoint, nil)
			exact.Header.Set("If-None-Match", gotETag)
			exactRec := httptest.NewRecorder()
			h.ServeHTTP(exactRec, exact)
			if exactRec.Code != http.StatusNotModified {
				t.Errorf("exact If-None-Match status = %d, want 304", exactRec.Code)
			}
			if exactRec.Body.Len() != 0 {
				t.Errorf("exact If-None-Match body len = %d, want 0", exactRec.Body.Len())
			}
			if exactRec.Header().Get("ETag") != wantETag {
				t.Errorf("304 ETag = %q, want %q", exactRec.Header().Get("ETag"), wantETag)
			}
			if exactRec.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("304 Cache-Control = %q, want no-cache", exactRec.Header().Get("Cache-Control"))
			}

			list := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+endpoint, nil)
			list.Header.Set("If-None-Match", `"stale", `+gotETag+`, "other"`)
			listRec := httptest.NewRecorder()
			h.ServeHTTP(listRec, list)
			if listRec.Code != http.StatusNotModified {
				t.Errorf("list If-None-Match status = %d, want 304", listRec.Code)
			}
			if listRec.Body.Len() != 0 {
				t.Errorf("list If-None-Match body len = %d, want 0", listRec.Body.Len())
			}

			miss := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+endpoint, nil)
			miss.Header.Set("If-None-Match", `"different"`)
			missRec := httptest.NewRecorder()
			h.ServeHTTP(missRec, miss)
			if missRec.Code != http.StatusOK {
				t.Errorf("non-matching If-None-Match status = %d, want 200", missRec.Code)
			}
			if missRec.Body.String() != first.Body.String() {
				t.Errorf("non-matching If-None-Match body differs from initial response")
			}
			if missRec.Header().Get("ETag") != wantETag {
				t.Errorf("non-matching ETag = %q, want %q", missRec.Header().Get("ETag"), wantETag)
			}
		})
	}
}

func TestEventsStreamsInitialUpdatesHeartbeatAndCleansUp(t *testing.T) {
	oldInterval := sseHeartbeatInterval
	sseHeartbeatInterval = 30 * time.Millisecond
	defer func() { sseHeartbeatInterval = oldInterval }()

	src := newEventSource(snapshot.Snapshot{
		Version:  1,
		Progress: snapshot.Progress{Phase: snapshot.PhaseIdle},
		State:    snapshot.StatePending,
		Banner:   "initial",
	})
	srv := httptest.NewServer(Handler(src, testUI))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type = %q, want text/event-stream", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", cc)
	}
	if conn := resp.Header.Get("Connection"); conn != "keep-alive" {
		t.Errorf("Connection = %q, want keep-alive", conn)
	}

	reader := bufio.NewReader(resp.Body)
	readLine := func() string {
		t.Helper()
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE line: %v", err)
		}
		return line
	}
	readEvent := func() snapshot.Event {
		t.Helper()
		line := readLine()
		if !strings.HasPrefix(line, "data: ") {
			t.Fatalf("SSE line = %q, want data prefix", line)
		}
		if sep := readLine(); sep != "\n" {
			t.Fatalf("SSE separator = %q, want blank line", sep)
		}
		var ev snapshot.Event
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("decode SSE event: %v", err)
		}
		return ev
	}

	initial := readEvent()
	if initial.Version != 1 || initial.Banner != "initial" || initial.Progress.Phase != snapshot.PhaseIdle {
		t.Errorf("initial event = %+v, want version 1 banner initial phase idle", initial)
	}

	// Duplicate version should be skipped; next bumped version should arrive.
	src.emit(snapshot.Event{Version: 1, Banner: "duplicate"})
	src.emit(snapshot.Event{Version: 2, Banner: "updated", Progress: snapshot.Progress{Phase: snapshot.PhaseReading, Done: 1, Total: 3}, Paused: true})

	next := readEvent()
	if next.Version != 2 || next.Banner != "updated" || next.Progress.Done != 1 || next.Progress.Total != 3 || !next.Paused {
		t.Errorf("next event = %+v, want version 2 updated reading 1/3 paused", next)
	}

	comment := readLine()
	if !strings.HasPrefix(comment, ":") {
		t.Errorf("heartbeat = %q, want comment line starting with ':'", comment)
	}
	if sep := readLine(); sep != "\n" {
		t.Errorf("heartbeat separator = %q, want blank line", sep)
	}

	cancel()
	_, _ = io.Copy(io.Discard, resp.Body)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if src.subscriberCount() == 0 && src.unsubscribed.Load() == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("after disconnect subscribers=%d unsubscribed=%d, want 0 and 1", src.subscriberCount(), src.unsubscribed.Load())
}

func strPtr(s string) *string { return &s }

type blockingFlowRunner struct {
	mu           sync.Mutex
	blockIssues  bool
	hold         chan struct{}
	started      chan struct{}
	finished     chan struct{}
	calls        int
	ctxErrOnExit error
}

func (r *blockingFlowRunner) Run(ctx context.Context, args ...string) (ghrunner.Result, error) {
	if len(args) >= 2 && args[0] == "api" && args[1] != "graphql" {
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	}
	query := ""
	for i := 0; i+1 < len(args); i++ {
		if (args[i] == "-f" || args[i] == "--raw-field") && strings.HasPrefix(args[i+1], "query=") {
			query = strings.TrimPrefix(args[i+1], "query=")
			break
		}
	}
	switch {
	case strings.Contains(query, ": search("):
		body := `{
			"data": {
				"c0": {"issueCount": 1, "pageInfo": {"hasNextPage": false, "endCursor": ""}, "nodes": [{
					"number": 11,
					"title": "[flow-a] Spec",
					"url": "https://github.com/acme/api/issues/11",
					"state": "OPEN",
					"updatedAt": "2026-01-01T00:00:00Z",
					"repository": {"nameWithOwner": "acme/api"},
					"labels": {"nodes": [{"name": "ship-it:spec"}]}
				}]}
			}
		}`
		return ghrunner.Result{Stdout: []byte(body)}, nil
	case strings.Contains(query, "issues(first:"):
		r.mu.Lock()
		r.calls++
		block := r.blockIssues
		hold := r.hold
		started := r.started
		r.mu.Unlock()
		if block {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-hold:
			case <-ctx.Done():
				r.mu.Lock()
				r.ctxErrOnExit = ctx.Err()
				r.mu.Unlock()
				return ghrunner.Result{}, ctx.Err()
			}
			r.mu.Lock()
			r.ctxErrOnExit = ctx.Err()
			r.mu.Unlock()
			if r.finished != nil {
				close(r.finished)
			}
		}
		body := `{
			"data": {
				"r0": {
					"issues": {
						"pageInfo": {"hasNextPage": false, "endCursor": ""},
						"nodes": [{
							"number": 11,
							"title": "[flow-a] Spec",
							"url": "https://github.com/acme/api/issues/11",
							"body": "## Source\n- **Branch**: feat/flow-a\n",
							"labels": {"nodes": [{"name": "ship-it:spec"}]},
							"state": "OPEN",
							"stateReason": "",
							"blockedBy": {"nodes": [], "totalCount": 0}
						}]
					}
				}
			}
		}`
		return ghrunner.Result{Stdout: []byte(body)}, nil
	case strings.Contains(query, "issue(number:"):
		body := `{
			"data": {
				"s0": {
					"issue": {
						"body": "## Source\n- **Branch**: feat/flow-a\n"
					}
				}
			}
		}`
		return ghrunner.Result{Stdout: []byte(body)}, nil
	case strings.Contains(query, "pullRequests(headRefName:"):
		body := `{
			"data": {
				"p0": {
					"pullRequests": {"nodes": []}
				}
			}
		}`
		return ghrunner.Result{Stdout: []byte(body)}, nil
	default:
		return ghrunner.Result{}, fmt.Errorf("unexpected gh args: %v", args)
	}
}

func TestScopedEndpointsReturnImmediatelyWhileGitHubHangs(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	cur := now
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		mu.Lock()
		cur = cur.Add(d)
		mu.Unlock()
	}

	tests := []struct {
		name string
		path string
	}{
		{name: "repo endpoint", path: "/api/repos/acme/api"},
		{name: "flow endpoint", path: "/api/repos/acme/api/flows/flow-a"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &blockingFlowRunner{
				hold:     make(chan struct{}),
				started:  make(chan struct{}, 1),
				finished: make(chan struct{}),
			}
			inWait := make(chan struct{})
			p := poller.New(poller.Config{
				Runner:   runner,
				Login:    "octocat",
				Interval: 60 * time.Second,
				Now:      clock,
				Wait: func(ctx context.Context, _ time.Duration) bool {
					select {
					case <-inWait:
					default:
						close(inWait)
					}
					<-ctx.Done()
					return false
				},
			})
			runCtx, cancelRun := context.WithCancel(context.Background())
			runDone := make(chan struct{})
			go func() {
				defer close(runDone)
				p.Run(runCtx)
			}()
			<-inWait

			// Make the cached flow stale (> 60s) and block subsequent GitHub issue reads.
			advance(61 * time.Second)
			runner.mu.Lock()
			runner.blockIssues = true
			runner.mu.Unlock()

			h := Handler(p, testUI)
			reqCtx, cancelReq := context.WithCancel(context.Background())
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+tt.path, nil).WithContext(reqCtx)
			rec := httptest.NewRecorder()

			start := time.Now()
			h.ServeHTTP(rec, req)
			elapsed := time.Since(start)
			cancelReq()

			if elapsed >= 100*time.Millisecond {
				t.Fatalf("GET %s took %v, want < 100ms while GitHub blocks", tt.path, elapsed)
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tt.path, rec.Code)
			}
			if !strings.Contains(rec.Body.String(), `"refreshing":true`) {
				t.Fatalf("GET %s body = %s, want refreshing:true", tt.path, rec.Body.String())
			}

			select {
			case <-runner.started:
			case <-time.After(time.Second):
				t.Fatalf("background GitHub read did not start for %s", tt.path)
			}

			// Verify canceling the HTTP request context did not abort the background read.
			select {
			case <-runner.finished:
				t.Fatalf("background read exited early after HTTP request cancel")
			case <-time.After(15 * time.Millisecond):
			}
			close(runner.hold)
			select {
			case <-runner.finished:
			case <-time.After(time.Second):
				t.Fatalf("background read did not finish after releasing hold")
			}
			cancelRun()
			select {
			case <-runDone:
			case <-time.After(time.Second):
				t.Fatalf("poller.Run did not exit cleanly after canceling runCtx")
			}

			runner.mu.Lock()
			ctxErr := runner.ctxErrOnExit
			runner.mu.Unlock()
			if ctxErr != nil {
				t.Errorf("background read saw ctx error %v after HTTP request cancel, want nil", ctxErr)
			}

			for _, f := range p.Snapshot().Flows {
				if f.Repository == "acme/api" && f.Refreshing {
					t.Errorf("flow %s still refreshing after background read finished", f.Key)
				}
			}
		})
	}
}

func TestAPIGetEndpointsRecordActivity(t *testing.T) {
	stage := "Plan"
	calls := 0
	src := staticSource{
		known:         true,
		flowKnown:     true,
		activityCount: &calls,
		snap: snapshot.Snapshot{
			State:        snapshot.StateReady,
			Repositories: []string{"acme/api"},
			Flows: []snapshot.Flow{{
				Key:        "acme/api/flow-a",
				Repository: "acme/api",
				Slug:       "flow-a",
				Stage:      &stage,
				Badges:     []snapshot.Badge{},
				Artifacts:  []snapshot.Artifact{},
			}},
		},
	}
	h := Handler(src, testUI)
	endpoints := []string{
		"/api/overview",
		"/api/repos/acme/api",
		"/api/repos/acme/api/flows/flow-a",
	}
	for i, ep := range endpoints {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+ep, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", ep, rec.Code)
		}
		if calls != i+1 {
			t.Errorf("after GET %s activity count = %d, want %d", ep, calls, i+1)
		}
	}
}

func TestAPIGetEndpointsClearPausedPoller(t *testing.T) {
	endpoints := []string{
		"/api/overview",
		"/api/repos/acme/api",
		"/api/repos/acme/api/flows/flow-a",
	}
	for _, ep := range endpoints {
		t.Run(ep, func(t *testing.T) {
			var mu sync.Mutex
			cur := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
			clock := func() time.Time {
				mu.Lock()
				defer mu.Unlock()
				return cur
			}
			advance := func(d time.Duration) {
				mu.Lock()
				cur = cur.Add(d)
				mu.Unlock()
			}
			runner := &blockingFlowRunner{
				hold:    make(chan struct{}),
				started: make(chan struct{}, 1),
			}
			p := poller.New(poller.Config{
				Runner:   runner,
				Login:    "octocat",
				Interval: 60 * time.Second,
				Now:      clock,
				Wait: func(ctx context.Context, d time.Duration) bool {
					advance(d)
					return ctx.Err() == nil
				},
			})
			runCtx, cancelRun := context.WithCancel(context.Background())
			runDone := make(chan struct{})
			go func() {
				defer close(runDone)
				p.Run(runCtx)
			}()
			defer func() {
				cancelRun()
				<-runDone
			}()

			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) && !p.Snapshot().Paused {
				time.Sleep(time.Millisecond)
			}
			if !p.Snapshot().Paused {
				t.Fatal("poller did not enter paused state")
			}

			rec := httptest.NewRecorder()
			Handler(p, testUI).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+ep, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", ep, rec.Code)
			}
			if p.Snapshot().Paused {
				t.Errorf("GET %s left poller paused, want paused=false", ep)
			}
		})
	}
}

func TestEventsWakesPausedPollerAndTracksPresence(t *testing.T) {
	var mu sync.Mutex
	cur := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		mu.Lock()
		cur = cur.Add(d)
		mu.Unlock()
	}
	runner := &blockingFlowRunner{
		hold:    make(chan struct{}),
		started: make(chan struct{}, 1),
	}
	waits := make(chan time.Duration, 32)
	releaseWait := make(chan struct{}, 32)
	p := poller.New(poller.Config{
		Runner:   runner,
		Login:    "octocat",
		Interval: 60 * time.Second,
		Now:      clock,
		Wait: func(ctx context.Context, d time.Duration) bool {
			waits <- d
			select {
			case <-ctx.Done():
				return false
			case <-releaseWait:
				advance(d)
				return true
			}
		},
	})
	runCtx, cancelRun := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		p.Run(runCtx)
	}()
	defer func() {
		cancelRun()
		<-runDone
	}()

	// Drive 5 waits (5 minutes) with no SSE open so the poller pauses.
	for i := 0; i < 5; i++ {
		<-waits
		releaseWait <- struct{}{}
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !p.Snapshot().Paused {
		time.Sleep(time.Millisecond)
	}
	if !p.Snapshot().Paused {
		t.Fatal("poller did not pause after 5 minutes with no SSE stream")
	}

	srv := httptest.NewServer(Handler(p, testUI))
	defer srv.Close()
	sseCtx, cancelSSE := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		cancelSSE()
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read initial SSE event: %v", err)
	}
	var ev snapshot.Event
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
		t.Fatalf("decode initial SSE event: %v", err)
	}
	if ev.Paused {
		t.Errorf("initial SSE event paused = true, want false after connecting")
	}

	// While SSE stays open, advancing 6 more minutes must not pause.
	for i := 0; i < 6; i++ {
		<-waits
		if p.Snapshot().Paused {
			t.Fatalf("poller paused while SSE stream was open at iteration %d", i)
		}
		releaseWait <- struct{}{}
	}

	// Close SSE; the 5-minute countdown restarts from disconnect time.
	cancelSSE()
	_, _ = io.Copy(io.Discard, resp.Body)
	waitsAfterDisconnect := 0
	disconnectDeadline := time.Now().Add(2 * time.Second)
	for waitsAfterDisconnect < 10 && time.Now().Before(disconnectDeadline) {
		if p.Snapshot().Paused {
			break
		}
		select {
		case <-waits:
			waitsAfterDisconnect++
			releaseWait <- struct{}{}
		case <-time.After(5 * time.Millisecond):
		}
	}
	if waitsAfterDisconnect < 5 {
		t.Errorf("waits after SSE disconnect = %d, want at least 5 before pausing", waitsAfterDisconnect)
	}
	if !p.Snapshot().Paused {
		t.Error("poller did not pause 5 minutes after SSE disconnect")
	}
}

func TestManualRefreshEndpoint(t *testing.T) {
	t.Run("202 dispatch for overview, repo, and flow and records activity", func(t *testing.T) {
		tests := []struct {
			query string
			want  string
		}{
			{"?scope=overview", "overview||"},
			{"?scope=repo&repo=acme%2Fapi", "repo|acme/api|"},
			{"?scope=flow&repo=acme%2Fapi&slug=alpha", "flow|acme/api|alpha"},
		}
		for _, tt := range tests {
			var gotCall string
			activity := 0
			src := staticSource{
				snap:          snapshot.Snapshot{State: snapshot.StateReady},
				manualCall:    &gotCall,
				activityCount: &activity,
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/refresh"+tt.query, nil)
			Handler(src, testUI).ServeHTTP(rec, req)
			if rec.Code != http.StatusAccepted {
				t.Errorf("POST /api/refresh%s status = %d, want 202", tt.query, rec.Code)
			}
			if gotCall != tt.want {
				t.Errorf("POST /api/refresh%s call = %q, want %q", tt.query, gotCall, tt.want)
			}
			if activity != 1 {
				t.Errorf("POST /api/refresh%s activity = %d, want 1", tt.query, activity)
			}
		}
	})

	t.Run("400 for invalid scope or missing/malformed repo or slug", func(t *testing.T) {
		queries := []string{
			"",
			"?scope=unknown",
			"?scope=repo",
			"?scope=repo&repo=acme",
			"?scope=repo&repo=/api",
			"?scope=repo&repo=acme/",
			"?scope=repo&repo=acme/api/extra",
			"?scope=flow",
			"?scope=flow&repo=acme/api",
			"?scope=flow&repo=acme&slug=alpha",
			"?scope=flow&repo=acme/api&slug=",
		}
		for _, q := range queries {
			activity := 0
			src := staticSource{
				snap:          snapshot.Snapshot{State: snapshot.StateReady},
				activityCount: &activity,
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/refresh"+q, nil)
			Handler(src, testUI).ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("POST /api/refresh%s status = %d, want 400", q, rec.Code)
			}
			if activity != 1 {
				t.Errorf("POST /api/refresh%s activity = %d, want 1", q, activity)
			}
		}
	})

	t.Run("404 when target is unknown while ready", func(t *testing.T) {
		res := snapshot.RefreshResult{Found: false}
		src := staticSource{
			snap:         snapshot.Snapshot{State: snapshot.StateReady},
			manualResult: &res,
		}
		for _, q := range []string{"?scope=repo&repo=acme/missing", "?scope=flow&repo=acme/api&slug=missing"} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/refresh"+q, nil)
			Handler(src, testUI).ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Errorf("POST /api/refresh%s status = %d, want 404", q, rec.Code)
			}
		}
	})

	t.Run("429 with integer Retry-After and JSON retryAt when rate-limited", func(t *testing.T) {
		retryAt := time.Now().UTC().Add(30 * time.Second).Truncate(time.Second)
		res := snapshot.RefreshResult{Found: true, RateLimited: true, RetryAt: retryAt}
		src := staticSource{
			snap:         snapshot.Snapshot{State: snapshot.StateReady},
			manualResult: &res,
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/refresh?scope=overview", nil)
		Handler(src, testUI).ServeHTTP(rec, req)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want 429", rec.Code)
		}
		retryAfterHeader := rec.Header().Get("Retry-After")
		secs, err := strconv.Atoi(retryAfterHeader)
		if err != nil || secs < 1 || secs > 31 {
			t.Errorf("Retry-After = %q, want integer in [1, 31]", retryAfterHeader)
		}
		var body struct {
			RetryAt string `json:"retryAt"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode 429 body: %v", err)
		}
		if body.RetryAt != retryAt.Format(time.RFC3339) {
			t.Errorf("retryAt = %q, want %q", body.RetryAt, retryAt.Format(time.RFC3339))
		}
	})

	t.Run("403 on cross-site POST", func(t *testing.T) {
		src := staticSource{snap: snapshot.Snapshot{State: snapshot.StateReady}}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/refresh?scope=overview", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		Handler(src, testUI).ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("cross-site POST /api/refresh status = %d, want 403", rec.Code)
		}
	})
}
