package graph

import (
	"cmp"
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/tbxark/proxy/internal/issue"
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

// SubscriptionSource is one server feeding a subscription. All is true when the server is wired straight to it;
// otherwise only the client nodes that fall into one of the Picks (the outputs of a split) are published.
type SubscriptionSource struct {
	Server *ResolvedServer
	All    bool
	Picks  []Pick
}

// includes says whether the subscription takes one endpoint of a proxy.
func (s SubscriptionSource) includes(proxy *DeployedProxy, endpoint *Endpoint) bool {
	if s.All {
		return true
	}
	for _, pick := range s.Picks {
		if pick.matches(proxy, endpoint) {
			return true
		}
	}
	return false
}

type Resolved struct {
	Servers             []*ResolvedServer
	Issues              []issue.Issue
	RelayServers        []NodeServers
	SubscriptionSources map[string][]SubscriptionSource
	GroupServers        []NodeServers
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
// when the traffic leaves through a relay (the exit is left out when it is direct). It is the same everywhere (sing-box,
// Clash, Surge) and unique by construction: a server cannot run the same protocol twice on one port.
func NodeName(serverName, exit, protocol string, port int) string {
	if exit != "" {
		serverName += "-" + exit
	}
	return fmt.Sprintf("%s-%s-%d", serverName, title(protocol), port)
}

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

// connectionPoints are the handles each kind of node has (the web UI's HANDLE_TONES lists the same ones): a wire that
// names any other handle goes nowhere. The outputs of a split node depend on its mode (see splitKey).
var connectionPoints = map[Kind]struct{ in, out []string }{
	KindProxy:        {out: []string{"deploy", "egress"}},
	KindServer:       {in: []string{"in", "member"}, out: []string{"nodes"}},
	KindDirect:       {in: []string{"in"}},
	KindWarp:         {in: []string{"in"}},
	KindRelay:        {in: []string{"in"}, out: []string{"members"}},
	KindDeployHub:    {in: []string{"in"}, out: []string{"out"}},
	KindExitHub:      {in: []string{"in"}, out: []string{"out"}},
	KindSplit:        {in: []string{"in"}},
	KindSubscription: {in: []string{"in"}},
}

func hasConnectionPoint(node *Node, output bool, handle string) bool {
	if node.Type == KindSplit && output {
		_, ok := splitKey(node, handle)
		return ok
	}
	points := connectionPoints[node.Type]
	if !output {
		return slices.Contains(points.in, handle)
	}
	return slices.Contains(points.out, handle)
}

var validFormats = []string{"singbox", "clash", "surge"}

func canConnect(from *Node, sourceHandle string, to *Node, targetHandle string) bool {
	switch from.Type {
	case KindProxy:
		switch sourceHandle {
		case "deploy":
			return (to.Type == KindServer || to.Type == KindDeployHub) && targetHandle == "in"
		case "egress":
			return (to.Type == KindDirect || to.Type == KindWarp || to.Type == KindRelay || to.Type == KindExitHub) && targetHandle == "in"
		}
	case KindDeployHub:
		return sourceHandle == "out" && to.Type == KindServer && targetHandle == "in"
	case KindExitHub:
		return sourceHandle == "out" && (to.Type == KindDirect || to.Type == KindWarp || to.Type == KindRelay) && targetHandle == "in"
	case KindRelay:
		return sourceHandle == "members" && to.Type == KindServer && targetHandle == "member"
	case KindServer:
		return sourceHandle == "nodes" && (to.Type == KindSubscription || to.Type == KindSplit) && targetHandle == "in"
	case KindSplit:
		_, ok := splitKey(from, sourceHandle)
		return ok && to.Type == KindSubscription && targetHandle == "in"
	}
	return false
}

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

// Resolve turns the drawn graph into a plain per-server model: who runs what, on which ports, behind which exit.
func Resolve(g *Graph) *Resolved {
	r := &Resolved{SubscriptionSources: map[string][]SubscriptionSource{}}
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
	for _, node := range of(KindProxy) {
		data := node.Proxy()
		label := title(data.Protocol) + " node"
		if !slices.Contains(clientProtocols, data.Protocol) && !IsLocal(data.Protocol) {
			fail(node.ID, "Unknown protocol %q", data.Protocol)
			continue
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

		// A wire may go straight to its target or through a deploy set / exit set, which passes it on (see HubData).
		through := func(handle string, hub Kind) []Edge {
			var out []Edge
			for _, e := range edgesFrom(node.ID, handle) {
				if target := byID[e.Target]; target != nil && target.Type == hub {
					out = append(out, edgesFrom(target.ID, "out")...)
				} else {
					out = append(out, e)
				}
			}
			return out
		}
		distinct := func(list []Edge) []Edge {
			var out []Edge
			seen := map[string]int{}
			for _, e := range list {
				if i, ok := seen[e.Target]; ok {
					out[i] = e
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
			deployed := &DeployedProxy{Node: node, Data: data, Server: server, Egress: egress}
			// Hosts and listeners are filled in below, once every proxy of the server is known.
			for _, p := range ports {
				if IsPort(p) {
					deployed.Endpoints = append(deployed.Endpoints, &Endpoint{Port: p})
				}
			}
			server.Proxies = append(server.Proxies, deployed)
		}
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
		// The group points at the servers whose nodes make it up (its `members` output -> a server's `member` input).
		var members []*ResolvedServer
		for _, e := range edgesFrom(node.ID, "members") {
			if server := serverByNode[e.Target]; server != nil {
				members = append(members, server)
			}
		}
		r.RelayServers = append(r.RelayServers, NodeServers{node, members})
		data := node.Relay()
		if strings.TrimSpace(data.Name) == "" || !containerRe.MatchString(data.Name) {
			fail(node.ID, "Relay name %q must be a simple tag such as ucloud-out", data.Name)
		}
		if data.Name == "direct-out" || data.Name == "warp-out" {
			fail(node.ID, "%q is reserved", data.Name)
		}
		if data.Mode != "urltest" && data.Mode != "selector" {
			fail(node.ID, "Relay mode %q must be \"urltest\" or \"selector\"", data.Mode)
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
			warn(node.ID, "No node uses this relay as its exit")
		}
		if len(members) == 0 {
			if len(edgesFrom(node.ID, "members")) == 0 {
				fail(node.ID, "Connect the servers whose nodes make up this group")
			} else {
				fail(node.ID, "All member servers of this group are disabled")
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

	groupServers := map[string][]*ResolvedServer{}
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
		wired := map[*ResolvedServer]bool{}
		for _, e := range edgesTo(node.ID, "in") {
			if server := serverByNode[e.Source]; server != nil {
				wired[server] = true
			}
		}
		var servers []*ResolvedServer
		for _, s := range r.Servers {
			if wired[s] {
				servers = append(servers, s)
			}
		}
		groupServers[node.ID] = servers
		r.GroupServers = append(r.GroupServers, NodeServers{node, servers})
		if len(edgesTo(node.ID, "in")) == 0 {
			warn(node.ID, "Connect the servers whose nodes this group should split")
		} else if len(wired) == 0 {
			warn(node.ID, "All servers connected to this group are disabled")
		}
		used := false
		for _, e := range validEdges {
			if e.Source == node.ID {
				used = true
				break
			}
		}
		if !used {
			warn(node.ID, "Connect one of the exits to a subscription")
		}
	}

	groups := map[string]bool{}
	for _, node := range of(KindSubscription) {
		data := node.Subscription()
		if strings.ContainsAny(data.Dir, "\x00\r\n") {
			fail(node.ID, "The output directory contains invalid characters")
		}
		if !groupNameRe.MatchString(data.Group) {
			fail(node.ID, "Group name %q must start with a letter, digit or \"_\" and contain only letters, digits, \"_\", \"-\" and \".\"", data.Group)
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
		// A server wired directly contributes everything; through a split, only what falls into the wired output. Both can be mixed.
		type contribution struct {
			all   bool
			picks []Pick
		}
		contributions := map[*ResolvedServer]*contribution{}
		for _, e := range edgesTo(node.ID, "in") {
			source := byID[e.Source]
			if source == nil {
				continue
			}
			if source.Type == KindServer {
				if server := serverByNode[source.ID]; server != nil {
					contributions[server] = &contribution{all: true}
				}
			} else if source.Type == KindSplit {
				key, ok := splitKey(source, e.SourceHandle)
				if !ok {
					continue // reported above: the wire names an output the split does not have
				}
				for _, server := range groupServers[source.ID] {
					current := contributions[server]
					if current == nil {
						current = &contribution{}
						contributions[server] = current
					}
					if !current.all {
						current.picks = append(current.picks, Pick{Splitter: source.Split().splitter(), Key: key})
					}
				}
			}
		}
		// Keep canvas order so the output is stable regardless of the order the wires were drawn in.
		sources := []SubscriptionSource{}
		for _, server := range r.Servers {
			if c := contributions[server]; c != nil {
				sources = append(sources, SubscriptionSource{Server: server, All: c.all, Picks: c.picks})
			}
		}
		r.SubscriptionSources[node.ID] = sources
		wired := len(edgesTo(node.ID, "in"))
		if len(contributions) == 0 && len(data.Extra) == 0 {
			if wired == 0 {
				warn(node.ID, "Connect the servers (or a group) whose nodes this subscription should contain")
			} else {
				warn(node.ID, "All servers connected to this subscription are disabled")
			}
		}
	}
	return r
}
