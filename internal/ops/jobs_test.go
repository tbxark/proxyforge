package ops

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestJobsRunOneAtATimeAndKeepHistory(t *testing.T) {
	m := NewJobManager()
	release := make(chan struct{})
	job, err := m.Start(KindDeploy, func(ctx context.Context, emit func(JobEvent)) (bool, error) {
		emit(JobEvent{Type: "start"})
		<-release
		emit(JobEvent{Type: "done", OK: ptr(true)})
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(KindDeploy, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("second start err = %v", err)
	}
	history, live, stop, ok := m.Watch(job.ID)
	if !ok {
		t.Fatal("no such job")
	}
	defer stop()
	if len(history) != 1 && len(history) != 0 { // the start event may or may not have been emitted yet
		t.Errorf("history = %v", history)
	}
	close(release)
	var last JobEvent
	timeout := time.After(5 * time.Second)
	for done := false; !done; {
		select {
		case e, open := <-live:
			if !open {
				done = true
			} else {
				last = e
			}
		case <-timeout:
			t.Fatal("job did not finish")
		}
	}
	if len(history) == 0 && last.Type != "done" {
		// the channel closes after done was delivered
		t.Errorf("last = %+v", last)
	}
	deadline := time.Now().Add(2 * time.Second)
	for m.Get(job.ID).Status == "running" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := m.Get(job.ID)
	if got.Status != "done" || got.FinishedAt == 0 || got.Events[len(got.Events)-1].Type != "done" {
		t.Errorf("job = %+v", got)
	}
	// a finished job can be replayed, and a new one can start
	history, live, _, _ = m.Watch(job.ID)
	if live != nil || len(history) != 2 {
		t.Errorf("replay history=%v live=%v", history, live)
	}
	if _, err := m.Start(KindRollback, func(context.Context, func(JobEvent)) (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
}

func TestAJobThatErrorsFailsWithItsMessage(t *testing.T) {
	m := NewJobManager()
	job, _ := m.Start(KindDeploy, func(context.Context, func(JobEvent)) (bool, error) { return false, errors.New("boom") })
	deadline := time.Now().Add(2 * time.Second)
	for m.Get(job.ID).Status == "running" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := m.Get(job.ID)
	last := got.Events[len(got.Events)-1]
	if got.Status != "failed" || last.Type != "done" || last.Summary != "boom" {
		t.Errorf("job = %+v", got)
	}
}
