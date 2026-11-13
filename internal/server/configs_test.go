package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tbxark/proxy/internal/ops"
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
