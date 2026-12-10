package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/ops"
	"github.com/tbxark/proxyforge/internal/probe"
)

var stepLabel = map[string]string{
	"preflight": "preflight", "diff": "diff", "firewall-plan": "ufw plan", "firewall-open": "ufw open", "firewall-prune": "ufw prune",
	"upload": "upload", "check": "check", "apply": "apply", "health": "health", "version": "version", "rollback": "rollback", "error": "error",
}

// printEvent is the text rendering of the job events, for the terminal.
func printEvent(e ops.JobEvent) {
	switch {
	case e.Type == "server" && e.Status == ops.StepRunning:
		fmt.Printf("\n== %s ==\n", e.Server)
	case e.Type == "step" && e.Status != ops.StepRunning:
		mark := map[ops.StepStatus]string{ops.StepOK: "✓", ops.StepFailed: "✗", ops.StepSkipped: "-"}[e.Status]
		lines := strings.Split(e.Detail, "\n")
		first := ""
		if lines[0] != "" {
			first = " — " + lines[0]
		}
		target := ""
		if e.Target != "" {
			target = e.Target + ": "
		}
		label := stepLabel[e.Step]
		if label == "" {
			label = e.Step
		}
		fmt.Printf("  %s %s%s%s\n", mark, target, label, first)
		for _, line := range lines[1:] {
			fmt.Println("      " + line)
		}
	case e.Type == "probe":
		if e.Status == ops.StepRunning {
			fmt.Println("\n== connectivity test ==")
			return
		}
		for _, r := range e.Results {
			mark, detail := "✗", r.Error
			if r.OK {
				mark, detail = "✓", fmt.Sprintf("%d ms", r.MS)
			}
			fmt.Printf("  %s %-24s %-36s %s\n", mark, r.Name, r.Endpoint, detail)
		}
		fmt.Println("  " + e.Detail)
	}
}

func confirm(question string, assumeYes bool) error {
	if assumeYes {
		return nil
	}
	if info, err := os.Stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return errors.New("Refusing to continue without confirmation; pass --yes in non-interactive use")
	}
	fmt.Printf("%s [y/N] ", question)
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		return errors.New("Aborted")
	}
	return nil
}

func operate(ctx context.Context, kind ops.JobKind, result *graph.CompileResult, servers []string, o *options) error {
	if kind == ops.KindRollback && o.dryRun {
		// The preview compares the config about to be deployed with the live one; it says nothing about the backup.
		return errors.New("rollback has no --dry-run (it restores the .bak file; use deploy --dry-run to preview a deployment)")
	}
	plan, err := ops.SelectDeployments(result, servers)
	if err != nil {
		return err
	}
	firewall := kind == ops.KindFirewall || (kind == ops.KindDeploy && !o.noFirewall)
	yes, no := true, false
	options := ops.JobOptions{Servers: servers, Firewall: &yes, PruneUnmanaged: &o.prune, Test: &yes, DryRun: &o.dryRun}
	if o.noFirewall {
		options.Firewall = &no
	}
	if o.noTest {
		options.Test = &no
	}
	deps := ops.Deps{RemoteFor: ops.SSH, Probe: func(ctx context.Context, nodes []graph.ClientNode) ([]probe.Result, error) {
		return probe.Run(ctx, nodes, probe.Options{URL: o.url, TimeoutSeconds: o.timeout})
	}}

	fmt.Printf("%s plan:\n", map[ops.JobKind]string{ops.KindDeploy: "Deploy", ops.KindRollback: "Rollback", ops.KindFirewall: "Firewall"}[kind])
	for _, d := range plan {
		var targets []string
		for _, t := range d.Targets {
			targets = append(targets, fmt.Sprintf("%s -> %s (restart %s)", t.Label, t.RemotePath, t.Container))
		}
		fmt.Printf("  %s (ssh %s): %s\n", d.Server, d.SSH, strings.Join(targets, "; "))
		if firewall {
			ports := strings.Join(d.Ports, " ")
			if ports == "" {
				ports = "nothing"
			}
			fmt.Printf("    ufw: keeps %s open (22/80/443 untouched)\n", ports)
		}
	}
	if o.dryRun {
		deps.SudoPassword = askSudoPassword(plan)
		// A read-only look at what would change (config diff and ufw rules); nothing is modified. A firewall run has its own
		// dry run, which reads ufw only and does not need the containers.
		preview := ops.KindPlan
		if kind == ops.KindFirewall {
			preview = ops.KindFirewall
		}
		ok, err := ops.RunOperation(ctx, preview, result, options, deps, printEvent)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("finished with problems")
		}
		fmt.Println("Dry run: nothing was changed.")
		return nil
	}
	question := map[ops.JobKind]string{ops.KindDeploy: "Deploy and restart containers on these servers?", ops.KindRollback: "Restore the previous version and restart?", ops.KindFirewall: "Change ufw rules on these servers?"}[kind]
	if err := confirm(question, o.yes); err != nil {
		return err
	}
	deps.SudoPassword = askSudoPassword(plan)
	ok, err := ops.RunOperation(ctx, kind, result, options, deps, printEvent)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("finished with problems")
	}
	return nil
}
