package ops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/deploy"
)

func newDeployFixture(t *testing.T) (*fakeHost, deploy.DeployTarget, DeployOptions, *[]string) {
	h := newFakeHost(t)
	var logs []string
	o := DeployOptions{ObserveSeconds: 0.01, Report: func(step string, status StepStatus, detail, target string) {
		logs = append(logs, step+":"+string(status))
	}}
	target := deploy.DeployTarget{Label: "sing-box", RemotePath: h.config, Container: "sing-box", Content: "NEW", Check: true, Version: "sing-box version"}
	return h, target, o, &logs
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestDeployUploadsChecksBacksUpSwapsAndRestarts(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	ctx := context.Background()
	if err := Preflight(ctx, h.remote, []deploy.DeployTarget{target}, o.Report); err != nil {
		t.Fatal(err)
	}
	if err := DeployTarget(ctx, h.remote, target, o); err != nil {
		t.Fatal(err)
	}
	if got := h.live(t); got != "NEW" {
		t.Errorf("live = %q", got)
	}
	if got := readFile(t, h.config+".bak"); got != "OLD" {
		t.Errorf("backup = %q", got)
	}
	if exists(h.config + ".new") {
		t.Error("the .new file should be gone")
	}
	if n := h.restarts(t); n != 1 {
		t.Errorf("restarts = %d", n)
	}
}

func TestDeployReportsTheRunningVersion(t *testing.T) {
	h, target, _, _ := newDeployFixture(t)
	var versions []string
	o := DeployOptions{ObserveSeconds: 0.01, Report: func(step string, status StepStatus, detail, _ string) {
		if step == "version" && status == StepOK {
			versions = append(versions, detail)
		}
	}}
	if err := DeployTarget(context.Background(), h.remote, target, o); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0] != "sing-box version 1.12.0" {
		t.Errorf("versions = %q", versions)
	}
}

func TestDeployLeavesLiveFileAloneWhenCheckFails(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	target.Content = "INVALID"
	err := DeployTarget(context.Background(), h.remote, target, o)
	if err == nil || !strings.Contains(err.Error(), "sing-box check failed") || !strings.Contains(err.Error(), "FATAL decode config") {
		t.Fatalf("err = %v", err)
	}
	if h.live(t) != "OLD" || exists(h.config+".new") || h.restarts(t) != 0 {
		t.Errorf("live=%q new=%v restarts=%d", h.live(t), exists(h.config+".new"), h.restarts(t))
	}
}

func TestDeployRollsBackWhenContainerIsUnhealthy(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	target.Content = "BREAK"
	err := DeployTarget(context.Background(), h.remote, target, o)
	var de *DeployError
	if !errors.As(err, &de) || !de.RolledBack || !strings.Contains(de.Message, "now running") {
		t.Fatalf("err = %v", err)
	}
	if h.live(t) != "OLD" || h.restarts(t) != 2 {
		t.Errorf("live=%q restarts=%d", h.live(t), h.restarts(t))
	}
}

func TestDeploySkipsCheckForPlainFiles(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	target.Check, target.Content = false, "INVALID"
	if err := DeployTarget(context.Background(), h.remote, target, o); err != nil {
		t.Fatal(err)
	}
	if h.live(t) != "INVALID" {
		t.Errorf("live = %q", h.live(t))
	}
}

func TestPreflightFailsBeforeChangingAnything(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	if err := os.Remove(filepath.Join(h.docker, "sing-box.exists")); err != nil {
		t.Fatal(err)
	}
	err := Preflight(context.Background(), h.remote, []deploy.DeployTarget{target}, o.Report)
	if err == nil || !strings.Contains(err.Error(), "preflight sing-box failed") {
		t.Fatalf("err = %v", err)
	}
	if h.live(t) != "OLD" {
		t.Error("live file changed")
	}
}

func TestPreflightFailsWhenDirectoryIsNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	h, target, o, _ := newDeployFixture(t)
	dir := filepath.Dir(h.config)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	err := Preflight(context.Background(), h.remote, []deploy.DeployTarget{target}, o.Report)
	if err == nil || !strings.Contains(err.Error(), "not writable") {
		t.Fatalf("err = %v", err)
	}
}

func TestRollbackRestoresTheBackupAndRestarts(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	ctx := context.Background()
	if err := DeployTarget(ctx, h.remote, target, o); err != nil {
		t.Fatal(err)
	}
	if err := RollbackTarget(ctx, h.remote, target, o); err != nil {
		t.Fatal(err)
	}
	if h.live(t) != "OLD" || h.restarts(t) != 2 {
		t.Errorf("live=%q restarts=%d", h.live(t), h.restarts(t))
	}
}

func TestRollbackWithoutBackupIsAnError(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	err := RollbackTarget(context.Background(), h.remote, target, o)
	if err == nil || !strings.Contains(err.Error(), "no backup") {
		t.Fatalf("err = %v", err)
	}
}

func TestPathsAreQuotedSoOddCharactersCannotBreakOut(t *testing.T) {
	h, target, o, _ := newDeployFixture(t)
	odd := filepath.Join(filepath.Dir(h.config), "it's here.json")
	writeFile(t, odd, "OLD")
	target.RemotePath = odd
	if err := DeployTarget(context.Background(), h.remote, target, o); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, odd); got != "NEW" {
		t.Errorf("content = %q", got)
	}
}

func TestRestorePreviousAndRollbackTargetReportStepFailedOnTransportError(t *testing.T) {
	transportErr := errors.New("ssh connection lost")
	target := deploy.DeployTarget{Label: "sing-box", RemotePath: "/etc/sing-box/config.json", Container: "sing-box"}

	t.Run("restorePrevious rollback remote error", func(t *testing.T) {
		var statuses []string
		o := DeployOptions{Report: func(step string, status StepStatus, detail, _ string) {
			statuses = append(statuses, step+":"+string(status)+":"+detail)
		}}
		remote := func(_ context.Context, script, _ string) (Result, error) {
			if strings.Contains(script, "sleep ") {
				return Result{Code: 1}, nil // health fails -> triggers restorePrevious
			}
			if strings.Contains(script, "no backup at ") {
				return Result{}, transportErr // RollbackScript remote() fails
			}
			return Result{Code: 0}, nil
		}
		err := DeployTarget(context.Background(), remote, target, o)
		if !errors.Is(err, transportErr) {
			t.Fatalf("got %v, want %v", err, transportErr)
		}
		if !strings.Contains(strings.Join(statuses, "\n"), "rollback:failed:ssh connection lost") {
			t.Fatalf("expected rollback:failed report, got %v", statuses)
		}
	})

	t.Run("RollbackTarget health remote error", func(t *testing.T) {
		var statuses []string
		o := DeployOptions{Report: func(step string, status StepStatus, detail, _ string) {
			statuses = append(statuses, step+":"+string(status)+":"+detail)
		}}
		remote := func(_ context.Context, script, _ string) (Result, error) {
			if strings.Contains(script, "sleep ") {
				return Result{}, transportErr
			}
			return Result{Code: 0}, nil
		}
		err := RollbackTarget(context.Background(), remote, target, o)
		if !errors.Is(err, transportErr) {
			t.Fatalf("got %v, want %v", err, transportErr)
		}
		if !strings.Contains(strings.Join(statuses, "\n"), "health:failed:ssh connection lost") {
			t.Fatalf("expected health:failed report, got %v", statuses)
		}
	})
}
