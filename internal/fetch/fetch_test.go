package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jordanotomu/cropmark/internal/imgsize"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func newServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h) // binds 127.0.0.1
	t.Cleanup(srv.Close)
	return srv
}

func TestPageHeadersAndRedirects(t *testing.T) {
	var gotUA, gotAccept, gotCookie string
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc"})
		http.Redirect(w, r, "/middle", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/middle", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/end", http.StatusFound)
	})
	mux.HandleFunc("/end", func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotAccept, gotCookie = r.UserAgent(), r.Header.Get("Accept"), r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<title>ok</title>")
	})
	srv := newServer(t, mux)

	c := New(Options{Version: "1.2.3"})
	resp, err := c.Page(context.Background(), srv.URL+"/start")
	if err != nil {
		t.Fatal(err)
	}
	if want := "cropmark/1.2.3 (+https://github.com/jordanotomu/cropmark)"; gotUA != want {
		t.Errorf("User-Agent = %q, want %q", gotUA, want)
	}
	if !strings.HasPrefix(gotAccept, "text/html") {
		t.Errorf("Accept = %q", gotAccept)
	}
	if gotCookie != "" {
		t.Errorf("cookie was sent back: %q", gotCookie)
	}
	want := []Hop{{srv.URL + "/start", 301}, {srv.URL + "/middle", 302}}
	if fmt.Sprint(resp.Redirects) != fmt.Sprint(want) {
		t.Errorf("redirects = %v, want %v", resp.Redirects, want)
	}
	if resp.FinalURL != srv.URL+"/end" || resp.Status != 200 || string(resp.Body) != "<title>ok</title>" {
		t.Errorf("unexpected response %+v body %q", resp, resp.Body)
	}
	if resp.MediaType() != "text/html" {
		t.Errorf("media type %q", resp.MediaType())
	}
}

func TestPageErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte("a"), 2048))
	})
	srv := newServer(t, mux)

	tests := []struct {
		name  string
		opts  Options
		path  string
		check func(t *testing.T, r *Response, err error)
	}{
		{"redirect limit", Options{MaxRedirects: 3}, "/loop", func(t *testing.T, r *Response, err error) {
			if !errors.Is(err, ErrTooManyRedirects) {
				t.Fatalf("err = %v, want ErrTooManyRedirects", err)
			}
			if len(r.Redirects) != 4 {
				t.Fatalf("recorded %d hops, want 4", len(r.Redirects))
			}
		}},
		{"timeout", Options{Timeout: 100 * time.Millisecond}, "/slow", func(t *testing.T, r *Response, err error) {
			if err == nil {
				t.Fatal("expected timeout error")
			}
		}},
		{"body cap", Options{MaxPageBytes: 1000}, "/big", func(t *testing.T, r *Response, err error) {
			if err != nil {
				t.Fatal(err)
			}
			if !r.Truncated || len(r.Body) != 1000 {
				t.Fatalf("truncated=%v len=%d", r.Truncated, len(r.Body))
			}
		}},
		{"bad scheme", Options{}, "ftp://example.com/", func(t *testing.T, r *Response, err error) {
			if err == nil || !strings.Contains(err.Error(), "scheme") {
				t.Fatalf("err = %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := tt.path
			if strings.HasPrefix(u, "/") {
				u = srv.URL + u
			}
			r, err := New(tt.opts).Page(context.Background(), u)
			tt.check(t, r, err)
		})
	}
}

func TestImage(t *testing.T) {
	img := pngBytes(t, 1200, 630)
	padded := append(append([]byte{}, img...), make([]byte, 64<<10)...)
	mux := http.NewServeMux()
	mux.HandleFunc("/sized.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(padded)))
		w.Write(padded)
	})
	mux.HandleFunc("/chunked.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(padded[:100])
		w.(http.Flusher).Flush() // forces chunked encoding, so no Content-Length
		w.Write(padded[100:])
	})
	mux.HandleFunc("/missing.png", http.NotFound)
	mux.HandleFunc("/page.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html>")
	})
	mux.HandleFunc("/moved.png", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/sized.png", http.StatusMovedPermanently)
	})
	srv := newServer(t, mux)

	tests := []struct {
		name       string
		path       string
		keep       bool
		max        int64
		wantStatus int
		wantSize   int64
		fromHeader bool
		truncated  bool
		wantInfo   *imgsize.Info
		wantBody   bool
		wantErr    string
		redirects  int
	}{
		{name: "content-length, header only", path: "/sized.png", wantStatus: 200, wantSize: int64(len(padded)), fromHeader: true, wantInfo: &imgsize.Info{Format: imgsize.PNG, Width: 1200, Height: 630}},
		{name: "chunked, counted", path: "/chunked.png", wantStatus: 200, wantSize: int64(len(padded)), wantInfo: &imgsize.Info{Format: imgsize.PNG, Width: 1200, Height: 630}},
		{name: "keep body", path: "/sized.png", keep: true, wantStatus: 200, wantSize: int64(len(padded)), wantInfo: &imgsize.Info{Format: imgsize.PNG, Width: 1200, Height: 630}, wantBody: true},
		{name: "over limit", path: "/chunked.png", max: 4096, wantStatus: 200, wantSize: 4096, truncated: true, wantInfo: &imgsize.Info{Format: imgsize.PNG, Width: 1200, Height: 630}},
		{name: "404", path: "/missing.png", wantStatus: 404},
		{name: "not an image", path: "/page.html", wantStatus: 200, wantSize: 6, fromHeader: true, wantErr: "unknown image format"},
		{name: "redirected", path: "/moved.png", wantStatus: 200, wantSize: int64(len(padded)), fromHeader: true, wantInfo: &imgsize.Info{Format: imgsize.PNG, Width: 1200, Height: 630}, redirects: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := New(Options{MaxImageBytes: tt.max}).Image(context.Background(), srv.URL+tt.path, tt.keep)
			if err != nil {
				t.Fatal(err)
			}
			if r.Status != tt.wantStatus || r.Size != tt.wantSize || r.SizeFromHeader != tt.fromHeader || r.Truncated != tt.truncated {
				t.Fatalf("status=%d size=%d fromHeader=%v truncated=%v", r.Status, r.Size, r.SizeFromHeader, r.Truncated)
			}
			if fmt.Sprint(r.Image) != fmt.Sprint(tt.wantInfo) {
				t.Fatalf("image = %v, want %v", r.Image, tt.wantInfo)
			}
			if (len(r.Body) > 0) != tt.wantBody {
				t.Fatalf("body retained = %v, want %v", len(r.Body) > 0, tt.wantBody)
			}
			if !strings.Contains(r.ImageErr, tt.wantErr) || (tt.wantErr == "" && r.ImageErr != "") {
				t.Fatalf("image error %q, want %q", r.ImageErr, tt.wantErr)
			}
			if len(r.Redirects) != tt.redirects {
				t.Fatalf("redirects = %v", r.Redirects)
			}
		})
	}
}

func TestFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "og.png")
	data := pngBytes(t, 300, 157)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := File(p, DefaultMaxImageBytes, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Size != int64(len(data)) || r.Image == nil || r.Image.Width != 300 || r.ContentType != "image/png" {
		t.Fatalf("unexpected %+v", r)
	}
	if _, err := File(filepath.Join(dir, "nope.png"), DefaultMaxImageBytes, false); err == nil {
		t.Fatal("expected error for missing file")
	}
	if _, err := File(dir, DefaultMaxImageBytes, false); err == nil {
		t.Fatal("expected error for directory")
	}
}

func TestConcurrentUse(t *testing.T) {
	srv := newServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/r" {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		fmt.Fprint(w, "ok")
	}))
	c := New(Options{})
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func() {
			r, err := c.Page(context.Background(), srv.URL+"/r")
			if err == nil && len(r.Redirects) != 1 {
				err = fmt.Errorf("hops leaked between requests: %v", r.Redirects)
			}
			errs <- err
		}()
	}
	for i := 0; i < 16; i++ {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
