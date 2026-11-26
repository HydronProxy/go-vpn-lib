package proxy

import (
	"context"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dialDirectClient(t *testing.T, p *Proxy) net.Conn {
	t.Helper()
	conn, err := p.dialClient(context.Background(), "tcp", startEchoServer(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.IsType(t, &trackedConn{}, conn)
	return conn
}

func isOpen(t *testing.T, conn net.Conn) bool {
	t.Helper()
	if _, err := conn.Write([]byte("ping")); err != nil {
		return false
	}
	buf := make([]byte, 16)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err := conn.Read(buf)
	return err == nil
}

func countDirect(p *Proxy) int {
	count := 0
	p.directConns.conns.Range(func(_, _ any) bool {
		count++
		return true
	})
	return count
}

func startTestTunnel(t *testing.T, p *Proxy, allowedIps string) {
	t.Helper()
	require.NoError(t, p.StartTunnel("test", "", "udp", "10.2.0.2", allowedIps, "", 0, 1420))
	t.Cleanup(p.StopTunnel)
}

func TestDirectConn_ClosedByHardKillSwitch(t *testing.T) {
	p := NewProxy()
	conn := dialDirectClient(t, p)
	assert.True(t, isOpen(t, conn))

	// Soft still routes this direct while there is no tunnel.
	p.SetKillSwitch(EffectiveKillSwitchSoft)
	assert.True(t, isOpen(t, conn))

	p.SetKillSwitch(EffectiveKillSwitchHard)
	assert.False(t, isOpen(t, conn))
	assert.Zero(t, countDirect(p))
}

func TestDirectConn_ClosedByTunnelStart(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchSoft)
	inRange := dialDirectClient(t, p)

	startTestTunnel(t, p, "127.0.0.0/8")

	assert.False(t, isOpen(t, inRange))
}

func TestDirectConn_ExcludedRangeSurvivesTunnelStart(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchSoft)
	excluded := dialDirectClient(t, p)

	startTestTunnel(t, p, "10.0.0.0/8")

	assert.True(t, isOpen(t, excluded))
}

// Under None, traffic stays direct until the tunnel is up, so starting a tunnel doesn't close the connection.
func TestDirectConn_NoneKeepsConnectionUntilTunnelUp(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchNone)
	conn := dialDirectClient(t, p)

	startTestTunnel(t, p, "127.0.0.0/8")

	assert.True(t, isOpen(t, conn))
}

// Under Hard, a tunnel that isn't up blocks excluded ranges, just as having no tunnel does.
func TestDirectConn_ExcludedRangeClosedByHardWhileTunnelDown(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchSoft)
	startTestTunnel(t, p, "10.0.0.0/8")
	excluded := dialDirectClient(t, p)
	assert.True(t, isOpen(t, excluded))

	p.SetKillSwitch(EffectiveKillSwitchHard)
	assert.False(t, isOpen(t, excluded))
}

func TestDirectConn_SwitchClosesWhatChanged(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchSoft)
	conn := dialDirectClient(t, p)

	// A switch blocks everything, so what it did to the route only becomes clear once it ends.
	p.SetSwitchingConnection(true)
	startTestTunnel(t, p, "127.0.0.0/8")
	assert.True(t, isOpen(t, conn))

	p.SetSwitchingConnection(false)
	assert.False(t, isOpen(t, conn))
}

func TestDirectConn_SwitchKeepsWhatStaysDirect(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchSoft)
	conn := dialDirectClient(t, p)

	p.SetSwitchingConnection(true)
	startTestTunnel(t, p, "10.0.0.0/8")
	p.SetSwitchingConnection(false)

	assert.True(t, isOpen(t, conn))
}

func TestDirectConn_UntrackedOnClose(t *testing.T) {
	p := NewProxy()
	conn := dialDirectClient(t, p)
	assert.Equal(t, 1, countDirect(p))

	require.NoError(t, conn.Close())
	assert.Zero(t, countDirect(p))
}

func TestDialClient_Refused(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchHard)

	_, err := p.dialClient(context.Background(), "tcp", startEchoServer(t))
	assert.ErrorIs(t, err, syscall.ECONNREFUSED)
	assert.Zero(t, countDirect(p))
}
