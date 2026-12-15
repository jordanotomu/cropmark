package rules

import (
	"math"
	"net/url"
	"strings"

	"github.com/jordanotomu/cropmark/internal/parse"
)

// Card is what one platform's preview would show, resolved from the
// platform's fallback chains.
type Card struct {
	Platform    string `json:"platform"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	TitleFrom   string `json:"title_from,omitempty"`
	Description string `json:"description,omitempty"`
	DescFrom    string `json:"description_from,omitempty"`
	SiteName    string `json:"site_name,omitempty"`
	Domain      string `json:"domain"`
	ImageURL    string `json:"image_url,omitempty"`
	ImageFrom   string `json:"image_from,omitempty"`
	ImageWidth  int    `json:"image_width,omitempty"`
	ImageHeight int    `json:"image_height,omitempty"`
	// Image is false when there is no usable image (missing, unreachable,
	// unsupported or too small), even if a URL was declared.
	Image       bool   `json:"image"`
	Large       bool   `json:"large"`
	TwitterCard string `json:"twitter_card,omitempty"`
	ThemeColor  string `json:"theme_color,omitempty"`
	IconURL     string `json:"icon_url,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	Note        string `json:"note"`

	ImageProbe *Probe `json:"-"`
	IconProbe  *Probe `json:"-"`
}

// PlatformByID returns the platform with the given ID.
func PlatformByID(id string) (Platform, bool) {
	for _, p := range Platforms {
		if p.ID == id {
			return p, true
		}
	}
	return Platform{}, false
}

// SizeRule reports whether the platform picks its large layout by the size of
// the picture. The others wait for twitter:card to ask for it.
func (p Platform) SizeRule() bool {
	return p.LargeImage(Card{ImageWidth: Limits.LargeMinWidth, ImageHeight: Limits.LargeMinHeight})
}

// CropTo returns the largest centred rectangle of the given width:height that
// fits in a w by h picture. An aspect of zero keeps the whole picture.
func CropTo(w, h int, aspect float64) (x, y, cw, ch int) {
	cw, ch = w, h
	if aspect <= 0 || w <= 0 || h <= 0 {
		return 0, 0, cw, ch
	}
	if float64(w)/float64(h) > aspect {
		cw = max(1, int(math.Round(float64(h)*aspect)))
	} else {
		ch = max(1, int(math.Round(float64(w)/aspect)))
	}
	return (w - cw) / 2, (h - ch) / 2, cw, ch
}

// Cards resolves a Card for every platform.
func Cards(in *Input) []Card {
	out := make([]Card, 0, len(Platforms))
	for _, p := range Platforms {
		out = append(out, p.Card(in))
	}
	return out
}

// Card resolves this platform's preview for the input.
func (p Platform) Card(in *Input) Card {
	m := in.Meta
	c := Card{
		Platform:    p.ID,
		Name:        p.Name,
		Domain:      displayDomain(in),
		TwitterCard: TwitterCard(m),
		Note:        p.Note,
	}
	c.Title, c.TitleFrom = m.Lookup(p.Title...)
	if p.ShowsDescription {
		c.Description, c.DescFrom = m.Lookup(p.Desc...)
	}
	c.SiteName, _ = m.Lookup(p.Site...)
	if p.UsesThemeColor {
		c.ThemeColor = m.ThemeColor()
	}
	var t1, t2 bool
	c.Title, t1 = truncate(c.Title, p.TitleChars)
	c.Description, t2 = truncate(c.Description, p.DescChars)
	c.Truncated = t1 || t2

	for _, key := range p.Image {
		img, ok := imageFor(m, key)
		if !ok {
			continue
		}
		c.ImageURL, c.ImageFrom = img.URL, key
		pr := in.probe(img.URL)
		c.ImageProbe = pr
		if pr.OK() && contains(SupportedImageFormats, string(pr.Resp.Image.Format)) && pr.Resp.Image.Measured() {
			info := pr.Resp.Image
			c.ImageWidth, c.ImageHeight = info.Width, info.Height
			c.Image = info.Width >= Limits.ImageMinWidth && info.Height >= Limits.ImageMinHeight
		}
		break
	}
	if c.Image && p.LargeImage != nil {
		c.Large = p.LargeImage(c)
	}
	if p.UsesIcon && in.Icon != nil {
		c.IconURL = in.Icon.URL
		c.IconProbe = in.Icon
	}
	return c
}

func imageFor(m *parse.Meta, key string) (parse.Image, bool) {
	switch key {
	case "og:image":
		if len(m.OGImages) > 0 {
			return m.OGImages[0], true
		}
	case "twitter:image":
		if len(m.TwImages) > 0 {
			return m.TwImages[0], true
		}
	}
	return parse.Image{}, false
}

// displayDomain is the host a card shows: the page that was fetched, or for
// offline checks og:url / canonical, without a leading "www.".
func displayDomain(in *Input) string {
	var candidates []string
	if in.Page != nil {
		candidates = append(candidates, in.Page.FinalURL)
	}
	candidates = append(candidates, in.Meta.Get("og:url"), in.Meta.Canonical(), in.Meta.BaseURL)
	for _, s := range candidates {
		u, err := url.Parse(s)
		if err == nil && u.Host != "" {
			return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		}
	}
	return ""
}

// truncate shortens s to at most n runes, ending in an ellipsis, breaking at
// a word boundary when one is reasonably close. n <= 0 means no limit.
func truncate(s string, n int) (string, bool) {
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s, false
	}
	cut := string(r[:n-1])
	// Back up to a word boundary unless the cut already falls on one.
	if r[n-1] != ' ' {
		if i := strings.LastIndexByte(cut, ' '); i > len(cut)*3/4 {
			cut = cut[:i]
		}
	}
	return strings.TrimRight(cut, " ,.;:-–—") + "…", true
}
