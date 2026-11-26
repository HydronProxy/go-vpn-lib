package proxy

import (
	"context"
	"net"
	"net/netip"
	"syscall"
)

func (p *Proxy) Dial(ctx context.Context, network string, addr string) (net.Conn, error) {
	addrPort, err := netip.ParseAddrPort(addr)
	if err != nil {
		return nil, err
	}
	addrPort = netip.AddrPortFrom(addrPort.Addr().Unmap(), addrPort.Port())
	target := addrPort.String()

	action, tunnel := p.routeFor(addrPort.Addr())
	switch action {
	case Tunnel:
		return tunnel.tnet.DialContext(ctx, network, target)
	case Direct:
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	return nil, syscall.ECONNREFUSED
}

// The OS resolver reaches the network directly, so LookupNetIP is refused whenever direct traffic isn't allowed.
// The zero Addr is in no allowed range, so it is routed like any destination outside the tunnel.
func (p *Proxy) LookupNetIP(ctx context.Context, network string, host string) ([]netip.Addr, error) {
	if action, _ := p.routeFor(netip.Addr{}); action != Direct {
		return nil, syscall.ECONNREFUSED
	}
	return net.DefaultResolver.LookupNetIP(ctx, network, host)
}

// DialTunnel always dials through the active tunnel. It is for endpoints that only exist inside the tunnel,
// such as the local agent, and unlike Dial it never falls back to a direct connection.
func (p *Proxy) DialTunnel(ctx context.Context, network string, addr string) (net.Conn, error) {
	tunnel := p.tunnel()
	if tunnel == nil {
		return nil, syscall.ECONNREFUSED
	}
	return tunnel.tnet.DialContext(ctx, network, addr)
}
