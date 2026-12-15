package rules

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/imgsize"
	"github.com/jordanotomu/cropmark/internal/parse"
)

const pageURL = "https://example.com/post"

// good is a page with every tag in order; cases below tweak it.
const good = `<html lang="en"><head>
<title>Field Notes</title>
<meta name="description" content="Notes from the field.">
<meta name="theme-color" content="#008080">
<link rel="canonical" href="https://example.com/post">
<link rel="apple-touch-icon" href="/icon.png">
<meta property="og:type" content="article">
<meta property="og:site_name" content="Example">
<meta property="og:title" content="Field Notes">
<meta property="og:description" content="Notes from the field.">
<meta property="og:url" content="https://example.com/post">
<meta property="og:image" content="https://example.com/og.png">
<meta property="og:image:alt" content="A notebook">
<meta name="twitter:card" content="summary_large_image">
</head><body></body></html>`

func meta(t *testing.T, html string) *parse.Meta {
	t.Helper()
	u, _ := url.Parse(pageURL)
	m, err := parse.Parse(strings.NewReader(html), u)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func img(format imgsize.Format, w, h int, size int64) *Probe {
	return &Probe{Resp: &fetch.Response{
		Status: 200, ContentType: "image/" + string(format), Size: size,
		Image: &imgsize.Info{Format: format, Width: w, Height: h},
	}}
}

func page() *fetch.Response {
	return &fetch.Response{URL: pageURL, FinalURL: pageURL, Status: 200, ContentType: "text/html; charset=utf-8"}
}

func input(t *testing.T, html string, probes map[string]*Probe) *Input {
	t.Helper()
	if probes == nil {
		probes = map[string]*Probe{"https://example.com/og.png": img(imgsize.PNG, 1200, 630, 90_000)}
	}
	return &Input{
		Target: pageURL, Page: page(), Meta: meta(t, html), Probes: probes,
		Icon: &Probe{URL: "https://example.com/icon.png", Resp: &fetch.Response{Status: 200, Image: &imgsize.Info{Format: imgsize.PNG, Width: 180, Height: 180}}},
	}
}

func replace(s, old, new string) string {
	if !strings.Contains(s, old) {
		panic("fixture does not contain " + old)
	}
	return strings.Replace(s, old, new, 1)
}

// want describes one finding a case expects: matched by label, then level,
// then a substring of the message.
type want struct {
	label string
	level Level
	msg   string
}

func TestGoodPageIsClean(t *testing.T) {
	fs := Evaluate(input(t, good, nil))
	for _, f := range fs {
		if f.Level >= Warn {
			t.Errorf("unexpected %s %s: %s", f.Level, f.Label, f.Message)
		}
	}
	if s := Summarize(fs); s.Pass < 15 {
		t.Errorf("expected most checks to pass, got %+v", s)
	}
}

func TestChecks(t *testing.T) {
	ogPNG := "https://example.com/og.png"
	tests := []struct {
		name   string
		html   string
		probes map[string]*Probe
		edit   func(*Input)
		want   []want
	}{
		{
			name: "empty page",
			html: `<html><head></head></html>`,
			want: []want{
				{"og:title", Fail, "no <title>"},
				{"og:description", Warn, "no meta description"},
				{"og:image", Fail, "text-only"},
				{"twitter:card", Warn, "missing"},
				{"og:type", Warn, "required"},
				{"og:url", Warn, "missing"},
				{"theme-color", Info, "Discord"},
			},
		},
		{
			name: "title and description fall back",
			html: replace(replace(good, `<meta property="og:title" content="Field Notes">`, ""), `<meta property="og:description" content="Notes from the field.">`, ""),
			want: []want{
				{"og:title", Warn, "fall back to <title>"},
				{"og:description", Info, "fall back"},
			},
		},
		{
			name: "long title and description",
			html: replace(replace(good, `content="Field Notes">`, `content="`+strings.Repeat("Long title ", 8)+`">`),
				`<meta property="og:description" content="Notes from the field.">`, `<meta property="og:description" content="`+strings.Repeat("words ", 40)+`">`),
			want: []want{
				{"og:title length", Warn, "87 characters"},
				{"og:description length", Warn, "239 characters"},
			},
		},
		{
			name: "distinct twitter title is measured too",
			html: replace(good, `<meta name="twitter:card"`, `<meta name="twitter:title" content="`+strings.Repeat("x", 71)+`"><meta name="twitter:card"`),
			want: []want{{"og:title length", Pass, "11 characters"}, {"twitter:title length", Warn, "71 characters"}},
		},
		{
			name: "invalid twitter card",
			html: replace(good, "summary_large_image", "large"),
			want: []want{{"twitter:card", Fail, "not a card type"}},
		},
		{
			name: "card without image",
			html: replace(good, `<meta property="og:image" content="https://example.com/og.png">`, ""),
			want: []want{{"twitter:card image", Fail, "no twitter:image"}, {"og:image", Fail, "missing"}},
		},
		{
			name: "only twitter image",
			html: replace(good, `<meta property="og:image" content="https://example.com/og.png">`, `<meta name="twitter:image" content="https://example.com/og.png">`),
			want: []want{{"og:image", Warn, "only twitter:image"}, {"twitter:image fetch", Pass, "200"}},
		},
		{
			name:   "relative image URL",
			html:   replace(good, `content="https://example.com/og.png"`, `content="/og.png"`),
			want:   []want{{"og:image URL", Warn, "relative"}, {"og:image fetch", Pass, ""}},
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 1200, 630, 1000)},
		},
		{
			name:   "http image URL",
			html:   replace(good, `content="https://example.com/og.png"`, `content="http://example.com/og.png"`),
			probes: map[string]*Probe{"http://example.com/og.png": img(imgsize.PNG, 1200, 630, 1000)},
			want:   []want{{"og:image URL", Warn, "uses http"}},
		},
		{
			name: "protocol-relative image URL",
			html: replace(good, `content="https://example.com/og.png"`, `content="//example.com/og.png"`),
			want: []want{{"og:image URL", Warn, "protocol-relative"}},
		},
		{
			name:   "data URI image",
			html:   replace(good, `content="https://example.com/og.png"`, `content="data:image/png;base64,AAAA"`),
			probes: map[string]*Probe{},
			want:   []want{{"og:image URL", Fail, "data URLs"}},
		},
		{
			name:   "image 404",
			html:   good,
			probes: map[string]*Probe{ogPNG: {Resp: &fetch.Response{Status: 404}}},
			want:   []want{{"og:image fetch", Fail, "HTTP 404"}},
		},
		{
			name:   "image fetch error",
			html:   good,
			probes: map[string]*Probe{ogPNG: {Err: "dial tcp: connection refused"}},
			want:   []want{{"og:image fetch", Fail, "connection refused"}},
		},
		{
			name:   "image skipped",
			html:   good,
			probes: map[string]*Probe{ogPNG: {Skipped: "remote URL in --dir mode"}},
			want:   []want{{"og:image fetch", Info, "not checked"}},
		},
		{
			name: "image redirect",
			html: good,
			probes: map[string]*Probe{ogPNG: {Resp: &fetch.Response{Status: 200, ContentType: "image/png", FinalURL: "https://cdn.example.com/og.png",
				Redirects: []fetch.Hop{{URL: ogPNG, Status: 301}}, Image: &imgsize.Info{Format: imgsize.PNG, Width: 1200, Height: 630}}}},
			want: []want{{"og:image fetch", Info, "https://cdn.example.com/og.png"}},
		},
		{
			name:   "served as html",
			html:   good,
			probes: map[string]*Probe{ogPNG: {Resp: &fetch.Response{Status: 200, ContentType: "text/html", ImageErr: "imgsize: unknown image format"}}},
			want:   []want{{"og:image type", Fail, "text/html"}, {"og:image format", Fail, "unknown image format"}},
		},
		{
			name:   "svg",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.SVG, 0, 0, 2000)},
			want:   []want{{"og:image format", Fail, "SVG"}},
		},
		{
			name:   "avif",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.AVIF, 0, 0, 2000)},
			want:   []want{{"og:image format", Warn, "avif"}},
		},
		{
			name:   "too small",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 150, 150, 2000)},
			want:   []want{{"og:image dimensions", Fail, "150×150"}},
		},
		{
			name:   "thumbnail size",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 500, 262, 2000)},
			want:   []want{{"og:image dimensions", Warn, "small thumbnail"}, {"og:image aspect", -1, ""}},
		},
		{
			name:   "too big",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.JPEG, 8000, 4200, 2_000_000)},
			want:   []want{{"og:image dimensions", Warn, "4096"}},
		},
		{
			name:   "square image on large card",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 1000, 1000, 2000)},
			want:   []want{{"og:image aspect", Warn, "1.00:1"}},
		},
		{
			name:   "2:1 is within tolerance",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 1200, 600, 2000)},
			want:   []want{{"og:image aspect", Pass, "2.00:1"}},
		},
		{
			name:   "square image on summary card",
			html:   replace(good, "summary_large_image", "summary"),
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 400, 400, 2000)},
			want:   []want{{"og:image on summary card", Pass, "square"}, {"og:image dimensions", Warn, "400×400"}, {"og:image aspect", -1, ""}},
		},
		{
			name: "wide image on summary card",
			html: replace(good, "summary_large_image", "summary"),
			want: []want{{"og:image on summary card", Info, "square"}, {"og:image aspect", Pass, "1.90:1"}},
		},
		{
			name:   "portrait image too narrow for a large card",
			html:   replace(good, "summary_large_image", "summary"),
			probes: map[string]*Probe{ogPNG: img(imgsize.JPEG, 575, 1024, 2000)},
			want:   []want{{"og:image dimensions", Warn, "small thumbnail"}, {"og:image aspect", -1, ""}, {"og:image on summary card", Info, "0.56:1"}},
		},
		{
			name:   "6 MiB",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 1200, 630, 6<<20)},
			want:   []want{{"og:image size", Warn, "6.0 MiB"}},
		},
		{
			name:   "9 MiB",
			html:   good,
			probes: map[string]*Probe{ogPNG: img(imgsize.PNG, 1200, 630, 9<<20)},
			want:   []want{{"og:image size", Fail, "9.0 MiB"}},
		},
		{
			name: "declared size mismatch",
			html: replace(good, `<meta property="og:image:alt"`, `<meta property="og:image:width" content="1200"><meta property="og:image:height" content="600"><meta property="og:image:alt"`),
			want: []want{{"og:image declared size", Warn, "1200×600"}},
		},
		{
			name: "missing alt, several images",
			html: replace(good, `<meta property="og:image:alt" content="A notebook">`, `<meta property="og:image" content="https://example.com/2.png">`),
			want: []want{{"og:image:alt", Info, "screen readers"}, {"og:image count", Info, "2 og:image"}},
		},
		{
			name: "canonical mismatch",
			html: replace(good, `<link rel="canonical" href="https://example.com/post">`, `<link rel="canonical" href="https://example.com/post/">`),
			want: []want{{"canonical vs og:url", Warn, "post/"}},
		},
		{
			name: "canonical equivalent after normalising",
			html: replace(replace(good, `href="https://example.com/post"`, `href="HTTPS://Example.com:443/post#top"`), "", ""),
			want: []want{{"canonical vs og:url", Pass, "match"}},
		},
		{
			name: "two canonicals",
			html: replace(good, `<link rel="canonical" href="https://example.com/post">`, `<link rel="canonical" href="https://example.com/post"><link rel="canonical" href="https://example.com/other">`),
			want: []want{{"canonical", Warn, "2 different canonical"}},
		},
		{
			name: "og:url on another host",
			html: replace(replace(good, `content="https://example.com/post"`, `content="https://www.example.org/post"`), `href="https://example.com/post"`, `href="https://www.example.org/post"`),
			want: []want{{"og:url host", Info, "www.example.org"}},
		},
		{
			name: "conflicting and duplicate tags",
			html: replace(replace(good, `<meta property="og:type" content="article">`, `<meta property="og:type" content="article"><meta property="og:type" content="article">`),
				`<meta property="og:title" content="Field Notes">`, `<meta property="og:title" content="Field Notes"><meta property="og:title" content="Other">`),
			want: []want{{"og:title", Warn, "conflicting"}, {"og:type", Info, "same value"}},
		},
		{
			name: "duplicate html title and description",
			html: replace(good, `<title>Field Notes</title>`, `<title>Field Notes</title><title>Again</title><meta name="description" content="Something else">`),
			want: []want{{"<title>", Warn, "2 <title>"}, {"meta description", Warn, "2 different"}},
		},
		{
			name: "og with name attribute",
			html: replace(good, `<meta property="og:type"`, `<meta name="og:type"`),
			want: []want{{"og:* attribute", Info, "og:type"}},
		},
		{
			name: "tags in body",
			html: replace(good, `<body></body>`, `<body><meta property="og:locale" content="en_US"></body>`),
			want: []want{{"tag placement", Warn, "og:locale"}},
		},
		{
			name: "page problems",
			html: good,
			edit: func(in *Input) {
				in.Page.Status = 404
				in.Page.ContentType = "application/json"
				in.Page.Redirects = []fetch.Hop{{URL: "http://example.com/post", Status: 301}, {URL: "https://example.com/post/", Status: 308}}
				in.Page.Truncated = true
			},
			want: []want{
				{"HTTP status", Fail, "404"},
				{"content type", Warn, "application/json"},
				{"redirects", Warn, "2 hops: http://example.com/post (301) → https://example.com/post/ (308) → https://example.com/post"},
				{"page size", Warn, "read limit"},
			},
		},
		{
			name: "one redirect is a note",
			html: good,
			edit: func(in *Input) { in.Page.Redirects = []fetch.Hop{{URL: "http://example.com/post", Status: 301}} },
			want: []want{{"redirects", Info, "1 hop"}},
		},
		{
			name: "offline skips page checks",
			html: good,
			edit: func(in *Input) { in.Offline, in.Page = true, nil },
			want: []want{{"HTTP status", -1, ""}},
		},
		{
			name: "broken icon",
			html: good,
			edit: func(in *Input) {
				in.Icon = &Probe{URL: "https://example.com/icon.png", Resp: &fetch.Response{Status: 404}}
			},
			want: []want{{"icon", Warn, "HTTP 404"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := input(t, tt.html, tt.probes)
			if tt.edit != nil {
				tt.edit(in)
			}
			fs := Evaluate(in)
			for _, w := range tt.want {
				got, ok := byLabel(fs, w.label, w.level)
				if w.level == -1 {
					if ok {
						t.Errorf("%s: expected no finding, got %+v", w.label, got)
					}
					continue
				}
				if !ok {
					t.Errorf("%s: no %s finding; got:\n%s", w.label, w.level, dump(fs))
					continue
				}
				if !strings.Contains(got.Message, w.msg) {
					t.Errorf("%s: message %q does not contain %q", w.label, got.Message, w.msg)
				}
			}
		})
	}
}

func byLabel(fs []Finding, label string, level Level) (Finding, bool) {
	var any Finding
	found := false
	for _, f := range fs {
		if f.Label == label {
			if f.Level == level {
				return f, true
			}
			any, found = f, true
		}
	}
	if level == -1 {
		return any, found
	}
	return Finding{}, false
}

func dump(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString("  " + f.Level.String() + " " + f.Label + ": " + f.Message + "\n")
	}
	return b.String()
}

func TestLevelJSON(t *testing.T) {
	b, err := json.Marshal([]Level{Pass, Info, Warn, Fail})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `["pass","info","warn","fail"]` {
		t.Fatalf("got %s", b)
	}
	var l Level
	if err := json.Unmarshal([]byte(`"warn"`), &l); err != nil || l != Warn {
		t.Fatalf("got %v, %v", l, err)
	}
	if err := json.Unmarshal([]byte(`"nope"`), &l); err == nil {
		t.Fatal("expected error")
	}
}

func TestSummaryAndWorst(t *testing.T) {
	fs := []Finding{{Level: Pass}, {Level: Info}, {Level: Warn}, {Level: Warn}}
	if s := Summarize(fs); s != (Summary{Pass: 1, Info: 1, Warn: 2}) {
		t.Fatalf("got %+v", s)
	}
	if Worst(fs) != Warn || Worst(nil) != Pass {
		t.Fatal("worst")
	}
}

func TestCards(t *testing.T) {
	html := replace(good, `<meta property="og:title" content="Field Notes">`,
		`<meta property="og:title" content="`+strings.Repeat("abcdefghi ", 12)+`">`)
	in := input(t, html, nil)
	cards := map[string]Card{}
	for _, c := range Cards(in) {
		cards[c.Platform] = c
	}
	if len(cards) != len(Platforms) {
		t.Fatalf("got %d cards", len(cards))
	}
	tests := []struct {
		name string
		got  any
		want any
	}{
		{"x large with summary_large_image", cards["x"].Large, true},
		{"x image", cards["x"].Image, true},
		{"x image from og fallback", cards["x"].ImageFrom, "og:image"},
		{"x title truncated", cards["x"].Truncated, true},
		{"x title ends in ellipsis", strings.HasSuffix(cards["x"].Title, "…"), true},
		{"x title fits", len([]rune(cards["x"].Title)) <= 70, true},
		{"linkedin hides description", cards["linkedin"].Description, ""},
		{"facebook description", cards["facebook"].Description, "Notes from the field."},
		{"discord accent", cards["discord"].ThemeColor, "#008080"},
		{"facebook has no accent", cards["facebook"].ThemeColor, ""},
		{"imessage icon", cards["imessage"].IconURL, "https://example.com/icon.png"},
		{"domain", cards["slack"].Domain, "example.com"},
		{"site name", cards["slack"].SiteName, "Example"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, tt.got, tt.want)
		}
	}

	// Without summary_large_image, X and Discord drop to the small layout,
	// while size-based platforms keep the big one.
	in = input(t, replace(good, "summary_large_image", "summary"), nil)
	for _, c := range Cards(in) {
		wantLarge := c.Platform != "x" && c.Platform != "discord"
		if c.Large != wantLarge {
			t.Errorf("%s: large = %v, want %v", c.Platform, c.Large, wantLarge)
		}
	}

	// An unreachable image means no image on any card.
	in = input(t, good, map[string]*Probe{"https://example.com/og.png": {Resp: &fetch.Response{Status: 404}}})
	for _, c := range Cards(in) {
		if c.Image || c.Large {
			t.Errorf("%s: shows an unreachable image", c.Platform)
		}
	}
}

func TestNormalizeURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://Example.COM", "https://example.com/"},
		{"https://example.com:443/a#frag", "https://example.com/a"},
		{"http://example.com:80/a/", "http://example.com/a/"},
		{"http://example.com:8080/a", "http://example.com:8080/a"},
		{"  /relative ", "/relative"},
	}
	for _, tt := range tests {
		if got := NormalizeURL(tt.in); got != tt.want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
		cut  bool
	}{
		{"short", 10, "short", false},
		{"no limit at all", 0, "no limit at all", false},
		{"exactly ten", 11, "exactly ten", false},
		{"the quick brown fox jumps", 20, "the quick brown fox…", true},
		{"abcdefghijklmnopqrstuvwxyz", 10, "abcdefghi…", true},
		{"héllo wörld ünïcode", 12, "héllo wörld…", true},
	}
	for _, tt := range tests {
		got, cut := truncate(tt.in, tt.n)
		if got != tt.want || cut != tt.cut {
			t.Errorf("truncate(%q, %d) = %q, %v; want %q, %v", tt.in, tt.n, got, cut, tt.want, tt.cut)
		}
	}
}

func TestHumanBytes(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{{512, "512 B"}, {2048, "2 KiB"}, {5 << 20, "5.0 MiB"}}
	for _, tt := range tests {
		if got := HumanBytes(tt.n); got != tt.want {
			t.Errorf("HumanBytes(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestCropTo(t *testing.T) {
	tests := []struct {
		w, h         int
		aspect       float64
		x, y, cw, ch int
	}{
		{575, 1024, 1, 0, 224, 575, 575},
		{1200, 630, 1, 285, 0, 630, 630},
		{1200, 630, 2, 0, 15, 1200, 600},
		{1200, 630, 0, 0, 0, 1200, 630},
		{1600, 1600, 1.91, 0, 381, 1600, 838},
		{3000, 400, 1.91, 1118, 0, 764, 400},
		{1, 5000, 1, 0, 2499, 1, 1},
		{5000, 1, 0.001, 2499, 0, 1, 1},
		{0, 0, 1.91, 0, 0, 0, 0},
	}
	for _, tt := range tests {
		x, y, cw, ch := CropTo(tt.w, tt.h, tt.aspect)
		if x != tt.x || y != tt.y || cw != tt.cw || ch != tt.ch {
			t.Errorf("CropTo(%d, %d, %.2f) = %d,%d %dx%d, want %d,%d %dx%d", tt.w, tt.h, tt.aspect, x, y, cw, ch, tt.x, tt.y, tt.cw, tt.ch)
		}
	}
}

func TestSizeRule(t *testing.T) {
	want := map[string]bool{"imessage": true, "linkedin": true, "slack": true, "facebook": true, "x": false, "discord": false}
	for _, p := range Platforms {
		if got := p.SizeRule(); got != want[p.ID] {
			t.Errorf("%s: SizeRule = %v, want %v", p.ID, got, want[p.ID])
		}
		if p.Short == "" || p.Large.TitleLines == 0 || p.Small.TitleLines == 0 {
			t.Errorf("%s: incomplete layout", p.ID)
		}
	}
}
