package wgAndroid

import (
	"runtime/debug"
	"strings"

	"github.com/ProtonVPN/go-vpn-lib/localAgent"
	"github.com/ProtonVPN/go-vpn-lib/wgAndroid/dns"
	"github.com/ProtonVPN/go-vpn-lib/wgAndroid/proxy"
)

var proxyServer = proxy.NewProxy()
var dnsServer = dns.NewDns(proxyServer.Dial, proxyServer.TunnelDnsUpstreams, proxyServer.LookupNetIP)

// The local agent lives inside the tunnel, and without a VpnService the system network can't reach it.
// It therefore dials through the tunnel directly.
func init() {
	localAgent.SetDialer(proxyServer.DialTunnel)
}

// StartProxy disables authentication when both username and password are empty.
func StartProxy(port int32, username, password string) error {
	return proxyServer.Start(port, username, password)
}

func StopProxy() {
	proxyServer.Stop()
}

func StartTunnel(interfaceName, settings, socketType, allowedSrcAddresses, allowedIps, dnsServers string, serverNameStrategy, mtu int32) error {
	return proxyServer.StartTunnel(interfaceName, settings, socketType, allowedSrcAddresses, allowedIps, dnsServers, serverNameStrategy, mtu)
}

func StopTunnel() {
	proxyServer.StopTunnel()
}

func GetConfig() string {
	return proxyServer.GetConfig()
}

func SetNetworkAvailable(available bool) {
	proxyServer.SetNetworkAvailable(available)
}

// gomobile only binds constants of basic types, so these mirror the typed constants in the proxy package.

// Kill switch modes for SetKillSwitch.
const (
	KillSwitchNone = int32(proxy.EffectiveKillSwitchNone)
	KillSwitchSoft = int32(proxy.EffectiveKillSwitchSoft)
	KillSwitchHard = int32(proxy.EffectiveKillSwitchHard)
)

func SetKillSwitch(mode int32) {
	proxyServer.SetKillSwitch(proxy.EffectiveKillSwitchMode(mode))
}

func SetSwitchingConnection(switching bool) {
	proxyServer.SetSwitchingConnection(switching)
}

func GetState() int {
	return proxyServer.GetState()
}

// StartDns fails only if the port can't be used.
func StartDns(port int32) error {
	return dnsServer.Start(port)
}

func StopDns() {
	dnsServer.Stop()
}

// SetDnsUpstream takes the DNS servers to use when there is no tunnel or the tunnel has none.
// If dnsServers is empty too, queries are answered by the OS resolver instead.
// Until a call succeeds, including after one fails, those queries are refused.
func SetDnsUpstream(dnsServers string) error {
	return dnsServer.SetUpstream(dnsServers)
}

func GetVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, dep := range info.Deps {
		if dep.Path == "golang.zx2c4.com/wireguard" {
			parts := strings.Split(dep.Version, "-")
			if len(parts) == 3 && len(parts[2]) == 12 {
				return parts[2][:7]
			}
			return dep.Version
		}
	}
	return "unknown"
}
