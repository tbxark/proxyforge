package ops

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Job is one deploy / rollback / firewall run and everything it reported.
type Job struct {
	ID         string     `json:"id"`
	Kind       JobKind    `json:"kind"`
	Status     string     `json:"status"` // running, done, failed
	StartedAt  int64      `json:"startedAt"`
	FinishedAt int64      `json:"finishedAt,omitempty"`
	Events     []JobEvent `json:"events"`
}

// ErrBusy is returned while another job is still running.
var ErrBusy = errors.New("another job is still running")

const keepJobs = 10

// JobManager runs one job at a time (two deployments to the same servers must never interleave) and keeps recent history.
type JobManager struct {
	mu      sync.Mutex
	baseCtx context.Context
	jobs    []*Job
	subs    map[string]map[chan JobEvent]bool
}

func NewJobManager() *JobManager {
	return NewJobManagerContext(context.Background())
}

// NewJobManagerContext returns a JobManager whose jobs inherit ctx so graceful shutdown cancels active runs.
func NewJobManagerContext(ctx context.Context) *JobManager {
	if ctx == nil {
		ctx = context.Background()
	}
	return &JobManager{baseCtx: ctx, subs: map[string]map[chan JobEvent]bool{}}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}

// Start runs `run` in the background. Callers get the job back immediately and follow progress through its events.
func (m *JobManager) Start(kind JobKind, run func(ctx context.Context, emit func(JobEvent)) (bool, error)) (*Job, error) {
	m.mu.Lock()
	for _, j := range m.jobs {
		if j.Status == "running" {
			m.mu.Unlock()
			return nil, ErrBusy
		}
	}
	job := &Job{ID: newID(), Kind: kind, Status: "running", StartedAt: time.Now().UnixMilli(), Events: []JobEvent{}}
	m.jobs = append([]*Job{job}, m.jobs...)
	if len(m.jobs) > keepJobs {
		m.jobs = m.jobs[:keepJobs]
	}
	m.mu.Unlock()

	emit := func(event JobEvent) {
		m.mu.Lock()
		defer m.mu.Unlock()
		job.Events = append(job.Events, event)
		for ch := range m.subs[job.ID] {
			select {
			case ch <- event:
			default: // a subscriber that cannot keep up replays from the history when it reconnects
			}
		}
	}
	baseCtx := m.baseCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	go func() {
		ok, err := run(baseCtx, emit)
		if err != nil {
			emit(JobEvent{Type: "done", OK: ptr(false), Summary: err.Error()})
		}
		m.mu.Lock()
		job.Status = "failed"
		if ok && err == nil {
			job.Status = "done"
		}
		job.FinishedAt = time.Now().UnixMilli()
		for ch := range m.subs[job.ID] {
			close(ch)
		}
		delete(m.subs, job.ID)
		m.mu.Unlock()
	}()
	return job.snapshot(m), nil
}

func (j *Job) snapshot(m *JobManager) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *j
	c.Events = append([]JobEvent{}, j.Events...)
	return &c
}

// Get returns a copy of the job, or nil.
func (m *JobManager) Get(id string) *Job {
	m.mu.Lock()
	var found *Job
	for _, j := range m.jobs {
		if j.ID == id {
			found = j
		}
	}
	m.mu.Unlock()
	if found == nil {
		return nil
	}
	return found.snapshot(m)
}

// List returns the recent jobs, newest first, without their events.
func (m *JobManager) List() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, len(m.jobs))
	for i, j := range m.jobs {
		out[i] = *j
		out[i].Events = nil
	}
	return out
}

// Watch returns the events so far and a channel with every later one; the channel closes when the job ends. The
// returned stop function must be called when the caller stops listening early.
func (m *JobManager) Watch(id string) (history []JobEvent, live <-chan JobEvent, stop func(), ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var job *Job
	for _, j := range m.jobs {
		if j.ID == id {
			job = j
		}
	}
	if job == nil {
		return nil, nil, nil, false
	}
	history = append([]JobEvent{}, job.Events...)
	if job.Status != "running" {
		return history, nil, func() {}, true
	}
	ch := make(chan JobEvent, 256)
	if m.subs[id] == nil {
		m.subs[id] = map[chan JobEvent]bool{}
	}
	m.subs[id][ch] = true
	return history, ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.subs[id][ch] {
			delete(m.subs[id], ch)
		}
	}, true
}
