package proxy

import (
	"context"
	"net"
	"syscall"
)

func (p *Proxy) routedDirect(conn *trackedConn) bool {
	ip := conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
	action, _ := p.routeFor(ip)
	return action == Direct
}

// dialClient dials for SOCKS clients and tracks direct connections, the ones that reach their destination
// outside the tunnel, so closeRerouted can close them when their route changes.
func (p *Proxy) dialClient(ctx context.Context, network string, addr string) (net.Conn, error) {
	conn, err := p.Dial(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		return conn, nil
	}

	direct := p.directConns.add(tcpConn)
	// The route may have changed while dialing, before closeRerouted could see this connection.
	if !p.routedDirect(direct) {
		_ = direct.Close()
		return nil, syscall.ECONNREFUSED
	}
	return direct, nil
}

// closeRerouted closes direct connections whose destination is no longer routed direct.
// Without a VpnService the OS won't do this for us. Clients then reconnect through the new route.
// During a switch nothing is routed direct, so it waits until the switch ends to see what changed.
func (p *Proxy) closeRerouted() {
	if p.isSwitching() {
		return
	}
	p.directConns.closeIf(func(conn *trackedConn) bool { return !p.routedDirect(conn) })
}
