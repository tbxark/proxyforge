package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/tbxark/proxyforge/internal/deploy"
	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/store"
	"github.com/tbxark/proxyforge/internal/webui"
)

// doctor is read-only: remote connectivity and credentials are checked at deploy time.
func doctor(home, graphPath string) (*graph.CompileResult, error) {
	fmt.Printf("Configuration directory: %s\nGraph: %s\n", home, graphPath)
	if _, err := exec.LookPath("ssh"); err != nil {
		fmt.Println("SSH: not found (needed for remote deployment)")
	} else {
		fmt.Println("SSH: available (remote access not checked)")
	}
	if _, ok := webui.Dist(); ok {
		fmt.Println("Web UI: embedded")
	} else {
		fmt.Println("Web UI: not embedded; build the UI before building proxygen")
	}
	if _, err := os.Stat(graphPath); os.IsNotExist(err) {
		fmt.Println("Graph: not created yet; run proxygen serve to get started")
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("check graph: %w", err)
	}
	g, err := store.Read(graphPath)
	if err != nil {
		return nil, err
	}
	result := graph.Compile(g)
	for _, issue := range result.Issues {
		fmt.Printf("%s: %s\n", issue.Level, issue.Message)
	}
	if result.HasErrors() {
		return nil, fmt.Errorf("graph has errors; fix them before generation or deployment")
	}
	fmt.Println("Graph: valid")
	fmt.Println("Local checks complete. Use --remote to check deployment prerequisites over SSH.")
	return result, nil
}

func doctorRemoteResult(ctx context.Context, result *graph.CompileResult, servers []string, connect func(string) ops.Remote) error {
	plan, err := ops.SelectDeployments(result, servers)
	if err != nil {
		return err
	}
	failed := false
	password := askSudoPassword(plan)
	for _, server := range plan {
		fmt.Printf("%s (%s):\n", server.Server, server.SSH)
		remote := ops.Connect(connect, server, password)
		for _, target := range server.Targets {
			for _, check := range []struct{ name, script string }{
				{"container and config directory", deploy.PreflightScript(target)},
				{"running version", deploy.VersionScript(target)},
			} {
				out, err := remote(ctx, check.script, "")
				if err != nil {
					fmt.Printf("  %s: %v\n", check.name, err)
					failed = true
				} else if out.Code != 0 {
					fmt.Printf("  %s: failed: %s\n", check.name, out.Output())
					failed = true
				} else {
					fmt.Printf("  %s: %s\n", check.name, out.Output())
				}
			}
		}
	}
	if failed {
		return fmt.Errorf("one or more remote checks failed")
	}
	fmt.Println("Certificates, firewall and external port reachability were not checked.")
	return nil
}
