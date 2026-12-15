package report

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"regexp"
	"strings"

	"github.com/jordanotomu/ogpeek/internal/imgsize"
	"github.com/jordanotomu/ogpeek/internal/inspect"
	"github.com/jordanotomu/ogpeek/internal/rules"
)

//go:embed report.html.tmpl
var htmlTemplate string

// maxEmbedBytes caps how large an image is inlined as a data: URI. Bigger
// images get a placeholder so the report stays a reasonable size.
const maxEmbedBytes = 4 << 20

var tmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"plural": plural,
	"badge": func(l rules.Level) string {
		return map[rules.Level]string{rules.Pass: "✓", rules.Info: "i", rules.Warn: "!", rules.Fail: "✕"}[l]
	},
}).Parse(htmlTemplate))

type htmlView struct {
	Version string
	Strict  bool
	OK      bool
	Summary rules.Summary
	Targets []targetView
}

type targetView struct {
	*inspect.Result
	Heading string // page title, or the target when there is none
	Address string
	Cards   []cardView
	Issues  []rules.Finding // everything that is not a pass, in check order
	Passed  []rules.Finding
}

type cardView struct {
	rules.Card
	Img     template.URL // data: URI, or "" for a placeholder
	ImgNote string       // why there is no image
	Icon    template.URL
	Accent  template.CSS
	Thumb   bool // has an image, but shown small
}

// HTML writes a self-contained report: inline CSS, images as data: URIs,
// and no external requests.
func HTML(w io.Writer, results []*inspect.Result, version string, strict bool) error {
	v := htmlView{Version: version, Strict: strict, OK: OK(results, strict), Summary: Total(results)}
	for _, r := range results {
		t := targetView{Result: r, Address: r.URL, Heading: r.Target}
		if r.Meta != nil {
			if title, _ := r.Meta.Lookup("og:title", "<title>"); title != "" {
				t.Heading = title
			}
		}
		if r.Page != nil && r.Page.FinalURL != "" {
			t.Address = r.Page.FinalURL
		}
		if r.File != "" {
			t.Address = r.File
		}
		for _, c := range r.Cards {
			t.Cards = append(t.Cards, newCardView(c))
		}
		for _, f := range r.Findings {
			if f.Level == rules.Pass {
				t.Passed = append(t.Passed, f)
			} else {
				t.Issues = append(t.Issues, f)
			}
		}
		v.Targets = append(v.Targets, t)
	}
	return tmpl.Execute(w, v)
}

func newCardView(c rules.Card) cardView {
	cv := cardView{Card: c, Accent: template.CSS(safeColor(c.ThemeColor, "#1e1f22"))}
	switch {
	case c.ImageURL == "":
		cv.ImgNote = "no image tag"
	case !c.Image:
		cv.ImgNote = "image not usable"
	default:
		cv.Img, cv.ImgNote = dataURI(c.ImageProbe)
		cv.Thumb = !c.Large
	}
	if c.IconProbe != nil && c.IconProbe.OK() {
		cv.Icon, _ = dataURI(c.IconProbe)
	}
	return cv
}

var mimeByFormat = map[imgsize.Format]string{
	imgsize.PNG: "image/png", imgsize.JPEG: "image/jpeg", imgsize.GIF: "image/gif",
	imgsize.WebP: "image/webp", imgsize.ICO: "image/x-icon", imgsize.SVG: "image/svg+xml",
}

func dataURI(p *rules.Probe) (template.URL, string) {
	if !p.OK() {
		return "", "image not usable"
	}
	body := p.Resp.Body
	switch mt := mimeByFormat[p.Resp.Image.Format]; {
	case len(body) == 0:
		return "", "image not embedded"
	case p.Resp.Truncated || len(body) > maxEmbedBytes:
		return "", fmt.Sprintf("too large to embed (%s)", rules.HumanBytes(p.Resp.Size))
	case mt == "" || mt == "image/svg+xml":
		// SVG is never shown: it is not a valid preview image, and inlining
		// untrusted SVG is not worth the risk.
		return "", "format not shown"
	default:
		// The MIME type comes from the sniffed header, not the server, and
		// the payload is base64, so the URI cannot break out of the attribute.
		return template.URL("data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(body)), ""
	}
}

var colorRE = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]{3,20}|rgba?\([0-9.,%\s]+\)|hsla?\([0-9.,%\sdeg]+\))$`)

// safeColor returns c if it is a plain CSS colour, otherwise fallback.
func safeColor(c, fallback string) string {
	c = strings.TrimSpace(c)
	if colorRE.MatchString(c) {
		return c
	}
	return fallback
}
