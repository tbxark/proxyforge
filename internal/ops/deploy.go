package ops

import (
	"context"
	"fmt"
	"strings"

	"github.com/tbxark/proxyforge/internal/deploy"
)

type StepStatus string

const (
	StepRunning StepStatus = "running"
	StepOK      StepStatus = "ok"
	StepFailed  StepStatus = "failed"
	StepSkipped StepStatus = "skipped"
)

// Report receives the progress of a step: `step` is e.g. "upload"; `target` names the file being deployed ("sing-box").
type Report func(step string, status StepStatus, detail, target string)

type DeployOptions struct {
	Report         Report
	SettleSeconds  float64
	ObserveSeconds float64
}

func (o DeployOptions) report(step string, status StepStatus, detail, target string) {
	if o.Report != nil {
		o.Report(step, status, detail, target)
	}
}

func (o DeployOptions) timing() (float64, float64) {
	settle, observe := o.SettleSeconds, o.ObserveSeconds
	if settle == 0 && observe == 0 {
		return 3, 3
	}
	return settle, observe
}

// DeployError is a failed deployment; RolledBack says the previous version was put back.
type DeployError struct {
	Message    string
	RolledBack bool
	Err        error
}

func (e *DeployError) Error() string { return e.Message }
func (e *DeployError) Unwrap() error { return e.Err }

func run(ctx context.Context, remote Remote, script, stdin, what string) (Result, error) {
	result, err := remote(ctx, script, stdin)
	if err != nil {
		return result, &DeployError{Message: fmt.Sprintf("%s failed: %v", what, err), Err: err}
	}
	if result.Code != 0 {
		return result, &DeployError{Message: fmt.Sprintf("%s failed (exit %d)\n%s", what, result.Code, result.Output())}
	}
	return result, nil
}

// reported runs one step, reporting it as running and then ok / failed (with the failure output).
func reported(report Report, step, target string, fn func() (string, error)) error {
	if report != nil {
		report(step, StepRunning, "", target)
	}
	detail, err := fn()
	if report != nil {
		if err != nil {
			report(step, StepFailed, err.Error(), target)
		} else {
			report(step, StepOK, detail, target)
		}
	}
	return err
}

// Preflight fails before anything is changed if a container is missing or a directory is not writable.
func Preflight(ctx context.Context, remote Remote, targets []deploy.DeployTarget, report Report) error {
	for _, t := range targets {
		err := reported(report, "preflight", t.Label, func() (string, error) {
			result, err := run(ctx, remote, deploy.PreflightScript(t), "", "preflight "+t.Label)
			return strings.TrimSpace(result.Stdout), err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// DeployTarget does upload -> (check) -> backup+swap+restart -> health. An unhealthy container is rolled back to the
// backup. The live file is only replaced after the upload (and for sing-box the config check) succeeded.
func DeployTarget(ctx context.Context, remote Remote, t deploy.DeployTarget, o DeployOptions) error {
	label := t.Label
	if err := reported(o.Report, "upload", label, func() (string, error) {
		_, err := run(ctx, remote, deploy.UploadScript(t), t.Content, "upload "+label)
		return deploy.NewPath(t.RemotePath), err
	}); err != nil {
		return err
	}

	if t.Check {
		if err := reported(o.Report, "check", label, func() (string, error) {
			if _, err := run(ctx, remote, deploy.CheckScript(t), "", "sing-box check"); err != nil {
				_, _ = remote(ctx, "rm -f "+deploy.Shq(deploy.NewPath(t.RemotePath)), "")
				return "", err
			}
			return "sing-box check passed", nil
		}); err != nil {
			return err
		}
	} else {
		o.report("check", StepSkipped, "", label)
	}

	if err := reported(o.Report, "apply", label, func() (string, error) {
		_, err := run(ctx, remote, deploy.SwapScript(t), "", "apply "+label)
		return fmt.Sprintf("restarted %s, backup %s", t.Container, deploy.BackupPath(t.RemotePath)), err
	}); err != nil {
		return err
	}

	settle, observe := o.timing()
	o.report("health", StepRunning, "", label)
	health, err := remote(ctx, deploy.HealthScript(t, settle, observe), "")
	if err == nil && health.Code == 0 {
		o.report("health", StepOK, t.Container+" is running", label)
		reportVersion(ctx, remote, t, o.Report)
		return nil
	}
	detail := fmt.Sprintf("%s is unhealthy\n%s", t.Container, health.Output())
	if err != nil {
		detail = err.Error()
	}
	o.report("health", StepFailed, detail, label)
	return restorePrevious(ctx, remote, t, o, label)
}

// restorePrevious puts the backup back after the new file is already live. The health check failed, or it could not be run.
func restorePrevious(ctx context.Context, remote Remote, t deploy.DeployTarget, o DeployOptions, label string) error {
	o.report("rollback", StepRunning, "", label)
	rollback, err := remote(ctx, deploy.RollbackScript(t), "")
	if err != nil {
		o.report("rollback", StepFailed, err.Error(), label)
		return &DeployError{Message: err.Error(), Err: err}
	}
	if rollback.Code != 0 {
		o.report("rollback", StepFailed, rollback.Output(), label)
		return &DeployError{Message: "unhealthy and rollback failed\n" + rollback.Output()}
	}
	settle, observe := o.timing()
	after, err := remote(ctx, deploy.HealthScript(t, settle, observe), "")
	if err != nil {
		o.report("rollback", StepFailed, err.Error(), label)
		return &DeployError{Message: err.Error(), Err: err}
	}
	recovered := after.Code == 0
	if recovered {
		o.report("rollback", StepOK, "previous version restored and running", label)
	} else {
		o.report("rollback", StepFailed, "previous version restored but STILL NOT HEALTHY", label)
	}
	state := "now running"
	if !recovered {
		state = "STILL NOT HEALTHY"
	}
	return &DeployError{Message: fmt.Sprintf("%s was unhealthy after deploying %s; restored the previous version (%s)", t.Container, label, state), RolledBack: true}
}

// reportVersion shows the version of the program the healthy container runs. The config is already live by then, so a
// failed lookup is only reported and never fails the deployment.
func reportVersion(ctx context.Context, remote Remote, t deploy.DeployTarget, report Report) {
	if t.Version == "" {
		return
	}
	_ = reported(report, "version", t.Label, func() (string, error) {
		result, err := remote(ctx, deploy.VersionScript(t), "")
		if err != nil {
			return "", err
		}
		if result.Code != 0 {
			return "", fmt.Errorf("%s version failed (exit %d)\n%s", t.Version, result.Code, result.Output())
		}
		return strings.TrimSpace(result.Stdout), nil
	})
}

// RollbackTarget restores the backup of the last deployment and restarts the container.
func RollbackTarget(ctx context.Context, remote Remote, t deploy.DeployTarget, o DeployOptions) error {
	if err := reported(o.Report, "rollback", t.Label, func() (string, error) {
		_, err := run(ctx, remote, deploy.RollbackScript(t), "", "rollback "+t.Label)
		return "restored " + deploy.BackupPath(t.RemotePath), err
	}); err != nil {
		return err
	}
	settle, observe := o.timing()
	o.report("health", StepRunning, "", t.Label)
	health, err := remote(ctx, deploy.HealthScript(t, settle, observe), "")
	if err != nil {
		o.report("health", StepFailed, err.Error(), t.Label)
		return &DeployError{Message: err.Error(), Err: err}
	}
	if health.Code == 0 {
		o.report("health", StepOK, t.Container+" is running", t.Label)
		return nil
	}
	o.report("health", StepFailed, health.Output(), t.Label)
	return &DeployError{Message: fmt.Sprintf("restored backup but %s is not healthy\n%s", t.Container, health.Output())}
}

// FirewallChanges is what a ufw run did: change lines (`+ 8300/tcp`, `- 465/tcp`) and any skip/failure notes.
type FirewallChanges struct {
	Changes []string
	Notes   []string
}

func SyncFirewall(ctx context.Context, remote Remote, ports []string, mode deploy.FirewallMode, includeUnmanaged bool) (FirewallChanges, error) {
	result, err := remote(ctx, deploy.FirewallScript(ports, mode, includeUnmanaged), "")
	if err != nil {
		return FirewallChanges{}, err
	}
	if result.Code != 0 {
		return FirewallChanges{}, &DeployError{Message: fmt.Sprintf("firewall step failed (exit %d)\n%s", result.Code, result.Output())}
	}
	var out FirewallChanges
	var failures []string
	for _, line := range strings.Split(strings.TrimSpace(result.Stdout), "\n") {
		switch {
		case line == "":
		case strings.HasPrefix(line, "+ ") || strings.HasPrefix(line, "- "):
			out.Changes = append(out.Changes, line)
		case strings.HasPrefix(line, "! "):
			failures = append(failures, line)
			out.Notes = append(out.Notes, line)
		default:
			out.Notes = append(out.Notes, line)
		}
	}
	if len(failures) > 0 {
		return out, &DeployError{Message: strings.Join(failures, "\n")}
	}
	return out, nil
}

// PlanTarget compares the file that would be deployed with the one on the server and reports the difference as a
// `diff` step: the first line says what changes, the rest is the diff. It reads, it never writes.
func PlanTarget(ctx context.Context, remote Remote, t deploy.DeployTarget, report Report) error {
	return reported(report, "diff", t.Label, func() (string, error) {
		result, err := remote(ctx, deploy.ReadScript(t), "")
		if err != nil {
			return "", &DeployError{Message: "read " + t.Label + " failed: " + err.Error()}
		}
		live := result.Stdout
		first := false
		switch result.Code {
		case 0:
		case 3:
			first, live = true, ""
		default:
			return "", &DeployError{Message: fmt.Sprintf("read %s failed (exit %d)\n%s", t.Label, result.Code, result.Output())}
		}
		diff, stat := UnifiedDiff(live, t.Content, 3)
		switch {
		case first:
			return fmt.Sprintf("first deployment: there is no config on the server yet (+%d lines)\n%s", stat.Added, diff), nil
		case stat.Same():
			return "no changes: the server already runs this config", nil
		}
		return fmt.Sprintf("changes: +%d -%d lines\n%s", stat.Added, stat.Removed, diff), nil
	})
}
