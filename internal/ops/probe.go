package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tbxark/proxy/internal/graph"
	"github.com/tbxark/proxy/internal/jsonobj"
)

// DefaultProbeURL answers 204 quickly from anywhere.
const DefaultProbeURL = "https://www.gstatic.com/generate_204"

type ProbeResult struct {
	Node     graph.ClientNode
	OK       bool
	HTTPCode int
	MS       int64
	Error    string
}

type ProbeOptions struct {
	Singbox        string
	URL            string
	TimeoutSeconds int
	// Startup is how long to wait for sing-box to open its local ports.
	Startup time.Duration
}

// FindSingbox looks for a sing-box binary: the explicit path, $SING_BOX_BIN, PATH, then the usual install locations.
func FindSingbox(explicit string) (string, error) {
	var candidates []string
	if explicit != "" {
		candidates = []string{explicit}
	} else {
		if env := os.Getenv("SING_BOX_BIN"); env != "" {
			candidates = append(candidates, env)
		}
		if path, err := exec.LookPath("sing-box"); err == nil {
			candidates = append(candidates, path)
		}
		candidates = append(candidates, "/opt/homebrew/bin/sing-box", "/usr/local/bin/sing-box")
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("sing-box not found. Install it (brew install sing-box) or pass --singbox <path>")
}

// ProbeConfig has one local SOCKS inbound per node, each routed to exactly that node's outbound. Anything else is
// rejected, so a routing mistake can never turn into a false "reachable" through a direct connection.
func ProbeConfig(nodes []graph.ClientNode, ports []int) (jsonobj.Obj, error) {
	if len(ports) != len(nodes) {
		return nil, fmt.Errorf("ProbeConfig needs one port per node")
	}
	inbounds, outbounds, rules := []any{}, []any{}, []any{}
	for i, node := range nodes {
		tag := fmt.Sprintf("probe-%d", i)
		inbounds = append(inbounds, jsonobj.O("type", "socks", "tag", tag, "listen", "127.0.0.1", "listen_port", ports[i]))
		outbounds = append(outbounds, graph.SingboxOutbound(node))
		rules = append(rules, jsonobj.O("inbound", tag, "outbound", node.Name))
	}
	rules = append(rules, jsonobj.O("action", "reject"))
	return jsonobj.O(
		"log", jsonobj.O("level", "warn", "timestamp", true),
		"dns", jsonobj.O("servers", []any{jsonobj.O("type", "local", "tag", "local")}),
		"inbounds", inbounds,
		"outbounds", outbounds,
		"route", jsonobj.O("default_domain_resolver", "local", "rules", rules),
	), nil
}

func freePorts(count int) ([]int, error) {
	var listeners []net.Listener
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	ports := make([]int, count)
	for i := range ports {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, l)
		ports[i] = l.Addr().(*net.TCPAddr).Port
	}
	return ports, nil
}

func waitForPorts(ctx context.Context, ports []int, done <-chan struct{}, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			return fmt.Errorf("sing-box exited early")
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		ready := true
		for _, p := range ports {
			c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), 200*time.Millisecond)
			if err != nil {
				ready = false
				break
			}
			_ = c.Close()
		}
		if ready {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for sing-box to listen")
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(l.b.String())
}

// ProbeNodes starts one local sing-box with a SOCKS inbound per node and fetches the URL through each node.
func ProbeNodes(ctx context.Context, nodes []graph.ClientNode, o ProbeOptions) ([]ProbeResult, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	url := o.URL
	if url == "" {
		url = DefaultProbeURL
	}
	timeout := o.TimeoutSeconds
	if timeout == 0 {
		timeout = 10
	}
	startup := o.Startup
	if startup == 0 {
		startup = 10 * time.Second
	}
	ports, err := freePorts(len(nodes))
	if err != nil {
		return nil, err
	}
	config, err := ProbeConfig(nodes, ports)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "proxygen-probe-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	configPath := filepath.Join(dir, "probe.json")
	text, _ := json.Marshal(config)
	if err := os.WriteFile(configPath, text, 0o600); err != nil { // contains node passwords
		return nil, err
	}

	check, err := Run(ctx, nil, "", o.Singbox, "check", "-c", configPath)
	if err != nil {
		return nil, err
	}
	if check.Code != 0 {
		return nil, fmt.Errorf("sing-box rejected the probe config:\n%s", check.Output())
	}

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(runCtx, o.Singbox, "run", "-c", configPath)
	log := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() { stop(); <-exited }()
	if err := waitForPorts(ctx, ports, exited, startup); err != nil {
		return nil, fmt.Errorf("%v\n%s", err, log.String())
	}

	results := make([]ProbeResult, len(nodes))
	var wg sync.WaitGroup
	for i, node := range nodes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started := time.Now()
			out, err := Run(ctx, nil, "", "curl", "-sS", "-o", "/dev/null", "-w", "%{http_code}", "--max-time", strconv.Itoa(timeout),
				"--socks5-hostname", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports[i])), url)
			code, _ := strconv.Atoi(strings.TrimSpace(out.Stdout))
			ok := err == nil && out.Code == 0 && code >= 200 && code < 300
			result := ProbeResult{Node: node, OK: ok, HTTPCode: code, MS: time.Since(started).Milliseconds()}
			if !ok {
				result.Error = strings.TrimSpace(out.Stderr)
				if err != nil {
					result.Error = err.Error()
				}
				if result.Error == "" {
					result.Error = fmt.Sprintf("HTTP %d", code)
				}
			}
			results[i] = result
		}()
	}
	wg.Wait()
	return results, nil
}

// FormatProbe renders results for a terminal.
func FormatProbe(results []ProbeResult) []string {
	width := 4
	for _, r := range results {
		width = max(width, len(r.Node.Name))
	}
	lines := make([]string, len(results))
	for i, r := range results {
		mark, detail := "✗", r.Error
		if r.OK {
			mark, detail = "✓", fmt.Sprintf("%d ms", r.MS)
		}
		lines[i] = fmt.Sprintf("  %s %-*s  %-32s  %s", mark, width, r.Node.Name, fmt.Sprintf("%s:%d", r.Node.Host, r.Node.Port), detail)
	}
	return lines
}
