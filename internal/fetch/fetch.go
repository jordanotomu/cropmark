// Package fetch is cropmark's polite HTTP client. Every request has a timeout,
// a capped body, a bounded redirect chain, an identifying User-Agent and no
// cookie jar.
package fetch

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jordanotomu/cropmark/internal/imgsize"
)

// Defaults used when an Options field is zero.
const (
	DefaultTimeout       = 15 * time.Second
	DefaultMaxPageBytes  = 5 << 20  // HTML; preview tags live in <head>, so this is generous
	DefaultMaxImageBytes = 16 << 20 // above every commonly cited platform limit, so oversize images are still measured
	DefaultMaxRedirects  = 10
)

// ErrTooManyRedirects is returned when a redirect chain exceeds MaxRedirects.
var ErrTooManyRedirects = errors.New("too many redirects")

// UserAgent returns the User-Agent string for a given version.
func UserAgent(version string) string {
	return fmt.Sprintf("cropmark/%s (+https://github.com/jordanotomu/cropmark)", version)
}

// Options configures a Client.
type Options struct {
	Version       string
	Timeout       time.Duration
	MaxPageBytes  int64
	MaxImageBytes int64
	MaxRedirects  int
	Transport     http.RoundTripper // nil means a clone of http.DefaultTransport
}

// Hop is one redirect: the URL that answered with a 3xx and its status.
type Hop struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
}

// Response is the outcome of fetching a page or image.
type Response struct {
	URL         string `json:"url"`
	FinalURL    string `json:"final_url"`
	Status      int    `json:"status"`
	ContentType string `json:"content_type,omitempty"`
	Redirects   []Hop  `json:"redirects,omitempty"`
	// Size is the body size in bytes. When the image header was decoded and
	// the server sent Content-Length, Size comes from the header and the rest
	// of the body is never downloaded (SizeFromHeader is true).
	Size           int64 `json:"size"`
	SizeFromHeader bool  `json:"size_from_header,omitempty"`
	// Truncated means the body exceeded the configured limit; Size is then a
	// lower bound.
	Truncated bool          `json:"truncated,omitempty"`
	Image     *imgsize.Info `json:"image,omitempty"`
	ImageErr  string        `json:"image_error,omitempty"`
	Body      []byte        `json:"-"`
}

// MediaType returns the Content-Type without parameters, lower-cased.
func (r *Response) MediaType() string {
	mt, _, err := mime.ParseMediaType(r.ContentType)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(r.ContentType))
	}
	return mt
}

// Client fetches pages and images.
type Client struct {
	opts Options
	hc   *http.Client
}

// New returns a Client with defaults filled in.
func New(opts Options) *Client {
	if opts.Version == "" {
		opts.Version = "dev"
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.MaxPageBytes <= 0 {
		opts.MaxPageBytes = DefaultMaxPageBytes
	}
	if opts.MaxImageBytes <= 0 {
		opts.MaxImageBytes = DefaultMaxImageBytes
	}
	if opts.MaxRedirects <= 0 {
		opts.MaxRedirects = DefaultMaxRedirects
	}
	tr := opts.Transport
	if tr == nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.MaxIdleConnsPerHost = 2
		tr = t
	}
	return &Client{
		opts: opts,
		// Jar is nil on purpose: cropmark never stores or sends cookies.
		hc: &http.Client{Transport: tr, Timeout: opts.Timeout},
	}
}

// Options returns the effective options.
func (c *Client) Options() Options { return c.opts }

// Page fetches an HTML page. The body is read up to MaxPageBytes.
func (c *Client) Page(ctx context.Context, rawURL string) (*Response, error) {
	resp, body, err := c.get(ctx, rawURL, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
	if err != nil {
		return resp, err
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, c.opts.MaxPageBytes+1))
	if err != nil {
		return resp, fmt.Errorf("read %s: %w", rawURL, err)
	}
	if int64(len(b)) > c.opts.MaxPageBytes {
		b = b[:c.opts.MaxPageBytes]
		resp.Truncated = true
	}
	resp.Body = b
	resp.Size = int64(len(b))
	return resp, nil
}

// Image fetches an image and decodes its header. With keep set the whole
// body (up to MaxImageBytes) is retained in Response.Body, for embedding in
// a report; otherwise cropmark stops reading as soon as it knows the
// dimensions, provided the server sent Content-Length.
func (c *Client) Image(ctx context.Context, rawURL string, keep bool) (*Response, error) {
	resp, body, err := c.get(ctx, rawURL, "image/avif,image/webp,image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5")
	if err != nil {
		return resp, err
	}
	defer body.Close()
	if resp.Status < 200 || resp.Status > 299 {
		return resp, nil
	}
	cl := contentLength(body)
	return resp, readImage(resp, body, cl, c.opts.MaxImageBytes, keep)
}

// File reads a local image the same way Image reads a remote one, so offline
// (--dir) checks share all image logic.
func File(path string, max int64, keep bool) (*Response, error) {
	resp := &Response{URL: path, FinalURL: path}
	f, err := os.Open(path)
	if err != nil {
		return resp, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return resp, err
	}
	if st.IsDir() {
		return resp, fmt.Errorf("%s is a directory", path)
	}
	resp.Status = http.StatusOK
	if err := readImage(resp, f, st.Size(), max, keep); err != nil {
		return resp, err
	}
	resp.ContentType = mime.TypeByExtension(strings.ToLower(extOf(path)))
	return resp, nil
}

func extOf(p string) string {
	if i := strings.LastIndexByte(p, '.'); i >= 0 && !strings.ContainsRune(p[i:], '/') {
		return p[i:]
	}
	return ""
}

// lengthReader carries the response's Content-Length alongside its body.
type lengthReader struct {
	io.ReadCloser
	n int64
}

func contentLength(r io.ReadCloser) int64 {
	if lr, ok := r.(*lengthReader); ok {
		return lr.n
	}
	return -1
}

// readImage decodes the header and determines the size. cl is the declared
// length, or -1 if unknown.
func readImage(resp *Response, body io.Reader, cl, max int64, keep bool) error {
	if keep {
		b, err := io.ReadAll(io.LimitReader(body, max+1))
		if err != nil {
			return err
		}
		if int64(len(b)) > max {
			b, resp.Truncated = b[:max], true
		}
		resp.Body, resp.Size = b, int64(len(b))
		if cl > resp.Size {
			resp.Size, resp.SizeFromHeader = cl, true
		}
		setInfo(resp, bytes.NewReader(b))
		return nil
	}

	cr := &countingReader{r: io.LimitReader(body, max+1)}
	br := bufio.NewReaderSize(cr, 4096)
	setInfo(resp, br)
	if cl >= 0 {
		resp.Size, resp.SizeFromHeader = cl, true
		return nil
	}
	// No declared length: stream the rest to count it.
	if _, err := io.Copy(io.Discard, br); err != nil {
		return err
	}
	resp.Size = cr.n
	if cr.n > max {
		resp.Size, resp.Truncated = max, true
	}
	return nil
}

func setInfo(resp *Response, r io.Reader) {
	info, err := imgsize.Decode(r)
	if err != nil {
		resp.ImageErr = err.Error()
		return
	}
	resp.Image = &info
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (c *Client) get(ctx context.Context, rawURL, accept string) (*Response, io.ReadCloser, error) {
	resp := &Response{URL: rawURL}
	u, err := url.Parse(rawURL)
	if err != nil {
		return resp, nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return resp, nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return resp, nil, err
	}
	req.Header.Set("User-Agent", UserAgent(c.opts.Version))
	req.Header.Set("Accept", accept)

	// A shallow copy per request lets CheckRedirect record this request's
	// hops without shared state, so a Client is safe for concurrent use.
	hc := *c.hc
	hc.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		prev := via[len(via)-1]
		status := 0
		if next.Response != nil {
			status = next.Response.StatusCode
		}
		resp.Redirects = append(resp.Redirects, Hop{URL: prev.URL.String(), Status: status})
		if len(via) > c.opts.MaxRedirects {
			return fmt.Errorf("%w (limit %d)", ErrTooManyRedirects, c.opts.MaxRedirects)
		}
		return nil
	}
	r, err := hc.Do(req)
	if err != nil {
		return resp, nil, err
	}
	resp.FinalURL = r.Request.URL.String()
	resp.Status = r.StatusCode
	resp.ContentType = r.Header.Get("Content-Type")
	return resp, &lengthReader{ReadCloser: r.Body, n: r.ContentLength}, nil
}
