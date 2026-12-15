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

func TestOverviewPendingBeforeFirstPoll(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(snapshot.Pending{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview", nil))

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
	Handler(snapshot.Pending{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/snapshot", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

type staticSource struct {
	snap snapshot.Snapshot
}

func (s staticSource) Snapshot() snapshot.Snapshot { return s.snap }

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
	Handler(src).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview", nil))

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
