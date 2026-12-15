//go:build ignore

// serve runs the fixture site on 127.0.0.1 for demos and README screenshots.
//
//	go run ./testdata/demo/serve.go -addr 127.0.0.1:8098 -report report.html
//
// The fixture is served at /, the optional report file at /report.html, and one
// page per result state at the paths listed in testsite.States.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"

	"github.com/jordanotomu/cropmark/internal/testsite"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8098", "listen address (keep it on loopback)")
	reportFile := flag.String("report", "", "HTML report to serve at /report.html")
	flag.Parse()

	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		log.Fatalf("refusing to listen on non-loopback address %q", *addr)
	}
	self := func() string { return "http://" + *addr }
	site := testsite.StatesHandler(self, testsite.Handler(self))
	mux := http.NewServeMux()
	mux.HandleFunc("/report.html", func(w http.ResponseWriter, r *http.Request) {
		if *reportFile == "" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, *reportFile)
	})
	mux.Handle("/", site)
	log.Printf("serving fixture site on http://%s/", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
