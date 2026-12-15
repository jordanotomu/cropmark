package rules

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"strings"

	"github.com/jordanotomu/cropmark/internal/parse"
)

// checks run in this order; the order is the order of the report.
var checks = []func(*Input) []Finding{
	checkPage,
	checkTitle,
	checkDescription,
	checkTypeURLSite,
	checkTwitterCard,
	checkImageTags,
	checkImages,
	checkCanonical,
	checkDuplicates,
	checkPlacement,
	checkIconTheme,
}

func checkPage(in *Input) []Finding {
	if in.Offline || in.Page == nil {
		return nil
	}
	p := in.Page
	var out []Finding
	switch {
	case p.Status >= 200 && p.Status <= 299:
		out = append(out, f("page.status", "HTTP status", Pass, "%d", p.Status))
	default:
		out = append(out, f("page.status", "HTTP status", Fail, "%d; scrapers will not build a preview from an error page", p.Status))
	}
	if mt := p.MediaType(); mt != "text/html" && mt != "application/xhtml+xml" {
		out = append(out, f("page.content_type", "content type", Warn, "served as %q, not text/html", p.ContentType))
	}
	switch n := len(p.Redirects); {
	case n == 0:
		out = append(out, f("page.redirects", "redirects", Pass, "none"))
	case n <= Limits.MaxRedirectsQuiet:
		out = append(out, f("page.redirects", "redirects", Info, "%s: %s", plural(n, "hop", "hops"), chain(in)))
	default:
		out = append(out, f("page.redirects", "redirects", Warn, "%s: %s; long chains slow scrapers and some give up", plural(n, "hop", "hops"), chain(in)))
	}
	if p.Truncated {
		out = append(out, f("page.size", "page size", Warn, "body exceeded the read limit; tags after the cutoff were not seen"))
	}
	return out
}

func chain(in *Input) string {
	var parts []string
	for _, h := range in.Page.Redirects {
		parts = append(parts, fmt.Sprintf("%s (%d)", h.URL, h.Status))
	}
	return strings.Join(append(parts, in.Page.FinalURL), " → ")
}

func checkTitle(in *Input) []Finding {
	m := in.Meta
	var out []Finding
	switch og := m.Get("og:title"); {
	case og != "":
		out = append(out, f("og:title", "og:title", Pass, "%s", quote(og)))
	case m.Title() != "":
		out = append(out, f("og:title", "og:title", Warn, "missing; some platforms fall back to <title> %s, others show no title", quote(m.Title())))
	default:
		out = append(out, f("og:title", "og:title", Fail, "missing, and the page has no <title> either"))
	}
	if m.Title() == "" {
		out = append(out, f("html.title", "<title>", Warn, "missing; browsers, search results and some unfurlers use it"))
	}
	for _, k := range []string{"og:title", "twitter:title"} {
		v := m.Get(k)
		if k == "og:title" && v == "" {
			v = m.Title()
		}
		if v == "" || (k == "twitter:title" && v == m.Get("og:title")) {
			continue
		}
		if n := runeLen(v); n > Limits.TitleMax {
			out = append(out, f("title.length", k+" length", Warn, "%d characters; likely truncated after about %d", n, Limits.TitleMax))
		} else {
			out = append(out, f("title.length", k+" length", Pass, "%d characters", n))
		}
	}
	return out
}

func checkDescription(in *Input) []Finding {
	m := in.Meta
	var out []Finding
	switch og := m.Get("og:description"); {
	case og != "":
		out = append(out, f("og:description", "og:description", Pass, "%s", quote(og)))
	case m.Description() != "":
		out = append(out, f("og:description", "og:description", Info, "missing; some platforms fall back to the meta description, others show none"))
	default:
		out = append(out, f("og:description", "og:description", Warn, "missing, and there is no meta description either"))
	}
	for _, k := range []string{"og:description", "twitter:description"} {
		v := m.Get(k)
		if k == "og:description" && v == "" {
			v = m.Description()
		}
		if v == "" || (k == "twitter:description" && v == m.Get("og:description")) {
			continue
		}
		if n := runeLen(v); n > Limits.DescriptionMax {
			out = append(out, f("description.length", k+" length", Warn, "%d characters; likely truncated after about %d (many apps show far less)", n, Limits.DescriptionMax))
		} else {
			out = append(out, f("description.length", k+" length", Pass, "%d characters", n))
		}
	}
	return out
}

func checkTypeURLSite(in *Input) []Finding {
	m := in.Meta
	var out []Finding
	if v := m.Get("og:type"); v != "" {
		out = append(out, f("og:type", "og:type", Pass, "%s", quote(v)))
	} else {
		out = append(out, f("og:type", "og:type", Warn, "missing; the Open Graph protocol lists it as required (consumers usually assume \"website\")"))
	}
	if tags := m.All("og:url"); len(tags) > 0 {
		raw := tags[0].Value
		if u, err := url.Parse(raw); err != nil || !u.IsAbs() {
			out = append(out, f("og:url", "og:url", Warn, "%s is not an absolute URL", quote(raw)))
		} else {
			out = append(out, f("og:url", "og:url", Pass, "%s", raw))
		}
	} else {
		out = append(out, f("og:url", "og:url", Warn, "missing; platforms will key shares on whatever URL was pasted"))
	}
	if v := m.Get("og:site_name"); v != "" {
		out = append(out, f("og:site_name", "og:site_name", Pass, "%s", quote(v)))
	} else {
		out = append(out, f("og:site_name", "og:site_name", Info, "missing; some cards show the domain instead"))
	}
	return out
}

// TwitterCard returns the effective twitter:card value, lower-cased.
func TwitterCard(m *parse.Meta) string { return lower(m.Get("twitter:card")) }

func hasImage(m *parse.Meta) bool { return len(m.OGImages) > 0 || len(m.TwImages) > 0 }

func checkTwitterCard(in *Input) []Finding {
	m := in.Meta
	card := TwitterCard(m)
	var out []Finding
	switch {
	case card == "":
		out = append(out, f("twitter:card", "twitter:card", Warn, "missing; X may show a small summary card or no card at all (use summary_large_image for a big image)"))
	case !contains(TwitterCardTypes, card):
		out = append(out, f("twitter:card", "twitter:card", Fail, "%s is not a card type X recognises (%s)", quote(card), strings.Join(TwitterCardTypes, ", ")))
	default:
		out = append(out, f("twitter:card", "twitter:card", Pass, "%s", card))
	}
	if (card == "summary_large_image" || card == "summary") && !hasImage(m) {
		out = append(out, f("twitter:card.image", "twitter:card image", Fail, "card is %s but there is no twitter:image or og:image", card))
	}
	return out
}

func checkImageTags(in *Input) []Finding {
	m := in.Meta
	var out []Finding
	switch {
	case len(m.OGImages) == 0 && len(m.TwImages) == 0:
		return []Finding{f("og:image", "og:image", Fail, "missing; most platforms will show a text-only preview")}
	case len(m.OGImages) == 0:
		out = append(out, f("og:image", "og:image", Warn, "missing; only twitter:image is set, which LinkedIn and Facebook do not read"))
	default:
		out = append(out, f("og:image", "og:image", Pass, "%s", m.OGImages[0].URL))
		if n := len(m.OGImages); n > 1 {
			out = append(out, f("og:image.count", "og:image count", Info, "%d og:image tags; most platforms use the first", n))
		}
		if m.OGImages[0].Alt == "" {
			out = append(out, f("og:image:alt", "og:image:alt", Info, "missing; screen readers have nothing to announce for the preview image"))
		}
	}
	seen := map[string]bool{}
	for _, img := range firstImages(m) {
		if seen[img.Raw] {
			continue
		}
		seen[img.Raw] = true
		out = append(out, imageURLFinding(img))
	}
	return out
}

// firstImages returns the first og:image and first twitter:image, which are
// the ones platforms actually use.
func firstImages(m *parse.Meta) []parse.Image {
	var out []parse.Image
	if len(m.OGImages) > 0 {
		out = append(out, m.OGImages[0])
	}
	if len(m.TwImages) > 0 {
		out = append(out, m.TwImages[0])
	}
	return out
}

func imageURLFinding(img parse.Image) Finding {
	label := img.Source + " URL"
	raw := img.Raw
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return f("image.url", label, Fail, "%s does not parse as a URL", quote(raw))
	case strings.HasPrefix(raw, "//"):
		return f("image.url", label, Warn, "protocol-relative %s; use an absolute https URL", quote(raw))
	case !u.IsAbs():
		return f("image.url", label, Warn, "relative %s (resolves to %s); not every scraper resolves relative image URLs", quote(raw), img.URL)
	case u.Scheme == "http" && isLoopback(u.Hostname()):
		return f("image.url", label, Info, "http on a local server; make sure production uses https")
	case u.Scheme == "http":
		return f("image.url", label, Warn, "uses http; some apps refuse insecure images, use https")
	case u.Scheme != "https":
		return f("image.url", label, Fail, "%s URLs cannot be fetched by scrapers", u.Scheme)
	}
	return f("image.url", label, Pass, "absolute https")
}

// isLoopback reports whether host is a local development host.
func isLoopback(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func checkImages(in *Input) []Finding {
	var out []Finding
	card := TwitterCard(in.Meta)
	seen := map[string]bool{}
	for _, img := range firstImages(in.Meta) {
		if seen[img.URL] {
			continue
		}
		seen[img.URL] = true
		out = append(out, imageFindings(img, in.probe(img.URL), card)...)
	}
	return out
}

func imageFindings(img parse.Image, p *Probe, card string) []Finding {
	label := img.Source
	switch {
	case p == nil:
		return nil
	case p.Skipped != "":
		return []Finding{f("image.reachable", label+" fetch", Info, "not checked: %s", p.Skipped)}
	case p.Err != "":
		return []Finding{f("image.reachable", label+" fetch", Fail, "%s", p.Err)}
	case p.Resp.Status < 200 || p.Resp.Status > 299:
		return []Finding{f("image.reachable", label+" fetch", Fail, "HTTP %d", p.Resp.Status)}
	}
	r := p.Resp
	var out []Finding
	if len(r.Redirects) > 0 {
		out = append(out, f("image.reachable", label+" fetch", Info, "reachable after %s; point the tag at %s", plural(len(r.Redirects), "redirect", "redirects"), r.FinalURL))
	} else {
		out = append(out, f("image.reachable", label+" fetch", Pass, "HTTP %d", r.Status))
	}
	if mt := r.MediaType(); !p.isLocal() && !strings.HasPrefix(mt, "image/") {
		out = append(out, f("image.content_type", label+" type", Fail, "served as %q; scrapers expect an image/* content type", r.ContentType))
	}

	// Size
	switch {
	case r.Truncated:
		out = append(out, f("image.size", label+" size", Fail, "larger than the %s read limit", HumanBytes(r.Size)))
	case r.Size > Limits.ImageFailBytes:
		out = append(out, f("image.size", label+" size", Fail, "%s; above the ~%s limit commonly cited for Facebook", HumanBytes(r.Size), HumanBytes(Limits.ImageFailBytes)))
	case r.Size > Limits.ImageWarnBytes:
		out = append(out, f("image.size", label+" size", Warn, "%s; above the ~%s limit cited for X and LinkedIn", HumanBytes(r.Size), HumanBytes(Limits.ImageWarnBytes)))
	default:
		out = append(out, f("image.size", label+" size", Pass, "%s", HumanBytes(r.Size)))
	}

	if r.Image == nil {
		return append(out, f("image.format", label+" format", Fail, "could not read image header: %s", strings.TrimPrefix(r.ImageErr, "imgsize: ")))
	}
	info := *r.Image
	switch format := string(info.Format); {
	case contains(SupportedImageFormats, format):
		out = append(out, f("image.format", label+" format", Pass, "%s", format))
	case format == "svg":
		return append(out, f("image.format", label+" format", Fail, "SVG is not rendered by the major unfurlers; export a PNG or JPEG"))
	default:
		out = append(out, f("image.format", label+" format", Warn, "%s is not widely supported for previews; PNG or JPEG is safest", format))
	}
	if !info.Measured() {
		return out
	}

	w, h := info.Width, info.Height
	dims := fmt.Sprintf("%d×%d", w, h)
	switch {
	case w < Limits.ImageMinWidth || h < Limits.ImageMinHeight:
		out = append(out, f("image.dimensions", label+" dimensions", Fail, "%s; below the %d×%d minimum commonly cited for Facebook", dims, Limits.ImageMinWidth, Limits.ImageMinHeight))
	case w > Limits.ImageMaxDimension || h > Limits.ImageMaxDimension:
		out = append(out, f("image.dimensions", label+" dimensions", Warn, "%s; X has listed %d×%d as its maximum", dims, Limits.ImageMaxDimension, Limits.ImageMaxDimension))
	case w < Limits.LargeMinWidth || h < Limits.LargeMinHeight:
		out = append(out, f("image.dimensions", label+" dimensions", Warn, "%s; under %d×%d many platforms show a small thumbnail (%d×%d recommended)", dims, Limits.LargeMinWidth, Limits.LargeMinHeight, Limits.RecommendedWidth, Limits.RecommendedHeight))
	default:
		out = append(out, f("image.dimensions", label+" dimensions", Pass, "%s", dims))
	}
	if img.Width > 0 && img.Height > 0 && (img.Width != w || img.Height != h) {
		out = append(out, f("image.declared", label+" declared size", Warn, "og:image:width/height say %d×%d but the file is %s", img.Width, img.Height, dims))
	}

	ratio := float64(w) / float64(h)
	// Large-card crop: only meaningful when the image is big enough to be
	// shown large; smaller images are already reported as thumbnails.
	if w >= Limits.LargeMinWidth && h >= Limits.LargeMinHeight {
		if math.Abs(ratio-Limits.LargeAspect) > Limits.AspectTolerance {
			out = append(out, f("image.aspect", label+" aspect", Warn, "%.2f:1; large cards are about %.2f:1, so this will be cropped", ratio, Limits.LargeAspect))
		} else {
			out = append(out, f("image.aspect", label+" aspect", Pass, "%.2f:1", ratio))
		}
	}
	// X's summary card is square whatever the image is.
	if card == "summary" {
		if math.Abs(ratio-1) > Limits.SummaryAspectTolerance {
			out = append(out, f("image.aspect.summary", label+" on summary card", Info, "%.2f:1; X's summary card crops it to a square", ratio))
		} else {
			out = append(out, f("image.aspect.summary", label+" on summary card", Pass, "%.2f:1, square", ratio))
		}
	}
	return out
}

func (p *Probe) isLocal() bool { return p.Local != "" }

func checkCanonical(in *Input) []Finding {
	m := in.Meta
	var out []Finding
	if len(m.Canonicals) > 1 && !allSame(canonicalURLs(m)) {
		out = append(out, f("canonical.duplicate", "canonical", Warn, "%d different canonical links: %s", len(m.Canonicals), strings.Join(canonicalURLs(m), ", ")))
	}
	canon, ogURL := m.Canonical(), m.Get("og:url")
	switch {
	case canon == "" && ogURL == "":
		out = append(out, f("canonical", "canonical", Info, "no canonical link and no og:url"))
	case canon == "":
		out = append(out, f("canonical", "canonical", Info, "no canonical link"))
	case ogURL == "":
		// og:url missing is reported elsewhere.
	case NormalizeURL(canon) != NormalizeURL(ogURL):
		out = append(out, f("canonical", "canonical vs og:url", Warn, "canonical %s but og:url %s; shares and search may count as different pages", canon, ogURL))
	default:
		out = append(out, f("canonical", "canonical vs og:url", Pass, "match"))
	}
	if !in.Offline && in.Page != nil && ogURL != "" && in.Page.FinalURL != "" {
		if a, b := NormalizeURL(ogURL), NormalizeURL(in.Page.FinalURL); a != b && hostOf(a) != hostOf(b) {
			out = append(out, f("og:url.host", "og:url host", Info, "og:url is on %s but the page was served from %s", hostOf(a), hostOf(b)))
		}
	}
	return out
}

func canonicalURLs(m *parse.Meta) []string {
	var out []string
	for _, c := range m.Canonicals {
		out = append(out, c.URL)
	}
	return out
}

func allSame(s []string) bool {
	for _, v := range s {
		if NormalizeURL(v) != NormalizeURL(s[0]) {
			return false
		}
	}
	return true
}

func hostOf(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return u.Host
}

// NormalizeURL lower-cases scheme and host, drops default ports and the
// fragment, and turns an empty path into "/". A trailing slash on a
// non-empty path is kept: /about and /about/ can be different pages.
func NormalizeURL(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || !u.IsAbs() {
		return strings.TrimSpace(s)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	u.Host = host
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}

func checkDuplicates(in *Input) []Finding {
	m := in.Meta
	var out []Finding
	for _, key := range SingleValued {
		tags := m.All(key)
		if len(tags) < 2 {
			continue
		}
		vals := distinct(tags)
		if len(vals) > 1 {
			var q []string
			for _, v := range vals {
				q = append(q, quote(v))
			}
			out = append(out, f("duplicate", key, Warn, "%d conflicting values (%s); platforms disagree on which wins", len(tags), strings.Join(q, " vs ")))
		} else {
			out = append(out, f("duplicate", key, Info, "declared %d times with the same value", len(tags)))
		}
	}
	if len(m.Titles) > 1 {
		out = append(out, f("duplicate", "<title>", Warn, "%d <title> elements; only the first counts", len(m.Titles)))
	}
	if d := uniq(m.Descriptions); len(d) > 1 {
		out = append(out, f("duplicate", "meta description", Warn, "%d different meta descriptions", len(d)))
	}
	var named []string
	for _, t := range m.Tags {
		if strings.HasPrefix(t.Key, "og:") && t.Attr == "name" {
			named = append(named, t.Key)
		}
	}
	if len(named) > 0 {
		out = append(out, f("attribute", "og:* attribute", Info, "%s name= instead of property= (%s); the Open Graph protocol specifies property=, and not every consumer falls back", plural(len(named), "tag uses", "tags use"), strings.Join(uniq(named), ", ")))
	}
	return out
}

func distinct(tags []parse.Tag) []string {
	var vals []string
	for _, t := range tags {
		vals = append(vals, t.Value)
	}
	return uniq(vals)
}

func uniq(s []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func checkPlacement(in *Input) []Finding {
	var late []string
	for _, t := range in.Meta.Tags {
		if t.InBody {
			late = append(late, t.Key)
		}
	}
	if len(late) == 0 {
		return nil
	}
	return []Finding{f("placement", "tag placement", Warn, "%s inside <body> (%s); some scrapers only read <head>", plural(len(late), "tag is", "tags are"), strings.Join(uniq(late), ", "))}
}

func checkIconTheme(in *Input) []Finding {
	m := in.Meta
	var out []Finding
	if c := m.ThemeColor(); c != "" {
		out = append(out, f("theme-color", "theme-color", Pass, "%s", c))
	} else {
		out = append(out, f("theme-color", "theme-color", Info, "missing; Discord uses it for the embed accent colour"))
	}
	p := in.Icon
	switch {
	case p == nil:
		out = append(out, f("icon", "icon", Info, "no icon declared"))
	case p.Skipped != "":
		out = append(out, f("icon", "icon", Info, "%s not checked: %s", p.URL, p.Skipped))
	case !p.OK():
		why := p.Err
		if why == "" && p.Resp != nil {
			why = fmt.Sprintf("HTTP %d", p.Resp.Status)
			if p.Resp.Status >= 200 && p.Resp.Status <= 299 {
				why = "not a readable image"
			}
		}
		out = append(out, f("icon", "icon", Warn, "%s: %s; iMessage and Slack show the site icon", p.URL, why))
	default:
		i := p.Resp.Image
		dims := ""
		if i.Measured() {
			dims = fmt.Sprintf(", %d×%d", i.Width, i.Height)
		}
		out = append(out, f("icon", "icon", Pass, "%s (%s%s)", p.URL, i.Format, dims))
	}
	return out
}
