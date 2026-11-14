package probe

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tbxark/proxy/internal/graph"
	"github.com/tbxark/proxy/internal/jsonobj"
)

func node(name, protocol, host string, port int) graph.ClientNode {
	return graph.ClientNode{Name: name, ServerName: "s", Protocol: protocol, Host: host, Port: port, SNI: host, Password: "pw", SkipVerify: true}
}

func TestConfigHasOnlyTheNodeOutbounds(t *testing.T) {
	text := jsonobj.MarshalIndent(Config([]graph.ClientNode{node("A", "trojan", "a.example.com", 443), node("B", "snell", "b.example.com", 8400)}, "/tmp/x.log"))
	for _, want := range []string{
		`"tag": "A"`, `"tag": "B"`, `"output": "/tmp/x.log"`, `"default_domain_resolver": "local"`,
		`"inbound": "A"`, `"outbound": "A"`, `"inbound": "B"`, `"outbound": "B"`, `"action": "reject"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	if strings.Contains(text, `"inbounds"`) {
		t.Errorf("a probe must not listen on anything:\n%s", text)
	}
	if !strings.Contains(text[strings.Index(text, `"rules"`):], `"action": "reject"`) {
		t.Error("the reject rule must come last")
	}
}

// fakeDial answers HTTP 204 for nodes on ok.example.com and refuses the others, like a reachable and an unreachable node.
func fakeDial(t *testing.T) func(context.Context, graph.ClientNode, string, string) (net.Conn, error) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(srv.Close)
	return func(ctx context.Context, n graph.ClientNode, network, _ string) (net.Conn, error) {
		if n.Host != "ok.example.com" {
			return nil, errors.New("connection refused")
		}
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
}

func TestRunReportsReachableAndUnreachableSeparately(t *testing.T) {
	results, err := Run(context.Background(), []graph.ClientNode{node("Good", "trojan", "ok.example.com", 443), node("Bad", "trojan", "down.example.com", 443)},
		Options{URL: "http://probe.test/generate_204", TimeoutSeconds: 5, Dial: fakeDial(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Node.Name != "Good" || !results[0].OK || results[1].Node.Name != "Bad" || results[1].OK {
		t.Fatalf("results = %+v", results)
	}
	if results[0].HTTPCode != 204 || !strings.Contains(results[1].Error, "connection refused") {
		t.Errorf("results = %+v", results)
	}
	lines := Format(results, false)
	if !strings.Contains(lines[0], "✓ Good") || !strings.Contains(lines[1], "✗ Bad") {
		t.Errorf("lines = %q", lines)
	}
}

func TestFormatShowsLogsOfFailedNodesAndOfAllWhenVerbose(t *testing.T) {
	results := []Result{
		{Node: node("Good", "trojan", "g", 1), OK: true, MS: 5, Log: []string{"INFO good line"}},
		{Node: node("Bad", "trojan", "b", 1), Error: "boom", Log: []string{"ERROR bad line"}},
	}
	quiet := strings.Join(Format(results, false), "\n")
	if strings.Contains(quiet, "good line") || !strings.Contains(quiet, "bad line") {
		t.Errorf("quiet output:\n%s", quiet)
	}
	if verbose := strings.Join(Format(results, true), "\n"); !strings.Contains(verbose, "good line") {
		t.Errorf("verbose output:\n%s", verbose)
	}
}

// The real sing-box library: every protocol the graph produces must be registered, and a node nobody listens for
// fails with an error and log lines of its own.
func TestRunWithTheEmbeddedSingbox(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close() // nothing listens here any more
	nodes := []graph.ClientNode{
		node("T", "trojan", "127.0.0.1", port), node("H", "hysteria2", "127.0.0.1", port),
		node("A", "anytls", "127.0.0.1", port), node("S", "snell", "127.0.0.1", port),
	}
	results, err := Run(context.Background(), nodes, Options{URL: "http://probe.test/", TimeoutSeconds: 3})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.OK || r.Error == "" {
			t.Errorf("%s should have failed: %+v", r.Node.Name, r)
		}
	}
	if len(results[0].Log) == 0 {
		t.Errorf("no log lines for %s", results[0].Node.Name)
	}
}

func TestRunSaysWhereATimedOutRequestWasStuck(t *testing.T) {
	stuck := func(ctx context.Context, _ graph.ClientNode, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	results, err := Run(context.Background(), []graph.ClientNode{node("Slow", "trojan", "slow.example.com", 443)}, Options{URL: "http://probe.test/", TimeoutSeconds: 1, Dial: stuck})
	if err != nil {
		t.Fatal(err)
	}
	if want := "timed out after 1s connecting through the node"; results[0].Error != want {
		t.Errorf("error = %q, want %q", results[0].Error, want)
	}
}
