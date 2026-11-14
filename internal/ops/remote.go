// Package ops runs things: shell scripts on servers over ssh, the deploy / rollback / firewall workflows, and the
// local connectivity probe.
package ops

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"

	"github.com/tbxark/proxy/internal/deploy"
)

// Result is the outcome of one remote script.
type Result struct {
	Code   int
	Stdout string
	Stderr string
}

// Output is stderr when there is any, otherwise stdout; what to show a person after a failure.
func (r Result) Output() string {
	if r.Stderr != "" {
		return strings.TrimSpace(r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// Remote runs a POSIX shell script on a host, optionally feeding stdin to it. A non-zero exit status is a Result, not
// an error; errors mean the script could not be run at all.
type Remote func(ctx context.Context, script, stdin string) (Result, error)

// Run executes a local command and collects its output.
func Run(ctx context.Context, env []string, stdin, name string, args ...string) (Result, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		result.Code = exit.ExitCode()
		if result.Code < 0 {
			result.Code = 1
		}
	default:
		return result, err
	}
	return result, nil
}

// SSH runs scripts on a host alias from ~/.ssh/config, so keys, jump hosts and ports keep working as configured.
func SSH(host string) Remote {
	return func(ctx context.Context, script, stdin string) (Result, error) {
		// "--" keeps a host alias from ever being parsed as an ssh option.
		return Run(ctx, nil, stdin, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "--", host, "sh -c "+deploy.Shq(script))
	}
}

// Local has the same contract as SSH but runs on this machine; tests use it with a fake docker on PATH.
func Local(env []string) Remote {
	return func(ctx context.Context, script, stdin string) (Result, error) {
		return Run(ctx, env, stdin, "sh", "-c", script)
	}
}
