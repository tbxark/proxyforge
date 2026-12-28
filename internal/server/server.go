// Package server is the HTTP side: the JSON API the web UI talks to, and the embedded UI itself.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tbxark/proxyforge/internal/configfile"
	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/issue"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/probe"
	"github.com/tbxark/proxyforge/internal/store"
)

const maxBody = 5 << 20

var loopback = regexp.MustCompile(`^(localhost|127\.0\.0\.1|\[::1\])(:\d+)?$`)

// Options configures the server.
type Options struct {
	// StatePath is the graph file the UI edits and jobs deploy from.
	StatePath string
	// ConfigsPath is the configs file (templates and the canvas that fills them); empty searches next to StatePath.
	ConfigsPath string
	// Fetcher gets the subscription links of the configs; nil keeps answers in cache/ next to StatePath.
	Fetcher *ops.Fetcher
	// UI is the built web app (index.html at its root); nil when the UI is served by Vite instead.
	UI fs.FS
	// AllowedHosts are extra Host header values to accept (when deliberately bound to a non-loopback address).
	AllowedHosts []string
	// Deps is how jobs reach servers and probe nodes.
	Deps ops.Deps
	Jobs *ops.JobManager
	// BaseContext cancels server-created jobs on graceful shutdown when Jobs is nil.
	BaseContext context.Context
	// PollInterval is how often the graph file is checked for edits made elsewhere.
	PollInterval time.Duration
}

// DefaultDeps uses real ssh and probes nodes with the embedded sing-box.
func DefaultDeps() ops.Deps {
	return ops.Deps{
		RemoteFor: ops.SSH,
		Probe: func(ctx context.Context, nodes []graph.ClientNode) ([]probe.Result, error) {
			return probe.Run(ctx, nodes, probe.Options{})
		},
	}
}

type server struct {
	Options
	mu sync.Mutex
}

// New returns the handler for /api/ and the UI.
func New(o Options) http.Handler {
	if o.Jobs == nil {
		o.Jobs = ops.NewJobManagerContext(o.BaseContext)
	}
	if o.Deps.RemoteFor == nil {
		o.Deps = DefaultDeps()
	}
	if o.PollInterval == 0 {
		o.PollInterval = 500 * time.Millisecond
	}
	home := filepath.Dir(o.StatePath)
	if o.ConfigsPath == "" {
		o.ConfigsPath = store.ConfigsPath(home)
	}
	if o.Fetcher == nil {
		o.Fetcher = &ops.Fetcher{Dir: store.CacheDir(home)}
	}
	s := &server{Options: o}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.getState)
	mux.HandleFunc("PUT /api/state", s.putState)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("POST /api/compile", s.compile)
	mux.HandleFunc("POST /api/parse", s.parse)
	mux.HandleFunc("POST /api/export/yaml", exportYAML)
	mux.HandleFunc("POST /api/write", s.writeFiles)
	mux.HandleFunc("POST /api/generate", s.generate)
	mux.HandleFunc("GET /api/secret", s.secret)
	mux.HandleFunc("GET /api/configs", s.getConfigs)
	mux.HandleFunc("PUT /api/configs", s.putConfigs)
	mux.HandleFunc("GET /api/configs/events", s.configsEvents)
	mux.HandleFunc("POST /api/configs/parse", s.parseConfigs)
	mux.HandleFunc("POST /api/configs/compile", s.compileConfigs)
	mux.HandleFunc("POST /api/configs/preview", s.previewTemplate)
	mux.HandleFunc("POST /api/configs/write", s.writeConfigs)
	mux.HandleFunc("GET /api/jobs", s.listJobs)
	mux.HandleFunc("POST /api/jobs", s.startJob)
	mux.HandleFunc("GET /api/jobs/{id}", s.getJob)
	mux.HandleFunc("GET /api/jobs/{id}/events", s.jobEvents)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { send(w, 404, map[string]any{"error": "not found"}) })
	mux.HandleFunc("/", s.static)
	return s.guard(mux)
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, status int, err error) {
	send(w, status, map[string]any{"error": err.Error()})
}

// guard protects /api/: the state file holds passwords and the API rewrites it and runs ssh, so besides binding to
// loopback it rejects foreign Host headers (DNS rebinding) and cross-origin requests.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			allowed := loopback.MatchString(r.Host)
			for _, h := range s.AllowedHosts {
				allowed = allowed || h == r.Host
			}
			if origin := r.Header.Get("Origin"); !allowed || (origin != "" && origin != "http://"+r.Host) {
				send(w, http.StatusForbidden, map[string]any{"error": "forbidden host or origin"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// rejectInvalid answers a request that needs a valid graph, listing what is wrong with it.
func rejectInvalid(w http.ResponseWriter, result *graph.CompileResult) {
	var errs []issue.Issue
	for _, i := range result.Issues {
		if i.Level == "error" {
			errs = append(errs, i)
		}
	}
	send(w, http.StatusUnprocessableEntity, map[string]any{"error": "the graph has errors; fix them first", "issues": errs})
}

func readJSON(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	return readDocument(w, r, false)
}

// Only import endpoints accept YAML. State changes still require JSON.
func readDocument(w http.ResponseWriter, r *http.Request, allowYAML bool) ([]byte, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	isYAML := allowYAML && mediaType == "application/yaml"
	if err != nil || (mediaType != "application/json" && !isYAML) {
		send(w, http.StatusUnsupportedMediaType, map[string]any{"error": "content-type must be application/json"})
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("request body too large or unreadable"))
		return nil, false
	}
	if isYAML {
		body, err = configfile.DecodeYAML(body)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return nil, false
		}
	}
	return body, true
}

// Convert the current canvas, including edits that have not yet reached disk.
func exportYAML(w http.ResponseWriter, r *http.Request) {
	body, ok := readJSON(w, r)
	if !ok {
		return
	}
	if !json.Valid(body) {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid JSON"))
		return
	}
	data, err := configfile.EncodeYAML(body)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	send(w, http.StatusOK, map[string]string{"text": string(data)})
}

func (s *server) getState(w http.ResponseWriter, r *http.Request) {
	revision := store.Revision(s.StatePath)
	g, err := store.ReadOrEmpty(s.StatePath)
	if err != nil {
		// A half-edited file must not be replaced by the UI; report it and let the user fix the JSON.
		send(w, http.StatusUnprocessableEntity, map[string]any{"path": s.StatePath, "revision": revision, "error": err.Error()})
		return
	}
	send(w, http.StatusOK, map[string]any{"path": s.StatePath, "revision": revision, "state": g})
}

func (s *server) putState(w http.ResponseWriter, r *http.Request) {
	body, ok := readJSON(w, r)
	if !ok {
		return
	}
	var req struct {
		State        json.RawMessage `json:"state"`
		BaseRevision string          `json:"baseRevision"`
		// AllowEmpty lets an empty graph replace a non-empty one; only an explicit "clear the canvas" sets it.
		AllowEmpty bool `json:"allowEmpty"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	if current := store.Revision(s.StatePath); req.BaseRevision != current {
		s.mu.Unlock()
		send(w, http.StatusConflict, map[string]any{"error": "the file changed on disk", "revision": current})
		return
	}
	g, err := graph.ParseGraph(req.State)
	if err != nil {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, err)
		return
	}
	// The file holds the user's whole configuration, so an accident (a page that lost its state) must not be able to
	// replace it with nothing.
	if current, err := store.ReadOrEmpty(s.StatePath); err == nil && len(g.Nodes) == 0 && len(current.Nodes) > 0 && !req.AllowEmpty {
		s.mu.Unlock()
		send(w, http.StatusUnprocessableEntity, map[string]any{"error": "refusing to replace a graph that has nodes with an empty one (use \"clear canvas\" to do that on purpose)"})
		return
	}
	if err := store.Write(s.StatePath, g); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply := map[string]any{"revision": store.Revision(s.StatePath)}
	// Output nodes that asked for it are rewritten whenever a valid graph is saved.
	if written, err := s.autoWrite(g); err != nil {
		reply["writeError"] = err.Error()
	} else if len(written) > 0 {
		reply["written"] = written
	}
	s.mu.Unlock()
	send(w, http.StatusOK, reply)
}

// autoWrite writes the files of the output nodes with `autoWrite` on; an invalid graph writes nothing.
func (s *server) autoWrite(g *graph.Graph) ([]store.Written, error) {
	auto := map[string]bool{}
	for _, n := range g.Nodes {
		switch d := n.Data.(type) {
		case *graph.ServerData:
			auto[n.ID] = d.AutoWrite && d.Dir != ""
		case *graph.SubscriptionData:
			auto[n.ID] = d.AutoWrite && d.Dir != ""
		case *graph.ProxyData:
			auto[n.ID] = d.AutoWrite && d.Dir != ""
		}
	}
	result := graph.Compile(g)
	if result.HasErrors() {
		return nil, nil
	}
	return store.WriteOutputs(result, filepath.Dir(s.StatePath), func(id string) bool { return auto[id] })
}

// writeFiles writes the files of the given output nodes (all with a directory when none are named) for the graph the
// UI is showing, saved or not: an explicit "write now".
func (s *server) writeFiles(w http.ResponseWriter, r *http.Request) {
	body, ok := readJSON(w, r)
	if !ok {
		return
	}
	var req struct {
		Graph   json.RawMessage `json:"graph"`
		NodeIDs []string        `json:"nodeIds"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	g, err := graph.ParseGraph(req.Graph)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	result := graph.Compile(g)
	if result.HasErrors() {
		rejectInvalid(w, result)
		return
	}
	var want func(string) bool
	if len(req.NodeIDs) > 0 {
		want = func(id string) bool { return slices.Contains(req.NodeIDs, id) }
	}
	written, err := store.WriteOutputs(result, filepath.Dir(s.StatePath), want)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	send(w, http.StatusOK, map[string]any{"written": written})
}

// generate writes every generated file (server configs and client subscriptions) to one directory, like the command
// `proxygen generate --out`, for the graph the UI is showing, saved or not. Without a directory it is ~/.config/proxygen/out.
func (s *server) generate(w http.ResponseWriter, r *http.Request) {
	body, ok := readJSON(w, r)
	if !ok {
		return
	}
	var req struct {
		Graph json.RawMessage `json:"graph"`
		Dir   string          `json:"dir"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	g, err := graph.ParseGraph(req.Graph)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	result := graph.Compile(g)
	if result.HasErrors() {
		rejectInvalid(w, result)
		return
	}
	home := filepath.Dir(s.StatePath)
	dir := store.OutDir(home)
	if req.Dir != "" {
		if dir, err = store.ResolveDir(req.Dir, home); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	written, err := store.WriteFiles(result.Files, dir)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	send(w, http.StatusOK, map[string]any{"dir": dir, "written": written})
}

func sseStart(w http.ResponseWriter) (flush func()) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	return func() { _ = rc.Flush() }
}

// events tells the UI when the graph file changes on disk (an editor, git, the CLI).
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	s.watchFile(w, r, s.StatePath)
}

// configsEvents tells the UI when the configs file changes on disk.
func (s *server) configsEvents(w http.ResponseWriter, r *http.Request) {
	s.watchFile(w, r, s.ConfigsPath)
}

// watchFile streams revision updates for path over SSE. Polling the revision keeps this independent of how editors
// save: many replace the file by renaming, which would orphan a file watcher.
func (s *server) watchFile(w http.ResponseWriter, r *http.Request, path string) {
	flush := sseStart(w)
	last := store.Revision(path)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", last)
	flush()
	tick := time.NewTicker(s.PollInterval)
	defer tick.Stop()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if now := store.Revision(path); now != last {
				last = now
				_, _ = fmt.Fprintf(w, "data: %s\n\n", now)
				flush()
			}
		case <-ping.C:
			_, _ = io.WriteString(w, ": ping\n\n")
			flush()
		}
	}
}

// compile renders a graph the UI is editing right now (not yet saved) so it can show issues, files and counts live.
func (s *server) compile(w http.ResponseWriter, r *http.Request) {
	body, ok := readJSON(w, r)
	if !ok {
		return
	}
	g, err := graph.ParseGraph(body)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	send(w, http.StatusOK, graph.Compile(g))
}

// parse normalises a graph file the user picked (import): defaults filled, unknown fields dropped.
func (s *server) parse(w http.ResponseWriter, r *http.Request) {
	body, ok := readDocument(w, r, true)
	if !ok {
		return
	}
	g, err := graph.ParseGraph(body)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	send(w, http.StatusOK, g)
}

// secret makes a random credential for the node form: a UUID (kind=uuid) or a shadowsocks key (kind=<cipher>).
func (s *server) secret(w http.ResponseWriter, r *http.Request) {
	value, err := graph.NewSecret(r.URL.Query().Get("kind"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	send(w, http.StatusOK, map[string]string{"value": value})
}

func (s *server) static(w http.ResponseWriter, r *http.Request) {
	if s.UI == nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "The web UI is not built into this binary.\nDevelopment: run \"make dev\" and open the Vite address.\nProduction: run \"make install\".\n")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	if info, err := fs.Stat(s.UI, name); err != nil || info.IsDir() {
		name = "index.html" // single-page app: unknown paths show the app
	}
	http.ServeFileFS(w, r, s.UI, name)
}

// ErrClosed is what Serve returns after a graceful shutdown.
var ErrClosed = http.ErrServerClosed

// Listen wraps the handler in an http.Server with sane timeouts for a local app (no write timeout: event streams stay open).
func Listen(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
}
