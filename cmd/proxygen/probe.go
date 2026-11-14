package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/tbxark/proxy/internal/graph"
	"github.com/tbxark/proxy/internal/ops"
)

func probe(ctx context.Context, result *graph.CompileResult, servers []string, o *options) error {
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
		fmt.Println("No nodes to probe.")
		return nil
	}
	bin, err := ops.FindSingbox(o.singbox)
	if err != nil {
		return err
	}
	url := o.url
	if url == "" {
		url = ops.DefaultProbeURL
	}
	fmt.Printf("Probing %d node(s) through %s -> %s\n", len(nodes), bin, url)
	results, err := ops.ProbeNodes(ctx, nodes, ops.ProbeOptions{Singbox: bin, URL: o.url, TimeoutSeconds: o.timeout})
	if err != nil {
		return err
	}
	for _, line := range ops.FormatProbe(results) {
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
