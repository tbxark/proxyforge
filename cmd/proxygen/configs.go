package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tbxark/proxy/internal/configs"
	"github.com/tbxark/proxy/internal/ops"
	"github.com/tbxark/proxy/internal/store"
)

// renderConfigs renders the configs of the canvas and writes them. Links are fetched again unless --offline.
func renderConfigs(ctx context.Context, configsPath, cacheDir string, o *options) error {
	set, err := store.ReadConfigs(configsPath)
	if err != nil {
		return err
	}
	only := splitList(o.only)
	if len(set.Nodes) == 0 {
		return fmt.Errorf("no configs in %s (draw them in the web UI: Configs)", configsPath)
	}
	plan := configs.PlanConfigs(set, only)
	if len(only) > 0 && len(plan.Rendered()) == 0 {
		return fmt.Errorf("no config named %s in %s", strings.Join(only, ", "), configsPath)
	}
	mode := ops.FetchRefresh
	if o.offline {
		mode = ops.FetchOffline
	}
	fetcher := &ops.Fetcher{Dir: cacheDir}
	result := plan.Render(fetcher.Fetch(ctx, plan.URLs, mode))
	for _, i := range result.Issues {
		fmt.Fprintf(os.Stderr, "%s %s\n", strings.ToUpper(i.Level), i.Message)
	}
	if o.stdout {
		for _, out := range result.Outputs {
			if out.Error == "" {
				fmt.Printf("# ---- %s (%s)\n%s", out.Name, out.Path, out.Content)
			}
		}
		if result.HasErrors() {
			return errors.New("some configs have problems; nothing was printed for them")
		}
		return nil
	}
	dir := o.out
	if dir == "" {
		if dir, err = store.ConfigsDir(set, filepath.Dir(configsPath)); err != nil {
			return err
		}
	}
	written, err := store.WriteConfigOutputs(result.Outputs, dir)
	for _, path := range written {
		fmt.Println("wrote", path)
	}
	if err != nil {
		return err
	}
	if result.HasErrors() {
		return errors.New("some configs have problems; nothing was written")
	}
	return nil
}
