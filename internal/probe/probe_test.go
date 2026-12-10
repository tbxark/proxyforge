package probe

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/anytls"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/mixed"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/snell"
	"github.com/sagernet/sing-box/protocol/socks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tuic"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/jsonobj"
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

const testUUID = "123e4567-e89b-42d3-a456-426614174000"

// Every client protocol must be one sing-box accepts, field by field: the probe's own config is parsed with it.
func TestEveryClientProtocolIsAcceptedBySingbox(t *testing.T) {
	nodes := []graph.ClientNode{
		{Name: "T", Protocol: "trojan", Host: "h", Port: 1, Password: "p", SNI: "h"},
		{Name: "H", Protocol: "hysteria2", Host: "h", Port: 6, Password: "p", SNI: "h", UpMbps: 100, DownMbps: 100},
		{Name: "V", Protocol: "vless", Host: "h", Port: 2, UUID: testUUID, SNI: "h"},
		{Name: "M", Protocol: "vmess", Host: "h", Port: 3, UUID: testUUID, SNI: "h"},
		{Name: "S", Protocol: "shadowsocks", Host: "h", Port: 4, Method: "aes-256-gcm", Password: "p"},
		{Name: "U", Protocol: "tuic", Host: "h", Port: 5, UUID: testUUID, Password: "p", SNI: "h"},
	}
	text, err := json.Marshal(Config(nodes, "/tmp/x.log"))
	if err != nil {
		t.Fatal(err)
	}
	var options option.Options
	if err := options.UnmarshalJSONContext(boxContext(context.Background()), text); err != nil {
		t.Fatalf("sing-box rejected the client outbounds: %v\n%s", err, text)
	}
}

// The server side: all 10 server inbound protocols the graph generates must parse as sing-box inbounds.
func TestEveryServerProtocolIsAcceptedBySingbox(t *testing.T) {
	g := &graph.Graph{Version: 2,
		Nodes: []*graph.Node{
			{ID: "s", Type: graph.KindServer, Data: &graph.ServerData{Enabled: true, Name: "US", Domain: "us.example.com", SkipVerify: true, Generate: true}},
			{ID: "t", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "trojan", Ports: "8100", Password: "pw", Publish: true}},
			{ID: "h", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "hysteria2", Ports: "8200", Password: "pw", Publish: true}},
			{ID: "a", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "anytls", Ports: "8300", Password: "pw", Publish: true}},
			{ID: "n", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "snell", Ports: "8350", Password: "0123456789abcdef", Publish: true}},
			{ID: "v", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "vless", Ports: "8400", UUID: testUUID, Publish: true}},
			{ID: "m", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "vmess", Ports: "8500", UUID: testUUID, Publish: true}},
			{ID: "x", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "shadowsocks", Ports: "8600", Method: "2022-blake3-aes-128-gcm", Password: "AAAAAAAAAAAAAAAAAAAAAA==", Publish: true}},
			{ID: "u", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "tuic", Ports: "8700", UUID: testUUID, Password: "tuic-password", Publish: true}},
			{ID: "k", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "socks", Ports: "8800"}},
			{ID: "i", Type: graph.KindProxy, Data: &graph.ProxyData{Protocol: "mixed", Ports: "8900"}},
		},
	}
	for i, proxy := range []string{"t", "h", "a", "n", "v", "m", "x", "u", "k", "i"} {
		g.Edges = append(g.Edges, graph.Edge{ID: strconv.Itoa(i), Source: proxy, SourceHandle: "deploy", Target: "s", TargetHandle: "in"})
	}
	r := graph.Compile(g)
	if r.HasErrors() {
		t.Fatalf("errors: %+v", r.Issues)
	}
	var config string
	for _, f := range r.Files {
		if strings.HasSuffix(f.Path, "sing-box/config.json") {
			config = f.Content
		}
	}
	var options option.Options
	if err := options.UnmarshalJSONContext(serverContext(context.Background()), []byte(config)); err != nil {
		t.Fatalf("sing-box rejected the server config: %v\n%s", err, config)
	}
	if len(options.Inbounds) != 10 {
		t.Fatalf("parsed %d inbounds, want 10", len(options.Inbounds))
	}
}

// serverContext is boxContext with the inbounds of all server protocols, so server configs can be parsed too.
func serverContext(ctx context.Context) context.Context {
	inbounds := inbound.NewRegistry()
	vless.RegisterInbound(inbounds)
	vmess.RegisterInbound(inbounds)
	shadowsocks.RegisterInbound(inbounds)
	tuic.RegisterInbound(inbounds)
	trojan.RegisterInbound(inbounds)
	hysteria2.RegisterInbound(inbounds)
	anytls.RegisterInbound(inbounds)
	snell.RegisterInbound(inbounds)
	mixed.RegisterInbound(inbounds)
	socks.RegisterInbound(inbounds)
	return box.Context(ctx, inbounds, outboundRegistry(), endpoint.NewRegistry(), dnsTransports(), service.NewRegistry(), certificate.NewRegistry())
}

func TestNegativeTimeoutDefaultsAndRouteTimeoutErrorsDoNotClobberStage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	results, err := Run(context.Background(), []graph.ClientNode{node("A", "trojan", "ok.example.com", 443)}, Options{
		URL:            "http://probe.test/generate_204",
		TimeoutSeconds: -5,
		Dial: func(ctx context.Context, _ graph.ClientNode, network, _ string) (net.Conn, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) < 5*time.Second {
				t.Errorf("negative TimeoutSeconds should default to 10s, got ok=%v rem=%v", ok, time.Until(deadline))
			}
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	})
	if err != nil || len(results) != 1 || !results[0].OK {
		t.Fatalf("unexpected probe results: %+v, err=%v", results, err)
	}

	var routeErrs sync.Map
	recordRouteError(&routeErrs, "cancel", errors.Join(errors.New("wrapped"), context.Canceled))
	recordRouteError(&routeErrs, "deadline", context.DeadlineExceeded)
	recordRouteError(&routeErrs, "real", errors.New("connection refused"))
	if _, ok := routeErrs.Load("cancel"); ok {
		t.Error("context.Canceled should not be stored as route error")
	}
	if _, ok := routeErrs.Load("deadline"); ok {
		t.Error("context.DeadlineExceeded should not be stored as route error")
	}
	if got, ok := routeErrs.Load("real"); !ok || got.(error).Error() != "connection refused" {
		t.Errorf("real error = %v, %v", got, ok)
	}
}

func TestProbeNeverVerifiesCertificatesButLeavesTheNodesAlone(t *testing.T) {
	n := node("a", "anytls", "203.0.113.1", 8443)
	n.SkipVerify = false
	probed := withoutCertificateChecks([]graph.ClientNode{n})
	if len(probed) != 1 || !probed[0].SkipVerify {
		t.Fatalf("probe copy must skip certificate verification: %+v", probed)
	}
	if n.SkipVerify {
		t.Fatal("the caller's node must not change")
	}
	if got := graph.SingboxOutbound(probed[0]); !strings.Contains(jsonobj.MarshalIndent(got), `"insecure": true`) {
		t.Fatalf("outbound should be insecure: %s", jsonobj.MarshalIndent(got))
	}
}
