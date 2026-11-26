package dns

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Start keeps the upstreams, which only SetUpstream changes, so that it fails only if the port can't be used.
func (d *Dns) Start(port int32) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.stopLocked()

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)})
	if err != nil {
		return err
	}
	actualPort := udpConn.LocalAddr().(*net.UDPAddr).Port

	tcpListener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: actualPort})
	if err != nil {
		_ = udpConn.Close()
		return err
	}

	udpServer := &dns.Server{PacketConn: udpConn, Net: "udp", Handler: dns.HandlerFunc(d.handleDNS)}
	tcpServer := &dns.Server{Listener: tcpListener, Net: "tcp", Handler: dns.HandlerFunc(d.handleDNS)}
	go func() { _ = udpServer.ActivateAndServe() }()
	go func() { _ = tcpServer.ActivateAndServe() }()

	d.udpServer = udpServer
	d.tcpServer = tcpServer
	return nil
}

func (d *Dns) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
}

func (d *Dns) stopLocked() {
	if d.udpServer == nil {
		return
	}
	// Shutdown does nothing before ActivateAndServe has run, so also close the sockets.
	// This releases them and makes a late ActivateAndServe exit right away.
	_ = d.udpServer.Shutdown()
	_ = d.tcpServer.Shutdown()
	_ = d.udpServer.PacketConn.Close()
	_ = d.tcpServer.Listener.Close()
	d.udpServer = nil
	d.tcpServer = nil
}

func (d *Dns) handleDNS(w dns.ResponseWriter, req *dns.Msg) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	d.upstreamsMu.RLock()
	upstreams, upstreamsSet := d.upstreams, d.upstreamsSet
	d.upstreamsMu.RUnlock()
	if tunnelUpstreams := d.tunnelUpstreams(); len(tunnelUpstreams) > 0 {
		upstreams, upstreamsSet = tunnelUpstreams, true
	}

	if !upstreamsSet {
		_ = w.WriteMsg(new(dns.Msg).SetRcode(req, dns.RcodeRefused))
		return
	}
	if len(upstreams) == 0 {
		_ = w.WriteMsg(d.resolveSystem(ctx, req))
		return
	}

	network := w.RemoteAddr().Network()

	udpSize := uint16(dns.MinMsgSize)
	if opt := req.IsEdns0(); opt != nil && opt.UDPSize() > udpSize {
		udpSize = opt.UDPSize()
	}

	deadline, _ := ctx.Deadline()
	var resp *dns.Msg

	for i, target := range upstreams {
		// Split the time left between the remaining upstreams, so a dead one can't starve the rest.
		timeout := min(upstreamTimeout, time.Until(deadline)/time.Duration(len(upstreams)-i))
		r, err := d.exchange(ctx, timeout, network, target, req, udpSize)
		if err != nil {
			continue
		}

		resp = r
		if r.Rcode != dns.RcodeServerFailure && r.Rcode != dns.RcodeRefused {
			break
		}
	}

	if resp == nil {
		resp = new(dns.Msg).SetRcode(req, dns.RcodeServerFailure)
	}

	_ = w.WriteMsg(resp)
}

// upstreamTimeout matches miekg/dns's default read timeout.
const upstreamTimeout = 2 * time.Second

func (d *Dns) exchange(ctx context.Context, timeout time.Duration, network, target string, req *dns.Msg, udpSize uint16) (*dns.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := d.dial(ctx, network, target)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	r, _, err := (&dns.Client{}).ExchangeWithConnContext(ctx, req, &dns.Conn{Conn: conn, UDPSize: udpSize})
	return r, err
}

// systemTTL is the TTL for answers from the OS resolver, which doesn't report one.
const systemTTL = 60

// resolveSystem answers A and AAAA queries, the only types the OS resolver can look up.
func (d *Dns) resolveSystem(ctx context.Context, req *dns.Msg) *dns.Msg {
	// Set the recursion available flag up front, since the OS resolver recurses.
	// SetReply and SetRcode leave it unchanged.
	resp := &dns.Msg{MsgHdr: dns.MsgHdr{RecursionAvailable: true}}
	if len(req.Question) != 1 {
		return resp.SetRcode(req, dns.RcodeFormatError)
	}
	q := req.Question[0]
	if q.Qclass != dns.ClassINET {
		return resp.SetRcode(req, dns.RcodeNotImplemented)
	}

	var network string
	switch q.Qtype {
	case dns.TypeA:
		network = "ip4"
	case dns.TypeAAAA:
		network = "ip6"
	default:
		return resp.SetRcode(req, dns.RcodeNotImplemented)
	}

	addrs, err := d.lookupNetIP(ctx, network, strings.TrimSuffix(q.Name, "."))
	var dnsErr *net.DNSError
	if err != nil && !(errors.As(err, &dnsErr) && dnsErr.IsNotFound) {
		return resp.SetRcode(req, dns.RcodeServerFailure)
	}

	// The OS resolver can't tell a missing name from a missing record type, so both get an empty answer.
	// NXDOMAIN would tell the client that the name doesn't exist at all, even if it has addresses of the other family.
	resp.SetReply(req)
	hdr := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET, Ttl: systemTTL}
	for _, addr := range addrs {
		addr = addr.Unmap()
		if q.Qtype == dns.TypeA && addr.Is4() {
			resp.Answer = append(resp.Answer, &dns.A{Hdr: hdr, A: addr.AsSlice()})
		} else if q.Qtype == dns.TypeAAAA && addr.Is6() {
			resp.Answer = append(resp.Answer, &dns.AAAA{Hdr: hdr, AAAA: addr.AsSlice()})
		}
	}
	return resp
}
