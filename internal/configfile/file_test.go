package configfile

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

func TestPath(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"", "graph.yml", "graph.yaml", "graph.json"} {
		want := filepath.Join(dir, name)
		if name == "" {
			want = filepath.Join(dir, "graph.json")
		} else if err := os.WriteFile(want, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Path(dir, "graph"); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestYAMLKeepsOrderAndScalarTypes(t *testing.T) {
	for _, s := range []string{"", "443", "0x13", "true", "on", "null", "~", "2025-02-01", "{{ .Slots.Header.Text }}\nnext\n", "a\tb", "a\r\nb\r\n", "\n  a\n\t  b", "foo\n \n", "  # a: b", "a\n---\nx: b\n", "你好"} {
		want := jsonobj.O("z", s, "a", []any{true, false, 0, nil, jsonobj.O("x", 1.5, "b", s)})
		data, err := Marshal("test.yml", want)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(data, []byte("z:")) {
			t.Fatalf("not block YAML: %s", data)
		}
		got, err := JSON("test.yml", data)
		expected, _ := jsonobj.Compact(want)
		if err != nil || !bytes.Equal(got, expected) {
			t.Errorf("%q: %s -> %s, %v", s, data, got, err)
		}
	}
}

func TestRefuseBrokenConfig(t *testing.T) {
	for _, data := range []string{"", "null", "[]", "x: [", "a: 1\na: 2", "x: 1\n---\ny: 2", "a: &a [*a]", "x: .nan"} {
		if _, err := JSON("bad.yaml", []byte(data)); err == nil || !strings.Contains(err.Error(), "bad.yaml") {
			t.Errorf("read %q: %v", data, err)
		}
	}
	raw, err := JSON("test.json", []byte("version: 2"))
	if err != nil || json.Valid(raw) {
		t.Error("JSON input must not be interpreted as YAML")
	}
}
