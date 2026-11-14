package graph

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tbxark/proxy/internal/jsonobj"
)

// ClientNode is one entry of a client subscription: a proxy deployed on a server, for one port.
type ClientNode struct {
	Name       string `json:"name"`
	ServerName string `json:"serverName"`
	Weight     int    `json:"weight"`
	Protocol   string `json:"protocol"`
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
}

// sortClientNodes puts a client list in the order it is shown: heavier servers first, then by server name, then by node
// name, so the nodes of one server stay together.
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
		return jsonobj.O("tag", n.Name, "type", "snell", "server", n.Host, "server_port", n.Port, "psk", n.Password, "version", 6, "mode", "default", "reuse", true, "tcp_fast_open", n.TFO)
	case "shadowsocks":
		return jsonobj.O("tag", n.Name, "type", "shadowsocks", "server", n.Host, "server_port", n.Port, "method", n.Method, "password", n.Password)
	case "vless":
		return jsonobj.O("tag", n.Name, "type", "vless", "server", n.Host, "server_port", n.Port, "uuid", n.UUID, "tls", tls)
	case "vmess":
		return jsonobj.O("tag", n.Name, "type", "vmess", "server", n.Host, "server_port", n.Port, "uuid", n.UUID, "security", "auto", "tls", tls)
	case "tuic":
		return jsonobj.O("tag", n.Name, "type", "tuic", "server", n.Host, "server_port", n.Port, "uuid", n.UUID, "password", n.Password, "tls", tls)
	}
	o := jsonobj.O("tag", n.Name, "type", n.Protocol, "server", n.Host, "server_port", n.Port, "password", n.Password, "tls", tls)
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

func clashProxy(n ClientNode) jsonobj.Obj {
	switch n.Protocol {
	case "snell":
		return jsonobj.O("name", n.Name, "type", "snell", "server", n.Host, "port", n.Port, "psk", n.Password, "version", 6, "udp", true)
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
	}
	return o
}

// clashItems are the YAML list items (`- name: ...`) of every proxy of a subscription, at the given indent.
func clashItems(nodes []ClientNode, extras []ExtraNode, indent int) []string {
	var lines []string
	for _, n := range nodes {
		lines = append(lines, yamlListItem(clashProxy(n), indent)...)
	}
	for _, extra := range extras {
		if len(extra.Clash) > 0 {
			lines = append(lines, yamlListItem(extra.Clash.Clone().Set("name", extra.Name), indent)...)
		}
	}
	return lines
}

// ClashSubscription has the shape of a mihomo `proxy-providers` payload.
func ClashSubscription(nodes []ClientNode, extras []ExtraNode) string {
	return strings.Join(append([]string{"proxies:"}, clashItems(nodes, extras, 2)...), "\n") + "\n"
}

// surgeQuote wraps a value Surge reads as text (passwords, PSKs) in quotes, so a comma or equals sign in it cannot split
// the line; sub-store does the same.
func surgeQuote(value string) string {
	return `"` + value + `"`
}

func surgeLine(n ClientNode) string {
	switch n.Protocol {
	case "shadowsocks":
		return fmt.Sprintf("%s = ss, %s, %d, encrypt-method=%s, password=%s, udp-relay=true", n.Name, n.Host, n.Port, n.Method, surgeQuote(n.Password))
	case "tuic":
		// The v5 keyword: the sing-box server speaks TUIC v5, which takes a UUID and password (v4 takes a token).
		parts := []string{"tuic-v5", n.Host, strconv.Itoa(n.Port), "uuid=" + n.UUID, "password=" + surgeQuote(n.Password), "alpn=h3"}
		if n.SNI != n.Host {
			parts = append(parts, "sni="+n.SNI)
		}
		parts = append(parts, fmt.Sprintf("skip-cert-verify=%t", n.SkipVerify))
		return n.Name + " = " + strings.Join(parts, ", ")
	case "vmess", "vless":
		// Both take the UUID as `username` (Surge's VLESS manual, and surge-cli --check, agree on this shape).
		parts := []string{n.Protocol, n.Host, strconv.Itoa(n.Port), "username=" + n.UUID, "tls=true"}
		if n.Protocol == "vmess" {
			parts = append(parts, "vmess-aead=true") // alterId 0 on the server, so AEAD
		}
		if n.SNI != n.Host {
			parts = append(parts, "sni="+n.SNI)
		}
		parts = append(parts, fmt.Sprintf("skip-cert-verify=%t", n.SkipVerify), "udp-relay=true")
		return n.Name + " = " + strings.Join(parts, ", ")
	}
	if n.Protocol == "snell" {
		tfo := ""
		if n.TFO {
			tfo = ", tfo=true"
		}
		return fmt.Sprintf("%s = snell, %s, %d, psk=%s, version=6, mode=default, reuse=true%s", n.Name, n.Host, n.Port, surgeQuote(n.Password), tfo)
	}
	parts := []string{n.Protocol, n.Host, strconv.Itoa(n.Port)}
	if n.Protocol != "hysteria2" && n.Username != "" {
		parts = append(parts, "username="+n.Username)
	}
	parts = append(parts, "password="+surgeQuote(n.Password))
	if n.SNI != n.Host {
		parts = append(parts, "sni="+n.SNI)
	}
	parts = append(parts, "block-quic=on")
	if n.Protocol == "trojan" {
		parts = append(parts, "udp-relay=true")
	}
	if n.Protocol != "hysteria2" {
		parts = append(parts, "ip-version=v4-only")
	}
	parts = append(parts, fmt.Sprintf("skip-cert-verify=%t", n.SkipVerify))
	if n.TFO && n.Protocol != "hysteria2" {
		parts = append(parts, "tfo=true")
	}
	return n.Name + " = " + strings.Join(parts, ", ")
}

// surgeLines are the `name = type, ...` lines of every proxy of a subscription.
func surgeLines(nodes []ClientNode, extras []ExtraNode) []string {
	var lines []string
	for _, n := range nodes {
		lines = append(lines, surgeLine(n))
	}
	for _, extra := range extras {
		if extra.Surge != "" {
			lines = append(lines, extra.Surge)
		}
	}
	return lines
}

func SurgeSubscription(nodes []ClientNode, extras []ExtraNode) string {
	return strings.Join(append([]string{"[Proxy]"}, surgeLines(nodes, extras)...), "\n") + "\n"
}

// ---- a minimal YAML writer for proxy maps. JSON strings are valid YAML double-quoted scalars.

func yamlScalar(v any) string {
	switch v := v.(type) {
	case string:
		return jsonobj.Quote(v)
	case jsonobj.Obj, []any:
		b, _ := jsonobj.Compact(v)
		return string(b)
	case nil:
		return "null"
	case float64:
		return jsonobj.Number(v)
	}
	return fmt.Sprint(v)
}

// yamlMap writes block-mapping lines at the given indent; arrays and nested maps use block style one level down.
func yamlMap(m jsonobj.Obj, indent int) []string {
	pad := strings.Repeat(" ", indent)
	var lines []string
	for _, kv := range m {
		switch v := kv.V.(type) {
		case []any:
			lines = append(lines, pad+kv.K+":")
			for _, item := range v {
				lines = append(lines, pad+"  - "+yamlScalar(item))
			}
		case jsonobj.Obj:
			lines = append(lines, pad+kv.K+":")
			lines = append(lines, yamlMap(v, indent+2)...)
		default:
			lines = append(lines, pad+kv.K+": "+yamlScalar(v))
		}
	}
	return lines
}

// yamlListItem is a list item whose first key sits on the dash line.
func yamlListItem(m jsonobj.Obj, indent int) []string {
	lines := yamlMap(m, indent+2)
	if len(lines) == 0 {
		return nil
	}
	return append([]string{strings.Repeat(" ", indent) + "- " + strings.TrimLeft(lines[0], " ")}, lines[1:]...)
}
