package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/probe"
)

func buildResult(t *testing.T, h *fakeHost, password string) *graph.CompileResult {
	t.Helper()
	b := &graph.Builder{}
	jp := b.Add(graph.KindServer, func(d any) {
		s := d.(*graph.ServerData)
		s.Name, s.Domain, s.SSH, s.SingboxPath = "JP", "jp.example.com", "jp", h.config
	})
	sub := b.Add(graph.KindSubscription, func(d any) { d.(*graph.SubscriptionData).Group = "main" })
	trojan := b.Add(graph.KindProxy, func(d any) {
		p := d.(*graph.ProxyData)
		p.Protocol, p.Password, p.Ports = "trojan", password, "8400"
	})
	b.Link(trojan, "deploy", jp, "in").Link(jp, "nodes", sub, "in")
	result := graph.Compile(b.Graph())
	if result.HasErrors() {
		t.Fatalf("issues: %+v", result.Issues)
	}
	return result
}

func okProbe(_ context.Context, nodes []graph.ClientNode) ([]probe.Result, error) {
	out := make([]probe.Result, len(nodes))
	for i, n := range nodes {
		out[i] = probe.Result{Node: n, OK: true, HTTPCode: 204, MS: 12}
	}
	return out, nil
}

func testDeps(h *fakeHost, probe func(context.Context, []graph.ClientNode) ([]probe.Result, error)) Deps {
	return Deps{RemoteFor: func(string) Remote { return h.remote }, Probe: probe, ObserveSeconds: 0.01}
}

func runOp(t *testing.T, kind JobKind, result *graph.CompileResult, options JobOptions, deps Deps) (bool, []JobEvent) {
	t.Helper()
	var events []JobEvent
	ok, err := RunOperation(context.Background(), kind, result, options, deps, func(e JobEvent) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	return ok, events
}

// steps lists finished steps as "target/step:status".
func steps(events []JobEvent) []string {
	var out []string
	for _, e := range events {
		if e.Type == "step" && e.Status != StepRunning {
			name := e.Step + ":" + string(e.Status)
			if e.Target != "" {
				name = e.Target + "/" + name
			}
			out = append(out, name)
		}
	}
	return out
}

func statuses(events []JobEvent, typ string) []StepStatus {
	var out []StepStatus
	for _, e := range events {
		if e.Type == typ {
			out = append(out, e.Status)
		}
	}
	return out
}

func find(events []JobEvent, typ string, status StepStatus) *JobEvent {
	for i := range events {
		if events[i].Type == typ && events[i].Status == status {
			return &events[i]
		}
	}
	return nil
}

func no(b bool) *bool { return &b }

func TestDeployOpensPortsDeploysPrunesThenProbes(t *testing.T) {
	h := newFakeHost(t)
	ok, events := runOp(t, KindDeploy, buildResult(t, h, "pw"), JobOptions{}, testDeps(h, okProbe))
	if !ok {
		t.Fatal("deploy failed")
	}
	assertEqual(t, steps(events), []string{
		"sing-box/preflight:ok", "firewall-open:ok",
		"sing-box/upload:ok", "sing-box/check:ok", "sing-box/apply:ok", "sing-box/health:ok", "sing-box/version:ok",
		"firewall-prune:ok",
	})
	start := events[0]
	if start.Type != "start" || start.Kind != KindDeploy || len(start.Servers) != 1 || start.Servers[0].Server != "JP" || start.Servers[0].SSH != "jp" || !reflectEq(start.Servers[0].Ports, []string{"8400/tcp"}) {
		t.Errorf("start = %+v", start)
	}
	assertEqual(t, statuses(events, "server"), []StepStatus{StepRunning, StepOK})
	assertEqual(t, statuses(events, "probe"), []StepStatus{StepRunning, StepOK})
	last := events[len(events)-1]
	if last.Type != "done" || last.OK == nil || !*last.OK || last.Summary != "deploy finished" {
		t.Errorf("last = %+v", last)
	}
	if !strings.Contains(h.live(t), `"listen_port": 8400`) {
		t.Error("config not deployed")
	}
	assertEqual(t, h.rules(t), []string{"22/tcp|", "80|", "443|", "8400/tcp|proxy-graph"})
}

func reflectEq(a, b []string) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

func TestDeployWithoutFirewallOrProbeOnRequest(t *testing.T) {
	h := newFakeHost(t)
	_, events := runOp(t, KindDeploy, buildResult(t, h, "pw"), JobOptions{Firewall: no(false), Test: no(false)}, testDeps(h, okProbe))
	for _, s := range steps(events) {
		if strings.HasPrefix(s, "firewall") {
			t.Errorf("firewall step %s", s)
		}
	}
	if find(events, "probe", StepRunning) != nil {
		t.Error("probe ran")
	}
	assertEqual(t, h.rules(t), []string{"22/tcp|", "80|", "443|"})
}

func TestDeployStopsAtTheFailingStep(t *testing.T) {
	h := newFakeHost(t)
	ok, events := runOp(t, KindDeploy, buildResult(t, h, "INVALID"), JobOptions{}, testDeps(h, okProbe)) // the fake docker rejects configs containing INVALID
	if ok {
		t.Fatal("deploy should fail")
	}
	failed := find(events, "step", StepFailed)
	if failed == nil || failed.Step != "check" || !strings.Contains(failed.Detail, "FATAL decode config") {
		t.Fatalf("failed = %+v", failed)
	}
	got := strings.Join(steps(events), " ")
	if strings.Contains(got, "apply:ok") || strings.Contains(got, "firewall-prune:ok") { // obsolete ports stay until a deploy succeeds
		t.Errorf("steps = %s", got)
	}
	if h.live(t) != "OLD" || h.restarts(t) != 0 {
		t.Errorf("live=%q restarts=%d", h.live(t), h.restarts(t))
	}
	assertEqual(t, statuses(events, "server"), []StepStatus{StepRunning, StepFailed})
	if find(events, "probe", StepRunning) != nil {
		t.Error("nothing was deployed, so there is nothing to probe")
	}
}

func TestDeployRollsBackAnUnhealthyContainerAndReportsIt(t *testing.T) {
	h := newFakeHost(t)
	ok, events := runOp(t, KindDeploy, buildResult(t, h, "BREAK"), JobOptions{}, testDeps(h, okProbe))
	got := strings.Join(steps(events), " ")
	if ok || !strings.Contains(got, "sing-box/health:failed") || !strings.Contains(got, "sing-box/rollback:ok") {
		t.Errorf("ok=%v steps=%s", ok, got)
	}
	if h.live(t) != "OLD" {
		t.Errorf("live = %q", h.live(t))
	}
}

func TestFailingProbeFailsTheJobWithPerNodeResults(t *testing.T) {
	h := newFakeHost(t)
	probe := func(_ context.Context, nodes []graph.ClientNode) ([]probe.Result, error) {
		return []probe.Result{{Node: nodes[0], Error: "timed out"}}, nil
	}
	ok, events := runOp(t, KindDeploy, buildResult(t, h, "pw"), JobOptions{}, testDeps(h, probe))
	e := find(events, "probe", StepFailed)
	if ok || e == nil || e.Detail != "1 of 1 nodes failed" || e.Results[0].Name != "JP-Trojan-8400" || e.Results[0].OK || e.Results[0].Error != "timed out" {
		t.Errorf("ok=%v probe=%+v", ok, e)
	}
}

func TestProbeResultsCarryTheTimingsAndLogOfEachNode(t *testing.T) {
	h := newFakeHost(t)
	probe := func(_ context.Context, nodes []graph.ClientNode) ([]probe.Result, error) {
		return []probe.Result{{Node: nodes[0], Error: "EOF", ConnectMS: 350, TLSMS: 180, Log: []string{"INFO outbound/trojan: connect"}}}, nil
	}
	_, events := runOp(t, KindDeploy, buildResult(t, h, "pw"), JobOptions{}, testDeps(h, probe))
	e := find(events, "probe", StepFailed)
	if e == nil {
		t.Fatal("no probe event")
	}
	text, _ := json.Marshal(e.Results[0])
	for _, want := range []string{`"connectMs":350`, `"tlsMs":180`, `"log":["INFO outbound/trojan: connect"]`} {
		if !strings.Contains(string(text), want) {
			t.Errorf("missing %s in %s", want, text)
		}
	}
}

func TestFailedProbeSetupIsAFailedProbeWithoutHidingTheDeploy(t *testing.T) {
	h := newFakeHost(t)
	probe := func(context.Context, []graph.ClientNode) ([]probe.Result, error) {
		return nil, errors.New("start sing-box: boom")
	}
	ok, events := runOp(t, KindDeploy, buildResult(t, h, "pw"), JobOptions{}, testDeps(h, probe))
	e := find(events, "probe", StepFailed)
	if ok || !strings.Contains(strings.Join(steps(events), " "), "sing-box/health:ok") || e == nil || !strings.Contains(e.Detail, "start sing-box: boom") {
		t.Errorf("ok=%v probe=%+v", ok, e)
	}
}

func TestRollbackGoesBackToThePreviousVersion(t *testing.T) {
	h := newFakeHost(t)
	result := buildResult(t, h, "pw")
	runOp(t, KindDeploy, result, JobOptions{Test: no(false)}, testDeps(h, okProbe))
	ok, events := runOp(t, KindRollback, result, JobOptions{}, testDeps(h, okProbe))
	assertEqual(t, steps(events), []string{"sing-box/rollback:ok", "sing-box/health:ok"})
	if !ok || h.live(t) != "OLD" {
		t.Errorf("ok=%v live=%q", ok, h.live(t))
	}
}

func TestFirewallPreviewAndApply(t *testing.T) {
	h := newFakeHost(t)
	result := buildResult(t, h, "pw")
	preview, events := runOp(t, KindFirewall, result, JobOptions{DryRun: no(true)}, testDeps(h, okProbe))
	_ = preview
	assertEqual(t, steps(events), []string{"firewall-plan:ok"})
	assertEqual(t, h.rules(t), []string{"22/tcp|", "80|", "443|"})
	_, events = runOp(t, KindFirewall, result, JobOptions{}, testDeps(h, okProbe))
	assertEqual(t, steps(events), []string{"firewall-open:ok", "firewall-prune:ok"})
	if got := strings.Join(h.rules(t), " "); !strings.Contains(got, "8400/tcp|proxy-graph") {
		t.Errorf("rules = %s", got)
	}
}

func TestSelectDeployments(t *testing.T) {
	h := newFakeHost(t)
	result := buildResult(t, h, "pw")
	got, err := SelectDeployments(result, []string{"jp"})
	if err != nil || len(got) != 1 || got[0].Server != "JP" {
		t.Errorf("got=%v err=%v", got, err)
	}
	_, err = SelectDeployments(result, []string{"nope"})
	if err == nil || err.Error() != `Unknown or undeployable server "nope" (deployable: JP)` {
		t.Errorf("err = %v", err)
	}
	if all, _ := SelectDeployments(result, nil); len(all) != 1 {
		t.Errorf("all = %v", all)
	}
}

func detailOf(events []JobEvent, step string) string {
	for _, e := range events {
		if e.Type == "step" && e.Step == step && e.Status != StepRunning {
			return e.Detail
		}
	}
	return ""
}

func TestPlanShowsTheDiffAndTheFirewallChangesWithoutChangingAnything(t *testing.T) {
	h := newFakeHost(t)
	result := buildResult(t, h, "pw")
	ok, events := runOp(t, KindPlan, result, JobOptions{}, testDeps(h, okProbe))
	if !ok {
		t.Fatal("plan failed")
	}
	assertEqual(t, steps(events), []string{"sing-box/preflight:ok", "sing-box/diff:ok", "firewall-plan:ok"})
	if d := detailOf(events, "diff"); !strings.HasPrefix(d, "changes: +") || !strings.Contains(d, "-OLD") || !strings.Contains(d, `+  "inbounds"`) {
		t.Errorf("diff = %q", d)
	}
	if fw := detailOf(events, "firewall-plan"); fw != "+ 8400/tcp" {
		t.Errorf("firewall = %q", fw)
	}
	if h.live(t) != "OLD" || h.restarts(t) != 0 || strings.Contains(strings.Join(h.rules(t), " "), "8400") || exists(h.config+".new") || exists(h.config+".bak") {
		t.Error("a plan must not change the server")
	}
	last := events[len(events)-1]
	if last.Type != "done" || last.Summary != "plan finished" {
		t.Errorf("last = %+v", last)
	}

	// once the config is deployed, the same plan says nothing changes
	runOp(t, KindDeploy, result, JobOptions{Test: no(false)}, testDeps(h, okProbe))
	_, events = runOp(t, KindPlan, result, JobOptions{}, testDeps(h, okProbe))
	if d := detailOf(events, "diff"); !strings.HasPrefix(d, "no changes") {
		t.Errorf("diff after deploy = %q", d)
	}
	if fw := detailOf(events, "firewall-plan"); fw != "already in sync" {
		t.Errorf("firewall after deploy = %q", fw)
	}
}

func TestPlanForAFirstDeploymentAndWithoutTheFirewall(t *testing.T) {
	h := newFakeHost(t)
	result := buildResult(t, h, "pw")
	if err := os.Remove(h.config); err != nil {
		t.Fatal(err)
	}
	_, events := runOp(t, KindPlan, result, JobOptions{Firewall: no(false)}, testDeps(h, okProbe))
	assertEqual(t, steps(events), []string{"sing-box/preflight:ok", "sing-box/diff:ok"})
	if d := detailOf(events, "diff"); !strings.HasPrefix(d, "first deployment") {
		t.Errorf("diff = %q", d)
	}
}

func TestPushFileReplacesTheFileAndKeepsItReadable(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "bundle.txt")
	for _, content := range []string{"first", "second"} {
		if err := PushFile(context.Background(), Local(nil), path, content); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Fatalf("file holds %q, want %q", got, content)
		}
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, want 0644", info.Mode().Perm())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("leftovers: %v", entries)
	}
	err := PushFile(context.Background(), Local(nil), filepath.Join(dir, "missing", "bundle.txt"), "x")
	if err == nil || !strings.Contains(err.Error(), "directory does not exist") {
		t.Errorf("a missing directory must fail clearly, got %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("a failed push touched the existing file: %v", err)
	}
}

func TestDeployStillProbesAndReportsPartialFirewallChangesWhenPruneFails(t *testing.T) {
	h := newFakeHost(t)
	result := buildResult(t, h, "pw")
	probed := false
	deps := testDeps(h, func(ctx context.Context, nodes []graph.ClientNode) ([]probe.Result, error) {
		probed = true
		return okProbe(ctx, nodes)
	})
	origRemote := deps.RemoteFor
	deps.RemoteFor = func(ssh string) Remote {
		base := origRemote(ssh)
		return func(ctx context.Context, script, stdin string) (Result, error) {
			if strings.Contains(script, "MODE=prune") {
				return Result{Code: 0, Stdout: "- 9001/tcp\n! failed to remove 9000/tcp\n"}, nil
			}
			return base(ctx, script, stdin)
		}
	}

	ok, events := runOp(t, KindDeploy, result, JobOptions{}, deps)
	if ok {
		t.Fatal("deploy should fail overall when firewall-prune fails")
	}
	if !probed {
		t.Fatal("probe must still run after successful DeployTarget even when firewall-prune fails")
	}
	assertEqual(t, statuses(events, "probe"), []StepStatus{StepRunning, StepOK})
	pruneDetail := detailOf(events, "firewall-prune")
	if !strings.Contains(pruneDetail, "- 9001/tcp") || !strings.Contains(pruneDetail, "! failed to remove 9000/tcp") {
		t.Fatalf("firewall-prune detail = %q, want both partial change and failure line", pruneDetail)
	}
	if strings.Contains(strings.Join(steps(events), " "), "error:failed") {
		t.Fatalf("firewall-prune failure should not emit duplicate error step: %v", steps(events))
	}
}

func TestTransportErrorInRollbackOrRestoreDoesNotEmitDuplicateErrorStep(t *testing.T) {
	transportErr := errors.New("ssh lost")

	t.Run("RollbackTarget health transport error", func(t *testing.T) {
		h := newFakeHost(t)
		result := buildResult(t, h, "pw")
		deps := Deps{
			RemoteFor: func(string) Remote {
				return func(_ context.Context, script, _ string) (Result, error) {
					if strings.Contains(script, "sleep ") {
						return Result{}, transportErr
					}
					return Result{Code: 0}, nil
				}
			},
			Probe:          okProbe,
			ObserveSeconds: 0.01,
		}
		ok, events := runOp(t, KindRollback, result, JobOptions{}, deps)
		if ok {
			t.Fatal("rollback should fail")
		}
		got := steps(events)
		assertEqual(t, got, []string{"sing-box/rollback:ok", "sing-box/health:failed"})
	})

	t.Run("restorePrevious rollback transport error", func(t *testing.T) {
		h := newFakeHost(t)
		result := buildResult(t, h, "pw")
		deps := Deps{
			RemoteFor: func(string) Remote {
				return func(_ context.Context, script, _ string) (Result, error) {
					if strings.Contains(script, "sleep ") {
						return Result{Code: 1}, nil
					}
					if strings.Contains(script, "no backup at ") {
						return Result{}, transportErr
					}
					return Result{Code: 0}, nil
				}
			},
			Probe:          okProbe,
			ObserveSeconds: 0.01,
		}
		ok, events := runOp(t, KindDeploy, result, JobOptions{Firewall: no(false)}, deps)
		if ok {
			t.Fatal("deploy should fail")
		}
		got := steps(events)
		if strings.Contains(strings.Join(got, " "), "error:failed") {
			t.Fatalf("duplicate error step emitted: %v", got)
		}
		if !strings.Contains(strings.Join(got, " "), "sing-box/rollback:failed") {
			t.Fatalf("expected sing-box/rollback:failed in %v", got)
		}
	})
}

func TestJobManagerContextCancelsRunningJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	jm := NewJobManagerContext(ctx)
	started := make(chan struct{})
	done := make(chan struct{})
	_, err := jm.Start(KindDeploy, func(runCtx context.Context, _ func(JobEvent)) (bool, error) {
		close(started)
		<-runCtx.Done()
		close(done)
		return false, runCtx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("job context was not cancelled when JobManager base context closed")
	}
}
