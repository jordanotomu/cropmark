package page

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/imgsize"
	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/parse"
	"github.com/jordanotomu/cropmark/internal/proof"
	"github.com/jordanotomu/cropmark/internal/rules"
)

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
		if got := SafeColor(in, "fallback"); got != want {
			t.Errorf("SafeColor(%q) = %q, want %q", in, got, want)
		}
	}
}

// Colors, fonts and sizes belong in tokens.css. page.css may name a color
// only inside a card, where it imitates an app.
func TestStylesheetUsesTokens(t *testing.T) {
	hex := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	for i, line := range strings.Split(pageCSS, "\n") {
		if hex.MatchString(line) && !strings.HasPrefix(line, ".c-") && !strings.Contains(line, ".go:hover") && !strings.Contains(line, "border-bottom: 1px solid #d5dadb") {
			t.Errorf("page.css:%d: color outside tokens.css: %s", i+1, line)
		}
	}
	for _, name := range regexp.MustCompile(`var\((--[a-z0-9-]+)\)`).FindAllStringSubmatch(pageCSS, -1) {
		if !strings.Contains(tokensCSS, name[1]+":") {
			t.Errorf("%s is used but not defined", name[1])
		}
	}
	for _, name := range regexp.MustCompile(`(?m)^  (--[a-z0-9-]+):`).FindAllStringSubmatch(tokensCSS, -1) {
		if !strings.Contains(pageCSS, "var("+name[1]+")") {
			t.Errorf("%s is defined but never used", name[1])
		}
	}
}

// The page's own preview must pass the tool's own checks.
func TestOwnTags(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, Index{Base: "https://cropmark.example"}, false); err != nil {
		t.Fatal(err)
	}
	m, err := parse.Parse(&b, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, err := imgsize.Decode(bytes.NewReader(card))
	if err != nil {
		t.Fatal(err)
	}
	in := &rules.Input{Offline: true, Meta: m, Probes: map[string]*rules.Probe{
		"https://cropmark.example/card.png": {Resp: &fetch.Response{Status: 200, ContentType: "image/png", Size: int64(len(card)), Image: &info}},
	}}
	for _, f := range rules.Evaluate(in) {
		if f.Level >= rules.Warn {
			t.Errorf("%s: %s", f.Label, f.Message)
		}
	}
	p := proof.Build(&inspect.Result{Meta: m, Cards: rules.Cards(in)})
	if p.State != proof.Good || len(p.Changes) > 0 {
		t.Errorf("by its own rules: %s (%d tag changes)", p.Headline, len(p.Changes))
	}
	for _, a := range p.Apps {
		if a.Title.Cut || a.Desc.Cut {
			t.Errorf("%s cuts the page's own text", a.Name)
		}
	}
}
