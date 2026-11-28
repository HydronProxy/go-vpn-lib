package proxy

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/things-go/go-socks5/statute"
	"golang.org/x/net/proxy"
)

func startEchoServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				break
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()
	return ln.Addr().String()
}

func TestProxy_Socks5Server_Lifecycle(t *testing.T) {
	p := NewProxy()

	err := p.Start(0, "", "")
	require.NoError(t, err)

	addr := p.listener.Addr().String()
	conn, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	_ = conn.Close()

	p.Stop()
	assert.Nil(t, p.listener)
	_, err = net.Dial("tcp", addr)
	assert.Error(t, err)
}

func TestProxy_Socks5_StopClosesSessions(t *testing.T) {
	echoAddr := startEchoServer(t)
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchNone)

	openSession := func() net.Conn {
		socksDialer, err := proxy.SOCKS5("tcp", p.listener.Addr().String(), nil, proxy.Direct)
		require.NoError(t, err)
		conn, err := socksDialer.Dial("tcp", echoAddr)
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		require.True(t, isOpen(t, conn))
		return conn
	}

	// Restarting with new credentials ends old sessions.
	require.NoError(t, p.Start(0, "", ""))
	conn := openSession()
	require.NoError(t, p.Start(0, "user", "pass"))
	assert.False(t, isOpen(t, conn))

	require.NoError(t, p.Start(0, "", ""))
	conn = openSession()
	p.Stop()
	assert.False(t, isOpen(t, conn))
}

func TestProxy_Socks5_BlocksFQDN(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchNone)

	err := p.Start(0, "", "")
	require.NoError(t, err)
	defer p.Stop()

	socksDialer, err := proxy.SOCKS5("tcp", p.listener.Addr().String(), nil, proxy.Direct)
	require.NoError(t, err)

	_, err = socksDialer.Dial("tcp", "example.com:80")
	assert.Error(t, err, "SOCKS5 must reject domain names via blockedResolver")
}

// socksRequest sends a SOCKS5 request and returns its connection, with a 2 s deadline for the reply.
func socksRequest(t *testing.T, p *Proxy, command byte, port uint16) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", p.listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	// Negotiate the no-authentication method.
	_, err = conn.Write([]byte{statute.VersionSocks5, 1, statute.MethodNoAuth})
	require.NoError(t, err)
	method := make([]byte, 2)
	_, err = io.ReadFull(conn, method)
	require.NoError(t, err)

	// Send the command with destination 0.0.0.0 and the given port.
	_, err = conn.Write([]byte{statute.VersionSocks5, command, 0, statute.ATYPIPv4, 0, 0, 0, 0, byte(port >> 8), byte(port)})
	require.NoError(t, err)
	return conn
}

func TestProxy_Socks5_RejectsBind(t *testing.T) {
	p := NewProxy()

	err := p.Start(0, "", "")
	require.NoError(t, err)
	defer p.Stop()

	conn := socksRequest(t, p, statute.CommandBind, 0)
	reply := make([]byte, 10)
	_, err = io.ReadFull(conn, reply)
	require.NoError(t, err)
	assert.Equal(t, byte(statute.RepCommandNotSupported), reply[1])

	// The server must close the connection instead of continuing with the default handler.
	_, err = conn.Read(make([]byte, 1))
	assert.ErrorIs(t, err, io.EOF)
}

func TestProxy_Socks5_KillSwitchBlocks(t *testing.T) {
	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchHard)

	err := p.Start(0, "", "")
	require.NoError(t, err)
	defer p.Stop()

	socksDialer, err := proxy.SOCKS5("tcp", p.listener.Addr().String(), nil, proxy.Direct)
	require.NoError(t, err)

	_, err = socksDialer.Dial("tcp", "1.1.1.1:80")
	assert.Error(t, err, "hard kill switch when disabled must block connections")
}

func TestProxy_Socks5_Auth(t *testing.T) {
	echoAddr := startEchoServer(t)

	p := NewProxy()
	p.SetKillSwitch(EffectiveKillSwitchNone)

	err := p.Start(0, "testuser", "secretpass")
	require.NoError(t, err)
	defer p.Stop()

	unauthDialer, err := proxy.SOCKS5("tcp", p.listener.Addr().String(), nil, proxy.Direct)
	require.NoError(t, err)
	_, err = unauthDialer.Dial("tcp", echoAddr)
	assert.Error(t, err, "unauthenticated request to authenticated proxy must fail")

	badAuth := &proxy.Auth{User: "testuser", Password: "wrongpassword"}
	badDialer, err := proxy.SOCKS5("tcp", p.listener.Addr().String(), badAuth, proxy.Direct)
	require.NoError(t, err)
	_, err = badDialer.Dial("tcp", echoAddr)
	assert.Error(t, err, "wrong credentials must fail")

	// Valid credentials must succeed.
	goodAuth := &proxy.Auth{User: "testuser", Password: "secretpass"}
	authDialer, err := proxy.SOCKS5("tcp", p.listener.Addr().String(), goodAuth, proxy.Direct)
	require.NoError(t, err)

	conn, err := authDialer.Dial("tcp", echoAddr)
	require.NoError(t, err)
	defer conn.Close()

	msg := []byte("authenticated ping")
	_, err = conn.Write(msg)
	require.NoError(t, err)

	buf := make([]byte, 1024)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := conn.Read(buf)
	require.NoError(t, err)
	assert.Equal(t, msg, buf[:n])
}
