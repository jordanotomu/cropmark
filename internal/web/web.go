// Package web serves the cropmark page. One handler backs both `cropmark serve`
// and the function in /api, and every link it opens goes through
// internal/guard.
package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/guard"
	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/page"
	"github.com/jordanotomu/cropmark/internal/proof"
)

// Caps for one check. They are tighter than the command line's, because the
// person asking is not the one paying.
const (
	maxLink      = 2048
	maxPageBytes = 3 << 20
	maxImgBytes  = 10 << 20 // over the 8 MiB at which the size check fails
	maxRedirects = 5
	perRequest   = 10 * time.Second
	perCheck     = 20 * time.Second
	atOnce       = 8 // checks running at the same time
)

// Limits on how often. A person fixing tags re-checks every few seconds for a
// minute or two, which fits inside the burst.
const (
	clientBurst = 20
	clientEvery = 6 * time.Second
	targetBurst = 30 // per site being opened, whoever is asking
	targetEvery = 3 * time.Second
)

// Config sets up a Handler.
type Config struct {
	Version string
	Base    string // the site's own origin, for its own preview tags
	// AllowPrivate lets checks reach loopback and private addresses. Only for
	// a server that nobody else can reach.
	AllowPrivate bool
	// LoopbackHost refuses requests whose Host header is not a loopback name,
	// so that a hostile site cannot point its own name at this server. Such a
	// server has one user, so it does not limit how often they check.
	LoopbackHost bool
	// ClientIP says who is asking. It defaults to the connection's address;
	// behind a proxy, read the header that proxy sets.
	ClientIP func(*http.Request) string

	policy guard.Policy // tests replace the resolver and dialer
}

// Handler is the whole site.
type Handler struct {
	cfg     Config
	guard   *guard.Transport
	client  *fetch.Client
	clients *limiter
	targets *limiter
	slots   chan struct{}
	timeout time.Duration
}

// New returns the site's handler.
func New(cfg Config) *Handler {
	if cfg.ClientIP == nil {
		cfg.ClientIP = func(r *http.Request) string {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			return host
		}
	}
	cfg.policy.AllowPrivate = cfg.AllowPrivate
	tr := guard.New(cfg.policy)
	return &Handler{
		cfg:   cfg,
		guard: tr,
		client: fetch.New(fetch.Options{
			Version: cfg.Version, Transport: tr, Timeout: perRequest,
			MaxPageBytes: maxPageBytes, MaxImageBytes: maxImgBytes, MaxRedirects: maxRedirects,
		}),
		clients: newLimiter(clientBurst, clientEvery),
		targets: newLimiter(targetBurst, targetEvery),
		slots:   make(chan struct{}, atOnce),
		timeout: perCheck,
	}
}

// The page loads nothing from anywhere else. Pictures arrive inside the
// document as data: URIs.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	head := w.Header()
	head.Set("Content-Security-Policy", csp)
	head.Set("X-Content-Type-Options", "nosniff")
	head.Set("X-Frame-Options", "DENY")
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("Cross-Origin-Resource-Policy", "same-origin")
	head.Set("Cross-Origin-Opener-Policy", "same-origin")

	if h.cfg.LoopbackHost && !loopback(r.Host) {
		http.Error(w, "this server only answers to localhost", http.StatusMisdirectedRequest)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		head.Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/" {
		h.index(w, r)
		return
	}
	if a, ok := page.Assets[strings.TrimPrefix(r.URL.Path, "/")]; ok {
		head.Set("Content-Type", a.MIME)
		head.Set("Cache-Control", "public, max-age=86400")
		if r.URL.Query().Has("v") {
			head.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if strings.HasPrefix(a.MIME, "image/") {
			head.Set("Cross-Origin-Resource-Policy", "cross-origin") // so the site's own preview works
		}
		head.Set("Content-Length", strconv.Itoa(len(a.Data)))
		if r.Method == http.MethodGet {
			w.Write(a.Data)
		}
		return
	}
	http.NotFound(w, r)
}

func loopback(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// index draws the first screen, or runs a check when there is a link.
func (h *Handler) index(w http.ResponseWriter, r *http.Request) {
	link := strings.TrimSpace(r.URL.Query().Get("url"))
	if link == "" {
		h.write(w, r, http.StatusOK, page.Index{})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch h.source(r) {
	case ignore:
		http.Error(w, "checks start from the page itself", http.StatusForbidden)
		return
	case confirm:
		h.write(w, r, http.StatusOK, page.Index{URL: shown(link)})
		return
	}
	refuse := func(status int, p *proof.Proof) {
		h.write(w, r, status, page.Index{URL: shown(link), Proof: p})
	}

	target := inspect.NormalizeTarget(link)
	u, err := url.Parse(target)
	if err == nil && (len(link) > maxLink || u.Host == "" && (u.Scheme == "http" || u.Scheme == "https")) {
		err = &url.Error{Op: "parse", Err: errors.New("not a link")}
	}
	if err == nil {
		err = h.guard.CheckURL(u)
	}
	if err != nil {
		refuse(http.StatusBadRequest, proof.Refused(err))
		return
	}

	if h.cfg.LoopbackHost {
		// Only this machine can ask, so there is nobody to ration.
	} else if wait, ok := h.clients.take(clientKey(h.cfg.ClientIP(r))); !ok {
		retry(w, wait)
		refuse(http.StatusTooManyRequests, said("That is a lot of checks in a short time.", fmt.Sprintf("Wait %s, then check again.", seconds(wait))))
		return
	} else if wait, ok := h.targets.take(strings.ToLower(u.Hostname())); !ok {
		retry(w, wait)
		refuse(http.StatusTooManyRequests, said("That site has been checked a lot in the last minute.", fmt.Sprintf("To go easy on it, wait %s, then check again.", seconds(wait))))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	case <-time.After(h.timeout / 10):
		retry(w, 5*time.Second)
		refuse(http.StatusServiceUnavailable, said("Too many checks are running right now.", "Wait a few seconds, then check again."))
		return
	case <-ctx.Done():
		return
	}

	res := inspect.URL(ctx, target, inspect.Options{Client: h.client, KeepImages: true, ErrText: func(err error) string {
		headline, _ := proof.Explain(err)
		return headline
	}})
	h.write(w, r, http.StatusOK, page.Index{URL: shown(link), Result: res})
}

func said(headline, detail string) *proof.Proof {
	return &proof.Proof{State: proof.Unread, Headline: headline, Detail: detail}
}

// shown is the link as it goes back into the box.
func shown(link string) string {
	if len(link) > maxLink {
		return strings.ToValidUTF8(link[:maxLink], "")
	}
	return link
}

func retry(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
}

func seconds(d time.Duration) string {
	if n := int(math.Ceil(d.Seconds())); n != 1 {
		return fmt.Sprintf("%d seconds", n)
	}
	return "1 second"
}

type source int

const (
	run     source = iota
	confirm        // fill in the box, but let the person press the button
	ignore
)

// source decides whether a request may start a check. A GET that does work is
// convenient, because results can be linked to, but it also means any page on
// the web can ask for one. Browsers say where a request came from, so only a
// visit counts: not an <img>, a frame, a script or a prefetch.
func (h *Handler) source(r *http.Request) source {
	if strings.HasPrefix(r.UserAgent(), "cropmark/") {
		return ignore // a link to ourselves that links to ourselves, and so on
	}
	if strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") || r.Header.Get("Purpose") == "prefetch" {
		return ignore
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "none", "same-origin":
		return run
	}
	if r.Header.Get("Sec-Fetch-Dest") != "document" {
		return ignore
	}
	if h.cfg.AllowPrivate {
		// Another site sent the visitor here with a link already filled in.
		// On a server that can reach private addresses, they decide.
		return confirm
	}
	return run
}

// clientKey groups IPv6 addresses by /64, the block a single customer gets.
func clientKey(s string) string {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
}

func (h *Handler) write(w http.ResponseWriter, r *http.Request, status int, in page.Index) {
	in.Base = h.cfg.Base
	if in.Proof == nil && in.Result != nil {
		in.Proof = proof.Build(in.Result)
	}
	fragment := r.Header.Get("X-Cropmark-Part") == "main"
	var b bytes.Buffer
	if err := page.Write(&b, in, fragment); err != nil {
		http.Error(w, "the page could not be drawn", http.StatusInternalServerError)
		return
	}
	head := w.Header()
	head.Set("Content-Type", "text/html; charset=utf-8")
	head.Add("Vary", "X-Cropmark-Part")
	if in.Proof != nil && in.Proof.State == proof.Unread {
		head.Set("X-Cropmark-Read", "no")
	}
	if head.Get("Cache-Control") == "" {
		head.Set("Cache-Control", "public, max-age=0, must-revalidate")
	}
	head.Set("Content-Length", strconv.Itoa(b.Len()))
	w.WriteHeader(status)
	if r.Method == http.MethodGet {
		w.Write(b.Bytes())
	}
}
