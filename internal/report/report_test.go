package report

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/jordanotomu/ogpeek/internal/fetch"
	"github.com/jordanotomu/ogpeek/internal/inspect"
	"github.com/jordanotomu/ogpeek/internal/parse"
	"github.com/jordanotomu/ogpeek/internal/rules"
	"github.com/jordanotomu/ogpeek/internal/testsite"
)

var update = flag.Bool("update", false, "rewrite golden files")

// siteDir is the fixture folder relative to this package, so paths in the
// golden files do not depend on where the repo is checked out.
const siteDir = "../../testdata/site"

// stableHost replaces the test server's random port in golden output.
const stableHost = "http://127.0.0.1:PORT"

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/report -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from golden file; run go test ./internal/report -update and review the diff.\n--- got ---\n%s", name, got)
	}
}

func dirResults(t *testing.T, keep bool) []*inspect.Result {
	t.Helper()
	rs, err := inspect.Dir(siteDir, "", inspect.Options{KeepImages: keep})
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func urlResults(t *testing.T, keep bool) ([]*inspect.Result, string) {
	t.Helper()
	srv := testsite.Serve(t)
	c := fetch.New(fetch.Options{Version: "test"})
	var rs []*inspect.Result
	for _, p := range []string{"/old", "/blog/broken/"} {
		rs = append(rs, inspect.URL(context.Background(), srv.URL+p, inspect.Options{Client: c, KeepImages: keep}))
	}
	return rs, srv.URL
}

func TestGolden(t *testing.T) {
	dir := dirResults(t, false)
	urls, srvURL := urlResults(t, false)
	for _, r := range urls {
		// Pages embed the server URL, so their byte size depends on the
		// port number's length. Everything else is deterministic.
		r.Page.Size = 0
	}
	stable := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte(srvURL), []byte(stableHost)) }

	tests := []struct {
		name    string
		results []*inspect.Result
		render  func(*bytes.Buffer, []*inspect.Result) error
	}{
		{"dir.txt", dir, func(b *bytes.Buffer, rs []*inspect.Result) error { return Text(b, rs, TextOptions{}) }},
		{"dir-quiet.txt", dir, func(b *bytes.Buffer, rs []*inspect.Result) error { return Text(b, rs, TextOptions{Quiet: true}) }},
		{"dir.json", dir, func(b *bytes.Buffer, rs []*inspect.Result) error { return JSON(b, rs, "test", false) }},
		{"dir-fix.txt", dir, func(b *bytes.Buffer, rs []*inspect.Result) error { return Fix(b, rs, TextOptions{}) }},
		{"url.txt", urls, func(b *bytes.Buffer, rs []*inspect.Result) error { return Text(b, rs, TextOptions{}) }},
		{"url.json", urls, func(b *bytes.Buffer, rs []*inspect.Result) error { return JSON(b, rs, "test", true) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := tt.render(&b, tt.results); err != nil {
				t.Fatal(err)
			}
			golden(t, tt.name, stable(b.Bytes()))
		})
	}
}

func TestJSONShape(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, dirResults(t, false), "test", false); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OK      bool          `json:"ok"`
		Summary rules.Summary `json:"summary"`
		Results []struct {
			Target   string          `json:"target"`
			Findings []rules.Finding `json:"findings"`
			Cards    []rules.Card    `json:"cards"`
			Meta     *parse.Meta     `json:"meta"`
		} `json:"results"`
	}
	if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OK || doc.Summary.Fail == 0 || len(doc.Results) != 2 {
		t.Fatalf("unexpected document: ok=%v summary=%+v results=%d", doc.OK, doc.Summary, len(doc.Results))
	}
	for _, r := range doc.Results {
		if len(r.Findings) == 0 || len(r.Cards) != len(rules.Platforms) || r.Meta == nil {
			t.Errorf("%s: incomplete result", r.Target)
		}
	}
	if bytes.Contains(b.Bytes(), []byte(`"Body"`)) {
		t.Error("raw bodies must not be serialised")
	}

	b.Reset()
	if err := JSON(&b, nil, "test", false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b.Bytes(), []byte(`"results": []`)) {
		t.Errorf("empty results should encode as []: %s", b.Bytes())
	}
}

func TestTextColorAndQuiet(t *testing.T) {
	rs := dirResults(t, false)
	var color, plain, quiet bytes.Buffer
	Text(&color, rs, TextOptions{Color: true})
	Text(&plain, rs, TextOptions{})
	Text(&quiet, rs, TextOptions{Quiet: true})
	if !strings.Contains(color.String(), "\x1b[32mPASS\x1b[0m") || !strings.Contains(color.String(), "\x1b[31mFAIL\x1b[0m") {
		t.Error("colour output lacks coloured badges")
	}
	if strings.Contains(plain.String(), "\x1b[") {
		t.Error("plain output contains escape codes")
	}
	if strings.Contains(quiet.String(), "PASS ") || strings.Contains(quiet.String(), "INFO ") || !strings.Contains(quiet.String(), "FAIL ") {
		t.Errorf("quiet output should list only warnings and failures:\n%s", quiet.String())
	}
}

func TestOK(t *testing.T) {
	warn := &inspect.Result{Summary: rules.Summary{Pass: 3, Warn: 1}}
	fail := &inspect.Result{Summary: rules.Summary{Fail: 1}}
	clean := &inspect.Result{Summary: rules.Summary{Pass: 3, Info: 2}}
	tests := []struct {
		rs     []*inspect.Result
		strict bool
		want   bool
	}{
		{[]*inspect.Result{clean}, true, true},
		{[]*inspect.Result{clean, warn}, false, true},
		{[]*inspect.Result{clean, warn}, true, false},
		{[]*inspect.Result{fail}, false, false},
	}
	for i, tt := range tests {
		if got := OK(tt.rs, tt.strict); got != tt.want {
			t.Errorf("case %d: OK = %v, want %v", i, got, tt.want)
		}
	}
}

// externalRefs returns every src/href/srcset/action attribute in the document
// that is not a data: URI or a fragment. A self-contained report has none.
func externalRefs(t *testing.T, doc []byte) []string {
	t.Helper()
	var refs []string
	z := html.NewTokenizer(bytes.NewReader(doc))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return refs
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, more := z.TagName()
		if string(name) == "script" || string(name) == "iframe" {
			refs = append(refs, "<"+string(name)+">")
		}
		for more {
			var k, v []byte
			k, v, more = z.TagAttr()
			switch string(k) {
			case "src", "href", "srcset", "action", "poster":
				if s := string(v); !strings.HasPrefix(s, "data:") && !strings.HasPrefix(s, "#") {
					refs = append(refs, string(k)+"="+s)
				}
			}
		}
	}
}

func TestHTML(t *testing.T) {
	urls, _ := urlResults(t, true)
	rs := append(dirResults(t, true), urls...)
	var b bytes.Buffer
	if err := HTML(&b, rs, "test", false); err != nil {
		t.Fatal(err)
	}
	out := b.String()

	if refs := externalRefs(t, b.Bytes()); len(refs) > 0 {
		t.Errorf("report is not self-contained: %v", refs)
	}
	for _, s := range []string{"url(http", "@import", "<link rel=\"stylesheet\""} {
		if strings.Contains(out, s) {
			t.Errorf("report contains %q", s)
		}
	}
	for _, p := range rules.Platforms {
		if !strings.Contains(out, ">"+p.Name+"<") {
			t.Errorf("missing card window for %s", p.Name)
		}
	}
	for _, s := range []string{
		"data:image/png;base64,",                   // the preview image is embedded
		"background: #008080",                      // teal desktop
		"linear-gradient(90deg, #000080, #1084d0)", // navy title bar
		"--accent: #000080",                        // discord accent from theme-color
		"image not usable",                         // X card for the broken page (404 twitter:image)
		"twitter:card",
		"See how your link will look before you share it",
		"gate failed",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("report lacks %q", s)
		}
	}
}

func TestHTMLEscapesUntrustedContent(t *testing.T) {
	page := `<title>x</title>
<meta property="og:title" content="&lt;script&gt;alert(1)&lt;/script&gt;">
<meta property="og:site_name" content="&quot; onmouseover=&quot;alert(1)">
<meta name="theme-color" content="red;}</style><script>alert(1)</script>">`
	m, err := parse.Parse(strings.NewReader(page), nil)
	if err != nil {
		t.Fatal(err)
	}
	in := &rules.Input{Target: "https://example.com/", Meta: m}
	r := &inspect.Result{Target: "https://example.com/", URL: "https://example.com/", Meta: m, Findings: rules.Evaluate(in), Cards: rules.Cards(in)}
	var b bytes.Buffer
	if err := HTML(&b, []*inspect.Result{r}, "test", false); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(out, "<script>alert") || strings.Contains(out, `" onmouseover="`) {
		t.Error("untrusted metadata was not escaped")
	}
	if !strings.Contains(out, "--accent: #1e1f22") {
		t.Error("unsafe theme-color should fall back to the default accent")
	}
}

func TestSafeColor(t *testing.T) {
	tests := map[string]string{
		"#008080":               "#008080",
		"teal":                  "teal",
		"rgb(0, 128, 128)":      "rgb(0, 128, 128)",
		"red;background:url(x)": "fallback",
		"expression(alert(1))":  "fallback",
		"":                      "fallback",
	}
	for in, want := range tests {
		if got := safeColor(in, "fallback"); got != want {
			t.Errorf("safeColor(%q) = %q, want %q", in, got, want)
		}
	}
}
