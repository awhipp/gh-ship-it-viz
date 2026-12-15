package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

func TestRootServesEmbeddedPage(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(snapshot.Pending{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	if rec.Body.String() != string(web.Page) {
		t.Errorf("body does not match the embedded page")
	}
	if !strings.Contains(rec.Body.String(), "Loading") {
		t.Errorf("page has no loading state")
	}
}

func TestSnapshotPendingBeforeFirstPoll(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(snapshot.Pending{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/snapshot", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var got snapshot.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.State != snapshot.StatePending {
		t.Errorf("state = %q, want %q", got.State, snapshot.StatePending)
	}
}

type staticSource struct {
	snap snapshot.Snapshot
}

func (s staticSource) Snapshot() snapshot.Snapshot { return s.snap }

func TestSnapshotReadyEncodesFlowFields(t *testing.T) {
	mergedStage := "Merged/Closed"
	src := staticSource{snap: snapshot.Snapshot{
		State:        snapshot.StateReady,
		Owners:       []string{"acme"},
		Repositories: []string{"acme/api"},
		Warnings:     []string{},
		Flows: []snapshot.Flow{
			{
				Key:        "acme/api/flow-a",
				Repository: "acme/api",
				Slug:       "flow-a",
				Stage:      nil,
				Badges:     []snapshot.Badge{},
				Branch:     "feat/flow-a",
				Artifacts: []snapshot.Artifact{
					{Number: 1, Title: "[flow-a] Map", URL: "https://github.com/acme/api/issues/1", State: "OPEN", Kind: snapshot.KindMap, Labels: []string{"ship-it:map"}},
					{
						Number: 8, Title: "[flow-a] Ticket: endpoint", URL: "https://github.com/acme/api/issues/8", State: "OPEN", Kind: snapshot.KindTicket, Labels: []string{"ship-it:ticket"},
						Blockers: []snapshot.Blocker{
							{Number: 5, Title: "Shared schema", URL: "https://github.com/otherorg/shared/issues/5", State: "CLOSED"},
						},
						Frontier: true,
					},
				},
				TicketCounts:    &snapshot.TicketCounts{Closed: 1, Open: 2, OpenValidated: 1},
				PullRequest:     &snapshot.PullRequest{Number: 9, State: "OPEN", URL: "https://github.com/acme/api/pull/9", Stale: true},
				SpecStateReason: "COMPLETED",
				ReadError:       "",
			},
			{
				Key:             "acme/api/flow-b",
				Repository:      "acme/api",
				Slug:            "flow-b",
				Stage:           &mergedStage,
				Badges:          []snapshot.Badge{{Text: "open PR", URL: "https://github.com/acme/api/pull/10"}},
				Branch:          "feat/flow-b",
				Artifacts:       []snapshot.Artifact{},
				SpecStateReason: "COMPLETED",
			},
		},
	}}

	rec := httptest.NewRecorder()
	Handler(src).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/snapshot", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw: %v", err)
	}
	flows, ok := raw["flows"].([]any)
	if !ok || len(flows) != 2 {
		t.Fatalf("flows = %v, want 2 flows", raw["flows"])
	}
	f, ok := flows[0].(map[string]any)
	if !ok {
		t.Fatalf("flow[0] type = %T, want object", flows[0])
	}
	for _, field := range []string{"key", "repository", "slug", "stage", "badges", "branch", "artifacts", "ticketCounts", "pullRequest", "specStateReason", "readError"} {
		if _, exists := f[field]; !exists {
			t.Errorf("flow JSON missing field %q", field)
		}
	}
	if f["stage"] != nil {
		t.Errorf("flow 0 stage = %v, want null", f["stage"])
	}
	artifacts, ok := f["artifacts"].([]any)
	if !ok || len(artifacts) != 2 {
		t.Fatalf("artifacts = %v, want 2", f["artifacts"])
	}
	ticket, ok := artifacts[1].(map[string]any)
	if !ok {
		t.Fatalf("artifacts[1] type = %T, want object", artifacts[1])
	}
	if ticket["frontier"] != true {
		t.Errorf("ticket frontier = %v, want true", ticket["frontier"])
	}
	blockers, ok := ticket["blockers"].([]any)
	if !ok || len(blockers) != 1 {
		t.Fatalf("ticket blockers = %v, want 1 blocker", ticket["blockers"])
	}
	blk, ok := blockers[0].(map[string]any)
	if !ok {
		t.Fatalf("blocker[0] type = %T, want object", blockers[0])
	}
	for _, field := range []string{"number", "title", "url", "state"} {
		if _, exists := blk[field]; !exists {
			t.Errorf("blocker JSON missing field %q", field)
		}
	}
	if blk["url"] != "https://github.com/otherorg/shared/issues/5" {
		t.Errorf("blocker url = %v, want cross-repo URL", blk["url"])
	}

	f1, ok := flows[1].(map[string]any)
	if !ok {
		t.Fatalf("flow[1] type = %T, want object", flows[1])
	}
	if f1["stage"] != "Merged/Closed" {
		t.Errorf("flow 1 stage = %v, want Merged/Closed", f1["stage"])
	}
	if f1["specStateReason"] != "COMPLETED" {
		t.Errorf("flow 1 specStateReason = %v, want COMPLETED", f1["specStateReason"])
	}
	badges, ok := f1["badges"].([]any)
	if !ok || len(badges) != 1 {
		t.Fatalf("flow 1 badges = %v, want 1 badge", f1["badges"])
	}
	b0, ok := badges[0].(map[string]any)
	if !ok || b0["text"] != "open PR" || b0["url"] != "https://github.com/acme/api/pull/10" {
		t.Errorf("flow 1 badge[0] = %v, want open PR with PR URL", badges[0])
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
