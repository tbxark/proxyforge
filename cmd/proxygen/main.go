// proxygen draws a graph of proxies, servers and exits, and generates and deploys sing-box server configs and client
// subscriptions from it. Everything it saves lives in ~/.config/proxygen/.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/tbxark/proxy/internal/core"
	"github.com/tbxark/proxy/internal/ops"
	"github.com/tbxark/proxy/internal/server"
	"github.com/tbxark/proxy/internal/store"
	"github.com/tbxark/proxy/web"
)

const usage = `Usage: proxygen [command] [options]

Commands:
  serve      Serve the web UI (default)
  generate   Write every generated file to --out
  configs    Render the client configs (templates and the canvas that fills them, in configs.json)
  deploy     Open ports in ufw, upload, check, apply and restart, prune ports, then probe the nodes
  firewall   Only sync ufw with the ports the graph needs
  test       Probe nodes through a local sing-box (no deployment)
  rollback   Restore the previous version on a server
  status     Show container state on the servers
  path       Print where the configuration is kept

Everything is saved in ~/.config/proxygen/ (set PROXYGEN_HOME to use another directory).

Common options:
  --graph <file>    Graph file (default ~/.config/proxygen/graph.json)
  --server <names>  Comma separated server names, as drawn on the canvas (default: all)
  --configs <file>  Configs file (default ~/.config/proxygen/configs.json)

serve:    --addr <host:port> (default 127.0.0.1:8787)  --open
generate: --out <dir> (default ~/.config/proxygen/out; without it, output nodes with a directory also write there)
configs:   --only <names> (config names or node ids; default: all)  --out <dir> (default: the file's "dir", or ~/.config/proxygen/out/configs)
          --offline (use the links as last fetched, no network)  --stdout
deploy:   --dry-run  --yes  --no-test  --no-firewall  --prune-unmanaged  --singbox <bin>  --url <url>
firewall: --dry-run  --yes  --prune-unmanaged
test:     --node <names>  --url <url>  --timeout <s>  --singbox <bin>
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
	graph, out, server, node, url, singbox, addr string
	configs, only                                string
	timeout                                      int
	yes, dryRun, noTest, noFirewall, prune, open bool
	stdout, offline                              bool
}

func parseFlags(command string, args []string) (*options, error) {
	o := &options{}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {}
	fs.StringVar(&o.graph, "graph", "", "")
	fs.StringVar(&o.out, "out", "", "")
	fs.StringVar(&o.server, "server", "", "")
	fs.StringVar(&o.node, "node", "", "")
	fs.StringVar(&o.url, "url", "", "")
	fs.StringVar(&o.singbox, "singbox", "", "")
	fs.StringVar(&o.addr, "addr", "127.0.0.1:8787", "")
	fs.StringVar(&o.configs, "configs", "", "")
	fs.StringVar(&o.only, "only", "", "")
	fs.BoolVar(&o.stdout, "stdout", false, "")
	fs.BoolVar(&o.offline, "offline", false, "")
	fs.IntVar(&o.timeout, "timeout", 10, "")
	fs.BoolVar(&o.yes, "yes", false, "")
	fs.BoolVar(&o.yes, "y", false, "")
	fs.BoolVar(&o.dryRun, "dry-run", false, "")
	fs.BoolVar(&o.noTest, "no-test", false, "")
	fs.BoolVar(&o.noFirewall, "no-firewall", false, "")
	fs.BoolVar(&o.prune, "prune-unmanaged", false, "")
	fs.BoolVar(&o.open, "open", false, "")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q\n\n%s", fs.Arg(0), usage)
	}
	return o, nil
}

func dispatch(ctx context.Context, command string, args []string) error {
	switch command {
	case "serve", "generate", "configs", "deploy", "firewall", "test", "rollback", "status", "path":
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
	}
	configsPath := o.configs
	if configsPath == "" {
		configsPath = store.ConfigsPath(home)
	}
	if configsPath, err = filepath.Abs(configsPath); err != nil {
		return err
	}
	if command == "configs" { // the proxy graph is not involved
		return renderConfigs(ctx, configsPath, filepath.Join(home, "cache"), o)
	}

	result, err := build(graphPath)
	if err != nil {
		return err
	}
	servers := splitList(o.server)

	switch command {
	case "generate":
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
	case "test":
		return probe(ctx, result, servers, o)
	case "status":
		plan, err := ops.SelectDeployments(result, servers)
		if err != nil {
			return err
		}
		for _, d := range plan {
			var script []string
			seen := map[string]bool{}
			for _, t := range d.Targets {
				if !seen[t.Container] {
					seen[t.Container] = true
					script = append(script, fmt.Sprintf("docker inspect -f '{{.Name}}  {{.State.Status}}  since {{.State.StartedAt}}' %s 2>&1 || true", core.Shq(t.Container)))
				}
			}
			out, err := ops.SSH(d.SSH)(ctx, strings.Join(script, "; "), "")
			if err != nil {
				return err
			}
			fmt.Printf("%s (%s)\n", d.Server, d.SSH)
			for _, line := range strings.Split(strings.TrimSpace(out.Stdout+out.Stderr), "\n") {
				fmt.Println("  " + line)
			}
		}
	default:
		return operate(ctx, ops.JobKind(command), result, servers, o)
	}
	return nil
}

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
	plan := core.PlanConfigs(set, only)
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

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// build compiles the graph file; it refuses to continue when the graph has errors. Warnings are printed.
func build(graphPath string) (*core.CompileResult, error) {
	g, err := store.Read(graphPath)
	if err != nil {
		return nil, err
	}
	result := core.Compile(g)
	for _, i := range result.Issues {
		fmt.Fprintf(os.Stderr, "%s %s\n", strings.ToUpper(i.Level), i.Message)
	}
	if result.HasErrors() {
		return nil, errors.New("The graph has errors; nothing was written or deployed")
	}
	return result, nil
}

func serve(ctx context.Context, graphPath string, o *options) error {
	ui, _ := web.Dist()
	configsPath := o.configs
	if configsPath != "" {
		var err error
		if configsPath, err = filepath.Abs(configsPath); err != nil {
			return err
		}
	}
	handler := server.New(server.Options{StatePath: graphPath, ConfigsPath: configsPath, UI: ui, AllowedHosts: []string{o.addr}})
	listener, err := net.Listen("tcp", o.addr)
	if err != nil {
		return err
	}
	url := "http://" + listener.Addr().String() + "/"
	fmt.Println("Web UI:     ", url)
	fmt.Println("Graph file: ", graphPath, " (edit it by hand or in the UI; changes sync both ways)")
	if ui == nil {
		fmt.Println("Note: this binary has no web UI built in; run \"make build\", or use \"make dev\" for development.")
	}
	if o.open {
		openBrowser(url)
	}
	srv := server.Listen(handler)
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	if err := srv.Serve(listener); err != nil && !errors.Is(err, server.ErrClosed) {
		return err
	}
	return nil
}

func openBrowser(url string) {
	name := map[string]string{"darwin": "open", "windows": "explorer"}[runtime.GOOS]
	if name == "" {
		name = "xdg-open"
	}
	_ = exec.Command(name, url).Start()
}

var stepLabel = map[string]string{
	"preflight": "preflight", "diff": "diff", "firewall-plan": "ufw plan", "firewall-open": "ufw open", "firewall-prune": "ufw prune",
	"upload": "upload", "check": "check", "apply": "apply", "health": "health", "version": "version", "rollback": "rollback", "error": "error",
}

// printEvent is the text rendering of the job events, for the terminal.
func printEvent(e ops.JobEvent) {
	switch {
	case e.Type == "server" && e.Status == ops.StepRunning:
		fmt.Printf("\n== %s ==\n", e.Server)
	case e.Type == "step" && e.Status != ops.StepRunning:
		mark := map[ops.StepStatus]string{ops.StepOK: "✓", ops.StepFailed: "✗", ops.StepSkipped: "-"}[e.Status]
		lines := strings.Split(e.Detail, "\n")
		first := ""
		if lines[0] != "" {
			first = " — " + lines[0]
		}
		target := ""
		if e.Target != "" {
			target = e.Target + ": "
		}
		label := stepLabel[e.Step]
		if label == "" {
			label = e.Step
		}
		fmt.Printf("  %s %s%s%s\n", mark, target, label, first)
		for _, line := range lines[1:] {
			fmt.Println("      " + line)
		}
	case e.Type == "probe":
		if e.Status == ops.StepRunning {
			fmt.Println("\n== connectivity test ==")
			return
		}
		for _, r := range e.Results {
			mark, detail := "✗", r.Error
			if r.OK {
				mark, detail = "✓", fmt.Sprintf("%d ms", r.MS)
			}
			fmt.Printf("  %s %-24s %-36s %s\n", mark, r.Name, r.Endpoint, detail)
		}
		fmt.Println("  " + e.Detail)
	}
}

func confirm(question string, assumeYes bool) error {
	if assumeYes {
		return nil
	}
	if info, err := os.Stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return errors.New("Refusing to continue without confirmation; pass --yes in non-interactive use")
	}
	fmt.Printf("%s [y/N] ", question)
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		return errors.New("Aborted")
	}
	return nil
}

func probe(ctx context.Context, result *core.CompileResult, servers []string, o *options) error {
	names := splitList(o.node)
	var nodes []core.ClientNode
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

func operate(ctx context.Context, kind ops.JobKind, result *core.CompileResult, servers []string, o *options) error {
	plan, err := ops.SelectDeployments(result, servers)
	if err != nil {
		return err
	}
	firewall := kind == ops.KindFirewall || (kind == ops.KindDeploy && !o.noFirewall)
	yes, no := true, false
	options := ops.JobOptions{Servers: servers, Firewall: &yes, PruneUnmanaged: &o.prune, Test: &yes, DryRun: &o.dryRun}
	if o.noFirewall {
		options.Firewall = &no
	}
	if o.noTest {
		options.Test = &no
	}
	deps := ops.Deps{RemoteFor: ops.SSH, Probe: func(ctx context.Context, nodes []core.ClientNode) ([]ops.ProbeResult, error) {
		bin, err := ops.FindSingbox(o.singbox)
		if err != nil {
			return nil, err
		}
		return ops.ProbeNodes(ctx, nodes, ops.ProbeOptions{Singbox: bin, URL: o.url, TimeoutSeconds: o.timeout})
	}}

	fmt.Printf("%s plan:\n", map[ops.JobKind]string{ops.KindDeploy: "Deploy", ops.KindRollback: "Rollback", ops.KindFirewall: "Firewall"}[kind])
	for _, d := range plan {
		var targets []string
		for _, t := range d.Targets {
			targets = append(targets, fmt.Sprintf("%s -> %s (restart %s)", t.Label, t.RemotePath, t.Container))
		}
		fmt.Printf("  %s (ssh %s): %s\n", d.Server, d.SSH, strings.Join(targets, "; "))
		if firewall {
			ports := strings.Join(d.Ports, " ")
			if ports == "" {
				ports = "nothing"
			}
			fmt.Printf("    ufw: keeps %s open (22/80/443 untouched)\n", ports)
		}
	}
	if o.dryRun {
		// A read-only look at what would change (config diff and ufw rules); nothing is modified.
		if _, err := ops.RunOperation(ctx, ops.KindPlan, result, options, deps, printEvent); err != nil {
			return err
		}
		fmt.Println("Dry run: nothing was changed.")
		return nil
	}
	question := map[ops.JobKind]string{ops.KindDeploy: "Deploy and restart containers on these servers?", ops.KindRollback: "Restore the previous version and restart?", ops.KindFirewall: "Change ufw rules on these servers?"}[kind]
	if err := confirm(question, o.yes); err != nil {
		return err
	}
	ok, err := ops.RunOperation(ctx, kind, result, options, deps, printEvent)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("finished with problems")
	}
	return nil
}
