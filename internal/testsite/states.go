package testsite

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// State is a page that puts the result screen in one particular state.
type State struct {
	Path  string
	About string
	head  string // %s is the server's own origin
}

const common = `<meta property="og:type" content="website"><meta property="og:url" content="%[1]s%[2]s"><link rel="canonical" href="%[1]s%[2]s">
<meta name="theme-color" content="#b3541e"><link rel="icon" href="%[1]s/apple-touch-icon.png">`

const text = `<title>Harbor Street Repair Night</title><meta property="og:title" content="Harbor Street Repair Night">
<meta property="og:description" content="Bring a broken lamp, leave with a working one. First Tuesday of the month.">`

const large = `<meta name="twitter:card" content="summary_large_image">`

func picture(w, h int) string {
	return fmt.Sprintf(`<meta property="og:image" content="%%[1]s/chart-%dx%d.jpg"><meta property="og:image:alt" content="A numbered grid">`, w, h)
}

// States are used by the browser tests, the screenshots and the component
// page. The text is sample text.
var States = []State{
	{"/good", "nothing to fix", text + picture(1200, 630) + large},
	{"/narrow", "a picture too narrow to show large", text + picture(575, 1024) + `<meta name="twitter:card" content="summary">`},
	{"/summary", "a good picture, held back by twitter:card", text + picture(1200, 630) + `<meta name="twitter:card" content="summary">`},
	{"/square", "a square picture that loses its top and bottom", text + picture(1600, 1600) + large},
	{"/banner", "a banner that loses its sides", text + picture(3000, 600) + large},
	{"/two", "X reads a different picture", text + picture(1200, 630) + large + `<meta name="twitter:image" content="%[1]s/chart-800x800.jpg">`},
	{"/nopicture", "no picture tag", text + large},
	{"/gone", "a picture that returns 404", text + large + `<meta property="og:image" content="%[1]s/nothing-here.jpg">`},
	{"/tiny", "a picture under the minimum", text + picture(120, 120) + large},
	{"/notags", "a title and nothing else", `<title>Harbor Street Repair Night</title>`},
	{"/bare", "no tags and no title", ``},
	{"/long", "very long text", `<title>Long</title><meta property="og:title" content="Everything we learned from eleven years of repairing other people’s lamps, radios, toasters, bicycles and one accordion">
<meta property="og:description" content="` + strings.Repeat("We kept a notebook of every repair, what failed, what it cost to put right and how long the fix lasted afterwards. ", 4) + `">` + picture(1200, 630) + large},
	{"/unbroken", "one very long word, and Japanese", `<title>x</title><meta property="og:title" content="` + strings.Repeat("Donaudampfschifffahrts", 5) + `">
<meta property="og:description" content="` + strings.Repeat("毎月第一火曜日に、壊れたランプを持ってきてください。", 6) + `">` + picture(1200, 630) + large},
	{"/relative", "an incomplete picture address", text + strings.Replace(picture(1200, 630), "%[1]s", "", 1) + large},
	{"/description", "only the description is cut", `<title>Harbor Street Repair Night</title><meta property="og:title" content="Harbor Street Repair Night">
<meta property="og:description" content="Bring a broken lamp, leave with a working one. We meet on the first Tuesday of the month in the old ferry office, upstairs, from six.">` + picture(1200, 630) + large},
}

// StatesHandler serves every State, plus /forbidden (403), /broken-site (500),
// /slow (answers after 4 seconds) and /file.jpg. Pictures are drawn on
// request: /chart-WxH.jpg is a numbered grid, so that it is easy to see which
// part of it an app keeps.
func StatesHandler(self func() string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		var width, height int
		switch {
		case path == "/forbidden":
			w.WriteHeader(http.StatusForbidden)
			return
		case path == "/broken-site":
			w.WriteHeader(http.StatusInternalServerError)
			return
		case path == "/slow":
			select {
			case <-time.After(4 * time.Second):
			case <-r.Context().Done():
				return
			}
			path = "/good"
		case path == "/file.jpg":
			width, height = 640, 480
		case strings.HasPrefix(path, "/chart-"):
			fmt.Sscanf(path, "/chart-%dx%d.jpg", &width, &height)
		}
		if width > 0 && height > 0 && width*height <= 16_000_000 {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(chart(width, height))
			return
		}
		for _, s := range States {
			if s.Path == path {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				head := s.head
				if s.Path != "/notags" && s.Path != "/bare" {
					head = common + head
				}
				fmt.Fprintf(w, "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\">"+head+"</head><body></body></html>%.0[1]s%.0[2]s", self(), path)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

var charts sync.Map

// chart draws a w by h picture of numbered squares and a circle.
func chart(w, h int) []byte {
	key := [2]int{w, h}
	if b, ok := charts.Load(key); ok {
		return b.([]byte)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cell := max(min(w, h)/5, 20)
	tones := []color.RGBA{{0xe9, 0xc4, 0x6a, 0xff}, {0xdd, 0xb1, 0x55, 0xff}}
	ink := color.RGBA{0x3d, 0x2c, 0x12, 0xff}
	for y := range h {
		for x := range w {
			c := tones[(x/cell+y/cell)%2]
			dx, dy, rad := x-w/2, y-h/2, min(w, h)/2-cell/8
			if d := dx*dx + dy*dy; d < rad*rad && d > (rad-cell/14-1)*(rad-cell/14-1) {
				c = ink
			}
			img.SetRGBA(x, y, c)
		}
	}
	for y := 0; y*cell < h; y++ {
		for x := 0; x*cell < w; x++ {
			s := fmt.Sprintf("%c%d", 'A'+y%26, x+1)
			word := image.NewRGBA(image.Rect(0, 0, 7*len(s), 13))
			(&font.Drawer{Dst: word, Src: image.NewUniform(ink), Face: basicfont.Face7x13, Dot: fixed.P(0, 11)}).DrawString(s)
			k := max(cell/32, 1)
			at := image.Pt(x*cell+cell/10, y*cell+cell/10)
			xdraw.NearestNeighbor.Scale(img, image.Rectangle{at, at.Add(word.Bounds().Size().Mul(k))}, word, word.Bounds(), draw.Over, nil)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	charts.Store(key, b.Bytes())
	return b.Bytes()
}
