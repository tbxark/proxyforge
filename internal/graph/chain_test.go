package graph

import (
	"strings"
	"testing"
)

func splitBy(b *Builder, mode string, rules ...string) *Node {
	return b.Add(KindSplit, func(d any) { s := d.(*SplitData); s.Mode, s.Rules = mode, rules })
}

func TestAnyOutputJoinsAnyInputOfTheSameTone(t *testing.T) {
	b := &Builder{}
	nodes := map[Kind]*Node{}
	for _, kind := range allKinds {
		nodes[kind] = b.Add(kind, nil)
	}
	split := splitBy(b, SplitProtocol)
	nodes[KindSplit] = split
	type end struct {
		node   *Node
		handle string
	}
	outs, ins := map[Tone][]end{}, map[Tone][]end{}
	for _, kind := range allKinds {
		points := connectionPoints[kind]
		for _, p := range points.out {
			outs[p.Tone] = append(outs[p.Tone], end{nodes[kind], p.ID})
		}
		for _, p := range points.in {
			ins[p.Tone] = append(ins[p.Tone], end{nodes[kind], p.ID})
		}
	}
	outs[ToneOutput] = append(outs[ToneOutput], end{split, "protocol:trojan"})
	for _, tone := range []Tone{ToneProxy, ToneExit, ToneServer, ToneOutput} {
		if len(outs[tone]) == 0 || len(ins[tone]) == 0 {
			t.Fatalf("tone %s has no output or no input", tone)
		}
		for _, from := range outs[tone] {
			for _, to := range ins[tone] {
				if want := from.node != to.node; canConnect(from.node, from.handle, to.node, to.handle) != want {
					t.Errorf("%s.%s -> %s.%s (%s): canConnect = %v", from.node.Type, from.handle, to.node.Type, to.handle, tone, !want)
				}
			}
		}
	}
	// Different tones never join.
	if canConnect(nodes[KindProxy], "deploy", nodes[KindDirect], "in") || canConnect(nodes[KindServer], "nodes", nodes[KindServer], "in") {
		t.Error("points of different tones were joined")
	}
	// A split joins any other split, whatever its mode.
	if !canConnect(split, "protocol:trojan", splitBy(b, SplitName), "in") {
		t.Error("a split cannot feed another split")
	}
	// Outputs left over from another mode are not outputs.
	if canConnect(split, "exit:direct", nodes[KindSubscription], "in") {
		t.Error("a split offered an output of another mode")
	}
}

func TestSplitsChainWithoutLimit(t *testing.T) {
	b, hk, _, sub := subFleet()
	for _, port := range []string{"8400", "9000", "9001"} {
		b.Link(prx(b, "trojan", "pw", port), "deploy", hk, "in")
	}
	b.Link(prx(b, "hysteria2", "pw", "8600"), "deploy", hk, "in")
	byProtocol := splitBy(b, SplitProtocol)
	byPort := splitBy(b, SplitPort, "8400", "9000-9999")
	byExit := splitBy(b, SplitExit)
	b.Link(hk, "nodes", byProtocol, "in")
	b.Link(byProtocol, "protocol:trojan", byPort, "in")
	b.Link(byPort, "port:9000-9999", byExit, "in")
	b.Link(byExit, "exit:direct", sub, "in")
	r := Compile(b.Graph())
	if errs := errorsOf(r); len(errs) != 0 {
		t.Fatal(errs)
	}
	eq(t, names(r), []string{"HK-Trojan-9000", "HK-Trojan-9001"})
	// Every split of the chain previews only what reaches it.
	counts := map[string]map[string]int{}
	for _, info := range r.Splits {
		counts[info.NodeID] = outputNodes(info)
	}
	eq(t, counts[byPort.ID], map[string]int{"8400": 1, "9000-9999": 2, "": 0})
	eq(t, counts[byExit.ID], map[string]int{"direct": 2})
}

func TestTwoSplitsByTheSameModeChain(t *testing.T) {
	b, hk, _, sub := subFleet()
	warp := b.Add(KindWarp, nil)
	direct := prx(b, "trojan", "pw", "8400")
	viaWarp := prx(b, "anytls", "pw", "8500")
	for _, p := range []*Node{direct, viaWarp} {
		b.Link(p, "deploy", hk, "in")
	}
	b.Link(viaWarp, "egress", warp, "in")
	first, second := splitBy(b, SplitExit), splitBy(b, SplitExit)
	b.Link(hk, "nodes", first, "in").Link(first, "exit:warp:"+warp.ID, second, "in").Link(second, "exit:warp:"+warp.ID, sub, "in")
	r := Compile(b.Graph())
	eq(t, names(r), []string{"HK-WARP-AnyTLS-8500"})
	eq(t, outputNodes(r.Splits[1]), map[string]int{"warp:" + warp.ID: 1})
}

func TestSeveralRoutesThroughSplitsReachTheSameSubscriptionOnce(t *testing.T) {
	b, hk, _, sub := subFleet()
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in")
	b.Link(prx(b, "hysteria2", "pw", "8600"), "deploy", hk, "in")
	b.Link(prx(b, "anytls", "pw", "8500"), "deploy", hk, "in")
	byProtocol, byTransport := splitBy(b, SplitProtocol), splitBy(b, SplitTransport)
	b.Link(hk, "nodes", byProtocol, "in")
	b.Link(byProtocol, "protocol:trojan", sub, "in")            // straight from the first split
	b.Link(byProtocol, "protocol:hysteria2", byTransport, "in") // and through a second one
	b.Link(byProtocol, "protocol:trojan", byTransport, "in")
	b.Link(byTransport, "transport:udp", sub, "in")
	r := Compile(b.Graph())
	eq(t, names(r), []string{"HK-Hysteria2-8600", "HK-Trojan-8400"})
}

func TestSplitsWiredIntoACircleAreReportedAndIgnored(t *testing.T) {
	b, hk, _, sub := subFleet()
	b.Link(prx(b, "trojan", "pw", "8400"), "deploy", hk, "in")
	a, c := splitBy(b, SplitExit), splitBy(b, SplitProtocol)
	b.Link(hk, "nodes", a, "in").Link(a, "exit:direct", c, "in").Link(c, "protocol:trojan", a, "in").Link(c, "protocol:trojan", sub, "in")
	r := Compile(b.Graph())
	if !hasIssue(r, "error", "wired back into itself") {
		t.Errorf("issues = %v", r.Issues)
	}
	for _, id := range []string{a.ID, c.ID} {
		found := false
		for _, i := range r.Issues {
			found = found || (i.NodeID == id && i.Level == "error")
		}
		if !found {
			t.Errorf("no error on %s", id)
		}
	}
}

func TestANodeCannotBeWiredToItself(t *testing.T) {
	b := &Builder{}
	hub := b.Add(KindDeployHub, nil)
	b.Link(hub, "out", hub, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "warning", "cannot be connected") {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestDeploySetsAndExitSetsChain(t *testing.T) {
	b, first, exit, a, c, warp, _, proxies := setFleet()
	second, third := b.Add(KindDeployHub, nil), b.Add(KindDeployHub, nil)
	outer := b.Add(KindExitHub, nil)
	for _, p := range proxies {
		b.Link(p, "deploy", first, "in")
		b.Link(p, "egress", exit, "in")
	}
	b.Link(first, "out", second, "in").Link(second, "out", third, "in").Link(third, "out", a, "in").Link(second, "out", c, "in")
	b.Link(exit, "out", outer, "in").Link(outer, "out", warp, "in")
	g := b.Graph()
	r := Compile(g)
	if errs := errorsOf(r); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, server := range []string{"a", "c"} {
		if n := inboundCount(t, g, server); n != len(proxies) {
			t.Errorf("%s runs %d inbounds, want %d", server, n, len(proxies))
		}
	}
	for _, n := range r.Nodes {
		if !strings.Contains(n.Name, "-WARP-") {
			t.Errorf("%s does not leave through WARP", n.Name)
		}
	}
}
