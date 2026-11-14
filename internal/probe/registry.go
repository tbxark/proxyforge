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
	"github.com/sagernet/sing-box/protocol/snell"
	"github.com/sagernet/sing-box/protocol/trojan"
)

// boxContext registers only the protocols the nodes use (trojan, hysteria2, anytls, snell), instead of sing-box's
// include package, which links every protocol, the tailscale/openvpn endpoints and the API services.
func boxContext(ctx context.Context) context.Context {
	outbounds := outbound.NewRegistry()
	direct.RegisterOutbound(outbounds)
	trojan.RegisterOutbound(outbounds)
	hysteria2.RegisterOutbound(outbounds)
	anytls.RegisterOutbound(outbounds)
	snell.RegisterOutbound(outbounds)

	transports := dns.NewTransportRegistry()
	local.RegisterTransport(transports)

	return box.Context(ctx, inbound.NewRegistry(), outbounds, endpoint.NewRegistry(), transports, service.NewRegistry(), certificate.NewRegistry())
}
