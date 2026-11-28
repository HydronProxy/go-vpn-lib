package proxy

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"

	"github.com/things-go/go-socks5"
	"github.com/things-go/go-socks5/statute"
)

var (
	ErrFQDNUnsupported = errors.New("fqdn destinations are not supported")
)

// go-socks5 resolves domain name (FQDN) destinations before running any middleware or handler,
// so the resolver is the only place to reject them. The client receives RepHostUnreachable.
type blockedResolver struct{}

func (blockedResolver) Resolve(ctx context.Context, name string) (context.Context, net.IP, error) {
	return ctx, nil, ErrFQDNUnsupported
}

// rejectCommand has to replace the handler instead of being a middleware,
// because a middleware that returns nil falls through to the default handler.
func rejectCommand(ctx context.Context, writer io.Writer, req *socks5.Request) error {
	return socks5.SendReply(writer, statute.RepCommandNotSupported, nil)
}

func (p *Proxy) Start(port int32, username, password string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.stopLocked()

	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)})
	if err != nil {
		return err
	}

	opts := []socks5.Option{
		socks5.WithBindHandle(rejectCommand),
		socks5.WithAssociateHandle(p.handleAssociate),
		socks5.WithResolver(blockedResolver{}),
		socks5.WithDial(p.dialClient),
	}
	if username != "" || password != "" {
		opts = append(opts, socks5.WithCredential(socks5.StaticCredentials{username: password}))
	}

	tracking := &trackingListener{TCPListener: listener}
	p.listener = tracking
	go func() { _ = socks5.NewServer(opts...).Serve(tracking) }()
	return nil
}

// trackingListener closes its accepted connections on Close, which go-socks5 doesn't, so sessions end with the server.
type trackingListener struct {
	*net.TCPListener

	closed atomic.Bool
	conns  connSet
}

func (l *trackingListener) Accept() (net.Conn, error) {
	conn, err := l.AcceptTCP()
	if err != nil {
		return nil, err
	}

	tracked := l.conns.add(conn)
	// Close may have run since AcceptTCP returned, before it could see this connection.
	if l.closed.Load() {
		_ = tracked.Close()
		return nil, net.ErrClosed
	}
	return tracked, nil
}

func (l *trackingListener) Close() error {
	l.closed.Store(true)
	err := l.TCPListener.Close()
	l.conns.closeIf(func(*trackedConn) bool { return true })
	return err
}

func (p *Proxy) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
}

func (p *Proxy) stopLocked() {
	if p.listener != nil {
		_ = p.listener.Close()
		p.listener = nil
	}
}
