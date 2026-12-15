// Package hosted configures the public copy of the site, the one strangers
// use. It is outside internal/ because Vercel compiles api/index.go as part of
// a module of its own, and Go does not let another module import internal
// packages.
package hosted

import (
	"net/http"
	"os"

	"github.com/jordanotomu/cropmark/internal/web"
)

// Handler returns the site with the settings for a server behind Vercel's
// edge: public addresses only, and limits on how often each visitor can ask.
func Handler() http.Handler {
	return web.New(web.Config{Version: version(), Base: base(), ClientIP: clientIP})
}

// clientIP reads the address Vercel's edge saw. Vercel overwrites these
// headers, so a visitor cannot choose their own.
func clientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Vercel-Forwarded-For"); ip != "" {
		return ip
	}
	return r.Header.Get("X-Real-Ip")
}

// base is the production address, which Vercel puts in the environment.
func base() string {
	if host := os.Getenv("VERCEL_PROJECT_PRODUCTION_URL"); host != "" {
		return "https://" + host
	}
	return ""
}

func version() string {
	if sha := os.Getenv("VERCEL_GIT_COMMIT_SHA"); len(sha) >= 7 {
		return sha[:7]
	}
	return "web"
}
