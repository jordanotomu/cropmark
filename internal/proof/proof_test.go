package proof

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/jordanotomu/ogpeek/internal/fetch"
	"github.com/jordanotomu/ogpeek/internal/guard"
	"github.com/jordanotomu/ogpeek/internal/imgsize"
	"github.com/jordanotomu/ogpeek/internal/inspect"
	"github.com/jordanotomu/ogpeek/internal/parse"
	"github.com/jordanotomu/ogpeek/internal/rules"
)

const pageURL = "https://example.com/post"

const base = `<title>Field Notes</title>
<meta name="theme-color" content="#336">
<link rel="canonical" href="https://example.com/post">
<link rel="icon" href="/icon.png">
<meta property="og:type" content="article">
<meta property="og:site_name" content="Example">
<meta property="og:title" content="Field Notes">
<meta property="og:description" content="Notes from the field.">
<meta property="og:url" content="https://example.com/post">
<meta property="og:image" content="https://example.com/og.png">
<meta property="og:image:alt" content="A notebook">
<meta name="twitter:card" content="summary_large_image">`

func without(keys ...string) string {
	var out []string
	for _, l := range strings.Split(base, "\n") {
		keep := true
		for _, k := range keys {
			keep = keep && !strings.Contains(l, `"`+k+`"`)
		}
		if keep {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func picture(w, h int) *rules.Probe {
	return &rules.Probe{Resp: &fetch.Response{Status: 200, ContentType: "image/png", Size: 90_000,
		Image: &imgsize.Info{Format: imgsize.PNG, Width: w, Height: h}}}
}

type page struct {
	html   string
	status int
	mime   string
	probes map[string]*rules.Probe // by file name; og.png defaults to 1200x630
}

func build(t *testing.T, p page) *Proof {
	t.Helper()
	u, _ := url.Parse(pageURL)
	m, err := parse.Parse(strings.NewReader(p.html), u)
	if err != nil {
		t.Fatal(err)
	}
	if p.status == 0 {
		p.status = 200
	}
	if p.mime == "" {
		p.mime = "text/html"
	}
	probes := map[string]*rules.Probe{"https://example.com/og.png": picture(1200, 630)}
	for name, pr := range p.probes {
		probes["https://example.com/"+name] = pr
	}
	in := &rules.Input{Target: pageURL, Meta: m, Probes: probes, Icon: picture(180, 180),
		Page: &fetch.Response{URL: pageURL, FinalURL: pageURL, Status: p.status, ContentType: p.mime}}
	r := &inspect.Result{Target: pageURL, URL: pageURL, Page: in.Page, Meta: m, Findings: rules.Evaluate(in), Cards: rules.Cards(in)}
	r.Summary = rules.Summarize(r.Findings)
	return Build(r)
}

// diff prints changes the way a person would read them.
func diff(p *Proof) string {
	var b strings.Builder
	for _, c := range p.Changes {
		for _, m := range c.Del {
			b.WriteString("- " + m.String() + "\n")
		}
		for _, m := range c.Add {
			b.WriteString("+ " + m.Before)
			if m.Hole != "" {
				b.WriteString("[" + m.Hole + "]")
			}
			b.WriteString(m.After + "\n")
		}
	}
	return b.String()
}

func TestVerdictAndChanges(t *testing.T) {
	long := strings.Repeat("word ", 17) + "end" // 88 characters
	tests := []struct {
		name     string
		page     page
		state    State
		headline string
		changes  string
		hint     string
	}{
		{name: "all good", page: page{html: base}, state: Good,
			headline: "Nothing to fix. All six apps show your picture large."},
		{name: "narrow picture, summary card, relative address",
			page: page{html: strings.NewReplacer("https://example.com/og.png", "/a/me.jpg", "summary_large_image", "summary").Replace(base),
				probes: map[string]*rules.Probe{"a/me.jpg": picture(575, 1024)}},
			state: Problem, headline: "Your link works, but the picture is too narrow to show large.",
			changes: `- <meta property="og:image" content="/a/me.jpg">
+ <meta property="og:image" content="https://example.com/[your-picture.jpg]">
- <meta name="twitter:card" content="summary">
+ <meta name="twitter:card" content="summary_large_image">
`, hint: "Make a 1200 by 630 picture first, then use its full address."},
		{name: "short picture", page: page{html: base, probes: map[string]*rules.Probe{"og.png": picture(1200, 250)}},
			state: Problem, headline: "Your link works, but the picture is too short to show large.",
			changes: `- <meta property="og:image" content="https://example.com/og.png">
+ <meta property="og:image" content="https://example.com/[your-picture.jpg]">
`},
		{name: "small picture", page: page{html: base, probes: map[string]*rules.Probe{"og.png": picture(300, 300)}},
			state: Problem, headline: "Your link works, but the picture is too small to show large."},
		{name: "good picture, summary card", page: page{html: strings.Replace(base, "summary_large_image", "summary", 1)},
			state: Problem, headline: "Your link works, but X and Discord show the picture small.",
			changes: `- <meta name="twitter:card" content="summary">
+ <meta name="twitter:card" content="summary_large_image">
`},
		{name: "no card tag", page: page{html: without("twitter:card")},
			state: Problem, headline: "Your link works, but X and Discord show the picture small.",
			changes: "+ <meta name=\"twitter:card\" content=\"summary_large_image\">\n"},
		{name: "square picture loses its top and bottom", page: page{html: base, probes: map[string]*rules.Probe{"og.png": picture(1500, 1500)}},
			state: Problem, headline: "Your link works, but X, LinkedIn and Facebook cut off the top and bottom of the picture."},
		{name: "banner loses its sides", page: page{html: base, probes: map[string]*rules.Probe{"og.png": picture(3000, 600)}},
			state: Problem, headline: "Your link works, but X, LinkedIn and Facebook cut off the sides of the picture."},
		{name: "no picture", page: page{html: without("og:image", "og:image:alt")},
			state: NoPicture, headline: "Your link works, but there is no picture.",
			changes: "+ <meta property=\"og:image\" content=\"https://example.com/[your-picture.jpg]\">\n"},
		{name: "only twitter:image", page: page{html: strings.Replace(base, `property="og:image" `, `name="twitter:image" `, 1)},
			state: Problem, headline: "Your link works, but LinkedIn and Facebook get no picture.",
			changes: "+ <meta property=\"og:image\" content=\"https://example.com/og.png\">\n"},
		{name: "picture missing", page: page{html: base, probes: map[string]*rules.Probe{"og.png": {Resp: &fetch.Response{Status: 404}}}},
			state: NoPicture, headline: "Your link works, but the picture does not load."},
		{name: "picture is SVG", page: page{html: base, probes: map[string]*rules.Probe{"og.png": {Resp: &fetch.Response{Status: 200, Image: &imgsize.Info{Format: imgsize.SVG}}}}},
			state: NoPicture, headline: "Your link works, but apps cannot use the picture."},
		{name: "picture is tiny", page: page{html: base, probes: map[string]*rules.Probe{"og.png": picture(64, 64)}},
			state: NoPicture, headline: "Your link works, but apps cannot use the picture."},
		{name: "broken twitter:image only", page: page{html: base + `<meta name="twitter:image" content="/gone.png">`, probes: map[string]*rules.Probe{"gone.png": {Resp: &fetch.Response{Status: 404}}}},
			state: Problem, headline: "Your link works, but X gets no picture.",
			changes: "- <meta name=\"twitter:image\" content=\"/gone.png\">\n"},
		{name: "no tags", page: page{html: "<title>Just a title</title>"},
			state: NoTags, headline: "This page has no preview tags.",
			changes: `+ <meta property="og:image" content="https://example.com/[your-picture.jpg]">
+ <meta name="twitter:card" content="summary_large_image">
+ <meta property="og:title" content="Just a title">
+ <meta property="og:description" content="[One sentence about this page]">
+ <meta property="og:type" content="website">
+ <meta property="og:url" content="https://example.com/post">
`, hint: "Make a 1200 by 630 picture first, then use its full address. Write your own words where the text is marked."},
		{name: "nothing at all", page: page{html: "<p>hi"}, state: NoTags, headline: "This page has no preview tags and no title."},
		{name: "long title", page: page{html: strings.Replace(base, `og:title" content="Field Notes`, `og:title" content="`+long, 1)},
			state: Problem, headline: "Your link works, but X and Facebook cut the title short.",
			changes: "- <meta property=\"og:title\" content=\"" + long + "\">\n+ <meta property=\"og:title\" content=\"[The same title, shortened]\">\n"},
		{name: "relative address, otherwise good", page: page{html: strings.Replace(base, "https://example.com/og.png", "/og.png", 1)},
			state: Problem, headline: "Your link works, but the picture’s address is incomplete.",
			changes: `- <meta property="og:image" content="/og.png">
+ <meta property="og:image" content="https://example.com/og.png">
`},
		{name: "conflicting titles", page: page{html: base + `<meta property="og:title" content="Other">`},
			state: Problem, headline: "Your link works, but one tag needs a change.",
			changes: "- <meta property=\"og:title\" content=\"Other\">\n"},
		{name: "canonical disagrees", page: page{html: strings.Replace(base, `canonical" href="https://example.com/post`, `canonical" href="https://example.com/post/`, 1)},
			state: Problem, headline: "Your link works, but one tag needs a change.",
			changes: "- <link rel=\"canonical\" href=\"https://example.com/post/\">\n+ <link rel=\"canonical\" href=\"https://example.com/post\">\n"},
		{name: "declared size is wrong", page: page{html: base + `<meta property="og:image:width" content="800">`},
			state: Problem, headline: "Your link works, but one tag needs a change.",
			changes: "- <meta property=\"og:image:width\" content=\"800\">\n+ <meta property=\"og:image:width\" content=\"1200\">\n"},
		{name: "long description", page: page{html: strings.Replace(base, "Notes from the field.", strings.Repeat("Plain words here. ", 10), 1)},
			state: Minor, headline: "Your link looks right, but Facebook cuts the description short."},
		{name: "name instead of property is a tidy-up", page: page{html: strings.Replace(base, `property="og:type"`, `name="og:type"`, 1)},
			state: Good, headline: "Nothing to fix. All six apps show your picture large.",
			changes: "- <meta name=\"og:type\" content=\"article\">\n+ <meta property=\"og:type\" content=\"article\">\n"},
		{name: "forbidden", page: page{html: "<title>Just a moment</title>", status: 403}, state: Unread, headline: "That site turned the check away with error 403."},
		{name: "not found", page: page{html: "<title>404</title>", status: 404}, state: Unread, headline: "That page does not exist. The site answered 404."},
		{name: "server error", page: page{html: "", status: 502}, state: Unread, headline: "That page is broken. The site answered with error 502."},
		{name: "a picture, not a page", page: page{html: "\x89PNG", mime: "image/png"}, state: Unread, headline: "That link is a picture, not a page."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := build(t, tt.page)
			if p.Plain == "" && (strings.Contains(p.Detail, "red ") || strings.Contains(p.Detail, "dashed")) {
				t.Errorf("no plain wording for the terminal: %q", p.Detail)
			}
			if p.State != tt.state || p.Headline != tt.headline {
				t.Errorf("got %s %q\nwant %s %q", p.State, p.Headline, tt.state, tt.headline)
			}
			if p.Detail == "" {
				t.Error("no detail")
			}
			if got := diff(p); tt.changes != "" && got != tt.changes {
				t.Errorf("changes:\n%s\nwant:\n%s", got, tt.changes)
			}
			if tt.state == Good && tt.changes == "" && len(p.Changes) > 0 {
				t.Errorf("a good page should need no changes:\n%s", diff(p))
			}
			if tt.hint != "" && p.Hint != tt.hint {
				t.Errorf("hint %q, want %q", p.Hint, tt.hint)
			}
			if tt.state == Unread != (len(p.Apps) == 0) {
				t.Errorf("state %s with %d apps", p.State, len(p.Apps))
			}
			checkHonest(t, tt.page.html, p)
		})
	}
}

// checkHonest fails if a new tag holds a value that is not on the page, not
// measured, and not marked as a placeholder.
func checkHonest(t *testing.T, html string, p *Proof) {
	t.Helper()
	for _, c := range p.Changes {
		for _, m := range c.Add {
			_, v, _ := strings.Cut(m.Before, `content="`)
			v = strings.TrimSuffix(v, `">`)
			known := v == "" || v == "website" || v == "summary_large_image" || v == "1200" || v == "630" ||
				strings.HasPrefix(v, "https://example.com/") || strings.Contains(html, v)
			if !known && !strings.HasPrefix(m.Before, "<link") {
				t.Errorf("invented value %q in %s", v, m)
			}
		}
	}
}

func TestDetailMatchesMarks(t *testing.T) {
	p := build(t, page{html: strings.Replace(base, "summary_large_image", "summary", 1), probes: map[string]*rules.Probe{"og.png": picture(575, 1024)}})
	if want := "All six apps fall back to a small thumbnail and crop it to the red square."; !strings.HasPrefix(p.Detail, want) {
		t.Errorf("detail %q", p.Detail)
	}
	if len(p.Views) != 1 {
		t.Fatalf("%d views, want 1", len(p.Views))
	}
	v := p.Views[0]
	if v.Crop != (Rect{0, 224, 575, 575}) || !v.Problem || !v.Everyone {
		t.Errorf("view %+v", v)
	}
	if v.Want != (Rect{0, 197, 1200, 630}) || v.Canvas != (Rect{0, 0, 1200, 1024}) {
		t.Errorf("want %+v canvas %+v", v.Want, v.Canvas)
	}
	notes := map[string]string{}
	for _, a := range p.Apps {
		notes[a.ID] = a.Notes[0].Text
	}
	for id, want := range map[string]string{
		"imessage": "Small thumbnail, because 575 wide is under 600",
		"x":        "Small card, because twitter:card is “summary”",
		"discord":  "Small card, because twitter:card is “summary”",
	} {
		if notes[id] != want {
			t.Errorf("%s: %q, want %q", id, notes[id], want)
		}
	}
}

func TestViewsShowTheProblemFirst(t *testing.T) {
	// Four apps show a 1200x630 picture large; X and Discord crop it square.
	p := build(t, page{html: without("twitter:card")})
	if got := p.Views[0].Names; got != "X and Discord" || !p.Views[0].Problem {
		t.Errorf("first view is %q", got)
	}
	total := 0
	for _, v := range p.Views {
		total += len(v.Apps)
	}
	if total != 6 {
		t.Errorf("views cover %d apps", total)
	}
}

func TestExplainNeverLeaks(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{&url.Error{Op: "Get", URL: "http://in/", Err: guard.ErrAddress}, "not on the public internet"},
		{&url.Error{Op: "Get", Err: fmt.Errorf("%w (got 22)", guard.ErrPort)}, "unusual port"},
		{guard.ErrScheme, "not a web link"},
		{guard.ErrCredentials, "user name or password"},
		{&url.Error{Op: "Get", Err: &net.DNSError{Err: "no such host", Name: "secret.internal", Server: "10.0.0.2:53", IsNotFound: true}}, "could not be found"},
		{&url.Error{Op: "Get", Err: &net.DNSError{Err: "timeout", Name: "secret.internal", Server: "10.0.0.2:53", IsTimeout: true}}, "could not be looked up"},
		{&url.Error{Op: "Get", Err: fetch.ErrTooManyRedirects}, "keeps redirecting"},
		{&url.Error{Op: "parse", Err: errors.New("bad")}, "does not look like a link"},
		{errors.New("dial tcp 10.0.0.9:443: connect: connection refused"), "did not answer"},
	}
	for _, tt := range tests {
		h, d := Explain(tt.err)
		if !strings.Contains(h, tt.want) {
			t.Errorf("Explain(%v) = %q, want %q", tt.err, h, tt.want)
		}
		if strings.Contains(h+d, "10.0.0") || strings.Contains(h+d, "secret.internal") {
			t.Errorf("Explain leaks internals: %q %q", h, d)
		}
	}
}

func TestFit(t *testing.T) {
	f := face{px: 13}
	for _, s := range []string{
		"Short",
		strings.Repeat("A normal sentence with ordinary words in it. ", 8),
		strings.Repeat("W", 300),
		strings.Repeat("リンクのプレビューを確認する。", 12),
		strings.Repeat("👩‍👩‍👧‍👦", 40),
		strings.Repeat("é", 400),
		"bad \xff\xfe bytes " + strings.Repeat("x ", 200),
		strings.Repeat("a ", 2_000_000),
	} {
		got, cut := f.fit(s, 218, 2)
		if n := f.lines(got, 218); n > 2 {
			t.Errorf("%.20q: %d lines", s, n)
		}
		if cut != strings.HasSuffix(got, "…") {
			t.Errorf("%.20q: cut=%v but text is %q", s, cut, got)
		}
		if strings.HasSuffix(strings.TrimSuffix(got, "…"), "‍") {
			t.Errorf("cut inside a joined character: %q", got)
		}
		l := line(f, s, 218, 2)
		if l.String() != got || l.Cut != cut {
			t.Errorf("line %q, fit %q", l, got)
		}
	}
	if got, cut := f.fit("", 100, 2); got != "" || cut {
		t.Error("empty text")
	}
}

// Every shape of picture must produce a drawing that contains the picture,
// the crop and the wanted shape, and is not absurdly tall.
func TestFrameContainsEverything(t *testing.T) {
	inside := func(in, out Rect) bool {
		return in.X >= out.X && in.Y >= out.Y && in.X+in.W <= out.X+out.W && in.Y+in.H <= out.Y+out.H
	}
	for _, d := range [][2]int{{200, 200}, {575, 1024}, {1200, 630}, {1200, 628}, {3000, 300}, {300, 5000}, {4096, 4096}, {1000, 600}, {600, 315}, {65535, 200}} {
		p := build(t, page{html: base, probes: map[string]*rules.Probe{"og.png": picture(d[0], d[1])}})
		for _, v := range p.Views {
			pic := Rect{0, 0, d[0], d[1]}
			if !inside(pic, v.Canvas) || !inside(v.Crop, pic) || (v.Want.W > 0 && !inside(v.Want, v.Canvas)) {
				t.Errorf("%v: canvas %+v crop %+v want %+v", d, v.Canvas, v.Crop, v.Want)
			}
			if float64(v.Canvas.H) > tallest*float64(v.Canvas.W)+1 {
				t.Errorf("%v: canvas %+v is too tall", d, v.Canvas)
			}
		}
	}
}

func TestHostileValuesStayBounded(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	html := `<meta property="og:title" content="` + big + `"><meta property="og:url" content="https://a.example/` + big + `">` +
		strings.Repeat(`<meta name="og:locale" content="`+big[:100]+`">`, 5000)
	p := build(t, page{html: html})
	n := len(p.Headline) + len(p.Detail) + len(diff(p))
	for _, a := range p.Apps {
		n += len(a.Title.String()) + len(a.Desc.String()) + len(a.Site)
	}
	if n > 20_000 {
		t.Errorf("a megabyte of tag text produced %d bytes of output", n)
	}
	if d := diff(build(t, page{html: "<meta property=\"og:title\" content=\"a\x1b[31m\nb\"><meta property=\"og:title\" content=\"c\x1b]0;x\x07\">"})); strings.ContainsAny(d, "\x1b\x07") {
		t.Errorf("control codes reached the output: %q", d)
	}
	esc := build(t, page{html: `<meta property="og:title" content="&quot;&gt;&lt;script&gt;"><meta property="og:title" content="b&quot;&gt;&lt;script&gt;">`})
	if strings.Contains(diff(esc), "<script>") {
		t.Errorf("tag values must be escaped so the new tags are valid HTML:\n%s", diff(esc))
	}
}
