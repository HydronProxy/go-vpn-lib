package proxy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNoTunnel(t *testing.T) {
	p := NewProxy()

	// Calls that act on the tunnel must do nothing when there is no tunnel.
	assert.NotPanics(t, func() {
		p.SetNetworkAvailable(true)
		p.StopTunnel()
	})

	assert.Equal(t, -1, p.GetState())
	assert.Equal(t, "", p.GetConfig())
	assert.Nil(t, p.TunnelDnsUpstreams())
}

func TestTunnelDnsUpstreams_FollowRouting(t *testing.T) {
	p := NewProxy()
	// The tunnel has no peer, so it never comes up.
	require.NoError(t, p.StartTunnel("test", "", "udp", "10.2.0.2", "0.0.0.0/0", "10.2.0.1", 0, 1420))
	t.Cleanup(p.StopTunnel)

	// None routes direct until the tunnel is up.
	p.SetKillSwitch(EffectiveKillSwitchNone)
	assert.Nil(t, p.TunnelDnsUpstreams())

	// Soft and Hard keep traffic in the tunnel.
	p.SetKillSwitch(EffectiveKillSwitchSoft)
	assert.Equal(t, []string{"10.2.0.1:53"}, p.TunnelDnsUpstreams())
	p.SetKillSwitch(EffectiveKillSwitchHard)
	assert.Equal(t, []string{"10.2.0.1:53"}, p.TunnelDnsUpstreams())

	// Switching blocks everything.
	p.SetSwitchingConnection(true)
	assert.Nil(t, p.TunnelDnsUpstreams())
	p.SetSwitchingConnection(false)
}
