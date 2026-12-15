package proof

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Apps cut text by rendered width, not by characters, so a count of letters
// gets "Will it fit" and "WILL IT FIT" equally wrong. This file estimates the
// width instead, using the advance widths of Helvetica, in thousandths of the
// font size. System interface fonts run slightly wider; slack covers that.
const slack = 1.05

// helvetica holds advance widths for U+0020 to U+007E.
var helvetica = [...]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278, // space to /
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556, // 0 to ?
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778, // @ to O
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556, // P to _
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556, // ` to o
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584, // p to ~
}

// wide marks scripts and symbols drawn about one em across.
var wide = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x1100, Hi: 0x115f, Stride: 1},
		{Lo: 0x2600, Hi: 0x27bf, Stride: 1},
		{Lo: 0x2e80, Hi: 0xa4cf, Stride: 1},
		{Lo: 0xac00, Hi: 0xd7a3, Stride: 1},
		{Lo: 0xf900, Hi: 0xfaff, Stride: 1},
		{Lo: 0xfe30, Hi: 0xfe6f, Stride: 1},
		{Lo: 0xff00, Hi: 0xff60, Stride: 1},
	},
	R32: []unicode.Range32{{Lo: 0x1f000, Hi: 0x1ffff, Stride: 1}, {Lo: 0x20000, Hi: 0x3fffd, Stride: 1}},
}

// joins reports whether r attaches to the character before it, so a cut must
// not fall between them.
func joins(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me) || r == 0x200d || (r >= 0xfe00 && r <= 0xfe0f) || (r >= 0x1f3fb && r <= 0x1f3ff)
}

func runeWidth(r rune) int {
	switch {
	case r >= ' ' && int(r-' ') < len(helvetica):
		return helvetica[r-' ']
	case joins(r) || unicode.IsControl(r):
		return 0
	case r == '…' || r == '—' || unicode.Is(wide, r):
		return 1000
	}
	return 570
}

// face is the type a block of text is set in.
type face struct {
	px   float64
	bold bool
}

func (f face) width(s string) float64 {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	w := float64(n) / 1000 * f.px * slack
	if f.bold {
		w *= 1.06
	}
	return w
}

// fit returns as much of s as fits in the given number of lines of a box, and
// whether anything was dropped. Dropped text is replaced by an ellipsis.
func (f face) fit(s string, box float64, lines int) (string, bool) {
	s = clip(strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " "), 2000)
	if lines <= 0 || s == "" {
		return "", false
	}
	if f.lines(s, box) <= lines {
		return s, false
	}
	// Find the longest prefix that still fits with an ellipsis. The line
	// count never falls as text grows, so a binary search is safe.
	ends := make([]int, 0, len(s))
	for i, r := range s {
		if i > 0 && !joins(r) && !strings.HasSuffix(s[:i], "‍") {
			ends = append(ends, i)
		}
	}
	lo, hi := 0, len(ends)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if f.lines(trimEnd(s[:ends[mid-1]])+"…", box) <= lines {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return "…", true
	}
	cut := s[:ends[lo-1]]
	// Prefer to stop at a word boundary when one is close.
	if s[len(cut)] != ' ' {
		if i := strings.LastIndexByte(cut, ' '); i > len(cut)*3/4 {
			cut = cut[:i]
		}
	}
	return trimEnd(cut) + "…", true
}

// clip keeps at most n runes. Page text can be megabytes long and no card
// shows more than a few hundred characters. The result is also cleaned.
func clip(s string, n int) string {
	for i := range s {
		if n == 0 {
			return clean(s[:i]) + "…"
		}
		n--
	}
	return clean(s)
}

func trimEnd(s string) string { return strings.TrimRight(s, " ,.;:-–—") }

// lines counts the lines s takes when wrapped greedily, as a browser does:
// at spaces, between wide characters, and inside a word only when the word
// alone is wider than the box.
func (f face) lines(s string, box float64) int {
	n, x := 1, 0.0
	space := f.width(" ")
	for i, word := range strings.Split(s, " ") {
		if i > 0 {
			x += space
		}
		for _, part := range chunks(word) {
			w := f.width(part)
			if x > 0 && x+w > box {
				n, x = n+1, 0
			}
			for w > box { // a single unbreakable run longer than a line
				n, w = n+1, w-box
			}
			x += w
		}
	}
	return n
}

// chunks splits a word where a line may break without a space.
func chunks(word string) []string {
	var out []string
	start := 0
	for i, r := range word {
		if i > start && unicode.Is(wide, r) {
			out, start = append(out, word[start:i]), i
		}
		if n := i + utf8.RuneLen(r); unicode.Is(wide, r) && n < len(word) {
			if next, _ := utf8.DecodeRuneInString(word[n:]); !joins(next) {
				out, start = append(out, word[start:n]), n
			}
		}
	}
	return append(out, word[start:])
}
