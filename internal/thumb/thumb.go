// Package thumb redraws a fetched picture as a small JPEG or PNG that is safe
// to put inside a page.
//
// Redrawing, rather than passing the original bytes along, does three jobs:
// it keeps the response small, it means nothing a stranger's server sent is
// ever served from here, and a file that only pretends to be a picture is
// caught by the decoder.
package thumb

import (
	"bytes"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/jordanotomu/cropmark/internal/imgsize"
)

// MaxPixels is the largest picture that will be decoded. A decoder holds the
// whole bitmap in memory, so a small file that claims to be enormous must be
// refused before decoding. 25 megapixels is above every platform's limit.
const MaxPixels = 25_000_000

// maxBytes is the size a redrawn picture aims to stay under. A host may cap
// the whole response (Vercel does, at 4.5 MB), and a page can hold two.
const maxBytes = 700 << 10

// Errors.
var (
	ErrTooBig = errors.New("picture has too many pixels to redraw")
	ErrFormat = errors.New("picture format cannot be redrawn")
)

// slots limits how many pictures are decoded at once, because each can need
// about 100 MB for a moment.
var slots = make(chan struct{}, 2)

// Image is a redrawn picture.
type Image struct {
	MIME string
	Data []byte
}

// Make redraws data, scaled down so that neither side is longer than longest.
// info comes from the header that was read when the picture was fetched.
func Make(data []byte, info imgsize.Info, longest int) (Image, error) {
	if info.Width <= 0 || info.Height <= 0 {
		return Image{}, ErrFormat
	}
	if int64(info.Width)*int64(info.Height) > MaxPixels {
		return Image{}, ErrTooBig
	}
	slots <- struct{}{}
	defer func() { <-slots }()

	src, err := decode(data, info)
	if err != nil {
		return Image{}, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if long := max(w, h); long > longest {
		w, h = max(1, w*longest/long), max(1, h*longest/long)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)

	if !dst.Opaque() {
		// Keep transparency: apps draw it over their own background, and so
		// does the page. Detailed ones that would be huge fall through.
		var out bytes.Buffer
		if err := png.Encode(&out, dst); err != nil {
			return Image{}, err
		}
		if out.Len() <= maxBytes {
			return Image{"image/png", out.Bytes()}, nil
		}
		white := image.NewRGBA(dst.Bounds())
		draw.Draw(white, white.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(white, white.Bounds(), dst, image.Point{}, draw.Over)
		dst = white
	}
	var out bytes.Buffer
	for _, q := range []int{82, 60, 35} {
		out.Reset()
		if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: q}); err != nil {
			return Image{}, err
		}
		if out.Len() <= maxBytes {
			break
		}
	}
	return Image{"image/jpeg", out.Bytes()}, nil
}

func decode(data []byte, info imgsize.Info) (image.Image, error) {
	var (
		config func() (image.Config, error)
		full   func() (image.Image, error)
	)
	r := func() *bytes.Reader { return bytes.NewReader(data) }
	switch info.Format {
	case imgsize.PNG:
		config = func() (image.Config, error) { return png.DecodeConfig(r()) }
		full = func() (image.Image, error) { return png.Decode(r()) }
	case imgsize.JPEG:
		config = func() (image.Config, error) { return jpeg.DecodeConfig(r()) }
		full = func() (image.Image, error) { return jpeg.Decode(r()) }
	case imgsize.GIF:
		config = func() (image.Config, error) { return gif.DecodeConfig(r()) }
		full = func() (image.Image, error) { return gif.Decode(r()) } // first frame only
	case imgsize.WebP:
		config = func() (image.Config, error) { return webp.DecodeConfig(r()) }
		full = func() (image.Image, error) { return webp.Decode(r()) }
	default:
		return nil, ErrFormat
	}
	// The decoder's own reading of the header is the one that decides how
	// much memory it allocates, so that is the one to check.
	c, err := config()
	if err != nil {
		return nil, err
	}
	if int64(c.Width)*int64(c.Height) > MaxPixels {
		return nil, ErrTooBig
	}
	img, err := full()
	if err != nil {
		return nil, err
	}
	// The first frame of a GIF may cover only part of the canvas.
	if whole := image.Rect(0, 0, c.Width, c.Height); info.Format == imgsize.GIF && img.Bounds() != whole {
		canvas := image.NewNRGBA(whole)
		draw.Draw(canvas, img.Bounds(), img, img.Bounds().Min, draw.Src)
		return canvas, nil
	}
	return img, nil
}
