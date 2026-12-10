package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/probe"
)

func probeCommand(ctx context.Context, result *graph.CompileResult, servers []string, o *options) error {
	names := splitList(o.node)
	var nodes []graph.ClientNode
	for _, n := range result.Nodes {
		serverOK := len(servers) == 0
		for _, s := range servers {
			serverOK = serverOK || strings.EqualFold(s, n.ServerName)
		}
		nameOK := len(names) == 0
		for _, name := range names {
			nameOK = nameOK || name == n.Name
		}
		if serverOK && nameOK {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		if len(servers) > 0 || len(names) > 0 {
			return fmt.Errorf("no nodes matched the filter")
		}
		fmt.Println("No nodes to probe.")
		return nil
	}
	url := o.url
	if url == "" {
		url = probe.DefaultURL
	}
	fmt.Printf("Probing %d node(s) -> %s\n", len(nodes), url)
	results, err := probe.Run(ctx, nodes, probe.Options{URL: url, TimeoutSeconds: o.timeout})
	if err != nil {
		return err
	}
	for _, line := range probe.Format(results, o.verbose) {
		fmt.Println(line)
	}
	failed := 0
	for _, r := range results {
		if !r.OK {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d node(s) FAILED", failed, len(results))
	}
	fmt.Printf("All %d node(s) reachable.\n", len(results))
	return nil
}
