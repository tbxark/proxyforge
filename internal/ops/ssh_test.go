package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/deploy"
)

// A stand-in for the ssh binary: checks it is called the way the tool promises (batch mode, "--" before the host) and
// runs the remote command on this machine, with stdin passed through.
const fakeSSH = `#!/bin/sh
[ "$1" = -o ] && [ "$2" = BatchMode=yes ] && [ "$3" = -o ] && [ "$5" = -- ] || { echo "unexpected ssh arguments: $*" >&2; exit 255; }
echo "$6" > "$FAKE_SSH_LOG"
exec sh -c "$7"
`

func TestSSHRunsScriptsThroughTheSSHBinaryWithQuotingAndStdin(t *testing.T) {
	h := newFakeHost(t)
	bin := filepath.Join(h.dir, "bin")
	writeFile(t, filepath.Join(bin, "ssh"), fakeSSH)
	if err := os.Chmod(filepath.Join(bin, "ssh"), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(h.dir, "ssh.log")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_SSH_LOG", log)
	t.Setenv("FAKE_DOCKER_DIR", h.docker)
	t.Setenv("FAKE_UFW_DIR", h.ufw)

	// stdin and awkward characters survive the trip
	got, err := SSH("my-server")(context.Background(), `cat; echo "it's $((1+2))" >&2; exit 3`, "payload")
	if err != nil {
		t.Fatal(err)
	}
	if got.Code != 3 || got.Stdout != "payload" || strings.TrimSpace(got.Stderr) != "it's 3" {
		t.Errorf("result = %+v", got)
	}
	if got := strings.TrimSpace(readFile(t, log)); got != "my-server" {
		t.Errorf("host = %q", got)
	}

	// a whole deployment through it
	target := deploy.DeployTarget{Label: "sing-box", RemotePath: h.config, Container: "sing-box", Content: "NEW", Check: true}
	if err := DeployTarget(context.Background(), SSH("my-server"), target, DeployOptions{ObserveSeconds: 0.01}); err != nil {
		t.Fatal(err)
	}
	if h.live(t) != "NEW" {
		t.Errorf("live = %q", h.live(t))
	}
}
