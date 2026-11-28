package proxy

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"

	"github.com/things-go/go-socks5"
	"github.com/things-go/go-socks5/statute"
)

// maxDatagram fits any UDP datagram, because Go truncates longer reads without reporting it.
const maxDatagram = 65535

// handleAssociate relays UDP for one SOCKS client (RFC 1928, section 7) until its TCP connection closes.
// As in Dante and Xray, it only accepts datagrams from the port given in the request,
// or else from the first valid datagram's sender. Apps on loopback share an IP, so the port identifies the client.
func (p *Proxy) handleAssociate(_ context.Context, writer io.Writer, req *socks5.Request) error {
	relay, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		_ = socks5.SendReply(writer, statute.RepServerFailure, nil)
		return err
	}
	defer relay.Close()

	if err := socks5.SendReply(writer, statute.RepSuccess, relay.LocalAddr()); err != nil {
		return err
	}
	go p.relayFromClient(relay, uint16(req.DestAddr.Port))
	_, _ = io.Copy(io.Discard, req.Reader)
	return nil
}

type outboundKey struct {
	direct bool
	is6    bool
}

// outbound is a socket in tunnel, or the direct socket if tunnel is nil.
type outbound struct {
	tunnel *TunnelHandle
	conn   net.PacketConn
}

// relayFromClient routes each of the client's datagrams like a new connection.
func (p *Proxy) relayFromClient(relay *net.UDPConn, clientPort uint16) {
	var client netip.AddrPort
	sockets := map[outboundKey]outbound{}
	defer func() {
		for _, out := range sockets {
			_ = out.conn.Close()
		}
	}()

	buf := make([]byte, maxDatagram)
	for {
		n, src, err := relay.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		// RFC 1928 requires dropping fragments unless the server reassembles them. Hostnames are refused, as for TCP.
		datagram, err := statute.ParseDatagram(buf[:n])
		if err != nil || datagram.Frag != 0 || datagram.DstAddr.FQDN != "" {
			continue
		}
		if !client.IsValid() && (clientPort == 0 || src.Port() == clientPort) {
			client = src
		}
		if src != client {
			continue
		}

		ip, _ := netip.AddrFromSlice(datagram.DstAddr.IP)
		dst := netip.AddrPortFrom(ip.Unmap(), uint16(datagram.DstAddr.Port))
		action, tunnel := p.routeFor(dst.Addr())
		if action == Block {
			continue
		}
		if action == Direct {
			tunnel = nil
		}

		key := outboundKey{direct: tunnel == nil, is6: tunnel != nil && dst.Addr().Is6()}
		out, ok := sockets[key]
		// A tunnel's sockets close with it. Replace them for a new tunnel, so that the old one can be freed.
		if !ok || out.tunnel != tunnel {
			conn, err := listenUDP(tunnel, key.is6)
			if err != nil {
				continue
			}
			out = outbound{tunnel: tunnel, conn: conn}
			sockets[key] = out
			go p.relayToClient(relay, client, conn, key.direct)
		}
		_, _ = out.conn.WriteTo(datagram.Data, net.UDPAddrFromAddrPort(dst))
	}
}

var errNoTunnelAddress = errors.New("tunnel has no address of this IP version")

// listenUDP opens one socket for all destinations, so the client keeps one external port, as Moderate NAT expects.
// The direct socket is dual-stack. A netstack socket takes its IP version from its local address,
// which must be the tunnel's own, because netstack can't send from an unspecified one.
func listenUDP(tunnel *TunnelHandle, is6 bool) (net.PacketConn, error) {
	if tunnel == nil {
		return net.ListenUDP("udp", nil)
	}
	for _, local := range tunnel.localAddrs {
		if local.Is6() == is6 {
			return tunnel.tnet.ListenUDPAddrPort(netip.AddrPortFrom(local, 0))
		}
	}
	return nil, errNoTunnelAddress
}

// relayToClient passes datagrams from any sender to the client.
// Like closeRerouted for TCP, the direct socket drops senders that are no longer routed direct.
func (p *Proxy) relayToClient(relay *net.UDPConn, client netip.AddrPort, conn net.PacketConn, direct bool) {
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		src := from.(*net.UDPAddr).AddrPort()
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		if direct {
			if action, _ := p.routeFor(src.Addr()); action != Direct {
				continue
			}
		}
		datagram, err := statute.NewDatagram(src.String(), buf[:n])
		if err != nil {
			continue
		}
		_, _ = relay.WriteToUDPAddrPort(datagram.Bytes(), client)
	}
}
