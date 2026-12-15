package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"image"
	"image/jpeg"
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

	"github.com/jordanotomu/cropmark/internal/guard"
)

const publicIP = "93.184.216.34"

// dns answers from a table. An unknown name does not exist.
type dns map[string]string

func (d dns) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	ip, ok := d[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, Server: "10.9.8.7:53", IsNotFound: true}
	}
	return []netip.Addr{netip.MustParseAddr(ip)}, nil
}

// site is a pretend internet: every public name reaches the same handler.
type site struct {
	h    *Handler
	hits atomic.Int32
}

func newSite(t *testing.T, names dns, serve http.HandlerFunc, change ...func(*Config)) *site {
	t.Helper()
	s := &site{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		serve(w, r)
	}))
	t.Cleanup(srv.Close)
	cfg := Config{Version: "test", policy: guard.Policy{Resolver: names, Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !strings.HasPrefix(addr, publicIP+":") {
			t.Errorf("dialed %s, which is not public", addr)
		}
		return net.Dial("tcp", srv.Listener.Addr().String())
	}}}
	for _, f := range change {
		f(&cfg)
	}
	s.h = New(cfg)
	return s
}

func (s *site) get(link string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/?url="+url.QueryEscape(link), nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

func jpegOf(w, h int) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil)
	return b.Bytes()
}

const tags = `<!doctype html><title>Field Notes</title><meta name="theme-color" content="#336">
<meta property="og:type" content="website"><meta property="og:url" content="http://ok.example/">
<meta property="og:title" content="Field Notes"><meta property="og:description" content="Notes from the field.">
<meta property="og:image" content="%s"><meta name="twitter:card" content="summary_large_image">
<body>SECRET-BODY-TEXT <!-- SECRET-COMMENT --></body>`

func serve(img string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".jpg") || r.URL.Path == "/favicon.ico" {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(jpegOf(1200, 630))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, tags, img)
	}
}

func want(t *testing.T, w *httptest.ResponseRecorder, status int, parts ...string) {
	t.Helper()
	if w.Code != status {
		t.Errorf("status %d, want %d", w.Code, status)
	}
	for _, p := range parts {
		if !strings.Contains(w.Body.String(), p) {
			t.Errorf("page lacks %q", p)
		}
	}
}

func TestCheck(t *testing.T) {
	s := newSite(t, dns{"ok.example": publicIP}, serve("http://ok.example/og.jpg"))
	w := s.get("http://ok.example/")
	want(t, w, 200, "<!doctype html>", "Field Notes", "data:image/jpeg;base64,", `value="http://ok.example/"`, "Facebook")
	if got := w.Header().Get("X-Cropmark-Read"); got != "" {
		t.Errorf("X-Cropmark-Read = %q for a page that was read", got)
	}
	part := s.get("http://ok.example/", "X-Cropmark-Part", "main")
	if strings.Contains(part.Body.String(), "<!doctype") || !strings.Contains(part.Body.String(), "Field Notes") {
		t.Error("the fragment should be the result alone")
	}
}

func TestFirstScreen(t *testing.T) {
	s := newSite(t, nil, serve(""))
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	want(t, w, 200, "Paste a link to see its preview in six apps.", "What each app needs", "your-picture.jpg")
	if s.hits.Load() != 0 {
		t.Error("the first screen fetched something")
	}
}

// Each refused link must reach nothing, say why in plain words, and not
// repeat what a private name resolves to.
func TestRefusesUnsafeLinks(t *testing.T) {
	names := dns{"inside.example": "10.0.0.5", "meta.example": "169.254.169.254", "ok.example": publicIP}
	tests := map[string]struct {
		link   string
		status int
		say    string
	}{
		"loopback":        {"http://127.0.0.1/", 400, "not on the public internet"},
		"loopback IPv6":   {"http://[::1]/", 400, "not on the public internet"},
		"metadata":        {"http://169.254.169.254/latest/meta-data/", 400, "not on the public internet"},
		"private range":   {"http://192.168.1.1/", 400, "not on the public internet"},
		"private name":    {"http://inside.example/", 200, "not on the public internet"},
		"metadata name":   {"https://meta.example/", 200, "not on the public internet"},
		"port":            {"http://ok.example:22/", 400, "unusual port"},
		"file":            {"file:///etc/passwd", 400, "not a web link"},
		"gopher":          {"gopher://ok.example/", 400, "not a web link"},
		"credentials":     {"http://user:hunter2@ok.example/", 400, "user name or password"},
		"nonsense":        {"http://", 400, "does not look like a link"},
		"spaces":          {"not a link at all", 400, "does not look like a link"},
		"javascript":      {"javascript://x/%0aalert(1)", 400, "not a web link"},
		"too long":        {"http://ok.example/" + strings.Repeat("a", 3000), 400, "does not look like a link"},
		"unknown name":    {"https://nowhere.example/", 200, "could not be found"},
		"control letters": {"http://ok.example/\x00\x1b", 400, "does not look like a link"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, names, serve(""))
			w := s.get(tt.link)
			want(t, w, tt.status, tt.say, `aria-invalid="true"`)
			if s.hits.Load() != 0 {
				t.Error("a request was sent")
			}
			if w.Header().Get("X-Cropmark-Read") != "no" {
				t.Error("the script is not told that the link could not be read")
			}
			for _, leak := range []string{"10.0.0.5", "10.9.8.7", "dial", "lookup"} {
				if strings.Contains(w.Body.String(), leak) {
					t.Errorf("the page reveals %q", leak)
				}
			}
		})
	}
}

// The page is public but points its picture and icon inward.
func TestRefusesUnsafePictures(t *testing.T) {
	for _, img := range []string{"http://127.0.0.1:8080/x.jpg", "http://inside.example/x.jpg", "http://169.254.169.254/x.jpg", "file:///etc/passwd", "http://ok.example/jump.jpg"} {
		t.Run(img, func(t *testing.T) {
			s := newSite(t, dns{"ok.example": publicIP, "inside.example": "10.0.0.5"}, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/jump.jpg" {
					http.Redirect(w, r, "http://inside.example/x.jpg", http.StatusFound)
					return
				}
				serve(img)(w, r)
			})
			w := s.get("http://ok.example/")
			want(t, w, 200)
			if strings.Contains(w.Body.String(), "<image ") {
				t.Error("a picture from a private address was shown")
			}
			if strings.Contains(w.Body.String(), "10.0.0.5") {
				t.Error("the page reveals what a private name resolves to")
			}
		})
	}
}

func TestRedirects(t *testing.T) {
	var loop atomic.Int32
	s := newSite(t, dns{"ok.example": publicIP, "inside.example": "10.0.0.5"}, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/in":
			http.Redirect(w, r, "http://inside.example/admin", http.StatusFound)
		case "/port":
			http.Redirect(w, r, "http://ok.example:6379/", http.StatusFound)
		case "/loop":
			loop.Add(1)
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	})
	want(t, s.get("http://ok.example/in"), 200, "not on the public internet")
	want(t, s.get("http://ok.example/port"), 200, "unusual port")
	want(t, s.get("http://ok.example/loop"), 200, "keeps redirecting")
	if n := loop.Load(); n > maxRedirects+1 {
		t.Errorf("followed %d redirects, limit %d", n, maxRedirects)
	}
}

func TestNeverReturnsTheBody(t *testing.T) {
	s := newSite(t, dns{"ok.example": publicIP}, serve("http://ok.example/og.jpg"))
	if b := s.get("http://ok.example/").Body.String(); strings.Contains(b, "SECRET") {
		t.Error("page text reached the response")
	}
	// Not HTML at all: a config file, say.
	s = newSite(t, dns{"ok.example": publicIP}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "password = SECRET")
	})
	if b := s.get("http://ok.example/").Body.String(); strings.Contains(b, "SECRET") {
		t.Error("a text file reached the response")
	}
	// A picture address that serves something else.
	s = newSite(t, dns{"ok.example": publicIP}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/secret.jpg" {
			w.Header().Set("Content-Type", "image/jpeg")
			fmt.Fprint(w, "SECRET")
			return
		}
		serve("http://ok.example/secret.jpg")(w, r)
	})
	if b := s.get("http://ok.example/").Body.String(); strings.Contains(b, "SECRET") || strings.Contains(b, "U0VDUkVU") {
		t.Error("the bytes of a file that is not a picture reached the response")
	}
}

func TestPageSizeCap(t *testing.T) {
	// 200 MB of zeros that compress to about 200 KB.
	var bomb bytes.Buffer
	z := gzip.NewWriter(&bomb)
	chunk := make([]byte, 1<<20)
	fmt.Fprint(z, "<title>big</title>")
	for range 200 {
		z.Write(chunk)
	}
	z.Close()
	s := newSite(t, dns{"ok.example": publicIP}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(bomb.Bytes())
	})
	w := s.get("http://ok.example/")
	want(t, w, 200, "body exceeded the read limit")

	// Tags worth megabytes are cut before they are echoed.
	s = newSite(t, dns{"ok.example": publicIP}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		big := strings.Repeat("y", 1<<20)
		fmt.Fprintf(w, `<title>%s</title><meta property="og:url" content="http://ok.example/%s"><meta name="theme-color" content="%s">`, big, big, big)
	})
	if n := s.get("http://ok.example/").Body.Len(); n > 200_000 {
		t.Errorf("a page with megabyte tags produced a %d byte response", n)
	}
}

func TestTimeCap(t *testing.T) {
	release := make(chan struct{})
	s := newSite(t, dns{"ok.example": publicIP}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>slow")
		w.(http.Flusher).Flush()
		<-release // headers arrived, the body never ends
	})
	defer close(release)
	s.h.timeout = 300 * time.Millisecond
	start := time.Now()
	want(t, s.get("http://ok.example/"), 200, "took too long to answer")
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestClientLimit(t *testing.T) {
	names := dns{}
	for i := range 60 {
		names[fmt.Sprintf("s%d.example", i)] = publicIP
	}
	s := newSite(t, names, serve(""), func(c *Config) {
		c.ClientIP = func(r *http.Request) string { return r.Header.Get("X-Test-IP") }
	})
	stopped := time.Now()
	s.h.clients.now = func() time.Time { return stopped }
	for i := range clientBurst {
		if w := s.get(fmt.Sprintf("http://s%d.example/", i), "X-Test-IP", "198.51.100.1"); w.Code != 200 {
			t.Fatalf("check %d: status %d", i, w.Code)
		}
	}
	before := s.hits.Load()
	w := s.get("http://s40.example/", "X-Test-IP", "198.51.100.1")
	want(t, w, http.StatusTooManyRequests, "a lot of checks")
	if w.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	if s.hits.Load() != before {
		t.Error("a limited check still opened the link")
	}
	want(t, s.get("http://s41.example/", "X-Test-IP", "198.51.100.2"), 200)
}

func TestTargetLimit(t *testing.T) {
	var n atomic.Int32
	s := newSite(t, dns{"victim.example": publicIP}, serve(""), func(c *Config) {
		c.ClientIP = func(*http.Request) string { return fmt.Sprintf("198.51.100.%d", n.Add(1)) }
	})
	stopped := time.Now()
	s.h.targets.now = func() time.Time { return stopped }
	for i := range targetBurst {
		if w := s.get("http://victim.example/"); w.Code != 200 {
			t.Fatalf("check %d: status %d", i, w.Code)
		}
	}
	want(t, s.get("http://VICTIM.example/?x=1"), http.StatusTooManyRequests, "has been checked a lot")
}

func TestConcurrencyCap(t *testing.T) {
	release := make(chan struct{})
	var running, most atomic.Int32
	names := dns{}
	for i := range 2 * atOnce {
		names[fmt.Sprintf("s%d.example", i)] = publicIP
	}
	s := newSite(t, names, func(w http.ResponseWriter, _ *http.Request) {
		n := running.Add(1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		<-release
		running.Add(-1)
	})
	s.h.timeout = 2 * time.Second // so waiting for a slot gives up after 200ms
	var wg sync.WaitGroup
	var busy atomic.Int32
	for i := range 2 * atOnce {
		wg.Go(func() {
			if s.get(fmt.Sprintf("http://s%d.example/", i)).Code == http.StatusServiceUnavailable {
				busy.Add(1)
			}
		})
	}
	time.Sleep(time.Second)
	close(release)
	wg.Wait()
	if most.Load() > atOnce || busy.Load() != atOnce {
		t.Errorf("%d ran at once and %d were turned away, want %d and %d", most.Load(), busy.Load(), atOnce, atOnce)
	}
}

func TestOnlyVisitsStartChecks(t *testing.T) {
	tests := map[string]struct {
		header  []string
		private bool
		status  int
		ran     bool
	}{
		"typed or opened from a bookmark": {[]string{"Sec-Fetch-Site", "none", "Sec-Fetch-Dest", "document"}, false, 200, true},
		"the page's own script":           {[]string{"Sec-Fetch-Site", "same-origin", "Sec-Fetch-Dest", "empty"}, false, 200, true},
		"a link on another site":          {[]string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "document"}, false, 200, true},
		"an image on another site":        {[]string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "image"}, false, 403, false},
		"a frame on another site":         {[]string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "iframe"}, false, 403, false},
		"a script on another site":        {[]string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "empty"}, false, 403, false},
		"prefetch":                        {[]string{"Sec-Purpose", "prefetch;prerender"}, false, 403, false},
		"cropmark checking cropmark":      {[]string{"User-Agent", "cropmark/1.0 (+https://github.com/jordanotomu/cropmark)"}, false, 403, false},
		"a link, on a private server":     {[]string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "document"}, true, 200, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, dns{"ok.example": publicIP}, serve(""), func(c *Config) { c.AllowPrivate = tt.private })
			w := s.get("http://ok.example/", tt.header...)
			want(t, w, tt.status)
			if ran := s.hits.Load() > 0; ran != tt.ran {
				t.Errorf("ran = %v, want %v", ran, tt.ran)
			}
		})
	}
}

func TestLoopbackHost(t *testing.T) {
	s := newSite(t, nil, serve(""), func(c *Config) { c.LoopbackHost = true })
	for host, want := range map[string]int{
		"127.0.0.1:8097": 200, "localhost:8097": 200, "[::1]:8097": 200, "x.localhost": 200,
		"evil.example": 421, "evil.example:8097": 421, "127.0.0.1.evil.example": 421, "": 421,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("Host %q: %d, want %d", host, w.Code, want)
		}
	}
}

func TestHeadersAndAssets(t *testing.T) {
	s := newSite(t, nil, serve(""))
	get := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	home := get("GET", "/")
	for _, d := range []string{"default-src 'none'", "script-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(home.Header().Get("Content-Security-Policy"), d) {
			t.Errorf("CSP lacks %s", d)
		}
	}
	// The policy forbids inline code and styles, so the page must hold none.
	for _, bad := range []string{"<style", " style=", "onclick=", "javascript:"} {
		if strings.Contains(home.Body.String(), bad) {
			t.Errorf("page contains %q, which the policy blocks", bad)
		}
	}
	for path, mime := range map[string]string{"/page.css": "text/css", "/app.js": "text/javascript", "/schibsted-grotesk.woff2": "font/woff2", "/icon.png": "image/png", "/card.png": "image/png"} {
		if w := get("GET", path); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) || w.Body.Len() == 0 {
			t.Errorf("%s: %d %s %d bytes", path, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
	}
	for _, path := range []string{"/nope", "/page.css/..", "/assets/gen.go", "//", "/%2e%2e/etc/passwd"} {
		if w := get("GET", path); w.Code != 404 {
			t.Errorf("%s: %d, want 404", path, w.Code)
		}
	}
	if w := get("POST", "/"); w.Code != 405 {
		t.Errorf("POST: %d", w.Code)
	}
	if w := get("HEAD", "/"); w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d with %d bytes", w.Code, w.Body.Len())
	}
}

func TestHostileTagsAreEscaped(t *testing.T) {
	s := newSite(t, dns{"ok.example": publicIP}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		evil := `&quot;&gt;&lt;/mark&gt;&lt;img src=x onerror=alert(1)&gt;&lt;script&gt;alert(2)&lt;/script&gt;`
		fmt.Fprintf(w, `<title>%[1]s</title><meta property="og:title" content="%[1]s"><meta property="og:description" content="%[1]s">
<meta property="og:site_name" content="%[1]s"><meta property="og:url" content="%[1]s"><meta property="og:image" content="javascript:alert(3)">
<meta property="og:image:alt" content="%[1]s"><meta name="twitter:card" content="%[1]s"><meta name="theme-color" content="red&quot;/&gt;&lt;script&gt;">
<link rel="canonical" href="%[1]s"><link rel="icon" href="javascript:alert(4)">`, evil)
	})
	b := s.get("http://ok.example/?q=\"><script>alert(0)</script>").Body.String()
	b = strings.Replace(b, `<script src="/app.js`, "", 1)
	for _, bad := range []string{"<script", "<img src=x", `href="javascript`, `src="javascript`} {
		if strings.Contains(b, bad) {
			t.Errorf("response contains %q", bad)
		}
	}
}

func TestClientKey(t *testing.T) {
	for in, want := range map[string]string{
		"198.51.100.7":            "198.51.100.7",
		"::ffff:198.51.100.7":     "198.51.100.7",
		"2001:db8:1:2:3:4:5:6":    "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1":    "2001:db8:1:2::/64",
		"":                        "unknown",
		"198.51.100.7, 10.0.0.1":  "unknown",
		"fe80::1%en0":             "fe80::/64",
		"not an address at all :": "unknown",
	} {
		if got := clientKey(in); got != want {
			t.Errorf("clientKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := newLimiter(2, time.Second)
	l.now = func() time.Time { return now }
	for i, want := range []bool{true, true, false} {
		if _, ok := l.take("a"); ok != want {
			t.Errorf("take %d = %v", i, ok)
		}
	}
	if wait, _ := l.take("a"); wait != time.Second {
		t.Errorf("wait %v, want 1s", wait)
	}
	now = now.Add(1500 * time.Millisecond)
	if _, ok := l.take("a"); !ok {
		t.Error("a token was earned and not given")
	}
	if _, ok := l.take("a"); ok {
		t.Error("half a token was spent as a whole one")
	}
	// A flood of made-up clients must not grow memory without bound.
	l.keys = 100
	for i := range 10_000 {
		l.take(fmt.Sprint(i))
	}
	if len(l.buckets) > l.keys {
		t.Errorf("%d buckets, cap %d", len(l.buckets), l.keys)
	}
}
