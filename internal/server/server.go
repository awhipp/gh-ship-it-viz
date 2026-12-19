package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

// sseHeartbeatInterval is how long an idle event stream waits before sending a keepalive comment.
var sseHeartbeatInterval = 25 * time.Second

// Listen binds the loopback interface on a free port.
func Listen() (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

// Source supplies the snapshot, subscribes to version updates, records client activity, and refreshes the flows of one repository or one flow when a request for it arrives.
type Source interface {
	snapshot.Source
	RefreshRepo(ctx context.Context, repo string) bool
	RefreshFlow(ctx context.Context, repo, slug string) bool
	ManualRefresh(scope, repo, slug string) snapshot.RefreshResult
	Subscribe() (<-chan snapshot.Event, func())
	RecordActivity()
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
	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		src.RecordActivity()
		writeJSONWithETag(w, r, snapshot.BuildOverview(src.Snapshot()))
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		ch, unsubscribe := src.Subscribe()
		defer unsubscribe()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		initial := snapshot.EventOf(src.Snapshot())
		if !writeSSEEvent(w, flusher, initial) {
			return
		}
		lastVersion := initial.Version

		timer := time.NewTimer(sseHeartbeatInterval)
		defer timer.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if ev.Version == lastVersion {
					continue
				}
				if !writeSSEEvent(w, flusher, ev) {
					return
				}
				lastVersion = ev.Version
				resetTimer(timer, sseHeartbeatInterval)
			case <-timer.C:
				if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
				timer.Reset(sseHeartbeatInterval)
			}
		}
	})
	mux.HandleFunc("GET /api/repos/{owner}/{repo}", func(w http.ResponseWriter, r *http.Request) {
		src.RecordActivity()
		repo := r.PathValue("owner") + "/" + r.PathValue("repo")
		known := src.RefreshRepo(r.Context(), repo)
		s := src.Snapshot()
		if s.State == snapshot.StateReady && !known {
			http.NotFound(w, r)
			return
		}
		writeJSONWithETag(w, r, snapshot.BuildRepo(repo, s.Flows, s))
	})
	mux.HandleFunc("GET /api/repos/{owner}/{repo}/flows/{slug}", func(w http.ResponseWriter, r *http.Request) {
		src.RecordActivity()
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
		writeJSONWithETag(w, r, snapshot.BuildFlow(f, s))
	})
	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		src.RecordActivity()
		q := r.URL.Query()
		scope := q.Get("scope")
		repo := q.Get("repo")
		slug := q.Get("slug")
		switch scope {
		case "overview":
			repo = ""
			slug = ""
		case "repo":
			if !validRepoParam(repo) {
				http.Error(w, "invalid repo parameter", http.StatusBadRequest)
				return
			}
			slug = ""
		case "flow":
			if !validRepoParam(repo) || slug == "" {
				http.Error(w, "invalid repo or slug parameter", http.StatusBadRequest)
				return
			}
		default:
			http.Error(w, "invalid scope parameter", http.StatusBadRequest)
			return
		}
		res := src.ManualRefresh(scope, repo, slug)
		if !res.Found {
			http.NotFound(w, r)
			return
		}
		if res.RateLimited {
			secs := int(math.Ceil(time.Until(res.RetryAt).Seconds()))
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(struct {
				RetryAt string `json:"retryAt"`
			}{RetryAt: res.RetryAt.UTC().Format(time.RFC3339)})
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	return securityMiddleware(mux)
}

func validRepoParam(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && owner != "" && name != "" && !strings.Contains(name, "/")
}

func securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port := splitHostPortOrHost(r.Host)
		if !isLoopbackHost(host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			if _, ok := r.Header["Sec-Fetch-Site"]; ok {
				sfs := r.Header.Get("Sec-Fetch-Site")
				if sfs != "same-origin" && sfs != "none" {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			}
			if _, ok := r.Header["Origin"]; ok {
				u, err := url.Parse(r.Header.Get("Origin"))
				if err != nil || !strings.EqualFold(u.Scheme, "http") {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
				originPort := u.Port()
				if originPort == "" {
					originPort = "80"
				}
				reqPort := port
				if reqPort == "" {
					reqPort = "80"
				}
				if !strings.EqualFold(u.Hostname(), host) || originPort != reqPort {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func splitHostPortOrHost(raw string) (host, port string) {
	if h, p, err := net.SplitHostPort(raw); err == nil {
		return h, p
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		return raw[1 : len(raw)-1], ""
	}
	return raw, ""
}

func isLoopbackHost(host string) bool {
	if host == "" {
		return false
	}
	return host == "127.0.0.1" || host == "::1" || strings.EqualFold(host, "localhost")
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, ev snapshot.Event) bool {
	body, err := json.Marshal(ev)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", body); err != nil {
		return false
	}
	flusher.Flush()
	return true
}

func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

func writeJSONWithETag(w http.ResponseWriter, r *http.Request, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(body)
	etag := fmt.Sprintf("\"%x\"", sum)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", etag)
	if ifNoneMatchMatches(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func ifNoneMatchMatches(values []string, etag string) bool {
	for _, value := range values {
		for _, token := range strings.Split(value, ",") {
			if strings.TrimSpace(token) == etag {
				return true
			}
		}
	}
	return false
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
