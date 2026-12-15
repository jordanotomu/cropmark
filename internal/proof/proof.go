// Package proof turns an inspection into what a person needs to read: one
// sentence saying what is wrong, the crop each app makes, a reason for how
// each card looks, and the tags to change.
//
// It is pure computation over an inspect.Result. The web page, the HTML
// report and the terminal all print what this package decides, so they
// cannot disagree.
package proof

import (
	"fmt"
	"math"
	"net/url"
	"path"
	"strings"

	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/parse"
	"github.com/jordanotomu/cropmark/internal/rules"
)

// State is the kind of outcome, for callers that lay out each differently.
type State string

// States.
const (
	Good      State = "good"      // nothing to fix
	Minor     State = "minor"     // looks right, with something small to say
	Problem   State = "problem"   // at least one app shows it badly
	NoPicture State = "nopicture" // no app has a picture to show
	NoTags    State = "notags"    // no preview tags at all
	Unread    State = "unread"    // the page could not be read
)

// Proof is everything shown about one page.
type Proof struct {
	State    State
	Headline string
	Detail   string
	// Plain replaces Detail where there is no drawing to point at. It is
	// empty when Detail works on its own.
	Plain string

	Pictures []Picture
	Views    []View // one per distinct crop; the first is shown by default
	Apps     []App  // empty when State is Unread

	Changes  []Change
	Optional bool   // every change is a tidy-up, nothing is broken
	Hint     string // what to do before pasting the new tags
}

// Picture is one preview image.
type Picture struct {
	Probe  *rules.Probe
	Source string // tag it came from
	Name   string // file name, for people
	W, H   int
	Size   string
}

// Rect is a rectangle in picture pixels.
type Rect struct{ X, Y, W, H int }

// View is a picture with one crop drawn on it, and the apps that crop it so.
type View struct {
	Apps     []string // platform IDs
	Names    string   // "X and Discord"
	Everyone bool     // every app shows this
	Picture  int      // index into Proof.Pictures, or -1 when there is none
	Reason   string   // why there is no picture
	Crop     Rect
	Whole    bool // nothing is cropped away
	Problem  bool
	// Want is the recommended 1200 by 630 shape at the same scale. It is
	// zero when the picture is already about that big or bigger.
	Want Rect
	// Canvas encloses the picture and the wanted shape. The picture's own
	// origin is 0,0, so Canvas.X and Y are zero or negative.
	Canvas Rect
}

// Kind is the layout of a card.
type Kind string

// Kinds.
const (
	Large Kind = "large"
	Small Kind = "small"
	Text  Kind = "text" // no picture
	Bare  Kind = "bare" // no card, just the link
)

// App is one app's card.
type App struct {
	ID, Name string
	Kind     Kind
	Title    Line
	Desc     Line
	Site     string // site name or domain
	Domain   string
	Picture  int // index into Proof.Pictures, or -1
	Crop     Rect
	Icon     *rules.Probe // set when the card shows the site icon
	Accent   string       // theme-color, as written
	Notes    []Note
}

// Line is a piece of text as the app shows it. When it was cut, Keep and Last
// split it so that the place it stops can be marked.
type Line struct {
	Keep, Last string
	Cut        bool
}

func (l Line) String() string { return l.Keep + l.Last }

// Note explains why a card looks the way it does.
type Note struct {
	Text    string
	Problem bool
}

// order is the order of the cards on the page. Related layouts sit together.
var order = []string{"imessage", "x", "linkedin", "facebook", "slack", "discord"}

// box is the room one layout leaves for text: the width in CSS pixels of a
// 346 pixel wide card, and the type it is set in. It mirrors page.css.
type box struct{ width, title, desc float64 }

const cardWidth = 346

var boxes = map[string]map[Kind]box{
	"imessage": {Large: {318, 13, 0}, Small: {252, 13, 0}, Text: {266, 13, 0}},
	"x":        {Large: {296, 12, 0}, Small: {214, 13, 13}, Text: {214, 13, 13}},
	"linkedin": {Large: {322, 13, 0}, Small: {214, 13, 0}, Text: {322, 13, 0}},
	"facebook": {Large: {322, 14, 13}, Small: {218, 14, 13}, Text: {322, 14, 13}},
	"slack":    {Large: {330, 13, 13}, Small: {246, 13, 13}, Text: {330, 13, 13}},
	"discord":  {Large: {318, 13, 13}, Small: {234, 13, 13}, Text: {318, 13, 13}},
}

// Build computes the proof for a result.
func Build(r *inspect.Result) *Proof {
	p := &Proof{}
	if p.unread(r) {
		return p
	}
	facts := make([]fact, 0, len(order))
	for _, id := range order {
		for _, c := range r.Cards {
			if c.Platform == id {
				facts = append(facts, p.app(r, c))
			}
		}
	}
	for _, f := range facts {
		p.Apps = append(p.Apps, f.app)
	}
	p.views(facts)
	p.changes(r, facts)
	p.verdict(r, facts)
	return p
}

// fact is an App plus what the verdict needs to reason about it.
type fact struct {
	app   App
	plat  rules.Platform
	card  rules.Card
	fault fault
	lost  float64 // share of the picture cropped away, 0 to 1
}

// fault is the main thing wrong with one card's picture.
type fault int

const (
	fine         fault = iota
	noTag              // no image tag this app reads
	unusable           // tag present, picture cannot be shown
	unchecked          // picture was not fetched
	tooFewPixels       // shown small because of its size
	cardType           // shown small because of twitter:card
	cropped            // shown large, with a visible loss
)

func (p *Proof) app(r *inspect.Result, c rules.Card) fact {
	plat, _ := rules.PlatformByID(c.Platform)
	f := fact{plat: plat, card: c}
	a := App{ID: c.Platform, Name: plat.Short, Domain: c.Domain, Site: c.SiteName, Picture: -1, Accent: c.ThemeColor}
	if a.Site == "" || c.Platform == "x" || strings.HasPrefix(a.Site, "@") {
		a.Site = c.Domain
	}
	a.Site = clip(a.Site, 40)

	layout := plat.Small
	switch {
	case c.Image && c.Large:
		a.Kind, layout = Large, plat.Large
	case c.Image:
		a.Kind = Small
	case c.Title == "" && c.Platform == "x":
		// X builds no card from a page without twitter: or og: text.
		a.Kind = Bare
	default:
		a.Kind = Text
	}
	if c.Image {
		a.Picture = p.picture(c)
		x, y, w, h := rules.CropTo(c.ImageWidth, c.ImageHeight, layout.Aspect)
		f.lost = 1 - float64(w)*float64(h)/(float64(c.ImageWidth)*float64(c.ImageHeight))
		if f.lost < 0.01 { // a sliver nobody would notice, such as 1200x628 of 1200x630
			x, y, w, h, f.lost = 0, 0, c.ImageWidth, c.ImageHeight, 0
		}
		a.Crop = Rect{x, y, w, h}
	}
	if plat.UsesIcon && c.IconProbe.OK() && (a.Kind == Text || c.Platform == "slack") {
		a.Icon = c.IconProbe
	}

	title, _ := r.Meta.Lookup(plat.Title...)
	if title == "" {
		title = c.Domain
	}
	desc := ""
	if plat.ShowsDescription {
		desc, _ = r.Meta.Lookup(plat.Desc...)
	}
	b := boxes[c.Platform][a.Kind]
	if a.Kind != Bare {
		a.Title = line(face{b.title, c.Platform != "x"}, title, b.width, layout.TitleLines)
		a.Desc = line(face{b.desc, false}, desc, b.width, layout.DescLines)
	}

	f.fault = faultOf(c, plat, f.lost)
	a.Notes = notes(a, f, r)
	f.app = a
	return f
}

func line(f face, s string, width float64, lines int) Line {
	shown, cut := f.fit(s, width, lines)
	if !cut {
		return Line{Keep: shown}
	}
	i := strings.LastIndexByte(shown, ' ') + 1
	if len(shown)-i > 40 { // no spaces to speak of: mark the last few letters
		i = len(shown)
		for range 8 {
			i--
			for i > 0 && shown[i]&0xc0 == 0x80 {
				i--
			}
		}
	}
	return Line{Keep: shown[:i], Last: shown[i:], Cut: true}
}

// picture returns the index of the card's picture, adding it if it is new.
func (p *Proof) picture(c rules.Card) int {
	for i, pic := range p.Pictures {
		if pic.Probe == c.ImageProbe {
			return i
		}
	}
	p.Pictures = append(p.Pictures, Picture{
		Probe: c.ImageProbe, Source: c.ImageFrom, Name: fileName(c.ImageURL),
		W: c.ImageWidth, H: c.ImageHeight, Size: size(c.ImageProbe.Resp.Size),
	})
	return len(p.Pictures) - 1
}

// fileName is the last part of a URL's path, shortened in the middle when a
// CDN has made it very long.
func fileName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return clip(raw, 40)
	}
	n := path.Base(u.Path)
	if n == "/" || n == "." {
		return clip(u.Host, 40)
	}
	if r := []rune(n); len(r) > 36 {
		n = string(r[:20]) + "…" + string(r[len(r)-12:])
	}
	return n
}

// size writes a file size the way a file browser does.
func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

func faultOf(c rules.Card, plat rules.Platform, lost float64) fault {
	pr := c.ImageProbe
	switch {
	case c.ImageURL == "":
		return noTag
	case pr != nil && pr.Skipped != "":
		return unchecked
	case !c.Image:
		return unusable
	case !c.Large && plat.SizeRule():
		return tooFewPixels
	case !c.Large:
		return cardType
	case lost > cropTolerance:
		return cropped
	}
	return fine
}

// cropTolerance is the share of a picture that can go missing before it
// counts as a problem. It is the loss at the edge of the aspect check's own
// tolerance, so the sentence and the check agree.
var cropTolerance = 1 - (rules.Limits.LargeAspect-rules.Limits.AspectTolerance)/rules.Limits.LargeAspect + 0.005

// usableReason says why a declared picture cannot be shown, to follow
// "because".
func usableReason(c rules.Card) string {
	pr := c.ImageProbe
	switch {
	case !strings.HasPrefix(c.ImageURL, "http://") && !strings.HasPrefix(c.ImageURL, "https://"):
		return "the picture’s address is not a web address"
	case pr == nil || pr.Err != "" || pr.Resp == nil:
		return "the file could not be opened"
	case pr.Resp.Status < 200 || pr.Resp.Status > 299:
		return fmt.Sprintf("the picture returns %d", pr.Resp.Status)
	case pr.Resp.Image == nil:
		return "the file is not a picture"
	case pr.Resp.Image.Format == "svg":
		return "apps do not draw SVG files"
	case !pr.Resp.Image.Measured():
		return fmt.Sprintf("%s files are not widely supported", strings.ToUpper(string(pr.Resp.Image.Format)))
	case pr.Resp.Image.Width < rules.Limits.ImageMinWidth || pr.Resp.Image.Height < rules.Limits.ImageMinHeight:
		return fmt.Sprintf("%d by %d is under the %d by %d minimum", pr.Resp.Image.Width, pr.Resp.Image.Height, rules.Limits.ImageMinWidth, rules.Limits.ImageMinHeight)
	}
	return fmt.Sprintf("%s files are not widely supported", strings.ToUpper(string(pr.Resp.Image.Format)))
}

// short says which side of a picture is under the size for a large card.
func short(w, h int) string {
	L := rules.Limits
	switch {
	case w < L.LargeMinWidth && h < L.LargeMinHeight:
		return fmt.Sprintf("%d by %d is under %d by %d", w, h, L.LargeMinWidth, L.LargeMinHeight)
	case w < L.LargeMinWidth:
		return fmt.Sprintf("%d wide is under %d", w, L.LargeMinWidth)
	}
	return fmt.Sprintf("%d high is under %d", h, L.LargeMinHeight)
}

// edges names what a centred crop removes.
func edges(c rules.Card, crop Rect) string {
	if crop.H < c.ImageHeight {
		return "top and bottom"
	}
	return "sides"
}

func percent(f float64) int { return int(math.Round(f * 100)) }

func cardTypeReason(card string) string {
	switch {
	case card == "":
		return "twitter:card is missing"
	case card == "summary":
		return "twitter:card is “summary”"
	}
	return fmt.Sprintf("twitter:card is “%s”", clip(card, 24))
}

func notes(a App, f fact, r *inspect.Result) []Note {
	c := f.card
	var out []Note
	bad := func(format string, args ...any) { out = append(out, Note{fmt.Sprintf(format, args...), true}) }

	if a.Kind == Bare {
		bad("No card, because og:title is missing")
		return out
	}
	instead := "No picture"
	if a.Icon != nil && a.Kind == Text && a.ID == "imessage" {
		instead = "Only the site icon"
	}
	switch f.fault {
	case noTag:
		bad("%s, because og:image is missing", instead)
	case unusable:
		bad("%s, because %s", instead, usableReason(c))
	case unchecked:
		out = append(out, Note{Text: "Picture not checked"})
	case tooFewPixels:
		bad("Small, because %s", short(c.ImageWidth, c.ImageHeight))
	case cardType:
		bad("Small, because %s", cardTypeReason(c.TwitterCard))
	case cropped:
		e := edges(c, a.Crop)
		bad("%s cut off, %d%% of the picture", strings.ToUpper(e[:1])+e[1:], percent(f.lost))
	}
	if c.Title == "" {
		bad("No title, because og:title is missing")
	}
	if a.Title.Cut {
		bad("Title is cut off here")
	}
	if a.Desc.Cut {
		bad("Description is cut off here")
	}
	if len(out) == 0 || f.fault == unchecked && len(out) == 1 {
		text := "text fits"
		if a.Desc.Keep == "" {
			text = "title fits"
		}
		if f.fault == unchecked {
			out[0].Text += ", " + text
		} else {
			out = append(out, Note{Text: "Large picture, " + text})
		}
	}
	if c.Platform == "discord" && a.Accent == "" && !hasProblem(out) {
		out = append(out, Note{Text: "No accent color, because theme-color is missing"})
	}
	return out
}

func hasProblem(ns []Note) bool {
	for _, n := range ns {
		if n.Problem {
			return true
		}
	}
	return false
}

// views groups apps that show the same part of the same picture.
func (p *Proof) views(facts []fact) {
	for _, f := range facts {
		bad := f.fault != fine && f.fault != unchecked
		found := false
		for i := range p.Views {
			v := &p.Views[i]
			if v.Picture == f.app.Picture && v.Crop == f.app.Crop && (v.Picture >= 0 || v.Reason == reason(f)) {
				v.Apps = append(v.Apps, f.app.ID)
				v.Problem = v.Problem || bad
				found = true
				break
			}
		}
		if !found {
			p.Views = append(p.Views, View{Apps: []string{f.app.ID}, Picture: f.app.Picture, Crop: f.app.Crop, Problem: bad, Reason: reason(f)})
		}
	}
	for i := range p.Views {
		v := &p.Views[i]
		v.Everyone = len(v.Apps) == len(facts)
		v.Names = names(v.Apps)
		if v.Picture >= 0 {
			pic := p.Pictures[v.Picture]
			v.Whole = v.Crop.W == pic.W && v.Crop.H == pic.H
			v.frame(pic)
		} else {
			w, h := rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight
			v.Want = Rect{0, 0, w, h}
			v.Canvas = v.Want
		}
	}
	// Show the biggest problem first, then whatever most apps show.
	best := 0
	for i, v := range p.Views {
		b := p.Views[best]
		if v.Problem != b.Problem {
			if v.Problem {
				best = i
			}
		} else if len(v.Apps) > len(b.Apps) {
			best = i
		}
	}
	if best > 0 {
		v := p.Views[best]
		copy(p.Views[1:best+1], p.Views[:best])
		p.Views[0] = v
	}
}

func reason(f fact) string {
	switch f.fault {
	case noTag:
		return "og:image is missing"
	case unusable:
		return usableReason(f.card)
	case unchecked:
		return "it was not checked"
	}
	return ""
}

// tallest is the greatest height of the drawing as a multiple of its width.
// Taller pictures get empty space beside them, which is where labels go.
const tallest = 1.1

// frame places the recommended shape against the picture and sizes the
// drawing around both. Everything is in picture pixels, so the two are always
// at the same scale.
func (v *View) frame(pic Picture) {
	rw, rh := rules.Limits.RecommendedWidth, rules.Limits.RecommendedHeight
	v.Canvas = Rect{0, 0, pic.W, pic.H}
	// When the picture already holds that shape at nearly full size, a second
	// outline on top of the crop would only get in the way.
	if _, _, room, _ := rules.CropTo(pic.W, pic.H, rules.Limits.LargeAspect); float64(room) < 0.85*float64(rw) {
		w := rw
		x := 0
		if pic.W > rw {
			x = (pic.W - w) / 2
		}
		v.Want = Rect{x, (pic.H - rh) / 2, w, rh}
		x0, y0 := min(0, v.Want.X), min(0, v.Want.Y)
		x1, y1 := max(pic.W, v.Want.X+v.Want.W), max(pic.H, v.Want.Y+v.Want.H)
		v.Canvas = Rect{x0, y0, x1 - x0, y1 - y0}
	}
	if least := int(math.Ceil(float64(v.Canvas.H) / tallest)); v.Canvas.W < least {
		v.Canvas.W = least
	}
}

// Starter returns the tags every page needs, all placeholders, for a page
// that has not been checked yet.
func Starter() []Change {
	p := &Proof{}
	c := &changer{p: p, m: &parse.Meta{}, used: map[string]bool{}}
	c.title()
	c.description()
	c.add(Change{Add: []Markup{hole("og:image", "https://example.com/", holePicture)}})
	c.card()
	return p.Changes
}

// names joins app names for a sentence: "X", "X and Discord", "X, Slack and
// Discord".
func names(ids []string) string {
	var ns []string
	for _, id := range ids {
		if p, ok := rules.PlatformByID(id); ok {
			ns = append(ns, p.Short)
		}
	}
	return join(ns)
}

func join(ns []string) string {
	if len(ns) < 2 {
		return strings.Join(ns, "")
	}
	return strings.Join(ns[:len(ns)-1], ", ") + " and " + ns[len(ns)-1]
}
