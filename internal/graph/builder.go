package graph

import "fmt"

// Builder assembles graphs in code (the sample, tests).
type Builder struct {
	Nodes []*Node
	Edges []Edge
}

// Add appends a node with default data; set adjusts that data (a pointer to the kind's data struct).
func (b *Builder) Add(kind Kind, set func(data any)) *Node {
	n := &Node{ID: fmt.Sprintf("%s-%d", kind, len(b.Nodes)+1), Type: kind, Data: DefaultData(kind)}
	if set != nil {
		set(n.Data)
	}
	b.Nodes = append(b.Nodes, n)
	return n
}

func (b *Builder) Link(source *Node, sourceHandle string, target *Node, targetHandle string) *Builder {
	b.Edges = append(b.Edges, Edge{ID: edgeKey(source.ID, sourceHandle, target.ID, targetHandle), Source: source.ID, SourceHandle: sourceHandle, Target: target.ID, TargetHandle: targetHandle})
	return b
}

func (b *Builder) Graph() *Graph {
	return Layout(&Graph{Version: 2, Nodes: b.Nodes, Edges: append([]Edge{}, b.Edges...)})
}

// Sample is an illustrative setup with made-up secrets, used as a fixture by the tests. The UI does not offer it.
func Sample() *Graph {
	b := &Builder{}
	trojan := b.Add(KindProxy, func(d any) { *d.(*ProxyData) = proxy("trojan", "user", "change-me", "8400, 9400") })
	anytls := b.Add(KindProxy, func(d any) { *d.(*ProxyData) = proxy("anytls", "user", "change-me", "8500") })
	hy2 := b.Add(KindProxy, func(d any) { *d.(*ProxyData) = proxy("hysteria2", "", "change-me-too", "8600") })
	hk := b.Add(KindServer, func(d any) {
		s := d.(*ServerData)
		s.Name, s.IP, s.Domain, s.SSH = "HK", "203.0.113.10", "hk.example.com", "hk"
	})
	sg := b.Add(KindServer, func(d any) {
		s := d.(*ServerData)
		s.Name, s.IP, s.Domain, s.SSH, s.SkipVerify = "SG", "203.0.113.20", "*.sg.example.com", "sg", false
	})
	sub := b.Add(KindSubscription, func(d any) { d.(*SubscriptionData).Group = "main" })
	for _, p := range []*Node{trojan, anytls, hy2} {
		b.Link(p, "deploy", hk, "in").Link(p, "deploy", sg, "in")
	}
	for _, s := range []*Node{hk, sg} {
		b.Link(s, "nodes", sub, "in")
	}
	return b.Graph()
}

func proxy(protocol, username, password, ports string) ProxyData {
	return ProxyData{Protocol: protocol, Username: username, Password: password, Ports: ports, Publish: true}
}
