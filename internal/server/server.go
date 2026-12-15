package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"

	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/web"
)

// Listen binds the loopback interface on a free port.
func Listen() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

// Source supplies the snapshot and refreshes one repository's flows when a request for it arrives.
type Source interface {
	snapshot.Source
	RefreshRepo(ctx context.Context, repo string) bool
}

// Handler serves the embedded page at each level, and the overview and repo data endpoints.
func Handler(src Source) http.Handler {
	mux := http.NewServeMux()
	page := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(web.Page)
	}
	mux.HandleFunc("GET /{$}", page)
	mux.HandleFunc("GET /repos/{owner}/{repo}", page)
	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(snapshot.BuildOverview(src.Snapshot()))
	})
	mux.HandleFunc("GET /api/repos/{owner}/{repo}", func(w http.ResponseWriter, r *http.Request) {
		repo := r.PathValue("owner") + "/" + r.PathValue("repo")
		known := src.RefreshRepo(r.Context(), repo)
		s := src.Snapshot()
		if s.State == snapshot.StateReady && !known {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(snapshot.BuildRepo(repo, s.Flows, s))
	})
	return mux
}

// BrowserCommand returns the command that opens url in the default browser on goos.
func BrowserCommand(goos, url string) (string, []string, error) {
	switch goos {
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}, nil
	case "darwin":
		return "open", []string{url}, nil
	case "linux":
		return "xdg-open", []string{url}, nil
	}
	return "", nil, fmt.Errorf("no browser command for %s", goos)
}

// OpenBrowser starts the default browser at url without waiting for it to exit.
func OpenBrowser(url string) error {
	name, args, err := BrowserCommand(runtime.GOOS, url)
	if err != nil {
		return err
	}
	return exec.Command(name, args...).Start()
}
