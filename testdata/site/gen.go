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
	field = color.RGBA{0xf2, 0xc1, 0x4e, 0xff}
	ink   = color.RGBA{0x1b, 0x1b, 0x1b, 0xff}
)

// A 5x7 pixel font, just the letters the fixtures need.
var glyphs = map[rune]string{
	'M': "#...###.###.#.##.#.##...##...##...#",
	'A': ".###.#...##...#######...##...##...#",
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

// frame draws an outline just inside r.
func frame(img draw.Image, r image.Rectangle, w int, c color.Color) {
	fill(img, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+w), c)
	fill(img, image.Rect(r.Min.X, r.Max.Y-w, r.Max.X, r.Max.Y), c)
	fill(img, image.Rect(r.Min.X, r.Min.Y, r.Min.X+w, r.Max.Y), c)
	fill(img, image.Rect(r.Max.X-w, r.Min.Y, r.Max.X, r.Max.Y), c)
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

	// 1200x630 large card. The words sit in the middle square, so they
	// survive a thumbnail crop.
	og := image.NewRGBA(image.Rect(0, 0, 1200, 630))
	fill(og, og.Bounds(), field)
	frame(og, og.Bounds().Inset(36), 6, ink)
	text(og, "CROPMARK", (1200-textWidth("CROPMARK", 14))/2, 220, 14, ink)
	text(og, "LINK PREVIEW CHECK", (1200-textWidth("LINK PREVIEW CHECK", 5))/2, 370, 5, ink)
	save(filepath.Join(dir, "og.png"), og)

	// 300x300 square, too small and the wrong shape for a large card.
	sq := image.NewRGBA(image.Rect(0, 0, 300, 300))
	fill(sq, sq.Bounds(), field)
	frame(sq, sq.Bounds().Inset(14), 4, ink)
	text(sq, "OG", (300-textWidth("OG", 14))/2, (300-7*14)/2, 14, ink)
	save(filepath.Join(dir, "blog", "broken", "square.png"), sq)

	// 180x180 touch icon.
	icon := image.NewRGBA(image.Rect(0, 0, 180, 180))
	fill(icon, icon.Bounds(), field)
	text(icon, "O", (180-textWidth("O", 16))/2, (180-7*16)/2, 16, ink)
	save(filepath.Join(dir, "apple-touch-icon.png"), icon)
}
