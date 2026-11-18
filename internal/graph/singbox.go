package graph

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tbxark/proxy/internal/jsonobj"
)

// inboundDefaults match the hand-written configs this replaces.
func inboundDefaults(protocol string) jsonobj.Obj {
	switch protocol {
	case "trojan":
		return jsonobj.O("tcp_fast_open", true, "tcp_multi_path", true, "multiplex", jsonobj.O("enabled", true))
	case "hysteria2":
		return jsonobj.O("up_mbps", 100, "down_mbps", 100)
	case "anytls":
		return jsonobj.O("tcp_fast_open", true, "tcp_multi_path", true)
	case "snell":
		// Snell v6 is served by sing-box itself (1.14+); no TLS, one shared PSK instead of users.
		return jsonobj.O("version", 6, "mode", "default")
	}
	return jsonobj.Obj{}
}

func inbound(proxy *DeployedProxy, endpoint *Endpoint) jsonobj.Obj {
	data, listener := proxy.Data, endpoint.Listener
	options := inboundDefaults(data.Protocol).Merge(data.Options)
	base := jsonobj.O("type", data.Protocol, "tag", listener.Tag, "listen", listener.Listen, "listen_port", listener.Port)
	switch data.Protocol {
	case "mixed", "socks":
		// Local entries take an optional login, applied only when both halves are set.
		if data.Username != "" && data.Password != "" {
			options = options.Set("users", []any{jsonobj.O("username", data.Username, "password", data.Password)})
		}
		return base.Merge(options)
	case "snell":
		return base.Merge(options).Set("psk", data.Password)
	case "shadowsocks":
		// One key for the whole inbound (no users), and no TLS: shadowsocks is its own encryption.
		return base.Merge(options).Set("method", data.Method).Set("password", data.Password)
	}
	tls := jsonobj.O("enabled", true, "server_name", endpoint.SNI, "key_path", proxy.Server.Settings.KeyPath, "certificate_path", proxy.Server.Settings.CertPath)
	return base.Merge(options).Set("users", []any{inboundUser(data)}).Set("tls", tls)
}

// inboundUser is the one user a TLS inbound accepts: a password, a UUID, or a UUID with a password (tuic).
func inboundUser(data *ProxyData) jsonobj.Obj {
	var user jsonobj.Obj
	switch data.Protocol {
	case "vless", "vmess":
		user = jsonobj.O("uuid", data.UUID)
	case "tuic":
		user = jsonobj.O("uuid", data.UUID, "password", data.Password)
	default:
		user = jsonobj.O("password", data.Password)
	}
	if data.Username != "" {
		user = jsonobj.O("name", data.Username).Merge(user)
	}
	return user
}

// memberOutbound is the outbound a client of `member` would use for one of its ports, for groups that chain through
// another server.
func memberOutbound(tag string, member *DeployedProxy, endpoint *Endpoint) jsonobj.Obj {
	server, data := member.Server, member.Data
	// Wildcard servers are reached by their generated host name; others by IP (falling back to the domain).
	host := server.Data.IP
	if server.HasWildcard {
		host = endpoint.Host
	} else if host == "" {
		host = server.Data.Domain
	}
	if data.Protocol == "snell" {
		return jsonobj.O("type", "snell", "tag", tag, "server", host, "server_port", endpoint.Port, "version", 6, "psk", data.Password, "mode", snellMode(data))
	}
	tls := jsonobj.O("enabled", true, "server_name", endpoint.SNI, "insecure", server.Data.SkipVerify)
	switch data.Protocol {
	case "shadowsocks":
		return jsonobj.O("type", "shadowsocks", "tag", tag, "server", host, "server_port", endpoint.Port, "method", data.Method, "password", data.Password)
	case "vless":
		return jsonobj.O("type", "vless", "tag", tag, "server", host, "server_port", endpoint.Port, "uuid", data.UUID, "tls", tls)
	case "vmess":
		return jsonobj.O("type", "vmess", "tag", tag, "server", host, "server_port", endpoint.Port, "uuid", data.UUID, "security", "auto", "tls", tls)
	case "tuic":
		return jsonobj.O("type", "tuic", "tag", tag, "server", host, "server_port", endpoint.Port, "uuid", data.UUID, "password", data.Password, "tls", tls)
	}
	common := jsonobj.O("type", data.Protocol, "tag", tag, "server", host, "server_port", endpoint.Port, "password", data.Password)
	switch data.Protocol {
	case "hysteria2":
		return common.Set("up_mbps", 100).Set("down_mbps", 100).Set("tls", tls)
	case "anytls":
		return common.Set("idle_session_check_interval", "30s").Set("idle_session_timeout", "30s").Set("min_idle_session", 5).Set("tls", tls)
	}
	return common.Set("network", "tcp").Set("tls", tls).Set("multiplex", jsonobj.O("enabled", true))
}

type RelayMember struct {
	Server   *ResolvedServer
	Proxy    *DeployedProxy
	Endpoint *Endpoint
}

// RelayMembers lists every port of every matching proxy on the group's servers. Proxies that already exit through a
// relay are skipped, so chains cannot loop, and `exclude` (the server the group is built for) never chains through itself.
func RelayMembers(protocols []string, servers []*ResolvedServer, exclude *ResolvedServer) []RelayMember {
	var members []RelayMember
	for _, server := range servers {
		if server == exclude {
			continue
		}
		for _, proxy := range server.Proxies {
			protocol := proxy.Data.Protocol
			if !slices.Contains(clientProtocols, protocol) || proxy.Egress.Kind == "relay" || !slices.Contains(protocols, protocol) {
				continue
			}
			for _, endpoint := range proxy.Endpoints {
				members = append(members, RelayMember{server, proxy, endpoint})
			}
		}
	}
	return members
}

type buildError struct{ NodeID, Message string }

func relayServersOf(r *Resolved, id string) []*ResolvedServer {
	for _, entry := range r.RelayServers {
		if entry.Node.ID == id {
			return entry.Servers
		}
	}
	return nil
}

// buildSingbox returns the server's config, or nil when the server has no nodes to serve.
func buildSingbox(server *ResolvedServer, r *Resolved) (jsonobj.Obj, []buildError) {
	var errs []buildError
	proxies := server.Proxies
	if len(proxies) == 0 {
		return nil, errs
	}
	inbounds := []any{}
	for _, proxy := range proxies {
		for _, endpoint := range proxy.Endpoints {
			inbounds = append(inbounds, inbound(proxy, endpoint))
		}
	}
	exitTag := func(proxy *DeployedProxy) string {
		switch proxy.Egress.Kind {
		case "direct":
			return "direct-out"
		case "warp":
			return "warp-out"
		}
		return proxy.Egress.Node.Relay().Name
	}

	// Outbounds in a stable order: relays, warp, direct.
	outbounds := []any{}
	var usedRelays []*Node
	for _, proxy := range proxies {
		if proxy.Egress.Kind == "relay" && !slices.Contains(usedRelays, proxy.Egress.Node) {
			usedRelays = append(usedRelays, proxy.Egress.Node)
		}
	}
	for _, node := range usedRelays {
		data := node.Relay()
		tags := []string{}
		for _, m := range RelayMembers(data.Protocols, relayServersOf(r, node.ID), server) {
			tag := fmt.Sprintf("%s-%s-%s-%d", data.Name, Slug(m.Server.Data.Name), m.Proxy.Data.Protocol, m.Endpoint.Port)
			outbounds = append(outbounds, memberOutbound(tag, m.Proxy, m.Endpoint))
			tags = append(tags, tag)
		}
		if len(tags) == 0 {
			errs = append(errs, buildError{node.ID, fmt.Sprintf("Group %q has no members for %s: connect servers that run %s nodes", data.Name, server.Data.Name, strings.Join(data.Protocols, "/"))})
		}
		if data.Mode == "selector" {
			selector := jsonobj.O("type", "selector", "tag", data.Name, "outbounds", tags)
			if len(tags) > 0 {
				selector = selector.Set("default", tags[0])
			}
			outbounds = append(outbounds, selector)
		} else {
			outbounds = append(outbounds, jsonobj.O("type", "urltest", "tag", data.Name, "outbounds", tags))
		}
	}
	for _, proxy := range proxies {
		if proxy.Egress.Kind == "warp" {
			warp := proxy.Egress.Node.Warp()
			outbounds = append(outbounds, jsonobj.O("type", "socks", "tag", "warp-out", "server", warp.Host, "server_port", warp.Port, "version", "5"))
			break
		}
	}
	outbounds = append(outbounds, jsonobj.O("type", "direct", "tag", "direct-out"))

	var order []string
	byExit := map[string][]string{}
	for _, proxy := range proxies {
		tag := exitTag(proxy)
		if _, ok := byExit[tag]; !ok {
			byExit[tag] = []string{}
			order = append(order, tag)
		}
		for _, endpoint := range proxy.Endpoints {
			byExit[tag] = append(byExit[tag], endpoint.Listener.Tag)
		}
	}
	rules := []any{}
	for _, tag := range order {
		rules = append(rules, jsonobj.O("inbound", byExit[tag], "outbound", tag))
	}
	return jsonobj.O("inbounds", inbounds, "outbounds", outbounds, "route", jsonobj.O("rules", rules)), errs
}
