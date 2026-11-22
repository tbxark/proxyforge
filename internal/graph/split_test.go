package graph

import (
	"strings"
	"testing"
)

// protocolFleet has HK running trojan 8400, snell 8300, vless 8600 and shadowsocks 8700, and SG running hysteria2 9400
// and tuic 9500. Every proxy goes direct, so the exits are all the same.
func protocolFleet() (b *Builder, hk, sg *Node) {
	b = &Builder{}
	hk, sg = srv(b, "HK", "hk.example.com"), srv(b, "SG", "sg.example.com")
	b.Link(prx(b, "trojan", "pw-trojan", "8400"), "deploy", hk, "in")
	b.Link(prx(b, "snell", "snell-psk-123456", "8300"), "deploy", hk, "in")
	b.Link(prx(b, "vless", "", "8600", withUUID), "deploy", hk, "in")
	b.Link(prx(b, "shadowsocks", zeroKey16, "8700", withMethod("2022-blake3-aes-128-gcm")), "deploy", hk, "in")
	b.Link(prx(b, "hysteria2", "pw-hy2", "9400"), "deploy", sg, "in")
	b.Link(prx(b, "tuic", "tuic-password", "9500", withUUID), "deploy", sg, "in")
	return
}

// splitOf adds a split of the given mode and rules, fed by both servers.
func splitOf(b *Builder, hk, sg *Node, mode string, rules ...string) *Node {
	split := b.Add(KindSplit, func(d any) {
		sd := d.(*SplitData)
		sd.Mode, sd.Rules = mode, rules
	})
	b.Link(hk, "nodes", split, "in").Link(sg, "nodes", split, "in")
	return split
}

// subscriptionNamed adds a sing-box-only subscription that takes every protocol, so only the split decides what it has.
func subscriptionNamed(b *Builder, group string) *Node {
	return b.Add(KindSubscription, func(d any) {
		sd := d.(*SubscriptionData)
		sd.Group, sd.Protocols, sd.Formats = group, append([]string(nil), clientProtocols...), []string{"singbox"}
	})
}

func TestSplitByProtocolPublishesOnlyThatProtocol(t *testing.T) {
	b, hk, sg := protocolFleet()
	split := splitOf(b, hk, sg, SplitProtocol)
	trojans, tuics := subscriptionNamed(b, "trojans"), subscriptionNamed(b, "tuics")
	b.Link(split, "protocol:trojan", trojans, "in").Link(split, "protocol:tuic", tuics, "in")
	r := Compile(b.Graph())
	if r.HasErrors() {
		t.Fatalf("errors: %v", errorsOf(r))
	}
	eq(t, clientNames(sortedNodes(t, r, "trojans")), []string{"HK-Trojan-8400"})
	eq(t, clientNames(sortedNodes(t, r, "tuics")), []string{"SG-TUIC-9500"})
	eq(t, outputNodes(r.Splits[0]), map[string]int{"trojan": 1, "hysteria2": 1, "anytls": 0, "snell": 1, "vless": 1, "vmess": 0, "shadowsocks": 1, "tuic": 1})
}

func TestSplitByTransportPutsSnellAndShadowsocksInBoth(t *testing.T) {
	b, hk, sg := protocolFleet()
	split := splitOf(b, hk, sg, SplitTransport)
	b.Link(split, "transport:udp", subscriptionNamed(b, "udp"), "in")
	r := Compile(b.Graph())
	eq(t, outputNodes(r.Splits[0]), map[string]int{"tcp": 4, "udp": 4}) // tcp: trojan, snell, vless, shadowsocks; udp: snell, shadowsocks, hysteria2, tuic
	eq(t, clientNames(sortedNodes(t, r, "udp")), []string{"HK-Shadowsocks-8700", "HK-Snell-8300", "SG-Hysteria2-9400", "SG-TUIC-9500"})
}

func TestSplitByPortRulesGivesFirstMatchAndOther(t *testing.T) {
	b, hk, sg := protocolFleet()
	split := splitOf(b, hk, sg, SplitPort, "8400", "8500-9600")
	b.Link(split, "port:8500-9600", subscriptionNamed(b, "high"), "in")
	r := Compile(b.Graph())
	if r.HasErrors() {
		t.Fatalf("errors: %v", errorsOf(r))
	}
	eq(t, outputNodes(r.Splits[0]), map[string]int{"8400": 1, "8500-9600": 4, "": 1})
	eq(t, clientNames(sortedNodes(t, r, "high")), []string{"HK-Shadowsocks-8700", "HK-VLESS-8600", "SG-Hysteria2-9400", "SG-TUIC-9500"})
	// The handle and label are what the canvas draws.
	if out := r.Splits[0].Outputs[1]; out.Handle != "port:8500-9600" || out.Label != "8500-9600" {
		t.Errorf("output = %+v", out)
	}
	if out := r.Splits[0].Outputs[2]; out.Handle != "port:" || out.Label != "Other" {
		t.Errorf("other = %+v", out)
	}
}

func TestSplitByNameRulesFirstMatchWins(t *testing.T) {
	b, hk, sg := protocolFleet()
	// HK-Trojan-8400 matches both patterns; the first one gets it, so the second is empty.
	splitOf(b, hk, sg, SplitName, "HK-*", "*-Trojan-*")
	r := Compile(b.Graph())
	eq(t, outputNodes(r.Splits[0]), map[string]int{"HK-*": 4, "*-Trojan-*": 0, "": 2})
	if others := r.Splits[0].Outputs[2].Names; !slicesEqual(others, []string{"SG-Hysteria2-9400", "SG-TUIC-9500"}) {
		t.Errorf("other holds %v", others)
	}
}

func TestSplitPreviewListsRulesBeforeAnyNodeIsFound(t *testing.T) {
	b := &Builder{}
	hk := srv(b, "HK", "hk.example.com")
	split := b.Add(KindSplit, func(d any) {
		sd := d.(*SplitData)
		sd.Mode, sd.Rules = SplitName, []string{"US-*", "JP-*"}
	})
	b.Link(hk, "nodes", split, "in") // HK has no nodes, so no rule matches anything
	r := Compile(b.Graph())
	if len(r.Splits) != 1 || len(r.Splits[0].Outputs) != 3 {
		t.Fatalf("groups = %+v", r.Splits)
	}
	for _, out := range r.Splits[0].Outputs {
		if out.Nodes != 0 || out.Names == nil {
			t.Errorf("empty output %+v must still be listed with no names", out)
		}
	}
}

func TestSplitRulesAreChecked(t *testing.T) {
	cases := []struct {
		mode  string
		rules []string
		want  string
	}{
		{SplitPort, []string{"abc"}, `"abc" is not a port`},
		{SplitPort, []string{"9000-8000"}, `"9000-8000" is not a port`},
		{SplitName, []string{"["}, `"[" is not a name pattern`},
		{SplitName, []string{""}, `"" is not a name pattern`},
		{SplitName, []string{"HK-*", "HK-*"}, `Rule "HK-*" is listed twice`},
		{"weird", nil, `Unknown split mode "weird"`},
	}
	for _, c := range cases {
		b, hk, sg := protocolFleet()
		split := splitOf(b, hk, sg, c.mode, c.rules...)
		b.Link(split, c.mode+":x", subscriptionNamed(b, "x"), "in")
		if r := Compile(b.Graph()); !hasIssue(r, "error", c.want) {
			t.Errorf("%s %v: want error %q, got %v", c.mode, c.rules, c.want, errorsOf(r))
		}
	}
	b, hk, sg := protocolFleet()
	splitOf(b, hk, sg, SplitName)
	if r := Compile(b.Graph()); !hasIssue(r, "warning", "until then every node goes to Other") {
		t.Errorf("an empty rule list must be a warning, got %v", r.Issues)
	}
}

func TestWireFromAnotherModesOutputIsIgnoredAndSaidSo(t *testing.T) {
	b, hk, sg := protocolFleet()
	split := splitOf(b, hk, sg, SplitProtocol)
	sub := subscriptionNamed(b, "x")
	b.Link(split, "exit:direct", sub, "in") // the split divides by protocol, so exit:direct is not one of its outputs
	r := Compile(b.Graph())
	if !hasIssue(r, "warning", `which is not one of its outputs`) {
		t.Errorf("want a warning about the wire, got %v", r.Issues)
	}
	if len(sortedNodes(t, r, "x")) != 0 {
		t.Error("a wire to an output that does not exist must publish nothing")
	}
}

func TestLegacyExitSplitStillWorksWithoutAMode(t *testing.T) {
	b, hk, sg := protocolFleet()
	split := b.Add(KindSplit, nil) // no mode: the older split by exit
	b.Link(hk, "nodes", split, "in").Link(sg, "nodes", split, "in")
	b.Link(split, "exit:direct", subscriptionNamed(b, "direct"), "in")
	r := Compile(b.Graph())
	if r.Splits[0].Mode != SplitExit || outputNodes(r.Splits[0])["direct"] != 6 {
		t.Errorf("groups = %+v", r.Splits)
	}
	if len(sortedNodes(t, r, "direct")) != 6 {
		t.Errorf("the direct output must hold every node")
	}
}

func clientNames(nodes []ClientNode) []string {
	out := []string{}
	for _, n := range nodes {
		out = append(out, n.Name)
	}
	return out
}

// sortedNodes is the client nodes of the subscription named group, in the order the file has them.
func sortedNodes(t *testing.T, r *CompileResult, group string) []ClientNode {
	t.Helper()
	for _, sub := range r.Subscriptions {
		if sub.Group == group {
			return sub.Nodes
		}
	}
	t.Fatalf("no subscription %q", group)
	return nil
}

func slicesEqual(a, b []string) bool {
	return strings.Join(a, "\n") == strings.Join(b, "\n")
}
