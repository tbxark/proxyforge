package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/store"
)

func (s *server) listJobs(w http.ResponseWriter, r *http.Request) {
	jobs := s.Jobs.List()
	out := make([]map[string]any, len(jobs))
	for i, j := range jobs {
		out[i] = map[string]any{"id": j.ID, "kind": j.Kind, "status": j.Status, "startedAt": j.StartedAt}
		if j.FinishedAt != 0 {
			out[i]["finishedAt"] = j.FinishedAt
		}
	}
	send(w, http.StatusOK, out)
}

func (s *server) startJob(w http.ResponseWriter, r *http.Request) {
	body, ok := readJSON(w, r)
	if !ok {
		return
	}
	var req struct {
		Kind    ops.JobKind    `json:"kind"`
		Options ops.JobOptions `json:"options"`
		// SudoPassword is used for this job only; it is not part of Options, which the job echoes back in its events.
		SudoPassword string `json:"sudoPassword"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !req.Kind.Valid() {
		fail(w, http.StatusBadRequest, fmt.Errorf("kind must be one of deploy, rollback, firewall, plan"))
		return
	}
	// The graph on disk is what gets deployed, so the UI must have saved before asking.
	g, err := store.Read(s.StatePath)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	result := graph.Compile(g)
	if result.HasErrors() {
		rejectInvalid(w, result)
		return
	}
	if _, err := ops.SelectDeployments(result, req.Options.Servers); err != nil { // unknown server / nothing to do: 400 before a job exists
		fail(w, http.StatusBadRequest, err)
		return
	}
	job, err := s.Jobs.Start(req.Kind, func(ctx context.Context, emit func(ops.JobEvent)) (bool, error) {
		deps := s.Deps
		deps.SudoPassword = req.SudoPassword
		return ops.RunOperation(ctx, req.Kind, result, req.Options, deps, emit)
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ops.ErrBusy) {
			status = http.StatusConflict
		}
		fail(w, status, err)
		return
	}
	send(w, http.StatusAccepted, map[string]any{"id": job.ID})
}

func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	job := s.Jobs.Get(r.PathValue("id"))
	if job == nil {
		fail(w, http.StatusNotFound, fmt.Errorf("no such job"))
		return
	}
	send(w, http.StatusOK, job)
}

// jobEvents replays the job's history, so a reloaded page catches up, then follows it live.
func (s *server) jobEvents(w http.ResponseWriter, r *http.Request) {
	history, live, stop, ok := s.Jobs.Watch(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no such job"))
		return
	}
	defer stop()
	flush := sseStart(w)
	write := func(e ops.JobEvent) bool {
		b, _ := json.Marshal(e)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flush()
		return e.Type == "done"
	}
	for _, e := range history {
		if write(e) {
			return
		}
	}
	if live == nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case e, open := <-live:
			if !open || write(e) {
				return
			}
		}
	}
}
