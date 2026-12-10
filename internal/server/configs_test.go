package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tbxark/proxyforge/internal/ops"
)

func configsState(dir, link string) map[string]any {
	return map[string]any{
		"version": 1,
		"dir":     dir,
		"templates": []any{map[string]any{
			"name": "sb", "format": "singbox", "body": `{"names": {{ json .Slots.l.Names }}, "header": {{ json .Slots.h }}}`,
			"slots": []any{
				map[string]any{"name": "l", "kind": "link", "format": "singbox", "default": link},
				map[string]any{"name": "h", "kind": "text", "default": "H"},
			},
		}},
		"nodes": []any{
			map[string]any{"id": "c", "type": "config", "position": map[string]any{"x": 0, "y": 0}, "data": map[string]any{"name": "sb", "template": "sb", "out": "sb.json"}},
		},
		"edges": []any{},
	}
}

// linkServer serves a sing-box subscription and counts the requests.
func linkServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"outbounds":[{"type":"direct","tag":"One"},{"type":"direct","tag":"Two"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestConfigsAreEmptyUntilSavedThenRoundTrip(t *testing.T) {
	f := newFixture(t)
	res, data := f.do("GET", "/api/configs", nil, nil)
	body := decode(t, data)
	if res.StatusCode != 200 || body["revision"] != "missing" || body["path"] != filepath.Join(filepath.Dir(f.statePath), "configs.json") {
		t.Fatalf("%d %v", res.StatusCode, body)
	}

	state := configsState("", "https://example.com/l")
	res, data = f.do("PUT", "/api/configs", map[string]any{"state": state, "baseRevision": "missing"}, nil)
	saved := decode(t, data)
	if res.StatusCode != 200 || saved["revision"] == "missing" {
		t.Fatalf("%d %v", res.StatusCode, saved)
	}
	_, data = f.do("GET", "/api/configs", nil, nil)
	got := decode(t, data)["state"].(map[string]any)
	if len(got["templates"].([]any)) != 1 || len(got["nodes"].([]any)) != 1 {
		t.Fatalf("got %v", got)
	}

	// A stale revision is refused, so the page cannot overwrite an edit made in an editor.
	if res, _ = f.do("PUT", "/api/configs", map[string]any{"state": state, "baseRevision": "missing"}, nil); res.StatusCode != 409 {
		t.Errorf("stale write: status %d", res.StatusCode)
	}
	// An invalid set is refused before it reaches the disk, and so is an empty one over a full one.
	bad := configsState("", "x")
	bad["templates"].([]any)[0].(map[string]any)["slots"].([]any)[1].(map[string]any)["name"] = "has-dash"
	if res, _ = f.do("PUT", "/api/configs", map[string]any{"state": bad, "baseRevision": saved["revision"]}, nil); res.StatusCode != 400 {
		t.Errorf("invalid set: status %d", res.StatusCode)
	}
	empty := map[string]any{"version": 1, "templates": []any{}, "nodes": []any{}, "edges": []any{}}
	if res, _ = f.do("PUT", "/api/configs", map[string]any{"state": empty, "baseRevision": saved["revision"]}, nil); res.StatusCode != 422 {
		t.Errorf("empty over full: status %d", res.StatusCode)
	}
}

func TestConfigsInvalidFileIsReportedNotReplaced(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(filepath.Dir(f.statePath), "configs.json")
	if err := os.WriteFile(path, []byte(`{"version": 1, "templates": [{"name": "a", "format": "nope"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, data := f.do("GET", "/api/configs", nil, nil)
	if res.StatusCode != 422 || !strings.Contains(decode(t, data)["error"].(string), "format must be") {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
}

func TestConfigsCompileFetchesLinksOnceAndRefreshGoesBack(t *testing.T) {
	srv, hits := linkServer(t)
	f := newFixture(t)
	state := configsState("", srv.URL+"/sub")
	for i, refresh := range []bool{false, false, true} {
		res, data := f.do("POST", "/api/configs/compile", map[string]any{"state": state, "refresh": refresh}, nil)
		body := decode(t, data)
		if res.StatusCode != 200 {
			t.Fatalf("%d %s", res.StatusCode, data)
		}
		out := body["outputs"].([]any)[0].(map[string]any)
		if out["error"] != nil || !strings.Contains(out["content"].(string), `"names": [`) || !strings.Contains(out["content"].(string), `"Two"`) {
			t.Fatalf("round %d: %v", i, out)
		}
		fetched := body["fetched"].([]any)[0].(map[string]any)
		wantSource := map[int]string{0: "network", 1: "cache", 2: "network"}[i]
		if fetched["source"] != wantSource {
			t.Errorf("round %d: source %v, want %s", i, fetched["source"], wantSource)
		}
	}
	if hits.Load() != 2 {
		t.Errorf("%d requests, want 2 (the second compile came from the cache)", hits.Load())
	}
}

func TestConfigsCompileReportsALinkThatCannotBeFetchedOnTheConfig(t *testing.T) {
	f := newFixture(t)
	res, data := f.do("POST", "/api/configs/compile", map[string]any{"state": configsState("", "http://127.0.0.1:1/nothing")}, nil)
	body := decode(t, data)
	out := body["outputs"].([]any)[0].(map[string]any)
	if res.StatusCode != 200 || out["content"] != "" || out["error"] == nil || body["fetched"].([]any)[0].(map[string]any)["error"] == nil {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
}

func TestConfigsPreviewRendersATemplateWithItsDefaults(t *testing.T) {
	srv, _ := linkServer(t)
	f := newFixture(t)
	res, data := f.do("POST", "/api/configs/preview", map[string]any{"state": configsState("", srv.URL+"/sub"), "template": "sb"}, nil)
	body := decode(t, data)
	out := body["outputs"].([]any)[0].(map[string]any)
	if res.StatusCode != 200 || !strings.Contains(out["content"].(string), `"header": "H"`) {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	_, data = f.do("POST", "/api/configs/preview", map[string]any{"state": configsState("", srv.URL+"/sub"), "template": "nope"}, nil)
	if issues := decode(t, data)["issues"].([]any); len(issues) != 1 {
		t.Errorf("an unknown template is an issue: %s", data)
	}
}

func TestConfigsWriteWritesToTheDirectoryAndRefusesBrokenOnes(t *testing.T) {
	srv, _ := linkServer(t)
	f := newFixture(t)
	out := filepath.Join(t.TempDir(), "bundle")
	res, data := f.do("POST", "/api/configs/write", map[string]any{"state": configsState(out, srv.URL+"/sub")}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
	text, err := os.ReadFile(filepath.Join(out, "sb.json"))
	if err != nil || !strings.Contains(string(text), `"One"`) {
		t.Fatalf("%v %s", err, text)
	}

	broken := configsState(filepath.Join(t.TempDir(), "never"), srv.URL+"/sub")
	broken["templates"].([]any)[0].(map[string]any)["body"] = "{{ range }}"
	res, data = f.do("POST", "/api/configs/write", map[string]any{"state": broken}, nil)
	if res.StatusCode != 422 {
		t.Fatalf("%d %s", res.StatusCode, data)
	}
}

func TestConfigsUseTheFetcherOfTheOptions(t *testing.T) {
	// Options.Fetcher is how a test (or another deployment) controls where answers are kept.
	dir := t.TempDir()
	h := New(Options{StatePath: filepath.Join(dir, "graph.json"), Fetcher: &ops.Fetcher{Dir: filepath.Join(dir, "elsewhere")}})
	srv, _ := linkServer(t)
	ts := httptest.NewServer(h)
	defer ts.Close()
	state := configsState("", srv.URL+"/sub")
	f := &fixture{t: t, ts: ts}
	if res, _ := f.do("POST", "/api/configs/compile", map[string]any{"state": state}, nil); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, "elsewhere")); err != nil {
		t.Errorf("the answer was not kept where the fetcher says: %v", err)
	}
}

func TestPutConfigsRejectsEmptyUnlessAllowEmptyIsTrue(t *testing.T) {
	f := newFixture(t)
	srv, _ := linkServer(t)
	initial := configsState("", srv.URL+"/sub")
	res, data := f.do("PUT", "/api/configs", map[string]any{"state": initial, "baseRevision": "missing"}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("seed PUT: %d %s", res.StatusCode, data)
	}
	rev := decode(t, data)["revision"].(string)

	empty := map[string]any{"version": 1, "dir": "", "templates": []any{}, "nodes": []any{}, "edges": []any{}}
	res, data = f.do("PUT", "/api/configs", map[string]any{"state": empty, "baseRevision": rev}, nil)
	if res.StatusCode != 422 {
		t.Fatalf("accidental empty PUT: got %d (%s), want 422", res.StatusCode, data)
	}

	res, data = f.do("PUT", "/api/configs", map[string]any{"state": empty, "baseRevision": rev, "allowEmpty": true}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("intentional allowEmpty PUT: got %d (%s), want 200", res.StatusCode, data)
	}
}

func TestParseConfigsNormalisesDefaultsAndRejectsInvalidInput(t *testing.T) {
	f := newFixture(t)
	raw := `{
		"version": 1,
		"templates": [{"name": "t1", "format": "clash", "body": "x"}],
		"nodes": [{"id": "n1", "type": "link"}],
		"edges": null
	}`
	res, data := f.do("POST", "/api/configs/parse", raw, nil)
	if res.StatusCode != 200 {
		t.Fatalf("valid parse: got %d (%s), want 200", res.StatusCode, data)
	}
	body := decode(t, data)
	templates, ok := body["templates"].([]any)
	if !ok || len(templates) != 1 {
		t.Fatalf("templates = %#v", body["templates"])
	}
	tpl := templates[0].(map[string]any)
	if slots, ok := tpl["slots"].([]any); !ok || len(slots) != 0 {
		t.Fatalf("slots should normalize to [], got %#v", tpl["slots"])
	}
	if edges, ok := body["edges"].([]any); !ok || len(edges) != 0 {
		t.Fatalf("edges should normalize to [], got %#v", body["edges"])
	}
	node := body["nodes"].([]any)[0].(map[string]any)
	if pos, ok := node["position"].(map[string]any); !ok || pos["x"] != float64(0) || pos["y"] != float64(0) {
		t.Fatalf("position = %#v", node["position"])
	}
	if nodeData, ok := node["data"].(map[string]any); !ok || nodeData["format"] != "singbox" {
		t.Fatalf("node data = %#v", node["data"])
	}

	bad := `{"version":1,"templates":[{"name":"t1","format":"clash","body":"","slots":[{"name":"bad-slot","kind":"text","default":""}]}],"nodes":[],"edges":[]}`
	if res, _ = f.do("POST", "/api/configs/parse", bad, nil); res.StatusCode != 400 {
		t.Errorf("bad slot name: got %d, want 400", res.StatusCode)
	}

	dupID := `{"version":1,"templates":[],"nodes":[{"id":"n1","type":"text"},{"id":"n1","type":"text"}],"edges":[]}`
	if res, _ = f.do("POST", "/api/configs/parse", dupID, nil); res.StatusCode != 400 {
		t.Errorf("duplicate node id: got %d, want 400", res.StatusCode)
	}

	// Non-configs JSON without "version" or literal null must be rejected instead of normalizing to an empty v1 set.
	for name, payload := range map[string]string{
		"empty object": `{}`,
		"other json":   `{"AUTH_TOKEN":"secret"}`,
		"null":         `null`,
	} {
		if res, body := f.do("POST", "/api/configs/parse", payload, nil); res.StatusCode != 400 {
			t.Errorf("%s: got %d (%s), want 400", name, res.StatusCode, body)
		}
	}

	// Hand-edited edges omitting id or sourceHandle are normalized with unique IDs and default "out" handle.
	withEdges := `{
		"version": 1,
		"templates": [],
		"nodes": [{"id": "n1", "type": "text"}, {"id": "c", "type": "config"}],
		"edges": [
			{"source": "n1", "target": "c", "targetHandle": "l"},
			{"source": "n1", "target": "c", "targetHandle": "h"}
		]
	}`
	res, data = f.do("POST", "/api/configs/parse", withEdges, nil)
	if res.StatusCode != 200 {
		t.Fatalf("edges parse: got %d (%s), want 200", res.StatusCode, data)
	}
	parsedEdges := decode(t, data)["edges"].([]any)
	if len(parsedEdges) != 2 {
		t.Fatalf("edges = %#v", parsedEdges)
	}
	e0 := parsedEdges[0].(map[string]any)
	e1 := parsedEdges[1].(map[string]any)
	if e0["id"] == "" || e1["id"] == "" || e0["id"] == e1["id"] || e0["sourceHandle"] != "out" || e1["sourceHandle"] != "out" {
		t.Fatalf("normalized edges = %#v", parsedEdges)
	}
}

func TestConfigsPushesRevisionOverSSEAndChecksExactJSONMediaType(t *testing.T) {
	f := newFixture(t)
	configsPath := filepath.Join(filepath.Dir(f.statePath), "configs.json")

	// Content-Type parsing accepts parameters and rejects distinct subtypes sharing the prefix.
	res, _ := f.do("POST", "/api/configs/parse", `{"version":1,"templates":[],"nodes":[],"edges":[]}`, map[string]string{"Content-Type": "Application/JSON; charset=utf-8"})
	if res.StatusCode != 200 {
		t.Errorf("application/json with charset got %d, want 200", res.StatusCode)
	}
	res, _ = f.do("POST", "/api/configs/parse", `{}`, map[string]string{"Content-Type": "application/json-patch+json"})
	if res.StatusCode != 415 {
		t.Errorf("application/json-patch+json got %d, want 415", res.StatusCode)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.ts.URL+"/api/configs/events", nil)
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
	time.AfterFunc(50*time.Millisecond, func() { _ = os.WriteFile(configsPath, []byte("{}"), 0o600) })
	if got := next(); !strings.HasPrefix(got, "data: ") || got == "data: missing" {
		t.Errorf("second = %q", got)
	}
}
