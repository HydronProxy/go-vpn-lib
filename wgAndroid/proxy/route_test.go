package proxy

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.zx2c4.com/wireguard/device"
)

type mockBaseDevice struct{}

func (mockBaseDevice) Up() error   { return nil }
func (mockBaseDevice) Down() error { return nil }

func TestRouteAction_Switching(t *testing.T) {
	modes := []EffectiveKillSwitchMode{EffectiveKillSwitchNone, EffectiveKillSwitchSoft, EffectiveKillSwitchHard}
	for _, mode := range modes {
		for _, inAllowed := range []bool{false, true} {
			for _, tunnelUp := range []bool{false, true} {
				act := routeAction(IntentSwitching, mode, inAllowed, tunnelUp)
				assert.Equal(t, Block, act, "switching must always block")
			}
		}
	}
}

func TestRouteAction_Disabled(t *testing.T) {
	assert.Equal(t, Block, routeAction(IntentDisabled, EffectiveKillSwitchHard, true, false))
	assert.Equal(t, Block, routeAction(IntentDisabled, EffectiveKillSwitchHard, false, false))

	assert.Equal(t, Direct, routeAction(IntentDisabled, EffectiveKillSwitchSoft, true, false))
	assert.Equal(t, Direct, routeAction(IntentDisabled, EffectiveKillSwitchSoft, false, false))
	assert.Equal(t, Direct, routeAction(IntentDisabled, EffectiveKillSwitchNone, true, false))
	assert.Equal(t, Direct, routeAction(IntentDisabled, EffectiveKillSwitchNone, false, false))
}

func TestRouteAction_Connected_InAllowed(t *testing.T) {
	assert.Equal(t, Tunnel, routeAction(IntentConnected, EffectiveKillSwitchNone, true, true))
	assert.Equal(t, Tunnel, routeAction(IntentConnected, EffectiveKillSwitchSoft, true, true))
	assert.Equal(t, Tunnel, routeAction(IntentConnected, EffectiveKillSwitchHard, true, true))

	assert.Equal(t, Direct, routeAction(IntentConnected, EffectiveKillSwitchNone, true, false))

	// Soft and Hard still route to the tunnel when it is down, which drops the traffic.
	assert.Equal(t, Tunnel, routeAction(IntentConnected, EffectiveKillSwitchSoft, true, false))
	assert.Equal(t, Tunnel, routeAction(IntentConnected, EffectiveKillSwitchHard, true, false))
}

func TestRouteAction_Connected_OutsideAllowed(t *testing.T) {
	assert.Equal(t, Direct, routeAction(IntentConnected, EffectiveKillSwitchNone, false, true))
	assert.Equal(t, Direct, routeAction(IntentConnected, EffectiveKillSwitchSoft, false, true))
	assert.Equal(t, Direct, routeAction(IntentConnected, EffectiveKillSwitchHard, false, true))

	assert.Equal(t, Block, routeAction(IntentConnected, EffectiveKillSwitchHard, false, false))

	assert.Equal(t, Direct, routeAction(IntentConnected, EffectiveKillSwitchSoft, false, false))
	assert.Equal(t, Direct, routeAction(IntentConnected, EffectiveKillSwitchNone, false, false))
}

func newConnectedManager(t *testing.T) *device.WireGuardStateManager {
	t.Helper()
	mgr := device.NewWireGuardStateManager(device.NewLogger(device.LogLevelSilent, ""), false)
	mgr.Start(mockBaseDevice{})
	t.Cleanup(mgr.Close)
	mgr.SetNetworkAvailable(true)

	// The handshake is dropped if it arrives before the network is marked available, so resend it until it lands.
	require.Eventually(t, func() bool {
		mgr.HandshakeStateChan <- device.HandshakeSuccess
		return mgr.CurrentState() == device.WireGuardConnected
	}, time.Second, 10*time.Millisecond)
	return mgr
}

func TestInAllowedRanges(t *testing.T) {
	tunnel := &TunnelHandle{
		allowedRanges: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")},
	}

	assert.True(t, tunnel.inAllowedRanges(netip.MustParseAddr("10.1.2.3")))
	assert.True(t, tunnel.inAllowedRanges(netip.MustParseAddr("fd00::2")))
	assert.False(t, tunnel.inAllowedRanges(netip.MustParseAddr("1.1.1.1")))
	assert.False(t, tunnel.inAllowedRanges(netip.MustParseAddr("2606:4700:4700::1111")))
}

func TestProxy_RouteFor(t *testing.T) {
	p := NewProxy()

	ip := netip.MustParseAddr("1.1.1.1")

	routeActionFor := func(target netip.Addr) Action {
		action, _ := p.routeFor(target)
		return action
	}

	tunnel := &TunnelHandle{
		manager:       newConnectedManager(t),
		allowedRanges: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	}
	p.activeTunnel = tunnel

	action, retTunnel := p.routeFor(netip.MustParseAddr("10.1.2.3"))
	assert.Equal(t, Tunnel, action)
	assert.Equal(t, tunnel, retTunnel)

	assert.Equal(t, Direct, routeActionFor(ip))

	// Switching overrides even a connected tunnel until it is cleared.
	p.SetSwitchingConnection(true)
	assert.Equal(t, Block, routeActionFor(netip.MustParseAddr("10.1.2.3")))
	p.SetSwitchingConnection(false)
	assert.Equal(t, Tunnel, routeActionFor(netip.MustParseAddr("10.1.2.3")))

	// Overlapping switches keep blocking until the last one ends.
	p.SetSwitchingConnection(true)
	p.SetSwitchingConnection(true)
	p.SetSwitchingConnection(false)
	assert.Equal(t, Block, routeActionFor(netip.MustParseAddr("10.1.2.3")))
	p.SetSwitchingConnection(false)
	assert.Equal(t, Tunnel, routeActionFor(netip.MustParseAddr("10.1.2.3")))
}

func TestProxy_RouteFor_FreshTunnelIsNotDisabled(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchSoft)

	// A tunnel that has not yet received any state change reports WireGuardDisabled.
	mgr := device.NewWireGuardStateManager(device.NewLogger(device.LogLevelSilent, ""), false)
	t.Cleanup(mgr.Close)
	require.Equal(t, device.WireGuardDisabled, mgr.CurrentState())

	p.activeTunnel = &TunnelHandle{
		manager:       mgr,
		allowedRanges: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")},
	}

	// It must still count as a connected intent, so traffic doesn't leak out directly.
	action, _ := p.routeFor(netip.MustParseAddr("1.1.1.1"))
	assert.Equal(t, Tunnel, action)
}
