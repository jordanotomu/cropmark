// Package testsite serves the fixture site in testdata/site for tests and
// the local demo. Fixture pages refer to their own origin as
// https://cropmark.example; the server rewrites that to its own address so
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
	"time"
)

// Origin is the placeholder origin used inside the fixture pages.
const Origin = "https://cropmark.example"

// Dir returns the absolute path of testdata/site.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "site")
}

// Handler serves the fixture site with origin rewritten to self. It also
// serves /old, which redirects to /.
func Handler(self func() string) http.Handler {
	root := Dir()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/old" {
			http.Redirect(w, r, "/", http.StatusMovedPermanently)
			return
		}
		if strings.HasSuffix(p, "/") {
			p += "index.html"
		}
		// Files are served from memory: handing an *os.File to net/http takes
		// the sendfile path, which the race detector flags inside the
		// standard library on Windows.
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(filepath.Clean("/"+p))))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(p, ".html") {
			b = bytes.ReplaceAll(b, []byte(Origin), []byte(self()))
		}
		http.ServeContent(w, r, p, time.Time{}, bytes.NewReader(b))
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
