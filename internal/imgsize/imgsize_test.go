package imgsize

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
)

func solid(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{0, 128, 128, 255})
		}
	}
	return img
}

func encPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, solid(w, h)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, solid(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, solid(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// jpegWithAPP1 inserts a large APP1 (EXIF-like) segment before the frame
// header, the way camera JPEGs do.
func jpegWithAPP1(t *testing.T, w, h, payload int) []byte {
	t.Helper()
	src := encJPEG(t, w, h)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(payload+2))
	seg = append(seg, bytes.Repeat([]byte{0xAB}, payload)...)
	out := append([]byte{}, src[:2]...)
	out = append(out, seg...)
	return append(out, src[2:]...)
}

func riff(chunk string, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(4+8+len(payload)))
	b.WriteString("WEBP")
	b.WriteString(chunk)
	binary.Write(&b, binary.LittleEndian, uint32(len(payload)))
	b.Write(payload)
	return b.Bytes()
}

func webpLossy(w, h int) []byte {
	p := []byte{0x30, 0x01, 0x00, 0x9d, 0x01, 0x2a, 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(p[6:], uint16(w))
	binary.LittleEndian.PutUint16(p[8:], uint16(h))
	return riff("VP8 ", p)
}

func webpLossless(w, h int) []byte {
	p := make([]byte, 10)
	p[0] = 0x2f
	binary.LittleEndian.PutUint32(p[1:], uint32(w-1)|uint32(h-1)<<14)
	return riff("VP8L", p)
}

func webpExtended(w, h int) []byte {
	p := make([]byte, 10)
	w, h = w-1, h-1
	p[4], p[5], p[6] = byte(w), byte(w>>8), byte(w>>16)
	p[7], p[8], p[9] = byte(h), byte(h>>8), byte(h>>16)
	return riff("VP8X", p)
}

func ico(sizes ...[2]byte) []byte {
	b := []byte{0, 0, 1, 0, byte(len(sizes)), 0}
	for _, s := range sizes {
		e := make([]byte, 16)
		e[0], e[1] = s[0], s[1]
		b = append(b, e...)
	}
	return b
}

func TestDecode(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want Info
	}{
		{"png", encPNG(t, 1200, 630), Info{PNG, 1200, 630}},
		{"png tiny", encPNG(t, 1, 1), Info{PNG, 1, 1}},
		{"jpeg", encJPEG(t, 640, 480), Info{JPEG, 640, 480}},
		{"jpeg after 60KB APP1", jpegWithAPP1(t, 300, 157, 60000), Info{JPEG, 300, 157}},
		{"gif", encGIF(t, 64, 32), Info{GIF, 64, 32}},
		{"webp lossy", webpLossy(1200, 630), Info{WebP, 1200, 630}},
		{"webp lossless", webpLossless(512, 256), Info{WebP, 512, 256}},
		{"webp extended", webpExtended(4096, 2160), Info{WebP, 4096, 2160}},
		{"ico picks largest, 0 means 256", ico([2]byte{16, 16}, [2]byte{0, 0}, [2]byte{32, 32}), Info{ICO, 256, 256}},
		{"svg", []byte(`<?xml version="1.0"?>` + "\n" + `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`), Info{Format: SVG}},
		{"svg with BOM", []byte("\xef\xbb\xbf<svg></svg>"), Info{Format: SVG}},
		{"avif", append([]byte{0, 0, 0, 0x1c}, []byte("ftypavif\x00\x00\x00\x00")...), Info{Format: AVIF}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode(bytes.NewReader(tt.data))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, ErrUnknownFormat},
		{"html", []byte("<!doctype html><html></html>"), ErrUnknownFormat},
		{"text", []byte("not an image"), ErrUnknownFormat},
		{"png truncated", encPNG(t, 10, 10)[:20], ErrCorrupt},
		{"gif truncated", []byte("GIF89a\x01"), ErrCorrupt},
		{"jpeg no frame", []byte{0xFF, 0xD8, 0xFF, 0xDA, 0, 2}, ErrCorrupt},
		{"jpeg truncated segment", jpegWithAPP1(t, 8, 8, 1000)[:500], ErrCorrupt},
		{"webp bad chunk", riff("ABCD", make([]byte, 10)), ErrCorrupt},
		{"webp bad start code", riff("VP8 ", make([]byte, 10)), ErrCorrupt},
		{"ico empty", []byte{0, 0, 1, 0, 0, 0}, ErrCorrupt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Decode(bytes.NewReader(tt.data))
			if !errors.Is(err, tt.want) {
				t.Fatalf("got error %v, want %v", err, tt.want)
			}
		})
	}
}

// strictReader fails the test if more than limit bytes are consumed, proving
// Decode stops at the header instead of reading the whole image.
type strictReader struct {
	t     *testing.T
	r     io.Reader
	n     int
	limit int
}

func (s *strictReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	s.n += n
	if s.n > s.limit {
		s.t.Fatalf("read %d bytes, want at most %d", s.n, s.limit)
	}
	return n, err
}

func TestDecodeReadsOnlyHeader(t *testing.T) {
	big := encPNG(t, 2000, 2000)
	if len(big) < 8192 {
		t.Fatalf("fixture too small to prove anything: %d bytes", len(big))
	}
	r := &strictReader{t: t, r: bytes.NewReader(append(big, make([]byte, 1<<20)...)), limit: 4096}
	got, err := Decode(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 2000 || got.Height != 2000 {
		t.Fatalf("got %+v", got)
	}
}
