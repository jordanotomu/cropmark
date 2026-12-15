// Package testsite serves the fixture site in testdata/site for tests and
// the local demo. Fixture pages refer to their own origin as
// https://ogpeek.example; the server rewrites that to its own address so
// absolute URLs stay fetchable.
package testsite

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Origin is the placeholder origin used inside the fixture pages.
const Origin = "https://ogpeek.example"

// Dir returns the absolute path of testdata/site.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "site")
}

// Handler serves the fixture site with origin rewritten to self. It also
// serves /old, which redirects to /.
func Handler(self func() string) http.Handler {
	root := Dir()
	files := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/old" {
			http.Redirect(w, r, "/", http.StatusMovedPermanently)
			return
		}
		if strings.HasSuffix(p, "/") {
			p += "index.html"
		}
		if !strings.HasSuffix(p, ".html") {
			files.ServeHTTP(w, r)
			return
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(filepath.Clean("/"+p))))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(bytes.ReplaceAll(b, []byte(Origin), []byte(self())))
	})
}

// Serve starts the fixture site on 127.0.0.1 and stops it when the test
// ends.
func Serve(t testing.TB) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(Handler(func() string { return srv.URL }))
	t.Cleanup(srv.Close)
	return srv
}
