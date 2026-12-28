package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/probe"
	"github.com/tbxark/proxyforge/internal/store"
)

type fixture struct {
	t         *testing.T
	statePath string
	ts        *httptest.Server
	started   chan string
	release   chan struct{}
}

// gatedRemote accepts everything, but holds every command until the test releases it.
func (f *fixture) gatedRemote() ops.Remote {
	return func(ctx context.Context, script, stdin string) (ops.Result, error) {
		select {
		case f.started <- strings.SplitN(script, "\n", 2)[0]:
		default:
		}
		<-f.release
		return ops.Result{Stdout: "ok"}, nil
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, statePath: filepath.Join(t.TempDir(), "graph.json"), started: make(chan string, 100), release: make(chan struct{})}
	h := New(Options{
		StatePath: f.statePath,
		Deps: ops.Deps{
			RemoteFor: func(string) ops.Remote { return f.gatedRemote() },
			Probe:     func(context.Context, []graph.ClientNode) ([]probe.Result, error) { return nil, nil },
		},
		PollInterval: 20 * time.Millisecond,
	})
	f.ts = httptest.NewServer(h)
	t.Cleanup(func() {
		select {
		case <-f.release:
		default:
			close(f.release)
		}
		f.ts.Close()
	})
	return f
}

func (f *fixture) open() { close(f.release) }

func jobGraph(ssh, password string) *graph.Graph {
	b := &graph.Builder{}
	jp := b.Add(graph.KindServer, func(d any) {
		s := d.(*graph.ServerData)
		s.Name, s.Domain, s.SSH = "JP", "jp.example.com", ssh
	})
	proxy := b.Add(graph.KindProxy, func(d any) {
		p := d.(*graph.ProxyData)
		p.Protocol, p.Password, p.Ports = "trojan", password, "8400"
	})
	b.Link(proxy, "deploy", jp, "in")
	return b.Graph()
}

func (f *fixture) do(method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	f.t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		data, _ := json.Marshal(b)
		reader = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, f.ts.URL+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res, data
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("not JSON: %s", data)
	}
	return m
}

func (f *fixture) put(state any, base string, headers map[string]string) (*http.Response, map[string]any) {
	res, data := f.do("PUT", "/api/state", map[string]any{"state": state, "baseRevision": base}, headers)
	return res, decode(f.t, data)
}

// ---- state file

func TestStateIsEmptyWhenTheFileDoesNotExistYet(t *testing.T) {
	f := newFixture(t)
	res, data := f.do("GET", "/api/state", nil, nil)
	body := decode(t, data)
	if res.StatusCode != 200 || body["revision"] != "missing" || body["path"] != f.statePath {
		t.Fatalf("%d %v", res.StatusCode, body)
	}
	if nodes := body["state"].(map[string]any)["nodes"].([]any); len(nodes) != 0 {
		t.Errorf("nodes = %v", nodes)
	}
}

func TestStateWritesThenAcceptsTheNextWriteOnTheNewRevision(t *testing.T) {
	f := newFixture(t)
	res, body := f.put(graph.Sample(), "missing", nil)
	if res.StatusCode != 200 {
		t.Fatalf("%d %v", res.StatusCode, body)
	}
	saved, err := store.Read(f.statePath)
	if err != nil || len(saved.Nodes) < 5 {
		t.Fatalf("saved = %v err=%v", saved, err)
	}
	if info, _ := os.Stat(f.statePath); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v (the file holds passwords)", info.Mode().Perm())
	}
	if res, _ := f.put(graph.Sample(), body["revision"].(string), nil); res.StatusCode != 200 {
		t.Errorf("second write: %d", res.StatusCode)
	}
}

func TestStateRejectsAStaleRevisionSoEditorChangesAreNotLost(t *testing.T) {
	f := newFixture(t)
	f.put(graph.Sample(), "missing", nil)
	if res, _ := f.put(graph.Sample(), "missing", nil); res.StatusCode != 409 {
		t.Errorf("status = %d", res.StatusCode)
	}
}

func TestStateReportsABrokenFileInsteadOfReplacingIt(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(f.statePath, []byte("{ not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, data := f.do("GET", "/api/state", nil, nil)
	body := decode(t, data)
	if res.StatusCode != 422 || !strings.Contains(body["error"].(string), "graph.json") {
		t.Errorf("%d %v", res.StatusCode, body)
	}
	if got, _ := os.ReadFile(f.statePath); string(got) != "{ not json" {
		t.Errorf("file = %q", got)
	}
}

func TestStateRejectsAnInvalidShape(t *testing.T) {
	f := newFixture(t)
	if res, _ := f.put(map[string]any{"version": 1}, "missing", nil); res.StatusCode != 400 {
		t.Errorf("status = %d", res.StatusCode)
	}
}

func TestStateRefusesForeignHostsAndCrossOriginWrites(t *testing.T) {
	f := newFixture(t)
	// a DNS-rebinding page sends its own name as the Host header
	if res, _ := f.do("GET", "/api/state", nil, map[string]string{"Host": "evil.example.com"}); res.StatusCode != 403 {
		t.Errorf("foreign host: %d", res.StatusCode)
	}
	if res, _ := f.put(graph.Sample(), "missing", map[string]string{"Origin": "http://evil.example.com"}); res.StatusCode != 403 {
		t.Errorf("cross-origin: %d", res.StatusCode)
	}
	if res, _ := f.do("POST", "/api/jobs", `{"kind":"deploy"}`, map[string]string{"Host": "evil.example.com"}); res.StatusCode != 403 {
		t.Errorf("job from a foreign host: %d", res.StatusCode)
	}
	if _, err := os.Stat(f.statePath); err == nil {
		t.Error("nothing should have been written")
	}
}

func TestStatePushesARevisionOverSSEWhenTheFileChangesOnDisk(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.ts.URL+"/api/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	next := func() string {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		_, _ = reader.ReadString('\n')
		return strings.TrimSpace(line)
	}
	if got := next(); got != "data: missing" {
		t.Fatalf("first = %q", got)
	}
	time.AfterFunc(50*time.Millisecond, func() { _ = os.WriteFile(f.statePath, []byte("{}"), 0o600) })
	if got := next(); !strings.HasPrefix(got, "data: ") || got == "data: missing" {
		t.Errorf("second = %q", got)
	}
}

// ---- compile / parse

func TestCompileRendersAnUnsavedGraph(t *testing.T) {
	f := newFixture(t)
	res, data := f.do("POST", "/api/compile", jobGraph("jp", "pw"), nil)
	body := decode(t, data)
	if res.StatusCode != 200 || len(body["files"].([]any)) != 1 || len(body["deployments"].([]any)) != 1 {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	res, data = f.do("POST", "/api/compile", jobGraph("jp", ""), nil)
	body = decode(t, data)
	if res.StatusCode != 200 || len(body["files"].([]any)) != 0 || !strings.Contains(string(data), "password is required") {
		t.Errorf("a graph with errors yields issues and no files: %s", data)
	}
	if res, _ := f.do("POST", "/api/compile", `{"version":1}`, nil); res.StatusCode != 400 {
		t.Errorf("bad graph: %d", res.StatusCode)
	}
}

func TestParseNormalisesAnImportedGraph(t *testing.T) {
	f := newFixture(t)
	res, data := f.do("POST", "/api/parse", `{"version":2,"nodes":[{"id":"g","type":"split","data":{"name":"x","stale":1}}],"edges":[]}`, nil)
	if res.StatusCode != 200 || !strings.Contains(string(data), `"type":"split"`) || strings.Contains(string(data), "stale") {
		t.Errorf("%d %s", res.StatusCode, data)
	}
}

func TestSecretMakesACredentialOrSaysWhyNot(t *testing.T) {
	f := newFixture(t)
	res, data := f.do("GET", "/api/secret?kind=uuid", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(string(data), `"value":"`) {
		t.Errorf("uuid: %d %s", res.StatusCode, data)
	}
	if res, data := f.do("GET", "/api/secret?kind=nonsense", nil, nil); res.StatusCode != 400 {
		t.Errorf("unknown kind: %d %s", res.StatusCode, data)
	}
}

// ---- jobs

func (f *fixture) saveGraph(g *graph.Graph) {
	f.t.Helper()
	if err := store.Write(f.statePath, g); err != nil {
		f.t.Fatal(err)
	}
}

func eventsOf(t *testing.T, f *fixture, id string) []ops.JobEvent {
	t.Helper()
	res, err := http.Get(f.ts.URL + "/api/jobs/" + id + "/events") // the stream ends when the job is done
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var events []ops.JobEvent
	for _, chunk := range strings.Split(strings.TrimSpace(string(data)), "\n\n") {
		var e ops.JobEvent
		if err := json.Unmarshal([]byte(strings.TrimPrefix(chunk, "data: ")), &e); err != nil {
			t.Fatalf("chunk %q: %v", chunk, err)
		}
		events = append(events, e)
	}
	return events
}

func TestJobStartsFromTheGraphOnDiskAndStreamsProgressUntilDone(t *testing.T) {
	f := newFixture(t)
	f.saveGraph(jobGraph("jp", "pw"))
	f.open()
	res, data := f.do("POST", "/api/jobs", map[string]any{"kind": "deploy", "options": map[string]any{"firewall": false, "test": false}}, nil)
	if res.StatusCode != 202 {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	id := decode(t, data)["id"].(string)
	events := eventsOf(t, f, id)
	if events[0].Type != "start" || events[0].Kind != ops.KindDeploy {
		t.Errorf("first = %+v", events[0])
	}
	if last := events[len(events)-1]; last.Type != "done" || last.OK == nil || !*last.OK {
		t.Errorf("last = %+v", last)
	}
	uploaded := false
	for _, e := range events {
		uploaded = uploaded || (e.Type == "step" && e.Step == "upload" && e.Status == ops.StepOK)
	}
	if !uploaded {
		t.Error("no upload step")
	}
	time.Sleep(50 * time.Millisecond)
	_, data = f.do("GET", "/api/jobs/"+id, nil, nil)
	job := decode(t, data)
	if job["status"] != "done" || len(job["events"].([]any)) != len(events) {
		t.Errorf("job = %v", job)
	}
	// a client that connects after the job finished gets the same history
	if again := eventsOf(t, f, id); len(again) != len(events) {
		t.Errorf("replay = %d events, want %d", len(again), len(events))
	}
}

func TestJobsRunOneAtATime(t *testing.T) {
	f := newFixture(t)
	f.saveGraph(jobGraph("jp", "pw"))
	res, _ := f.do("POST", "/api/jobs", map[string]any{"kind": "deploy", "options": map[string]any{"firewall": false, "test": false}}, nil)
	if res.StatusCode != 202 {
		t.Fatalf("first: %d", res.StatusCode) // held at its first command by the gate
	}
	res, data := f.do("POST", "/api/jobs", map[string]any{"kind": "deploy"}, nil)
	if res.StatusCode != 409 || !strings.Contains(string(data), "still running") {
		t.Errorf("second: %d %s", res.StatusCode, data)
	}
	_, data = f.do("GET", "/api/jobs", nil, nil)
	var list []map[string]any
	_ = json.Unmarshal(data, &list)
	if len(list) != 1 || list[0]["status"] != "running" {
		t.Errorf("list = %v", list)
	}
}

func TestJobRefusesAGraphWithErrorsAndSaysWhy(t *testing.T) {
	f := newFixture(t)
	f.open()
	f.saveGraph(jobGraph("jp", "")) // a trojan node needs a password
	res, data := f.do("POST", "/api/jobs", map[string]any{"kind": "deploy"}, nil)
	if res.StatusCode != 422 || !strings.Contains(string(data), "password is required") {
		t.Errorf("%d %s", res.StatusCode, data)
	}
	select {
	case s := <-f.started:
		t.Errorf("a server was touched: %s", s)
	default:
	}
}

func TestJobRejectsUnknownServersBadKindsAndNothingToDeploy(t *testing.T) {
	f := newFixture(t)
	f.open()
	f.saveGraph(jobGraph("jp", "pw"))
	if res, _ := f.do("POST", "/api/jobs", map[string]any{"kind": "deploy", "options": map[string]any{"servers": []string{"nope"}}}, nil); res.StatusCode != 400 {
		t.Errorf("unknown server: %d", res.StatusCode)
	}
	if res, _ := f.do("POST", "/api/jobs", map[string]any{"kind": "launch-missiles"}, nil); res.StatusCode != 400 {
		t.Errorf("bad kind: %d", res.StatusCode)
	}
	f.saveGraph(jobGraph("", "pw"))
	res, data := f.do("POST", "/api/jobs", map[string]any{"kind": "deploy"}, nil)
	if res.StatusCode != 400 || !strings.Contains(string(data), "Nothing to deploy") {
		t.Errorf("nothing to deploy: %d %s", res.StatusCode, data)
	}
}

func TestJobsOnlyAcceptSameOriginJSON(t *testing.T) {
	f := newFixture(t)
	f.open()
	f.saveGraph(jobGraph("jp", "pw"))
	if res, _ := f.do("POST", "/api/jobs", map[string]any{"kind": "deploy"}, map[string]string{"Origin": "http://evil.example.com"}); res.StatusCode != 403 {
		t.Errorf("cross-origin: %d", res.StatusCode)
	}
	req, _ := http.NewRequest("POST", f.ts.URL+"/api/jobs", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "text/plain")
	res, _ := http.DefaultClient.Do(req)
	if res.StatusCode != 415 {
		t.Errorf("text/plain: %d", res.StatusCode)
	}
}

func TestUnknownJobsAre404(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"/api/jobs/does-not-exist", "/api/jobs/does-not-exist/events", "/api/nope"} {
		if res, _ := f.do("GET", p, nil, nil); res.StatusCode != 404 {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
}

func TestStaticServesTheUIAndFallsBackToIndex(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "app.js"), []byte("console.log(1)"), 0o644)
	ts := httptest.NewServer(New(Options{StatePath: filepath.Join(dir, "g.json"), UI: os.DirFS(dir)}))
	defer ts.Close()
	for path, want := range map[string]string{"/": "app</html>", "/app.js": "console.log", "/some/route": "app</html>"} {
		res, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(data), want) {
			t.Errorf("%s: %d %s", path, res.StatusCode, data)
		}
	}
}

// ---- writing files

func outputGraph(cfgDir, subDir string, auto bool) *graph.Graph {
	g := jobGraph("jp", "pw")
	b := &graph.Builder{Nodes: g.Nodes, Edges: g.Edges}
	sub := b.Add(graph.KindSubscription, func(d any) {
		s := d.(*graph.SubscriptionData)
		s.Group, s.Formats, s.Dir, s.AutoWrite = "main", []string{"clash"}, subDir, auto
	})
	for _, n := range g.Nodes {
		if n.Type == graph.KindServer {
			b.Link(n, "nodes", sub, "in")
			n.Data.(*graph.ServerData).Dir = cfgDir
			n.Data.(*graph.ServerData).AutoWrite = auto
		}
	}
	return b.Graph()
}

func TestWriteEndpointWritesTheRequestedNodesFromAnUnsavedGraph(t *testing.T) {
	f := newFixture(t)
	cfg, subs := t.TempDir(), t.TempDir()
	g := outputGraph(cfg, subs, false)
	res, data := f.do("POST", "/api/write", map[string]any{"graph": g}, nil)
	body := decode(t, data)
	if res.StatusCode != 200 || len(body["written"].([]any)) != 2 {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	if _, err := os.Stat(filepath.Join(cfg, "config.json")); err != nil {
		t.Error("server config not written")
	}
	if b, _ := os.ReadFile(filepath.Join(subs, "main.yaml")); !strings.Contains(string(b), "JP-Trojan-8400") {
		t.Errorf("subscription = %q", b)
	}
	if _, err := os.Stat(f.statePath); err == nil {
		t.Error("an explicit write must not save the graph")
	}

	var subID string
	for _, n := range g.Nodes {
		if n.Type == graph.KindSubscription {
			subID = n.ID
		}
	}
	_ = os.Remove(filepath.Join(subs, "main.yaml"))
	_ = os.Remove(filepath.Join(cfg, "config.json"))
	_, data = f.do("POST", "/api/write", map[string]any{"graph": g, "nodeIds": []string{subID}}, nil)
	if n := len(decode(t, data)["written"].([]any)); n != 1 {
		t.Errorf("only the named node should write, got %d", n)
	}
	if _, err := os.Stat(filepath.Join(cfg, "config.json")); err == nil {
		t.Error("the other node wrote too")
	}
}

func TestWriteEndpointRefusesAGraphWithErrors(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	g := outputGraph(dir, dir, false)
	for _, n := range g.Nodes {
		if n.Type == graph.KindProxy {
			n.Proxy().Password = ""
		}
	}
	res, data := f.do("POST", "/api/write", map[string]any{"graph": g}, nil)
	if res.StatusCode != 422 || !strings.Contains(string(data), "password is required") {
		t.Errorf("%d %s", res.StatusCode, data)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("nothing may be written from an invalid graph")
	}
}

func TestSavingWritesOnlyTheNodesWithAutoWriteOn(t *testing.T) {
	f := newFixture(t)
	cfg, subs := t.TempDir(), t.TempDir()
	g := outputGraph(cfg, subs, true)
	for _, n := range g.Nodes {
		if n.Type == graph.KindServer {
			n.Data.(*graph.ServerData).AutoWrite = false // only the subscription asks for it
		}
	}
	res, body := f.put(g, "missing", nil)
	if res.StatusCode != 200 || len(body["written"].([]any)) != 1 {
		t.Fatalf("%d %v", res.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(subs, "main.yaml")); err != nil {
		t.Error("the subscription should have been written on save")
	}
	if _, err := os.Stat(filepath.Join(cfg, "config.json")); err == nil {
		t.Error("the server config has autoWrite off")
	}
	// an invalid graph is still saved, but nothing is written and no error is reported for it
	_ = os.Remove(filepath.Join(subs, "main.yaml"))
	for _, n := range g.Nodes {
		if n.Type == graph.KindProxy {
			n.Proxy().Password = ""
		}
	}
	res, body = f.put(g, body["revision"].(string), nil)
	if res.StatusCode != 200 || body["written"] != nil || body["writeError"] != nil {
		t.Errorf("%d %v", res.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(subs, "main.yaml")); err == nil {
		t.Error("nothing may be written from an invalid graph")
	}
}

func TestStateRefusesToReplaceAGraphWithAnEmptyOneUnlessAskedTo(t *testing.T) {
	f := newFixture(t)
	empty := graph.EmptyGraph()
	if res, _ := f.put(empty, "missing", nil); res.StatusCode != 200 { // nothing to lose yet
		t.Fatalf("empty over missing: %d", res.StatusCode)
	}
	_, body := f.put(graph.Sample(), store.Revision(f.statePath), nil)
	revision := body["revision"].(string)
	before, _ := os.ReadFile(f.statePath)

	res, body := f.put(empty, revision, nil)
	if res.StatusCode != 422 || !strings.Contains(body["error"].(string), "refusing to replace") {
		t.Fatalf("%d %v", res.StatusCode, body)
	}
	if after, _ := os.ReadFile(f.statePath); string(after) != string(before) {
		t.Error("the file must be untouched")
	}
	res, data := f.do("PUT", "/api/state", map[string]any{"state": empty, "baseRevision": revision, "allowEmpty": true}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("on purpose: %d %s", res.StatusCode, data)
	}
	if g, _ := store.Read(f.statePath); len(g.Nodes) != 0 {
		t.Error("an explicit clear should empty the file")
	}
}

// ---- generate

func TestGenerateWritesEveryFileToOneDirectoryAndDefaultsToTheOutFolder(t *testing.T) {
	f := newFixture(t)
	home := filepath.Dir(f.statePath)
	res, data := f.do("POST", "/api/generate", map[string]any{"graph": graph.Sample()}, nil)
	body := decode(t, data)
	if res.StatusCode != 200 || body["dir"] != filepath.Join(home, "out") {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	for _, want := range []string{"server/hk/sing-box/config.json", "client/clash/main.yaml", "client/surge/main.conf", "client/sing-box/main.json"} {
		info, err := os.Stat(filepath.Join(home, "out", filepath.FromSlash(want)))
		if err != nil {
			t.Errorf("missing %s", want)
		} else if info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v (the files hold passwords)", want, info.Mode().Perm())
		}
	}

	custom := filepath.Join(t.TempDir(), "bundle")
	res, data = f.do("POST", "/api/generate", map[string]any{"graph": graph.Sample(), "dir": custom}, nil)
	if res.StatusCode != 200 || decode(t, data)["dir"] != custom {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	if _, err := os.Stat(filepath.Join(custom, "client", "clash", "main.yaml")); err != nil {
		t.Error("the directory of the request was ignored")
	}
}

func TestGenerateRefusesAGraphWithErrors(t *testing.T) {
	f := newFixture(t)
	g := jobGraph("jp", "pw")
	b := &graph.Builder{Nodes: g.Nodes, Edges: g.Edges}
	sub := b.Add(graph.KindSubscription, func(d any) { d.(*graph.SubscriptionData).Group = "main" })
	b.Link(g.Nodes[0], "nodes", sub, "in")
	g.Nodes[0].Data.(*graph.ServerData).Domain = "" // no address: clients cannot know where to connect
	dir := filepath.Join(t.TempDir(), "never")
	res, data := f.do("POST", "/api/generate", map[string]any{"graph": b.Graph(), "dir": dir}, nil)
	if res.StatusCode != 422 || len(decode(t, data)["issues"].([]any)) == 0 {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("nothing may be written for a graph with errors")
	}
}

func TestSavingWritesAProxysClientFilesWhenItAsksFor(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	g := jobGraph("jp", "pw")
	b := &graph.Builder{Nodes: g.Nodes, Edges: g.Edges}
	var proxy *graph.Node
	for _, n := range g.Nodes {
		if n.Type == graph.KindProxy {
			proxy = n
			break
		}
	}
	proxy.Proxy().Formats, proxy.Proxy().Dir, proxy.Proxy().AutoWrite = []string{"surge"}, dir, true
	res, body := f.put(b.Graph(), "missing", nil)
	if res.StatusCode != 200 || len(body["written"].([]any)) != 1 {
		t.Fatalf("%d %v", res.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(dir, graph.ProxyFileName(proxy)+".conf")); err != nil {
		t.Errorf("the proxy's Surge file should have been written on save: %v", err)
	}
}

func TestCanvasReadsAndSavesYAML(t *testing.T) {
	dir := t.TempDir()
	graphPath := filepath.Join(dir, "graph.yaml")
	configsPath := filepath.Join(dir, "configs.yml")
	if err := os.WriteFile(configsPath, []byte("# hand edited\nversion: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, ts: httptest.NewServer(New(Options{StatePath: graphPath}))}
	defer f.ts.Close()
	for _, tc := range []struct {
		endpoint, path string
		state          any
	}{
		{"/api/state", graphPath, graph.Sample()},
		{"/api/configs", configsPath, configsState("", "https://example.com/link")},
	} {
		res, data := f.do("GET", tc.endpoint, nil, nil)
		body := decode(t, data)
		if res.StatusCode != 200 || body["path"] != tc.path {
			t.Fatalf("load %s: %s", tc.endpoint, data)
		}
		res, data = f.do("PUT", tc.endpoint, map[string]any{"baseRevision": body["revision"], "state": tc.state}, nil)
		if res.StatusCode != 200 {
			t.Fatalf("save %s: %s", tc.endpoint, data)
		}
		raw, err := os.ReadFile(tc.path)
		if err != nil || !bytes.HasPrefix(raw, []byte("version: ")) {
			t.Fatalf("expected YAML in %s: %v", tc.path, err)
		}
		res, data = f.do("GET", tc.endpoint, nil, nil)
		if res.StatusCode != 200 || len(decode(t, data)["state"].(map[string]any)["nodes"].([]any)) == 0 {
			t.Fatalf("reload %s: %s", tc.endpoint, data)
		}
	}
}

func TestYAMLImportExport(t *testing.T) {
	f := newFixture(t)
	headers := map[string]string{"Content-Type": "application/yaml; charset=utf-8"}
	for endpoint, state := range map[string]any{
		"/api/parse":         graph.Sample(),
		"/api/configs/parse": configsState("", "https://example.com/list"),
	} {
		res, body := f.do("POST", "/api/export/yaml", state, nil)
		if res.StatusCode != 200 {
			t.Fatalf("export: %s", body)
		}
		text := decode(t, body)["text"].(string)
		if !strings.Contains(text, "version: ") || json.Valid([]byte(text)) {
			t.Fatal("expected a YAML download")
		}
		res, body = f.do("POST", endpoint, text, headers)
		_, expected := f.do("POST", endpoint, state, nil)
		if res.StatusCode != 200 || !bytes.Equal(body, expected) {
			t.Errorf("%s: imported YAML differs from JSON", endpoint)
		}
		if res, _ := f.do("POST", endpoint, "version: [", headers); res.StatusCode != 400 {
			t.Errorf("%s: accepted invalid YAML", endpoint)
		}
	}
	if res, _ := f.do("PUT", "/api/state", "version: 2", headers); res.StatusCode != 415 {
		t.Error("only imports should accept YAML")
	}
}
