package graph

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tbxark/proxyforge/internal/convert"
	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// ClientNode is one entry of a client subscription: a proxy deployed on a server, for one port.
type ClientNode struct {
	Name       string `json:"name"`
	ServerName string `json:"serverName"`
	// Weight is the server's weight plus its proxy's; the heavier node comes first.
	Weight   int    `json:"weight"`
	Protocol string `json:"protocol"`
	// Host is the address the client dials; SNI the TLS server name (unused by snell).
	Host     string `json:"host"`
	Port     int    `json:"port"`
	SNI      string `json:"sni"`
	Username string `json:"username"`
	// Password is the PSK for snell and the key for shadowsocks and tuic.
	Password string `json:"password"`
	// UUID is the user id of vless, vmess and tuic; Method the cipher of shadowsocks.
	UUID       string `json:"uuid,omitempty"`
	Method     string `json:"method,omitempty"`
	SkipVerify bool   `json:"skipVerify"`
	TFO        bool   `json:"tfo"`
	Mode       string `json:"mode,omitempty"`
	UpMbps     int    `json:"upMbps,omitempty"`
	DownMbps   int    `json:"downMbps,omitempty"`
	IPVersion  string `json:"ipVersion,omitempty"`
	BlockQuic  string `json:"blockQuic,omitempty"`
}

// sortClientNodes puts a client list in the order it is shown: heavier nodes first (server weight + proxy weight), then by
// server name, then by node name.
func sortClientNodes(nodes []ClientNode) {
	slices.SortFunc(nodes, func(a, b ClientNode) int {
		return cmp.Or(cmp.Compare(b.Weight, a.Weight), cmp.Compare(a.ServerName, b.ServerName), cmp.Compare(a.Name, b.Name))
	})
}

// SingboxOutbound is the outbound a sing-box client uses for the node.
func SingboxOutbound(n ClientNode) jsonobj.Obj {
	tls := jsonobj.O("enabled", true, "server_name", n.SNI, "insecure", n.SkipVerify)
	switch n.Protocol {
	case "snell":
		return jsonobj.O("tag", n.Name, "type", "snell", "server", n.Host, "server_port", n.Port, "psk", n.Password, "version", 6, "mode", cmp.Or(n.Mode, "default"), "reuse", true, "tcp_fast_open", n.TFO)
	case "shadowsocks":
		return jsonobj.O("tag", n.Name, "type", "shadowsocks", "server", n.Host, "server_port", n.Port, "method", n.Method, "password", n.Password)
	case "vless":
		return jsonobj.O("tag", n.Name, "type", "vless", "server", n.Host, "server_port", n.Port, "uuid", n.UUID, "tls", tls)
	case "vmess":
		return jsonobj.O("tag", n.Name, "type", "vmess", "server", n.Host, "server_port", n.Port, "uuid", n.UUID, "security", "auto", "tls", tls)
	case "tuic":
		return jsonobj.O("tag", n.Name, "type", "tuic", "server", n.Host, "server_port", n.Port, "uuid", n.UUID, "password", n.Password, "tls", tls)
	}
	o := jsonobj.O("tag", n.Name, "type", n.Protocol, "server", n.Host, "server_port", n.Port, "password", n.Password)
	if n.Protocol == "hysteria2" && n.UpMbps > 0 && n.DownMbps > 0 {
		o = o.Set("up_mbps", n.UpMbps).Set("down_mbps", n.DownMbps)
	}
	o = o.Set("tls", tls)
	// Only trojan takes it: hysteria2 runs over QUIC, and sing-box refuses to start with tcp_fast_open on an anytls outbound.
	if n.TFO && n.Protocol == "trojan" {
		o = o.Set("tcp_fast_open", true)
	}
	return o
}

// SingboxOutbounds is every outbound of a subscription: its nodes, then the hand-written extras.
func SingboxOutbounds(nodes []ClientNode, extras []ExtraNode) []any {
	outbounds := []any{}
	for _, n := range nodes {
		outbounds = append(outbounds, SingboxOutbound(n))
	}
	for _, extra := range extras {
		if len(extra.Singbox) > 0 {
			outbounds = append(outbounds, extra.Singbox.Clone().Set("tag", extra.Name))
		}
	}
	return outbounds
}

// SingboxSubscription has the shape of the `{ "outbounds": [...] }` lists the sing-box client template consumes.
func SingboxSubscription(nodes []ClientNode, extras []ExtraNode) string {
	return jsonobj.MarshalIndent(jsonobj.O("outbounds", SingboxOutbounds(nodes, extras)))
}

func mihomoProxy(n ClientNode) jsonobj.Obj {
	switch n.Protocol {
	case "snell":
		o := jsonobj.O("name", n.Name, "type", "snell", "server", n.Host, "port", n.Port, "psk", n.Password, "version", 6, "udp", true)
		if n.TFO {
			o = o.Set("tfo", true)
		}
		return o
	case "shadowsocks":
		return jsonobj.O("name", n.Name, "type", "ss", "server", n.Host, "port", n.Port, "cipher", n.Method, "password", n.Password, "udp", true)
	case "vless":
		return jsonobj.O("name", n.Name, "type", "vless", "server", n.Host, "port", n.Port, "uuid", n.UUID, "network", "tcp", "tls", true, "servername", n.SNI, "skip-cert-verify", n.SkipVerify, "udp", true)
	case "vmess":
		return jsonobj.O("name", n.Name, "type", "vmess", "server", n.Host, "port", n.Port, "uuid", n.UUID, "alterId", 0, "cipher", "auto", "network", "tcp", "tls", true, "servername", n.SNI, "skip-cert-verify", n.SkipVerify, "udp", true)
	case "tuic":
		// version 5: mihomo defaults to v4 (token) unless it is said, and the server speaks v5.
		return jsonobj.O("name", n.Name, "type", "tuic", "version", 5, "server", n.Host, "port", n.Port, "uuid", n.UUID, "password", n.Password, "alpn", []any{"h3"}, "sni", n.SNI, "skip-cert-verify", n.SkipVerify, "udp-relay-mode", "native", "congestion-controller", "bbr")
	}
	o := jsonobj.O("name", n.Name, "type", n.Protocol, "server", n.Host, "port", n.Port, "password", n.Password, "sni", n.SNI, "skip-cert-verify", n.SkipVerify)
	if n.Protocol != "hysteria2" {
		o = o.Set("udp", true)
		if n.TFO {
			o = o.Set("tfo", true)
		}
	} else if n.UpMbps > 0 && n.DownMbps > 0 {
		o = o.Set("up", n.UpMbps).Set("down", n.DownMbps)
	}
	return o
}

// mihomoProxies are the mihomo proxies of a subscription: its nodes, then the hand-written extras.
func mihomoProxies(nodes []ClientNode, extras []ExtraNode) []jsonobj.Obj {
	var proxies []jsonobj.Obj
	for _, n := range nodes {
		// mihomo takes snell up to v5, and the snell inbound here is v6, which mihomo rejects. Keep those nodes out of the mihomo subscription.
		if n.Protocol == "snell" {
			continue
		}
		proxies = append(proxies, mihomoProxy(n))
	}
	for _, extra := range extras {
		if len(extra.Clash) > 0 {
			proxies = append(proxies, extra.Clash.Clone().Set("name", extra.Name))
		}
	}
	return proxies
}

// MihomoSubscription is a mihomo `proxy-providers` payload, converted by sub-store-convert.
func MihomoSubscription(nodes []ClientNode, extras []ExtraNode) (string, error) {
	out, err := convert.Mihomo(mihomoProxies(nodes, extras))
	if err != nil {
		return "", err
	}
	return strings.TrimRight(out, "\n") + "\n", nil
}

// surgeProxy is the mihomo proxy of a node with the Surge-only fields it needs (ip-version, block-quic, snell mode and connection reuse).
func surgeProxy(n ClientNode) jsonobj.Obj {
	o := mihomoProxy(n)
	if n.Protocol == "snell" {
		o = o.Set("mode", cmp.Or(n.Mode, "default")).Set("reuse", true)
	}
	if n.IPVersion != "" {
		o = o.Set("ip-version", n.IPVersion)
	}
	if n.BlockQuic != "" {
		o = o.Set("block-quic", n.BlockQuic)
	}
	return o
}

// surgeVLESS is the Surge line of a VLESS node, written by hand: Sub-Store's Surge producer has no VLESS. The UUID goes
// in `username`, as in Surge's VLESS manual.
func surgeVLESS(n ClientNode) string {
	parts := []string{"vless", n.Host, strconv.Itoa(n.Port), "username=" + n.UUID, "tls=true"}
	if n.IPVersion != "" {
		parts = append(parts, "ip-version="+n.IPVersion)
	}
	if n.SNI != n.Host {
		parts = append(parts, "sni="+n.SNI)
	}
	parts = append(parts, fmt.Sprintf("skip-cert-verify=%t", n.SkipVerify), "udp-relay=true")
	if n.BlockQuic != "" {
		parts = append(parts, "block-quic="+n.BlockQuic)
	}
	return n.Name + " = " + strings.Join(parts, ", ")
}

// SurgeSubscription is the `[Proxy]` section of a Surge profile: the nodes in order, then the raw extra lines.
func SurgeSubscription(nodes []ClientNode, extras []ExtraNode) (string, error) {
	lines := []string{"[Proxy]"}
	var batchIdx []int
	var batchObjs []jsonobj.Obj
	for i, n := range nodes {
		if n.Protocol == "vless" {
			continue
		}
		batchIdx = append(batchIdx, i)
		batchObjs = append(batchObjs, surgeProxy(n))
	}
	var convertedByIdx map[int]string
	if len(batchObjs) > 0 {
		out, err := convert.Surge(batchObjs)
		if err != nil {
			return "", err
		}
		batchLines := nonEmptyLines(out)
		if len(batchLines) == len(batchObjs) {
			convertedByIdx = make(map[int]string, len(batchObjs))
			for j, idx := range batchIdx {
				line := batchLines[j]
				if nodes[idx].Protocol == "trojan" || nodes[idx].Protocol == "vmess" {
					// Sub-Store's Surge producer leaves udp-relay off these lines, and Surge then sends UDP without the proxy.
					line += ",udp-relay=true"
				}
				convertedByIdx[idx] = line
			}
		}
	}
	for i, n := range nodes {
		if n.Protocol == "vless" {
			lines = append(lines, surgeVLESS(n))
			continue
		}
		if line, ok := convertedByIdx[i]; ok {
			lines = append(lines, line)
			continue
		}
		out, err := convert.Surge([]jsonobj.Obj{surgeProxy(n)})
		if err != nil {
			return "", err
		}
		converted := nonEmptyLines(out)
		if n.Protocol == "trojan" || n.Protocol == "vmess" {
			// Sub-Store's Surge producer leaves udp-relay off these lines, and Surge then sends UDP without the proxy.
			for j := range converted {
				converted[j] += ",udp-relay=true"
			}
		}
		lines = append(lines, converted...)
	}
	for _, extra := range extras {
		if extra.Surge != "" {
			lines = append(lines, extra.Surge)
		}
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func nonEmptyLines(s string) []string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
