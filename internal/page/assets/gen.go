//go:build ignore

// gen draws icon.png: a picture, the crop an app makes, and nothing else.
// Run from the repo root: go run ./internal/page/assets/gen.go
package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
)

func main() {
	blue := image.NewUniform(color.RGBA{0xa4, 0xdd, 0xed, 0xff})
	ink := image.NewUniform(color.RGBA{0x1b, 0x1b, 0x1b, 0xff})
	red := image.NewUniform(color.RGBA{0xd3, 0x20, 0x2a, 0xff})
	img := image.NewRGBA(image.Rect(0, 0, 180, 180))
	draw.Draw(img, img.Bounds(), blue, image.Point{}, draw.Src)
	fill := func(c image.Image, x0, y0, x1, y1 int) {
		draw.Draw(img, image.Rect(x0, y0, x1, y1), c, image.Point{}, draw.Src)
	}
	// The wide shape, dashed.
	for x := 14; x < 166; x += 22 {
		fill(ink, x, 46, min(x+13, 166), 54)
		fill(ink, x, 126, min(x+13, 166), 134)
	}
	for y := 46; y < 134; y += 22 {
		fill(ink, 14, y, 22, min(y+13, 134))
		fill(ink, 158, y, 166, min(y+13, 134))
	}
	// The crop.
	fill(red, 46, 46, 134, 58)
	fill(red, 46, 122, 134, 134)
	fill(red, 46, 46, 58, 134)
	fill(red, 122, 46, 134, 134)

	f, err := os.Create("internal/page/assets/icon.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}
