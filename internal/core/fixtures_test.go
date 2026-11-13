package core

// fixtureGraphs are the graphs behind testdata/*.input.json; `go test -update` rewrites the fixtures from them.
var fixtureGraphs = map[string]func() *Graph{
	"sample":  Sample,
	"kitchen": kitchenGraph,
	"broken":  brokenGraph,
}

func setProxy(p *ProxyData, protocol, username, password, ports string) {
	p.Protocol, p.Username, p.Password, p.Ports = protocol, username, password, ports
}

// kitchenGraph uses every feature once: wildcard and plain domains, every protocol, deploy sets and exit sets, WARP,
// direct, both kinds of exit group, a paused server, a frame, splits, and subscriptions with extra nodes.
func kitchenGraph() *Graph {
	b := &Builder{}
	hk := srv(b, "HK", "hk.example.com", func(s *ServerData) { s.IP = "203.0.113.10" })
	sg := srv(b, "SG", "*.sg.example.com", func(s *ServerData) {
		s.IP, s.HostRule, s.SkipVerify = "203.0.113.20", "{protocol}-{port}", false
		s.SingboxContainer, s.SingboxPath, s.CertPath, s.KeyPath = "sb2", "/opt/sb/config.json", "/opt/sb/c.pem", "/opt/sb/k.pem"
	})
	us := srv(b, "US", "", func(s *ServerData) { s.IP = "203.0.113.30" })
	far := srv(b, "FAR", "*.far.example.com", func(s *ServerData) { s.IP = "203.0.113.40"; s.Dir = "~/sing-box/far" })
	off := srv(b, "OFF", "", func(s *ServerData) { s.IP = "203.0.113.50"; s.Enabled = false })
	local := srv(b, "LOCAL", "local.example.com", func(s *ServerData) { s.SSH = ""; s.Generate = false })
	trojan := prx(b, "trojan", "pw-trojan", "8400, 9400-9401", func(p *ProxyData) {
		p.Username = "alice"
		p.Options = O("tcp_fast_open", false, "zeta", 1.0, "alpha", O("b", 2.0, "a", 1.0))
	})
	hy2 := prx(b, "hysteria2", "pw-hy2", "8600")
	anytls := prx(b, "anytls", "pw-anytls", "8500", func(p *ProxyData) { p.Username = "bob" })
	snell := prx(b, "snell", "snell-psk-123456", "8300")
	socks := prx(b, "socks", "pw-socks", "1080", func(p *ProxyData) { p.Username = "me" })
	mixed := prx(b, "mixed", "", "1081")
	hidden := prx(b, "trojan", "pw-hidden", "7000", func(p *ProxyData) { p.Publish = false })
	viaWarp := prx(b, "trojan", "pw-warp", "7100")
	viaRelay := prx(b, "anytls", "pw-relay", "7200,7201")
	viaDirect := prx(b, "hysteria2", "pw-direct", "7300")
	viaSet1 := prx(b, "trojan", "h1", "7401")
	viaSet2 := prx(b, "trojan", "h2", "7402")
	deploy := b.Add(KindDeployHub, func(d any) { d.(*HubData).Name = "batch" })
	deploy2 := b.Add(KindDeployHub, nil)
	exit := b.Add(KindExitHub, func(d any) { d.(*HubData).Name = "batch" })
	warp := b.Add(KindWarp, func(d any) { d.(*WarpData).Port = 3080 })
	direct := b.Add(KindDirect, nil)
	relay := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "far-out" })
	relay2 := b.Add(KindRelay, func(d any) {
		r := d.(*RelayData)
		r.Name, r.Mode, r.Protocols = "sel-out", "selector", []string{"trojan", "snell"}
	})
	split := b.Add(KindSplit, func(d any) { d.(*SplitData).Name = "by exit" })
	frame := b.Add(KindFrame, func(d any) { d.(*FrameData).Title = "Group" })
	sub := b.Add(KindSubscription, func(d any) {
		s := d.(*SubscriptionData)
		s.Group = "main"
		s.Extra = []ExtraNode{
			{Name: "Manual-1", Singbox: O("type", "vmess", "server", "x.example.com", "server_port", 443.0, "uuid", "u"),
				Clash: O("type", "ss", "server", "x", "port", 1.0, "cipher", "aes-128-gcm", "nested", O("list", []any{"a", "b"}, "k", true)),
				Surge: "Manual-1 = ss, x, 1, encrypt-method=aes-128-gcm, password=p"},
			{Name: "Manual-2", Singbox: O("type", "direct")},
		}
		s.Dir = "/srv/subs"
	})
	sub2 := b.Add(KindSubscription, func(d any) {
		s := d.(*SubscriptionData)
		s.Group, s.Formats, s.Protocols = "trojan-only", []string{"clash"}, []string{"trojan"}
	})
	sub3 := b.Add(KindSubscription, func(d any) {
		s := d.(*SubscriptionData)
		s.Group, s.Formats = "split-direct", []string{"singbox", "surge"}
	})
	sub4 := b.Add(KindSubscription, func(d any) { d.(*SubscriptionData).Group = "split-relay" })

	for _, p := range []*Node{trojan, hy2, anytls, snell, hidden, viaWarp, viaRelay, viaDirect} {
		b.Link(p, "deploy", hk, "in")
	}
	for _, p := range []*Node{trojan, hy2, anytls, snell, socks, mixed} {
		b.Link(p, "deploy", sg, "in")
	}
	for _, p := range []*Node{trojan, anytls, hy2} {
		b.Link(p, "deploy", us, "in")
	}
	for _, p := range []*Node{snell, trojan, anytls, hy2} {
		b.Link(p, "deploy", far, "in")
	}
	for _, p := range []*Node{trojan, hy2} {
		b.Link(p, "deploy", off, "in").Link(p, "deploy", local, "in")
	}
	b.Link(viaWarp, "egress", warp, "in").Link(viaRelay, "egress", relay, "in").Link(viaDirect, "egress", direct, "in")
	for _, p := range []*Node{viaSet1, viaSet2} {
		b.Link(p, "deploy", deploy, "in").Link(p, "egress", exit, "in")
	}
	b.Link(deploy, "out", us, "in").Link(exit, "out", relay2, "in")
	b.Link(deploy2, "out", hk, "in")
	b.Link(relay, "members", far, "member").Link(relay, "members", off, "member")
	b.Link(relay2, "members", far, "member").Link(relay2, "members", sg, "member")
	b.Link(hk, "nodes", sub, "in").Link(sg, "nodes", sub, "in").Link(us, "nodes", sub, "in")
	b.Link(far, "nodes", sub2, "in").Link(hk, "nodes", sub2, "in")
	b.Link(hk, "nodes", split, "in").Link(us, "nodes", split, "in")
	b.Link(split, "exit:direct", sub3, "in").Link(split, "exit:relay:"+relay.ID, sub4, "in").Link(split, "exit:warp:"+warp.ID, sub4, "in")
	g := b.Graph()
	frame.Position = Position{10, 20}
	for _, n := range g.Nodes {
		if n.ID == frame.ID {
			n.Position = Position{10, 20}
		}
		if n.ID == trojan.ID || n.ID == hy2.ID {
			n.ParentID, n.Position = frame.ID, Position{5, 5}
		}
	}
	return g
}

// brokenGraph has a problem for most validation rule.
func brokenGraph() *Graph {
	b := &Builder{}
	a := srv(b, "A", "", func(s *ServerData) { s.IP, s.SSH = "1.1.1.1", "a b" })
	a2 := srv(b, "a", "", func(s *ServerData) { s.IP, s.SingboxContainer, s.SingboxPath = "1.1.1.2", "-x", "rel/path" })
	srv(b, "", "", func(s *ServerData) { s.SSH = "" })
	bad := srv(b, "BAD", "*.bad_domain.com", func(s *ServerData) { s.SSH, s.HostRule, s.Dir = "", "{port}.x", "bad\ndir" })
	bad2 := srv(b, "BAD2", "bad_domain.com", func(s *ServerData) { s.IP, s.HostRule = "1.1.1.3", "" })
	wild := srv(b, "WILD", "*.w.example.com", func(s *ServerData) { s.HostRule = "!!" })
	p1 := prx(b, "trojan", "", "")
	p2 := prx(b, "trojan", "x", "70000, abc, 1-9999999")
	p3 := prx(b, "trojan", "x", "443, 443")
	p4 := prx(b, "snell", "short", "8300")
	p5 := prx(b, "anytls", "x", "8300")
	p6 := prx(b, "hysteria2", "x", "8300")
	p7 := prx(b, "trojan", "x", "9000")
	prx(b, "trojan", "x", "9100") // deployed nowhere
	half := prx(b, "socks", "pw", "1080")
	w1 := b.Add(KindWarp, func(d any) { d.(*WarpData).Host, d.(*WarpData).Port = "", 0 })
	w2 := b.Add(KindWarp, nil)
	b.Add(KindDirect, nil)
	r1 := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "direct-out" })
	b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "bad name!" })
	r3 := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "ok-out" })
	r4 := b.Add(KindRelay, func(d any) { d.(*RelayData).Name = "ok2-out" })
	deploy := b.Add(KindDeployHub, nil)
	b.Add(KindDeployHub, nil)
	deployDangling := b.Add(KindDeployHub, nil)
	exit := b.Add(KindExitHub, nil)
	b.Add(KindExitHub, nil)
	split := b.Add(KindSplit, nil)
	b.Add(KindSplit, nil)
	sub := b.Add(KindSubscription, func(d any) { s := d.(*SubscriptionData); s.Group, s.Formats, s.Protocols = "bad group!", nil, nil })
	sub2 := b.Add(KindSubscription, func(d any) {
		s := d.(*SubscriptionData)
		s.Group, s.Extra = "bad group!", []ExtraNode{{Name: "dup", Singbox: O("type", "direct")}, {Name: "dup", Singbox: O("type", "direct")}}
	})
	sub3 := b.Add(KindSubscription, func(d any) { d.(*SubscriptionData).Group = "empty" })
	for _, p := range []*Node{p1, p2, p3, p4, p5, p6} {
		b.Link(p, "deploy", a, "in")
	}
	half.Data.(*ProxyData).Username = ""
	b.Link(half, "deploy", a, "in")
	for _, s := range []*Node{a, a2, bad, bad2, wild} {
		b.Link(p7, "deploy", s, "in")
	}
	b.Link(p7, "egress", w1, "in").Link(p7, "egress", r3, "in")
	b.Link(p6, "egress", exit, "in").Link(exit, "out", w2, "in").Link(exit, "out", r4, "in")
	b.Link(deploy, "out", a, "in").Link(p5, "deploy", deploy, "in")
	_ = deployDangling
	b.Link(p4, "deploy", deployDangling, "in")
	b.Link(r1, "members", a, "member").Link(r4, "members", a2, "member")
	b.Link(a, "nodes", sub, "in").Link(a, "nodes", sub2, "in").Link(a, "nodes", split, "in").Link(bad, "nodes", sub3, "in")
	return b.Graph()
}
