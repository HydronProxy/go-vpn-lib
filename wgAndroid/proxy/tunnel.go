package proxy

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ProtonVPN/go-vpn-lib/wgAndroid/dns"
	"github.com/ProtonVPN/go-vpn-lib/wgAndroid/shared"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/conn/server_name_utils"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

var (
	ErrNoSourceAddressSpecified = errors.New("no source address specified")
	ErrInvalidSourceAddress     = errors.New("invalid source address")
	ErrNoAllowedIPSpecified     = errors.New("no allowed ip specified")
	ErrInvalidAllowedIP         = errors.New("invalid allowed ip prefix")
)

type TunnelHandle struct {
	device        *device.Device
	manager       *device.WireGuardStateManager
	tnet          *netstack.Net
	localAddrs    []netip.Addr
	allowedRanges []netip.Prefix
	dnsUpstreams  []string
}

func parseAddrs(s string) ([]netip.Addr, error) {
	if s == "" {
		return nil, ErrNoSourceAddressSpecified
	}
	parts := strings.Split(s, ",")
	addrs := make([]netip.Addr, 0, len(parts))
	for _, raw := range parts {
		ip, err := netip.ParseAddr(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %q", ErrInvalidSourceAddress, raw)
		}
		addrs = append(addrs, ip.Unmap())
	}
	return addrs, nil
}

func parsePrefixes(s string) ([]netip.Prefix, error) {
	if s == "" {
		return nil, ErrNoAllowedIPSpecified
	}
	parts := strings.Split(s, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, raw := range parts {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %q", ErrInvalidAllowedIP, raw)
		}
		prefixes = append(prefixes, netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()))
	}
	return prefixes, nil
}

// StartTunnel accepts an empty dnsServers, in which case the DNS server keeps using its own upstreams.
func (p *Proxy) StartTunnel(interfaceName, settings, socketType, allowedSrcAddresses, allowedIps, dnsServers string, serverNameStrategy, mtu int32) error {
	localAddrs, err := parseAddrs(allowedSrcAddresses)
	if err != nil {
		return err
	}

	allowedRanges, err := parsePrefixes(allowedIps)
	if err != nil {
		return err
	}

	dnsUpstreams, err := dns.ParseUpstreams(dnsServers)
	if err != nil {
		return err
	}

	// closeRerouted is deferred first so that it runs after the unlock,
	// including when the old tunnel was stopped and the new one failed to start.
	defer p.closeRerouted()
	p.mu.Lock()
	defer p.mu.Unlock()

	p.stopTunnelLocked()

	tag := "WireGuard/GoBackend/" + interfaceName
	connLogger := conn.Logger{
		Verbosef: shared.NewAndroidDebugLogger(tag).Printf,
		Errorf:   shared.NewAndroidErrorLogger(tag).Printf,
	}
	logger := &device.Logger{Logger: connLogger}

	tun, tnet, err := netstack.CreateNetTUN(localAddrs, nil, int(mtu))
	if err != nil {
		logger.Errorf("CreateNetTUN: %v", err)
		return err
	}
	// Drop the EventUp that the netstack TUN queues when it is created. It would bring the device up before
	// IpcSet has finished configuring it, and the TCP/TLS bind panics if its receive routine starts before
	// the peer's endpoint is set. As with upstream's unmonitored TUN, the state manager brings the device up instead.
	<-tun.Events()

	// Sockets need no protection, because no VpnService routes them back into the tunnel.
	protectSocket := func(int) int { return 0 }

	manager := device.NewWireGuardStateManager(logger, socketType == "udp")
	stdNetBind := conn.CreateStdNetBind(socketType, server_name_utils.ServerNameStrategy(serverNameStrategy), &connLogger, manager.SocketErrChan, protectSocket)
	dev := device.NewDevice(tun, stdNetBind, logger, manager.HandshakeStateChan, allowedSrcAddresses)

	if err = dev.IpcSet(settings); err != nil {
		logger.Errorf("IpcSet: %v", err)
		dev.Close()
		manager.Close()
		return err
	}
	dev.DisableSomeRoamingForBrokenMobileSemantics()

	manager.Start(dev)
	p.activeTunnel = &TunnelHandle{
		device: dev, manager: manager, tnet: tnet, localAddrs: localAddrs, allowedRanges: allowedRanges, dnsUpstreams: dnsUpstreams,
	}
	return nil
}

func (p *Proxy) StopTunnel() {
	defer p.closeRerouted()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopTunnelLocked()
}

func (p *Proxy) stopTunnelLocked() {
	if p.activeTunnel != nil {
		p.activeTunnel.device.Close()
		p.activeTunnel.manager.Close()
		p.activeTunnel = nil
	}
}
