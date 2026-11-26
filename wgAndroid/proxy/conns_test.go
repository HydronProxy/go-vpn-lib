package proxy

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func addTestConn(t *testing.T, s *connSet) *trackedConn {
	t.Helper()
	conn, err := net.Dial("tcp", startEchoServer(t))
	require.NoError(t, err)
	tracked := s.add(conn.(*net.TCPConn))
	t.Cleanup(func() { _ = tracked.Close() })
	return tracked
}

func countConns(s *connSet) int {
	count := 0
	s.conns.Range(func(_, _ any) bool {
		count++
		return true
	})
	return count
}

func TestConnSet_CloseIfClosesOnlyMatches(t *testing.T) {
	var s connSet
	kept := addTestConn(t, &s)
	closed := addTestConn(t, &s)

	s.closeIf(func(conn *trackedConn) bool { return conn == closed })

	assert.True(t, isOpen(t, kept))
	assert.False(t, isOpen(t, closed))
	assert.Equal(t, 1, countConns(&s))
}

func TestConnSet_ConnLeavesOnClose(t *testing.T) {
	var s connSet
	conn := addTestConn(t, &s)
	assert.Equal(t, 1, countConns(&s))

	require.NoError(t, conn.Close())
	assert.Zero(t, countConns(&s))
}

// go-socks5 half-closes through the net.Conn it gets, which a wrapper that hides the *net.TCPConn would break.
func TestTrackedConn_CanHalfClose(t *testing.T) {
	var s connSet
	var conn net.Conn = addTestConn(t, &s)

	halfCloser, ok := conn.(interface{ CloseWrite() error })
	require.True(t, ok)
	require.NoError(t, halfCloser.CloseWrite())
}
