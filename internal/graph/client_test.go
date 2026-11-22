package graph

import (
	"slices"
	"testing"
)

func TestSortClientNodesByWeightThenServerThenName(t *testing.T) {
	nodes := []ClientNode{
		{Name: "US-Trojan-8400", ServerName: "US"},
		{Name: "SG-Trojan-8400", ServerName: "SG", Weight: 5},
		{Name: "HK-Trojan-8400", ServerName: "HK"},
		{Name: "SG-AnyTLS-8500", ServerName: "SG", Weight: 5},
		{Name: "HK-Hysteria2-8600", ServerName: "HK"},
	}
	sortClientNodes(nodes)
	var got []string
	for _, n := range nodes {
		got = append(got, n.Name)
	}
	want := []string{"SG-AnyTLS-8500", "SG-Trojan-8400", "HK-Hysteria2-8600", "HK-Trojan-8400", "US-Trojan-8400"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestProxyWeightAddsToServerWeightAndMayBeNegative(t *testing.T) {
	b := &Builder{}
	hk := srv(b, "HK", "hk.example.com", func(s *ServerData) { s.Weight = 10 })
	us := srv(b, "US", "us.example.com", func(s *ServerData) { s.Weight = 5 })
	sub := b.Add(KindSubscription, nil)
	trojan := prx(b, "trojan", "pw", "8400", func(p *ProxyData) { p.Weight = -8 }) // HK 2, US -3
	anytls := prx(b, "anytls", "pw", "8500", func(p *ProxyData) { p.Weight = 1 })  // HK 11, US 6
	for _, p := range []*Node{trojan, anytls} {
		b.Link(p, "deploy", hk, "in").Link(p, "deploy", us, "in")
	}
	b.Link(hk, "nodes", sub, "in").Link(us, "nodes", sub, "in")
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatal(r.Issues)
	}
	eq(t, names(r), []string{"HK-AnyTLS-8500", "US-AnyTLS-8500", "HK-Trojan-8400", "US-Trojan-8400"})
	var weights []int
	for _, n := range r.Nodes {
		weights = append(weights, n.Weight)
	}
	eq(t, weights, []int{11, 6, 2, -3})
}

func TestProxyLabelReplacesTheProtocolInNodeNames(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, nil)
	p := prx(b, "trojan", "pw", "8400, 9400", func(p *ProxyData) { p.Label = " Netflix " })
	q := prx(b, "anytls", "pw", "8500")
	b.Link(p, "deploy", s, "in").Link(q, "deploy", s, "in").Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if len(errorsOf(r)) != 0 {
		t.Fatal(r.Issues)
	}
	eq(t, names(r), []string{"US-AnyTLS-8500", "US-Netflix-8400", "US-Netflix-9400"})
}

func TestProxyLabelsThatCollideAreReported(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, nil)
	same := func(p *ProxyData) { p.Label = "Fast" }
	p := prx(b, "trojan", "pw", "8400", same)
	q := prx(b, "anytls", "pw", "8400", same)
	b.Link(p, "deploy", s, "in").Link(q, "deploy", s, "in").Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if !hasIssue(r, "error", "US-Fast-8400") {
		t.Fatalf("want a duplicate-name error, got %v", r.Issues)
	}
}

func TestProxyLabelRejectsControlCharacters(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	p := prx(b, "trojan", "pw", "8400", func(p *ProxyData) { p.Label = "a\nb" })
	b.Link(p, "deploy", s, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "error", "node name contains invalid characters") {
		t.Fatalf("got %v", r.Issues)
	}
}
