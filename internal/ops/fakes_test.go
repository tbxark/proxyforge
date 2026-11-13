package ops

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHost is a stand-in for a server: a docker container named `sing-box` whose config lives in etc/config.json,
// plus ufw. Both are shell scripts driven by files, so the real remote scripts run unchanged.
type fakeHost struct {
	dir, config, docker, ufw string
	remote                   Remote
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	dir := t.TempDir()
	h := &fakeHost{dir: dir, config: filepath.Join(dir, "etc", "config.json"), docker: filepath.Join(dir, "docker"), ufw: filepath.Join(dir, "ufw")}
	bin := filepath.Join(dir, "bin")
	for _, d := range []string{bin, h.docker, h.ufw, filepath.Join(dir, "etc")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"docker", "ufw"} {
		script, err := os.ReadFile(filepath.Join("testdata", "fakes", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, name), script, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, h.config, "OLD")
	writeFile(t, filepath.Join(h.ufw, "rules"), "22/tcp|\n80|\n443|\n")
	writeFile(t, filepath.Join(h.docker, "sing-box.exists"), "")
	writeFile(t, filepath.Join(h.docker, "sing-box.status"), "running\n")
	writeFile(t, filepath.Join(h.docker, "sing-box.started"), "2026-01-01T00:00:00Z\n")
	writeFile(t, filepath.Join(h.docker, "sing-box.config"), h.config)
	env := append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "FAKE_DOCKER_DIR="+h.docker, "FAKE_UFW_DIR="+h.ufw)
	h.remote = Local(env)
	return h
}

func (h *fakeHost) rules(t *testing.T) []string {
	t.Helper()
	return strings.Fields(readFile(t, filepath.Join(h.ufw, "rules")))
}

func (h *fakeHost) setRules(t *testing.T, rules ...string) {
	t.Helper()
	writeFile(t, filepath.Join(h.ufw, "rules"), strings.Join(rules, "\n")+"\n")
}

func (h *fakeHost) restarts(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.docker, "sing-box.restarts"))
	if err != nil {
		return 0
	}
	return len(strings.Fields(string(b)))
}

func (h *fakeHost) live(t *testing.T) string { return readFile(t, h.config) }

// The test binary doubles as a fake sing-box: a script that re-executes it with this variable set.
const helperEnv = "PROXYGEN_FAKE_SINGBOX"

func fakeSingbox(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	path := filepath.Join(t.TempDir(), "sing-box")
	script := "#!/bin/sh\n" + helperEnv + "=1 exec " + "'" + exe + "'" + " -test.run=TestHelperFakeSingbox -- \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}
