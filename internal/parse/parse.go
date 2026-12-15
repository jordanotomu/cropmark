// Package parse extracts link-preview metadata from an HTML document: Open
// Graph and Twitter/X card tags, <title>, meta description, canonical URL,
// icons and theme-color.
//
// Parsing is deliberately lenient, like the scrapers it imitates: it accepts
// both property= and name= on meta tags, records duplicates instead of
// dropping them, and resolves relative URLs against <base href> or the page
// URL. Rules decide what is a problem; this package only reports what is
// there.
package parse

import (
	"io"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Tag is one <meta> tag with an Open Graph, Twitter/X or Facebook key.
type Tag struct {
	Key    string `json:"key"`               // lower-cased, e.g. "og:title"
	Value  string `json:"value"`             // content attribute, entity-decoded
	Attr   string `json:"attr"`              // "property" or "name"
	InBody bool   `json:"in_body,omitempty"` // appeared after <body> started
}

// Link is a <link> element of interest (canonical or icon).
type Link struct {
	Rel   string `json:"rel"`
	Href  string `json:"href"` // as written
	URL   string `json:"url"`  // resolved against the base URL
	Sizes string `json:"sizes,omitempty"`
	Type  string `json:"type,omitempty"`
}

// Image is a preview image declared by og:image or twitter:image, together
// with the structured properties that followed it.
type Image struct {
	Source    string `json:"source"` // "og:image" or "twitter:image"
	Raw       string `json:"raw"`    // as written
	URL       string `json:"url"`    // resolved against the base URL
	SecureURL string `json:"secure_url,omitempty"`
	Type      string `json:"type,omitempty"`
	Alt       string `json:"alt,omitempty"`
	Width     int    `json:"width,omitempty"`  // declared, not measured
	Height    int    `json:"height,omitempty"` // declared, not measured
}

// Meta is everything cropmark reads from a page.
type Meta struct {
	BaseURL      string   `json:"base_url"`
	Lang         string   `json:"lang,omitempty"`
	Titles       []string `json:"titles,omitempty"`
	Descriptions []string `json:"descriptions,omitempty"`
	ThemeColors  []string `json:"theme_colors,omitempty"`
	Canonicals   []Link   `json:"canonicals,omitempty"`
	Icons        []Link   `json:"icons,omitempty"`
	Tags         []Tag    `json:"tags,omitempty"`
	OGImages     []Image  `json:"og_images,omitempty"`
	TwImages     []Image  `json:"twitter_images,omitempty"`
}

// trackedPrefixes are the meta key namespaces recorded in Meta.Tags.
var trackedPrefixes = []string{"og:", "twitter:", "fb:", "article:", "profile:"}

func tracked(key string) bool {
	for _, p := range trackedPrefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// Parse reads an HTML document. pageURL is used to resolve relative URLs
// and may be nil, in which case relative URLs stay relative.
func Parse(r io.Reader, pageURL *url.URL) (*Meta, error) {
	p := &parser{m: &Meta{}, base: pageURL}
	if err := p.run(html.NewTokenizer(r)); err != nil {
		return nil, err
	}
	if p.base != nil {
		p.m.BaseURL = p.base.String()
	}
	return p.m, nil
}

type parser struct {
	m        *Meta
	base     *url.URL
	baseSet  bool // only the first <base href> counts
	inBody   bool
	svgDepth int
}

func (p *parser) run(z *html.Tokenizer) error {
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return nil
			}
			return z.Err()
		case html.EndTagToken:
			name, _ := z.TagName()
			switch atom.Lookup(name) {
			case atom.Svg:
				if p.svgDepth > 0 {
					p.svgDepth--
				}
			case atom.Head:
				p.inBody = true
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			a := atom.Lookup(name)
			attrs := map[string]string{}
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				key := strings.ToLower(string(k))
				if _, dup := attrs[key]; !dup { // first attribute wins, as in browsers
					attrs[key] = string(v)
				}
			}
			switch a {
			case atom.Html:
				p.m.Lang = strings.TrimSpace(attrs["lang"])
			case atom.Body:
				p.inBody = true
			case atom.Svg:
				if tt == html.StartTagToken {
					p.svgDepth++
				}
			case atom.Base:
				p.handleBase(attrs)
			case atom.Meta:
				p.handleMeta(attrs)
			case atom.Link:
				p.handleLink(attrs)
			case atom.Title:
				// An SVG <title> is an accessible name, not the page title.
				if p.svgDepth == 0 && tt == html.StartTagToken {
					p.m.Titles = append(p.m.Titles, readText(z))
				}
			}
		}
	}
}

// readText collects text up to the matching end tag. The tokenizer treats
// <title> as raw text, so this is everything until </title>.
func readText(z *html.Tokenizer) string {
	var b strings.Builder
	for {
		switch z.Next() {
		case html.TextToken:
			b.Write(z.Text())
		default:
			return collapse(b.String())
		}
	}
}

// collapse trims and squeezes runs of whitespace to single spaces.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

func (p *parser) handleBase(attrs map[string]string) {
	href, ok := attrs["href"]
	if !ok || p.baseSet {
		return
	}
	p.baseSet = true
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return
	}
	if p.base != nil {
		u = p.base.ResolveReference(u)
	}
	p.base = u
}

func (p *parser) handleMeta(attrs map[string]string) {
	content, hasContent := attrs["content"]
	content = strings.TrimSpace(content)
	prop := strings.ToLower(strings.TrimSpace(attrs["property"]))
	name := strings.ToLower(strings.TrimSpace(attrs["name"]))

	switch name {
	case "description":
		if hasContent {
			p.m.Descriptions = append(p.m.Descriptions, collapse(content))
		}
		return
	case "theme-color":
		if hasContent {
			p.m.ThemeColors = append(p.m.ThemeColors, content)
		}
		return
	}

	key, attr := "", ""
	switch {
	case tracked(prop):
		key, attr = prop, "property"
	case tracked(name):
		key, attr = name, "name"
	default:
		return
	}
	if !hasContent {
		return
	}
	p.m.Tags = append(p.m.Tags, Tag{Key: key, Value: content, Attr: attr, InBody: p.inBody})
	p.structured(key, content)
}

// structured groups og:image:* and twitter:image:* properties with the image
// they follow, per the Open Graph "structured properties" convention.
func (p *parser) structured(key, val string) {
	switch key {
	case "og:image", "og:image:url":
		p.m.OGImages = append(p.m.OGImages, Image{Source: "og:image", Raw: val, URL: p.resolve(val)})
		return
	case "twitter:image", "twitter:image:src":
		p.m.TwImages = append(p.m.TwImages, Image{Source: "twitter:image", Raw: val, URL: p.resolve(val)})
		return
	}
	var img *Image
	switch {
	case strings.HasPrefix(key, "og:image:") && len(p.m.OGImages) > 0:
		img = &p.m.OGImages[len(p.m.OGImages)-1]
		key = strings.TrimPrefix(key, "og:image:")
	case strings.HasPrefix(key, "twitter:image:") && len(p.m.TwImages) > 0:
		img = &p.m.TwImages[len(p.m.TwImages)-1]
		key = strings.TrimPrefix(key, "twitter:image:")
	default:
		return
	}
	switch key {
	case "secure_url":
		img.SecureURL = p.resolve(val)
	case "type":
		img.Type = val
	case "alt":
		img.Alt = val
	case "width":
		img.Width, _ = strconv.Atoi(val)
	case "height":
		img.Height, _ = strconv.Atoi(val)
	}
}

func (p *parser) handleLink(attrs map[string]string) {
	href, ok := attrs["href"]
	if !ok {
		return
	}
	href = strings.TrimSpace(href)
	rels := strings.Fields(strings.ToLower(attrs["rel"]))
	l := Link{Rel: strings.Join(rels, " "), Href: href, URL: p.resolve(href), Sizes: attrs["sizes"], Type: attrs["type"]}
	for _, rel := range rels {
		switch rel {
		case "canonical":
			p.m.Canonicals = append(p.m.Canonicals, l)
			return
		case "icon", "apple-touch-icon", "apple-touch-icon-precomposed":
			p.m.Icons = append(p.m.Icons, l)
			return
		}
	}
}

func (p *parser) resolve(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || p.base == nil {
		return raw
	}
	return p.base.ResolveReference(u).String()
}

// All returns every tag with the given key, in document order.
func (m *Meta) All(key string) []Tag {
	var out []Tag
	for _, t := range m.Tags {
		if t.Key == key {
			out = append(out, t)
		}
	}
	return out
}

// Get returns the first value for key, or "".
func (m *Meta) Get(key string) string {
	for _, t := range m.Tags {
		if t.Key == key {
			return t.Value
		}
	}
	return ""
}

// Has reports whether at least one tag has the given key.
func (m *Meta) Has(key string) bool {
	for _, t := range m.Tags {
		if t.Key == key {
			return true
		}
	}
	return false
}

// Title returns the first <title>, or "".
func (m *Meta) Title() string { return first(m.Titles) }

// Description returns the first meta description, or "".
func (m *Meta) Description() string { return first(m.Descriptions) }

// ThemeColor returns the first theme-color, or "".
func (m *Meta) ThemeColor() string { return first(m.ThemeColors) }

// Canonical returns the first resolved canonical URL, or "".
func (m *Meta) Canonical() string {
	if len(m.Canonicals) == 0 {
		return ""
	}
	return m.Canonicals[0].URL
}

// Lookup resolves a fallback chain such as {"twitter:title", "og:title",
// "<title>"}. The pseudo-keys "<title>" and "<description>" refer to the
// HTML title and meta description. It returns the first non-empty value and
// the key it came from.
func (m *Meta) Lookup(keys ...string) (value, from string) {
	for _, k := range keys {
		var v string
		switch k {
		case "<title>":
			v = m.Title()
		case "<description>":
			v = m.Description()
		default:
			v = m.Get(k)
		}
		if v != "" {
			return v, k
		}
	}
	return "", ""
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}
