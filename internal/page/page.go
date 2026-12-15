// Package page draws proofs as HTML. The web page and the --html report are
// the same templates and the same stylesheet, so a change to one is a change
// to both.
package page

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"regexp"
	"strings"

	"github.com/jordanotomu/cropmark/internal/imgsize"
	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/proof"
	"github.com/jordanotomu/cropmark/internal/rules"
	"github.com/jordanotomu/cropmark/internal/thumb"
)

var (
	//go:embed tokens.css
	tokensCSS string
	//go:embed page.css
	pageCSS string
	//go:embed page.html.tmpl
	source string
	//go:embed app.js
	appJS []byte
	//go:embed assets/schibsted-grotesk.woff2
	font []byte
	//go:embed assets/icon.png
	icon []byte
	//go:embed assets/card.png
	card []byte
)

const fontFace = `@font-face { font-family: "Schibsted Grotesk"; src: url(%s) format("woff2"); font-weight: 400 900; font-display: swap; }
`

// Asset is a static file the page needs.
type Asset struct {
	MIME string
	Data []byte
}

// Assets are served by name from the site root.
var Assets = map[string]Asset{
	"page.css":                {"text/css; charset=utf-8", []byte(fmt.Sprintf(fontFace, "/schibsted-grotesk.woff2") + tokensCSS + pageCSS)},
	"app.js":                  {"text/javascript; charset=utf-8", appJS},
	"schibsted-grotesk.woff2": {"font/woff2", font},
	"icon.png":                {"image/png", icon},
	"card.png":                {"image/png", card},
}

// stamp changes whenever a stylesheet or script does, so browsers can keep
// them forever.
var stamp = func() string {
	h := sha256.New()
	h.Write(Assets["page.css"].Data)
	h.Write(appJS)
	return hex.EncodeToString(h.Sum(nil))[:10]
}()

var tmpl = template.Must(template.New("page").Funcs(template.FuncMap{
	"word": func(l rules.Level) string {
		return map[rules.Level]string{rules.Pass: "passed", rules.Info: "note", rules.Warn: "warning", rules.Fail: "failed"}[l]
	},
}).Parse(source))

// about is the description used in the page's own tags. It is short enough to
// fit in every card, which this tool would otherwise point out.
const about = "Paste a link and see its preview in six apps, what gets cropped, and the tags to fix it."

// Index is what the web page shows.
type Index struct {
	URL    string // the link as typed
	Base   string // the site's own origin, or "" when unknown
	Result *inspect.Result
	Proof  *proof.Proof // nil on the first screen; without Result when the link was refused
}

type indexView struct {
	Title, Home, About, URL, Base, Stamp string
	Checked, Invalid                     bool
	Headline, Detail                     string
	Result                               *resultView
	Needs                                []need
	Starter                              []proof.Change
	StarterText                          string
}

// Write draws the whole document, or with fragment set, only the part inside
// <main> that the script swaps in.
func Write(w io.Writer, in Index, fragment bool) error {
	v := indexView{
		Home: "cropmark: see a link’s preview before you share it", About: about, URL: in.URL, Base: in.Base, Stamp: stamp,
		Headline: "Paste a link to see its preview in six apps.",
		Detail:   "You get the crop each app makes, the words it cuts off, and the exact tags to fix.",
		Needs:    needs, Starter: proof.Starter(),
	}
	v.StarterText = (&proof.Proof{Changes: v.Starter}).NewTags()
	if p := in.Proof; p != nil {
		v.Checked = true
		v.Headline, v.Detail = p.Headline, p.Detail
		v.Title = p.Headline + " cropmark"
		v.Invalid = p.State == proof.Unread
		if !v.Invalid {
			v.Result = newResult("r", in.Result, p, false)
		}
	}
	name := "index"
	if fragment {
		name = "main"
	}
	return tmpl.ExecuteTemplate(w, name, v)
}

// need is one row of the table on the first screen.
type need struct{ Name, When, Text string }

var needs = func() []need {
	var out []need
	for _, id := range []string{"imessage", "x", "linkedin", "facebook", "slack", "discord"} {
		p, _ := rules.PlatformByID(id)
		n := need{Name: p.Short, When: "twitter:card is summary_large_image", Text: "Title"}
		if p.SizeRule() {
			n.When = fmt.Sprintf("it is at least %d by %d", rules.Limits.LargeMinWidth, rules.Limits.LargeMinHeight)
		}
		switch {
		case p.Large.DescLines > 0:
			n.Text = "Title and description"
		case p.ShowsDescription:
			n.Text = "Title, and the description on small cards"
		}
		out = append(out, n)
	}
	return out
}()

type resultView struct {
	*proof.Proof
	ID          string
	Report      bool
	Address     string
	Symbols     []symbol
	Figures     []*figure
	Apps        []appView
	Picked      string
	Checks      []rules.Finding
	ChecksTitle string
	Counts      string
}

// symbol is a picture that the proof and the cards draw from, so its bytes
// appear in the document once however many times it is shown.
type symbol struct {
	ID      string
	W, H    int
	Href    template.URL
	Undrawn string // why the picture is measured but not drawn
}

type figure struct {
	proof.View
	AppIDs     string
	Box        string // viewBox
	Symbol     string
	PicW, PicH int
	Name, Size string
	Undrawn    string
	Fade       string
	Alt, Why   string
	WantLabel  *label
	KeepLabel  *label
}

// label is a caption drawn inside the proof. X and Y are percentages.
type label struct {
	X, Y   string
	Figure *figure
}

type appView struct {
	proof.App
	Address string
	Symbol  string
	Class   string
	W, H    int
	IconURI template.URL
	Accent  string
}

// Titled is false when the address is standing in for a missing title.
func (a appView) Titled() bool { return a.Title.String() != a.Domain }

func newResult(id string, r *inspect.Result, p *proof.Proof, report bool) *resultView {
	v := &resultView{Proof: p, ID: id, Report: report, Address: r.URL}
	if r.Page != nil && r.Page.FinalURL != "" {
		v.Address = r.Page.FinalURL
	}
	if r.File != "" {
		v.Address = r.File
	}
	for i, pic := range p.Pictures {
		v.Symbols = append(v.Symbols, newSymbol(fmt.Sprintf("%s-pic%d", id, i), pic))
	}
	alt := ""
	if r.Meta != nil && len(r.Meta.OGImages) > 0 {
		alt = shorten(r.Meta.OGImages[0].Alt, 200)
	}
	for _, view := range p.Views {
		v.Figures = append(v.Figures, v.figure(view, alt))
	}
	if len(p.Views) > 0 {
		v.Picked = p.Views[0].Apps[0]
	}
	for _, a := range p.Apps {
		av := appView{App: a, Address: shorten(v.Address, 120), Accent: SafeColor(a.Accent, "#1e1f22")}
		if a.Picture >= 0 {
			pic := p.Pictures[a.Picture]
			av.Symbol, av.W, av.H = v.Symbols[a.Picture].ID, pic.W, pic.H
			av.Class = "th"
			if a.Kind == proof.Large {
				av.Class = "pic"
				if most := map[bool]float64{true: 1.2, false: 0.95}[a.ID == "imessage"]; float64(a.Crop.H) > most*float64(a.Crop.W) {
					av.Class = "pic tall"
				}
			}
		}
		av.IconURI = iconURI(a.Icon)
		v.Apps = append(v.Apps, av)
	}
	for _, f := range r.Findings {
		// A value from the page can be any length. The report is for the
		// person's own files and keeps more of it.
		f.Message = shorten(f.Message, 400)
		v.Checks = append(v.Checks, f)
	}
	s := r.Summary
	v.Counts = strings.Join(counts(s), ", ")
	v.ChecksTitle = fmt.Sprintf("Every check: %s", v.Counts)
	return v
}

func counts(s rules.Summary) []string {
	var out []string
	add := func(n int, one, many string) {
		switch {
		case n == 1:
			out = append(out, "1\u00a0"+one)
		case n > 1:
			out = append(out, fmt.Sprintf("%d\u00a0%s", n, many))
		}
	}
	add(s.Fail, "failed", "failed")
	add(s.Warn, "warning", "warnings")
	add(s.Info, "note", "notes")
	add(s.Pass, "passed", "passed")
	return out
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// pictureSize is the longest side pictures are redrawn at: twice the width of
// the proof on a desktop, for sharp screens.
const pictureSize = 1120

func newSymbol(id string, pic proof.Picture) symbol {
	s := symbol{ID: id, W: pic.W, H: pic.H}
	img, err := thumb.Make(pic.Probe.Resp.Body, *pic.Probe.Resp.Image, pictureSize)
	switch {
	case err == thumb.ErrTooBig:
		s.Undrawn = "It has too many pixels to draw here, so only its shape is shown."
	case err != nil:
		s.Undrawn = "It could not be drawn here, so only its shape is shown."
	default:
		s.Href = dataURI(img.MIME, img.Data)
	}
	return s
}

// dataURI is safe to mark as trusted: the type is one of ours and the rest is
// base64, so nothing in it can leave the attribute.
func dataURI(mime string, data []byte) template.URL {
	return template.URL("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data))
}

// maxIconBytes caps an .ico that is passed through as it came.
const maxIconBytes = 64 << 10

func iconURI(p *rules.Probe) template.URL {
	if p == nil || !p.OK() || len(p.Resp.Body) == 0 {
		return ""
	}
	if img, err := thumb.Make(p.Resp.Body, *p.Resp.Image, 80); err == nil {
		return dataURI(img.MIME, img.Data)
	}
	// Icons in .ico files cannot be redrawn with the decoders here. An <img>
	// runs nothing, and the header was checked, so a small one can go as is.
	if p.Resp.Image.Format == imgsize.ICO && len(p.Resp.Body) <= maxIconBytes && !p.Resp.Truncated {
		return dataURI("image/x-icon", p.Resp.Body)
	}
	return ""
}

// What says whose crop a figure shows.
func (v *resultView) What(f *figure) string {
	switch {
	case f.Everyone:
		return "What people see"
	case len(f.Apps) == 1:
		return "What " + f.Names + " shows"
	}
	return "What " + f.Names + " show"
}

// drawn is the width in CSS pixels the proof is designed at. Whether a label
// fits beside a shape is decided at this width; narrower screens use the key
// under the drawing instead.
const drawn = 540

func (v *resultView) figure(view proof.View, alt string) *figure {
	f := &figure{View: view, AppIDs: strings.Join(view.Apps, " ")}
	c := view.Canvas
	f.Box = fmt.Sprintf("%d %d %d %d", c.X, c.Y, c.W, c.H)
	px := func(n int) float64 { return float64(n) * drawn / float64(c.W) }
	at := func(n, from, size int) string { return fmt.Sprintf("%.2f%%", 100*float64(n-from)/float64(size)) }

	if view.Picture < 0 {
		f.Why = "No picture, because " + view.Reason
		f.Alt = "An empty outline of the shape a large preview needs, 1200 by 630"
		f.WantLabel = &label{X: "100%", Y: "0%"}
		return f
	}
	pic, sym := v.Pictures[view.Picture], v.Symbols[view.Picture]
	f.Symbol, f.PicW, f.PicH, f.Name, f.Size, f.Undrawn = sym.ID, pic.W, pic.H, pic.Name, pic.Size, sym.Undrawn
	k, w := view.Crop, view.Want
	f.Fade = fmt.Sprintf("M0 0H%dV%dH0ZM%d %dH%dV%dH%dZ", pic.W, pic.H, k.X, k.Y, k.X+k.W, k.Y+k.H, k.X)
	f.Alt = fmt.Sprintf("The preview picture, %d by %d", pic.W, pic.H)
	if alt != "" && pic.Source == "og:image" {
		f.Alt += ", described as “" + alt + "”"
	}
	if view.Whole {
		f.Alt += ". All of it is shown."
	} else {
		f.Alt += fmt.Sprintf(". Only a %d by %d part from the middle is shown.", k.W, k.H)
	}

	// The wanted shape is labelled in its top right corner, when that corner
	// is clear of the picture.
	wantTop := px(w.Y - c.Y)
	if w.W > 0 && (px(w.X+w.W-pic.W) >= 200 || (w.Y < 0 && px(-w.Y) >= 46)) {
		f.WantLabel = &label{X: at(w.X+w.W, c.X, c.W), Y: at(w.Y, c.Y, c.H)}
	}
	// The crop is labelled beside its bottom right corner, when there is room
	// and the two labels do not meet.
	what := v.What(f)
	room := px(c.X + c.W - (k.X + k.W))
	bottom := px(k.Y + k.H - c.Y)
	if room >= float64(len([]rune(what)))*8+24 && (f.WantLabel == nil || bottom-60 > wantTop+50) && px(k.H) > 50 {
		f.KeepLabel = &label{X: at(k.X+k.W, c.X, c.W), Y: at(k.Y+k.H, c.Y, c.H), Figure: f}
	}
	return f
}

var colorRE = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]{3,20}|rgba?\([0-9.,%\s]+\)|hsla?\([0-9.,%\sdeg]+\))$`)

// SafeColor returns c if it is a plain CSS color, otherwise fallback.
func SafeColor(c, fallback string) string {
	c = strings.TrimSpace(c)
	if colorRE.MatchString(c) {
		return c
	}
	return fallback
}

// Report draws a self-contained report: one file, no requests, no script.
func Report(w io.Writer, results []*inspect.Result, version, footer string) error {
	v := struct {
		Version, Footer string
		CSS             template.CSS
		Results         []*resultView
	}{Version: version, Footer: footer}
	// The stylesheet and font are this package's own files.
	v.CSS = template.CSS(fmt.Sprintf(fontFace, "data:font/woff2;base64,"+base64.StdEncoding.EncodeToString(font)) + tokensCSS + pageCSS)
	for i, r := range results {
		v.Results = append(v.Results, newResult(fmt.Sprintf("r%d", i), r, proof.Build(r), true))
	}
	return tmpl.ExecuteTemplate(w, "report", v)
}
