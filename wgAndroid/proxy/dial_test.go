package proxy

import (
	"context"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDial_InvalidAddr(t *testing.T) {
	p := NewProxy()

	// A hostname instead of IP:port.
	_, err := p.Dial(context.Background(), "tcp", "example.com:80")
	assert.Error(t, err)

	// A missing port.
	_, err = p.Dial(context.Background(), "tcp", "1.1.1.1")
	assert.Error(t, err)

	// An empty string.
	_, err = p.Dial(context.Background(), "tcp", "")
	assert.Error(t, err)
}

func TestDial_Direct(t *testing.T) {
	echoAddr := startEchoServer(t)

	_, port, err := net.SplitHostPort(echoAddr)
	require.NoError(t, err)

	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchNone)

	// Connect through the IPv4-mapped IPv6 address ::ffff:127.0.0.1:<port>.
	conn, err := p.Dial(context.Background(), "tcp", "[::ffff:127.0.0.1]:"+port)
	require.NoError(t, err)
	defer conn.Close()

	_, err = conn.Write([]byte("ping"))
	require.NoError(t, err)

	buf := make([]byte, 16)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := conn.Read(buf)
	require.NoError(t, err)
	assert.Equal(t, "ping", string(buf[:n]))
}

func TestDial_KillSwitchBlocked(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchHard)

	_, err := p.Dial(context.Background(), "tcp", "1.1.1.1:80")
	assert.ErrorIs(t, err, syscall.ECONNREFUSED)
}

func TestDialTunnel_NoTunnelRefused(t *testing.T) {
	echoAddr := startEchoServer(t)

	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchNone)

	// Dial would connect directly here, but DialTunnel must refuse.
	_, err := p.DialTunnel(context.Background(), "tcp", echoAddr)
	assert.ErrorIs(t, err, syscall.ECONNREFUSED)
}

func TestLookupNetIP_Direct(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchSoft)

	// An IP literal resolves without touching the network.
	addrs, err := p.LookupNetIP(context.Background(), "ip4", "127.0.0.1")
	require.NoError(t, err)
	require.Len(t, addrs, 1)
	assert.Equal(t, netip.MustParseAddr("127.0.0.1"), addrs[0].Unmap())
}

func TestLookupNetIP_KillSwitchBlocked(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchHard)

	_, err := p.LookupNetIP(context.Background(), "ip4", "127.0.0.1")
	assert.ErrorIs(t, err, syscall.ECONNREFUSED)
}
