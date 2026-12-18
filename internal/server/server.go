package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os/exec"
	"path"
	"runtime"

	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
	"github.com/awhipp/gh-ship-it-viz/internal/web"
)

// Listen binds the loopback interface on a free port.
func Listen() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

// Source supplies the snapshot and refreshes the flows of one repository or one flow when a request for it arrives.
type Source interface {
	snapshot.Source
	RefreshRepo(ctx context.Context, repo string) bool
	RefreshFlow(ctx context.Context, repo, slug string) bool
}

// unbuiltPage is served until the web app is built into the embedded directory.
const unbuiltPage = `<!doctype html><meta charset="utf-8"><title>gh-ship-it-viz</title><p>The web UI is not built. Run <code>npm --prefix web run build</code> and rebuild the binary.</p>`

// Handler serves the app shell at each level, the hashed assets, and the overview, repo, and flow data endpoints.
func Handler(src Source, ui fs.FS) http.Handler {
	mux := http.NewServeMux()
	shell := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		body, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			body = []byte(unbuiltPage)
		}
		w.Write(body)
	}
	mux.HandleFunc("GET /{$}", shell)
	mux.HandleFunc("GET /repos/{owner}/{repo}", shell)
	mux.HandleFunc("GET /repos/{owner}/{repo}/flows/{slug}", shell)
	mux.HandleFunc("GET /assets/{file...}", func(w http.ResponseWriter, r *http.Request) {
		name := "assets/" + r.PathValue("file")
		body, err := fs.ReadFile(ui, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Write(body)
	})
	mux.HandleFunc("GET /vendor/dagre/{file}", func(w http.ResponseWriter, r *http.Request) {
		// Only the browser build is served; the LICENSE and legal notice stay embedded.
		file := r.PathValue("file")
		if file != "dagre.min.js" {
			http.NotFound(w, r)
			return
		}
		body, err := fs.ReadFile(web.Vendor, "vendor/dagre/"+file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(body)
	})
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
	mux.HandleFunc("GET /api/repos/{owner}/{repo}/flows/{slug}", func(w http.ResponseWriter, r *http.Request) {
		repo := r.PathValue("owner") + "/" + r.PathValue("repo")
		slug := r.PathValue("slug")
		known := src.RefreshFlow(r.Context(), repo, slug)
		s := src.Snapshot()
		if s.State == snapshot.StateReady && !known {
			http.NotFound(w, r)
			return
		}
		f := snapshot.Flow{Repository: repo, Slug: slug}
		for _, candidate := range s.Flows {
			if candidate.Repository == repo && candidate.Slug == slug {
				f = candidate
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(snapshot.BuildFlow(f, s))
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
