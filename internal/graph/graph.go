// Package graph turns the drawn proxy graph into server configs, client subscriptions and deployment plans.
// It has no side effects: reading and writing files and talking to servers live elsewhere.
package graph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// Kind is the type of a node.
type Kind string

const (
	KindProxy        Kind = "proxy"
	KindServer       Kind = "server"
	KindDirect       Kind = "direct"
	KindWarp         Kind = "warp"
	KindRelay        Kind = "relay"
	KindDeployHub    Kind = "deployHub"
	KindExitHub      Kind = "exitHub"
	KindSplit        Kind = "split"
	KindFrame        Kind = "frame"
	KindSubscription Kind = "subscription"
)

var allKinds = []Kind{KindProxy, KindServer, KindDirect, KindWarp, KindRelay, KindDeployHub, KindExitHub, KindSplit, KindFrame, KindSubscription}

// clientProtocols are the protocols a server can run for clients; defaultProtocols are the ones a new subscription or
// exit group starts with.
var (
	clientProtocols  = []string{"trojan", "hysteria2", "anytls", "snell", "vless", "vmess", "shadowsocks", "tuic"}
	defaultProtocols = clientProtocols
)

type ProxyData struct {
	Protocol string `json:"protocol"`
	Username string `json:"username"`
	// Password; the PSK for snell (sing-box 1.14+ serves Snell v6 itself) and the key of shadowsocks; unused by vless and
	// vmess, and by the local entries (mixed, socks), where username + password are an optional login.
	Password string `json:"password"`
	// UUID is the user id of vless, vmess and tuic.
	UUID string `json:"uuid,omitempty"`
	// Method is the cipher of shadowsocks, e.g. `2022-blake3-aes-128-gcm`.
	Method string `json:"method,omitempty"`
	// UpMbps and DownMbps are Hysteria2's Brutal bandwidth in Mbps; nil defaults to DefaultHysteriaMbps (100), and 0 disables Brutal (uses BBR).
	UpMbps   *int `json:"upMbps,omitempty"`
	DownMbps *int `json:"downMbps,omitempty"`
	// IPVersion is Surge's per-proxy ip-version; empty defaults to DefaultIPVersion ("v4-only"), and "none" omits it.
	IPVersion string `json:"ipVersion,omitempty"`
	// BlockQuic is Surge's per-proxy block-quic; empty defaults to DefaultBlockQuic ("on"), and "none" omits it.
	BlockQuic string `json:"blockQuic,omitempty"`
	// Ports: `443`, `989, 1989` or `9000-9005`. One inbound and one client node per port.
	Ports   string `json:"ports"`
	Publish bool   `json:"publish"`
	// Options are extra native sing-box inbound fields (advanced).
	Options jsonobj.Obj `json:"options,omitempty"`
	// Weight is added to the weight of the server it runs on to order its client nodes in every list; it may be negative.
	Weight int `json:"weight,omitempty"`
	// Label replaces the protocol part of its client node names (`SG-<label>-8400` instead of `SG-Trojan-8400`). Empty uses the protocol.
	Label string `json:"label,omitempty"`
	// Name names this proxy's client files (`proxy/<format>/<name>.<ext>`); empty uses the protocol and ports.
	Name string `json:"name,omitempty"`
	// Formats are the client formats (singbox, clash, surge) its client nodes are also written in. Empty writes none.
	Formats []string `json:"formats,omitempty"`
	// Dir also writes those files to disk. Empty writes nothing.
	Dir string `json:"dir,omitempty"`
	// AutoWrite rewrites those files whenever the UI saves a valid graph.
	AutoWrite bool `json:"autoWrite,omitempty"`
}

type ServerData struct {
	// Enabled off keeps the configuration but pauses the server: nothing is generated, deployed or published for it.
	Enabled bool   `json:"enabled"`
	Name    string `json:"name"`
	// Weight orders the server's nodes in every client list; each node's weight is this plus its proxy's. The heavier node comes first.
	Weight int    `json:"weight"`
	IP     string `json:"ip"`
	Domain string `json:"domain"`
	SSH    string `json:"ssh"`
	// Sudo runs every remote command through `sudo -n`, for an ssh user that is not root (a Google Cloud login, say).
	// The user needs passwordless sudo; a password is never asked for.
	Sudo bool `json:"sudo,omitempty"`
	// HostRule names every port of a wildcard domain: `{port}` on `*.sg.example.com` gives `8400.sg.example.com`.
	HostRule         string `json:"hostRule"`
	SkipVerify       bool   `json:"skipVerify"`
	SingboxContainer string `json:"singboxContainer"`
	SingboxPath      string `json:"singboxPath"`
	CertPath         string `json:"certPath"`
	KeyPath          string `json:"keyPath"`
	// Generate renders the server's sing-box config (and lets it be deployed). On by default.
	Generate bool `json:"generate"`
	// Dir also writes the config as a file: `<dir>/config.json`. Empty writes nothing.
	Dir string `json:"dir"`
	// AutoWrite rewrites that file whenever the UI saves a valid graph.
	AutoWrite bool `json:"autoWrite"`
}

// Defaults of the advanced server settings; empty fields in the graph mean these.
const (
	DefaultContainer = "sing-box"
	DefaultConfig    = "/etc/sing-box/config.json"
	DefaultCert      = "/etc/sing-box/cert.pem"
	DefaultKey       = "/etc/sing-box/key.pem"
)

type DirectData struct{}

type WarpData struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type RelayData struct {
	Name      string   `json:"name"`
	Protocols []string `json:"protocols"`
	Mode      string   `json:"mode"`
}

// HubData is a deploy set or an exit set: many proxies, one place to say where they are deployed or where they exit.
type HubData struct {
	Name string `json:"name"`
}

// SplitData divides the nodes of the servers wired into it. Mode says how (see splitModes); Rules are used by the
// modes that match on them. An empty mode splits by exit.
type SplitData struct {
	Name  string   `json:"name"`
	Mode  string   `json:"mode,omitempty"`
	Rules []string `json:"rules,omitempty"`
}

type FrameData struct {
	Title     string  `json:"title"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Collapsed bool    `json:"collapsed"`
}

type ExtraNode struct {
	Name    string      `json:"name"`
	Singbox jsonobj.Obj `json:"singbox,omitempty"`
	Clash   jsonobj.Obj `json:"clash,omitempty"`
	Surge   string      `json:"surge,omitempty"`
}

type SubscriptionData struct {
	Group     string      `json:"group"`
	Formats   []string    `json:"formats"`
	Protocols []string    `json:"protocols"`
	Extra     []ExtraNode `json:"extra"`
	// Dir is the output directory; empty writes nothing. Files are `<dir>/<group>.json|yaml|conf`.
	Dir string `json:"dir"`
	// AutoWrite rewrites the files whenever the UI saves a valid graph.
	AutoWrite bool `json:"autoWrite"`
}

type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Node is one box on the canvas. Data holds the pointer type that belongs to Type.
type Node struct {
	ID       string   `json:"id"`
	Type     Kind     `json:"type"`
	Position Position `json:"position"`
	Data     any      `json:"data"`
	ParentID string   `json:"parentId,omitempty"`
}

func (n *Node) Proxy() *ProxyData               { return n.Data.(*ProxyData) }
func (n *Node) Server() *ServerData             { return n.Data.(*ServerData) }
func (n *Node) Warp() *WarpData                 { return n.Data.(*WarpData) }
func (n *Node) Relay() *RelayData               { return n.Data.(*RelayData) }
func (n *Node) Subscription() *SubscriptionData { return n.Data.(*SubscriptionData) }
func (n *Node) Split() *SplitData               { return n.Data.(*SplitData) }
func (n *Node) Hub() *HubData                   { return n.Data.(*HubData) }

type Edge struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	SourceHandle string `json:"sourceHandle"`
	Target       string `json:"target"`
	TargetHandle string `json:"targetHandle"`
}

type Graph struct {
	Version int     `json:"version"`
	Nodes   []*Node `json:"nodes"`
	Edges   []Edge  `json:"edges"`
}

func EmptyGraph() *Graph { return &Graph{Version: 2, Nodes: []*Node{}, Edges: []Edge{}} }

// DefaultData returns a fresh data value with every field at its default.
func DefaultData(kind Kind) any {
	switch kind {
	case KindProxy:
		return &ProxyData{Protocol: "trojan", Ports: "443", Publish: true}
	case KindServer:
		return &ServerData{Enabled: true, HostRule: "{port}", Generate: true}
	case KindDirect:
		return &DirectData{}
	case KindWarp:
		return &WarpData{Host: "127.0.0.1", Port: 2080}
	case KindRelay:
		return &RelayData{Name: "relay-out", Protocols: append([]string(nil), defaultProtocols...), Mode: "urltest"}
	case KindDeployHub, KindExitHub:
		return &HubData{}
	case KindSplit:
		return &SplitData{}
	case KindFrame:
		return &FrameData{Title: "Group", Width: 640, Height: 420}
	case KindSubscription:
		return &SubscriptionData{Group: "selfhost", Formats: []string{"singbox", "clash", "surge"}, Protocols: append([]string(nil), defaultProtocols...), Extra: []ExtraNode{}}
	}
	panic("unknown node kind " + string(kind))
}

func edgeKey(source, sourceHandle, target, targetHandle string) string {
	return fmt.Sprintf("%s:%s->%s:%s", source, sourceHandle, target, targetHandle)
}

func firstNonSpace(data []byte) byte {
	b := bytes.TrimSpace(data)
	if len(b) == 0 {
		return 0
	}
	return b[0]
}

// ParseGraph reads a graph file. It fills defaults, drops fields the model does not have (settings of features that
// were removed), and fails loudly on anything malformed so a hand-edited file cannot crash the UI.
func ParseGraph(data []byte) (*Graph, error) {
	if firstNonSpace(data) != '{' {
		var syntax any
		if err := json.Unmarshal(data, &syntax); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("Graph must be an object")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, err
	}
	var ver any
	if rawVer := top["version"]; len(rawVer) > 0 {
		if err := json.Unmarshal(rawVer, &ver); err != nil {
			return nil, err
		}
	}
	if v, _ := ver.(float64); v != 2 {
		return nil, fmt.Errorf("Unsupported graph version: %s (expected 2)", versionText(ver))
	}
	if firstNonSpace(top["nodes"]) != '[' || firstNonSpace(top["edges"]) != '[' {
		return nil, fmt.Errorf(`"nodes" and "edges" must be arrays`)
	}
	var rawNodes []json.RawMessage
	if err := json.Unmarshal(top["nodes"], &rawNodes); err != nil {
		return nil, err
	}
	var rawEdges []json.RawMessage
	if err := json.Unmarshal(top["edges"], &rawEdges); err != nil {
		return nil, err
	}

	ids := map[string]bool{}
	nodes := make([]*Node, 0, len(rawNodes))
	for i, rawNode := range rawNodes {
		if firstNonSpace(rawNode) != '{' {
			return nil, fmt.Errorf("nodes[%d] must be an object", i)
		}
		var env struct {
			ID       any             `json:"id"`
			Type     any             `json:"type"`
			Position json.RawMessage `json:"position"`
			ParentID any             `json:"parentId"`
			Data     json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rawNode, &env); err != nil {
			return nil, err
		}
		id, _ := env.ID.(string)
		if id == "" {
			return nil, fmt.Errorf("nodes[%d].id is required", i)
		}
		if ids[id] {
			return nil, fmt.Errorf("Duplicate node id %q", id)
		}
		ids[id] = true
		typeName, _ := env.Type.(string)
		kind := Kind(typeName)
		if !validKind(kind) {
			return nil, fmt.Errorf("nodes[%d] (%s): unknown type %q", i, id, fmt.Sprint(env.Type))
		}
		node := &Node{ID: id, Type: kind, Data: DefaultData(kind)}
		if firstNonSpace(env.Position) == '{' {
			var pos struct {
				X *float64 `json:"x"`
				Y *float64 `json:"y"`
			}
			if err := json.Unmarshal(env.Position, &pos); err == nil && pos.X != nil && pos.Y != nil {
				node.Position = Position{*pos.X, *pos.Y}
			}
		}
		if rawData := bytes.TrimSpace(env.Data); len(rawData) > 0 && !bytes.Equal(rawData, []byte("null")) {
			if rawData[0] != '{' {
				return nil, fmt.Errorf("nodes[%d] (%s): data must be a JSON object", i, id)
			}
			if err := json.Unmarshal(rawData, node.Data); err != nil {
				return nil, fmt.Errorf("nodes[%d] (%s): %v", i, id, err)
			}
		}
		if parent, ok := env.ParentID.(string); ok && kind != KindFrame {
			node.ParentID = parent
		}
		nodes = append(nodes, node)
	}
	// A parent must be a frame that exists; otherwise the node is simply free-standing.
	frames := map[string]bool{}
	for _, n := range nodes {
		if n.Type == KindFrame {
			frames[n.ID] = true
		}
	}
	for _, n := range nodes {
		if n.ParentID != "" && !frames[n.ParentID] {
			n.ParentID = ""
		}
	}

	edges := make([]Edge, 0, len(rawEdges))
	for i, rawEdge := range rawEdges {
		if firstNonSpace(rawEdge) != '{' {
			return nil, fmt.Errorf("edges[%d] needs source and target", i)
		}
		var env struct {
			ID           any `json:"id"`
			Source       any `json:"source"`
			Target       any `json:"target"`
			SourceHandle any `json:"sourceHandle"`
			TargetHandle any `json:"targetHandle"`
		}
		if err := json.Unmarshal(rawEdge, &env); err != nil {
			return nil, err
		}
		source, sok := env.Source.(string)
		target, tok := env.Target.(string)
		if !sok || !tok {
			return nil, fmt.Errorf("edges[%d] needs source and target", i)
		}
		if !ids[source] || !ids[target] {
			return nil, fmt.Errorf("edges[%d] refers to a node that does not exist", i)
		}
		sh, _ := env.SourceHandle.(string)
		th, _ := env.TargetHandle.(string)
		id, ok := env.ID.(string)
		if !ok {
			id = edgeKey(source, sh, target, th)
		}
		edges = append(edges, Edge{ID: id, Source: source, SourceHandle: sh, Target: target, TargetHandle: th})
	}
	return &Graph{Version: 2, Nodes: nodes, Edges: edges}, nil
}

func versionText(v any) string {
	if v == nil {
		return "undefined"
	}
	if f, ok := v.(float64); ok {
		return jsonobj.Number(f)
	}
	return fmt.Sprint(v)
}

func validKind(kind Kind) bool {
	return slices.Contains(allKinds, kind)
}

var (
	scalarArray = regexp.MustCompile(`\[\n(\s+[^\[\]{}]*?)\n\s*\]`)
	positionObj = regexp.MustCompile(`\{\n\s+"x": (-?[\d.]+),\n\s+"y": (-?[\d.]+)\n\s+\}`)
)

// FormatGraph is the graph file's text: 2-space JSON with arrays of plain values and positions on one line, so the
// file stays pleasant to edit by hand and diffs well.
func FormatGraph(g *Graph) string {
	text := jsonobj.MarshalIndent(g)
	text = strings.TrimRight(text, "\n")
	text = scalarArray.ReplaceAllStringFunc(text, func(whole string) string {
		inner := scalarArray.FindStringSubmatch(whole)[1]
		lines := strings.Split(inner, "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		return "[" + strings.Join(lines, " ") + "]"
	})
	text = positionObj.ReplaceAllString(text, `{ "x": $1, "y": $2 }`)
	return text + "\n"
}

var layoutHeight = map[Kind]float64{KindProxy: 400, KindServer: 560, KindDirect: 170, KindWarp: 190, KindRelay: 330, KindDeployHub: 200, KindExitHub: 200, KindSplit: 260, KindFrame: 0, KindSubscription: 520}

// Layout places the nodes in columns, left to right: proxies (in a grid when there are many), exits, servers, outputs.
func Layout(g *Graph) *Graph {
	var proxies []*Node
	for _, n := range g.Nodes {
		if n.Type == KindProxy {
			proxies = append(proxies, n)
		}
	}
	cols := (len(proxies) + 5) / 6
	cols = min(4, max(1, cols))
	const colWidth = 340.0
	base := float64(cols)*colWidth + 80
	xs := map[Kind]float64{KindProxy: 0, KindDeployHub: base, KindExitHub: base, KindDirect: base + 320, KindWarp: base + 320, KindRelay: base + 320, KindServer: base + 320 + 380, KindSplit: base + 320 + 380 + 380, KindFrame: 0, KindSubscription: base + 320 + 380 + 380 + 320}
	y := map[float64]float64{}
	proxyIndex := 0
	out := &Graph{Version: g.Version, Edges: g.Edges, Nodes: make([]*Node, 0, len(g.Nodes))}
	for _, n := range g.Nodes {
		height := layoutHeight[n.Type] + 36
		var column, x float64
		if n.Type == KindProxy {
			col := proxyIndex % cols
			proxyIndex++
			x = float64(col) * colWidth
			column = float64(col)
		} else {
			x = xs[n.Type]
			column = 100 + x // one running offset per output column
		}
		top := y[column]
		y[column] = top + height
		moved := *n
		moved.Position = Position{x, top}
		out.Nodes = append(out.Nodes, &moved)
	}
	return out
}
