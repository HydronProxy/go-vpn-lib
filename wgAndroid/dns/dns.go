package dns

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"

	"github.com/miekg/dns"
)

var (
	ErrBootstrappingUnsupported = errors.New("upstream host must be an IP address")
)

type Dns struct {
	dial            func(context.Context, string, string) (net.Conn, error)
	tunnelUpstreams func() []string
	lookupNetIP     func(context.Context, string, string) ([]netip.Addr, error)

	// The upstreams have their own lock, because queries read them and Stop waits for running queries
	// while it holds mu.
	upstreamsMu sync.RWMutex
	upstreams   []string
	// upstreamsSet is false until SetUpstream succeeds, and queries for the upstreams are refused until then.
	upstreamsSet bool

	mu        sync.Mutex
	udpServer *dns.Server
	tcpServer *dns.Server
}

// NewDns takes tunnelUpstreams to look up the DNS servers of the active tunnel. When it returns any,
// they are used instead of the upstreams set by SetUpstream. If neither has any servers,
// queries are answered with lookupNetIP, which is expected to use the OS resolver.
func NewDns(dial func(context.Context, string, string) (net.Conn, error), tunnelUpstreams func() []string,
	lookupNetIP func(context.Context, string, string) ([]netip.Addr, error)) *Dns {
	return &Dns{
		dial:            dial,
		tunnelUpstreams: tunnelUpstreams,
		lookupNetIP:     lookupNetIP,
	}
}

// SetUpstream doesn't keep the previous upstreams on an error. Queries for them are refused instead.
func (d *Dns) SetUpstream(dnsServers string) error {
	targets, err := ParseUpstreams(dnsServers)

	d.upstreamsMu.Lock()
	d.upstreams = targets
	d.upstreamsSet = err == nil
	d.upstreamsMu.Unlock()
	return err
}

func normalizeUpstream(addr string) (string, error) {
	ip, err := netip.ParseAddr(addr)
	if err != nil || ip.Zone() != "" {
		return "", fmt.Errorf("%w: %q", ErrBootstrappingUnsupported, addr)
	}
	return netip.AddrPortFrom(ip.Unmap(), 53).String(), nil
}

// ParseUpstreams returns nil if dnsServers is empty.
func ParseUpstreams(dnsServers string) ([]string, error) {
	if dnsServers == "" {
		return nil, nil
	}
	parts := strings.Split(dnsServers, ",")
	targets := make([]string, 0, len(parts))
	for _, raw := range parts {
		target, err := normalizeUpstream(raw)
		if err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, nil
}
