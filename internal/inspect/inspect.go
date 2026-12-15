// Package inspect ties fetching, parsing and rules together: it turns a URL
// or a folder of built HTML into Results.
package inspect

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/parse"
	"github.com/jordanotomu/cropmark/internal/rules"
)

// Options controls an inspection.
type Options struct {
	Client     *fetch.Client
	KeepImages bool // retain image bytes so the HTML report can embed them
	NoImages   bool // do not fetch images at all
	// ErrText words a failed image fetch. It defaults to the error's own
	// text; a public server replaces it, because that text can name internal
	// addresses.
	ErrText func(error) string
}

// Result is everything known about one target.
type Result struct {
	Target   string          `json:"target"`
	URL      string          `json:"url"`
	File     string          `json:"file,omitempty"`
	Offline  bool            `json:"offline,omitempty"`
	Error    string          `json:"error,omitempty"`
	Page     *fetch.Response `json:"page,omitempty"`
	Meta     *parse.Meta     `json:"meta,omitempty"`
	Images   []*rules.Probe  `json:"images,omitempty"`
	Icon     *rules.Probe    `json:"icon,omitempty"`
	Findings []rules.Finding `json:"findings"`
	Summary  rules.Summary   `json:"summary"`
	Cards    []rules.Card    `json:"cards,omitempty"`

	Cause error `json:"-"` // the error behind Error, for errors.Is
}

// Worst returns the most severe finding level.
func (r *Result) Worst() rules.Level { return rules.Worst(r.Findings) }

// NormalizeTarget adds https:// to a bare host such as "example.com".
func NormalizeTarget(s string) string {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	return s
}

// URL inspects a live page.
func URL(ctx context.Context, target string, o Options) *Result {
	res := &Result{Target: target, URL: NormalizeTarget(target)}
	page, err := o.Client.Page(ctx, res.URL)
	if err != nil {
		res.Cause = err
		return failed(res, page, fmt.Sprintf("could not fetch page: %v", err))
	}
	res.Page = page
	base, err := url.Parse(page.FinalURL)
	if err != nil {
		return failed(res, page, err.Error())
	}
	meta, err := parse.Parse(bytes.NewReader(page.Body), base)
	if err != nil {
		return failed(res, page, fmt.Sprintf("could not parse HTML: %v", err))
	}
	res.Meta = meta

	in := &rules.Input{Target: res.URL, Page: page, Meta: meta, Probes: map[string]*rules.Probe{}}
	// Images are fetched concurrently; each goroutine writes only its own
	// Probe, and nothing reads them until wg.Wait returns.
	var wg sync.WaitGroup
	probe := func(source, u string, assign func(*rules.Probe)) {
		p := &rules.Probe{Source: source, URL: u}
		assign(p)
		if o.NoImages {
			p.Skipped = "--no-images"
			return
		}
		wg.Go(func() {
			r, err := o.Client.Image(ctx, u, o.KeepImages)
			p.Resp = r
			if err != nil {
				p.Err, p.Cause = err.Error(), err
				if o.ErrText != nil {
					p.Err = o.ErrText(err)
				}
			}
		})
	}
	for _, img := range previewImages(meta) {
		probe(img.Source, img.URL, func(p *rules.Probe) {
			in.Probes[img.URL] = p
			res.Images = append(res.Images, p)
		})
	}
	if icon := iconURL(meta, base); icon != "" {
		probe("icon", icon, func(p *rules.Probe) { in.Icon = p })
	}
	wg.Wait()
	res.Icon = in.Icon
	return finish(res, in)
}

func failed(res *Result, page *fetch.Response, msg string) *Result {
	res.Page = page
	if page != nil {
		page.Body = nil
	}
	res.Error = msg
	res.Findings = []rules.Finding{{ID: "page.fetch", Label: "page", Level: rules.Fail, Message: msg}}
	res.Summary = rules.Summarize(res.Findings)
	return res
}

func finish(res *Result, in *rules.Input) *Result {
	res.Findings = rules.Evaluate(in)
	res.Summary = rules.Summarize(res.Findings)
	res.Cards = rules.Cards(in)
	return res
}

// previewImages returns the distinct, fetchable images platforms use: the
// first og:image and the first twitter:image.
func previewImages(m *parse.Meta) []parse.Image {
	var out []parse.Image
	seen := map[string]bool{}
	add := func(imgs []parse.Image) {
		if len(imgs) == 0 || seen[imgs[0].URL] {
			return
		}
		u, err := url.Parse(imgs[0].URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return
		}
		seen[imgs[0].URL] = true
		out = append(out, imgs[0])
	}
	add(m.OGImages)
	add(m.TwImages)
	return out
}

// iconURL picks the icon an iMessage-style preview would use: an
// apple-touch-icon, then any rel=icon, then /favicon.ico.
func iconURL(m *parse.Meta, base *url.URL) string {
	for _, want := range []string{"apple-touch-icon", "apple-touch-icon-precomposed", "icon", "shortcut icon"} {
		for _, l := range m.Icons {
			if l.Rel == want {
				return l.URL
			}
		}
	}
	if base == nil || base.Host == "" {
		return ""
	}
	return base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String()
}

// placeholderBase stands in for the site origin in --dir mode when no
// --base is given. .invalid is reserved and never resolves.
const placeholderBase = "https://site.invalid/"

// Dir inspects every .html file under root without touching the network.
// Page URLs are built from the site origin plus the file's path, so relative
// references resolve the way they would once deployed. The origin is base
// when given; otherwise it is taken from each page's og:url or canonical
// link, falling back to a placeholder. Image URLs on that origin (or on the
// origin of og:url/canonical) are read from the folder; anything else is
// reported as not checked.
func Dir(root, base string, o Options) ([]*Result, error) {
	auto := base == ""
	if auto {
		base = placeholderBase
	}
	baseURL, err := url.Parse(base)
	if err != nil || !baseURL.IsAbs() {
		return nil, fmt.Errorf("--base must be an absolute URL, got %q", base)
	}
	if !strings.HasSuffix(baseURL.Path, "/") {
		baseURL.Path += "/"
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	var files []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if ext := strings.ToLower(filepath.Ext(name)); ext == ".html" || ext == ".htm" {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []*Result
	for _, f := range files {
		out = append(out, inspectFile(root, f, baseURL, auto, o))
	}
	return out, nil
}

func inspectFile(root, file string, base *url.URL, auto bool, o Options) *Result {
	rel, _ := filepath.Rel(root, file)
	rel = filepath.ToSlash(rel)
	pageURL := base.ResolveReference(&url.URL{Path: prettyPath(rel)})
	res := &Result{Target: filepath.ToSlash(file), URL: pageURL.String(), File: filepath.ToSlash(file), Offline: true}

	data, err := os.ReadFile(file)
	if err != nil {
		return failed(res, nil, err.Error())
	}
	meta, err := parse.Parse(bytes.NewReader(data), pageURL)
	if err != nil {
		return failed(res, nil, fmt.Sprintf("could not parse HTML: %v", err))
	}
	if auto {
		// Re-parse against the page's own origin so relative URLs resolve to
		// where they will live once deployed.
		if site := siteOrigin(meta); site != nil {
			pageURL = site.ResolveReference(&url.URL{Path: "/" + prettyPath(rel)})
			res.URL = pageURL.String()
			if meta, err = parse.Parse(bytes.NewReader(data), pageURL); err != nil {
				return failed(res, nil, fmt.Sprintf("could not parse HTML: %v", err))
			}
		}
	}
	res.Meta = meta

	origins := map[string]bool{origin(base): true}
	for _, s := range []string{meta.Get("og:url"), meta.Canonical()} {
		if u, err := url.Parse(s); err == nil && u.IsAbs() {
			origins[origin(u)] = true
		}
	}
	local := func(source, raw string) *rules.Probe {
		p := &rules.Probe{Source: source, URL: raw}
		u, err := url.Parse(raw)
		switch {
		case err != nil:
			p.Err = err.Error()
		case !origins[origin(u)]:
			p.Skipped = "remote URL in --dir mode; check the deployed page to fetch it"
		case o.NoImages:
			p.Skipped = "--no-images"
		default:
			// Slash-separated so reports read the same on every OS; os.Open
			// accepts forward slashes on Windows too.
			p.Local = filepath.ToSlash(filepath.Join(root, filepath.FromSlash(path.Clean("/"+u.Path))))
			r, err := fetch.File(p.Local, maxImageBytes(o), o.KeepImages)
			p.Resp = r
			if err != nil {
				if os.IsNotExist(err) {
					p.Err = fmt.Sprintf("%s not found in %s", u.Path, root)
				} else {
					p.Err = err.Error()
				}
			}
		}
		return p
	}

	in := &rules.Input{Target: res.Target, Offline: true, Meta: meta, Probes: map[string]*rules.Probe{}}
	for _, img := range previewImages(meta) {
		p := local(img.Source, img.URL)
		in.Probes[img.URL] = p
		res.Images = append(res.Images, p)
	}
	if icon := iconURL(meta, pageURL); icon != "" {
		in.Icon = local("icon", icon)
		res.Icon = in.Icon
	}
	return finish(res, in)
}

// siteOrigin returns the origin named by og:url, or else the canonical link.
func siteOrigin(m *parse.Meta) *url.URL {
	for _, s := range []string{m.Get("og:url"), m.Canonical()} {
		u, err := url.Parse(s)
		if err == nil && u.IsAbs() && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}
		}
	}
	return nil
}

func maxImageBytes(o Options) int64 {
	if o.Client != nil {
		return o.Client.Options().MaxImageBytes
	}
	return fetch.DefaultMaxImageBytes
}

// prettyPath maps about/index.html to about/, the URL a static host serves.
func prettyPath(rel string) string {
	if rel == "index.html" {
		return ""
	}
	if strings.HasSuffix(rel, "/index.html") {
		return strings.TrimSuffix(rel, "index.html")
	}
	return rel
}

func origin(u *url.URL) string {
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}
