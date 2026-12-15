//go:build ignore

// gen draws the fixture images used by tests, the README screenshot and the
// --dir example. Run from the repo root: go run ./testdata/site/gen.go
package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
)

var (
	teal  = color.RGBA{0x00, 0x80, 0x80, 0xff}
	gray  = color.RGBA{0xc0, 0xc0, 0xc0, 0xff}
	white = color.RGBA{0xff, 0xff, 0xff, 0xff}
	dark  = color.RGBA{0x80, 0x80, 0x80, 0xff}
	black = color.RGBA{0x0a, 0x0a, 0x0a, 0xff}
	navy  = color.RGBA{0x00, 0x00, 0x80, 0xff}
	blue  = color.RGBA{0x10, 0x84, 0xd0, 0xff}
)

// A 5x7 pixel font, just the letters the fixtures need.
var glyphs = map[rune]string{
	'O': ".###.#...##...##...##...##...#.###.",
	'G': ".###.#...##....#.####...##...#.###.",
	'P': "####.#...##...#####.#....#....#....",
	'E': "######....#....####.#....#....#####",
	'K': "#...##..#.#.#..##...#.#..#..#.#...#",
	'L': "#....#....#....#....#....#....#####",
	'I': ".###...#....#....#....#....#...###.",
	'N': "#...###..##.#.##..###...##...##...#",
	'R': "####.#...##...#####.#.#..#..#.#...#",
	'V': "#...##...##...##...##...#.#.#...#..",
	'W': "#...##...##...##.#.##.#.###.###...#",
	'C': ".###.#...##....#....#....#...#.###.",
	'H': "#...##...##...#######...##...##...#",
	' ': strings.Repeat(".", 35),
}

func text(img draw.Image, s string, x, y, scale int, c color.Color) {
	for _, r := range s {
		g := glyphs[r]
		for i, px := range g {
			if px == '#' {
				gx, gy := x+(i%5)*scale, y+(i/5)*scale
				draw.Draw(img, image.Rect(gx, gy, gx+scale, gy+scale), image.NewUniform(c), image.Point{}, draw.Src)
			}
		}
		x += 6 * scale
	}
}

func textWidth(s string, scale int) int { return len(s)*6*scale - scale }

func fill(img draw.Image, r image.Rectangle, c color.Color) {
	draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
}

// window draws a Windows 98 style window and returns its client area.
func window(img draw.Image, r image.Rectangle, bar int) image.Rectangle {
	fill(img, r, gray)
	fill(img, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+2), white)
	fill(img, image.Rect(r.Min.X, r.Min.Y, r.Min.X+2, r.Max.Y), white)
	fill(img, image.Rect(r.Min.X, r.Max.Y-2, r.Max.X, r.Max.Y), black)
	fill(img, image.Rect(r.Max.X-2, r.Min.Y, r.Max.X, r.Max.Y), black)
	fill(img, image.Rect(r.Min.X+2, r.Max.Y-4, r.Max.X-2, r.Max.Y-2), dark)
	fill(img, image.Rect(r.Max.X-4, r.Min.Y+2, r.Max.X-2, r.Max.Y-2), dark)
	in := r.Inset(6)
	if bar > 0 {
		for x := in.Min.X; x < in.Max.X; x++ {
			t := float64(x-in.Min.X) / float64(in.Dx())
			c := color.RGBA{
				uint8(float64(navy.R) + t*float64(int(blue.R)-int(navy.R))),
				uint8(float64(navy.G) + t*float64(int(blue.G)-int(navy.G))),
				uint8(float64(navy.B) + t*float64(int(blue.B)-int(navy.B))), 0xff}
			fill(img, image.Rect(x, in.Min.Y, x+1, in.Min.Y+bar), c)
		}
		in.Min.Y += bar + 6
	}
	return in
}

func save(path string, img image.Image) {
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}

func main() {
	dir := filepath.Join("testdata", "site")

	// 1200x630 large card.
	og := image.NewRGBA(image.Rect(0, 0, 1200, 630))
	fill(og, og.Bounds(), teal)
	in := window(og, image.Rect(150, 110, 1050, 520), 40)
	text(og, "OGPEEK", 150+6+12, 110+6+10, 3, white)
	title := "OGPEEK"
	text(og, title, in.Min.X+(in.Dx()-textWidth(title, 16))/2, in.Min.Y+50, 16, navy)
	sub := "LINK PREVIEW CHECK"
	text(og, sub, in.Min.X+(in.Dx()-textWidth(sub, 5))/2, in.Min.Y+50+7*16+40, 5, black)
	save(filepath.Join(dir, "og.png"), og)

	// 300x300 square, too small and the wrong shape for a large card.
	sq := image.NewRGBA(image.Rect(0, 0, 300, 300))
	fill(sq, sq.Bounds(), teal)
	in = window(sq, image.Rect(30, 30, 270, 270), 20)
	text(sq, "OG", in.Min.X+(in.Dx()-textWidth("OG", 12))/2, in.Min.Y+50, 12, navy)
	save(filepath.Join(dir, "blog", "broken", "square.png"), sq)

	// 180x180 touch icon.
	icon := image.NewRGBA(image.Rect(0, 0, 180, 180))
	fill(icon, icon.Bounds(), navy)
	text(icon, "O", (180-textWidth("O", 16))/2, (180-7*16)/2, 16, white)
	save(filepath.Join(dir, "apple-touch-icon.png"), icon)
}
