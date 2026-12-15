package proof

import (
	"fmt"
	"html"
	"net/url"
	"strings"
	"unicode"

	"github.com/jordanotomu/ogpeek/internal/inspect"
	"github.com/jordanotomu/ogpeek/internal/parse"
	"github.com/jordanotomu/ogpeek/internal/rules"
)

// Change replaces, adds or removes one tag.
type Change struct {
	Del []Markup
	Add []Markup
	// Note explains a change whose reason the tags do not show.
	Note string
	// Optional marks a tidy-up: no app shows the page badly because of it.
	Optional bool
}

// Markup is one line of HTML in three parts. Hole is a placeholder the reader
// must fill in; it is empty when the line is ready to paste.
type Markup struct{ Before, Hole, After string }

func (m Markup) String() string { return m.Before + m.Hole + m.After }

// Holes returns the distinct placeholders in the changes, in order.
func (p *Proof) Holes() []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range p.Changes {
		for _, m := range c.Add {
			if m.Hole != "" && !seen[m.Hole] {
				seen[m.Hole] = true
				out = append(out, m.Hole)
			}
		}
	}
	return out
}

// NewTags returns the lines to paste, one per line, or "" when there is
// nothing to add.
func (p *Proof) NewTags() string {
	var b strings.Builder
	for _, c := range p.Changes {
		for _, m := range c.Add {
			b.WriteString(m.String() + "\n")
		}
	}
	return b.String()
}

// Placeholders. They read as instructions, so one that gets pasted by
// mistake is easy to spot.
const (
	holePicture = "your-picture.jpg"
	holeTitle   = "Title of this page"
	holeShort   = "The same title, shortened"
	holeDesc    = "One sentence about this page"
)

// limits on what is copied out of a page into the output.
const (
	maxChanges  = 24
	maxOldValue = 200 // longer values are shortened in the struck-out line
	maxNewValue = 600 // longer values are not worth copying into a new tag
)

func attrFor(key string) string {
	if strings.HasPrefix(key, "twitter:") {
		return "name"
	}
	return "property"
}

func open(attr, key string) string {
	return fmt.Sprintf(`<meta %s="%s" content="`, attr, html.EscapeString(clean(clip(key, 60))))
}

// clean makes a value safe to print on one line: page text can hold newlines
// and terminal control codes.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
}

func tag(key, value string) Markup {
	return Markup{Before: open(attrFor(key), key) + html.EscapeString(clean(value)) + `">`}
}

func hole(key, before, hole string) Markup {
	return Markup{Before: open(attrFor(key), key) + html.EscapeString(before), Hole: hole, After: `">`}
}

// old is a tag as it is on the page now.
func old(t parse.Tag) Markup {
	return Markup{Before: open(t.Attr, t.Key) + html.EscapeString(clip(clean(t.Value), maxOldValue)) + `">`}
}

type changer struct {
	p     *Proof
	m     *parse.Meta
	final string // the page's own address
	used  map[string]bool
}

func (c *changer) add(ch Change) {
	if len(c.p.Changes) < maxChanges {
		c.p.Changes = append(c.p.Changes, ch)
	}
}

// replace swaps every tag with the given keys for one new line.
func (c *changer) replace(m Markup, optional bool, note string, keys ...string) {
	ch := Change{Add: []Markup{m}, Optional: optional, Note: note}
	for _, k := range keys {
		for _, t := range c.m.All(k) {
			if len(ch.Del) < 4 {
				ch.Del = append(ch.Del, old(t))
			}
		}
		c.used[k] = true
	}
	c.add(ch)
}

func (c *changer) remove(note string, keys ...string) {
	ch := Change{Note: note}
	for _, k := range keys {
		for _, t := range c.m.All(k) {
			if len(ch.Del) < 4 {
				ch.Del = append(ch.Del, old(t))
			}
		}
		c.used[k] = true
	}
	if len(ch.Del) > 0 {
		c.add(ch)
	}
}

// changes works out the tags to change. It only ever writes values that are
// already on the page, values it measured, and visible placeholders.
func (p *Proof) changes(r *inspect.Result, facts []fact) {
	c := &changer{p: p, m: r.Meta, final: r.URL, used: map[string]bool{}}
	if r.Page != nil && r.Page.FinalURL != "" {
		c.final = r.Page.FinalURL
	}
	c.picture(facts)
	c.card()
	c.title()
	c.description()
	c.identity()
	c.rest()

	p.Optional = true
	for _, ch := range p.Changes {
		p.Optional = p.Optional && ch.Optional
	}
	var todo []string
	for _, h := range p.Holes() {
		switch h {
		case holePicture:
			p.Hint = fmt.Sprintf("Make a %d by %d picture first, then use its full address.", rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight)
		default:
			todo = append(todo, h)
		}
	}
	if len(todo) > 0 {
		p.Hint = strings.TrimSpace(p.Hint + " Write your own words where the text is marked.")
	}
}

func factFor(facts []fact, id string) fact {
	for _, f := range facts {
		if f.app.ID == id {
			return f
		}
	}
	return fact{}
}

// picture handles og:image, twitter:image and their size tags.
func (c *changer) picture(facts []fact) {
	og := factFor(facts, "facebook") // reads og:image and nothing else
	x := factFor(facts, "x")         // reads twitter:image first
	hasOG, hasTw := len(c.m.OGImages) > 0, len(c.m.TwImages) > 0
	bad := func(f fact) bool {
		switch f.fault {
		case noTag, unusable, tooFewPixels, cropped:
			return true
		case cardType: // X has not asked for a large card yet; judge the picture as if it had
			w, h := f.card.ImageWidth, f.card.ImageHeight
			_, _, cw, ch := rules.CropTo(w, h, rules.Limits.LargeAspect)
			return w < rules.Limits.LargeMinWidth || h < rules.Limits.LargeMinHeight ||
				1-float64(cw)*float64(ch)/(float64(w)*float64(h)) > cropTolerance
		}
		return tooHeavy(f.card)
	}

	switch {
	case !hasOG && hasTw && !bad(x) && x.fault != unchecked:
		// The picture exists; the other apps just do not read this tag.
		c.add(Change{Add: []Markup{tag("og:image", c.m.TwImages[0].URL)}, Note: "LinkedIn and Facebook only read og:image."})
	case bad(og):
		c.replace(hole("og:image", c.site(), holePicture), false, "", "og:image", "og:image:url")
		c.declared(rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight)
	default:
		c.address("og:image", c.m.OGImages[0], "og:image", "og:image:url")
		if og.card.Image {
			c.declared(og.card.ImageWidth, og.card.ImageHeight)
		}
	}
	if !hasTw || !hasOG && !bad(x) {
		return
	}
	same := hasOG && c.m.TwImages[0].URL == c.m.OGImages[0].URL
	switch {
	case same && c.used["og:image"], bad(x) && !same:
		c.remove("X uses og:image when twitter:image is not there.", "twitter:image", "twitter:image:src")
	default:
		c.address("twitter:image", c.m.TwImages[0], "twitter:image", "twitter:image:src")
	}
}

// address rewrites an image address that not every app can follow.
func (c *changer) address(key string, img parse.Image, keys ...string) {
	u, err := url.Parse(img.URL)
	if err != nil || len(img.URL) > maxNewValue {
		return
	}
	switch {
	case img.Raw != img.URL && u.IsAbs() && !absolute(img.Raw):
		c.replace(tag(key, img.URL), false, "", keys...)
	case u.Scheme == "http" && !local(u.Hostname()):
		u.Scheme = "https"
		c.replace(tag(key, u.String()), false, "Open the https address yourself first to make sure it works.", keys...)
	}
}

func absolute(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.IsAbs()
}

func local(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasPrefix(host, "127.") || host == "::1"
}

func tooHeavy(card rules.Card) bool {
	pr := card.ImageProbe
	return card.Image && (pr.Resp.Truncated || pr.Resp.Size > rules.Limits.ImageWarnBytes)
}

// declared corrects og:image:width and og:image:height when they are present
// and do not match the picture.
func (c *changer) declared(w, h int) {
	for _, d := range []struct {
		key  string
		want int
	}{{"og:image:width", w}, {"og:image:height", h}} {
		if v := c.m.Get(d.key); v != "" && v != fmt.Sprint(d.want) && len(c.m.OGImages) < 2 {
			c.replace(tag(d.key, fmt.Sprint(d.want)), false, "", d.key)
		}
	}
}

// site is the origin the page lives on, with a trailing slash.
func (c *changer) site() string {
	for _, s := range []string{c.m.Canonical(), c.m.Get("og:url"), c.final} {
		u, err := url.Parse(s)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && len(u.Host) < 100 {
			return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}).String()
		}
	}
	return "https://example.com/"
}

func (c *changer) card() {
	card := rules.TwitterCard(c.m)
	if card == "summary_large_image" || card == "app" || card == "player" {
		return
	}
	c.replace(tag("twitter:card", "summary_large_image"), false, "", "twitter:card")
}

func (c *changer) title() {
	og := c.m.Get("og:title")
	switch t := c.m.Title(); {
	case og == "" && t != "" && len(t) <= maxNewValue && len([]rune(t)) <= rules.Limits.TitleMax:
		c.replace(tag("og:title", t), false, "", "og:title")
	case og == "" && t != "":
		c.replace(hole("og:title", "", holeShort), false, "", "og:title")
	case og == "":
		c.replace(hole("og:title", "", holeTitle), false, "", "og:title")
	case len([]rune(og)) > rules.Limits.TitleMax:
		c.replace(hole("og:title", "", holeShort), false, fmt.Sprintf("%d characters now. Aim for %d or fewer.", len([]rune(og)), rules.Limits.TitleMax), "og:title")
	}
}

func (c *changer) description() {
	og := c.m.Get("og:description")
	switch d := c.m.Description(); {
	case og == "" && d != "" && len([]rune(d)) <= rules.Limits.DescriptionMax:
		c.replace(tag("og:description", d), true, "", "og:description")
	case og == "" && d == "":
		c.replace(hole("og:description", "", holeDesc), false, "", "og:description")
	case og == "", len([]rune(og)) > rules.Limits.DescriptionMax:
		n := max(len([]rune(og)), len([]rune(d)))
		c.replace(hole("og:description", "", holeDesc), false, fmt.Sprintf("%d characters now. Aim for %d or fewer.", n, rules.Limits.DescriptionMax), "og:description")
	}
}

// identity handles og:url and og:type.
func (c *changer) identity() {
	if !c.m.Has("og:type") {
		c.replace(tag("og:type", "website"), false, "", "og:type")
	}
	canon, ogURL := c.m.Canonical(), c.m.Get("og:url")
	if len(canon) > maxNewValue || len(c.final) > maxNewValue || !web(c.final) {
		return
	}
	same := func(a, b string) bool { return rules.NormalizeURL(a) == rules.NormalizeURL(b) }
	switch {
	case ogURL == "" && web(canon):
		c.replace(tag("og:url", canon), false, "", "og:url")
	case ogURL == "":
		c.replace(tag("og:url", c.final), false, "", "og:url")
	case !absolute(ogURL):
		want := c.final
		if web(canon) {
			want = canon
		}
		c.replace(tag("og:url", want), false, "", "og:url")
	case !web(canon) || same(canon, ogURL):
	case same(ogURL, c.final):
		link := func(href string) Markup {
			return Markup{Before: `<link rel="canonical" href="` + html.EscapeString(clip(clean(href), maxOldValue)) + `">`}
		}
		c.add(Change{Del: []Markup{link(c.m.Canonicals[0].Href)}, Add: []Markup{link(c.final)}, Note: "The canonical link and og:url should name the same address."})
	default:
		c.replace(tag("og:url", canon), false, "The canonical link and og:url should name the same address.", "og:url")
	}
}

func web(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// rest handles conflicts, tags outside <head>, and og: tags written with
// name=, for every key the steps above did not already rewrite.
func (c *changer) rest() {
	seen := map[string]int{}
	for _, t := range c.m.Tags {
		seen[t.Key]++
	}
	single := map[string]bool{}
	for _, k := range rules.SingleValued {
		single[k] = true
	}
	done := map[string]bool{}
	for _, t := range c.m.Tags {
		if c.used[t.Key] || done[t.Key] || len(t.Value) > maxNewValue {
			continue
		}
		switch {
		case single[t.Key] && seen[t.Key] > 1 && conflict(c.m.All(t.Key)):
			done[t.Key] = true
			ch := Change{Note: "Keep one. Apps disagree about which of several they use."}
			for _, d := range c.m.All(t.Key)[1:] {
				if d.Value != t.Value && len(ch.Del) < 4 {
					ch.Del = append(ch.Del, old(d))
				}
			}
			c.add(ch)
		case t.InBody:
			done[t.Key] = true
			c.add(Change{Del: []Markup{old(t)}, Add: []Markup{tag(t.Key, t.Value)}, Note: "Move it from <body> into <head>."})
		case strings.HasPrefix(t.Key, "og:") && t.Attr == "name":
			done[t.Key] = true
			c.add(Change{Del: []Markup{old(t)}, Add: []Markup{tag(t.Key, t.Value)}, Optional: true, Note: "Open Graph tags use property, not name."})
		}
	}
}

func conflict(tags []parse.Tag) bool {
	for _, t := range tags {
		if t.Value != tags[0].Value {
			return true
		}
	}
	return false
}
