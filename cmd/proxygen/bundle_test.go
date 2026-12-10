package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/bundle"
	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/store"
)

// opened is a file of the bundle, decrypted with the token of its folder.
func opened(t *testing.T, text string, key bundle.Key, path string) string {
	t.Helper()
	entries, err := bundle.Unpack(text, key.AuthToken)
	if err != nil {
		t.Fatal(err)
	}
	sealed, ok := entries[path]
	if !ok {
		t.Fatalf("%s is not in the bundle (it has %d files)", path, len(entries))
	}
	content, err := bundle.Decrypt(sealed.Content, key.SpecificToken[strings.SplitN(path, "/", 2)[0]+"/"])
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestBundleInitWritesSettingsAndRefusesToReplaceThemWithoutForce(t *testing.T) {
	dir := home(t)
	if code := run(context.Background(), []string{"bundle", "init", "--host", "nodes", "--url", "https://nodes.example.com"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	got, err := bundle.ReadSettings(store.BundleSettingsPath(dir))
	if err != nil || got.Host != "nodes" || got.URL != "https://nodes.example.com" || got.Remote() != bundle.DefaultRemotePath {
		t.Fatalf("settings %+v, %v", got, err)
	}
	if run(context.Background(), []string{"bundle", "init", "--host", "other"}) == 0 {
		t.Error("init must not replace bundle.json silently")
	}
	if run(context.Background(), []string{"bundle", "init", "--host", "other", "--force"}) != 0 {
		t.Error("--force replaces it")
	}
	if run(context.Background(), []string{"bundle", "init", "--host", "-oProxyCommand=x", "--force"}) == 0 {
		t.Error("an ssh alias that looks like an option must be refused")
	}
}

func TestBundlePackEncryptsTheOutputFolderAndLinksListItsFiles(t *testing.T) {
	dir := home(t)
	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"generate"}); code != 0 {
		t.Fatalf("generate: %d", code)
	}
	if code := run(context.Background(), []string{"bundle", "pack", "--url", "https://nodes.example.com"}); code != 0 {
		t.Fatalf("pack: %d", code)
	}
	key, _, err := bundle.LoadOrCreateKey(store.KeyPath(dir), store.OutDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(store.BundleTextPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := bundle.Unpack(string(text), key.AuthToken)
	if err != nil || entries["client/clash/main.yaml"].Content == "" {
		t.Fatalf("the bundle does not hold the generated files: %v, %d entries", err, len(entries))
	}
	if code := run(context.Background(), []string{"bundle", "links"}); code != 0 {
		t.Errorf("links: %d", code)
	}
}

func TestBundlePublishRefreshesEverythingAndReplacesTheRemoteText(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := home(t)
	remote := filepath.Join(t.TempDir(), "bundle.txt")
	bundleRemote = func(string) ops.Remote { return ops.Local(nil) } // the "server" is this machine
	t.Cleanup(func() { bundleRemote = ops.SSH })

	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	// Without a host nothing may be written.
	if run(context.Background(), []string{"bundle", "publish", "--yes"}) == 0 {
		t.Fatal("publish without a bundle server must fail")
	}
	if _, err := os.Stat(store.OutDir(dir)); err == nil {
		t.Error("publish wrote files before it knew where to publish")
	}
	settings := bundle.Settings{Host: "local", URL: "https://nodes.example.com", RemotePath: remote}
	if err := bundle.WriteSettings(store.BundleSettingsPath(dir), settings); err != nil {
		t.Fatal(err)
	}
	// Without --yes a non-interactive run must not publish.
	if run(context.Background(), []string{"bundle", "publish"}) == 0 {
		t.Fatal("publish needs a confirmation or --yes")
	}
	if _, err := os.Stat(remote); err == nil {
		t.Fatal("published without confirmation")
	}
	if code := run(context.Background(), []string{"bundle", "publish", "--yes"}); code != 0 {
		t.Fatalf("publish: %d", code)
	}
	key, _, err := bundle.LoadOrCreateKey(store.KeyPath(dir), store.OutDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(remote)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(opened(t, string(text), key, "client/sing-box/main.json"), "outbounds") {
		t.Fatal("the remote bundle is not the generated one")
	}

	// A change in the graph reaches the server with one command.
	g := graph.Sample()
	g.Nodes[0].Proxy().Password = "changed-password"
	if err := store.Write(store.GraphPath(dir), g); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"bundle", "publish", "--yes"}); code != 0 {
		t.Fatalf("second publish: %d", code)
	}
	text, _ = os.ReadFile(remote)
	if !strings.Contains(opened(t, string(text), key, "client/sing-box/main.json"), "changed-password") {
		t.Error("the new password did not reach the bundle")
	}
}

func TestBundlePublishIncludesTheRenderedConfigs(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := home(t)
	remote := filepath.Join(t.TempDir(), "bundle.txt")
	bundleRemote = func(string) ops.Remote { return ops.Local(nil) }
	t.Cleanup(func() { bundleRemote = ops.SSH })
	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	set := `{"version":1,"dir":"","templates":[{"name":"t","format":"surge","body":"[Proxy]\n{{ .Slots.hello }}","slots":[{"name":"hello","kind":"text","default":"x"}]}],` +
		`"nodes":[{"id":"c1","type":"config","position":{"x":0,"y":0},"data":{"name":"c","template":"t","out":"surge/c.conf"}}],"edges":[]}`
	var check any
	if err := json.Unmarshal([]byte(set), &check); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.ConfigsPath(dir), []byte(set), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := bundle.WriteSettings(store.BundleSettingsPath(dir), bundle.Settings{Host: "local", RemotePath: remote}); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"bundle", "publish", "--yes", "--offline"}); code != 0 {
		t.Fatalf("publish: %d", code)
	}
	key, _, _ := bundle.LoadOrCreateKey(store.KeyPath(dir), store.OutDir(dir))
	text, _ := os.ReadFile(remote)
	if !strings.Contains(opened(t, string(text), key, "configs/surge/c.conf"), "[Proxy]") {
		t.Fatal("the rendered config is not in the bundle")
	}
}

func TestAfterUpdateRunsOnlyAfterTheBundleIsUploaded(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	oldWait := bundleReloadWait
	bundleReloadWait = 0 // the tests do not run a bundle server that could be waited for
	t.Cleanup(func() { bundleReloadWait = oldWait })
	dir := home(t)
	remote := filepath.Join(t.TempDir(), "bundle.txt")
	marker := filepath.Join(t.TempDir(), "marker")
	bundleRemote = func(string) ops.Remote { return ops.Local(nil) }
	t.Cleanup(func() { bundleRemote = ops.SSH })
	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	settings := bundle.Settings{Host: "local", URL: "https://nodes.example.com", RemotePath: remote,
		AfterUpdate: []string{"echo first >> " + marker, "echo second >> " + marker}}
	if err := bundle.WriteSettings(store.BundleSettingsPath(dir), settings); err != nil {
		t.Fatal(err)
	}

	// Refused confirmation means no upload, so the hook must not run either.
	if run(context.Background(), []string{"bundle", "publish"}) == 0 {
		t.Fatal("publish needs a confirmation or --yes")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the hook ran without an upload")
	}

	if code := run(context.Background(), []string{"bundle", "publish", "--yes"}); code != 0 {
		t.Fatalf("publish: %d", code)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "first\nsecond\n" {
		t.Fatalf("the hooks did not run once, in order: %q, %v", got, err)
	}

	// A failing hook is an error, but the bundle stays uploaded.
	settings.AfterUpdate = []string{"exit 3", "echo never >> " + marker}
	if err := bundle.WriteSettings(store.BundleSettingsPath(dir), settings); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(remote); err != nil {
		t.Fatal(err)
	}
	if run(context.Background(), []string{"bundle", "push", "--yes"}) == 0 {
		t.Fatal("a failing hook must make the command fail")
	}
	if _, err := os.Stat(remote); err != nil {
		t.Error("the bundle was not uploaded before the hook ran")
	}
	if got, _ := os.ReadFile(marker); strings.Contains(string(got), "never") {
		t.Error("a command after a failing one ran")
	}
}

func TestLeftoversAreThePackedFilesThisRunDidNotGenerate(t *testing.T) {
	result := &graph.CompileResult{Files: []graph.GeneratedFile{{Path: "client/a.yaml"}, {Path: "server/us/config.json"}}}
	got := leftovers([]string{"client/a.yaml", "client/old.yaml", "configs/x.conf", "configs/old.conf", "server/us/config.json", "server/gone/config.json"}, result, []string{"x.conf"})
	if strings.Join(got, ",") != "client/old.yaml,configs/old.conf,server/gone/config.json" {
		t.Errorf("leftovers = %v", got)
	}
}

func TestBundleSubcommandsRejectUnrelatedFlags(t *testing.T) {
	home(t)
	for _, args := range [][]string{
		{"bundle", "publish", "--in", "/tmp/x"},
		{"bundle", "init", "--yes"},
		{"bundle", "links", "--force"},
		{"bundle", "pack", "--offline"},
		{"bundle", "push", "--graph", "x"},
	} {
		if code := run(context.Background(), args); code == 0 {
			t.Errorf("%v unexpectedly succeeded", args)
		}
	}
}
