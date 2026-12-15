// Package guard is an HTTP transport for fetching addresses that strangers
// supply. It decides what may be opened, and it decides at the only moment
// that cannot be tricked: when the socket is about to connect.
//
// The rules, and where each is enforced:
//
//   - http and https only, ports 80 and 443 only, no user:password in the
//     address. RoundTrip checks these, and net/http calls RoundTrip once per
//     redirect hop, so a redirect gets no more trust than the first request.
//   - No private, loopback, link-local, metadata or otherwise special
//     address. DialContext resolves the name itself, refuses the host if any
//     answer is not public, and then dials the exact address it checked. The
//     name is never resolved a second time, so a DNS answer that changes
//     between the check and the connection (DNS rebinding) has no effect.
//   - A Control hook re-checks the address the kernel is about to connect to.
//     It should never fire; it is there so that a mistake in the code above
//     fails closed.
//   - Environment proxies are ignored, because a proxy would do its own
//     name resolution out of reach of these checks.
package guard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// Refusals. They are wrapped, so use errors.Is.
var (
	ErrScheme      = errors.New("only http and https links can be opened")
	ErrPort        = errors.New("only ports 80 and 443 can be opened")
	ErrCredentials = errors.New("links that contain a user name or password are refused")
	ErrAddress     = errors.New("the address is not on the public internet")
)

// Resolver turns a host name into addresses. *net.Resolver implements it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Policy says what a Transport may open. The zero value is the strict policy
// a public server needs.
type Policy struct {
	// AllowPrivate permits loopback and private addresses and any port, for
	// checking a development server from the same machine. Link-local
	// addresses, which include cloud metadata services, stay refused.
	AllowPrivate bool
	// Resolver defaults to net.DefaultResolver.
	Resolver Resolver

	// Dial replaces the network dialer, so tests can put a local server
	// behind a public address. It only ever sees addresses that passed.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Timeouts below the overall request deadline, so one slow stage cannot use
// the whole budget.
const (
	dialTimeout   = 5 * time.Second
	tlsTimeout    = 5 * time.Second
	headerTimeout = 8 * time.Second
	// maxHeaderBytes caps response headers; net/http's default is 10 MiB.
	maxHeaderBytes = 64 << 10
)

// Transport is an http.RoundTripper that enforces a Policy.
type Transport struct {
	policy Policy
	base   *http.Transport
}

// New returns a Transport for the policy.
func New(p Policy) *Transport {
	if p.Resolver == nil {
		p.Resolver = net.DefaultResolver
	}
	t := &Transport{policy: p}
	if t.policy.Dial == nil {
		d := &net.Dialer{Timeout: dialTimeout, Control: t.control}
		t.policy.Dial = d.DialContext
	}
	t.base = &http.Transport{
		Proxy:                  nil,
		DialContext:            t.dialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    tlsTimeout,
		ResponseHeaderTimeout:  headerTimeout,
		MaxResponseHeaderBytes: maxHeaderBytes,
		MaxIdleConns:           16,
		MaxIdleConnsPerHost:    2,
		IdleConnTimeout:        10 * time.Second,
	}
	return t
}

// RoundTrip checks the request's URL and sends it.
func (t *Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := t.CheckURL(r.URL); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(r)
}

// CheckURL applies the rules that need no name resolution. Callers can use it
// to refuse a link before spending anything on it.
func (t *Transport) CheckURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w (got %q)", ErrScheme, u.Scheme)
	}
	if u.User != nil {
		return ErrCredentials
	}
	if p := u.Port(); p != "" && p != "80" && p != "443" && !t.policy.AllowPrivate {
		return fmt.Errorf("%w (got %s)", ErrPort, p)
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return t.checkAddr(ip)
	}
	return nil
}

func (t *Transport) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else if ips, err = t.policy.Resolver.LookupNetIP(ctx, "ip", host); err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, &net.DNSError{Err: "no addresses", Name: host, IsNotFound: true}
	}
	// One bad answer refuses the host. Skipping it and using the others would
	// let a name that mixes public and private answers through.
	for _, ip := range ips {
		if err := t.checkAddr(ip); err != nil {
			return nil, err
		}
	}
	var firstErr error
	for _, ip := range ips {
		conn, err := t.policy.Dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		if firstErr == nil {
			firstErr = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, firstErr
}

// control runs after the socket is created and before it connects.
func (t *Transport) control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: unreadable address", ErrAddress)
	}
	if p := ap.Port(); p != 80 && p != 443 && !t.policy.AllowPrivate {
		return ErrPort
	}
	return t.checkAddr(ap.Addr())
}

// checkAddr deliberately leaves the address out of the error: the message can
// reach the person who pasted the link, and what a private name resolves to
// is none of their business.
func (t *Transport) checkAddr(ip netip.Addr) error {
	if t.policy.AllowPrivate && localDev(ip) {
		return nil
	}
	if !Public(ip) {
		return ErrAddress
	}
	return nil
}

// localDev reports whether ip is one a development server listens on.
func localDev(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || metadata[ip] {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

// metadata holds cloud metadata and host-agent addresses that a range check
// would miss or that AllowPrivate would otherwise open.
var metadata = map[netip.Addr]bool{
	netip.MustParseAddr("169.254.169.254"): true, // most clouds
	netip.MustParseAddr("168.63.129.16"):   true, // Azure host agent, inside public space
	netip.MustParseAddr("100.100.100.200"): true, // Alibaba Cloud
	netip.MustParseAddr("192.0.0.192"):     true, // Oracle Cloud
	netip.MustParseAddr("fd00:ec2::254"):   true, // AWS over IPv6
	netip.MustParseAddr("fd20:ce::254"):    true, // Google Cloud over IPv6
}

// blocked lists ranges from the IANA special-purpose registries that are not
// public hosts. IPv6 is the other way round: only 2000::/3 is allowed, and
// the IPv6 rows here are exceptions inside it.
var blocked = prefixes(
	"0.0.0.0/8",       // "this network"
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // carrier-grade NAT
	"127.0.0.0/8",     // loopback
	"169.254.0.0/16",  // link-local, including metadata services
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // documentation
	"192.88.99.0/24",  // retired 6to4 relays
	"192.168.0.0/16",  // private
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"224.0.0.0/4",     // multicast
	"240.0.0.0/4",     // reserved, and broadcast

	"2001::/23",     // IETF protocol assignments, including Teredo
	"2001:db8::/32", // documentation
	"2002::/16",     // 6to4, which embeds an IPv4 address
	"3fff::/20",     // documentation
)

var globalUnicast6 = netip.MustParsePrefix("2000::/3")

func prefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// Public reports whether ip is an ordinary public internet address.
func Public(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap() // ::ffff:127.0.0.1 is 127.0.0.1
	if metadata[ip] || (ip.Is6() && !globalUnicast6.Contains(ip)) {
		return false
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
