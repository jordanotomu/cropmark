//go:build ignore

// kit writes kit.html: every control and every kind of card in each state, on
// one page, for checking a change to the styles at a glance.
//
//	go run ./testdata/demo/kit.go
package main

import (
	"bytes"
	"context"
	"log"
	"net/http/httptest"
	"os"

	"github.com/jordanotomu/cropmark/internal/fetch"
	"github.com/jordanotomu/cropmark/internal/inspect"
	"github.com/jordanotomu/cropmark/internal/page"
	"github.com/jordanotomu/cropmark/internal/testsite"
)

const controls = `<body class="report">
<div class="side">
<section class="block"><h2>Link box and button</h2>
<div class="bar"><form><input placeholder="Paste a link" aria-label="Empty"><button type="button" class="go">Check link</button></form></div>
<div class="bar"><form><input value="https://example.com" aria-label="Filled"><button type="button" class="go" aria-disabled="true">Checking</button></form></div>
<div class="bar"><form><input value="http://192.168.1.1/" aria-label="Refused" aria-invalid="true"><button type="button" class="go">Check link</button></form></div></section>
<section class="block"><h2>Copy button</h2><p><button class="copy">Copy tags</button> <button class="copy">Copied</button> <button class="copy">Not copied</button></p></section>
<section class="block"><h2>Notes</h2><p class="note">A problem, in red</p><p class="note ok">Something that is fine</p></section>
</div>
`

func main() {
	var srv *httptest.Server
	srv = httptest.NewServer(testsite.StatesHandler(func() string { return srv.URL }, testsite.Handler(func() string { return srv.URL })))
	defer srv.Close()
	o := inspect.Options{Client: fetch.New(fetch.Options{}), KeepImages: true}
	var results []*inspect.Result
	for _, s := range testsite.States {
		r := inspect.URL(context.Background(), srv.URL+s.Path, o)
		r.File = s.Path + ", " + s.About // shown as the heading
		results = append(results, r)
	}
	var b bytes.Buffer
	if err := page.Report(&b, results, "kit", "Component page."); err != nil {
		log.Fatal(err)
	}
	out := bytes.Replace(b.Bytes(), []byte(`<body class="report">`), []byte(controls), 1)
	if err := os.WriteFile("kit.html", out, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote kit.html with %d states", len(results))
}
