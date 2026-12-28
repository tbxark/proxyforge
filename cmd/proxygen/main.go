// proxygen draws a graph of proxies, servers and exits, and generates and deploys sing-box server configs and client
// subscriptions from it. Everything it saves lives in ~/.config/proxygen/.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/store"
)

const usage = `Usage: proxygen [command] [options]

Commands:
  serve      Serve the web UI (default)
  generate   Write every generated file to --out
  backup     Encrypt the graph, configs, key and bundle settings to your SSH public key (see "proxygen backup help")
  bundle     Publish the encrypted bundle: pack out/ into bundle.txt and update the bundle server (see "proxygen bundle help")
  configs    Render the client configs (templates and the canvas that fills them)
  deploy     Open ports in ufw, upload, check, apply and restart, prune ports, then probe the nodes
  firewall   Only sync ufw with the ports the graph needs
  test       Probe nodes through the embedded sing-box (no deployment)
  rollback   Restore the previous version on a server
  status     Show container state on the servers
  path       Print where the configuration is kept
  doctor     Check local configuration and deployment prerequisites

Everything is saved in ~/.config/proxygen/ (set PROXYGEN_HOME to use another directory).

Each configuration can be JSON or YAML. Lookup order: .json, .yaml, .yml. New files default to JSON.

Common options:
  --graph <file>    Graph file (default ~/.config/proxygen/graph.json)
  --server <names>  Comma separated server names, as drawn on the canvas (default: all)
  --configs <file>  Configs file (default ~/.config/proxygen/configs.json)

serve:    --addr <host:port> (default 127.0.0.1:8787)  --open
generate: --out <dir> (default ~/.config/proxygen/out; without it, output nodes with a directory also write there)
configs:   --only <names> (config names or node ids; default: all)  --out <dir> (default: the file's "dir", or ~/.config/proxygen/out/configs)
          --offline (use the links as last fetched, no network)  --stdout
doctor:   --remote (check selected servers over SSH)  --server <names>
deploy:   --dry-run  --yes  --no-test  --no-firewall  --prune-unmanaged  --url <url>  --timeout <s>
firewall: --dry-run  --yes  --prune-unmanaged
test:     --node <names>  --url <url>  --timeout <s>  --verbose (log and timings of every node)
rollback: --yes`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string) int {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	if command == "help" {
		fmt.Println(usage)
		return 0
	}
	if err := dispatch(ctx, command, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Println(usage)
			return 0
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

type options struct {
	graph, out, server, node, url, addr          string
	configs, only                                string
	timeout                                      int
	yes, dryRun, noTest, noFirewall, prune, open bool
	stdout, offline, verbose, remote             bool
}

func parseFlags(command string, args []string) (*options, error) {
	o := &options{addr: "127.0.0.1:8787", timeout: 10}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	switch command {
	case "serve":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.configs, "configs", "", "")
		fs.StringVar(&o.addr, "addr", "127.0.0.1:8787", "")
		fs.BoolVar(&o.open, "open", false, "")
	case "generate":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.out, "out", "", "")
	case "configs":
		fs.StringVar(&o.configs, "configs", "", "")
		fs.StringVar(&o.only, "only", "", "")
		fs.StringVar(&o.out, "out", "", "")
		fs.BoolVar(&o.offline, "offline", false, "")
		fs.BoolVar(&o.stdout, "stdout", false, "")
	case "doctor":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.BoolVar(&o.remote, "remote", false, "")
		fs.StringVar(&o.server, "server", "", "")
	case "deploy":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.server, "server", "", "")
		fs.BoolVar(&o.dryRun, "dry-run", false, "")
		fs.BoolVar(&o.yes, "yes", false, "")
		fs.BoolVar(&o.yes, "y", false, "")
		fs.BoolVar(&o.noTest, "no-test", false, "")
		fs.BoolVar(&o.noFirewall, "no-firewall", false, "")
		fs.BoolVar(&o.prune, "prune-unmanaged", false, "")
		fs.StringVar(&o.url, "url", "", "")
		fs.IntVar(&o.timeout, "timeout", 10, "")
	case "firewall":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.server, "server", "", "")
		fs.BoolVar(&o.dryRun, "dry-run", false, "")
		fs.BoolVar(&o.yes, "yes", false, "")
		fs.BoolVar(&o.yes, "y", false, "")
		fs.BoolVar(&o.prune, "prune-unmanaged", false, "")
	case "test":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.server, "server", "", "")
		fs.StringVar(&o.node, "node", "", "")
		fs.StringVar(&o.url, "url", "", "")
		fs.IntVar(&o.timeout, "timeout", 10, "")
		fs.BoolVar(&o.verbose, "verbose", false, "")
		fs.BoolVar(&o.verbose, "v", false, "")
	case "rollback":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.server, "server", "", "")
		fs.BoolVar(&o.dryRun, "dry-run", false, "")
		fs.BoolVar(&o.yes, "yes", false, "")
		fs.BoolVar(&o.yes, "y", false, "")
	case "status":
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.server, "server", "", "")
	case "path":
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q\n\n%s", fs.Arg(0), usage)
	}
	return o, nil
}

func dispatch(ctx context.Context, command string, args []string) error {
	switch command { // these have commands of their own
	case "bundle":
		return bundleCommand(ctx, args)
	case "backup":
		return backupCommand(args)
	}
	switch command {
	case "serve", "generate", "configs", "deploy", "firewall", "test", "rollback", "status", "path", "doctor":
	default:
		return fmt.Errorf("unknown command %q\n\n%s", command, usage)
	}
	o, err := parseFlags(command, args)
	if err != nil {
		return err
	}
	home, err := store.Home()
	if err != nil {
		return err
	}
	graphPath := o.graph
	if graphPath == "" {
		graphPath = store.GraphPath(home)
	}
	if graphPath, err = filepath.Abs(graphPath); err != nil {
		return err
	}

	switch command {
	case "path":
		fmt.Println(home)
		return nil
	case "serve":
		return serve(ctx, graphPath, o)
	case "doctor":
		result, err := doctor(home, graphPath)
		if err != nil || !o.remote {
			return err
		}
		if result == nil {
			fmt.Println("Remote checks skipped: graph file not created yet.")
			return nil
		}
		return doctorRemoteResult(ctx, result, splitList(o.server), ops.SSH)
	}
	configsPath := o.configs
	if configsPath == "" {
		configsPath = store.ConfigsPath(home)
	}
	if configsPath, err = filepath.Abs(configsPath); err != nil {
		return err
	}
	if command == "configs" { // the proxy graph is not involved
		return renderConfigs(ctx, configsPath, store.CacheDir(home), o)
	}

	result, err := build(graphPath)
	if err != nil {
		return err
	}
	servers := splitList(o.server)

	switch command {
	case "generate":
		return generate(result, graphPath, home, o)
	case "test":
		return probeCommand(ctx, result, servers, o)
	case "status":
		return status(ctx, result, servers)
	default:
		return operate(ctx, ops.JobKind(command), result, servers, o)
	}
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
