package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A path from the graph file reaches the remote shell inside error messages too; shell syntax in it must stay text.
func TestScriptsKeepHostilePathsInert(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	marker := filepath.Join(t.TempDir(), "pwned")
	target := DeployTarget{RemotePath: "/nonexistent/$(touch " + marker + ")/\"`touch " + marker + "`/config.json", Container: "sing-box"}

	// Rollback fails on the missing backup; preflight fails on docker, so only its writable check is run on its own.
	for name, script := range map[string]string{
		"rollback":  RollbackScript(target),
		"preflight": strings.Replace(PreflightScript(target), "status=$(docker inspect -f '{{.State.Status}}' 'sing-box')", "status=running", 1),
	} {
		out, err := exec.Command("sh", "-c", script).CombinedOutput()
		if err == nil {
			t.Fatalf("%s: expected a failure, got %q", name, out)
		}
		if !strings.Contains(string(out), "$(touch "+marker+")") {
			t.Errorf("%s: the path should appear verbatim in the message, got %q", name, out)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("%s: the path was executed by the shell", name)
		}
	}
}

func TestShqQuotesSingleQuotes(t *testing.T) {
	if got := Shq(`it's`); got != `'it'\''s'` {
		t.Errorf("got %s", got)
	}
}

func TestHealthScriptKeepsHostileContainerInert(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	marker := filepath.Join(t.TempDir(), "pwned")
	target := DeployTarget{
		RemotePath: "/etc/sing-box/config.json",
		Container:  "bad $(touch " + marker + ") `touch " + marker + "`",
	}
	script := "docker() { return 1; }\n" + HealthScript(target, 0, 0)
	out, err := exec.Command("sh", "-c", script).CombinedOutput()
	if err == nil {
		t.Fatalf("expected HealthScript failure, got %q", out)
	}
	if !strings.Contains(string(out), target.Container) {
		t.Errorf("container name should appear literally in stderr, got %q", out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("hostile container name executed shell syntax")
	}
}
