package hosted

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	h := Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Paste a link") {
		t.Errorf("first screen: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/?url=http://127.0.0.1/", nil))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "not on the public internet") {
		t.Errorf("the public site must refuse local addresses: %d", w.Code)
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Real-Ip", "198.51.100.2")
	if got := clientIP(r); got != "198.51.100.2" {
		t.Errorf("got %q", got)
	}
	r.Header.Set("X-Vercel-Forwarded-For", "198.51.100.1")
	if got := clientIP(r); got != "198.51.100.1" {
		t.Errorf("got %q", got)
	}
}

// On Vercel the visitor's address comes from a header, so the limit must
// follow the header and not the connection, which is always the edge.
func TestLimitFollowsVisitor(t *testing.T) {
	h := Handler()
	get := func(ip string) int {
		r := httptest.NewRequest("GET", "/?url=http://no-such-host.invalid/", nil)
		r.Header.Set("X-Vercel-Forwarded-For", ip)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	limited := false
	for range 40 {
		limited = limited || get("198.51.100.1") == 429
	}
	if !limited {
		t.Error("40 checks in a row were all allowed")
	}
}
