// Package imgsize reads image dimensions from file headers without decoding
// pixel data. It understands PNG, JPEG, GIF, WebP (lossy, lossless and
// extended) and ICO, and recognises SVG and AVIF without measuring them.
//
// Decode consumes only as many bytes as it needs, so callers can stream a
// large image and stop early once the dimensions are known.
package imgsize

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Format names an image container format.
type Format string

// Formats recognised by Decode.
const (
	Unknown Format = ""
	PNG     Format = "png"
	JPEG    Format = "jpeg"
	GIF     Format = "gif"
	WebP    Format = "webp"
	ICO     Format = "ico"
	SVG     Format = "svg"
	AVIF    Format = "avif"
)

// Info describes an image. Width and Height are zero when the format is
// recognised but not measured (SVG, AVIF).
type Info struct {
	Format Format `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Measured reports whether the dimensions are known.
func (i Info) Measured() bool { return i.Width > 0 && i.Height > 0 }

var (
	// ErrUnknownFormat is returned when the header matches no known format.
	ErrUnknownFormat = errors.New("imgsize: unknown image format")
	// ErrCorrupt is returned when a known header is malformed or truncated.
	ErrCorrupt = errors.New("imgsize: corrupt or truncated header")
)

// sniffLen is how many leading bytes are inspected to pick a format. It is
// large enough to see past an XML prolog or comment before an <svg> tag.
const sniffLen = 512

// Decode reads an image header from r and returns its format and size.
func Decode(r io.Reader) (Info, error) {
	br, ok := r.(*bufio.Reader)
	if !ok || br.Size() < sniffLen {
		br = bufio.NewReaderSize(r, sniffLen)
	}
	head, err := br.Peek(sniffLen)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return Info{}, err
	}
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return decodePNG(br)
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return decodeGIF(br)
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8}):
		return decodeJPEG(br)
	case len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return decodeWebP(br)
	case bytes.HasPrefix(head, []byte{0, 0, 1, 0}):
		return decodeICO(br)
	case len(head) >= 12 && string(head[4:8]) == "ftyp" && (string(head[8:12]) == "avif" || string(head[8:12]) == "avis"):
		return Info{Format: AVIF}, nil
	case looksLikeSVG(head):
		return Info{Format: SVG}, nil
	}
	return Info{}, ErrUnknownFormat
}

func readFull(r io.Reader, n int) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	return buf, nil
}

func decodePNG(r io.Reader) (Info, error) {
	// 8-byte signature, then the IHDR chunk: length(4) type(4) width(4) height(4).
	b, err := readFull(r, 24)
	if err != nil {
		return Info{}, err
	}
	if string(b[12:16]) != "IHDR" {
		return Info{}, fmt.Errorf("%w: png: first chunk is not IHDR", ErrCorrupt)
	}
	return Info{
		Format: PNG,
		Width:  int(binary.BigEndian.Uint32(b[16:20])),
		Height: int(binary.BigEndian.Uint32(b[20:24])),
	}, nil
}

func decodeGIF(r io.Reader) (Info, error) {
	b, err := readFull(r, 10)
	if err != nil {
		return Info{}, err
	}
	return Info{
		Format: GIF,
		Width:  int(binary.LittleEndian.Uint16(b[6:8])),
		Height: int(binary.LittleEndian.Uint16(b[8:10])),
	}, nil
}

// isSOF reports whether a JPEG marker is a start-of-frame marker, which
// carries the image dimensions. C4 (DHT), C8 (JPG) and CC (DAC) share the
// range but are not frames.
func isSOF(m byte) bool {
	return m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC
}

func decodeJPEG(br *bufio.Reader) (Info, error) {
	if _, err := readFull(br, 2); err != nil { // SOI
		return Info{}, err
	}
	for {
		// Markers are 0xFF followed by a code; any number of 0xFF fill bytes
		// may precede the code.
		b, err := br.ReadByte()
		if err != nil {
			return Info{}, fmt.Errorf("%w: jpeg: %v", ErrCorrupt, err)
		}
		if b != 0xFF {
			return Info{}, fmt.Errorf("%w: jpeg: expected marker, got 0x%02x", ErrCorrupt, b)
		}
		m := byte(0xFF)
		for m == 0xFF {
			if m, err = br.ReadByte(); err != nil {
				return Info{}, fmt.Errorf("%w: jpeg: %v", ErrCorrupt, err)
			}
		}
		switch {
		case m == 0x01 || (m >= 0xD0 && m <= 0xD8):
			continue // standalone markers carry no length
		case m == 0xD9 || m == 0xDA:
			return Info{}, fmt.Errorf("%w: jpeg: no frame header before scan data", ErrCorrupt)
		}
		lb, err := readFull(br, 2)
		if err != nil {
			return Info{}, err
		}
		segLen := int(binary.BigEndian.Uint16(lb))
		if segLen < 2 {
			return Info{}, fmt.Errorf("%w: jpeg: bad segment length", ErrCorrupt)
		}
		if isSOF(m) {
			f, err := readFull(br, 5) // precision(1) height(2) width(2)
			if err != nil {
				return Info{}, err
			}
			return Info{
				Format: JPEG,
				Height: int(binary.BigEndian.Uint16(f[1:3])),
				Width:  int(binary.BigEndian.Uint16(f[3:5])),
			}, nil
		}
		if _, err := br.Discard(segLen - 2); err != nil {
			return Info{}, fmt.Errorf("%w: jpeg: %v", ErrCorrupt, err)
		}
	}
}

func decodeWebP(r io.Reader) (Info, error) {
	// RIFF header(12) + chunk fourcc(4) + chunk size(4) + 10 bytes of payload
	// covers every variant below.
	b, err := readFull(r, 30)
	if err != nil {
		return Info{}, err
	}
	p := b[20:]
	switch string(b[12:16]) {
	case "VP8 ": // lossy: 3-byte frame tag, start code 9d 01 2a, then 14-bit sizes
		if p[3] != 0x9d || p[4] != 0x01 || p[5] != 0x2a {
			return Info{}, fmt.Errorf("%w: webp: bad VP8 start code", ErrCorrupt)
		}
		return Info{
			Format: WebP,
			Width:  int(binary.LittleEndian.Uint16(p[6:8]) & 0x3fff),
			Height: int(binary.LittleEndian.Uint16(p[8:10]) & 0x3fff),
		}, nil
	case "VP8L": // lossless: signature 0x2f, then width-1 and height-1 as 14-bit fields
		if p[0] != 0x2f {
			return Info{}, fmt.Errorf("%w: webp: bad VP8L signature", ErrCorrupt)
		}
		bits := binary.LittleEndian.Uint32(p[1:5])
		return Info{
			Format: WebP,
			Width:  int(bits&0x3fff) + 1,
			Height: int((bits>>14)&0x3fff) + 1,
		}, nil
	case "VP8X": // extended: flags(4), canvas width-1 (24 bit), canvas height-1 (24 bit)
		return Info{
			Format: WebP,
			Width:  int(uint32(p[4])|uint32(p[5])<<8|uint32(p[6])<<16) + 1,
			Height: int(uint32(p[7])|uint32(p[8])<<8|uint32(p[9])<<16) + 1,
		}, nil
	}
	return Info{}, fmt.Errorf("%w: webp: unknown chunk %q", ErrCorrupt, b[12:16])
}

func decodeICO(r io.Reader) (Info, error) {
	h, err := readFull(r, 6)
	if err != nil {
		return Info{}, err
	}
	n := int(binary.LittleEndian.Uint16(h[4:6]))
	if n == 0 {
		return Info{}, fmt.Errorf("%w: ico: no images", ErrCorrupt)
	}
	info := Info{Format: ICO}
	// Report the largest entry; a width or height byte of 0 means 256.
	for i := 0; i < n; i++ {
		e, err := readFull(r, 16)
		if err != nil {
			return Info{}, err
		}
		w, h := int(e[0]), int(e[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		if w*h > info.Width*info.Height {
			info.Width, info.Height = w, h
		}
	}
	return info, nil
}

func looksLikeSVG(head []byte) bool {
	t := bytes.TrimLeft(head, "\xef\xbb\xbf \t\r\n")
	if !bytes.HasPrefix(t, []byte("<")) {
		return false
	}
	return bytes.Contains(bytes.ToLower(t), []byte("<svg"))
}
