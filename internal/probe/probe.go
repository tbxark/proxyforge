// Package probe tests client nodes with the sing-box library: every node's outbound is dialed in process, so there is no
// sing-box binary, no local port and no subprocess, and the log lines of a node come back with its result.
package probe

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/service"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// DefaultURL answers 204 quickly from anywhere.
const DefaultURL = "https://www.gstatic.com/generate_204"

// Result is the outcome for one node. The *MS fields are the time spent on each step: the connection to the node
// (including the node's own handshake), the TLS handshake with the target through it, and the wait for the first byte.
type Result struct {
	Node        graph.ClientNode
	OK          bool
	HTTPCode    int
	MS          int64
	ConnectMS   int64
	TLSMS       int64
	FirstByteMS int64
	Error       string
	// Log is what sing-box logged about the node.
	Log []string
}

type Options struct {
	URL            string
	TimeoutSeconds int
	// Dial replaces the node's outbound; tests use it to avoid the network.
	Dial func(ctx context.Context, node graph.ClientNode, network, address string) (net.Conn, error)
}

// Config is the sing-box configuration of a probe: the node outbounds, and one route rule per node that sends the
// connections of the "inbound" named like the node to exactly that node. Nothing listens; the connections are handed to
// the router in process. Anything else is rejected, so a routing mistake can never turn into a false "reachable"
// through a direct connection.
func Config(nodes []graph.ClientNode, logPath string) jsonobj.Obj {
	outbounds, rules := []any{}, []any{}
	for _, node := range nodes {
		outbounds = append(outbounds, graph.SingboxOutbound(node))
		rules = append(rules, jsonobj.O("inbound", node.Name, "outbound", node.Name))
	}
	rules = append(rules, jsonobj.O("action", "reject"))
	return jsonobj.O(
		"log", jsonobj.O("level", "debug", "output", logPath),
		"dns", jsonobj.O("servers", []any{jsonobj.O("type", "local", "tag", "local")}),
		"outbounds", outbounds,
		"route", jsonobj.O("default_domain_resolver", "local", "rules", rules),
	)
}

type logSink struct {
	mu    sync.Mutex
	lines []string
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func (s *logSink) WriteMessage(_ log.Level, message string) {
	message = strings.TrimSpace(ansi.ReplaceAllString(message, ""))
	if strings.Contains(message, "is unreferenced, closing idle connections") { // sing-box's own housekeeping, once per outbound
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, message)
}

// forNode returns the lines of the outbound with that tag, which sing-box prints as `outbound/<type>[<tag>]: ...`.
func (s *logSink) forNode(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, l := range s.lines {
		if strings.Contains(l, "["+name+"]") {
			out = append(out, l)
		}
	}
	return out
}

func (s *logSink) all() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines, "\n")
}

// Run fetches the URL through every node at the same time.
func Run(ctx context.Context, nodes []graph.ClientNode, o Options) ([]Result, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	target := o.URL
	if target == "" {
		target = DefaultURL
	}
	timeout := time.Duration(o.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	sink := &logSink{}
	// routeErrs is why the router gave up on a node's connection; without it the request only sees a closed pipe.
	var routeErrs sync.Map
	var routeWGs map[string]*sync.WaitGroup
	dial := o.Dial
	if dial == nil {
		routeWGs = make(map[string]*sync.WaitGroup, len(nodes))
		for _, n := range nodes {
			if routeWGs[n.Name] == nil {
				routeWGs[n.Name] = &sync.WaitGroup{}
			}
		}
		dir, err := os.MkdirTemp("", "proxygen-probe-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		b, err := start(ctx, withoutCertificateChecks(nodes), filepath.Join(dir, "sing-box.log"), sink)
		if err != nil {
			return nil, err
		}
		defer b.Close()
		dial = func(ctx context.Context, node graph.ClientNode, network, address string) (net.Conn, error) {
			// The router, not the outbound, is dialed: it does the copying (and the first-write handshake of protocols like
			// hysteria2) exactly as for a connection that came in through an inbound.
			client, server := net.Pipe()
			nwg := routeWGs[node.Name]
			nwg.Add(1)
			b.Router().RouteConnectionEx(log.ContextWithNewID(ctx), server, adapter.InboundContext{
				Inbound: node.Name, InboundType: "probe", Network: network, Destination: M.ParseSocksaddr(address),
			}, func(err error) {
				defer nwg.Done()
				recordRouteError(&routeErrs, node.Name, err)
				_ = server.Close()
			})
			return client, nil
		}
	}

	results := make([]Result, len(nodes))
	var wg sync.WaitGroup
	for i, node := range nodes {
		wg.Go(func() {
			results[i] = fetch(ctx, node, target, timeout, dial)
			if nwg := routeWGs[node.Name]; nwg != nil {
				done := make(chan struct{})
				go func() {
					nwg.Wait()
					close(done)
				}()
				timer := time.NewTimer(200 * time.Millisecond)
				select {
				case <-done:
					timer.Stop()
				case <-timer.C:
				}
			}
			if err, ok := routeErrs.Load(node.Name); ok && !results[i].OK {
				results[i].Error = err.(error).Error()
			}
			results[i].Log = sink.forNode(node.Name)
		})
	}
	wg.Wait()
	return results, nil
}

// withoutCertificateChecks is the nodes as the probe dials them: the probe asks whether a node answers, not whether its
// certificate is trusted (a self-signed one is common while setting a server up), so it never verifies certificates.
// The nodes handed to the caller, and the client files built from them, keep their own skipVerify.
func withoutCertificateChecks(nodes []graph.ClientNode) []graph.ClientNode {
	out := make([]graph.ClientNode, len(nodes))
	for i, n := range nodes {
		n.SkipVerify = true
		out[i] = n
	}
	return out
}

func recordRouteError(routeErrs *sync.Map, name string, err error) {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	routeErrs.Store(name, err)
}

// start builds and starts the sing-box instance. Its own log goes to a file (so nothing reaches the terminal) and, as
// structured lines, to sink.
func start(ctx context.Context, nodes []graph.ClientNode, logPath string, sink *logSink) (*box.Box, error) {
	ctx = boxContext(ctx)
	text, err := json.Marshal(Config(nodes, logPath))
	if err != nil {
		return nil, err
	}
	var options option.Options
	if err := options.UnmarshalJSONContext(ctx, text); err != nil {
		return nil, fmt.Errorf("sing-box rejected the probe config: %w", err)
	}
	b, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		return nil, fmt.Errorf("sing-box rejected the probe config: %w", err)
	}
	if factory := service.FromContext[log.Factory](ctx); factory != nil {
		factory.AttachPlatformWriter(sink)
	}
	if err := b.Start(); err != nil {
		_ = b.Close()
		return nil, fmt.Errorf("start sing-box: %w\n%s", err, sink.all())
	}
	return b, nil
}

func fetch(ctx context.Context, node graph.ClientNode, target string, timeout time.Duration, dial func(context.Context, graph.ClientNode, string, string) (net.Conn, error)) Result {
	result := Result{Node: node}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// The transport calls these from its own goroutines, and a dial that outlives the timeout is still running when the
	// result is read.
	var t stamps
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() { t.set(&t.tlsStart) },
		// A handshake that fails never finished, so a timeout still names this step.
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				t.set(&t.tlsDone)
			}
		},
		GotFirstResponseByte: func() { t.set(&t.firstByte) },
	}
	client := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			Proxy:             nil,
			// The transport times nothing when it is given its own dialer, so the connection is timed here.
			DialContext: func(_ context.Context, network, address string) (net.Conn, error) {
				t.set(&t.connectStart)
				conn, err := dial(ctx, node, network, address)
				// A dial that fails or is cancelled never connected. Marking it done would make a timeout look like
				// it happened later, while waiting for the response.
				if err == nil {
					t.set(&t.connectDone)
				}
				return conn, err
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()

	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, target, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	started := time.Now()
	resp, err := client.Do(req)
	result.MS = time.Since(started).Milliseconds()
	result.ConnectMS, result.TLSMS, result.FirstByteMS = t.phases(time.Now())
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok { // its `Get "<url>":` prefix repeats what the line already says
			err = urlErr.Err
		}
		result.Error = err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			result.Error = fmt.Sprintf("timed out after %ds %s", int(timeout.Seconds()), t.stage())
		}
		return result
	}
	_ = resp.Body.Close()
	result.HTTPCode = resp.StatusCode
	result.OK = resp.StatusCode >= 200 && resp.StatusCode < 300
	if !result.OK {
		result.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return result
}

// Format renders results for a terminal. Failed nodes, and every node when verbose, get their log lines below.
func Format(results []Result, verbose bool) []string {
	width := 4
	for _, r := range results {
		width = max(width, len(r.Node.Name))
	}
	var lines []string
	for _, r := range results {
		mark, detail := "✗", r.Error
		if r.OK {
			mark, detail = "✓", fmt.Sprintf("%d ms", r.MS)
		}
		if verbose {
			detail += fmt.Sprintf("  (connect %d ms, tls %d ms, first byte %d ms)", r.ConnectMS, r.TLSMS, r.FirstByteMS)
		}
		lines = append(lines, fmt.Sprintf("  %s %-*s  %-32s  %s", mark, width, r.Node.Name, fmt.Sprintf("%s:%d", r.Node.Host, r.Node.Port), detail))
		if verbose || !r.OK {
			for _, l := range r.Log {
				lines = append(lines, "      "+l)
			}
		}
	}
	return lines
}

// stamps are the moments of the steps of one request.
type stamps struct {
	mu                                                      sync.Mutex
	connectStart, connectDone, tlsStart, tlsDone, firstByte time.Time
}

func (s *stamps) set(field *time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	*field = time.Now()
}

// phases are the milliseconds spent connecting, in the TLS handshake and waiting for the first byte. A step that has
// begun but not ended (the request timed out inside it) counts up to now.
func (s *stamps) phases(now time.Time) (connect, handshake, wait int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	span := func(from, to time.Time) int64 {
		if from.IsZero() {
			return 0
		}
		if to.IsZero() {
			to = now
		}
		return max(to.Sub(from).Milliseconds(), 0)
	}
	connect, handshake = span(s.connectStart, s.connectDone), span(s.tlsStart, s.tlsDone)
	if !s.firstByte.IsZero() {
		after := s.connectDone
		if s.tlsDone.After(after) {
			after = s.tlsDone
		}
		wait = max(s.firstByte.Sub(after).Milliseconds(), 0)
	}
	return
}

// stage says where a request that ran out of time was stuck.
func (s *stamps) stage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.connectStart.IsZero():
		return "before connecting"
	case s.connectDone.IsZero():
		return "connecting through the node"
	case !s.tlsStart.IsZero() && s.tlsDone.IsZero():
		return "in the TLS handshake"
	default:
		return "waiting for the response"
	}
}
