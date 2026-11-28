package proxy

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/things-go/go-socks5/statute"
)

const (
	replyTimeout   = 2 * time.Second
	noReplyTimeout = 500 * time.Millisecond
)

// udpServer echoes datagrams and reports each sender, which is the relay's outbound socket.
type udpServer struct {
	conn    *net.UDPConn
	senders chan netip.AddrPort
}

func startUDPEchoServer(t *testing.T) *udpServer {
	t.Helper()
	server := &udpServer{conn: listenLoopbackUDP(t), senders: make(chan netip.AddrPort, 16)}
	go func() {
		buf := make([]byte, maxDatagram)
		for {
			n, from, err := server.conn.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			select {
			case server.senders <- from:
			default:
			}
			_, _ = server.conn.WriteToUDPAddrPort(buf[:n], from)
		}
	}()
	return server
}

func (s *udpServer) addr() string {
	return s.conn.LocalAddr().String()
}

func listenLoopbackUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func startUDPProxy(t *testing.T, mode EffectiveKillSwitchMode) *Proxy {
	t.Helper()
	p := NewProxy()
	p.SetKillSwitch(mode)
	require.NoError(t, p.Start(0, "", ""))
	t.Cleanup(p.Stop)
	return p
}

// associate opens a UDP association and returns its TCP connection and the relay's address.
func associate(t *testing.T, p *Proxy, clientPort uint16) (net.Conn, netip.AddrPort) {
	t.Helper()
	conn := socksRequest(t, p, statute.CommandAssociate, clientPort)
	reply := make([]byte, 10)
	_, err := io.ReadFull(conn, reply)
	require.NoError(t, err)
	require.Equal(t, byte(statute.RepSuccess), reply[1])
	require.Equal(t, byte(statute.ATYPIPv4), reply[3])
	_ = conn.SetDeadline(time.Time{})
	return conn, netip.AddrPortFrom(netip.AddrFrom4([4]byte(reply[4:8])), binary.BigEndian.Uint16(reply[8:]))
}

func sendRaw(t *testing.T, client *net.UDPConn, relay netip.AddrPort, b []byte) {
	t.Helper()
	_, err := client.WriteToUDPAddrPort(b, relay)
	require.NoError(t, err)
}

// send wraps data in a SOCKS header for dst and sends it to the relay.
func send(t *testing.T, client *net.UDPConn, relay netip.AddrPort, dst, data string) {
	t.Helper()
	datagram, err := statute.NewDatagram(dst, []byte(data))
	require.NoError(t, err)
	sendRaw(t, client, relay, datagram.Bytes())
}

// receive returns the next datagram's sender and data, or empty strings after the timeout.
func receive(t *testing.T, client *net.UDPConn, timeout time.Duration) (string, string) {
	t.Helper()
	buf := make([]byte, maxDatagram)
	_ = client.SetReadDeadline(time.Now().Add(timeout))
	n, _, err := client.ReadFromUDPAddrPort(buf)
	if err != nil {
		return "", ""
	}
	datagram, err := statute.ParseDatagram(buf[:n])
	require.NoError(t, err)
	return datagram.DstAddr.String(), string(datagram.Data)
}

// isFree reports whether addr can be bound, meaning that its socket has closed.
func isFree(addr netip.AddrPort) func() bool {
	return func() bool {
		conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(addr))
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}
}

func TestUDP_RelaysWithOneOutboundSocket(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchNone)
	first, second := startUDPEchoServer(t), startUDPEchoServer(t)
	_, relay := associate(t, p, 0)
	client := listenLoopbackUDP(t)

	for _, server := range []*udpServer{first, second} {
		send(t, client, relay, server.addr(), "ping")
		from, data := receive(t, client, replyTimeout)
		assert.Equal(t, server.addr(), from)
		assert.Equal(t, "ping", data)
	}
	assert.Equal(t, <-first.senders, <-second.senders)
}

func TestUDP_RequestedPortLocksRelay(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchNone)
	server := startUDPEchoServer(t)
	client, other := listenLoopbackUDP(t), listenLoopbackUDP(t)
	_, relay := associate(t, p, uint16(client.LocalAddr().(*net.UDPAddr).Port))

	// Another app sending first doesn't take the relay.
	send(t, other, relay, server.addr(), "other")
	send(t, client, relay, server.addr(), "client")
	_, data := receive(t, client, replyTimeout)
	assert.Equal(t, "client", data)
	from, _ := receive(t, other, noReplyTimeout)
	assert.Empty(t, from)
}

func TestUDP_FirstSenderLocksRelay(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchNone)
	server := startUDPEchoServer(t)
	client, other := listenLoopbackUDP(t), listenLoopbackUDP(t)
	_, relay := associate(t, p, 0)

	send(t, client, relay, server.addr(), "client")
	_, data := receive(t, client, replyTimeout)
	assert.Equal(t, "client", data)

	// Other senders' datagrams are dropped without ending the relay.
	send(t, other, relay, server.addr(), "other")
	from, _ := receive(t, other, noReplyTimeout)
	assert.Empty(t, from)
	send(t, client, relay, server.addr(), "again")
	_, data = receive(t, client, replyTimeout)
	assert.Equal(t, "again", data)
}

func TestUDP_InvalidDatagramsDontLockRelay(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchNone)
	server := startUDPEchoServer(t)
	client, other := listenLoopbackUDP(t), listenLoopbackUDP(t)
	_, relay := associate(t, p, 0)

	valid, err := statute.NewDatagram(server.addr(), []byte("fragment"))
	require.NoError(t, err)
	fragment := valid.Bytes()
	fragment[2] = 1
	_, port, err := net.SplitHostPort(server.addr())
	require.NoError(t, err)
	hostname, err := statute.NewDatagram("localhost:"+port, []byte("hostname"))
	require.NoError(t, err)

	for _, b := range [][]byte{{0, 0, 0}, fragment, hostname.Bytes()} {
		sendRaw(t, other, relay, b)
	}
	from, _ := receive(t, other, noReplyTimeout)
	assert.Empty(t, from, "invalid datagrams must not be forwarded")

	send(t, client, relay, server.addr(), "client")
	_, data := receive(t, client, replyTimeout)
	assert.Equal(t, "client", data, "invalid datagrams must not lock the relay")
}

func TestUDP_EndsWithTCPConnection(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchNone)
	server := startUDPEchoServer(t)
	client := listenLoopbackUDP(t)

	conn, relay := associate(t, p, 0)
	send(t, client, relay, server.addr(), "ping")
	_, _ = receive(t, client, replyTimeout)
	outbound := <-server.senders

	require.NoError(t, conn.Close())
	assert.Eventually(t, isFree(relay), replyTimeout, 10*time.Millisecond, "relay must close")
	assert.Eventually(t, isFree(outbound), replyTimeout, 10*time.Millisecond, "outbound socket must close")

	// Stop ends relays by closing their TCP connections.
	_, relay = associate(t, p, 0)
	p.Stop()
	assert.Eventually(t, isFree(relay), replyTimeout, 10*time.Millisecond, "Stop must close the relay")
}

func TestUDP_HardKillSwitchBlocks(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchHard)
	server := startUDPEchoServer(t)
	client := listenLoopbackUDP(t)
	_, relay := associate(t, p, 0)

	send(t, client, relay, server.addr(), "ping")
	from, _ := receive(t, client, noReplyTimeout)
	assert.Empty(t, from)
}

func TestUDP_TunnelStartReroutes(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchSoft)
	server := startUDPEchoServer(t)
	client := listenLoopbackUDP(t)
	_, relay := associate(t, p, 0)

	send(t, client, relay, server.addr(), "direct")
	_, data := receive(t, client, replyTimeout)
	require.Equal(t, "direct", data)
	outbound := <-server.senders

	startTestTunnel(t, p, "127.0.0.0/8")

	// New datagrams go into the tunnel, which has no peer here.
	send(t, client, relay, server.addr(), "tunnel")
	from, _ := receive(t, client, noReplyTimeout)
	assert.Empty(t, from)

	// The direct socket drops late replies from a sender that is now routed through the tunnel.
	_, err := server.conn.WriteToUDPAddrPort([]byte("late"), outbound)
	require.NoError(t, err)
	from, _ = receive(t, client, noReplyTimeout)
	assert.Empty(t, from)
}

func TestUDP_ExcludedRangeStaysDirect(t *testing.T) {
	p := startUDPProxy(t, EffectiveKillSwitchSoft)
	server := startUDPEchoServer(t)
	client := listenLoopbackUDP(t)
	_, relay := associate(t, p, 0)

	startTestTunnel(t, p, "10.0.0.0/8")

	send(t, client, relay, server.addr(), "direct")
	_, data := receive(t, client, replyTimeout)
	assert.Equal(t, "direct", data)
}

func TestListenUDP_Tunnel(t *testing.T) {
	p := NewProxy()
	require.NoError(t, p.StartTunnel("test", "", "udp", "10.2.0.2,fd00::2", "0.0.0.0/0,::/0", "", 0, 1420))
	t.Cleanup(p.StopTunnel)

	for is6, dst := range map[bool]string{false: "10.0.0.1:53", true: "[fd00::1]:53"} {
		conn, err := listenUDP(p.tunnel(), is6)
		require.NoError(t, err)
		_, err = conn.WriteTo([]byte("x"), net.UDPAddrFromAddrPort(netip.MustParseAddrPort(dst)))
		assert.NoError(t, err, dst)
		_ = conn.Close()
	}

	// relayFromClient relies on the tunnel closing its sockets when it stops.
	conn, err := listenUDP(p.tunnel(), false)
	require.NoError(t, err)
	p.StopTunnel()
	_ = conn.SetReadDeadline(time.Now().Add(replyTimeout))
	_, _, err = conn.ReadFrom(make([]byte, 1))
	var netErr net.Error
	require.Error(t, err)
	assert.False(t, errors.As(err, &netErr) && netErr.Timeout(), "the tunnel must close its sockets, got %v", err)
}

// Most servers' tunnels are IPv4 only. IPv6 datagrams for them are dropped, just as IPv6 TCP connections fail.
func TestListenUDP_TunnelWithoutIPv6(t *testing.T) {
	p := NewProxy()
	startTestTunnel(t, p, "0.0.0.0/0,::/0")

	_, err := listenUDP(p.tunnel(), true)
	assert.ErrorIs(t, err, errNoTunnelAddress)
}
