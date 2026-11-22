package graph

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Split modes: how a split node divides the client nodes of the servers wired into it. Each of its outputs is a handle
// `<mode>:<key>`. The rule modes add one output per rule and an `other` output (key "") for the nodes no rule catches.
const (
	SplitExit      = "exit"      // where the traffic leaves: direct, WARP, an exit group
	SplitProtocol  = "protocol"  // one output per protocol
	SplitTransport = "transport" // tcp and udp; a port on both (snell, shadowsocks) is in both outputs
	SplitPort      = "port"      // rules: port numbers or ranges such as 443 or 8000-8999; the first match wins
	SplitName      = "name"      // rules: glob patterns on the client node name, e.g. HK-*; the first match wins
	SplitSet       = "set"       // the deploy sets the proxy was deployed through; a node in several sets is in several outputs, one in none is in `other`
)

var splitModes = []string{SplitExit, SplitProtocol, SplitTransport, SplitPort, SplitName, SplitSet}

var portRulePattern = regexp.MustCompile(`^(\d{1,5})(?:-(\d{1,5}))?$`)

// parsePortRule reads `443` or `8000-8999`.
func parsePortRule(rule string) (lo, hi int, ok bool) {
	m := portRulePattern.FindStringSubmatch(rule)
	if m == nil {
		return 0, 0, false
	}
	lo, _ = strconv.Atoi(m[1])
	hi = lo
	if m[2] != "" {
		hi, _ = strconv.Atoi(m[2])
	}
	return lo, hi, IsPort(lo) && IsPort(hi) && lo <= hi
}

// Splitter is how one split node divides its nodes.
type Splitter struct {
	Mode  string
	Rules []string
}

// splitter is the split's mode and rules; an empty mode is the split by exit.
func (d *SplitData) splitter() Splitter {
	if d.Mode == "" {
		return Splitter{Mode: SplitExit, Rules: d.Rules}
	}
	return Splitter{Mode: d.Mode, Rules: d.Rules}
}

func isRuleMode(mode string) bool { return mode == SplitPort || mode == SplitName }

// keys returns the keys (without the mode) that one endpoint falls into; `name` is its client node name.
func (s Splitter) keys(proxy *DeployedProxy, endpoint *Endpoint, name string) []string {
	switch s.Mode {
	case SplitProtocol:
		return []string{proxy.Data.Protocol}
	case SplitTransport:
		return TransportsOf(proxy.Data.Protocol)
	case SplitSet:
		if len(proxy.Sets) == 0 {
			return []string{""}
		}
		return proxy.Sets
	case SplitPort:
		for _, rule := range s.Rules {
			if lo, hi, ok := parsePortRule(rule); ok && endpoint.Port >= lo && endpoint.Port <= hi {
				return []string{rule}
			}
		}
		return []string{""}
	case SplitName:
		for _, rule := range s.Rules {
			if ok, _ := path.Match(rule, name); ok {
				return []string{rule}
			}
		}
		return []string{""}
	}
	return []string{proxy.Egress.Key()}
}

// splitKey reads the key of a split's output handle, or false when the handle is not one of its outputs.
func splitKey(node *Node, handle string) (string, bool) {
	rest, ok := strings.CutPrefix(handle, node.Split().splitter().Mode+":")
	if !ok {
		return "", false
	}
	return rest, true
}

// Pick is one output of a split node that a subscription takes.
type Pick struct {
	Splitter
	Key string
}

func (p Pick) matches(proxy *DeployedProxy, endpoint *Endpoint) bool {
	return slices.Contains(p.keys(proxy, endpoint, endpointName(proxy, endpoint)), p.Key)
}

// SplitOutput is one output of a split node: the nodes that fall into it, and how many.
type SplitOutput struct {
	Key    string   `json:"key"`
	Handle string   `json:"handle"`
	Label  string   `json:"label"`
	Nodes  int      `json:"nodes"`
	Names  []string `json:"names"`
}

// SplitInfo previews a split node: what each of its outputs would hold.
type SplitInfo struct {
	NodeID  string        `json:"nodeId"`
	Mode    string        `json:"mode"`
	Outputs []SplitOutput `json:"outputs"`
}

// outputLabel names an output for people: the exit, the protocol, or the rule itself.
func outputLabel(mode, key string, egress Egress) string {
	switch mode {
	case SplitExit:
		if label := egress.Label(); label != "" {
			return label
		}
		return "Direct"
	case SplitProtocol:
		return title(key)
	case SplitTransport:
		return strings.ToUpper(key)
	case SplitSet:
		if key == "" {
			return "No deploy set"
		}
		return "Deploy set"
	}
	if key == "" {
		return "Other"
	}
	return key
}

// splitPreview says what every output of a split node holds, from what reaches it (servers, or the outputs of splits before it). Rule outputs are listed
// in rule order, then Other; protocol and transport outputs are always listed; exit outputs appear when a node uses them.
func splitPreview(node *Node, sources []Source, sets []*Node) SplitInfo {
	splitter := node.Split().splitter()
	info := SplitInfo{NodeID: node.ID, Mode: splitter.Mode, Outputs: []SplitOutput{}}
	index := map[string]int{}
	setNames := map[string]string{} // deploy set id -> its name, for the labels of a split by set
	for _, set := range sets {
		setNames[set.ID] = strings.TrimSpace(set.Hub().Name)
	}
	output := func(key string, egress Egress) int {
		if i, ok := index[key]; ok {
			return i
		}
		index[key] = len(info.Outputs)
		label := outputLabel(splitter.Mode, key, egress)
		if name := setNames[key]; splitter.Mode == SplitSet && name != "" {
			label = name
		}
		info.Outputs = append(info.Outputs, SplitOutput{Key: key, Handle: splitter.Mode + ":" + key, Label: label, Names: []string{}})
		return len(info.Outputs) - 1
	}
	switch {
	case isRuleMode(splitter.Mode):
		for _, rule := range splitter.Rules {
			output(rule, Egress{})
		}
		output("", Egress{})
	case splitter.Mode == SplitProtocol:
		for _, protocol := range clientProtocols {
			output(protocol, Egress{})
		}
	case splitter.Mode == SplitTransport:
		output("tcp", Egress{})
		output("udp", Egress{})
	case splitter.Mode == SplitSet:
		for _, set := range sets {
			output(set.ID, Egress{})
		}
		output("", Egress{})
	}
	members := map[int][]ClientNode{}
	for _, source := range sources {
		for _, proxy := range source.Server.Proxies {
			if !publishable(proxy) {
				continue
			}
			for _, endpoint := range proxy.Endpoints {
				if !source.includes(proxy, endpoint) {
					continue
				}
				client := clientNode(proxy, endpoint)
				for _, key := range splitter.keys(proxy, endpoint, client.Name) {
					i := output(key, proxy.Egress)
					members[i] = append(members[i], client)
				}
			}
		}
	}
	for i := range info.Outputs {
		sortClientNodes(members[i])
		for _, client := range members[i] {
			info.Outputs[i].Names = append(info.Outputs[i].Names, client.Name)
		}
		info.Outputs[i].Nodes = len(members[i])
	}
	return info
}
