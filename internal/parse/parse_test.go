package parse

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func parseFixture(t *testing.T, name, page string) *Meta {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var base *url.URL
	if page != "" {
		base = mustURL(t, page)
	}
	m, err := Parse(f, base)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParseComplete(t *testing.T) {
	m := parseFixture(t, "complete.html", "https://example.com/notes/")

	checks := []struct {
		name      string
		got, want any
	}{
		{"lang", m.Lang, "en"},
		{"title collapses whitespace and decodes entities", m.Title(), "Ada & Co. — Field Notes"},
		{"svg title ignored", len(m.Titles), 1},
		{"description", m.Description(), "Notes from the field, written down."},
		{"theme-color", m.ThemeColor(), "#008080"},
		{"canonical", m.Canonical(), "https://example.com/notes/"},
		{"og:site_name decoded", m.Get("og:site_name"), "Ada & Co."},
		{"og:title", m.Get("og:title"), "Field Notes"},
		{"twitter:card", m.Get("twitter:card"), "summary_large_image"},
		{"twitter:card attr", m.All("twitter:card")[0].Attr, "name"},
		{"og:title attr", m.All("og:title")[0].Attr, "property"},
		{"icons", len(m.Icons), 2},
		{"favicon resolved", m.Icons[0].URL, "https://example.com/favicon.ico"},
		{"apple-touch-icon rel", m.Icons[1].Rel, "apple-touch-icon"},
		{"og image", m.OGImages, []Image{{
			Source: "og:image", Raw: "https://example.com/og.png", URL: "https://example.com/og.png",
			Width: 1200, Height: 630, Alt: "A notebook",
		}}},
		{"base url", m.BaseURL, "https://example.com/notes/"},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: got %#v, want %#v", c.name, c.got, c.want)
		}
	}
}

func TestParseAttributes(t *testing.T) {
	m := parseFixture(t, "attributes.html", "https://example.com/")
	tests := []struct {
		key, value, attr string
	}{
		{"og:title", "Title via name", "name"},  // name= and upper case still count
		{"twitter:card", "summary", "property"}, // property= on a twitter tag
		{"og:type", "article", "property"},      // property wins when both are present
		{"og:locale", "en_US", "property"},      // content is trimmed
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			tags := m.All(tt.key)
			if len(tags) != 1 {
				t.Fatalf("got %d tags, want 1: %+v", len(tags), tags)
			}
			if tags[0].Value != tt.value || tags[0].Attr != tt.attr {
				t.Fatalf("got %+v, want value %q attr %q", tags[0], tt.value, tt.attr)
			}
		})
	}
	if m.Has("og:description") {
		t.Error("meta without content should be ignored")
	}
	if m.Has("twitter:title") {
		t.Error("name= should not be recorded when property= already matched")
	}
	if len(m.Tags) != 4 {
		t.Errorf("got %d tags, want 4 (viewport is not tracked): %+v", len(m.Tags), m.Tags)
	}
}

func TestParseRelativeURLs(t *testing.T) {
	tests := []struct {
		name string
		page string
		want []string // og:image URLs, then twitter:image, icon, canonical
	}{
		{
			name: "first base href wins",
			page: "https://example.com/blog/post",
			want: []string{
				"https://cdn.example.net/assets/img/card.png",
				"https://cdn.example.net/root.png",
				"https://images.example.org/proto.jpg",
				"https://example.com/abs.png",
				"https://cdn.example.net/tw.webp",
				"https://cdn.example.net/assets/favicon.ico",
				"https://cdn.example.net/page",
			},
		},
		{
			name: "no page URL still honours base",
			page: "",
			want: []string{
				"https://cdn.example.net/assets/img/card.png",
				"https://cdn.example.net/root.png",
				"https://images.example.org/proto.jpg",
				"https://example.com/abs.png",
				"https://cdn.example.net/tw.webp",
				"https://cdn.example.net/assets/favicon.ico",
				"https://cdn.example.net/page",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := parseFixture(t, "relative.html", tt.page)
			var got []string
			for _, img := range m.OGImages {
				got = append(got, img.URL)
			}
			got = append(got, m.TwImages[0].URL, m.Icons[0].URL, m.Canonical())
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(tt.want, "\n  "))
			}
			if m.OGImages[0].Raw != "img/card.png" {
				t.Errorf("raw value not preserved: %q", m.OGImages[0].Raw)
			}
			if m.Icons[0].Rel != "shortcut icon" {
				t.Errorf("rel not normalised: %q", m.Icons[0].Rel)
			}
		})
	}
}

func TestParseNoBase(t *testing.T) {
	m, err := Parse(strings.NewReader(`<meta property="og:image" content="/og.png">`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.OGImages[0].URL; got != "/og.png" {
		t.Fatalf("relative URL without base should stay relative, got %q", got)
	}
}

func TestParseMultipleImages(t *testing.T) {
	m := parseFixture(t, "multi.html", "https://example.com/")
	want := []Image{
		{
			Source: "og:image", Raw: "https://example.com/a.png", URL: "https://example.com/a.png",
			SecureURL: "https://secure.example.com/a.png", Type: "image/png", Width: 1200, Height: 630,
		},
		{
			Source: "og:image", Raw: "https://example.com/b.jpg", URL: "https://example.com/b.jpg",
			Height: 400, // width was not a number
		},
	}
	if !reflect.DeepEqual(m.OGImages, want) {
		t.Fatalf("og images:\n got %+v\nwant %+v", m.OGImages, want)
	}
	if len(m.TwImages) != 1 || m.TwImages[0].Alt != "Twitter alt" || m.TwImages[0].URL != "https://example.com/t.png" {
		t.Fatalf("twitter images: %+v", m.TwImages)
	}
	if got := m.All("og:title"); len(got) != 2 || got[1].Value != "Second" {
		t.Fatalf("duplicates should be kept in order: %+v", got)
	}
	if !reflect.DeepEqual(m.Titles, []string{"One", "Two"}) {
		t.Fatalf("titles: %v", m.Titles)
	}
	late := m.All("og:description")
	if len(late) != 1 || !late[0].InBody {
		t.Fatalf("tag in body should be flagged: %+v", late)
	}
	if m.All("og:title")[0].InBody {
		t.Fatal("tag in head flagged as body")
	}
}

func TestLookup(t *testing.T) {
	m, err := Parse(strings.NewReader(`<title>HTML title</title>
		<meta name="description" content="HTML description">
		<meta property="og:title" content="OG title">`), nil)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		keys      []string
		val, from string
	}{
		{[]string{"twitter:title", "og:title", "<title>"}, "OG title", "og:title"},
		{[]string{"twitter:title", "<title>"}, "HTML title", "<title>"},
		{[]string{"og:description", "<description>"}, "HTML description", "<description>"},
		{[]string{"twitter:description"}, "", ""},
	}
	for _, tt := range tests {
		v, from := m.Lookup(tt.keys...)
		if v != tt.val || from != tt.from {
			t.Errorf("Lookup(%v) = %q, %q; want %q, %q", tt.keys, v, from, tt.val, tt.from)
		}
	}
}
