package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tbxark/proxy/internal/ops"
)

func TestDoctorGraphStates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "graph.json")
	if err := doctor(dir, path); err != nil {
		t.Fatalf("missing graph should be a first-run state: %v", err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := doctor(dir, path); err == nil {
		t.Fatal("invalid graph should return an error")
	}
	if err := os.WriteFile(path, []byte(`{"version":2,"nodes":[],"edges":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := doctor(dir, path); err != nil {
		t.Fatalf("empty valid graph: %v", err)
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
	if err := doctorRemote(t.Context(), path, []string{"HK"}, connect); err == nil {
		t.Fatal("failed remote checks must return an error")
	}
	if len(hosts) != 1 || hosts[0] != "hk" {
		t.Fatalf("selected hosts: %v", hosts)
	}
}
