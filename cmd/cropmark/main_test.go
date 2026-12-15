package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jordanotomu/cropmark/internal/testsite"
)

// warnOnlyServer serves a page whose only problem is a missing twitter:card,
// a warning, so it separates --strict from the default gate.
func warnOnlyServer(t *testing.T) *httptest.Server {
	t.Helper()
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 1200, 630))); err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/og.png", "/favicon.ico":
			w.Header().Set("Content-Type", "image/png")
			w.Write(img.Bytes())
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<title>t</title><meta name="theme-color" content="#000">
<link rel="canonical" href="%[1]s/"><meta property="og:url" content="%[1]s/">
<meta property="og:type" content="website"><meta property="og:site_name" content="s">
<meta property="og:title" content="Title"><meta property="og:description" content="Description">
<meta property="og:image" content="%[1]s/og.png"><meta property="og:image:alt" content="alt">`, srv.URL)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, &out, &errOut, false)
	return code, out.String(), errOut.String()
}

func TestRun(t *testing.T) {
	site := testsite.Serve(t)
	warn := warnOnlyServer(t)
	tmp := t.TempDir()
	report := filepath.Join(tmp, "report.html")
	empty := filepath.Join(tmp, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		args     []string
		wantCode int
		stdout   []string
		stderr   []string
		check    func(t *testing.T, stdout string)
	}{
		{name: "version", args: []string{"--version"}, wantCode: 0, stdout: []string{"cropmark dev"}},
		{name: "help", args: []string{"-h"}, wantCode: 0, stderr: []string{"Usage:", "--strict", "Exit status"}},
		{name: "no args", args: nil, wantCode: 2, stderr: []string{"no URL given"}},
		{name: "url and dir", args: []string{"--dir", ".", "example.com"}, wantCode: 2, stderr: []string{"not both"}},
		{name: "base without dir", args: []string{"--base", "https://x.test", "example.com"}, wantCode: 2, stderr: []string{"--base only applies"}},
		{name: "unknown flag", args: []string{"--nope"}, wantCode: 2},
		{name: "missing dir", args: []string{"--dir", filepath.Join(tmp, "missing")}, wantCode: 2},
		{name: "empty dir", args: []string{"--dir", empty}, wantCode: 2, stderr: []string{"no .html files"}},
		{name: "healthy page passes", args: []string{site.URL + "/"}, wantCode: 0, stdout: []string{"0 failed"}},
		{name: "healthy page passes strict", args: []string{"--strict", site.URL + "/"}, wantCode: 0},
		{name: "warning passes by default", args: []string{warn.URL + "/"}, wantCode: 0, stdout: []string{"WARN  twitter:card"}},
		{name: "warning fails with strict", args: []string{warn.URL + "/", "--strict"}, wantCode: 1},
		{name: "failure fails", args: []string{site.URL + "/blog/broken/"}, wantCode: 1, stdout: []string{"FAIL  twitter:card"}},
		{name: "quiet", args: []string{"-q", site.URL + "/blog/broken/"}, wantCode: 1, check: func(t *testing.T, out string) {
			if strings.Contains(out, "PASS") || strings.Contains(out, "Preview") {
				t.Errorf("quiet output shows passes:\n%s", out)
			}
		}},
		{name: "fix", args: []string{"--fix", site.URL + "/blog/broken/"}, wantCode: 1, stdout: []string{
			"Your link works, but X gets no picture.", "- <meta name=\"twitter:image\"", "+ <meta name=\"twitter:card\" content=\"summary_large_image\">", "Replace: "}},
		{name: "fix with nothing to fix", args: []string{"--fix", site.URL + "/"}, wantCode: 0, stdout: []string{"No tags to change."}},
		{name: "fix and json", args: []string{"--fix", "--json", "example.com"}, wantCode: 2, stderr: []string{"without --json"}},
		{name: "dir mode", args: []string{"--dir", testsite.Dir()}, wantCode: 1, stdout: []string{"2 targets", "offline as https://cropmark.example/"}},
		{name: "json after url", args: []string{site.URL + "/", "--json"}, wantCode: 0, check: func(t *testing.T, out string) {
			var doc struct {
				OK      bool `json:"ok"`
				Results []struct {
					Target string `json:"target"`
				} `json:"results"`
			}
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatalf("invalid JSON: %v\n%s", err, out)
			}
			if !doc.OK || len(doc.Results) != 1 {
				t.Errorf("unexpected JSON: %+v", doc)
			}
		}},
		{name: "html report", args: []string{"--html", report, site.URL + "/", site.URL + "/blog/broken/"}, wantCode: 1, stdout: []string{"HTML report written to"}, check: func(t *testing.T, _ string) {
			b, err := os.ReadFile(report)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(b, []byte("cropmark report")) || !bytes.Contains(b, []byte("data:image/jpeg;base64,")) {
				t.Error("report incomplete")
			}
		}},
		{name: "html to bad path", args: []string{"--html", filepath.Join(tmp, "no", "such", "dir", "r.html"), site.URL + "/"}, wantCode: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI(t, tt.args...)
			if code != tt.wantCode {
				t.Errorf("exit code %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tt.wantCode, out, errOut)
			}
			for _, s := range tt.stdout {
				if !strings.Contains(out, s) {
					t.Errorf("stdout lacks %q:\n%s", s, out)
				}
			}
			for _, s := range tt.stderr {
				if !strings.Contains(errOut, s) {
					t.Errorf("stderr lacks %q:\n%s", s, errOut)
				}
			}
			if tt.check != nil {
				tt.check(t, out)
			}
		})
	}
}
