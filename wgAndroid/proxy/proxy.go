package proxy

import (
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
)

type Proxy struct {
	mu sync.RWMutex

	listener     net.Listener
	activeTunnel *TunnelHandle
	directConns  connSet

	effectiveKillSwitchMode atomic.Int32
	switchingHolds          atomic.Int32
}

func NewProxy() *Proxy {
	return &Proxy{}
}

func (p *Proxy) tunnel() *TunnelHandle {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.activeTunnel
}

func (p *Proxy) SetNetworkAvailable(available bool) {
	if tunnel := p.tunnel(); tunnel != nil {
		tunnel.manager.SetNetworkAvailable(available)
	}
}

func (p *Proxy) SetKillSwitch(mode EffectiveKillSwitchMode) {
	p.effectiveKillSwitchMode.Store(int32(mode))
	p.closeRerouted()
}

// SetSwitchingConnection blocks traffic until every call with true has been matched by one with false.
// Calls nest because the connection manager and a reconnecting backend can overlap.
func (p *Proxy) SetSwitchingConnection(switching bool) {
	if switching {
		p.switchingHolds.Add(1)
	} else {
		p.switchingHolds.Add(-1)
	}
	p.closeRerouted()
}

func (p *Proxy) isSwitching() bool {
	return p.switchingHolds.Load() > 0
}

// GetState blocks until the tunnel state changes.
// Like upstream WgGetState, it returns -1 when there is no tunnel, which ends the caller's monitoring loop.
func (p *Proxy) GetState() int {
	tunnel := p.tunnel()
	if tunnel == nil {
		return -1
	}
	state := tunnel.manager.GetState()
	p.closeRerouted()
	return int(state)
}

func (p *Proxy) GetConfig() string {
	tunnel := p.tunnel()
	if tunnel == nil {
		return ""
	}
	settings, _ := tunnel.device.IpcGet()
	return settings
}

// TunnelDnsUpstreams returns the active tunnel's DNS servers as host:port targets, or nil if there are none
// or none is routed through the tunnel, as before the handshake without a kill switch.
func (p *Proxy) TunnelDnsUpstreams() []string {
	tunnel := p.tunnel()
	if tunnel == nil {
		return nil
	}
	for _, upstream := range tunnel.dnsUpstreams {
		if action, _ := p.routeFor(netip.MustParseAddrPort(upstream).Addr()); action == Tunnel {
			return tunnel.dnsUpstreams
		}
	}
	return nil
}
