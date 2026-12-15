package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Paste a link") {
		t.Errorf("first screen: %d", w.Code)
	}
	w = httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/?url=http://127.0.0.1/", nil))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "not on the public internet") {
		t.Errorf("the public function must refuse local addresses: %d", w.Code)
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
