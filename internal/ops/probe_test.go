package ops

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/tbxark/proxy/internal/graph"
	"github.com/tbxark/proxy/internal/jsonobj"
)

// TestHelperFakeSingbox is not a test: it is the fake sing-box the probe tests run. `check` validates, `run` opens the
// configured SOCKS inbounds and answers HTTP 204 for nodes whose outbound server is "ok.example.com" (anything else
// fails), exactly like a reachable / unreachable node.
func TestHelperFakeSingbox(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("helper process")
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	command, file := args[0], args[2]
	data, _ := os.ReadFile(file)
	if command == "check" {
		if strings.Contains(string(data), "badprobe") {
			os.Exit(1)
		}
		os.Exit(0)
	}
	var config struct {
		Inbounds []struct {
			Tag        string `json:"tag"`
			Listen     string `json:"listen"`
			ListenPort int    `json:"listen_port"`
		} `json:"inbounds"`
		Outbounds []struct{ Tag, Server string } `json:"outbounds"`
		Route     struct {
			Rules []struct{ Inbound, Outbound string } `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		os.Exit(2)
	}
	for _, in := range config.Inbounds {
		var server string
		for _, r := range config.Route.Rules {
			if r.Inbound == in.Tag {
				for _, o := range config.Outbounds {
					if o.Tag == r.Outbound {
						server = o.Server
					}
				}
			}
		}
		l, err := net.Listen("tcp", net.JoinHostPort(in.Listen, strconv.Itoa(in.ListenPort)))
		if err != nil {
			os.Exit(3)
		}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go socks(c, server == "ok.example.com")
			}
		}()
	}
	select {}
}

func socks(c net.Conn, reachable bool) {
	defer c.Close()
	buf := make([]byte, 512)
	if _, err := c.Read(buf); err != nil { // greeting
		return
	}
	_, _ = c.Write([]byte{5, 0})
	if _, err := c.Read(buf); err != nil { // connect request
		return
	}
	if !reachable {
		_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	_, _ = c.Read(buf) // the HTTP request
	_, _ = io.WriteString(c, "HTTP/1.1 204 No Content\r\n\r\n")
}

func probeNode(name, host string) graph.ClientNode {
	return graph.ClientNode{Name: name, ServerName: "s", Protocol: "trojan", Host: host, Port: 443, SNI: host, Password: "pw", SkipVerify: true}
}

func TestProbeConfigRoutesEachInboundToExactlyItsNode(t *testing.T) {
	config, err := ProbeConfig([]graph.ClientNode{probeNode("A", "a.example.com"), probeNode("B", "b.example.com")}, []int{1111, 2222})
	if err != nil {
		t.Fatal(err)
	}
	text := jsonobj.MarshalIndent(config)
	for _, want := range []string{
		`"tag": "probe-0"`, `"listen_port": 1111`, `"tag": "probe-1"`, `"listen_port": 2222`,
		`"inbound": "probe-0"`, `"outbound": "A"`, `"inbound": "probe-1"`, `"outbound": "B"`, `"action": "reject"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	if !strings.Contains(text[strings.Index(text, `"rules"`):], `"action": "reject"`) {
		t.Error("the reject rule must come last")
	}
	if _, err := ProbeConfig([]graph.ClientNode{probeNode("A", "a")}, nil); err == nil {
		t.Error("one port per node is required")
	}
}

func TestProbeNodesReportsReachableAndUnreachableSeparately(t *testing.T) {
	if _, err := os.Stat("/usr/bin/curl"); err != nil {
		t.Skip("curl not installed")
	}
	bin := fakeSingbox(t)
	results, err := ProbeNodes(context.Background(), []graph.ClientNode{probeNode("Good", "ok.example.com"), probeNode("Bad", "down.example.com")},
		ProbeOptions{Singbox: bin, URL: "http://probe.test/generate_204", TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Node.Name != "Good" || !results[0].OK || results[1].Node.Name != "Bad" || results[1].OK {
		t.Fatalf("results = %+v", results)
	}
	if results[0].HTTPCode != 204 || results[1].Error == "" {
		t.Errorf("results = %+v", results)
	}
	lines := FormatProbe(results)
	if !strings.Contains(lines[0], "✓ Good") || !strings.Contains(lines[1], "✗ Bad") {
		t.Errorf("lines = %q", lines)
	}
}

func TestProbeNodesSurfacesSingboxConfigErrors(t *testing.T) {
	_, err := ProbeNodes(context.Background(), []graph.ClientNode{probeNode("badprobe", "ok.example.com")}, ProbeOptions{Singbox: fakeSingbox(t), URL: "http://probe.test/"})
	if err == nil || !strings.Contains(err.Error(), "rejected the probe config") {
		t.Fatalf("err = %v", err)
	}
}

func TestFindSingboxExplainsHowToGetIt(t *testing.T) {
	_, err := FindSingbox("/nonexistent/sing-box")
	if err == nil || !strings.Contains(err.Error(), "brew install sing-box") {
		t.Fatalf("err = %v", err)
	}
}
