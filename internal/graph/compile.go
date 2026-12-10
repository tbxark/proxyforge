package graph

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tbxark/proxyforge/internal/deploy"
	"github.com/tbxark/proxyforge/internal/issue"
	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// Deployment is everything needed to put one server's config in place.
type Deployment struct {
	// Server name as drawn on the canvas.
	Server string `json:"server"`
	SSH    string `json:"ssh"`
	// Sudo means run the remote scripts through `sudo -n`.
	Sudo    bool                  `json:"sudo,omitempty"`
	Targets []deploy.DeployTarget `json:"targets"`
	// Ports must be reachable from outside, as `8300/tcp`; the firewall is kept in step with this list.
	Ports []string `json:"ports"`
}

type GeneratedFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type ServerPorts struct {
	Server string   `json:"server"`
	Ports  []string `json:"ports"`
}

type RelayMemberCount struct {
	Server string `json:"server"`
	Nodes  int    `json:"nodes"`
}

type RelayInfo struct {
	NodeID  string             `json:"nodeId"`
	Members []RelayMemberCount `json:"members"`
}

// FileWrite says that a generated file is also written to disk: `Name` inside the directory `Dir` of a server or subscription
// (the directory as typed; the writer expands it). `Source` is the path of the file in CompileResult.Files.
type FileWrite struct {
	NodeID string `json:"nodeId"`
	Dir    string `json:"dir"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

type CompileResult struct {
	Issues []issue.Issue `json:"issues"`
	// Files is empty while there are errors: nothing is emitted from an invalid graph.
	Files []GeneratedFile `json:"files"`
	// Nodes is every node published by a subscription, e.g. for connectivity probing.
	Nodes       []ClientNode `json:"nodes"`
	Deployments []Deployment `json:"deployments"`
	// PublicPorts is what has to be open on each generated server, whether or not it can be deployed.
	PublicPorts []ServerPorts `json:"publicPorts"`
	// Relays says how many nodes each member server contributes to each exit group.
	Relays []RelayInfo `json:"relays"`
	// Hubs says what each deploy set and exit set carries.
	Hubs []HubInfo `json:"hubs"`
	// Splits previews each split node: the outputs (handles) and the client nodes that fall into each.
	Splits []SplitInfo `json:"splits"`
	// Writes lists the files to put on disk for output nodes that have a directory.
	Writes []FileWrite `json:"writes"`
	// Subscriptions is what each subscription node publishes, by group: the input of the client profile templates.
	Subscriptions []SubscriptionOutput `json:"-"`
}

// SubscriptionOutput is the nodes of one subscription node (before they are rendered in any client format).
type SubscriptionOutput struct {
	Group string
	Nodes []ClientNode
	Extra []ExtraNode
}

func (r *CompileResult) HasErrors() bool { return issue.HasErrors(r.Issues) }

// endpointName is the client node name of one port of a proxy.
func endpointName(proxy *DeployedProxy, endpoint *Endpoint) string {
	return NodeName(proxy.Server.Data.Name, proxy.Egress.Label(), proxy.Data, endpoint.Port)
}

func clientNode(proxy *DeployedProxy, endpoint *Endpoint) ClientNode {
	var mode string
	if proxy.Data.Protocol == "snell" {
		if m := snellMode(proxy.Data); m != "default" {
			mode = m
		}
	}
	var upMbps, downMbps int
	if proxy.Data.Protocol == "hysteria2" {
		if up, down, ok := hysteriaBandwidth(proxy.Data); ok {
			upMbps, downMbps = up, down
		}
	}
	return ClientNode{
		Name:       endpointName(proxy, endpoint),
		ServerName: proxy.Server.Data.Name,
		Weight:     NodeWeight(proxy.Server.Data, proxy.Data),
		Protocol:   proxy.Data.Protocol,
		Host:       endpoint.Host,
		Port:       endpoint.Port,
		SNI:        endpoint.SNI,
		Username:   proxy.Data.Username,
		Password:   proxy.Data.Password,
		UUID:       proxy.Data.UUID,
		Method:     proxy.Data.Method,
		SkipVerify: proxy.Server.Data.SkipVerify,
		TFO:        proxy.Data.Protocol != "hysteria2",
		Mode:       mode,
		UpMbps:     upMbps,
		DownMbps:   downMbps,
		IPVersion:  effectiveIPVersion(proxy.Data),
		BlockQuic:  effectiveBlockQuic(proxy.Data),
	}
}

// clientNodes is every client node of a proxy, one per port.
func clientNodes(proxy *DeployedProxy) []ClientNode {
	if IsLocal(proxy.Data.Protocol) {
		return nil
	}
	var nodes []ClientNode
	for _, endpoint := range proxy.Endpoints {
		nodes = append(nodes, clientNode(proxy, endpoint))
	}
	return nodes
}

// publishable says whether a proxy's client nodes can go into subscriptions.
func publishable(p *DeployedProxy) bool { return p.Data.Publish && !IsLocal(p.Data.Protocol) }

// clientFormat is one client config format: its id in the graph, the folder its files go in, the extension and the renderer.
type clientFormat struct {
	id, folder, ext string
	render          func([]ClientNode, []ExtraNode) (string, error)
}

// infallible adapts a renderer that cannot fail.
func infallible(render func([]ClientNode, []ExtraNode) string) func([]ClientNode, []ExtraNode) (string, error) {
	return func(nodes []ClientNode, extras []ExtraNode) (string, error) { return render(nodes, extras), nil }
}

var clientFormats = []clientFormat{
	{"singbox", "sing-box", "json", infallible(SingboxSubscription)},
	{"clash", "clash", "yaml", MihomoSubscription},
	{"surge", "surge", "conf", SurgeSubscription},
}

// formatProblem names the first node a client format cannot express, or "" when every node fits.
func formatProblem(format clientFormat, nodes []ClientNode) string {
	if format.id != "surge" {
		return ""
	}
	for _, n := range nodes {
		if n.Protocol == "shadowsocks" && !slices.Contains(surgeShadowsocksCiphers, n.Method) {
			return fmt.Sprintf("%s uses the cipher %s, which Surge does not support: pick another cipher, or take Surge out of the formats", n.Name, n.Method)
		}
	}
	return ""
}

var fileNameUnsafe = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)

// ProxyFileName is the base name of a proxy's client files: its own name, or its protocol and ports (`trojan-8400-9400`).
func ProxyFileName(node *Node) string {
	data := node.Proxy()
	if name := strings.Trim(fileNameUnsafe.ReplaceAllString(strings.TrimSpace(data.Name), "-"), "-."); name != "" {
		return name
	}
	return strings.Trim(fileNameUnsafe.ReplaceAllString(data.Protocol+" "+data.Ports, "-"), "-.")
}

// publicPortsOf lists every listener on 0.0.0.0, with the transports its protocol uses. Local (mixed / socks) inbounds are not exposed.
func publicPortsOf(proxies []*DeployedProxy) []string {
	ports := []string{}
	for _, proxy := range proxies {
		if IsLocal(proxy.Data.Protocol) {
			continue
		}
		for _, endpoint := range proxy.Endpoints {
			for _, transport := range TransportsOf(proxy.Data.Protocol) {
				p := fmt.Sprintf("%d/%s", endpoint.Port, transport)
				if !slices.Contains(ports, p) {
					ports = append(ports, p)
				}
			}
		}
	}
	number := func(s string) int { n, _ := strconv.Atoi(s[:strings.Index(s, "/")]); return n }
	sort.SliceStable(ports, func(i, j int) bool {
		if a, b := number(ports[i]), number(ports[j]); a != b {
			return a < b
		}
		return ports[i] < ports[j]
	})
	return ports
}

// Compile resolves the graph and renders every server config and client subscription.
func Compile(g *Graph) *CompileResult {
	r := Resolve(g)
	issues := append([]issue.Issue{}, r.Issues...)
	fail := func(nodeID, format string, args ...any) {
		issues = append(issues, issue.Issue{Level: "error", NodeID: nodeID, Message: fmt.Sprintf(format, args...)})
	}
	files := []GeneratedFile{}
	deployments := []Deployment{}
	publicPorts := []ServerPorts{}
	relays := []RelayInfo{}
	splits := []SplitInfo{}
	writes := []FileWrite{}

	for _, entry := range r.SplitSources {
		splits = append(splits, splitPreview(entry.Node, entry.Sources, r.DeploySets))
	}
	for _, entry := range r.RelayServers {
		counts := map[string]int{}
		for _, m := range RelayMembers(entry.Node.Relay().Protocols, entry.Servers, nil) {
			counts[m.Server.Data.Name]++
		}
		info := RelayInfo{NodeID: entry.Node.ID, Members: []RelayMemberCount{}}
		for _, s := range entry.Servers {
			info.Members = append(info.Members, RelayMemberCount{s.Data.Name, counts[s.Data.Name]})
		}
		relays = append(relays, info)
	}

	for _, server := range r.Servers {
		if !server.Generates || server.ID == "" {
			continue
		}
		config, errs := buildSingbox(server, r)
		for _, e := range errs {
			fail(e.NodeID, "%s", e.Message)
		}
		if config == nil {
			continue
		}
		var targets []deploy.DeployTarget
		content := jsonobj.MarshalIndent(config)
		source := fmt.Sprintf("server/%s/sing-box/config.json", server.ID)
		files = append(files, GeneratedFile{Path: source, Content: content})
		if server.Data.Dir != "" {
			writes = append(writes, FileWrite{NodeID: server.Node.ID, Dir: server.Data.Dir, Name: "config.json", Source: source})
		}
		targets = append(targets, deploy.DeployTarget{Label: "sing-box", RemotePath: server.Settings.ConfigPath, Container: server.Settings.Container, Content: content, Check: true, Version: "sing-box version"})
		ports := publicPortsOf(server.Proxies)
		publicPorts = append(publicPorts, ServerPorts{server.Data.Name, ports})
		if server.Data.SSH != "" {
			deployments = append(deployments, Deployment{Server: server.Data.Name, SSH: server.Data.SSH, Sudo: server.Data.Sudo, Ports: ports, Targets: targets})
		}
	}

	// ---- client subscriptions
	nodes := []ClientNode{}
	subscriptions := []SubscriptionOutput{}
	var clientFiles []GeneratedFile
	names := map[string]string{}
	seenNodes := map[string]bool{}
	track := func(name, owner, nodeID string) {
		if existing, ok := names[name]; ok && existing != owner {
			fail(nodeID, "Node name %q is used twice (%s and %s); client configs need unique names", name, existing, owner)
		}
		names[name] = owner
	}
	for _, sub := range g.Nodes {
		if sub.Type != KindSubscription {
			continue
		}
		data := sub.Subscription()
		var groupNodes []ClientNode
		sources := r.SubscriptionSources[sub.ID]
		for _, source := range sources {
			server := source.Server
			// A node reached through several wires (the server and a split) is still published once: each server is one source.
			published := 0
			for _, deployed := range server.Proxies {
				if !publishable(deployed) || !slices.Contains(data.Protocols, deployed.Data.Protocol) {
					continue
				}
				var included []*Endpoint
				for _, e := range deployed.Endpoints {
					if source.includes(deployed, e) {
						included = append(included, e)
					}
				}
				for _, e := range included {
					if e.Host == "" {
						fail(sub.ID, "%s: set a domain or an IP so clients know where to connect", server.Data.Name)
						break
					}
				}
				for _, e := range included {
					node := clientNode(deployed, e)
					track(node.Name, fmt.Sprintf("%s:%s:%s:%d", server.Data.Name, deployed.Data.Protocol, node.Host, node.Port), sub.ID)
					groupNodes = append(groupNodes, node)
					published++
				}
			}
			if published == 0 && len(server.Proxies) > 0 && source.All {
				issues = append(issues, issue.Issue{Level: "warning", NodeID: sub.ID, Message: fmt.Sprintf("%s has no nodes of the selected protocols to publish", server.Data.Name)})
			}
		}
		if len(groupNodes) == 0 && len(data.Extra) == 0 && len(sources) > 0 {
			issues = append(issues, issue.Issue{Level: "warning", NodeID: sub.ID, Message: "No node matches what is connected to this subscription (check what the split output it is wired to stands for)"})
		}
		for i, extra := range data.Extra {
			if strings.TrimSpace(extra.Name) == "" {
				fail(sub.ID, "An extra node in %q has no name", data.Group)
				continue
			}
			track(extra.Name, fmt.Sprintf("extra:%s:%d", sub.ID, i), sub.ID)
		}
		sortClientNodes(groupNodes)
		// The same node in two subscriptions is one outbound. A second copy makes the probe's sing-box config reject a duplicate tag.
		for _, node := range groupNodes {
			if seenNodes[node.Name] {
				continue
			}
			seenNodes[node.Name] = true
			nodes = append(nodes, node)
		}
		subscriptions = append(subscriptions, SubscriptionOutput{Group: data.Group, Nodes: groupNodes, Extra: data.Extra})
		for _, format := range clientFormats {
			if !slices.Contains(data.Formats, format.id) {
				continue
			}
			if problem := formatProblem(format, groupNodes); problem != "" {
				fail(sub.ID, "%s", problem)
			}
			source := fmt.Sprintf("client/%s/%s.%s", format.folder, data.Group, format.ext)
			content, err := format.render(groupNodes, data.Extra)
			if err != nil {
				fail(sub.ID, "%s", err)
				continue
			}
			clientFiles = append(clientFiles, GeneratedFile{Path: source, Content: content})
			if data.Dir != "" {
				writes = append(writes, FileWrite{NodeID: sub.ID, Dir: data.Dir, Name: data.Group + "." + format.ext, Source: source})
			}
		}
	}
	files = append(files, clientFiles...)

	// ---- per-proxy client files: the client nodes of one proxy (on every server it is deployed to), in the formats it asks for
	var proxyFiles []GeneratedFile
	proxyOwners := map[string]string{}
	for _, node := range g.Nodes {
		if node.Type != KindProxy {
			continue
		}
		data := node.Proxy()
		if len(data.Formats) == 0 || IsLocal(data.Protocol) {
			continue
		}
		name := ProxyFileName(node)
		if owner, ok := proxyOwners[name]; ok {
			fail(node.ID, "File name %q is used twice (%s and this proxy); give one of them another name", name, owner)
			continue
		}
		proxyOwners[name] = node.ID
		var proxyNodes []ClientNode
		for _, server := range r.Servers {
			for _, deployed := range server.Proxies {
				if deployed.Node.ID != node.ID || !publishable(deployed) {
					continue
				}
				for _, e := range deployed.Endpoints {
					if e.Host == "" {
						fail(node.ID, "%s: set a domain or an IP so clients know where to connect", server.Data.Name)
						break
					}
				}
				proxyNodes = append(proxyNodes, clientNodes(deployed)...)
			}
		}
		// Nothing deployed (or nothing published): there is no client config to write.
		if len(proxyNodes) == 0 {
			continue
		}
		sortClientNodes(proxyNodes)
		for _, format := range clientFormats {
			if !slices.Contains(data.Formats, format.id) {
				continue
			}
			if problem := formatProblem(format, proxyNodes); problem != "" {
				fail(node.ID, "%s", problem)
			}
			source := fmt.Sprintf("proxy/%s/%s.%s", format.folder, name, format.ext)
			content, err := format.render(proxyNodes, nil)
			if err != nil {
				fail(node.ID, "%s", err)
				continue
			}
			proxyFiles = append(proxyFiles, GeneratedFile{Path: source, Content: content})
			if data.Dir != "" {
				writes = append(writes, FileWrite{NodeID: node.ID, Dir: data.Dir, Name: name + "." + format.ext, Source: source})
			}
		}
	}
	files = append(files, proxyFiles...)

	if issue.HasErrors(issues) {
		return &CompileResult{Issues: issues, Files: []GeneratedFile{}, Nodes: []ClientNode{}, Deployments: []Deployment{}, PublicPorts: []ServerPorts{}, Relays: relays, Hubs: r.Hubs, Splits: splits, Writes: []FileWrite{}}
	}
	return &CompileResult{Issues: issues, Files: files, Nodes: nodes, Deployments: deployments, PublicPorts: publicPorts, Relays: relays, Hubs: r.Hubs, Splits: splits, Writes: writes, Subscriptions: subscriptions}
}
