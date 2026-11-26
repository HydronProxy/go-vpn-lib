package wgAndroid

import (
	"net"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetVersion(t *testing.T) {
	v := GetVersion()
	assert.NotEmpty(t, v)
}

// freePort returns a port that was free a moment ago.
func freePort(t *testing.T) int32 {
	t.Helper()
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	require.NoError(t, ln.Close())
	return int32(port)
}

func assertListening(t *testing.T, port int32, listening bool) {
	t.Helper()
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
	if listening {
		require.NoError(t, err)
		_ = conn.Close()
	} else {
		assert.Error(t, err)
	}
}

// TestLifecycle only covers the global servers.
// What each call does is tested in the proxy and dns packages.
func TestLifecycle(t *testing.T) {
	proxyPort := freePort(t)
	require.NoError(t, StartProxy(proxyPort, "", ""))
	assertListening(t, proxyPort, true)

	dnsPort := freePort(t)
	require.NoError(t, StartDns(dnsPort))
	assertListening(t, dnsPort, true)

	assert.Equal(t, -1, GetState())

	StopDns()
	assertListening(t, dnsPort, false)

	StopProxy()
	assertListening(t, proxyPort, false)
}
