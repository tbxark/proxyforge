package probe

import (
	"context"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/protocol/anytls"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/snell"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tuic"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
)

// boxContext registers only the protocols the nodes use (the client protocols of the graph), instead of sing-box's
// include package, which links every protocol, the tailscale/openvpn endpoints and the API services.
func boxContext(ctx context.Context) context.Context {
	return box.Context(ctx, inbound.NewRegistry(), outboundRegistry(), endpoint.NewRegistry(), dnsTransports(), service.NewRegistry(), certificate.NewRegistry())
}

func outboundRegistry() *outbound.Registry {
	outbounds := outbound.NewRegistry()
	direct.RegisterOutbound(outbounds)
	trojan.RegisterOutbound(outbounds)
	hysteria2.RegisterOutbound(outbounds)
	anytls.RegisterOutbound(outbounds)
	snell.RegisterOutbound(outbounds)
	vless.RegisterOutbound(outbounds)
	vmess.RegisterOutbound(outbounds)
	shadowsocks.RegisterOutbound(outbounds)
	tuic.RegisterOutbound(outbounds)
	return outbounds
}

func dnsTransports() *dns.TransportRegistry {
	transports := dns.NewTransportRegistry()
	local.RegisterTransport(transports)
	return transports
}
