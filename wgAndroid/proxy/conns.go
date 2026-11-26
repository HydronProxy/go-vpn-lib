package proxy

import (
	"net"
	"sync"
)

// connSet holds open connections, so that they can be closed by something other than their user.
type connSet struct {
	conns sync.Map // *trackedConn set
}

// trackedConn leaves its set on Close.
// It embeds the *net.TCPConn instead of a net.Conn so that go-socks5 can still half-close it.
type trackedConn struct {
	*net.TCPConn
	set *connSet
}

// add returns the connection to use from then on. A caller that races with closeIf has to check
// after adding whether the connection should have been closed, as closeIf may not have seen it.
func (s *connSet) add(conn *net.TCPConn) *trackedConn {
	tracked := &trackedConn{TCPConn: conn, set: s}
	s.conns.Store(tracked, struct{}{})
	return tracked
}

func (s *connSet) closeIf(shouldClose func(*trackedConn) bool) {
	s.conns.Range(func(key, _ any) bool {
		if conn := key.(*trackedConn); shouldClose(conn) {
			_ = conn.Close()
		}
		return true
	})
}

func (c *trackedConn) Close() error {
	c.set.conns.Delete(c)
	return c.TCPConn.Close()
}
