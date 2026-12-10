package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/graph"
)

// fakeSudo writes a `sudo` for PATH. With password == "" it is passwordless; otherwise `-n` is refused like a real
// sudo does and `-S` accepts only that password, read as the first line of stdin. Every call's first flag is logged (printf: dash's echo would swallow `-n`).
func fakeSudo(t *testing.T, password string) (env []string, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "sudo.log")
	body := "#!/bin/sh\nprintf '%s\\n' \"$1\" >> " + log + "\n" +
		"if [ \"$1\" = -n ]; then\n  shift\n"
	if password == "" {
		body += "  exec \"$@\"\nfi\n"
	} else {
		body += "  echo 'sudo: a password is required' >&2; exit 1\nfi\n"
	}
	body += "if [ \"$1\" = -S ]; then\n  shift 3\n  IFS= read -r given\n" +
		"  [ \"$given\" = \"$FAKE_SUDO_PW\" ] || { echo 'sudo: 1 incorrect password attempt' >&2; exit 1; }\n  exec \"$@\"\nfi\nexit 2\n"
	writeFile(t, filepath.Join(dir, "sudo"), body)
	if err := os.Chmod(filepath.Join(dir, "sudo"), 0o755); err != nil {
		t.Fatal(err)
	}
	return append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAKE_SUDO_PW="+password), log
}

const sudoScript = "cat; echo \"quoted 'text' $((1+1))\""

func TestSudoRunsTheScriptThroughSudoWithStdin(t *testing.T) {
	env, log := fakeSudo(t, "")
	res, err := Sudo(Local(env), "")(context.Background(), sudoScript, "from stdin\n")
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, res, Result{Stdout: "from stdin\nquoted 'text' 2\n"})
	assertEqual(t, strings.TrimSpace(readFile(t, log)), "-n")
}

func TestSudoExplainsAMissingPasswordlessSudo(t *testing.T) {
	env, _ := fakeSudo(t, "secret")
	res, err := Sudo(Local(env), "")(context.Background(), "true", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Code == 0 || !strings.Contains(res.Output(), "enter it when asked") {
		t.Fatalf("expected a hint to give the password, got %+v", res)
	}
}

func TestSudoPasswordIsPassedToSudoAndStdinStaysIntact(t *testing.T) {
	env, log := fakeSudo(t, "se cret'$x")
	res, err := Sudo(Local(env), "se cret'$x")(context.Background(), sudoScript, "from stdin\n")
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, res, Result{Stdout: "from stdin\nquoted 'text' 2\n"})
	assertEqual(t, strings.Fields(readFile(t, log)), []string{"-n", "-S"})
}

func TestSudoPasswordIsNotLeakedIntoStdinWhenSudoIsPasswordless(t *testing.T) {
	env, log := fakeSudo(t, "")
	res, err := Sudo(Local(env), "unneeded")(context.Background(), sudoScript, "from stdin\n")
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, res, Result{Stdout: "from stdin\nquoted 'text' 2\n"})
	assertEqual(t, strings.Fields(readFile(t, log)), []string{"-n", "-n"})
}

func TestSudoReportsAWrongPasswordAndRejectsLineBreaks(t *testing.T) {
	env, _ := fakeSudo(t, "secret")
	res, err := Sudo(Local(env), "wrong")(context.Background(), "true", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Code == 0 || !strings.Contains(res.Output(), "password was not accepted") {
		t.Fatalf("expected a wrong password hint, got %+v", res)
	}
	if _, err := Sudo(Local(env), "a\nb")(context.Background(), "true", ""); err == nil {
		t.Fatal("a password with a line break must be refused")
	}
}

func TestConnectUsesSudoOnlyWhenTheDeploymentAsksForIt(t *testing.T) {
	env, log := fakeSudo(t, "")
	remoteFor := func(string) Remote { return Local(env) }
	if _, err := Connect(remoteFor, graph.Deployment{SSH: "a"}, "")(context.Background(), "true", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("sudo ran for a deployment without it")
	}
	if _, err := Connect(remoteFor, graph.Deployment{SSH: "a", Sudo: true}, "")(context.Background(), "true", ""); err != nil {
		t.Fatal(err)
	}
	assertEqual(t, strings.TrimSpace(readFile(t, log)), "-n")
}
