package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"

	"github.com/tbxark/proxyforge/internal/configs"
	"github.com/tbxark/proxyforge/internal/issue"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/store"
)

func (s *server) getConfigs(w http.ResponseWriter, r *http.Request) {
	revision := store.Revision(s.ConfigsPath)
	set, err := store.ReadConfigs(s.ConfigsPath)
	if err != nil {
		// A half-edited file must not be replaced by the UI; report it and let the user fix the JSON.
		send(w, http.StatusUnprocessableEntity, map[string]any{"path": s.ConfigsPath, "revision": revision, "error": err.Error()})
		return
	}
	send(w, http.StatusOK, map[string]any{"path": s.ConfigsPath, "revision": revision, "state": set})
}

func (s *server) putConfigs(w http.ResponseWriter, r *http.Request) {
	body, ok := readJSON(w, r)
	if !ok {
		return
	}
	var req struct {
		State        json.RawMessage `json:"state"`
		BaseRevision string          `json:"baseRevision"`
		AllowEmpty   bool            `json:"allowEmpty"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	if current := store.Revision(s.ConfigsPath); req.BaseRevision != current {
		s.mu.Unlock()
		send(w, http.StatusConflict, map[string]any{"error": "the file changed on disk", "revision": current})
		return
	}
	set, err := configs.ParseConfigs(req.State)
	if err != nil {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, err)
		return
	}
	// The file holds every template and link: a page that lost its state must not replace them with nothing.
	if current, err := store.ReadConfigs(s.ConfigsPath); err == nil && len(set.Templates) == 0 && len(set.Nodes) == 0 && (len(current.Templates) > 0 || len(current.Nodes) > 0) && !req.AllowEmpty {
		s.mu.Unlock()
		send(w, http.StatusUnprocessableEntity, map[string]any{"error": "refusing to replace a configs file that has content with an empty one"})
		return
	}
	if err := store.WriteConfigs(s.ConfigsPath, set); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	rev := store.Revision(s.ConfigsPath)
	s.mu.Unlock()
	send(w, http.StatusOK, map[string]any{"revision": rev})
}

// parseConfigs normalises a configs file the user picked (import): defaults filled, unknown fields dropped.
func (s *server) parseConfigs(w http.ResponseWriter, r *http.Request) {
	body, ok := readDocument(w, r, true)
	if !ok {
		return
	}
	set, err := configs.ParseConfigs(body)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	send(w, http.StatusOK, set)
}

// configsRequest is the set the UI is editing right now (not yet saved), and what to do with it.
type configsRequest struct {
	State json.RawMessage `json:"state"`
	// Only names the configs to render (by name or node id); empty renders all.
	Only []string `json:"only"`
	// Template names the template to render with its defaults (preview only).
	Template string `json:"template"`
	// Refresh fetches the links again instead of using what was kept.
	Refresh bool `json:"refresh"`
}

// configsReply is a render: what went wrong, the files, where they would be written, and where each link came from.
type configsReply struct {
	Issues  []issue.Issue          `json:"issues"`
	Outputs []configs.ConfigOutput `json:"outputs"`
	Dir     string                 `json:"dir"`
	Fetched []configs.Fetched      `json:"fetched"`
}

func (s *server) render(w http.ResponseWriter, r *http.Request, plan func(*configs.ConfigSet, configsRequest) *configs.ConfigPlan) (*configsReply, bool) {
	body, ok := readJSON(w, r)
	if !ok {
		return nil, false
	}
	var req configsRequest
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return nil, false
	}
	set, err := configs.ParseConfigs(req.State)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return nil, false
	}
	dir, err := store.ConfigsDir(set, filepath.Dir(s.ConfigsPath))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return nil, false
	}
	p := plan(set, req)
	mode := ops.FetchAuto
	if req.Refresh {
		mode = ops.FetchRefresh
	}
	got := s.Fetcher.Fetch(r.Context(), p.URLs, mode)
	result := p.Render(got)
	reply := &configsReply{Issues: result.Issues, Outputs: result.Outputs, Dir: dir, Fetched: []configs.Fetched{}}
	for _, url := range p.URLs {
		reply.Fetched = append(reply.Fetched, got[url])
	}
	return reply, true
}

func planAll(set *configs.ConfigSet, req configsRequest) *configs.ConfigPlan {
	return configs.PlanConfigs(set, req.Only)
}

// compileConfigs renders the configs for the preview: the set as edited, the links as kept (or fetched again).
func (s *server) compileConfigs(w http.ResponseWriter, r *http.Request) {
	if reply, ok := s.render(w, r, planAll); ok {
		send(w, http.StatusOK, reply)
	}
}

// previewTemplate renders one template with its defaults, before anything is wired.
func (s *server) previewTemplate(w http.ResponseWriter, r *http.Request) {
	reply, ok := s.render(w, r, func(set *configs.ConfigSet, req configsRequest) *configs.ConfigPlan {
		return configs.PlanTemplate(set, req.Template)
	})
	if ok {
		send(w, http.StatusOK, reply)
	}
}

// writeConfigs renders the configs and puts them in the output directory: an explicit "write now". Nothing is
// written when anything failed to render.
func (s *server) writeConfigs(w http.ResponseWriter, r *http.Request) {
	reply, ok := s.render(w, r, planAll)
	if !ok {
		return
	}
	if issue.HasErrors(reply.Issues) || slices.ContainsFunc(reply.Outputs, func(o configs.ConfigOutput) bool { return o.Error != "" }) {
		send(w, http.StatusUnprocessableEntity, map[string]any{"error": "some configs have problems; fix them first", "issues": reply.Issues, "outputs": reply.Outputs})
		return
	}
	written, err := store.WriteConfigOutputs(reply.Outputs, reply.Dir)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrRender) {
			status = http.StatusUnprocessableEntity
		}
		fail(w, status, err)
		return
	}
	send(w, http.StatusOK, map[string]any{"written": written})
}
