package dns

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockResponseWriter struct {
	remoteAddr net.Addr
	msg        *dns.Msg
}

func (m *mockResponseWriter) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53}
}
func (m *mockResponseWriter) RemoteAddr() net.Addr        { return m.remoteAddr }
func (m *mockResponseWriter) WriteMsg(msg *dns.Msg) error { m.msg = msg; return nil }
func (m *mockResponseWriter) Write([]byte) (int, error)   { return 0, nil }
func (m *mockResponseWriter) Close() error                { return nil }
func (m *mockResponseWriter) TsigStatus() error           { return nil }
func (m *mockResponseWriter) TsigTimersOnly(bool)         {}
func (m *mockResponseWriter) Hijack()                     {}

func noTunnel() []string { return nil }

func newMockDNSConn(t *testing.T, replyFn func(req *dns.Msg) *dns.Msg) net.Conn {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
	})
	go func() {
		dnsConn := &dns.Conn{Conn: serverConn}
		req, err := dnsConn.ReadMsg()
		if err == nil {
			if resp := replyFn(req); resp != nil {
				_ = dnsConn.WriteMsg(resp)
			}
		}
	}()
	return clientConn
}

func answerA(ip string) func(req *dns.Msg) *dns.Msg {
	return func(req *dns.Msg) *dns.Msg {
		resp := new(dns.Msg)
		resp.SetReply(req)
		resp.Answer = append(resp.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: req.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300},
			A:   net.ParseIP(ip).To4(),
		})
		return resp
	}
}

// query sends a question for example.com as if it came from a client connected over network ("udp" or "tcp").
func query(t *testing.T, d *Dns, network string, qtype uint16) *dns.Msg {
	t.Helper()
	var remoteAddr net.Addr = &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}
	if network == "tcp" {
		remoteAddr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}
	}
	w := &mockResponseWriter{remoteAddr: remoteAddr}
	req := new(dns.Msg)
	req.SetQuestion("example.com.", qtype)
	d.handleDNS(w, req)
	require.NotNil(t, w.msg)
	return w.msg
}

func TestDns_SetUpstream_Invalid(t *testing.T) {
	var dialed []string
	mockDial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, net.ErrClosed
	}
	var tunnel []string
	d := NewDns(mockDial, func() []string { return tunnel }, nil)

	// Nothing is set yet.
	assert.Equal(t, dns.RcodeRefused, query(t, d, "udp", dns.TypeA).Rcode)

	// An invalid list replaces the old one.
	require.NoError(t, d.SetUpstream("1.1.1.1"))
	assert.ErrorIs(t, d.SetUpstream("dns.google"), ErrBootstrappingUnsupported)
	assert.Equal(t, dns.RcodeRefused, query(t, d, "udp", dns.TypeA).Rcode)
	assert.Empty(t, dialed)

	// The tunnel's servers still work.
	tunnel = []string{"10.2.0.1:53"}
	query(t, d, "udp", dns.TypeA)
	assert.Equal(t, []string{"10.2.0.1:53"}, dialed)
}

func TestDns_Server_Lifecycle(t *testing.T) {
	d := NewDns(nil, nil, nil)

	err := d.Start(0)
	require.NoError(t, err)

	udpServer := d.udpServer
	require.NotNil(t, udpServer)

	// Update the upstreams in place, without restarting the server.
	err = d.SetUpstream("9.9.9.9")
	require.NoError(t, err)
	assert.Same(t, udpServer, d.udpServer)
	assert.Equal(t, []string{"9.9.9.9:53"}, d.upstreams)

	d.Stop()
	assert.Nil(t, d.udpServer)
	assert.Nil(t, d.tcpServer)
}

func TestDns_Server_ImmediateRestartOnSamePort(t *testing.T) {
	d := NewDns(nil, nil, nil)

	err := d.Start(0)
	require.NoError(t, err)
	port := int32(d.udpServer.PacketConn.LocalAddr().(*net.UDPAddr).Port)

	// Stopping before the serving goroutines have run must still release the sockets.
	for i := 0; i < 20; i++ {
		d.Stop()
		err = d.Start(port)
		require.NoError(t, err)
	}
	d.Stop()
}

func TestDns_HandleDNS_Forward(t *testing.T) {
	// Queries are forwarded over the same transport (UDP or TCP) that the client used.
	for _, network := range []string{"udp", "tcp"} {
		t.Run(network, func(t *testing.T) {
			clientConn := newMockDNSConn(t, answerA("93.184.216.34"))

			mockDial := func(ctx context.Context, dialNetwork, addr string) (net.Conn, error) {
				assert.Equal(t, network, dialNetwork)
				assert.Equal(t, "1.1.1.1:53", addr)
				return clientConn, nil
			}

			d := NewDns(mockDial, noTunnel, nil)
			require.NoError(t, d.SetUpstream("1.1.1.1"))

			resp := query(t, d, network, dns.TypeA)
			assert.Equal(t, dns.RcodeSuccess, resp.Rcode)
			assert.Len(t, resp.Answer, 1)
		})
	}
}

func TestDns_HandleDNS_UpstreamSelection(t *testing.T) {
	tests := []struct {
		name       string
		tunnel     []string
		upstreams  string
		wantDialed []string
		wantLookup bool
	}{
		{"tunnel DNS servers override the upstreams", []string{"10.2.0.1:53"}, "1.1.1.1", []string{"10.2.0.1:53"}, false},
		{"tunnel DNS servers without upstreams", []string{"10.2.0.1:53"}, "", []string{"10.2.0.1:53"}, false},
		{"tunnel without DNS servers", []string{}, "1.1.1.1", []string{"1.1.1.1:53"}, false},
		{"upstreams without a tunnel", nil, "1.1.1.1", []string{"1.1.1.1:53"}, false},
		{"neither passes through to the OS resolver", nil, "", nil, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var dialed []string
			mockDial := func(ctx context.Context, network, addr string) (net.Conn, error) {
				dialed = append(dialed, addr)
				return nil, net.ErrClosed
			}
			lookedUp := false
			mockLookup := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
				lookedUp = true
				return nil, nil
			}

			d := NewDns(mockDial, func() []string { return tc.tunnel }, mockLookup)
			require.NoError(t, d.SetUpstream(tc.upstreams))

			query(t, d, "udp", dns.TypeA)
			assert.Equal(t, tc.wantDialed, dialed)
			assert.Equal(t, tc.wantLookup, lookedUp)
		})
	}
}

func TestDns_HandleDNS_FailoverOnServfail(t *testing.T) {
	c1 := newMockDNSConn(t, func(req *dns.Msg) *dns.Msg {
		resp := new(dns.Msg)
		resp.SetRcode(req, dns.RcodeServerFailure)
		return resp
	})
	c2 := newMockDNSConn(t, answerA("1.2.3.4"))

	mockDial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "1.1.1.1:53" {
			return c1, nil
		}
		return c2, nil
	}

	d := NewDns(mockDial, noTunnel, nil)
	require.NoError(t, d.SetUpstream("1.1.1.1,8.8.8.8"))

	resp := query(t, d, "udp", dns.TypeA)
	assert.Equal(t, dns.RcodeSuccess, resp.Rcode)
	assert.Len(t, resp.Answer, 1)
}

func TestDns_HandleDNS_FailoverAfterTimeout(t *testing.T) {
	// Upstreams that block until the deadline, like a TCP dial to a dead server, must leave time for the last.
	c := newMockDNSConn(t, answerA("1.2.3.4"))
	mockDial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "8.8.8.8:53" {
			return c, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}

	d := NewDns(mockDial, noTunnel, nil)
	require.NoError(t, d.SetUpstream("1.1.1.1,9.9.9.9,8.8.8.8"))

	resp := query(t, d, "tcp", dns.TypeA)
	assert.Equal(t, dns.RcodeSuccess, resp.Rcode)
	assert.Len(t, resp.Answer, 1)
}

func TestDns_HandleDNS_AllUpstreamsFail(t *testing.T) {
	mockDial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return nil, net.ErrClosed
	}

	d := NewDns(mockDial, noTunnel, nil)
	require.NoError(t, d.SetUpstream("1.1.1.1,8.8.8.8"))

	resp := query(t, d, "udp", dns.TypeA)
	assert.Equal(t, dns.RcodeServerFailure, resp.Rcode)
}

func TestDns_HandleDNS_SystemResolver(t *testing.T) {
	var lookups []string
	mockLookup := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		lookups = append(lookups, network+" "+host)
		// The OS resolver returns IPv4 addresses in their 16-byte form.
		return []netip.Addr{
			netip.MustParseAddr("::ffff:93.184.216.34"),
			netip.MustParseAddr("2606:2800:220:1::248"),
		}, nil
	}

	d := NewDns(nil, noTunnel, mockLookup)
	require.NoError(t, d.SetUpstream(""))

	resp := query(t, d, "udp", dns.TypeA)
	assert.Equal(t, dns.RcodeSuccess, resp.Rcode)
	assert.True(t, resp.RecursionAvailable)
	require.Len(t, resp.Answer, 1)
	a := resp.Answer[0].(*dns.A)
	assert.Equal(t, "example.com.", a.Hdr.Name)
	assert.Equal(t, "93.184.216.34", a.A.String())

	resp = query(t, d, "udp", dns.TypeAAAA)
	assert.Equal(t, dns.RcodeSuccess, resp.Rcode)
	require.Len(t, resp.Answer, 1)
	assert.Equal(t, "2606:2800:220:1::248", resp.Answer[0].(*dns.AAAA).AAAA.String())

	assert.Equal(t, []string{"ip4 example.com", "ip6 example.com"}, lookups)

	// The OS resolver can only look up A and AAAA records, so other types are not implemented.
	lookups = nil
	resp = query(t, d, "udp", dns.TypeTXT)
	assert.Equal(t, dns.RcodeNotImplemented, resp.Rcode)
	assert.Empty(t, lookups)
}

func TestDns_HandleDNS_SystemResolverErrors(t *testing.T) {
	var lookupErr error
	mockLookup := func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		return nil, lookupErr
	}

	d := NewDns(nil, noTunnel, mockLookup)
	require.NoError(t, d.SetUpstream(""))

	// A missing name or record type gives an empty answer, not NXDOMAIN.
	lookupErr = &net.DNSError{Err: "no such host", Name: "example.com", IsNotFound: true}
	resp := query(t, d, "udp", dns.TypeA)
	assert.Equal(t, dns.RcodeSuccess, resp.Rcode)
	assert.Empty(t, resp.Answer)

	// Any other failure, such as a lookup refused by the kill switch, gives SERVFAIL.
	lookupErr = errors.New("connection refused")
	resp = query(t, d, "udp", dns.TypeA)
	assert.Equal(t, dns.RcodeServerFailure, resp.Rcode)
	assert.True(t, resp.RecursionAvailable)
}

// Stop holds mu while it waits for the running queries, so a query that takes mu deadlocks with it.
func TestDns_HandleDNS_DoesNotTakeServerLock(t *testing.T) {
	d := NewDns(nil, noTunnel, nil)

	d.mu.Lock()
	defer d.mu.Unlock()

	answered := make(chan struct{})
	go func() {
		w := &mockResponseWriter{remoteAddr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}}
		d.handleDNS(w, new(dns.Msg).SetQuestion("example.com.", dns.TypeA))
		close(answered)
	}()

	select {
	case <-answered:
	case <-time.After(2 * time.Second):
		t.Fatal("the query waited for the server lock")
	}
}
