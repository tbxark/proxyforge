// Package ops runs things: shell scripts on servers over ssh, the deploy / rollback / firewall workflows, and the
// local connectivity probe.
package ops

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"

	"github.com/tbxark/proxyforge/internal/deploy"
	"github.com/tbxark/proxyforge/internal/graph"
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

// Sudo runs every script of remote through sudo, for an ssh user that is not root.
//
// Without a password it is `sudo -n`, which never asks: a user without passwordless sudo gets an error that says so
// instead of a hung deploy. With a password (held in memory for one job, never stored) it travels as the first line of
// stdin: the remote shell reads it, and hands it to `sudo -S` only when sudo really asks for one. That way a
// passwordless sudo never sees it either, and the script's own stdin (an upload, say) arrives untouched.
func Sudo(remote Remote, password string) Remote {
	return func(ctx context.Context, script, stdin string) (Result, error) {
		if strings.ContainsAny(password, "\r\n") {
			return Result{}, errors.New("the sudo password cannot contain a line break")
		}
		run := "sudo -n sh -c " + deploy.Shq(script)
		var res Result
		var err error
		if password == "" {
			res, err = remote(ctx, run, stdin)
		} else {
			wrapper := strings.Join([]string{
				"IFS= read -r SUDO_PW",
				"if sudo -n true 2>/dev/null; then exec " + run + "; fi",
				"{ printf '%s\\n' \"$SUDO_PW\"; cat; } | sudo -S -p '' sh -c " + deploy.Shq(script),
			}, "; ")
			res, err = remote(ctx, wrapper, password+"\n"+stdin)
		}
		if err == nil && res.Code != 0 {
			if hint := sudoHint(res.Stderr, password != ""); hint != "" {
				res.Stderr = strings.TrimSpace(res.Stderr) + "\n" + hint
			}
		}
		return res, err
	}
}

func sudoHint(stderr string, hadPassword bool) string {
	switch {
	case hadPassword && (strings.Contains(stderr, "incorrect password") || strings.Contains(stderr, "no password was provided") || strings.Contains(stderr, "Sorry, try again")):
		return "the sudo password was not accepted: check it and try again"
	case !hadPassword && (strings.Contains(stderr, "a password is required") || strings.Contains(stderr, "a terminal is required")):
		return "sudo needs a password here: enter it when asked (deploy panel or terminal), or allow passwordless sudo for the ssh user (Google Cloud: roles/compute.osAdminLogin for OS Login, or the google-sudoers group)"
	}
	return ""
}

// Connect is the Remote for one deployment: its ssh alias, through sudo when the server asks for it. The password is
// only for that sudo (empty: passwordless).
func Connect(remoteFor func(ssh string) Remote, d graph.Deployment, sudoPassword string) Remote {
	remote := remoteFor(d.SSH)
	if d.Sudo {
		remote = Sudo(remote, sudoPassword)
	}
	return remote
}

// Local has the same contract as SSH but runs on this machine; tests use it with a fake docker on PATH.
func Local(env []string) Remote {
	return func(ctx context.Context, script, stdin string) (Result, error) {
		return Run(ctx, env, stdin, "sh", "-c", script)
	}
}
