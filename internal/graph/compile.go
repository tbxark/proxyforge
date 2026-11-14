package graph

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tbxark/proxy/internal/deploy"
	"github.com/tbxark/proxy/internal/issue"
	"github.com/tbxark/proxy/internal/jsonobj"
)

// Deployment is everything needed to put one server's config in place.
type Deployment struct {
	// Server name as drawn on the canvas.
	Server  string                `json:"server"`
	SSH     string                `json:"ssh"`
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

type ExitCount struct {
	Key   string `json:"key"`
	Nodes int    `json:"nodes"`
}

type SplitInfo struct {
	NodeID string      `json:"nodeId"`
	Exits  []ExitCount `json:"exits"`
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
	// Groups says how many nodes use each exit of each split node (key as in the node's `exit:<key>` outputs).
	Groups []SplitInfo `json:"groups"`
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

func clientNodes(proxy *DeployedProxy) []ClientNode {
	if IsLocal(proxy.Data.Protocol) {
		return nil
	}
	var nodes []ClientNode
	for _, endpoint := range proxy.Endpoints {
		nodes = append(nodes, ClientNode{
			Name:       NodeName(proxy.Server.Data.Name, proxy.Egress.Label(), proxy.Data.Protocol, endpoint.Port),
			ServerName: proxy.Server.Data.Name,
			Weight:     proxy.Server.Data.Weight,
			Protocol:   proxy.Data.Protocol,
			Host:       endpoint.Host,
			Port:       endpoint.Port,
			SNI:        endpoint.SNI,
			Username:   proxy.Data.Username,
			Password:   proxy.Data.Password,
			SkipVerify: proxy.Server.Data.SkipVerify,
			TFO:        proxy.Data.Protocol != "hysteria2",
		})
	}
	return nodes
}

// clientFormat is one client config format: its id in the graph, the folder its files go in, the extension and the renderer.
type clientFormat struct {
	id, folder, ext string
	render          func([]ClientNode, []ExtraNode) string
}

var clientFormats = []clientFormat{
	{"singbox", "sing-box", "json", SingboxSubscription},
	{"clash", "clash", "yaml", ClashSubscription},
	{"surge", "surge", "conf", SurgeSubscription},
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

// counter counts in the order keys first appear.
type counter struct {
	keys   []string
	counts map[string]int
}

func newCounter() *counter { return &counter{counts: map[string]int{}} }
func (c *counter) add(key string, n int) {
	if _, ok := c.counts[key]; !ok {
		c.keys = append(c.keys, key)
	}
	c.counts[key] += n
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
	groups := []SplitInfo{}
	writes := []FileWrite{}
	publishable := func(p *DeployedProxy) bool { return p.Data.Publish && !IsLocal(p.Data.Protocol) }

	for _, entry := range r.GroupServers {
		counts := newCounter()
		for _, server := range entry.Servers {
			for _, proxy := range server.Proxies {
				if publishable(proxy) {
					counts.add(proxy.Egress.Key(), len(proxy.Endpoints))
				}
			}
		}
		info := SplitInfo{NodeID: entry.Node.ID, Exits: []ExitCount{}}
		for _, key := range counts.keys {
			info.Exits = append(info.Exits, ExitCount{key, counts.counts[key]})
		}
		groups = append(groups, info)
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
			deployments = append(deployments, Deployment{Server: server.Data.Name, SSH: server.Data.SSH, Ports: ports, Targets: targets})
		}
	}

	// ---- client subscriptions
	nodes := []ClientNode{}
	subscriptions := []SubscriptionOutput{}
	var clientFiles []GeneratedFile
	names := map[string]string{}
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
			// A node reached through several wires (the server and a group) is still published once.
			var published []*DeployedProxy
			for _, p := range server.Proxies {
				if publishable(p) && slices.Contains(data.Protocols, p.Data.Protocol) && (source.Exits == nil || source.Exits[p.Egress.Key()]) {
					published = append(published, p)
				}
			}
			if len(published) == 0 && len(server.Proxies) > 0 && source.Exits == nil {
				issues = append(issues, issue.Issue{Level: "warning", NodeID: sub.ID, Message: fmt.Sprintf("%s has no nodes of the selected protocols to publish", server.Data.Name)})
			}
			for _, deployed := range published {
				for _, e := range deployed.Endpoints {
					if e.Host == "" {
						fail(sub.ID, "%s: set a domain or an IP so clients know where to connect", server.Data.Name)
						break
					}
				}
				for _, node := range clientNodes(deployed) {
					track(node.Name, fmt.Sprintf("%s:%s:%s:%d", server.Data.Name, deployed.Data.Protocol, node.Host, node.Port), sub.ID)
					groupNodes = append(groupNodes, node)
				}
			}
		}
		if len(groupNodes) == 0 && len(data.Extra) == 0 && len(sources) > 0 {
			issues = append(issues, issue.Issue{Level: "warning", NodeID: sub.ID, Message: "No node matches what is connected to this subscription (check the exit the group output stands for)"})
		}
		for _, extra := range data.Extra {
			track(extra.Name, "extra:"+sub.ID, sub.ID)
		}
		sortClientNodes(groupNodes)
		nodes = append(nodes, groupNodes...)
		subscriptions = append(subscriptions, SubscriptionOutput{Group: data.Group, Nodes: groupNodes, Extra: data.Extra})
		for _, format := range clientFormats {
			if !slices.Contains(data.Formats, format.id) {
				continue
			}
			source := fmt.Sprintf("client/%s/%s.%s", format.folder, data.Group, format.ext)
			clientFiles = append(clientFiles, GeneratedFile{Path: source, Content: format.render(groupNodes, data.Extra)})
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
			source := fmt.Sprintf("proxy/%s/%s.%s", format.folder, name, format.ext)
			proxyFiles = append(proxyFiles, GeneratedFile{Path: source, Content: format.render(proxyNodes, nil)})
			if data.Dir != "" {
				writes = append(writes, FileWrite{NodeID: node.ID, Dir: data.Dir, Name: name + "." + format.ext, Source: source})
			}
		}
	}
	files = append(files, proxyFiles...)

	if issue.HasErrors(issues) {
		return &CompileResult{Issues: issues, Files: []GeneratedFile{}, Nodes: []ClientNode{}, Deployments: []Deployment{}, PublicPorts: []ServerPorts{}, Relays: relays, Groups: groups, Writes: []FileWrite{}}
	}
	return &CompileResult{Issues: issues, Files: files, Nodes: nodes, Deployments: deployments, PublicPorts: publicPorts, Relays: relays, Groups: groups, Writes: writes, Subscriptions: subscriptions}
}
