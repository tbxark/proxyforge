package graph

import (
	"cmp"
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/tbxark/proxyforge/internal/issue"
)

// Egress is where a proxy's traffic leaves: "direct", or through a "warp" or "relay" node.
type Egress struct {
	Kind string
	Node *Node
}

// Key is `direct`, `warp:<node id>` or `relay:<node id>`; the outputs of a split node are `exit:` + this.
func (e Egress) Key() string {
	if e.Kind == "direct" {
		return "direct"
	}
	return e.Kind + ":" + e.Node.ID
}

type Listener struct {
	Tag       string
	Listen    string
	Port      int
	Transport string
}

// Endpoint is one port of a proxy on a server: what clients dial and which sing-box inbound serves it.
type Endpoint struct {
	Port int
	// Host is the name clients dial; SNI the TLS server name (empty for protocols without TLS).
	Host     string
	SNI      string
	Listener Listener
}

type DeployedProxy struct {
	Node      *Node
	Data      *ProxyData
	Server    *ResolvedServer
	Egress    Egress
	Endpoints []*Endpoint
	// Sets are the ids of the deploy sets this proxy reached this server through, nearest the proxy first. Empty when it
	// is wired to the server directly.
	Sets []string
}

type ServerSettings struct {
	Container, ConfigPath, CertPath, KeyPath string
}

type ResolvedServer struct {
	Node *Node
	Data *ServerData
	// ID is file-system friendly, e.g. "us".
	ID       string
	Settings ServerSettings
	// WildcardBase is `sg.example.com` for `*.sg.example.com`; HasWildcard says whether there is one.
	WildcardBase string
	HasWildcard  bool
	Proxies      []*DeployedProxy
	// Generates is true when the server's sing-box config is rendered (and can be deployed).
	Generates bool
}

// NodeServers lists the servers wired to a node (an exit group's members, or what a split divides).
type NodeServers struct {
	Node    *Node
	Servers []*ResolvedServer
}

// Route is a chain of split outputs, in the order they were wired: a node follows it when it falls into every one of them.
type Route []Pick

func (r Route) matches(proxy *DeployedProxy, endpoint *Endpoint) bool {
	return slices.IndexFunc(r, func(p Pick) bool { return !p.matches(proxy, endpoint) }) < 0
}

// Supply says which nodes of one server reach a node (a split or a subscription): all of them when the server is wired
// straight to it; otherwise the nodes that follow at least one of the Routes through splits.
type Supply struct {
	All    bool
	Routes []Route
}

// includes says whether one endpoint of a proxy reaches the node.
func (s Supply) includes(proxy *DeployedProxy, endpoint *Endpoint) bool {
	if s.All {
		return true
	}
	for _, route := range s.Routes {
		if route.matches(proxy, endpoint) {
			return true
		}
	}
	return false
}

// Source is one server feeding a split or a subscription, and which of its nodes get through.
type Source struct {
	Server *ResolvedServer
	Supply
}

// NodeSources lists what feeds a node (a split): its servers, and which of their nodes reach it.
type NodeSources struct {
	Node    *Node
	Sources []Source
}

// HubInfo says what a deploy set or an exit set carries: how many proxies are wired into it (through any chain of sets),
// and where it sends them: the servers it deploys to, or the exit it uses (empty: none, so direct).
type HubInfo struct {
	NodeID  string   `json:"nodeId"`
	Proxies int      `json:"proxies"`
	Targets []string `json:"targets"`
}

type Resolved struct {
	Servers             []*ResolvedServer
	Issues              []issue.Issue
	RelayServers        []NodeServers
	SubscriptionSources map[string][]Source
	SplitSources        []NodeSources
	// DeploySets are the deploy set nodes, in canvas order: the outputs of a split by set.
	DeploySets []*Node
	Hubs       []HubInfo
}

var (
	hostnameRe  = regexp.MustCompile(`(?i)^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	sshHostRe   = regexp.MustCompile(`^[A-Za-z0-9_][\w.@:-]*$`)
	containerRe = regexp.MustCompile(`^[A-Za-z0-9][\w.-]*$`)
	hostLabelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	groupNameRe = regexp.MustCompile(`^[A-Za-z0-9_][\w.-]*$`)
	placeholder = regexp.MustCompile(`\{(\w+)\}`)
)

var titles = map[string]string{"trojan": "Trojan", "hysteria2": "Hysteria2", "anytls": "AnyTLS", "snell": "Snell", "vless": "VLESS", "vmess": "VMess", "shadowsocks": "Shadowsocks", "tuic": "TUIC", "mixed": "Mixed", "socks": "SOCKS5"}

func title(protocol string) string {
	if t, ok := titles[protocol]; ok {
		return t
	}
	return protocol
}

// TransportsOf lists what a protocol listens on.
func TransportsOf(protocol string) []string {
	switch protocol {
	case "hysteria2", "tuic":
		return []string{"udp"}
	case "snell", "shadowsocks", "mixed", "socks":
		return []string{"tcp", "udp"}
	}
	return []string{"tcp"}
}

// Label names the exit a proxy's traffic leaves through: the relay's name, `WARP`, or "" for direct.
func (e Egress) Label() string {
	switch e.Kind {
	case "relay":
		return e.Node.Relay().Name
	case "warp":
		return "WARP"
	}
	return ""
}

// NodeName is the name of a client node: `服务器-出口-协议-端口`, e.g. `SG-Trojan-8400`, or `SG-ucloud-out-Trojan-8400`
// when the traffic leaves through a relay (the exit is left out when it is direct). The protocol part is the proxy's own
// label when it has one. It is the same everywhere (sing-box, Clash, Surge) and unique unless labels collide: a server
// cannot run the same protocol twice on one port (a clash is reported when the subscriptions are built).
func NodeName(serverName, exit string, data *ProxyData, port int) string {
	if exit != "" {
		serverName += "-" + exit
	}
	return fmt.Sprintf("%s-%s-%d", serverName, cmp.Or(strings.TrimSpace(data.Label), title(data.Protocol)), port)
}

// NodeWeight is the sort weight of a client node: its server's weight plus its proxy's.
func NodeWeight(server *ServerData, proxy *ProxyData) int { return server.Weight + proxy.Weight }

// HostName turns the rule `{port}` on `sg.example.com` into `8400.sg.example.com`.
func HostName(rule, base, protocol string, port int) string {
	label := Slug(placeholder.ReplaceAllStringFunc(rule, func(whole string) string {
		switch placeholder.FindStringSubmatch(whole)[1] {
		case "port":
			return fmt.Sprint(port)
		case "protocol":
			return protocol
		}
		return whole
	}))
	return label + "." + base
}

// IsLocal reports whether the protocol is a local entry (SOCKS5, or SOCKS5 + HTTP): it listens on 127.0.0.1 for programs
// on the server itself, so it needs no firewall port and has no client node.
func IsLocal(protocol string) bool { return protocol == "mixed" || protocol == "socks" }

func isTLS(protocol string) bool {
	return slices.Contains([]string{"trojan", "hysteria2", "anytls", "vless", "vmess", "tuic"}, protocol)
}

var validFormats = []string{"singbox", "clash", "surge"}

func validHostRule(rule, base string) bool {
	for _, m := range placeholder.FindAllStringSubmatch(rule, -1) {
		if m[1] != "port" && m[1] != "protocol" {
			return false
		}
	}
	if strings.ContainsAny(placeholder.ReplaceAllString(rule, ""), "{}") {
		return false
	}
	first := strings.Split(HostName(rule, base, "shadowsocks", 65535), ".")[0]
	return hostLabelRe.MatchString(first) && len(first) <= 63
}

// reach is a wire that ends at a target after passing through zero or more sets (their node ids).
type reach struct {
	Edge
	Via []string
}

// Resolve turns the drawn graph into a plain per-server model: who runs what, on which ports, behind which exit.
func Resolve(g *Graph) *Resolved {
	r := &Resolved{SubscriptionSources: map[string][]Source{}, Hubs: []HubInfo{}}
	report := func(level, nodeID, format string, args ...any) {
		r.Issues = append(r.Issues, issue.Issue{Level: level, NodeID: nodeID, Message: fmt.Sprintf(format, args...)})
	}
	fail := func(nodeID, format string, args ...any) { report("error", nodeID, format, args...) }
	warn := func(nodeID, format string, args ...any) { report("warning", nodeID, format, args...) }

	byID := map[string]*Node{}
	for _, n := range g.Nodes {
		byID[n.ID] = n
	}
	// A hand-edited file can name a connection point that does not exist or join incompatible nodes; such a wire is ignored, so say so.
	var validEdges []Edge
	for _, e := range g.Edges {
		from, to := byID[e.Source], byID[e.Target]
		if from == nil || to == nil {
			warn("", "A wire joins %q and %q, and one of them does not exist; it is ignored", e.Source, e.Target)
			continue
		}
		badHandle := false
		if !hasConnectionPoint(from, true, e.SourceHandle) {
			warn(from.ID, "A wire leaves this %s from %q, which is not one of its outputs; it is ignored", from.Type, e.SourceHandle)
			badHandle = true
		}
		if !hasConnectionPoint(to, false, e.TargetHandle) {
			warn(to.ID, "A wire enters this %s at %q, which is not one of its inputs; it is ignored", to.Type, e.TargetHandle)
			badHandle = true
		}
		if badHandle {
			continue
		}
		if !canConnect(from, e.SourceHandle, to, e.TargetHandle) {
			warn(from.ID, "A wire connects %s (%s) to %s (%s), which cannot be connected; it is ignored", from.Type, e.SourceHandle, to.Type, e.TargetHandle)
			continue
		}
		validEdges = append(validEdges, e)
	}
	// Deploy sets, exit sets and splits chain without limit, so they could be wired into a circle: such wires carry
	// nothing and are dropped, after saying so.
	if loops := loopNodes(validEdges); len(loops) > 0 {
		for _, n := range g.Nodes {
			if loops[n.ID] {
				fail(n.ID, "This %s is wired back into itself through a chain of wires; remove one wire of the loop", n.Type)
			}
		}
		validEdges = slices.DeleteFunc(validEdges, func(e Edge) bool { return loops[e.Source] && loops[e.Target] })
	}
	edgesFrom := func(id, handle string) []Edge {
		var out []Edge
		for _, e := range validEdges {
			if e.Source == id && e.SourceHandle == handle {
				out = append(out, e)
			}
		}
		return out
	}
	edgesTo := func(id, handle string) []Edge {
		var out []Edge
		for _, e := range validEdges {
			if e.Target == id && e.TargetHandle == handle {
				out = append(out, e)
			}
		}
		return out
	}
	of := func(kind Kind) []*Node {
		var out []*Node
		for _, n := range g.Nodes {
			if n.Type == kind {
				out = append(out, n)
			}
		}
		return out
	}

	// ---- servers
	serverByNode := map[string]*ResolvedServer{}
	seenServers := map[string]bool{}
	for _, node := range of(KindServer) {
		data := node.Server()
		// A paused server is left out entirely (its settings are kept in the graph): no validation, no ports, no output.
		if !data.Enabled {
			continue
		}
		settings := ServerSettings{
			Container:  cmp.Or(data.SingboxContainer, DefaultContainer),
			ConfigPath: cmp.Or(data.SingboxPath, DefaultConfig),
			CertPath:   cmp.Or(data.CertPath, DefaultCert),
			KeyPath:    cmp.Or(data.KeyPath, DefaultKey),
		}
		wildcard, hasWildcard := "", false
		if strings.HasPrefix(data.Domain, "*.") {
			wildcard, hasWildcard = strings.ToLower(data.Domain[2:]), true
		}
		id := Slug(data.Name)
		if strings.TrimSpace(data.Name) == "" {
			fail(node.ID, "Server needs a name")
		} else if id == "" {
			fail(node.ID, "Server name %q needs at least one ASCII letter or digit", data.Name)
		} else if seenServers[id] {
			fail(node.ID, "Another server is also named %q", data.Name)
		}
		seenServers[id] = true
		if data.IP == "" && data.Domain == "" {
			fail(node.ID, "Set an IP or a domain")
		}
		if data.IP != "" {
			if _, err := netip.ParseAddr(data.IP); err != nil {
				fail(node.ID, "%q is not a valid IP address", data.IP)
			}
		}
		if hasWildcard && !hostnameRe.MatchString(wildcard) {
			fail(node.ID, "%q is not a valid wildcard domain (expected *.example.com)", data.Domain)
		}
		if !hasWildcard && data.Domain != "" && !hostnameRe.MatchString(data.Domain) {
			fail(node.ID, "%q is not a valid domain", data.Domain)
		}
		if data.SSH != "" && !sshHostRe.MatchString(data.SSH) {
			fail(node.ID, "%q is not a valid ssh host alias", data.SSH)
		}
		if !containerRe.MatchString(settings.Container) {
			fail(node.ID, "Invalid container name %q", settings.Container)
		}
		for _, p := range []struct{ key, value string }{{"singboxPath", settings.ConfigPath}, {"certPath", settings.CertPath}, {"keyPath", settings.KeyPath}} {
			if !strings.HasPrefix(p.value, "/") || strings.ContainsAny(p.value, "\x00\r\n") {
				fail(node.ID, "%s must be an absolute path", p.key)
			} else if strings.HasSuffix(p.value, "/") {
				fail(node.ID, "%s must be a file path, not a directory", p.key)
			}
		}
		if strings.ContainsAny(data.Dir, "\x00\r\n") {
			fail(node.ID, "The output directory contains invalid characters")
		}
		server := &ResolvedServer{Node: node, Data: data, ID: id, Settings: settings, WildcardBase: wildcard, HasWildcard: hasWildcard, Generates: data.Generate}
		r.Servers = append(r.Servers, server)
		serverByNode[node.ID] = server
	}

	// ---- proxies
	hubProxies := map[string]map[string]bool{} // set node id -> the proxies wired into it, directly or through other sets
	for _, node := range of(KindProxy) {
		data := node.Proxy()
		label := title(data.Protocol) + " node"
		if !slices.Contains(clientProtocols, data.Protocol) && !IsLocal(data.Protocol) {
			fail(node.ID, "Unknown protocol %q", data.Protocol)
			continue
		}
		if strings.ContainsAny(data.Label, "\x00\r\n") {
			fail(node.ID, "%s: the node name contains invalid characters", label)
		}
		if strings.ContainsAny(data.Dir, "\x00\r\n") {
			fail(node.ID, "%s: the output directory contains invalid characters", label)
		}
		for _, f := range data.Formats {
			if !slices.Contains(validFormats, f) {
				fail(node.ID, "%s: unknown output format %q", label, f)
			}
		}
		ports := ParsePorts(data.Ports)
		var firstBad *int
		unique := map[int]bool{}
		for i, p := range ports {
			if !IsPort(p) && firstBad == nil {
				firstBad = &ports[i]
			}
			unique[p] = true
		}
		switch {
		case len(ports) == 0:
			fail(node.ID, "%s: set at least one port", label)
		case firstBad != nil:
			fail(node.ID, "%s: invalid port \"%s\" in \"%s\"", label, portText(*firstBad), data.Ports)
		case len(unique) != len(ports):
			fail(node.ID, "%s: duplicate ports in \"%s\"", label, data.Ports)
		}
		if IsLocal(data.Protocol) {
			// Authentication is optional, but a half-set login would silently not be applied.
			if (data.Username == "") != (data.Password == "") {
				fail(node.ID, "%s: set both username and password, or neither", label)
			}
		} else {
			if usesUUID(data.Protocol) && !uuidPattern.MatchString(data.UUID) {
				fail(node.ID, "%s: the UUID must look like 123e4567-e89b-42d3-a456-426614174000 (the button next to it makes one)", label)
			}
			if takesPassword(data.Protocol) && data.Password == "" {
				what := "password"
				if data.Protocol == "snell" {
					what = "PSK"
				}
				fail(node.ID, "%s: %s is required", label, what)
			}
			if data.IPVersion != "" && !slices.Contains(surgeIPVersions, data.IPVersion) {
				fail(node.ID, "%s: ipVersion must be one of %s", label, strings.Join(surgeIPVersions, ", "))
			}
			if data.BlockQuic != "" && !slices.Contains(surgeBlockQuics, data.BlockQuic) {
				fail(node.ID, "%s: blockQuic must be one of %s", label, strings.Join(surgeBlockQuics, ", "))
			}
		}
		// Snell v6 requires a PSK of 12 to 255 bytes and optional pacing mode.
		if data.Protocol == "snell" {
			if data.Password != "" && (len(data.Password) < 12 || len(data.Password) > 255) {
				fail(node.ID, "%s: the PSK must be 12 to 255 bytes", label)
			}
			if raw, ok := data.Options.Get("mode"); ok {
				mode, isStr := raw.(string)
				if !isStr || (mode != "" && !slices.Contains(snellModes, mode)) {
					fail(node.ID, "%s: mode must be one of %s", label, strings.Join(snellModes, ", "))
				}
			}
		}
		if data.Protocol == "hysteria2" {
			if _, _, ok := hysteriaBandwidth(data); !ok {
				fail(node.ID, "%s: set both up and down bandwidth as positive integers, or both 0 for BBR", label)
			}
		}
		if data.Protocol == "shadowsocks" {
			if _, ok := shadowsocksKeyLength[data.Method]; !ok {
				fail(node.ID, "%s: pick a cipher (%s)", label, strings.Join(shadowsocksMethods, ", "))
			} else if msg := shadowsocksKeyError(data.Method, data.Password); msg != "" && data.Password != "" {
				fail(node.ID, "%s: %s", label, msg)
			}
		}

		// A wire may go straight to its target or through any number of deploy sets / exit sets, which pass it on (see HubData).
		// Each result also says which sets it went through.
		through := func(handle string, hub Kind) []reach {
			var out []reach
			var walk func(edges []Edge, via []string)
			walk = func(edges []Edge, via []string) {
				for _, e := range edges {
					if target := byID[e.Target]; target != nil && target.Type == hub {
						if hubProxies[target.ID] == nil {
							hubProxies[target.ID] = map[string]bool{}
						}
						hubProxies[target.ID][node.ID] = true
						walk(edgesFrom(target.ID, "out"), append(slices.Clone(via), target.ID))
					} else {
						out = append(out, reach{e, via})
					}
				}
			}
			walk(edgesFrom(node.ID, handle), nil)
			return out
		}
		// distinct keeps one wire per target; the sets of all the wires that led to it are joined.
		distinct := func(list []reach) []reach {
			var out []reach
			seen := map[string]int{}
			for _, e := range list {
				if i, ok := seen[e.Target]; ok {
					out[i].Edge = e.Edge
					for _, id := range e.Via {
						if !slices.Contains(out[i].Via, id) {
							out[i].Via = append(out[i].Via, id)
						}
					}
				} else {
					seen[e.Target] = len(out)
					out = append(out, e)
				}
			}
			return out
		}
		egressEdges := distinct(through("egress", KindExitHub))
		if len(egressEdges) > 1 {
			fail(node.ID, "%s: connect at most one exit", label)
		}
		egress := Egress{Kind: "direct"}
		if len(egressEdges) > 0 {
			// Wired to a direct-exit node is the same as no exit at all: traffic leaves the server itself.
			if exit := byID[egressEdges[0].Target]; exit != nil && (exit.Type == KindWarp || exit.Type == KindRelay) {
				egress = Egress{Kind: string(exit.Type), Node: exit}
			}
		}

		deployEdges := distinct(through("deploy", KindDeployHub))
		if len(deployEdges) == 0 {
			warn(node.ID, "%s is not deployed to any server", label)
		}
		for _, edge := range deployEdges {
			server := serverByNode[edge.Target]
			if server == nil {
				continue
			}
			deployed := &DeployedProxy{Node: node, Data: data, Server: server, Egress: egress, Sets: slices.Clone(edge.Via)}
			// Hosts and listeners are filled in below, once every proxy of the server is known.
			for _, p := range ports {
				if IsPort(p) {
					deployed.Endpoints = append(deployed.Endpoints, &Endpoint{Port: p})
				}
			}
			server.Proxies = append(server.Proxies, deployed)
		}
	}

	// ---- what each deploy set and exit set carries
	r.DeploySets = of(KindDeployHub)
	for _, node := range g.Nodes {
		if node.Type != KindDeployHub && node.Type != KindExitHub {
			continue
		}
		info := HubInfo{NodeID: node.ID, Proxies: len(hubProxies[node.ID]), Targets: []string{}}
		seen := map[string]bool{}
		var walk func(id string)
		walk = func(id string) {
			for _, e := range edgesFrom(id, "out") {
				target := byID[e.Target]
				if target.Type == node.Type {
					walk(target.ID)
					continue
				}
				if seen[target.ID] {
					continue
				}
				seen[target.ID] = true
				switch target.Type {
				case KindServer: // a paused server is not deployed to
					if server := serverByNode[target.ID]; server != nil {
						info.Targets = append(info.Targets, server.Data.Name)
					}
				case KindDirect:
					info.Targets = append(info.Targets, "Direct")
				case KindWarp:
					info.Targets = append(info.Targets, "WARP")
				case KindRelay:
					info.Targets = append(info.Targets, target.Relay().Name)
				}
			}
		}
		walk(node.ID)
		r.Hubs = append(r.Hubs, info)
	}

	// ---- host names, listeners, port conflicts
	for _, server := range r.Servers {
		claims := map[string]string{}
		claim := func(transport string, port int, owner, nodeID string) {
			key := fmt.Sprintf("%s:%d", transport, port)
			if existing, ok := claims[key]; ok {
				name := server.Data.Name
				if name == "" {
					name = "server"
				}
				fail(nodeID, "%s: %s port %d is used by both %s and %s", name, strings.ToUpper(transport), port, existing, owner)
			} else {
				claims[key] = owner
			}
		}
		rule := server.Data.HostRule
		if rule == "" {
			rule = "{port}"
		}
		if server.HasWildcard && !validHostRule(rule, server.WildcardBase) {
			fail(server.Node.ID, "Host rule %q does not give a valid host name (use e.g. {port} or {protocol}-{port})", rule)
		}
		tags := map[string]bool{}
		for _, proxy := range server.Proxies {
			owner := fmt.Sprintf("%s (%s)", title(proxy.Data.Protocol), proxy.Data.Ports)
			stem := Slug(proxy.Data.Protocol + "-" + server.Data.Name)
			for _, endpoint := range proxy.Endpoints {
				// Wildcard domains name every port; the certificate is self-signed, so the name only has to resolve.
				if server.HasWildcard {
					endpoint.Host = HostName(rule, server.WildcardBase, proxy.Data.Protocol, endpoint.Port)
				} else if server.Data.Domain != "" {
					endpoint.Host = server.Data.Domain
				} else {
					endpoint.Host = server.Data.IP
				}
				if isTLS(proxy.Data.Protocol) {
					endpoint.SNI = endpoint.Host
				}
				for _, transport := range TransportsOf(proxy.Data.Protocol) {
					claim(transport, endpoint.Port, owner, proxy.Node.ID)
				}
				listen := "0.0.0.0"
				if IsLocal(proxy.Data.Protocol) {
					listen = "127.0.0.1"
				}
				endpoint.Listener = Listener{Tag: fmt.Sprintf("%s-%d", stem, endpoint.Port), Listen: listen, Port: endpoint.Port, Transport: TransportsOf(proxy.Data.Protocol)[0]}
				if tags[endpoint.Listener.Tag] {
					fail(proxy.Node.ID, "%s: two inbounds would be tagged %q; give the nodes different names", server.Data.Name, endpoint.Listener.Tag)
				}
				tags[endpoint.Listener.Tag] = true
			}
		}
	}

	for _, node := range of(KindDeployHub) {
		if len(edgesTo(node.ID, "in")) == 0 {
			warn(node.ID, "Connect proxies to this deploy set")
		} else if len(edgesFrom(node.ID, "out")) == 0 {
			warn(node.ID, "The proxies in this deploy set are not connected to a server")
		}
	}
	for _, node := range of(KindExitHub) {
		if len(edgesTo(node.ID, "in")) == 0 {
			warn(node.ID, "Connect proxies to this exit set")
		}
		// An unconnected output is valid: it means "direct", so there is nothing to warn about.
		if len(edgesFrom(node.ID, "out")) > 1 {
			fail(node.ID, "An exit set can use only one exit; connect just one")
		}
	}

	// ---- relays and subscriptions
	for _, node := range of(KindRelay) {
		// The exit group points at the servers whose nodes make it up (its `members` output -> a server's `member` input).
		var members []*ResolvedServer
		for _, e := range edgesFrom(node.ID, "members") {
			if server := serverByNode[e.Target]; server != nil {
				members = append(members, server)
			}
		}
		r.RelayServers = append(r.RelayServers, NodeServers{node, members})
		data := node.Relay()
		if strings.TrimSpace(data.Name) == "" || !containerRe.MatchString(data.Name) {
			fail(node.ID, "Exit group name %q must be a simple tag such as ucloud-out", data.Name)
		}
		if data.Name == "direct-out" || data.Name == "warp-out" {
			fail(node.ID, "%q is reserved", data.Name)
		}
		if data.Mode != "urltest" && data.Mode != "selector" {
			fail(node.ID, "Exit group mode %q must be \"urltest\" or \"selector\"", data.Mode)
		}
		if len(data.Protocols) == 0 {
			fail(node.ID, "Pick at least one protocol")
		} else {
			for _, p := range data.Protocols {
				if !slices.Contains(clientProtocols, p) {
					fail(node.ID, "Unknown protocol %q", p)
				}
			}
		}
		if len(edgesTo(node.ID, "in")) == 0 {
			warn(node.ID, "No node uses this exit group as its exit")
		}
		if len(members) == 0 {
			if len(edgesFrom(node.ID, "members")) == 0 {
				fail(node.ID, "Connect the servers whose nodes make up this exit group")
			} else {
				fail(node.ID, "All member servers of this exit group are disabled")
			}
		}
	}
	for _, node := range of(KindDirect) {
		if len(edgesTo(node.ID, "in")) == 0 {
			warn(node.ID, "No node uses this exit")
		}
	}
	for _, node := range of(KindWarp) {
		data := node.Warp()
		if data.Host == "" || !IsPort(data.Port) {
			fail(node.ID, "WARP needs a valid host and port")
		}
		if len(edgesTo(node.ID, "in")) == 0 {
			warn(node.ID, "No node uses WARP as its exit")
		}
	}

	// What reaches a node's input, per server: a server wired straight in gives all its nodes; a split gives the nodes
	// that fall into the output that was wired, out of whatever reaches that split in turn. Splits chain without limit,
	// and loops were dropped above, so this ends.
	feeds := map[string][]Source{}
	var feedOf func(id string) []Source
	feedOf = func(id string) []Source {
		if sources, ok := feeds[id]; ok {
			return sources
		}
		supplies := map[*ResolvedServer]*Supply{}
		supply := func(server *ResolvedServer) *Supply {
			if supplies[server] == nil {
				supplies[server] = &Supply{}
			}
			return supplies[server]
		}
		for _, e := range edgesTo(id, "in") {
			source := byID[e.Source]
			switch source.Type {
			case KindServer:
				if server := serverByNode[source.ID]; server != nil {
					*supply(server) = Supply{All: true}
				}
			case KindSplit:
				key, ok := splitKey(source, e.SourceHandle)
				if !ok {
					continue // reported above: the wire names an output the split does not have
				}
				step := Pick{Splitter: source.Split().splitter(), Key: key}
				for _, upstream := range feedOf(source.ID) {
					current := supply(upstream.Server)
					if current.All {
						continue
					}
					if upstream.All {
						current.Routes = append(current.Routes, Route{step})
						continue
					}
					for _, route := range upstream.Routes {
						current.Routes = append(current.Routes, append(slices.Clone(route), step))
					}
				}
			}
		}
		// Keep canvas order so the output is stable regardless of the order the wires were drawn in.
		sources := []Source{}
		for _, server := range r.Servers {
			if s := supplies[server]; s != nil {
				sources = append(sources, Source{Server: server, Supply: *s})
			}
		}
		feeds[id] = sources
		return sources
	}

	for _, node := range of(KindSplit) {
		splitter := node.Split().splitter()
		if !slices.Contains(splitModes, splitter.Mode) {
			fail(node.ID, "Unknown split mode %q", splitter.Mode)
		}
		if isRuleMode(splitter.Mode) {
			seen := map[string]bool{}
			for _, rule := range splitter.Rules {
				_, badPattern := path.Match(rule, "")
				_, _, validPort := parsePortRule(rule)
				switch {
				case splitter.Mode == SplitPort && !validPort:
					fail(node.ID, "%q is not a port or a port range (e.g. 443 or 8000-8999)", rule)
				case splitter.Mode == SplitName && (rule == "" || badPattern != nil):
					fail(node.ID, "%q is not a name pattern (use * and ?, e.g. HK-*)", rule)
				case seen[rule]:
					fail(node.ID, "Rule %q is listed twice", rule)
				}
				seen[rule] = true
			}
			if len(splitter.Rules) == 0 {
				warn(node.ID, "Add a rule: until then every node goes to Other")
			}
		}
		sources := feedOf(node.ID)
		r.SplitSources = append(r.SplitSources, NodeSources{node, sources})
		if len(edgesTo(node.ID, "in")) == 0 {
			warn(node.ID, "Connect the servers whose nodes this split should divide")
		} else if len(sources) == 0 {
			warn(node.ID, "All servers connected to this split are disabled")
		}
		used := false
		for _, e := range validEdges {
			if e.Source == node.ID {
				used = true
				break
			}
		}
		if !used {
			warn(node.ID, "Connect one of its outputs to a subscription")
		}
	}

	groups := map[string]bool{}
	for _, node := range of(KindSubscription) {
		data := node.Subscription()
		if strings.ContainsAny(data.Dir, "\x00\r\n") {
			fail(node.ID, "The output directory contains invalid characters")
		}
		if !groupNameRe.MatchString(data.Group) {
			fail(node.ID, "File name %q must start with a letter, digit or \"_\" and contain only letters, digits, \"_\", \"-\" and \".\"", data.Group)
		}
		if groups[data.Group] {
			fail(node.ID, "Another subscription is also named %q", data.Group)
		}
		groups[data.Group] = true
		if len(data.Formats) == 0 {
			fail(node.ID, "Pick at least one output format")
		} else {
			for _, f := range data.Formats {
				if !slices.Contains(validFormats, f) {
					fail(node.ID, "Unknown output format %q", f)
				}
			}
		}
		if len(data.Protocols) == 0 {
			fail(node.ID, "Pick at least one protocol")
		} else {
			for _, p := range data.Protocols {
				if !slices.Contains(clientProtocols, p) {
					fail(node.ID, "Unknown protocol %q", p)
				}
			}
		}
		// A server wired directly contributes everything; through splits, only what falls into the wired outputs. Both can be mixed.
		sources := feedOf(node.ID)
		r.SubscriptionSources[node.ID] = sources
		wired := len(edgesTo(node.ID, "in"))
		if len(sources) == 0 && len(data.Extra) == 0 {
			if wired == 0 {
				warn(node.ID, "Connect the servers (or a split) whose nodes this subscription should contain")
			} else {
				warn(node.ID, "All servers connected to this subscription are disabled")
			}
		}
	}
	return r
}
