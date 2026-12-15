package thumb

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/jordanotomu/cropmark/internal/imgsize"
)

func picture(w, h int, alpha uint8) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 90, alpha})
		}
	}
	return img
}

func encode(t *testing.T, f imgsize.Format, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch f {
	case imgsize.PNG:
		err = png.Encode(&b, img)
	case imgsize.JPEG:
		err = jpeg.Encode(&b, img, nil)
	case imgsize.GIF:
		err = gif.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMake(t *testing.T) {
	tests := []struct {
		name     string
		format   imgsize.Format
		w, h     int
		alpha    uint8
		max      int
		wantW    int
		wantH    int
		wantMIME string
	}{
		{"scales down", imgsize.PNG, 1200, 630, 255, 600, 600, 315, "image/jpeg"},
		{"never scales up", imgsize.JPEG, 300, 200, 255, 600, 300, 200, "image/jpeg"},
		{"tall", imgsize.JPEG, 100, 1000, 255, 500, 50, 500, "image/jpeg"},
		{"keeps transparency", imgsize.PNG, 400, 400, 120, 200, 200, 200, "image/png"},
		{"gif", imgsize.GIF, 320, 240, 255, 160, 160, 120, "image/jpeg"},
		{"one pixel high", imgsize.PNG, 2000, 1, 255, 100, 100, 1, "image/jpeg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := encode(t, tt.format, picture(tt.w, tt.h, tt.alpha))
			got, err := Make(data, imgsize.Info{Format: tt.format, Width: tt.w, Height: tt.h}, tt.max)
			if err != nil {
				t.Fatal(err)
			}
			c, _, err := image.DecodeConfig(bytes.NewReader(got.Data))
			if err != nil {
				t.Fatal(err)
			}
			if c.Width != tt.wantW || c.Height != tt.wantH || got.MIME != tt.wantMIME {
				t.Errorf("got %dx%d %s, want %dx%d %s", c.Width, c.Height, got.MIME, tt.wantW, tt.wantH, tt.wantMIME)
			}
		})
	}
}

func TestStaysSmall(t *testing.T) {
	noise := image.NewNRGBA(image.Rect(0, 0, 1120, 1120))
	x := uint32(1)
	for i := range noise.Pix {
		x = x*1664525 + 1013904223
		noise.Pix[i] = byte(x >> 24)
	}
	got, err := Make(encode(t, imgsize.PNG, noise), imgsize.Info{Format: imgsize.PNG, Width: 1120, Height: 1120}, 1120)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Data) > maxBytes {
		t.Errorf("random noise became %d bytes, over the %d target", len(got.Data), maxBytes)
	}
}

// bomb returns a PNG of a few dozen bytes whose header claims w by h pixels.
func bomb(w, h uint32) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	hdr := append([]byte("IHDR"), make([]byte, 13)...)
	binary.BigEndian.PutUint32(hdr[4:], w)
	binary.BigEndian.PutUint32(hdr[8:], h)
	hdr[12], hdr[13] = 8, 6
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(hdr)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(hdr))
	return b.Bytes()
}

func TestRefusesBombs(t *testing.T) {
	if _, err := Make(bomb(60000, 60000), imgsize.Info{Format: imgsize.PNG, Width: 60000, Height: 60000}, 100); !errors.Is(err, ErrTooBig) {
		t.Errorf("declared size: %v, want ErrTooBig", err)
	}
	// The first header read and the decoder disagree: the decoder's reading
	// is the one that allocates, so it must be checked too.
	if _, err := Make(bomb(60000, 60000), imgsize.Info{Format: imgsize.PNG, Width: 10, Height: 10}, 100); !errors.Is(err, ErrTooBig) {
		t.Errorf("hidden size: %v, want ErrTooBig", err)
	}
}

func TestRefusesNonPictures(t *testing.T) {
	for name, data := range map[string][]byte{
		"html":      []byte("<script>alert(1)</script>"),
		"empty":     nil,
		"truncated": encode(t, imgsize.PNG, picture(50, 50, 255))[:60],
	} {
		for _, f := range []imgsize.Format{imgsize.PNG, imgsize.JPEG, imgsize.GIF, imgsize.WebP, imgsize.SVG, imgsize.ICO} {
			if _, err := Make(data, imgsize.Info{Format: f, Width: 10, Height: 10}, 100); err == nil {
				t.Errorf("%s as %s was accepted", name, f)
			}
		}
	}
}
