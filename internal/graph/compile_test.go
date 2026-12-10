package graph

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// ---- helpers

func srv(b *Builder, name, domain string, set ...func(*ServerData)) *Node {
	return b.Add(KindServer, func(d any) {
		s := d.(*ServerData)
		s.Name, s.Domain, s.SSH = name, domain, strings.ToLower(name)
		for _, f := range set {
			f(s)
		}
	})
}

func prx(b *Builder, protocol, password, ports string, set ...func(*ProxyData)) *Node {
	return b.Add(KindProxy, func(d any) {
		p := d.(*ProxyData)
		p.Protocol, p.Password, p.Ports = protocol, password, ports
		for _, f := range set {
			f(p)
		}
	})
}

func errorsOf(r *CompileResult) []string {
	var out []string
	for _, i := range r.Issues {
		if i.Level == "error" {
			out = append(out, i.Message)
		}
	}
	return out
}

func hasIssue(r *CompileResult, level, part string) bool {
	for _, i := range r.Issues {
		if i.Level == level && strings.Contains(i.Message, part) {
			return true
		}
	}
	return false
}

func file(t *testing.T, r *CompileResult, path string) string {
	t.Helper()
	for _, f := range r.Files {
		if f.Path == path {
			return f.Content
		}
	}
	t.Fatalf("no file %s (have %v, issues %v)", path, paths(r), r.Issues)
	return ""
}

func paths(r *CompileResult) []string {
	var out []string
	for _, f := range r.Files {
		out = append(out, f.Path)
	}
	return out
}

type sbConfig struct {
	Inbounds  []map[string]any `json:"inbounds"`
	Outbounds []map[string]any `json:"outbounds"`
	Route     struct {
		Rules []struct {
			Inbound  []string `json:"inbound"`
			Outbound string   `json:"outbound"`
		} `json:"rules"`
	} `json:"route"`
}

func singbox(t *testing.T, r *CompileResult, server string) sbConfig {
	t.Helper()
	var c sbConfig
	if err := json.Unmarshal([]byte(file(t, r, "server/"+server+"/sing-box/config.json")), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// routes maps each exit tag to how many inbounds use it.
func (c sbConfig) routes() map[string]int {
	out := map[string]int{}
	for _, r := range c.Route.Rules {
		out[r.Outbound] = len(r.Inbound)
	}
	return out
}

func eq[T any](t *testing.T, got, want T) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Errorf("got  %s\nwant %s", g, w)
	}
}

// outputNodes maps each output of a split preview to its node count.
func outputNodes(info SplitInfo) map[string]int {
	out := map[string]int{}
	for _, o := range info.Outputs {
		out[o.Key] = o.Nodes
	}
	return out
}

func names(r *CompileResult) []string {
	out := []string{}
	for _, n := range r.Nodes {
		out = append(out, n.Name)
	}
	return out
}

// ---- servers, ports, naming

func TestPortRangeExpandsToOneInboundAndOneNodePerPort(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, nil)
	p := prx(b, "trojan", "pw", "8400, 9000-9002")
	b.Link(p, "deploy", s, "in").Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatal(r.Issues)
	}
	eq(t, names(r), []string{"US-Trojan-8400", "US-Trojan-9000", "US-Trojan-9001", "US-Trojan-9002"})
	if n := len(singbox(t, r, "us").Inbounds); n != 4 {
		t.Errorf("inbounds = %d", n)
	}
}

func TestInboundsGetUsersTLSAndTheDefaultsOfTheExistingConfigs(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	b.Link(prx(b, "trojan", "pw", "8400", func(p *ProxyData) { p.Username = "alice" }), "deploy", s, "in")
	r := Compile(b.Graph())
	in := singbox(t, r, "us").Inbounds[0]
	if in["tag"] != "trojan-us-8400" || in["listen"] != "0.0.0.0" || in["tcp_fast_open"] != true || in["tcp_multi_path"] != true {
		t.Errorf("inbound = %v", in)
	}
	users := in["users"].([]any)[0].(map[string]any)
	tls := in["tls"].(map[string]any)
	if users["name"] != "alice" || users["password"] != "pw" || tls["server_name"] != "us.example.com" || tls["certificate_path"] != "/etc/sing-box/cert.pem" || tls["key_path"] != "/etc/sing-box/key.pem" {
		t.Errorf("users=%v tls=%v", users, tls)
	}
}

func TestWildcardDomainsNameEveryPortAndNodesDialThatName(t *testing.T) {
	b := &Builder{}
	s := srv(b, "SG", "*.sg.example.com", func(s *ServerData) { s.HostRule = "{protocol}-{port}" })
	sub := b.Add(KindSubscription, nil)
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", s, "in").Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if r.Nodes[0].Host != "trojan-8400.sg.example.com" || r.Nodes[0].SNI != r.Nodes[0].Host || r.Nodes[0].Port != 8400 {
		t.Errorf("node = %+v", r.Nodes[0])
	}
	// a plain domain is used as-is, on the node's own port
	b = &Builder{}
	s = srv(b, "HK", "hk.example.com")
	sub = b.Add(KindSubscription, nil)
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", s, "in").Link(s, "nodes", sub, "in")
	if n := Compile(b.Graph()).Nodes[0]; n.Host != "hk.example.com" || n.Port != 8400 {
		t.Errorf("node = %+v", n)
	}
}

func TestHostRuleMustGiveAValidHostLabel(t *testing.T) {
	b := &Builder{}
	s := srv(b, "SG", "*.sg.example.com", func(s *ServerData) { s.HostRule = "!!" })
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", s, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "error", "does not give a valid host name") {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestPublicPortsPerTransport(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	for _, p := range []*Node{prx(b, "snell", "snell-psk-123456", "8300"), prx(b, "trojan", "pw", "8400"), prx(b, "anytls", "pw", "8500"), prx(b, "hysteria2", "pw", "8600"), prx(b, "mixed", "", "1080")} {
		b.Link(p, "deploy", s, "in")
	}
	r := Compile(b.Graph())
	eq(t, r.PublicPorts[0].Ports, []string{"8300/tcp", "8300/udp", "8400/tcp", "8500/tcp", "8600/udp"}) // the local mixed inbound is not exposed
	eq(t, r.Deployments[0].Ports, r.PublicPorts[0].Ports)
}

func TestTCPAndUDPCanShareAPortButNotTwoListenersOfOneTransport(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", s, "in").Link(prx(b, "hysteria2", "pw", "8400"), "deploy", s, "in")
	if r := Compile(b.Graph()); hasIssue(r, "error", "port 8400") {
		t.Errorf("tcp and udp may share: %v", r.Issues)
	}
	b = &Builder{}
	s = srv(b, "US", "us.example.com")
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", s, "in").Link(prx(b, "anytls", "pw", "8400"), "deploy", s, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "error", "TCP port 8400 is used by both") {
		t.Errorf("issues = %v", r.Issues)
	}
	b = &Builder{}
	s = srv(b, "US", "us.example.com")
	b.Link(prx(b, "snell", "snell-psk-123456", "8300"), "deploy", s, "in").Link(prx(b, "hysteria2", "pw", "8300"), "deploy", s, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "error", "UDP port 8300 is used by both") { // snell uses both transports
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestSnellNeedsAPSKOf12To255Bytes(t *testing.T) {
	for psk, bad := range map[string]bool{"short": true, "exactly-12-by": false, strings.Repeat("x", 255): false, strings.Repeat("x", 256): true} {
		b := &Builder{}
		s := srv(b, "US", "us.example.com")
		b.Link(prx(b, "snell", psk, "8300"), "deploy", s, "in")
		if got := hasIssue(Compile(b.Graph()), "error", "the PSK must be 12 to 255 bytes"); got != bad {
			t.Errorf("psk of %d bytes: error=%v, want %v", len(psk), got, bad)
		}
	}
}

// mihomo takes snell up to v5 only, so the v6 snell nodes stay out of Clash; Surge and sing-box still get them.
func TestSnellIsServedBySingboxAndSurgeButNotClash(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, nil)
	b.Link(prx(b, "snell", "snell-psk-123456", "8300, 9300"), "deploy", s, "in").Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	in := singbox(t, r, "us").Inbounds[0]
	if in["type"] != "snell" || in["version"] != 6.0 || in["psk"] != "snell-psk-123456" || in["tls"] != nil || in["users"] != nil {
		t.Errorf("inbound = %v", in)
	}
	if !strings.Contains(file(t, r, "client/surge/selfhost.conf"), "US-Snell-8300=snell,us.example.com,8300,version=6,psk=\"snell-psk-123456\",mode=default,ip-version=v4-only,tfo=true,block-quic=on,reuse=true") ||
		strings.Contains(file(t, r, "client/clash/selfhost.yaml"), "snell") ||
		!strings.Contains(file(t, r, "client/sing-box/selfhost.json"), `"type": "snell"`) {
		t.Errorf("client files: %v", paths(r))
	}
}

func TestOnlyTrojanOutboundsGetTCPFastOpen(t *testing.T) {
	for _, protocol := range []string{"trojan", "anytls", "hysteria2"} {
		out := SingboxOutbound(ClientNode{Name: "n", Protocol: protocol, Host: "h", Port: 1, SNI: "h", TFO: protocol != "hysteria2"})
		_, has := out.Get("tcp_fast_open")
		if has != (protocol == "trojan") {
			t.Errorf("%s: tcp_fast_open present = %v", protocol, has)
		}
	}
}

// ---- exits

func exitFleet() (b *Builder, a, far, unused *Node) {
	b = &Builder{}
	a = srv(b, "A", "a.example.com")
	far = srv(b, "FAR", "far.example.com", func(s *ServerData) { s.IP = "203.0.113.9" })
	b.Link(prx(b, "trojan", "far-pw", "9001"), "deploy", far, "in").Link(prx(b, "snell", "snell-psk-123456", "9002"), "deploy", far, "in")
	return
}

func TestExitsThroughWarpAndThroughAGroupOfAnotherServersNodes(t *testing.T) {
	b, a, far, _ := exitFleet()
	warp := b.Add(KindWarp, nil)
	relay := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "far-out" })
	b.Link(relay, "members", far, "member")
	viaWarp := prx(b, "trojan", "w", "7100")
	viaRelay := prx(b, "anytls", "r", "7200, 7201")
	direct := prx(b, "hysteria2", "d", "7300")
	for _, p := range []*Node{viaWarp, viaRelay, direct} {
		b.Link(p, "deploy", a, "in")
	}
	b.Link(viaWarp, "egress", warp, "in").Link(viaRelay, "egress", relay, "in")
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatal(r.Issues)
	}
	c := singbox(t, r, "a")
	eq(t, c.routes(), map[string]int{"direct-out": 1, "warp-out": 1, "far-out": 2})
	var group map[string]any
	var tags []string
	for _, o := range c.Outbounds {
		if o["tag"] == "far-out" {
			group = o
		}
		if strings.HasPrefix(o["tag"].(string), "far-out-") {
			tags = append(tags, o["tag"].(string))
		}
	}
	if group["type"] != "urltest" || len(group["outbounds"].([]any)) != 2 { // every port of every node of FAR: trojan 9001 + snell 9002
		t.Errorf("group = %v", group)
	}
	eq(t, tags, []string{"far-out-far-trojan-9001", "far-out-far-snell-9002"})
	for _, o := range c.Outbounds { // the member reaches FAR by its IP, and snell members are valid snell outbounds
		if o["tag"] == "far-out-far-snell-9002" && (o["type"] != "snell" || o["version"] != 6.0 || o["psk"] != "snell-psk-123456" || o["server"] != "203.0.113.9") {
			t.Errorf("snell member = %v", o)
		}
	}
	eq(t, r.Relays[0].Members, []RelayMemberCount{{"FAR", 2}})
}

func TestGroupCanBeLimitedToSomeProtocolsAndBeASelector(t *testing.T) {
	b, a, far, _ := exitFleet()
	relay := b.Add(KindRelay, func(d any) {
		r := d.(*RelayData)
		r.Name, r.Mode, r.Protocols = "pick", "selector", []string{"trojan"}
	})
	b.Link(relay, "members", far, "member")
	p := prx(b, "anytls", "r", "7200")
	b.Link(p, "deploy", a, "in").Link(p, "egress", relay, "in")
	c := singbox(t, Compile(b.Graph()), "a")
	for _, o := range c.Outbounds {
		if o["tag"] == "pick" {
			eq(t, o, map[string]any{"type": "selector", "tag": "pick", "outbounds": []any{"pick-far-trojan-9001"}, "default": "pick-far-trojan-9001"})
			return
		}
	}
	t.Error("no selector")
}

func TestNodesThatExitThroughAGroupAreLeftOutOfGroupsSoTheyCannotLoop(t *testing.T) {
	b, a, far, _ := exitFleet()
	relay := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "far-out" })
	b.Link(relay, "members", far, "member")
	b.Link(relay, "members", a, "member")
	chained := prx(b, "trojan", "c", "7500") // runs on A and itself exits through the group
	b.Link(chained, "deploy", a, "in").Link(chained, "egress", relay, "in")
	r := Compile(b.Graph())
	for _, o := range singbox(t, r, "far").Outbounds {
		if tag, _ := o["tag"].(string); strings.Contains(tag, "7500") {
			t.Errorf("a member that exits through the group was chained: %s", tag)
		}
	}
}

func TestAProxyHasAtMostOneExitWhicheverWayTheyArrive(t *testing.T) {
	b, a, _, _ := exitFleet()
	warp, relay := b.Add(KindWarp, nil), b.Add(KindRelay, nil)
	hub := b.Add(KindExitHub, nil)
	p := prx(b, "trojan", "x", "7000")
	b.Link(p, "deploy", a, "in").Link(p, "egress", warp, "in").Link(p, "egress", hub, "in").Link(hub, "out", relay, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "error", "connect at most one exit") {
		t.Errorf("issues = %v", r.Issues)
	}
}

// ---- deploy sets and exit sets

func setFleet() (b *Builder, deploy, exit, a, c, warp, direct *Node, proxies []*Node) {
	b = &Builder{}
	a, c = srv(b, "A", "a.example.com"), srv(b, "C", "c.example.com")
	deploy, exit = b.Add(KindDeployHub, nil), b.Add(KindExitHub, nil)
	warp, direct = b.Add(KindWarp, nil), b.Add(KindDirect, nil)
	for i := 0; i < 10; i++ {
		proxies = append(proxies, prx(b, "trojan", "pw", strconv.Itoa(8401+i)))
	}
	return
}

func inboundCount(t *testing.T, g *Graph, server string) int {
	r := Compile(g)
	if len(errorsOf(r)) != 0 {
		t.Fatal(r.Issues)
	}
	return len(singbox(t, r, server).Inbounds)
}

func TestADeploySetCarriesTheDeploymentOfAllItsProxies(t *testing.T) {
	b, deploy, _, a, c, _, _, proxies := setFleet()
	for _, p := range proxies {
		b.Link(p, "deploy", deploy, "in")
	}
	b.Link(deploy, "out", a, "in")
	if n := inboundCount(t, b.Graph(), "a"); n != 10 {
		t.Errorf("A has %d inbounds", n)
	}
	b.Link(deploy, "out", c, "in") // one more wire deploys all ten to a second server
	if n := inboundCount(t, b.Graph(), "c"); n != 10 {
		t.Errorf("C has %d inbounds", n)
	}
}

func TestAnExitSetCarriesTheExitOfAllItsProxiesAndChangingItIsOneWire(t *testing.T) {
	b, deploy, exit, a, _, warp, direct, proxies := setFleet()
	for _, p := range proxies {
		b.Link(p, "deploy", a, "in").Link(p, "egress", exit, "in")
	}
	_ = deploy
	eq(t, singbox(t, Compile(b.Graph()), "a").routes(), map[string]int{"direct-out": 10}) // nothing wired to the exit yet: direct
	b.Link(exit, "out", warp, "in")
	eq(t, singbox(t, Compile(b.Graph()), "a").routes(), map[string]int{"warp-out": 10})

	b.Edges = slices.DeleteFunc(b.Edges, func(e Edge) bool { return e.Source == exit.ID && e.SourceHandle == "out" })
	b.Link(exit, "out", direct, "in")
	r := Compile(b.Graph())
	eq(t, singbox(t, r, "a").routes(), map[string]int{"direct-out": 10})
	if len(errorsOf(r)) != 0 || hasIssue(r, "warning", "No node uses this exit") {
		t.Errorf("the direct node is used, so no warning: %v", r.Issues)
	}
	b.Link(exit, "out", warp, "in") // a second, different exit on the same set
	if r := Compile(b.Graph()); !hasIssue(r, "error", "An exit set can use only one exit") {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestDeployingAndExitingAreIndependentAxes(t *testing.T) {
	b, deploy, exit, a, c, warp, _, proxies := setFleet()
	b.Link(deploy, "out", a, "in").Link(exit, "out", warp, "in")
	for _, p := range proxies {
		b.Link(p, "deploy", deploy, "in")
	}
	for _, p := range proxies[:4] {
		b.Link(p, "egress", exit, "in") // only four use the exit
	}
	for _, p := range proxies[8:] {
		b.Link(p, "deploy", c, "in") // two also deploy straight to another server
	}
	r := Compile(b.Graph())
	eq(t, singbox(t, r, "a").routes(), map[string]int{"warp-out": 4, "direct-out": 6})
	if n := len(singbox(t, r, "c").Inbounds); n != 2 {
		t.Errorf("C has %d inbounds", n)
	}
}

func TestAServerWiredBothDirectlyAndThroughADeploySetStillRunsTheProxyOnce(t *testing.T) {
	b, deploy, _, a, _, _, _, proxies := setFleet()
	b.Link(deploy, "out", a, "in")
	b.Link(proxies[0], "deploy", deploy, "in")
	b.Link(proxies[1], "deploy", a, "in").Link(proxies[1], "deploy", deploy, "in")
	if n := inboundCount(t, b.Graph(), "a"); n != 2 {
		t.Errorf("inbounds = %d", n)
	}
}

func TestSetsSayWhatIsMissing(t *testing.T) {
	b, deploy, exit, a, _, _, _, proxies := setFleet()
	r := Compile(b.Graph())
	if !hasIssue(r, "warning", "Connect proxies to this deploy set") || !hasIssue(r, "warning", "Connect proxies to this exit set") {
		t.Errorf("issues = %v", r.Issues)
	}
	b.Link(proxies[0], "deploy", deploy, "in").Link(proxies[0], "egress", exit, "in")
	r = Compile(b.Graph())
	if !hasIssue(r, "warning", "not connected to a server") || hasIssue(r, "warning", "this exit set") {
		t.Errorf("issues = %v", r.Issues)
	}
	b.Link(deploy, "out", a, "in")
	if r := Compile(b.Graph()); hasIssue(r, "warning", "deploy set") {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestADirectExitNodeNothingIsWiredToIsWarnedAbout(t *testing.T) {
	b := &Builder{}
	direct := b.Add(KindDirect, nil)
	r := Compile(b.Graph())
	found := false
	for _, i := range r.Issues {
		found = found || (i.NodeID == direct.ID && strings.Contains(i.Message, "No node uses"))
	}
	if !found {
		t.Errorf("issues = %v", r.Issues)
	}
}

// ---- subscriptions and splits

func subFleet() (b *Builder, hk, sg, sub *Node) {
	b = &Builder{}
	hk, sg = srv(b, "HK", "hk.example.com"), srv(b, "SG", "sg.example.com")
	sub = b.Add(KindSubscription, nil)
	return
}

func TestSubscriptionsAreFedByServersOnly(t *testing.T) {
	b, hk, sg, sub := subFleet()
	for _, p := range []*Node{prx(b, "trojan", "pw", "8400"), prx(b, "hysteria2", "pw", "8600")} {
		b.Link(p, "deploy", hk, "in").Link(p, "deploy", sg, "in")
	}
	b.Link(hk, "nodes", sub, "in")
	eq(t, names(Compile(b.Graph())), []string{"HK-Hysteria2-8600", "HK-Trojan-8400"}) // SG runs the proxies but is not wired
	b.Link(sg, "nodes", sub, "in")
	if n := len(Compile(b.Graph()).Nodes); n != 4 {
		t.Errorf("nodes = %d", n)
	}
}

func TestSubscriptionProtocolFilterPublishSwitchAndMixed(t *testing.T) {
	b, hk, _, sub := subFleet()
	sub.Data.(*SubscriptionData).Protocols = []string{"trojan", "snell"}
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in")
	b.Link(prx(b, "trojan", "pw", "8401", func(p *ProxyData) { p.Publish = false }), "deploy", hk, "in")
	b.Link(prx(b, "hysteria2", "pw", "8600"), "deploy", hk, "in")
	b.Link(prx(b, "mixed", "", "1080"), "deploy", hk, "in")
	b.Link(hk, "nodes", sub, "in")
	eq(t, names(Compile(b.Graph())), []string{"HK-Trojan-8400"})
}

func TestSplitGivesEachSubscriptionOnlyTheNodesOfItsExit(t *testing.T) {
	b, hk, sg, _ := subFleet()
	warp := b.Add(KindWarp, nil)
	split := b.Add(KindSplit, nil)
	direct, viaWarp := b.Add(KindSubscription, func(d any) { d.(*SubscriptionData).Group = "direct" }), b.Add(KindSubscription, func(d any) { d.(*SubscriptionData).Group = "warp" })
	p1, p2 := prx(b, "trojan", "pw", "8400"), prx(b, "anytls", "pw", "8500", func(p *ProxyData) {})
	for _, p := range []*Node{p1, p2} {
		b.Link(p, "deploy", hk, "in").Link(p, "deploy", sg, "in")
	}
	b.Link(p2, "egress", warp, "in")
	b.Link(hk, "nodes", split, "in").Link(sg, "nodes", split, "in")
	b.Link(split, "exit:direct", direct, "in").Link(split, "exit:warp:"+warp.ID, viaWarp, "in")
	r := Compile(b.Graph())
	if !strings.Contains(file(t, r, "client/sing-box/direct.json"), "HK-Trojan-8400") || strings.Contains(file(t, r, "client/sing-box/direct.json"), "AnyTLS") {
		t.Error("direct subscription")
	}
	if !strings.Contains(file(t, r, "client/sing-box/warp.json"), "SG-WARP-AnyTLS-8500") || strings.Contains(file(t, r, "client/sing-box/warp.json"), "Trojan") {
		t.Error("warp subscription")
	}
	eq(t, outputNodes(r.Splits[0]), map[string]int{"direct": 2, "warp:" + warp.ID: 2}) // for the canvas
}

func TestANodeWiredBothDirectlyAndThroughASplitIsPublishedOnce(t *testing.T) {
	b, hk, _, sub := subFleet()
	split := b.Add(KindSplit, nil)
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in")
	b.Link(hk, "nodes", split, "in").Link(hk, "nodes", sub, "in").Link(split, "exit:direct", sub, "in")
	eq(t, names(Compile(b.Graph())), []string{"HK-Trojan-8400"})
}

func TestAnExtraNodeCannotReuseAGeneratedName(t *testing.T) {
	b, hk, _, sub := subFleet()
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in").Link(hk, "nodes", sub, "in")
	sub.Data.(*SubscriptionData).Extra = []ExtraNode{{Name: "HK-Trojan-8400", Singbox: jsonobj.O("type", "direct")}}
	if r := Compile(b.Graph()); !hasIssue(r, "error", "is used twice") {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestOnlyTheChosenFormatsAreEmittedAndExtraNodesAreAppended(t *testing.T) {
	b, hk, _, sub := subFleet()
	data := sub.Data.(*SubscriptionData)
	data.Formats = []string{"clash"}
	data.Extra = []ExtraNode{{Name: "Raw", Clash: jsonobj.O("type", "ss", "server", "x", "port", 1.0, "cipher", "aes-128-gcm", "password", "p")}}
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in").Link(hk, "nodes", sub, "in")
	r := Compile(b.Graph())
	eq(t, paths(r), []string{"server/hk/sing-box/config.json", "client/clash/selfhost.yaml"})
	if y := file(t, r, "client/clash/selfhost.yaml"); !strings.Contains(y, `"name":"Raw"`) {
		t.Errorf("yaml:\n%s", y)
	}
}

func TestRejectedClashExtraIsAnError(t *testing.T) {
	b, hk, _, sub := subFleet()
	data := sub.Data.(*SubscriptionData)
	data.Formats = []string{"clash"}
	data.Extra = []ExtraNode{{Name: "Raw", Clash: jsonobj.O("type", "ss", "server", "x", "port", 1.0)}}
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in").Link(hk, "nodes", sub, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "error", "dropped Raw") {
		t.Fatalf("issues = %v", r.Issues)
	}
}

// ---- paused servers

func TestAPausedServerGeneratesDeploysAndPublishesNothingButKeepsTheOthers(t *testing.T) {
	b, hk, sg, sub := subFleet()
	p := prx(b, "trojan", "pw", "8400")
	b.Link(p, "deploy", hk, "in").Link(p, "deploy", sg, "in").Link(hk, "nodes", sub, "in").Link(sg, "nodes", sub, "in")
	sg.Data.(*ServerData).Enabled = false
	r := Compile(b.Graph())
	eq(t, paths(r), []string{"server/hk/sing-box/config.json", "client/sing-box/selfhost.json", "client/clash/selfhost.yaml", "client/surge/selfhost.conf"})
	eq(t, names(r), []string{"HK-Trojan-8400"})
	if len(r.Deployments) != 1 || r.Deployments[0].Server != "HK" {
		t.Errorf("deployments = %v", r.Deployments)
	}
	sg.Data.(*ServerData).Enabled = true // bringing it back needs no re-entry
	if n := len(Compile(b.Graph()).Nodes); n != 2 {
		t.Errorf("nodes = %d", n)
	}
}

func TestAPausedServerIsNotValidatedAndFreesItsPorts(t *testing.T) {
	b := &Builder{}
	half := b.Add(KindServer, func(d any) { s := d.(*ServerData); s.Name = ""; s.Enabled = false }) // unfinished: no name, no address
	live := srv(b, "HK", "hk.example.com")
	p := prx(b, "trojan", "pw", "8400")
	b.Link(p, "deploy", half, "in").Link(p, "deploy", live, "in")
	b.Link(prx(b, "anytls", "pw", "8400"), "deploy", half, "in") // would conflict on the paused server
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Errorf("errors = %v", errorsOf(r))
	}
	if hasIssue(r, "warning", "is not deployed to any server") {
		t.Error("a proxy on a paused server is not undeployed")
	}
}

func TestAGroupDropsPausedMemberServersAndSaysSoWhenNoneIsLeft(t *testing.T) {
	b, a, far, _ := exitFleet()
	relay := b.Add(KindRelay, nil)
	b.Link(relay, "members", far, "member")
	p := prx(b, "trojan", "x", "7000")
	b.Link(p, "deploy", a, "in").Link(p, "egress", relay, "in")
	far.Data.(*ServerData).Enabled = false
	if r := Compile(b.Graph()); !hasIssue(r, "error", "All member servers of this exit group are disabled") {
		t.Errorf("issues = %v", r.Issues)
	}
}

// ---- validation and parsing

func TestInvalidGraphsReportPerNodeIssuesAndEmitNothing(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	bad := prx(b, "trojan", "", "70000")
	b.Link(bad, "deploy", s, "in")
	r := Compile(b.Graph())
	if len(r.Files) != 0 || len(r.Deployments) != 0 || len(r.Nodes) != 0 {
		t.Error("nothing may be emitted from an invalid graph")
	}
	for _, i := range r.Issues {
		if i.Level == "error" && i.NodeID != bad.ID && i.NodeID != s.ID {
			t.Errorf("issue on unexpected node: %+v", i)
		}
	}
	if !hasIssue(r, "error", `invalid port "70000"`) || !hasIssue(r, "error", "password is required") {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestServersWithoutSSHOrWithGenerationOffAreNotDeployed(t *testing.T) {
	b := &Builder{}
	noSSH := srv(b, "A", "a.example.com", func(s *ServerData) { s.SSH = "" })
	off := srv(b, "B", "b.example.com", func(s *ServerData) { s.Generate = false })
	ok := srv(b, "C", "c.example.com")
	p := prx(b, "trojan", "pw", "8400")
	b.Link(p, "deploy", noSSH, "in").Link(p, "deploy", off, "in").Link(p, "deploy", ok, "in")
	r := Compile(b.Graph())
	if len(r.Deployments) != 1 || r.Deployments[0].Server != "C" || len(r.Files) != 2 { // A is generated but has no ssh alias; B is not generated at all
		t.Errorf("deployments=%v files=%v", r.Deployments, paths(r))
	}
}

func TestSampleCompilesWithoutErrors(t *testing.T) {
	r := Compile(Sample())
	if len(errorsOf(r)) != 0 {
		t.Errorf("errors = %v", errorsOf(r))
	}
	if len(r.Files) == 0 || len(r.Nodes) == 0 {
		t.Error("the sample should produce files and nodes")
	}
}

func TestParseFillsDefaultsDropsRemovedFieldsAndRoundTrips(t *testing.T) {
	g, err := ParseGraph([]byte(`{"version":2,"nodes":[{"id":"s","type":"server","data":{"name":"X","caddyHost":"old","caddyEmail":"a@b"}}],"edges":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	s := g.Nodes[0].Server()
	if s.Name != "X" || !s.Enabled || s.HostRule != "{port}" || s.SkipVerify {
		t.Errorf("server = %+v", s)
	}
	text := FormatGraph(g)
	if strings.Contains(text, "caddy") {
		t.Errorf("removed settings should not be carried around:\n%s", text)
	}
	again, err := ParseGraph([]byte(text))
	if err != nil || FormatGraph(again) != text {
		t.Errorf("round trip: %v", err)
	}
}

func TestParseRejectsMalformedFilesWithAClearMessage(t *testing.T) {
	cases := map[string]string{
		`[]`:                                  "Graph must be an object",
		`{"version":1,"nodes":[],"edges":[]}`: "Unsupported graph version: 1 (expected 2)",
		`{"nodes":[],"edges":[]}`:             "Unsupported graph version: undefined (expected 2)",
		`{"version":2,"nodes":{},"edges":[]}`: `"nodes" and "edges" must be arrays`,
		`{"version":2,"nodes":[{"type":"proxy"}],"edges":[]}`:                                       "nodes[0].id is required",
		`{"version":2,"nodes":[{"id":"a","type":"proxy"},{"id":"a","type":"proxy"}],"edges":[]}`:    `Duplicate node id "a"`,
		`{"version":2,"nodes":[{"id":"a","type":"toaster"}],"edges":[]}`:                            `nodes[0] (a): unknown type "toaster"`,
		`{"version":2,"nodes":[{"id":"a","type":"proxy"}],"edges":[{"source":"a","target":"zzz"}]}`: "edges[0] refers to a node that does not exist",
		`{"version":2,"nodes":[{"id":"a","type":"proxy"}],"edges":[{"source":"a"}]}`:                "edges[0] needs source and target",
	}
	for input, want := range cases {
		if _, err := ParseGraph([]byte(input)); err == nil || err.Error() != want {
			t.Errorf("%s\n got %v\nwant %s", input, err, want)
		}
	}
}

func TestParseKeepsOnlyParentsThatAreFrames(t *testing.T) {
	g, err := ParseGraph([]byte(`{"version":2,"nodes":[
		{"id":"f","type":"frame","data":{}},{"id":"w","type":"warp","parentId":"f","data":{}},{"id":"x","type":"warp","parentId":"missing","data":{}},{"id":"p","type":"proxy","parentId":"w","data":{}}],"edges":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	// "w" exists but is not a frame, so it cannot be a parent either
	if g.Nodes[1].ParentID != "f" || g.Nodes[2].ParentID != "" || g.Nodes[3].ParentID != "" {
		t.Errorf("parents = %q %q", g.Nodes[1].ParentID, g.Nodes[2].ParentID)
	}
}

func TestParsePortsAndSlug(t *testing.T) {
	eq(t, ParsePorts("443"), []int{443})
	eq(t, ParsePorts("989, 1989"), []int{989, 1989})
	eq(t, ParsePorts("9000-9002"), []int{9000, 9001, 9002})
	if p := ParsePorts("abc 9-1 1-99999"); len(p) != 3 || p[0] != NotAPort || p[1] != NotAPort || p[2] != NotAPort {
		t.Errorf("ports = %v", p)
	}
	if !IsPort(65535) || IsPort(0) || IsPort(65536) || IsPort(NotAPort) {
		t.Error("IsPort")
	}
	if Slug("  Hello, World! ") != "hello-world" || Slug("!!") != "" {
		t.Error("Slug")
	}
}

func TestFramesAreOnlyTidyingAndChangeNothingGenerated(t *testing.T) {
	data := []byte(FormatGraph(kitchenGraph()))
	plain, err := ParseGraph(data)
	if err != nil {
		t.Fatal(err)
	}
	framed, _ := ParseGraph(data)
	frame := &Node{ID: "frame-x", Type: KindFrame, Data: DefaultData(KindFrame)}
	framed.Nodes = append(framed.Nodes, frame)
	for _, n := range framed.Nodes {
		if n.Type == KindProxy || n.Type == KindServer {
			n.ParentID = frame.ID
		}
	}
	a, b := Compile(plain), Compile(framed)
	eq(t, b.Files, a.Files)
	eq(t, b.Issues, a.Issues)
	eq(t, b.Deployments, a.Deployments)
}

func TestServersAndSubscriptionsWithADirectoryListTheFilesToWrite(t *testing.T) {
	b, hk, sg, sub := subFleet()
	hk.Data.(*ServerData).Dir = "~/sing-box/hk"
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in").Link(prx(b, "trojan", "pw2", "8401"), "deploy", sg, "in")
	b.Link(hk, "nodes", sub, "in")
	sub.Data.(*SubscriptionData).Dir = "/srv/subs"
	sub.Data.(*SubscriptionData).Formats = []string{"clash", "singbox"}
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatal(r.Issues)
	}
	eq(t, r.Writes, []FileWrite{
		{hk.ID, "~/sing-box/hk", "config.json", "server/hk/sing-box/config.json"},
		{sub.ID, "/srv/subs", "selfhost.json", "client/sing-box/selfhost.json"},
		{sub.ID, "/srv/subs", "selfhost.yaml", "client/clash/selfhost.yaml"},
	})
	for _, w := range r.Writes { // every source is a generated file
		file(t, r, w.Source)
	}
	sub.Data.(*SubscriptionData).Dir = "bad\ndir"
	if r := Compile(b.Graph()); !hasIssue(r, "error", "output directory contains invalid characters") || len(r.Writes) != 0 {
		t.Errorf("issues = %v", r.Issues)
	}
	sub.Data.(*SubscriptionData).Dir = ""
	hk.Data.(*ServerData).Generate = false // nothing is generated, so nothing is written
	if r := Compile(b.Graph()); len(r.Writes) != 0 {
		t.Errorf("writes = %v", r.Writes)
	}
}

func TestSocksIsALocalEntryRoutedThroughAGroupLikeTecentsMixedInbound(t *testing.T) {
	for _, protocol := range []string{"socks", "mixed"} {
		b, a, far, _ := exitFleet()
		relay := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "common-out" })
		b.Link(relay, "members", far, "member")
		local := prx(b, protocol, "", "9870")
		b.Link(local, "deploy", a, "in").Link(local, "egress", relay, "in")
		b.Link(a, "nodes", b.Add(KindSubscription, nil), "in")
		r := Compile(b.Graph())
		if len(errorsOf(r)) != 0 {
			t.Fatalf("%s: %v", protocol, r.Issues)
		}
		c := singbox(t, r, "a")
		in := c.Inbounds[0]
		if in["type"] != protocol || in["tag"] != protocol+"-a-9870" || in["listen"] != "127.0.0.1" || in["listen_port"] != 9870.0 || in["users"] != nil || in["tls"] != nil {
			t.Errorf("%s inbound = %v", protocol, in)
		}
		eq(t, c.routes(), map[string]int{"common-out": 1})
		eq(t, r.PublicPorts[0].Ports, []string{}) // nothing to open: it only listens locally
		for _, n := range r.Nodes {
			if n.Port == 9870 {
				t.Errorf("%s must not be published to clients", protocol)
			}
		}
	}
}

func TestSocksLoginIsOptionalButNeverHalfSet(t *testing.T) {
	build := func(user, pass string) *CompileResult {
		b := &Builder{}
		s := srv(b, "A", "a.example.com")
		b.Link(prx(b, "socks", pass, "1080", func(p *ProxyData) { p.Username = user }), "deploy", s, "in")
		return Compile(b.Graph())
	}
	in := singbox(t, build("me", "secret"), "a").Inbounds[0]
	eq[any](t, in["users"], []any{map[string]any{"username": "me", "password": "secret"}})
	for _, half := range [][2]string{{"me", ""}, {"", "secret"}} {
		if r := build(half[0], half[1]); !hasIssue(r, "error", "set both username and password, or neither") {
			t.Errorf("%v: issues = %v", half, r.Issues)
		}
	}
	if r := build("", ""); len(errorsOf(r)) != 0 {
		t.Errorf("no login is fine: %v", r.Issues)
	}
}

func TestWiresNamingAnUnknownConnectionPointAreReported(t *testing.T) {
	b := &Builder{}
	s := srv(b, "HK", "hk.example.com")
	p := prx(b, "trojan", "pw", "8400")
	b.Link(p, "deploy", s, "in")
	b.Link(p, "deploi", s, "in")
	b.Link(p, "egress", s, "nope")
	r := Compile(b.Graph())
	for _, want := range []string{`leaves this proxy from "deploi"`, `enters this server at "nope"`} {
		if !hasIssue(r, "warning", want) {
			t.Errorf("no warning says %q; issues %v", want, r.Issues)
		}
	}
	if len(errorsOf(r)) != 0 {
		t.Errorf("a stray wire is a warning, not an error: %v", errorsOf(r))
	}
	if hasIssue(r, "warning", `"deploy"`) {
		t.Errorf("the valid wire was flagged: %v", r.Issues)
	}
}

func TestSnellModePropagationAndValidation(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com", func(sd *ServerData) { sd.IP = "1.1.1.1" })
	hk := srv(b, "HK", "hk.example.com", func(sd *ServerData) { sd.IP = "2.2.2.2" })
	relay := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "us-out" })
	sn := prx(b, "snell", "0123456789abcdef", "8300", func(p *ProxyData) {
		p.Options = jsonobj.O("mode", "unshaped")
	})
	tp := prx(b, "trojan", "secret", "8443")
	sub := b.Add(KindSubscription, func(d any) {
		sd := d.(*SubscriptionData)
		sd.Formats = []string{"singbox", "clash", "surge"}
	})
	b.Link(sn, "deploy", s, "in")
	b.Link(relay, "members", s, "member")
	b.Link(tp, "deploy", hk, "in").Link(tp, "egress", relay, "in")
	b.Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatalf("unexpected errors: %v", r.Issues)
	}
	if len(r.Nodes) != 1 || r.Nodes[0].Mode != "unshaped" {
		t.Fatalf("r.Nodes = %+v", r.Nodes)
	}
	if inMode := singbox(t, r, "us").Inbounds[0]["mode"]; inMode != "unshaped" {
		t.Errorf("inbound mode = %v, want unshaped", inMode)
	}
	if !strings.Contains(file(t, r, "server/hk/sing-box/config.json"), `"mode": "unshaped"`) {
		t.Error("relay memberOutbound did not inherit snell mode")
	}
	if !strings.Contains(file(t, r, "client/sing-box/selfhost.json"), `"mode": "unshaped"`) {
		t.Error("client sing-box outbound did not inherit snell mode")
	}

	bBad := &Builder{}
	sb := srv(bBad, "US", "us.example.com")
	badSn := prx(bBad, "snell", "0123456789abcdef", "8300", func(p *ProxyData) {
		p.Options = jsonobj.O("mode", "bogus")
	})
	bBad.Link(badSn, "deploy", sb, "in")
	if rBad := Compile(bBad.Graph()); !hasIssue(rBad, "error", "mode must be one of") {
		t.Errorf("expected invalid snell mode error, got %v", rBad.Issues)
	}
}

func TestExtraNodeValidationAndParseGraphDataMustBeObject(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, func(d any) {
		d.(*SubscriptionData).Extra = []ExtraNode{
			{Name: ""},
			{Name: "custom"},
			{Name: "custom"},
		}
	})
	b.Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if !hasIssue(r, "error", "has no name") {
		t.Errorf("missing empty extra node error: %v", r.Issues)
	}
	if !hasIssue(r, "error", `Node name "custom" is used twice`) {
		t.Errorf("missing duplicate extra node error: %v", r.Issues)
	}

	if _, err := ParseGraph([]byte(`{"version":2,"nodes":[{"id":"n1","type":"server","data":[1,2]}],"edges":[]}`)); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Errorf("ParseGraph should reject non-object node data, got %v", err)
	}
	if _, err := ParseGraph([]byte(`{"version":2,"nodes":[{"id":"n1","type":"server","data":null}],"edges":[]}`)); err != nil {
		t.Errorf("ParseGraph should accept null node data, got %v", err)
	}
}

func TestCanConnectAndAdditionalResolveValidations(t *testing.T) {
	b := &Builder{}
	s := srv(b, "东京", "jp.example.com", func(sd *ServerData) {
		sd.IP = "not-an-ip"
		sd.SingboxPath = "/etc/sing-box/"
		sd.Domain = "*.jp.example.com"
		sd.HostRule = "{unknown}"
	})
	s2 := srv(b, "US", "us.example.com", func(sd *ServerData) {
		sd.Domain = "*.us.example.com"
		sd.HostRule = strings.Repeat("a", 60) + "-{port}"
	})
	badP := prx(b, "bogus", "pw", "443")
	badFmtP := prx(b, "trojan", "pw", "8443", func(p *ProxyData) {
		p.Formats = []string{"toml"}
		p.Dir = "bad\ndir"
	})
	relay := b.Add(KindRelay, func(d any) {
		rd := d.(*RelayData)
		rd.Mode = "invalid"
		rd.Protocols = []string{"trojan", "unknownproto"}
	})
	sp := b.Add(KindSplit, nil)
	sub := b.Add(KindSubscription, func(d any) {
		sd := d.(*SubscriptionData)
		sd.Formats = []string{"yamlz"}
		sd.Protocols = []string{"nope"}
	})
	b.Link(badP, "deploy", s, "in")
	b.Link(badFmtP, "deploy", s2, "in")
	b.Link(badFmtP, "deploy", relay, "in")       // incompatible: deploy -> relay.in
	b.Link(sp, "direct", badFmtP, "deploy")      // handle invalid & incompatible
	b.Link(sp, "direct", relay, "in")            // valid handle names, incompatible node types
	b.Link(s2, "nodes", sub, "in")

	r := Compile(b.Graph())
	for _, want := range []string{
		"needs at least one ASCII letter or digit",
		`"not-an-ip" is not a valid IP address`,
		"singboxPath must be a file path, not a directory",
		`Host rule "{unknown}"`,
		strings.Repeat("a", 60),
		`Unknown protocol "bogus"`,
		`unknown output format "toml"`,
		"output directory contains invalid characters",
		`Exit group mode "invalid"`,
		`Unknown protocol "unknownproto"`,
		`Unknown output format "yamlz"`,
		`Unknown protocol "nope"`,
	} {
		if !hasIssue(r, "error", want) {
			t.Errorf("missing error containing %q; got %+v", want, r.Issues)
		}
	}
	for _, want := range []string{
		"cannot be connected; it is ignored",
		"Connect one of its outputs to a subscription",
	} {
		if !hasIssue(r, "warning", want) {
			t.Errorf("missing warning containing %q; got %+v", want, r.Issues)
		}
	}
}

func TestTrojanRelayMemberOmitsTCPOnlyNetworkAndGroupNamesRejectLeadingDotsOrDashes(t *testing.T) {
	b := &Builder{}
	us := srv(b, "US", "us.example.com")
	sg := srv(b, "SG", "sg.example.com")
	relay := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "us-out" })
	b.Link(relay, "members", us, "member")
	b.Link(prx(b, "trojan", "p1", "8400"), "deploy", us, "in")
	pSG := prx(b, "trojan", "p2", "8401")
	b.Link(pSG, "deploy", sg, "in").Link(pSG, "egress", relay, "in")
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatalf("unexpected errors: %v", r.Issues)
	}
	for _, out := range singbox(t, r, "sg").Outbounds {
		if out["type"] == "trojan" {
			if netVal, ok := out["network"]; ok {
				t.Fatalf("trojan relay member outbound must omit network so UDP works too, got %v", netVal)
			}
		}
	}

	for _, bad := range []string{".", "..", ".hidden", "-flag"} {
		gb := &Builder{}
		gb.Add(KindSubscription, func(d any) { d.(*SubscriptionData).Group = bad })
		if gr := Compile(gb.Graph()); !hasIssue(gr, "error", "File name") {
			t.Errorf("group name %q should fail validation, got %+v", bad, gr.Issues)
		}
	}
}

func intPtr(v int) *int { return &v }

func TestConfigurableSurgeAndHysteria2DefaultsAndOverrides(t *testing.T) {
	b := &Builder{}
	us := srv(b, "US", "us.example.com")
	sg := srv(b, "SG", "sg.example.com")
	relay := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "us-out" })
	hyDefault := prx(b, "hysteria2", "pw1", "8600")
	hyCustom := prx(b, "hysteria2", "pw2", "8601", func(p *ProxyData) {
		p.UpMbps = intPtr(200)
		p.DownMbps = intPtr(300)
		p.IPVersion = "dual"
		p.BlockQuic = "off"
	})
	hyBBR := prx(b, "hysteria2", "pw3", "8602", func(p *ProxyData) {
		p.UpMbps = intPtr(0)
		p.DownMbps = intPtr(0)
	})
	hyOpt := prx(b, "hysteria2", "pw4", "8603", func(p *ProxyData) {
		p.Options = jsonobj.O("up_mbps", 250, "down_mbps", 350)
	})
	hyOptBBR := prx(b, "hysteria2", "pw5", "8604", func(p *ProxyData) {
		p.Options = jsonobj.O("up_mbps", 0, "down_mbps", 0)
	})
	trOmit := prx(b, "trojan", "pw6", "8443", func(p *ProxyData) {
		p.IPVersion = "none"
		p.BlockQuic = "none"
	})
	vlessDefault := prx(b, "vless", "", "8445", func(p *ProxyData) {
		p.UUID = "123e4567-e89b-42d3-a456-426614174000"
	})
	vlessCustom := prx(b, "vless", "", "8446", func(p *ProxyData) {
		p.UUID = "123e4567-e89b-42d3-a456-426614174000"
		p.IPVersion = "prefer-v4"
		p.BlockQuic = "auto"
	})
	sub := b.Add(KindSubscription, func(d any) {
		d.(*SubscriptionData).Formats = []string{"singbox", "clash", "surge"}
	})

	b.Link(hyDefault, "deploy", us, "in")
	b.Link(hyBBR, "deploy", us, "in")
	b.Link(trOmit, "deploy", us, "in")
	b.Link(vlessDefault, "deploy", us, "in")
	b.Link(vlessCustom, "deploy", us, "in")

	b.Link(hyCustom, "deploy", sg, "in")
	b.Link(hyOpt, "deploy", sg, "in")
	b.Link(hyOptBBR, "deploy", sg, "in")

	b.Link(relay, "members", sg, "member")
	b.Link(us, "nodes", sub, "in").Link(sg, "nodes", sub, "in")
	relayProxy := prx(b, "trojan", "pw7", "8444")
	b.Link(relayProxy, "deploy", us, "in").Link(relayProxy, "egress", relay, "in")

	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatalf("unexpected errors: %v", r.Issues)
	}

	// Default Hysteria2 emits 100/100 everywhere; 0/0 (BBR) omits bandwidth fields everywhere.
	usInbounds := singbox(t, r, "us").Inbounds
	usHyDefault := usInbounds[0]
	if usHyDefault["up_mbps"] != 100.0 || usHyDefault["down_mbps"] != 100.0 {
		t.Errorf("default hysteria2 inbound bandwidth = %v/%v, want 100/100", usHyDefault["up_mbps"], usHyDefault["down_mbps"])
	}
	usHyBBR := usInbounds[1]
	if _, ok := usHyBBR["up_mbps"]; ok {
		t.Errorf("BBR (0/0) hysteria2 inbound should omit up_mbps, got %v", usHyBBR["up_mbps"])
	}

	sgInbounds := singbox(t, r, "sg").Inbounds
	if sgInbounds[0]["up_mbps"] != 200.0 || sgInbounds[0]["down_mbps"] != 300.0 {
		t.Errorf("custom hysteria2 inbound = %v/%v, want 200/300", sgInbounds[0]["up_mbps"], sgInbounds[0]["down_mbps"])
	}
	if sgInbounds[1]["up_mbps"] != 250.0 || sgInbounds[1]["down_mbps"] != 350.0 {
		t.Errorf("options hysteria2 inbound = %v/%v, want 250/350", sgInbounds[1]["up_mbps"], sgInbounds[1]["down_mbps"])
	}
	if _, ok := sgInbounds[2]["up_mbps"]; ok {
		t.Errorf("options 0/0 hysteria2 inbound should omit up_mbps, got %v", sgInbounds[2]["up_mbps"])
	}

	// Relay member outbounds match Hysteria2 defaults (none here; SG has 8601=200/300, 8603=250/350, 8604=BBR).
	usOut := map[string]map[string]any{}
	for _, out := range singbox(t, r, "us").Outbounds {
		if tag, ok := out["tag"].(string); ok {
			usOut[tag] = out
		}
	}
	if o := usOut["us-out-sg-hysteria2-8601"]; o["up_mbps"] != 200.0 || o["down_mbps"] != 300.0 {
		t.Errorf("relay outbound 8601 = %v", o)
	}
	if o := usOut["us-out-sg-hysteria2-8603"]; o["up_mbps"] != 250.0 || o["down_mbps"] != 350.0 {
		t.Errorf("relay outbound 8603 = %v", o)
	}
	if o := usOut["us-out-sg-hysteria2-8604"]; o == nil || o["up_mbps"] != nil || o["down_mbps"] != nil {
		t.Errorf("relay outbound BBR 8604 should exist and omit up_mbps/down_mbps, got %v", o)
	}

	// Client sing-box, Clash, and Surge outputs reflect defaults, overrides, and omissions.
	sbSub := file(t, r, "client/sing-box/selfhost.json")
	for _, want := range []string{
		"\"tag\": \"US-Hysteria2-8600\",\n      \"type\": \"hysteria2\",\n      \"server\": \"us.example.com\",\n      \"server_port\": 8600,\n      \"password\": \"pw1\",\n      \"up_mbps\": 100,\n      \"down_mbps\": 100",
		"\"tag\": \"SG-Hysteria2-8601\",\n      \"type\": \"hysteria2\",\n      \"server\": \"sg.example.com\",\n      \"server_port\": 8601,\n      \"password\": \"pw2\",\n      \"up_mbps\": 200,\n      \"down_mbps\": 300",
	} {
		if !strings.Contains(sbSub, want) {
			t.Errorf("sing-box subscription missing %s\n%s", want, sbSub)
		}
	}
	clashSub := file(t, r, "client/clash/selfhost.yaml")
	for _, want := range []string{
		`"name":"US-Hysteria2-8600"`, `"up":100,"down":100`,
		`"name":"SG-Hysteria2-8601"`, `"up":200,"down":300`,
	} {
		if !strings.Contains(clashSub, want) {
			t.Errorf("clash subscription missing %s\n%s", want, clashSub)
		}
	}
	if strings.Contains(clashSub, `"name":"US-Hysteria2-8602","type":"hysteria2","server":"us.example.com","port":8602,"password":"pw3","sni":"us.example.com","skip-cert-verify":false,"up"`) {
		t.Errorf("BBR clash proxy unexpectedly set up:\n%s", clashSub)
	}

	surge := file(t, r, "client/surge/selfhost.conf")
	for _, want := range []string{
		`US-Hysteria2-8600=hysteria2,us.example.com,8600,password="pw1",ip-version=v4-only,sni="us.example.com",skip-cert-verify=false,block-quic=on,download-bandwidth=100`,
		`SG-Hysteria2-8601=hysteria2,sg.example.com,8601,password="pw2",ip-version=dual,sni="sg.example.com",skip-cert-verify=false,block-quic=off,download-bandwidth=300`,
		`US-Hysteria2-8602=hysteria2,us.example.com,8602,password="pw3",ip-version=v4-only,sni="us.example.com",skip-cert-verify=false,block-quic=on`,
		`US-Trojan-8443=trojan,us.example.com,8443,password="pw6",sni="us.example.com",skip-cert-verify=false,tfo=true,udp-relay=true`,
		`US-VLESS-8445 = vless, us.example.com, 8445, username=123e4567-e89b-42d3-a456-426614174000, tls=true, ip-version=v4-only, skip-cert-verify=false, udp-relay=true, block-quic=on`,
		`US-VLESS-8446 = vless, us.example.com, 8446, username=123e4567-e89b-42d3-a456-426614174000, tls=true, ip-version=prefer-v4, skip-cert-verify=false, udp-relay=true, block-quic=auto`,
	} {
		if !strings.Contains(surge, want) {
			t.Errorf("surge config missing:\n%s\nin:\n%s", want, surge)
		}
	}
	if strings.Contains(surge, "US-Hysteria2-8602=hysteria2,us.example.com,8602,password=\"pw3\",ip-version=v4-only,sni=\"us.example.com\",skip-cert-verify=false,block-quic=on,download-bandwidth") {
		t.Errorf("BBR Hysteria2 surge line should omit download-bandwidth:\n%s", surge)
	}

	// Validation rejections: mismatched/half-set bandwidth and unknown surge options.
	for _, tc := range []struct {
		name  string
		setup func(*ProxyData)
		want  string
	}{
		{"half field up", func(p *ProxyData) { p.UpMbps = intPtr(100) }, "set both up and down bandwidth"},
		{"mixed 0 and positive", func(p *ProxyData) { p.UpMbps = intPtr(0); p.DownMbps = intPtr(100) }, "set both up and down bandwidth"},
		{"half option", func(p *ProxyData) { p.Options = jsonobj.O("up_mbps", 100) }, "set both up and down bandwidth"},
		{"bad ipVersion", func(p *ProxyData) { p.IPVersion = "bad" }, "ipVersion must be one of"},
		{"bad blockQuic", func(p *ProxyData) { p.BlockQuic = "bad" }, "blockQuic must be one of"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badB := &Builder{}
			bs := srv(badB, "US", "us.example.com")
			badB.Link(prx(badB, "hysteria2", "pw", "8600", tc.setup), "deploy", bs, "in")
			if br := Compile(badB.Graph()); !hasIssue(br, "error", tc.want) {
				t.Errorf("expected error containing %q, got %+v", tc.want, br.Issues)
			}
		})
	}
}
