package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/tbxark/proxyforge/internal/deploy"
	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
)

// status shows the container state on every selected server.
func status(ctx context.Context, result *graph.CompileResult, servers []string) error {
	plan, err := ops.SelectDeployments(result, servers)
	if err != nil {
		return err
	}
	password := askSudoPassword(plan)
	for _, d := range plan {
		var script []string
		seen := map[string]bool{}
		for _, t := range d.Targets {
			if !seen[t.Container] {
				seen[t.Container] = true
				script = append(script, fmt.Sprintf("docker inspect -f '{{.Name}}  {{.State.Status}}  since {{.State.StartedAt}}' %s 2>&1 || true", deploy.Shq(t.Container)))
			}
		}
		out, err := ops.Connect(ops.SSH, d, password)(ctx, strings.Join(script, "; "), "")
		if err != nil {
			return err
		}
		fmt.Printf("%s (%s)\n", d.Server, d.SSH)
		for _, line := range strings.Split(strings.TrimSpace(out.Stdout+out.Stderr), "\n") {
			fmt.Println("  " + line)
		}
	}
	return nil
}
