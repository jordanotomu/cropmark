package guard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublic(t *testing.T) {
	tests := []struct {
		ip   string
		want bool
	}{
		{"93.184.216.34", true},
		{"8.8.8.8", true},
		{"172.15.255.255", true},
		{"172.32.0.1", true},
		{"100.63.255.255", true},
		{"2606:2800:220:1:248:1893:25c8:1946", true},
		{"2a00:1450:4001:81b::200e", true},

		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"10.0.0.1", false},
		{"100.64.0.1", false},
		{"100.100.100.200", false},
		{"127.0.0.1", false},
		{"127.255.255.254", false},
		{"168.63.129.16", false},
		{"169.254.0.1", false},
		{"169.254.169.254", false},
		{"172.16.0.1", false},
		{"172.31.255.255", false},
		{"192.0.0.192", false},
		{"192.0.2.1", false},
		{"192.168.1.1", false},
		{"198.18.0.1", false},
		{"198.51.100.7", false},
		{"203.0.113.9", false},
		{"224.0.0.1", false},
		{"240.0.0.1", false},
		{"255.255.255.255", false},
		{"::", false},
		{"::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:169.254.169.254", false},
		{"::ffff:a00:1", false},
		{"::127.0.0.1", false},
		{"64:ff9b::7f00:1", false}, // NAT64 of 127.0.0.1
		{"fe80::1", false},
		{"fe80::1%en0", false},
		{"fc00::1", false},
		{"fd00:ec2::254", false},
		{"fec0::1", false},
		{"ff02::1", false},
		{"2001::1", false},          // Teredo
		{"2001:db8::1", false},      // documentation
		{"2002:7f00:1::1", false},   // 6to4 of 127.0.0.1
		{"2002:a9fe:a9fe::", false}, // 6to4 of 169.254.169.254
	}
	for _, tt := range tests {
		if got := Public(netip.MustParseAddr(tt.ip)); got != tt.want {
			t.Errorf("Public(%s) = %v, want %v", tt.ip, got, tt.want)
		}
	}
	if Public(netip.Addr{}) {
		t.Error("the zero address must not be public")
	}
}

func TestCheckURL(t *testing.T) {
	tests := []struct {
		url     string
		private bool
		want    error
	}{
		{"https://example.com/", false, nil},
		{"http://example.com:80/", false, nil},
		{"https://example.com:443/", false, nil},
		{"http://example.com:443/", false, nil},
		{"ftp://example.com/", false, ErrScheme},
		{"file:///etc/passwd", false, ErrScheme},
		{"gopher://example.com/", false, ErrScheme},
		{"javascript:alert(1)", false, ErrScheme},
		{"http://example.com:22/", false, ErrPort},
		{"http://example.com:8080/", false, ErrPort},
		{"http://example.com:080/", false, ErrPort},
		{"http://example.com:0/", false, ErrPort},
		{"https://user:pass@example.com/", false, ErrCredentials},
		{"https://example.com@evil.example/", false, ErrCredentials},
		{"http://127.0.0.1/", false, ErrAddress},
		{"http://[::1]/", false, ErrAddress},
		{"http://[::ffff:7f00:1]/", false, ErrAddress},
		{"http://169.254.169.254/latest/meta-data/", false, ErrAddress},

		{"http://127.0.0.1:3000/", true, nil},
		{"http://192.168.1.20:8080/", true, nil},
		{"http://169.254.169.254/latest/meta-data/", true, ErrAddress},
		{"http://[fe80::1]/", true, ErrAddress},
		{"http://[fd00:ec2::254]/", true, ErrAddress},
		{"http://0.0.0.0/", true, ErrAddress},
		{"file:///etc/passwd", true, ErrScheme},
	}
	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatal(err)
		}
		if got := New(Policy{AllowPrivate: tt.private}).CheckURL(u); !errors.Is(got, tt.want) {
			t.Errorf("CheckURL(%s, private=%v) = %v, want %v", tt.url, tt.private, got, tt.want)
		}
	}
}

// fakeDNS answers from a table. A name with several answer sets moves to the
// next one on each lookup, which is how a rebinding attack behaves.
type fakeDNS struct {
	mu      sync.Mutex
	answers map[string][][]string
	lookups map[string]int
}

func (f *fakeDNS) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sets, ok := f.answers[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	if f.lookups == nil {
		f.lookups = map[string]int{}
	}
	n := min(f.lookups[host], len(sets)-1)
	f.lookups[host]++
	var out []netip.Addr
	for _, s := range sets[n] {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

const publicIP = "93.184.216.34"

// rig is a client whose dials to publicIP land on a local test server, so the
// policy can be exercised end to end without the network.
type rig struct {
	dns    *fakeDNS
	client *http.Client
	dialed []string
	hits   atomic.Int32
}

func newRig(t *testing.T, answers map[string][][]string, h http.HandlerFunc) *rig {
	t.Helper()
	r := &rig{dns: &fakeDNS{answers: answers}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.hits.Add(1)
		h(w, req)
	}))
	t.Cleanup(srv.Close)
	var mu sync.Mutex
	tr := New(Policy{Resolver: r.dns, Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		r.dialed = append(r.dialed, addr)
		mu.Unlock()
		if !strings.HasPrefix(addr, publicIP+":") {
			return nil, fmt.Errorf("test dialer reached a non-public address: %s", addr)
		}
		return net.Dial("tcp", srv.Listener.Addr().String())
	}})
	r.client = &http.Client{Transport: tr, Timeout: 5 * time.Second}
	return r
}

func (r *rig) get(u string) error {
	resp, err := r.client.Get(u)
	if err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	return err
}

func TestRefusesPrivateAnswers(t *testing.T) {
	for name, answer := range map[string][]string{
		"loopback":       {"127.0.0.1"},
		"private":        {"10.1.2.3"},
		"metadata":       {"169.254.169.254"},
		"mapped v4":      {"::ffff:192.168.0.1"},
		"mixed, private": {publicIP, "10.0.0.5"},
		"private first":  {"::1", publicIP},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, map[string][][]string{"inside.example": {answer}}, func(http.ResponseWriter, *http.Request) {})
			err := r.get("http://inside.example/")
			if !errors.Is(err, ErrAddress) {
				t.Errorf("err = %v, want ErrAddress", err)
			}
			if len(r.dialed) != 0 || r.hits.Load() != 0 {
				t.Errorf("a connection was opened: %v", r.dialed)
			}
			for _, ip := range answer {
				if err != nil && strings.Contains(err.Error(), ip) {
					t.Errorf("the error reveals what the name resolves to: %v", err)
				}
			}
		})
	}
}

// The name is public when checked and private a moment later. The transport
// must look it up once and connect to the address it checked.
func TestDNSRebinding(t *testing.T) {
	r := newRig(t, map[string][][]string{"rebind.example": {{publicIP}, {"127.0.0.1"}}},
		func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })
	if err := r.get("http://rebind.example/"); err != nil {
		t.Fatal(err)
	}
	if got := r.dns.lookups["rebind.example"]; got != 1 {
		t.Errorf("looked the name up %d times for one connection, want 1", got)
	}
	if len(r.dialed) != 1 || r.dialed[0] != publicIP+":80" {
		t.Errorf("dialed %v, want the checked address only", r.dialed)
	}
	// A new connection looks again, sees the private answer and refuses.
	r.client.CloseIdleConnections()
	r.client.Transport.(*Transport).base.CloseIdleConnections()
	if err := r.get("http://rebind.example/"); !errors.Is(err, ErrAddress) {
		t.Errorf("second connection: err = %v, want ErrAddress", err)
	}
}

func TestRedirectsAreChecked(t *testing.T) {
	tests := map[string]struct {
		to   string
		want error
	}{
		"to loopback":          {"http://127.0.0.1/admin", ErrAddress},
		"to metadata":          {"http://169.254.169.254/latest/meta-data/", ErrAddress},
		"to a private name":    {"http://inside.example/", ErrAddress},
		"to another port":      {"http://start.example:6379/", ErrPort},
		"to another scheme":    {"ftp://start.example/", ErrScheme},
		"to file":              {"file:///etc/passwd", ErrScheme},
		"with a user name":     {"http://root@start.example/", ErrCredentials},
		"to IPv6 loopback":     {"http://[::1]/", ErrAddress},
		"to a rebinding name":  {"http://rebind.example/", ErrAddress},
		"to an allowed target": {"http://start.example/end", nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, map[string][][]string{
				"start.example":  {{publicIP}},
				"inside.example": {{"10.0.0.1"}},
				"rebind.example": {{"127.0.0.1"}},
			}, func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/" {
					http.Redirect(w, req, tt.to, http.StatusFound)
				}
			})
			err := r.get("http://start.example/")
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			want := int32(1)
			if tt.want == nil {
				want = 2
			}
			if got := r.hits.Load(); got != want {
				t.Errorf("server saw %d requests, want %d", got, want)
			}
		})
	}
}

// The connect-time check runs on the real dialer, so this test uses it: the
// resolver's answer passes nothing, and even a direct dial is refused.
func TestControlRefusesAtConnectTime(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	tr := New(Policy{})
	_, err := tr.policy.Dial(context.Background(), "tcp", srv.Listener.Addr().String())
	if !errors.Is(err, ErrPort) && !errors.Is(err, ErrAddress) {
		t.Errorf("dial = %v, want a refusal", err)
	}
	for addr, want := range map[string]error{
		"127.0.0.1:80":       ErrAddress,
		"[::1]:443":          ErrAddress,
		"93.184.216.34:22":   ErrPort,
		"93.184.216.34:443":  nil,
		"not an address":     ErrAddress,
		"169.254.169.254:80": ErrAddress,
	} {
		if err := tr.control("tcp", addr, nil); !errors.Is(err, want) {
			t.Errorf("control(%s) = %v, want %v", addr, err, want)
		}
	}
	if hits.Load() != 0 {
		t.Error("the server was reached")
	}
}

// Spellings of 127.0.0.1 that only some resolvers understand. Whatever the
// system resolver makes of them, the result must not be a connection.
func TestObscureLoopbackSpellings(t *testing.T) {
	c := &http.Client{Transport: New(Policy{}), Timeout: 2 * time.Second}
	for _, h := range []string{"localhost", "127.1", "2130706433", "0x7f000001", "0177.0.0.1", "0", "[::]", "[::ffff:127.0.0.1]"} {
		resp, err := c.Get("http://" + h + "/")
		if err == nil {
			resp.Body.Close()
			t.Errorf("%s was opened", h)
		}
	}
}

func TestAllowPrivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "dev") }))
	defer srv.Close()
	open := &http.Client{Transport: New(Policy{AllowPrivate: true})}
	resp, err := open.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if _, err := (&http.Client{Transport: New(Policy{})}).Get(srv.URL); err == nil {
		t.Error("the default policy opened a loopback server")
	}
	if _, err := open.Get("http://169.254.169.254/"); !errors.Is(err, ErrAddress) {
		t.Errorf("metadata with AllowPrivate: %v, want ErrAddress", err)
	}
}

func TestIgnoresProxyEnvironment(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	if New(Policy{}).base.Proxy != nil {
		t.Error("a proxy would resolve names outside these checks")
	}
}

func TestHeaderLimit(t *testing.T) {
	r := newRig(t, map[string][][]string{"big.example": {{publicIP}}}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Big", strings.Repeat("a", 2*maxHeaderBytes))
	})
	if err := r.get("http://big.example/"); err == nil {
		t.Error("an oversized header was accepted")
	}
}
