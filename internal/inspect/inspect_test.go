package inspect

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jordanotomu/ogpeek/internal/fetch"
	"github.com/jordanotomu/ogpeek/internal/rules"
	"github.com/jordanotomu/ogpeek/internal/testsite"
)

func level(r *Result, label string) (rules.Level, string, bool) {
	for _, f := range r.Findings {
		if f.Label == label {
			return f.Level, f.Message, true
		}
	}
	return 0, "", false
}

func has(r *Result, label string, l rules.Level) bool {
	for _, f := range r.Findings {
		if f.Label == label && f.Level == l {
			return true
		}
	}
	return false
}

func TestURL(t *testing.T) {
	srv := testsite.Serve(t)
	c := fetch.New(fetch.Options{Version: "test"})
	ctx := context.Background()

	tests := []struct {
		name   string
		target string
		opts   Options
		want   map[string]rules.Level
		check  func(t *testing.T, r *Result)
	}{
		{
			name:   "healthy page",
			target: srv.URL + "/",
			want: map[string]rules.Level{
				"HTTP status": rules.Pass, "og:title": rules.Pass, "og:image fetch": rules.Pass,
				"og:image dimensions": rules.Pass, "og:image aspect": rules.Pass, "icon": rules.Pass,
				"og:image URL": rules.Warn, // the test server is plain http
			},
			check: func(t *testing.T, r *Result) {
				if len(r.Images) != 1 || r.Images[0].Resp.Image.Width != 1200 {
					t.Fatalf("images: %+v", r.Images)
				}
				if r.Images[0].Resp.Body != nil {
					t.Error("image body kept without KeepImages")
				}
				if len(r.Cards) != len(rules.Platforms) || !r.Cards[0].Image {
					t.Errorf("cards: %+v", r.Cards)
				}
			},
		},
		{
			name:   "redirect is followed and reported",
			target: srv.URL + "/old",
			want:   map[string]rules.Level{"redirects": rules.Info, "og:title": rules.Pass},
		},
		{
			name:   "broken page",
			target: srv.URL + "/blog/broken/",
			want: map[string]rules.Level{
				"og:title":            rules.Warn, // conflicting values
				"og:title length":     rules.Warn,
				"twitter:card":        rules.Fail,
				"og:image URL":        rules.Warn,
				"og:image dimensions": rules.Warn,
				"og:image aspect":     rules.Warn,
				"twitter:image fetch": rules.Fail,
				"canonical vs og:url": rules.Warn,
				"tag placement":       rules.Warn,
				"<title>":             rules.Warn,
				"og:* attribute":      rules.Info,
			},
		},
		{
			name:   "keep images for the html report",
			target: srv.URL + "/",
			opts:   Options{KeepImages: true},
			check: func(t *testing.T, r *Result) {
				if len(r.Images[0].Resp.Body) == 0 {
					t.Error("image body not kept")
				}
			},
		},
		{
			name:   "no images",
			target: srv.URL + "/",
			opts:   Options{NoImages: true},
			want:   map[string]rules.Level{"og:image fetch": rules.Info},
		},
		{
			name:   "unreachable page",
			target: srv.URL + "/nope/",
			want:   map[string]rules.Level{"HTTP status": rules.Fail},
		},
		{
			name:   "connection refused",
			target: "http://127.0.0.1:1/",
			want:   map[string]rules.Level{"page": rules.Fail},
			check: func(t *testing.T, r *Result) {
				if r.Error == "" || r.Summary.Fail != 1 {
					t.Errorf("got %+v", r)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.opts.Client = c
			r := URL(ctx, tt.target, tt.opts)
			for label, want := range tt.want {
				if !has(r, label, want) {
					got, msg, _ := level(r, label)
					t.Errorf("%s: no %s finding (first is %s: %s)", label, want, got, msg)
				}
			}
			if tt.check != nil {
				tt.check(t, r)
			}
		})
	}
}

func TestNormalizeTarget(t *testing.T) {
	tests := map[string]string{
		"example.com":          "https://example.com",
		" http://example.com ": "http://example.com",
		"https://example.com/": "https://example.com/",
	}
	for in, want := range tests {
		if got := NormalizeTarget(in); got != want {
			t.Errorf("NormalizeTarget(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDir(t *testing.T) {
	results, err := Dir(testsite.Dir(), "", Options{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range results {
		names = append(names, filepath.Base(filepath.Dir(r.File))+"/"+filepath.Base(r.File))
	}
	if got := strings.Join(names, ","); got != "broken/index.html,site/index.html" {
		t.Fatalf("files: %s", got)
	}
	broken, home := results[0], results[1]

	// Without --base, each page's origin comes from its og:url.
	if home.URL != "https://ogpeek.example/" || broken.URL != "https://ogpeek.example/blog/broken/" {
		t.Errorf("page URLs: %q, %q", home.URL, broken.URL)
	}
	// og:url's origin (https://ogpeek.example) is mapped into the folder.
	if p := home.Images[0]; p.Local == "" || !p.OK() || p.Resp.Image.Width != 1200 {
		t.Errorf("home image not read from disk: %+v", p)
	}
	if l, _, _ := level(home, "HTTP status"); l != 0 {
		t.Error("offline results should not have page checks")
	}
	if home.Worst() > rules.Info {
		for _, f := range home.Findings {
			if f.Level > rules.Info {
				t.Errorf("home: %s %s: %s", f.Level, f.Label, f.Message)
			}
		}
	}
	// Relative image resolves against the page's folder.
	if p := broken.Images[0]; !strings.HasSuffix(filepath.ToSlash(p.Local), "blog/broken/square.png") || !p.OK() {
		t.Errorf("relative image: %+v", p)
	}
	if l, msg, _ := level(broken, "twitter:image fetch"); l != rules.Fail || !strings.Contains(msg, "not found") {
		t.Errorf("missing local image: %s %s", l, msg)
	}
}

func TestDirBaseAndRemote(t *testing.T) {
	dir := t.TempDir()
	page := `<meta property="og:image" content="https://cdn.example.net/og.png"><meta property="og:url" content="https://mysite.test/a.html">`
	if err := os.WriteFile(filepath.Join(dir, "a.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "ignored.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	results, err := Dir(dir, "https://mysite.test", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("hidden folders should be skipped, got %d results", len(results))
	}
	r := results[0]
	if r.URL != "https://mysite.test/a.html" {
		t.Errorf("url %q", r.URL)
	}
	if l, msg, _ := level(r, "og:image fetch"); l != rules.Info || !strings.Contains(msg, "remote URL") {
		t.Errorf("remote image: %s %s", l, msg)
	}

	if err := os.WriteFile(filepath.Join(dir, "b.html"), []byte(`<title>no og:url</title>`), 0o644); err != nil {
		t.Fatal(err)
	}
	results, err = Dir(dir, "", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := results[0].URL + " " + results[1].URL; got != "https://mysite.test/a.html https://site.invalid/b.html" {
		t.Errorf("auto origins: %s", got)
	}

	if _, err := Dir(dir, "not a url", Options{}); err == nil {
		t.Error("expected error for relative base")
	}
	if _, err := Dir(filepath.Join(dir, "a.html"), "", Options{}); err == nil {
		t.Error("expected error for a file")
	}
}
