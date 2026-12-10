package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/configs"
	"github.com/tbxark/proxyforge/internal/graph"
)

func TestHomeIsUnderDotConfigUnlessOverridden(t *testing.T) {
	t.Setenv("PROXYGEN_HOME", "")
	t.Setenv("HOME", "/home/someone")
	home, err := Home()
	if err != nil || home != "/home/someone/.config/proxygen" {
		t.Errorf("home = %q, %v", home, err)
	}
	if GraphPath(home) != "/home/someone/.config/proxygen/graph.json" || OutDir(home) != "/home/someone/.config/proxygen/out" {
		t.Error("paths")
	}
	t.Setenv("PROXYGEN_HOME", "/tmp/elsewhere")
	if home, _ := Home(); home != "/tmp/elsewhere" {
		t.Errorf("override = %q", home)
	}
}

func TestWriteCreatesAPrivateFileAndReadRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "graph.json")
	if Exists(path) || Revision(path) != "missing" {
		t.Fatal("should not exist yet")
	}
	if g, err := ReadOrEmpty(path); err != nil || len(g.Nodes) != 0 {
		t.Fatalf("empty: %v %v", g, err)
	}
	if _, err := Read(path); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v", err)
	}
	sample := graph.Sample()
	if err := Write(path, sample); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	dir, _ := os.Stat(filepath.Dir(path))
	if info.Mode().Perm() != 0o600 || dir.Mode().Perm() != 0o700 {
		t.Errorf("file %v dir %v: the graph holds passwords", info.Mode().Perm(), dir.Mode().Perm())
	}
	back, err := Read(path)
	if err != nil || graph.FormatGraph(back) != graph.FormatGraph(sample) {
		t.Errorf("round trip failed: %v", err)
	}
	before := Revision(path)
	if err := os.WriteFile(path, []byte(graph.FormatGraph(sample)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if Revision(path) == before {
		t.Error("the revision should change when the file does")
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*.tmp"))
	if len(matches) != 0 {
		t.Errorf("leftover temp files: %v", matches)
	}
}

func TestReadNamesTheFileWhenItIsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "graph.json")
	_ = os.WriteFile(path, []byte(`{"version":1}`), 0o600)
	if _, err := Read(path); err == nil || !strings.Contains(err.Error(), "graph.json") || !strings.Contains(err.Error(), "Unsupported graph version") {
		t.Errorf("err = %v", err)
	}
}

func writeResult(dirA, dirB string) *graph.CompileResult {
	return &graph.CompileResult{
		Files: []graph.GeneratedFile{{Path: "server/a/sing-box/config.json", Content: "{A}"}, {Path: "client/clash/m.yaml", Content: "proxies:"}},
		Writes: []graph.FileWrite{
			{NodeID: "cfg", Dir: dirA, Name: "a/config.json", Source: "server/a/sing-box/config.json"},
			{NodeID: "sub", Dir: dirB, Name: "m.yaml", Source: "client/clash/m.yaml"},
		},
	}
}

func TestResolveDirExpandsHomeAndAnchorsRelativePathsToTheConfigDirectory(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	for in, want := range map[string]string{
		"~":              "/home/someone",
		"~/subs":         "/home/someone/subs",
		"/abs/out/":      "/abs/out",
		"relative/there": "/base/relative/there",
	} {
		if got, err := ResolveDir(in, "/base"); err != nil || got != want {
			t.Errorf("%q -> %q, %v (want %q)", in, got, err, want)
		}
	}
}

func TestWriteOutputsWritesPrivateFilesAndOnlyWhatWasAsked(t *testing.T) {
	base, out := t.TempDir(), t.TempDir()
	keep := filepath.Join(out, "subs", "other.txt")
	_ = os.MkdirAll(filepath.Dir(keep), 0o755)
	_ = os.WriteFile(keep, []byte("mine"), 0o644)

	written, err := WriteOutputs(writeResult(filepath.Join(out, "servers"), filepath.Join(out, "subs")), base, func(id string) bool { return id == "sub" })
	if err != nil || len(written) != 1 || written[0].NodeID != "sub" {
		t.Fatalf("written = %v, %v", written, err)
	}
	path := filepath.Join(out, "subs", "m.yaml")
	if b, _ := os.ReadFile(path); string(b) != "proxies:" {
		t.Errorf("content = %q", b)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v (the files contain passwords)", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(out, "servers")); err == nil {
		t.Error("the unselected node must not write")
	}
	if b, _ := os.ReadFile(keep); string(b) != "mine" {
		t.Error("other files in the directory must be left alone")
	}

	all, err := WriteOutputs(writeResult("rel/servers", filepath.Join(out, "subs")), base, nil)
	if err != nil || len(all) != 2 {
		t.Fatalf("all = %v, %v", all, err)
	}
	if b, _ := os.ReadFile(filepath.Join(base, "rel", "servers", "a", "config.json")); string(b) != "{A}" {
		t.Errorf("a relative directory should be under the config directory, got %q", b)
	}
	matches, _ := filepath.Glob(filepath.Join(out, "subs", ".proxygen-*"))
	if len(matches) != 0 {
		t.Errorf("leftover temp files: %v", matches)
	}
}

func TestWriteOutputsRefusesTwoNodesWritingDifferentContentToOneFile(t *testing.T) {
	out := t.TempDir()
	r := writeResult(out, out)
	r.Writes[1] = graph.FileWrite{NodeID: "sub", Dir: out, Name: "a/config.json", Source: "client/clash/m.yaml"}
	if _, err := WriteOutputs(r, out, nil); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "a")); err == nil {
		t.Error("nothing may be written when the plan is invalid")
	}
	r.Writes[1].Source = "server/a/sing-box/config.json" // same content twice is fine
	if w, err := WriteOutputs(r, out, nil); err != nil || len(w) != 1 {
		t.Errorf("w = %v, %v", w, err)
	}
}

func TestWriteFunctionsRejectPathTraversal(t *testing.T) {
	badPaths := []string{
		"",
		".",
		"..",
		"../escape.txt",
		"sub/../../escape.txt",
		"/abs/path.txt",
		"dir/",
		`bad\name.txt`,
	}
	for _, p := range badPaths {
		dir := t.TempDir()
		if _, err := WriteFiles([]graph.GeneratedFile{{Path: "ok.txt", Content: "hi"}, {Path: p, Content: "x"}}, dir); err == nil {
			t.Errorf("WriteFiles(%q) unexpectedly succeeded", p)
		}
		if _, err := os.Stat(filepath.Join(dir, "ok.txt")); err == nil {
			t.Errorf("WriteFiles(%q) wrote ok.txt before rejecting bad path", p)
		}

		res := &graph.CompileResult{
			Files:  []graph.GeneratedFile{{Path: "src", Content: "x"}},
			Writes: []graph.FileWrite{{NodeID: "n1", Dir: dir, Name: p, Source: "src"}},
		}
		if _, err := WriteOutputs(res, dir, nil); err == nil {
			t.Errorf("WriteOutputs(%q) unexpectedly succeeded", p)
		}

		if _, err := WriteConfigOutputs([]configs.ConfigOutput{{Name: "ok", Path: "ok.conf", Content: "ok"}, {Name: "bad", Path: p, Content: "x"}}, dir); err == nil {
			t.Errorf("WriteConfigOutputs(%q) unexpectedly succeeded", p)
		}
		if _, err := os.Stat(filepath.Join(dir, "ok.conf")); err == nil {
			t.Errorf("WriteConfigOutputs(%q) wrote ok.conf before rejecting bad path", p)
		}
	}
}
