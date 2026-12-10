package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/store"
)

func TestDoctorGraphStates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "graph.json")
	if res, err := doctor(dir, path); err != nil || res != nil {
		t.Fatalf("missing graph should be a first-run state: %v, %v", res, err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := doctor(dir, path); err == nil {
		t.Fatal("invalid graph should return an error")
	}
	if err := os.WriteFile(path, []byte(`{"version":2,"nodes":[],"edges":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err := doctor(dir, path); err != nil || res == nil {
		t.Fatalf("empty valid graph: %v, %v", res, err)
	}
}

func TestDoctorRemoteSkipsMissingGraphWithoutError(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PROXYGEN_HOME", dir)
	if code := run(context.Background(), []string{"doctor", "--remote"}); code != 0 {
		t.Fatalf("doctor --remote with missing graph exited %d, want 0", code)
	}
}

func TestDoctorRemoteSelectionAndFailures(t *testing.T) {
	path := filepath.Join("..", "..", "internal", "graph", "testdata", "sample.input.json")
	var hosts []string
	connect := func(host string) ops.Remote {
		hosts = append(hosts, host)
		return func(_ context.Context, _, _ string) (ops.Result, error) {
			return ops.Result{Code: 1, Stderr: "unavailable"}, nil
		}
	}
	g, err := store.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	result := graph.Compile(g)
	if err := doctorRemoteResult(t.Context(), result, []string{"HK"}, connect); err == nil {
		t.Fatal("failed remote checks must return an error")
	}
	if len(hosts) != 1 || hosts[0] != "hk" {
		t.Fatalf("selected hosts: %v", hosts)
	}
}
