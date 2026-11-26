package proxy

import (
	"net/netip"

	"golang.zx2c4.com/wireguard/device"
)

// Intent is what the user or system wants of the VPN connection.
type Intent int32

const (
	IntentDisabled Intent = iota
	IntentConnected
	IntentSwitching
)

// EffectiveKillSwitchMode defines how traffic is handled when the VPN is not connected.
type EffectiveKillSwitchMode int32

const (
	EffectiveKillSwitchNone EffectiveKillSwitchMode = iota
	EffectiveKillSwitchSoft
	EffectiveKillSwitchHard
)

// Action defines the routing decision for a given network or DNS request.
type Action int32

const (
	Tunnel Action = iota
	Direct
	Block
)

func routeAction(intent Intent, mode EffectiveKillSwitchMode, inAllowed, tunnelUp bool) Action {
	switch intent {
	case IntentSwitching:
		return Block
	case IntentDisabled:
		if mode == EffectiveKillSwitchHard {
			return Block
		}
		return Direct
	case IntentConnected:
		if inAllowed {
			if !tunnelUp && mode == EffectiveKillSwitchNone {
				return Direct
			}
			return Tunnel
		}
		if !tunnelUp && mode == EffectiveKillSwitchHard {
			return Block
		}
		return Direct
	}
	return Block
}

// routeFor expects ip to be unmapped. The intent depends on whether a tunnel exists, not on its state,
// because a freshly started tunnel reports WireGuardDisabled until its first state change.
func (p *Proxy) routeFor(ip netip.Addr) (Action, *TunnelHandle) {
	tunnel := p.tunnel()

	intent := IntentDisabled
	inAllowed := false
	tunnelUp := false
	if tunnel != nil {
		intent = IntentConnected
		inAllowed = tunnel.inAllowedRanges(ip)
		tunnelUp = tunnel.manager.CurrentState() == device.WireGuardConnected
	}
	if p.isSwitching() {
		intent = IntentSwitching
	}

	mode := EffectiveKillSwitchMode(p.effectiveKillSwitchMode.Load())
	return routeAction(intent, mode, inAllowed, tunnelUp), tunnel
}

func (t *TunnelHandle) inAllowedRanges(ip netip.Addr) bool {
	for _, prefix := range t.allowedRanges {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}
