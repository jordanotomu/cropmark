// Package handler is the Vercel function. It receives every request and hands
// it to the same handler that `cropmark serve` runs.
package handler

import (
	"net/http"

	"github.com/jordanotomu/cropmark/hosted"
)

var site = hosted.Handler()

// Handler serves the site.
func Handler(w http.ResponseWriter, r *http.Request) { site.ServeHTTP(w, r) }
