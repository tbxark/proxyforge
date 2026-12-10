package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tbxark/proxyforge/internal/configs"
	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/store"
)

func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PROXYGEN_HOME", dir)
	return dir
}

func TestGenerateWritesEveryFileUnderTheConfigDirectoryByDefault(t *testing.T) {
	dir := home(t)
	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"generate"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	for _, want := range []string{"server/hk/sing-box/config.json", "server/sg/sing-box/config.json", "client/sing-box/main.json", "client/clash/main.yaml", "client/surge/main.conf"} {
		path := filepath.Join(dir, "out", filepath.FromSlash(want))
		info, err := os.Stat(path)
		if err != nil {
			t.Errorf("missing %s", want)
			continue
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v (the files contain passwords)", want, info.Mode().Perm())
		}
	}
	out := filepath.Join(t.TempDir(), "custom")
	if code := run(context.Background(), []string{"generate", "--out", out}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "client", "clash", "main.yaml")); err != nil {
		t.Error("--out was ignored")
	}
}

func TestCommandsRefuseAGraphWithErrorsAndAMissingFile(t *testing.T) {
	dir := home(t)
	if code := run(context.Background(), []string{"generate"}); code == 0 {
		t.Error("a missing graph file must fail")
	}
	g := graph.Sample()
	g.Nodes[0].Proxy().Password = ""
	if err := store.Write(store.GraphPath(dir), g); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"generate"}); code == 0 {
		t.Error("a graph with errors must fail")
	}
	if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
		t.Error("nothing may be written from an invalid graph")
	}
	if code := run(context.Background(), []string{"deploy", "--yes"}); code == 0 {
		t.Error("deploy must refuse too")
	}
}

func TestUnknownCommandsAndFlagsFail(t *testing.T) {
	home(t)
	if run(context.Background(), []string{"frobnicate"}) == 0 || run(context.Background(), []string{"generate", "--nope"}) == 0 || run(context.Background(), []string{"generate", "extra"}) == 0 {
		t.Error("should fail")
	}
	if run(context.Background(), []string{"help"}) != 0 || run(context.Background(), []string{"generate", "-h"}) != 0 {
		t.Error("help is not an error")
	}
}

func TestSplitList(t *testing.T) {
	if got := strings.Join(splitList(" us, sg ,,jp"), "|"); got != "us|sg|jp" {
		t.Errorf("got %q", got)
	}
	if splitList("") != nil {
		t.Error("empty")
	}
}

func TestGenerateAlsoWritesToTheDirectoriesOfOutputNodesUnlessOutIsGiven(t *testing.T) {
	dir := home(t)
	custom := t.TempDir()
	g := graph.Sample()
	for _, n := range g.Nodes {
		if s, ok := n.Data.(*graph.SubscriptionData); ok {
			s.Dir = custom
		}
	}
	if err := store.Write(store.GraphPath(dir), g); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"generate"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	for _, want := range []string{"main.json", "main.yaml", "main.conf"} {
		if _, err := os.Stat(filepath.Join(custom, want)); err != nil {
			t.Errorf("missing %s in the node's directory", want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "client", "clash", "main.yaml")); err != nil {
		t.Error("the default out directory still gets everything")
	}
	other := t.TempDir()
	_ = os.RemoveAll(custom)
	if code := run(context.Background(), []string{"generate", "--out", other}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if _, err := os.Stat(custom); err == nil {
		t.Error("with --out everything goes there and node directories are left alone")
	}
}

func writeConfigs(t *testing.T, dir string, set *configs.ConfigSet) {
	t.Helper()
	if err := store.WriteConfigs(store.ConfigsPath(dir), set); err != nil {
		t.Fatal(err)
	}
}

// configsFixture is a canvas with a text slot and a rules slot (a Clash template), and a config wired to a header.
func configsFixture(link string) *configs.ConfigSet {
	set := configs.EmptyConfigs()
	set.Templates = []*configs.Template{{
		Name: "clash", Format: configs.FormatClash,
		Body: "{{ .Slots.header }}\nproviders: {{ .Slots.sub.URL }}\n{{ .Slots.rules.Clash }}\n",
		Slots: []configs.Slot{
			{Name: "header", Kind: configs.SlotText, Default: "default header"},
			{Name: "sub", Kind: configs.SlotLink, Format: configs.FormatClash, Default: link},
			{Name: "rules", Kind: configs.SlotRules, Default: "RULE-SET,https://example.com/Surge/Google.list,Proxy"},
		},
	}}
	set.Nodes = []*configs.ConfigNode{
		{ID: "t1", Type: configs.ConfigText, Data: &configs.TextData{Name: "mac", Text: "mac header"}},
		{ID: "c1", Type: configs.ConfigConfig, Data: &configs.ConfigData{Name: "clash-mac", Template: "clash", Out: "clash/mac.yaml"}},
		{ID: "c2", Type: configs.ConfigConfig, Data: &configs.ConfigData{Name: "clash-default", Template: "clash", Out: "clash/default.yaml"}},
	}
	set.Edges = []configs.Edge{{ID: "e1", Source: "t1", SourceHandle: "out", Target: "c1", TargetHandle: "header"}}
	return set
}

func TestConfigsRendersTheCanvasWithoutTheProxyGraph(t *testing.T) {
	dir := home(t) // note: no graph.json at all
	writeConfigs(t, dir, configsFixture("https://example.com/airport"))
	if code := run(context.Background(), []string{"configs"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	data, err := os.ReadFile(filepath.Join(dir, "out", "configs", "clash", "mac.yaml"))
	if err != nil || !strings.HasPrefix(string(data), "mac header\nproviders: https://example.com/airport\nrule-providers:") {
		t.Fatalf("%v\n%s", err, data)
	}
	data, err = os.ReadFile(filepath.Join(dir, "out", "configs", "clash", "default.yaml"))
	if err != nil || !strings.HasPrefix(string(data), "default header\n") {
		t.Fatalf("an unwired slot uses its default: %v\n%s", err, data)
	}
	info, err := os.Stat(filepath.Join(dir, "out", "configs", "clash", "mac.yaml"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v (the files can hold secrets)", err, info)
	}

	// --out wins over the file's directory, and --only picks by name.
	out := filepath.Join(t.TempDir(), "custom")
	if code := run(context.Background(), []string{"configs", "--only", "clash-default", "--out", out}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "clash", "default.yaml")); err != nil {
		t.Error("--out was ignored")
	}
	if _, err := os.Stat(filepath.Join(out, "clash", "mac.yaml")); err == nil {
		t.Error("--only did not limit what was written")
	}
	if code := run(context.Background(), []string{"configs", "--only", "nope"}); code == 0 {
		t.Error("an unknown config name must fail")
	}
}

func TestConfigsFetchesSingboxLinksAndOfflineUsesWhatWasFetched(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"outbounds":[{"type":"direct","tag":"One"}]}`))
	}))
	defer srv.Close()
	dir := home(t)
	set := configs.EmptyConfigs()
	set.Templates = []*configs.Template{{Name: "sb", Format: configs.FormatSingbox, Body: `{"names": {{ json .Slots.l.Names }}}`,
		Slots: []configs.Slot{{Name: "l", Kind: configs.SlotLink, Format: configs.FormatSingbox, Default: srv.URL + "/sub"}}}}
	set.Nodes = []*configs.ConfigNode{{ID: "c", Type: configs.ConfigConfig, Data: &configs.ConfigData{Name: "sb", Template: "sb", Out: "sb.json"}}}
	writeConfigs(t, dir, set)

	if code := run(context.Background(), []string{"configs", "--offline"}); code == 0 {
		t.Fatal("offline with nothing fetched must fail")
	}
	if code := run(context.Background(), []string{"configs"}); code != 0 || hits != 1 {
		t.Fatalf("exit code %d, %d requests", code, hits)
	}
	if code := run(context.Background(), []string{"configs", "--offline"}); code != 0 || hits != 1 {
		t.Fatalf("exit code %d, %d requests (offline must not go to the network)", code, hits)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "out", "configs", "sb.json"))
	if !strings.Contains(string(data), `"One"`) {
		t.Fatalf("%s", data)
	}
}

func TestConfigsWritesNothingWhenOneOfThemFails(t *testing.T) {
	dir := home(t)
	set := configsFixture("https://example.com/airport")
	set.Templates[0].Body = "{{ .Slots.nope }}"
	set.Nodes = append(set.Nodes, &configs.ConfigNode{ID: "c3", Type: configs.ConfigConfig, Data: &configs.ConfigData{Name: "fine", Template: "ok", Out: "fine.txt"}})
	set.Templates = append(set.Templates, &configs.Template{Name: "ok", Format: configs.FormatSurge, Body: "fine"})
	writeConfigs(t, dir, set)
	if code := run(context.Background(), []string{"configs"}); code == 0 {
		t.Fatal("a config that does not render must fail the command")
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "configs", "fine.txt")); err == nil {
		t.Error("a half-broken set must not be written")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = w
	code := run(context.Background(), []string{"configs", "--stdout"})
	_ = w.Close()
	os.Stdout = oldStdout
	out, _ := io.ReadAll(r)
	_ = r.Close()
	if code == 0 {
		t.Fatal("--stdout with a failing config must fail")
	}
	if len(out) != 0 {
		t.Errorf("--stdout wrote partial output on failure: %q", out)
	}
}

func TestRollbackRefusesDryRunBeforeTouchingAnyServer(t *testing.T) {
	dir := home(t)
	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStderr := os.Stderr
	os.Stderr = w
	code := run(context.Background(), []string{"rollback", "--dry-run"})
	_ = w.Close()
	os.Stderr = oldStderr
	errOut, _ := io.ReadAll(r)
	_ = r.Close()
	if code == 0 {
		t.Error("rollback has nothing to preview; --dry-run must be refused")
	}
	if !strings.Contains(string(errOut), "use deploy --dry-run") {
		t.Errorf("expected guidance error mentioning deploy --dry-run, got %q", errOut)
	}
}

func TestTestFailsWhenFilterMatchesNoNodes(t *testing.T) {
	dir := home(t)
	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"test", "--node", "does-not-exist"}); code == 0 {
		t.Fatal("test with unmatched --node filter must fail")
	}
	if code := run(context.Background(), []string{"test", "--server", "no-such-server"}); code == 0 {
		t.Fatal("test with unmatched --server filter must fail")
	}
}

func TestServeListensOnEphemeralPortAndClosesSSEOnCancel(t *testing.T) {
	dir := home(t)
	graphPath := store.GraphPath(dir)
	if err := store.Write(graphPath, graph.Sample()); err != nil {
		t.Fatal(err)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = w.Close()
		_ = r.Close()
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- serveWith(ctx, graphPath, &options{addr: "127.0.0.1:0"}, w)
	}()

	urlCh := make(chan string, 1)
	urlRe := regexp.MustCompile(`http://127\.0\.0\.1:\d+/`)
	go func() {
		br := bufio.NewReader(r)
		for {
			line, err := br.ReadString('\n')
			if m := urlRe.FindString(line); m != "" {
				urlCh <- m
				_, _ = io.Copy(io.Discard, br)
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var baseURL string
	select {
	case baseURL = <-urlCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for serve URL")
	}

	resp, err := http.Get(baseURL + "api/events")
	if err != nil {
		t.Fatalf("GET /api/events failed (ephemeral host allowlist broken?): %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE response = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	cancel()
	select {
	case err := <-serveDone:
		_ = w.Close()
		if err != nil {
			t.Fatalf("serve returned error after cancel: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serve did not shut down promptly with active SSE client")
	}
}

func TestCommandsRejectFlagsBelongingToOtherCommands(t *testing.T) {
	cases := [][]string{
		{"status", "--dry-run"},
		{"generate", "--only", "foo"},
		{"deploy", "--offline"},
		{"configs", "--server", "hk"},
		{"path", "--graph", "x"},
		{"doctor", "--stdout"},
	}
	for _, args := range cases {
		if code := run(context.Background(), args); code == 0 {
			t.Errorf("%v unexpectedly succeeded", args)
		}
	}
}
