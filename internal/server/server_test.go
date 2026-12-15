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
