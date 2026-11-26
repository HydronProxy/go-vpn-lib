package proxy

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ProtonVPN/go-vpn-lib/wgAndroid/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseAddrs(t *testing.T) {
	_, err := parseAddrs("")
	assert.ErrorIs(t, err, ErrNoSourceAddressSpecified)

	addrs, err := parseAddrs("10.2.0.2")
	require.NoError(t, err)
	require.Len(t, addrs, 1)
	assert.Equal(t, netip.MustParseAddr("10.2.0.2"), addrs[0])

	// Several valid IPs without spaces.
	addrs, err = parseAddrs("10.2.0.2,fd00::2,192.168.1.5")
	require.NoError(t, err)
	require.Len(t, addrs, 3)
	assert.Equal(t, netip.MustParseAddr("10.2.0.2"), addrs[0])
	assert.Equal(t, netip.MustParseAddr("fd00::2"), addrs[1])
	assert.Equal(t, netip.MustParseAddr("192.168.1.5"), addrs[2])

	// An IPv4-mapped IPv6 address is unmapped.
	addrs, err = parseAddrs("::ffff:10.2.0.2")
	require.NoError(t, err)
	require.Len(t, addrs, 1)
	assert.Equal(t, netip.MustParseAddr("10.2.0.2"), addrs[0])

	// Whitespace around entries makes the whole parse fail.
	_, err = parseAddrs(" 10.2.0.2 , fd00::2 ")
	assert.ErrorIs(t, err, ErrInvalidSourceAddress)

	// One malformed entry makes the whole parse fail.
	_, err = parseAddrs("10.2.0.2,bad-addr")
	assert.ErrorIs(t, err, ErrInvalidSourceAddress)
}

func TestParsePrefixes(t *testing.T) {
	_, err := parsePrefixes("")
	assert.ErrorIs(t, err, ErrNoAllowedIPSpecified)

	prefixes, err := parsePrefixes("0.0.0.0/0")
	require.NoError(t, err)
	require.Len(t, prefixes, 1)
	assert.Equal(t, netip.MustParsePrefix("0.0.0.0/0"), prefixes[0])

	// Several valid prefixes without spaces.
	prefixes, err = parsePrefixes("10.0.0.0/8,::/0,192.168.0.0/16")
	require.NoError(t, err)
	require.Len(t, prefixes, 3)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/8"), prefixes[0])
	assert.Equal(t, netip.MustParsePrefix("::/0"), prefixes[1])
	assert.Equal(t, netip.MustParsePrefix("192.168.0.0/16"), prefixes[2])

	// Whitespace around entries makes the whole parse fail.
	_, err = parsePrefixes(" 10.0.0.0/8 , ::/0 ")
	assert.ErrorIs(t, err, ErrInvalidAllowedIP)

	// One malformed entry makes the whole parse fail.
	_, err = parsePrefixes("10.0.0.0/8,999.999.0.0/16")
	assert.ErrorIs(t, err, ErrInvalidAllowedIP)
}

func TestStartTunnel_ValidationErrors(t *testing.T) {
	p := NewProxy()

	// Invalid source addresses.
	err := p.StartTunnel("test", "", "udp", "invalid-ip", "0.0.0.0/0", "", 0, 1420)
	assert.ErrorIs(t, err, ErrInvalidSourceAddress)

	// Invalid allowed IPs.
	err = p.StartTunnel("test", "", "udp", "10.0.0.2", "not-a-prefix", "", 0, 1420)
	assert.ErrorIs(t, err, ErrInvalidAllowedIP)

	// Invalid DNS servers.
	err = p.StartTunnel("test", "", "udp", "10.0.0.2", "0.0.0.0/0", "dns.google", 0, 1420)
	assert.ErrorIs(t, err, dns.ErrBootstrappingUnsupported)
	assert.Nil(t, p.TunnelDnsUpstreams())
}

func TestStartTunnel_TcpDeviceWaitsForConfig(t *testing.T) {
	// The endpoint isn't listening, since only starting the device matters here.
	settings := "private_key=" + strings.Repeat("11", 32) + "\n" +
		"public_key=" + strings.Repeat("22", 32) + "\n" +
		"endpoint=127.0.0.1:9\nallowed_ip=0.0.0.0/0\n"
	p := NewProxy()
	defer p.StopTunnel()

	// A device that comes up before its peer is configured panics in the TCP bind's receive routine.
	// The panic depends on timing, so start the tunnel many times.
	for i := 0; i < 300; i++ {
		require.NoError(t, p.StartTunnel("test", settings, "tcp", "10.2.0.2", "0.0.0.0/0", "", 0, 1420))
	}
	// The state manager must still bring the configured device up.
	p.SetNetworkAvailable(true)
}
