package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/tbxark/proxyforge/internal/bundle"
	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/store"
)

const bundleUsage = `Usage: proxygen bundle <command> [options]

Commands:
  publish   generate + configs + pack + push: refresh everything and update the bundle on the server
  pack      Encrypt the output folder into bundle.txt and print the link of every file
  push      Upload bundle.txt to the bundle server
  links     Print the link of every file in the output folder
  init      Write bundle settings (where the bundle is published)

Everything is kept in ~/.config/proxygen/ (or $PROXYGEN_HOME): bundle.json (host, url, remotePath), key.json (the
tokens; created from the output folder when missing), bundle.txt (the encrypted text) and out/ (what is packed).

The settings and key files can also use YAML. Lookup order: .json, .yaml, .yml.

Options:
  --host <alias>        ssh alias of the machine that runs bundle-server
  --url <address>       public address of bundle-server, the start of every link
  --remote-path <file>  the text file bundle-server reloads (default ` + bundle.DefaultRemotePath + `)
  --in <dir>            pack, links: folder to encrypt (default ~/.config/proxygen/out)
  --file <file>         pack, push: the encrypted text (default ~/.config/proxygen/bundle.txt)
  --key <file>          pack, links: the tokens (default ~/.config/proxygen/key.json)
publish:  --graph <file>  --configs <file>  --offline (use subscription links as last fetched)  --yes
push:     --yes
init:     --force (replace existing bundle settings)`

// bundleRemote reaches the bundle server; tests replace it with a local shell.
var bundleRemote = ops.SSH

type bundleOptions struct {
	host, url, remotePath string
	in, file, key         string
	graph, configs        string
	offline, yes, force   bool
}

func parseBundleFlags(sub string, args []string) (*bundleOptions, error) {
	o := &bundleOptions{}
	fs := flag.NewFlagSet("bundle "+sub, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	switch sub {
	case "init":
		fs.StringVar(&o.host, "host", "", "")
		fs.StringVar(&o.url, "url", "", "")
		fs.StringVar(&o.remotePath, "remote-path", "", "")
		fs.BoolVar(&o.force, "force", false, "")
	case "pack":
		fs.StringVar(&o.url, "url", "", "")
		fs.StringVar(&o.in, "in", "", "")
		fs.StringVar(&o.file, "file", "", "")
		fs.StringVar(&o.key, "key", "", "")
	case "links":
		fs.StringVar(&o.url, "url", "", "")
		fs.StringVar(&o.in, "in", "", "")
		fs.StringVar(&o.key, "key", "", "")
	case "push":
		fs.StringVar(&o.host, "host", "", "")
		fs.StringVar(&o.remotePath, "remote-path", "", "")
		fs.StringVar(&o.file, "file", "", "")
		fs.BoolVar(&o.yes, "yes", false, "")
		fs.BoolVar(&o.yes, "y", false, "")
	case "publish":
		fs.StringVar(&o.host, "host", "", "")
		fs.StringVar(&o.url, "url", "", "")
		fs.StringVar(&o.remotePath, "remote-path", "", "")
		fs.StringVar(&o.file, "file", "", "")
		fs.StringVar(&o.key, "key", "", "")
		fs.StringVar(&o.graph, "graph", "", "")
		fs.StringVar(&o.configs, "configs", "", "")
		fs.BoolVar(&o.offline, "offline", false, "")
		fs.BoolVar(&o.yes, "yes", false, "")
		fs.BoolVar(&o.yes, "y", false, "")
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q\n\n%s", fs.Arg(0), bundleUsage)
	}
	return o, nil
}

// bundleCommand is `proxygen bundle <command>`: publishing the encrypted bundle that bundle-server serves.
func bundleCommand(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "help" {
		fmt.Println(bundleUsage)
		return nil
	}
	sub := args[0]
	switch sub {
	case "publish", "pack", "push", "links", "init":
	default:
		if sub == "-h" || sub == "--help" || sub == "-help" {
			fmt.Println(bundleUsage)
			return nil
		}
		return fmt.Errorf("unknown bundle command %q\n\n%s", sub, bundleUsage)
	}
	o, err := parseBundleFlags(sub, args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Println(bundleUsage)
			return nil
		}
		return err
	}
	home, err := store.Home()
	if err != nil {
		return err
	}
	settingsPath := store.BundleSettingsPath(home)
	if sub == "init" {
		return bundleInit(settingsPath, o)
	}
	settings, err := bundle.ReadSettings(settingsPath)
	if err != nil {
		return err
	}
	for _, v := range []struct {
		value string
		into  *string
	}{{o.host, &settings.Host}, {o.url, &settings.URL}, {o.remotePath, &settings.RemotePath}} {
		if v.value != "" {
			*v.into = v.value
		}
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	in := cmp.Or(o.in, store.OutDir(home))
	file := cmp.Or(o.file, store.BundleTextPath(home))
	key := cmp.Or(o.key, store.KeyPath(home))

	switch sub {
	case "pack":
		return bundlePack(in, key, file, settings)
	case "links":
		return bundleLinks(in, key, settings)
	case "push":
		return bundlePush(ctx, file, settings, o.yes)
	default: // publish
		return bundlePublish(ctx, home, key, file, settings, o)
	}
}

func bundleInit(path string, o *bundleOptions) error {
	if _, err := os.Stat(path); err == nil && !o.force {
		return fmt.Errorf("%s already exists (edit it by hand, or pass --force to replace it)", path)
	}
	settings := bundle.Settings{Host: o.host, URL: o.url, RemotePath: o.remotePath}
	if err := bundle.WriteSettings(path, settings); err != nil {
		return err
	}
	fmt.Println("wrote", path)
	if settings.Host == "" || settings.URL == "" {
		fmt.Println("Fill in \"host\" (the ssh alias of the bundle server) and \"url\" (its public address) before publishing.")
	}
	return nil
}

func bundlePack(in, key, file string, settings bundle.Settings) error {
	built, err := bundle.Build(in, key, file)
	if err != nil {
		return err
	}
	if built.KeyCreated {
		fmt.Fprintf(os.Stderr, "created %s (new random tokens; copy the old ones in if clients already use them)\n", key)
	}
	for _, name := range built.Missing {
		fmt.Fprintf(os.Stderr, "warning: %s/ has no SPECIFIC_TOKEN in %s; its files are encrypted only by AUTH_TOKEN\n", name, key)
	}
	fmt.Fprintf(os.Stderr, "encrypted %d files from %s into %s\n\n", len(built.Files), in, file)
	return printLinks(settings.URL, built.Key, built.Files)
}

func bundleLinks(in, key string, settings bundle.Settings) error {
	if _, err := os.Stat(key); err != nil {
		return fmt.Errorf("no tokens yet (%s); run \"proxygen bundle pack\" first", key)
	}
	k, _, err := bundle.LoadOrCreateKey(key, in)
	if err != nil {
		return err
	}
	files, err := bundle.Files(in)
	if err != nil {
		return err
	}
	return printLinks(settings.URL, k, files)
}

func printLinks(base string, key bundle.Key, files []string) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PATH\tURL")
	for _, link := range bundle.Links(base, key, files) {
		fmt.Fprintf(w, "%s\t%s\n", link.Path, link.URL)
	}
	return w.Flush()
}

func requireHost(settings bundle.Settings) error {
	if settings.Host == "" {
		return errors.New("no bundle server: set \"host\" in the bundle settings or pass --host (\"proxygen bundle init --host <ssh alias> --url <address>\")")
	}
	return nil
}

func bundlePush(ctx context.Context, file string, settings bundle.Settings, yes bool) error {
	if err := requireHost(settings); err != nil {
		return err
	}
	text, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s does not exist; run \"proxygen bundle pack\" first", file)
	}
	if err != nil {
		return err
	}
	return pushText(ctx, string(text), settings, yes)
}

// bundleReloadWait is how long the bundle server is given to re-read its file before afterUpdate starts. The server
// reloads on a timer (2s by default), so an update started the instant the upload finishes can still serve the
// previous bundle. Tests set it to zero.
var bundleReloadWait = 3 * time.Second

// pushText replaces the bundle on the server, after confirmation: every client link serves the new content at once.
func pushText(ctx context.Context, text string, settings bundle.Settings, yes bool) error {
	remote := settings.Remote()
	if err := confirm(fmt.Sprintf("Replace the bundle at %s:%s (%d bytes)? Clients get the new content at once.", settings.Host, remote, len(text)), yes); err != nil {
		return err
	}
	if err := ops.PushFile(ctx, bundleRemote(settings.Host), remote, text); err != nil {
		return err
	}
	fmt.Printf("uploaded to %s:%s\n", settings.Host, remote)
	if len(settings.AfterUpdate) > 0 {
		fmt.Printf("waiting %s for bundle-server to reload before afterUpdate\n", bundleReloadWait)
		select {
		case <-time.After(bundleReloadWait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return runAfterUpdate(ctx, settings.AfterUpdate)
}

// runAfterUpdate runs the afterUpdate commands from the bundle settings with sh, in order, once the upload has succeeded. A failure
// stops the list and is reported as an error, but the bundle is already on the server by then.
func runAfterUpdate(ctx context.Context, commands []string) error {
	for _, command := range commands {
		fmt.Printf("running afterUpdate: %s\n", command)
		result, err := ops.Run(ctx, nil, "", "sh", "-c", command)
		if err != nil {
			return fmt.Errorf("afterUpdate %q: %w (the bundle was already uploaded)", command, err)
		}
		fmt.Print(result.Stdout)
		fmt.Fprint(os.Stderr, result.Stderr)
		if result.Code != 0 {
			return fmt.Errorf("afterUpdate %q exited with status %d (the bundle was already uploaded)", command, result.Code)
		}
	}
	return nil
}

// leftovers are the packed files that this run did not generate: what stays behind in the output folder after a node,
// config, or output was removed.
func leftovers(packed []string, result *graph.CompileResult, configPaths []string) []string {
	generated := map[string]bool{}
	for _, f := range result.Files {
		generated[f.Path] = true
	}
	for _, p := range configPaths {
		generated["configs/"+p] = true
	}
	var stale []string
	for _, name := range packed {
		if !generated[name] {
			stale = append(stale, name)
		}
	}
	return stale
}

// bundlePublish does the whole update in one go (generate, configs, pack, upload): it refreshes every
// output from the graph and the configs file, packs the output folder and replaces the bundle on the server.
func bundlePublish(ctx context.Context, home, key, file string, settings bundle.Settings, o *bundleOptions) error {
	if err := requireHost(settings); err != nil {
		return err // before anything is written
	}
	graphPath, err := filepath.Abs(cmp.Or(o.graph, store.GraphPath(home)))
	if err != nil {
		return err
	}
	result, err := build(graphPath)
	if err != nil {
		return err
	}
	if err := generate(result, graphPath, home, &options{}); err != nil {
		return err
	}
	out := store.OutDir(home)

	configsPath, err := filepath.Abs(cmp.Or(o.configs, store.ConfigsPath(home)))
	if err != nil {
		return err
	}
	set, err := store.ReadConfigs(configsPath)
	if err != nil {
		return err
	}
	var configPaths []string
	if len(set.Nodes) > 0 { // the configs go in the bundle too, next to the server and client folders
		configPaths, err = renderConfigsWritten(ctx, configsPath, store.CacheDir(home), &options{out: filepath.Join(out, "configs"), offline: o.offline})
		if err != nil {
			return err
		}
	}

	built, err := bundle.Build(out, key, file)
	if err != nil {
		return err
	}
	if built.KeyCreated {
		fmt.Fprintf(os.Stderr, "created %s (new random tokens; copy the old ones in if clients already use them)\n", key)
	}
	for _, name := range built.Missing {
		fmt.Fprintf(os.Stderr, "warning: %s/ has no SPECIFIC_TOKEN in %s; its files are encrypted only by AUTH_TOKEN\n", name, key)
	}
	fmt.Fprintf(os.Stderr, "encrypted %d files from %s into %s\n", len(built.Files), out, file)
	if stale := leftovers(built.Files, result, configPaths); len(stale) > 0 {
		fmt.Fprintf(os.Stderr, "warning: %d packed file(s) were not generated just now, e.g. from a removed node (delete them from %s if they should not be published): %s\n", len(stale), out, strings.Join(stale[:min(len(stale), 5)], ", "))
	}

	if err := pushText(ctx, built.Text, settings, o.yes); err != nil {
		return err
	}
	fmt.Println()
	return printLinks(settings.URL, built.Key, built.Files)
}
