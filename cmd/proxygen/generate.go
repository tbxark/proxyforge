package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/store"
)

// build compiles the graph file; it refuses to continue when the graph has errors. Warnings are printed.
func build(graphPath string) (*graph.CompileResult, error) {
	g, err := store.Read(graphPath)
	if err != nil {
		return nil, err
	}
	result := graph.Compile(g)
	for _, i := range result.Issues {
		fmt.Fprintf(os.Stderr, "%s %s\n", strings.ToUpper(i.Level), i.Message)
	}
	if result.HasErrors() {
		return nil, errors.New("The graph has errors; nothing was written or deployed")
	}
	return result, nil
}

// generate writes every generated file; see usage for where.
func generate(result *graph.CompileResult, graphPath, home string, o *options) error {
	out := o.out
	if out == "" {
		out = store.OutDir(home)
	}
	written, err := store.WriteFiles(result.Files, out)
	for _, path := range written {
		fmt.Println("wrote", path)
	}
	if err != nil {
		return err
	}
	if o.out == "" { // an explicit --out is the one place everything goes; otherwise output nodes write to their own directories
		written, err := store.WriteOutputs(result, filepath.Dir(graphPath), nil)
		for _, w := range written {
			fmt.Println("wrote", w.Path)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
