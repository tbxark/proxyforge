package ops

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tbxark/proxyforge/internal/deploy"
	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/probe"
)

// The deploy / rollback / firewall workflows, shared by the CLI and the web server. They never print: they emit
// structured events, which the CLI formats as text and the web UI shows as live progress.

type JobKind string

const (
	KindDeploy   JobKind = "deploy"
	KindRollback JobKind = "rollback"
	KindFirewall JobKind = "firewall"
	// KindPlan changes nothing: it shows what a deployment would change (config diff and ufw rules).
	KindPlan JobKind = "plan"
)

func (k JobKind) Valid() bool {
	return k == KindDeploy || k == KindRollback || k == KindFirewall || k == KindPlan
}

type JobOptions struct {
	// Servers to act on, by the names drawn on the canvas; all deployable servers when empty.
	Servers []string `json:"servers,omitempty"`
	// Firewall (deploy): keep ufw in step with the graph (default true).
	Firewall *bool `json:"firewall,omitempty"`
	// PruneUnmanaged also removes ufw rules this tool did not create (never 22/80/443).
	PruneUnmanaged *bool `json:"pruneUnmanaged,omitempty"`
	// Test (deploy): probe the nodes through the local sing-box afterwards (default true).
	Test *bool `json:"test,omitempty"`
	// DryRun (firewall): only report what would change.
	DryRun *bool `json:"dryRun,omitempty"`
}

func flag(p *bool, fallback bool) bool {
	if p == nil {
		return fallback
	}
	return *p
}

func (o JobOptions) firewall() bool       { return flag(o.Firewall, true) }
func (o JobOptions) pruneUnmanaged() bool { return flag(o.PruneUnmanaged, false) }
func (o JobOptions) test() bool           { return flag(o.Test, true) }
func (o JobOptions) dryRun() bool         { return flag(o.DryRun, false) }

type ProbeSummary struct {
	Name     string `json:"name"`
	Server   string `json:"server"`
	Endpoint string `json:"endpoint"`
	OK       bool   `json:"ok"`
	MS       int64  `json:"ms"`
	Error    string `json:"error"`
	// The time spent connecting to the node (including its own handshake), in the TLS handshake with the target
	// through it, and waiting for the first byte; and what sing-box logged about the node.
	ConnectMS   int64    `json:"connectMs,omitempty"`
	TLSMS       int64    `json:"tlsMs,omitempty"`
	FirstByteMS int64    `json:"firstByteMs,omitempty"`
	Log         []string `json:"log,omitempty"`
}

type PlanServer struct {
	Server  string   `json:"server"`
	SSH     string   `json:"ssh"`
	Targets []string `json:"targets"`
	Ports   []string `json:"ports"`
}

// JobEvent is one line of a job's progress; Type says which of the other fields are set.
//
//	start:  Kind, Options, Servers
//	server: Server, Status
//	step:   Server, Step, Target?, Status, Detail?
//	probe:  Status, Detail?, Results?
//	done:   OK, Summary
type JobEvent struct {
	Type    string         `json:"type"`
	Kind    JobKind        `json:"kind,omitempty"`
	Options *JobOptions    `json:"options,omitempty"`
	Servers []PlanServer   `json:"servers,omitempty"`
	Server  string         `json:"server,omitempty"`
	Step    string         `json:"step,omitempty"`
	Target  string         `json:"target,omitempty"`
	Status  StepStatus     `json:"status,omitempty"`
	Detail  string         `json:"detail,omitempty"`
	Results []ProbeSummary `json:"results,omitempty"`
	OK      *bool          `json:"ok,omitempty"`
	Summary string         `json:"summary,omitempty"`
}

// Deps is how jobs reach the outside world; real ssh and the embedded sing-box by default, replaced in tests.
type Deps struct {
	RemoteFor func(ssh string) Remote
	// SudoPassword is for servers set to run with sudo, when their sudo asks for one. It lives in memory for the job
	// only and never goes into events, files or logs.
	SudoPassword string
	// Probe tests nodes through the embedded sing-box.
	Probe          func(ctx context.Context, nodes []graph.ClientNode) ([]probe.Result, error)
	SettleSeconds  float64
	ObserveSeconds float64
}

// SelectDeployments picks the deployments named in `names` (all when empty).
func SelectDeployments(result *graph.CompileResult, names []string) ([]graph.Deployment, error) {
	var wanted []string
	for _, n := range names {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			wanted = append(wanted, n)
		}
	}
	known := make([]string, len(result.Deployments))
	for i, d := range result.Deployments {
		known[i] = d.Server
	}
	for _, name := range wanted {
		if !slices.ContainsFunc(known, func(k string) bool { return strings.ToLower(k) == name }) {
			list := strings.Join(known, ", ")
			if list == "" {
				list = "none: give servers an ssh alias and keep \"Generate server config\" on"
			}
			return nil, fmt.Errorf("Unknown or undeployable server %q (deployable: %s)", name, list)
		}
	}
	var chosen []graph.Deployment
	for _, d := range result.Deployments {
		if len(wanted) == 0 || slices.Contains(wanted, strings.ToLower(d.Server)) {
			chosen = append(chosen, d)
		}
	}
	if len(chosen) == 0 {
		return nil, fmt.Errorf("Nothing to deploy for that selection")
	}
	return chosen, nil
}

func ptr[T any](v T) *T { return &v }

// RunOperation runs one job and reports every step to emit. It returns whether everything went well.
func RunOperation(ctx context.Context, kind JobKind, result *graph.CompileResult, options JobOptions, deps Deps, emit func(JobEvent)) (bool, error) {
	plan, err := SelectDeployments(result, options.Servers)
	if err != nil {
		return false, err
	}
	start := JobEvent{Type: "start", Kind: kind, Options: &options, Servers: []PlanServer{}}
	for _, d := range plan {
		labels := []string{}
		for _, t := range d.Targets {
			labels = append(labels, t.Label)
		}
		start.Servers = append(start.Servers, PlanServer{Server: d.Server, SSH: d.SSH, Targets: labels, Ports: d.Ports})
	}
	emit(start)

	firewall := kind == KindFirewall || ((kind == KindDeploy || kind == KindPlan) && options.firewall())
	var deployed []string
	failures := 0

	for _, deployment := range plan {
		server := deployment.Server
		remote := Connect(deps.RemoteFor, deployment, deps.SudoPassword)
		report := func(target string) Report {
			return func(step string, status StepStatus, detail, label string) {
				if label == "" {
					label = target
				}
				emit(JobEvent{Type: "step", Server: server, Step: step, Status: status, Detail: detail, Target: label})
			}
		}
		timing := DeployOptions{SettleSeconds: deps.SettleSeconds, ObserveSeconds: deps.ObserveSeconds}
		fw := func(step string, mode deploy.FirewallMode) error {
			emit(JobEvent{Type: "step", Server: server, Step: step, Status: StepRunning})
			changes, err := SyncFirewall(ctx, remote, deployment.Ports, mode, options.pruneUnmanaged())
			if err != nil {
				lines := append(append([]string{}, changes.Changes...), err.Error())
				detail := strings.Join(lines, "\n")
				emit(JobEvent{Type: "step", Server: server, Step: step, Status: StepFailed, Detail: detail})
				return &DeployError{Message: detail, Err: err}
			}
			lines := append(append([]string{}, changes.Changes...), changes.Notes...)
			status := StepOK
			for _, n := range changes.Notes {
				if strings.HasPrefix(n, "skip") && len(changes.Changes) == 0 {
					status = StepSkipped
				}
			}
			detail := strings.Join(lines, "\n")
			if detail == "" {
				detail = "already in sync"
			}
			emit(JobEvent{Type: "step", Server: server, Step: step, Status: status, Detail: detail})
			return nil
		}

		emit(JobEvent{Type: "server", Server: server, Status: StepRunning})
		err := func() error {
			switch kind {
			case KindPlan:
				if err := Preflight(ctx, remote, deployment.Targets, report("")); err != nil {
					return err
				}
				for _, t := range deployment.Targets {
					if err := PlanTarget(ctx, remote, t, report(t.Label)); err != nil {
						return err
					}
				}
				if firewall {
					return fw("firewall-plan", deploy.FirewallPlan)
				}
			case KindFirewall:
				if options.dryRun() {
					return fw("firewall-plan", deploy.FirewallPlan)
				}
				if err := fw("firewall-open", deploy.FirewallAdd); err != nil {
					return err
				}
				return fw("firewall-prune", deploy.FirewallPrune)
			case KindDeploy:
				if err := Preflight(ctx, remote, deployment.Targets, report("")); err != nil {
					return err
				}
				// New ports are opened before the new config starts; obsolete ones are removed only once it is healthy,
				// so a rollback never leaves the previous configuration without its ports.
				if firewall {
					if err := fw("firewall-open", deploy.FirewallAdd); err != nil {
						return err
					}
				}
				for _, t := range deployment.Targets {
					o := timing
					o.Report = report(t.Label)
					if err := DeployTarget(ctx, remote, t, o); err != nil {
						return err
					}
				}
				deployed = append(deployed, server)
				if firewall {
					if err := fw("firewall-prune", deploy.FirewallPrune); err != nil {
						return err
					}
				}
			default:
				for _, t := range deployment.Targets {
					o := timing
					o.Report = report(t.Label)
					if err := RollbackTarget(ctx, remote, t, o); err != nil {
						return err
					}
				}
			}
			return nil
		}()
		if err != nil {
			failures++
			// A failing step already carried its detail; anything else (ssh itself failing) is made visible here.
			var deployErr *DeployError
			if !errors.As(err, &deployErr) {
				emit(JobEvent{Type: "step", Server: server, Step: "error", Status: StepFailed, Detail: err.Error()})
			}
			emit(JobEvent{Type: "server", Server: server, Status: StepFailed})
		} else {
			emit(JobEvent{Type: "server", Server: server, Status: StepOK})
		}
	}

	if kind == KindDeploy && options.test() && len(deployed) > 0 {
		emit(JobEvent{Type: "probe", Status: StepRunning})
		var nodes []graph.ClientNode
		for _, n := range result.Nodes {
			if slices.Contains(deployed, n.ServerName) {
				nodes = append(nodes, n)
			}
		}
		if len(nodes) == 0 {
			emit(JobEvent{Type: "probe", Status: StepSkipped, Detail: "no client nodes to test"})
		} else if results, err := deps.Probe(ctx, nodes); err != nil {
			failures++
			emit(JobEvent{Type: "probe", Status: StepFailed, Detail: err.Error()})
		} else {
			summary := make([]ProbeSummary, len(results))
			failed := 0
			for i, r := range results {
				summary[i] = ProbeSummary{Name: r.Node.Name, Server: r.Node.ServerName, Endpoint: fmt.Sprintf("%s:%d", r.Node.Host, r.Node.Port), OK: r.OK, MS: r.MS, Error: r.Error,
					ConnectMS: r.ConnectMS, TLSMS: r.TLSMS, FirstByteMS: r.FirstByteMS, Log: r.Log}
				if !r.OK {
					failed++
				}
			}
			status, detail := StepOK, fmt.Sprintf("%d nodes reachable", len(summary))
			if failed > 0 {
				failures++
				status, detail = StepFailed, fmt.Sprintf("%d of %d nodes failed", failed, len(summary))
			}
			emit(JobEvent{Type: "probe", Status: status, Detail: detail, Results: summary})
		}
	}

	ok := failures == 0
	summary := fmt.Sprintf("%s finished", kind)
	if !ok {
		plural := "s"
		if failures == 1 {
			plural = ""
		}
		summary = fmt.Sprintf("%s finished with %d problem%s", kind, failures, plural)
	}
	emit(JobEvent{Type: "done", OK: ptr(ok), Summary: summary})
	return ok, nil
}
