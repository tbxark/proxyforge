package graph

import "testing"

func hubInfoOf(t *testing.T, r *CompileResult, node *Node) HubInfo {
	t.Helper()
	for _, h := range r.Hubs {
		if h.NodeID == node.ID {
			return h
		}
	}
	t.Fatalf("no hub info for %s in %+v", node.ID, r.Hubs)
	return HubInfo{}
}

// setSplitFleet has trojan and hysteria2 in set A, A feeding set B, vless straight into B, and snell wired to the server
// without a set. B deploys to HK.
func setSplitFleet() (b *Builder, hk, a, bSet *Node) {
	b = &Builder{}
	hk = srv(b, "HK", "hk.example.com")
	a = b.Add(KindDeployHub, func(d any) { d.(*HubData).Name = "first" })
	bSet = b.Add(KindDeployHub, nil)
	for _, p := range []*Node{prx(b, "trojan", "pw-trojan", "8400"), prx(b, "hysteria2", "pw-hy2", "9400")} {
		b.Link(p, "deploy", a, "in")
	}
	b.Link(a, "out", bSet, "in").Link(bSet, "out", hk, "in")
	b.Link(prx(b, "vless", "", "8600", withUUID), "deploy", bSet, "in")
	b.Link(prx(b, "snell", "snell-psk-123456", "8300"), "deploy", hk, "in")
	return
}

func TestSplitBySetPutsAProxyInEverySetItWentThrough(t *testing.T) {
	b, hk, a, bSet := setSplitFleet()
	split := b.Add(KindSplit, func(d any) { d.(*SplitData).Mode = SplitSet })
	b.Link(hk, "nodes", split, "in")
	first, none := subscriptionNamed(b, "first"), subscriptionNamed(b, "none")
	b.Link(split, "set:"+a.ID, first, "in").Link(split, "set:", none, "in")
	r := Compile(b.Graph())
	if r.HasErrors() {
		t.Fatalf("errors: %v", errorsOf(r))
	}
	eq(t, outputNodes(r.Splits[0]), map[string]int{a.ID: 2, bSet.ID: 3, "": 1})
	eq(t, clientNames(sortedNodes(t, r, "first")), []string{"HK-Hysteria2-9400", "HK-Trojan-8400"})
	eq(t, clientNames(sortedNodes(t, r, "none")), []string{"HK-Snell-8300"})
	labels := map[string]string{}
	for _, o := range r.Splits[0].Outputs {
		labels[o.Key] = o.Label
	}
	eq(t, labels, map[string]string{a.ID: "first", bSet.ID: "Deploy set", "": "No deploy set"})
}

func TestADeploySetCountsEveryProxyBehindItAndTheServersItReaches(t *testing.T) {
	b, _, a, bSet := setSplitFleet()
	paused := srv(b, "OFF", "off.example.com")
	paused.Data.(*ServerData).Enabled = false
	b.Link(bSet, "out", paused, "in")
	r := Compile(b.Graph())
	eq(t, hubInfoOf(t, r, a), HubInfo{NodeID: a.ID, Proxies: 2, Targets: []string{"HK"}})
	eq(t, hubInfoOf(t, r, bSet), HubInfo{NodeID: bSet.ID, Proxies: 3, Targets: []string{"HK"}}) // a paused server is not deployed to
}

func TestAnExitSetReportsItsExit(t *testing.T) {
	b := &Builder{}
	hk := srv(b, "HK", "hk.example.com")
	warp, relay := b.Add(KindWarp, nil), b.Add(KindRelay, nil)
	toWarp, unplugged, viaRelay := b.Add(KindExitHub, nil), b.Add(KindExitHub, nil), b.Add(KindExitHub, nil)
	p, q := prx(b, "trojan", "pw", "8400"), prx(b, "snell", "snell-psk-123456", "8300")
	b.Link(p, "deploy", hk, "in").Link(q, "deploy", hk, "in")
	b.Link(p, "egress", toWarp, "in").Link(q, "egress", toWarp, "in").Link(toWarp, "out", warp, "in")
	b.Link(unplugged, "out", relay, "in")
	r := Compile(b.Graph())
	eq(t, hubInfoOf(t, r, toWarp), HubInfo{NodeID: toWarp.ID, Proxies: 2, Targets: []string{"WARP"}})
	eq(t, hubInfoOf(t, r, unplugged), HubInfo{NodeID: unplugged.ID, Proxies: 0, Targets: []string{"relay-out"}})
	eq(t, hubInfoOf(t, r, viaRelay), HubInfo{NodeID: viaRelay.ID, Proxies: 0, Targets: []string{}})
}
