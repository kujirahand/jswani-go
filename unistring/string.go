// Package unistring contains an implementation of a hybrid ASCII/UTF-16 string.
// For ASCII strings the underlying representation is equivalent to a normal Go string.
// For unicode strings the underlying representation is UTF-16 as []uint16 with 0th element set to 0xFEFF.
// unicode.String allows representing malformed UTF-16 values (e.g. stand-alone parts of surrogate pairs)
// which cannot be represented in UTF-8.
// At the same time it is possible to use unicode.String as property keys just as efficiently as simple strings,
// (the leading 0xFEFF ensures there is no clash with ASCII string), and it is possible to convert it
// to valueString without extra allocations.
package unistring

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

const (
	BOM = 0xFEFF
)

type String string

// WTF-8 (https://wtf-8.spec.whatwg.org/) is used at the Go string boundary
// to carry lone UTF-16 surrogates, which have no valid UTF-8 encoding.
// A lone surrogate U+D800..U+DFFF is encoded as the three bytes
// 0xED 0xA0..0xBF 0x80..0xBF (the UTF-8-shaped encoding of the code point,
// which RFC 3629 forbids for real scalar values). Encoding on the way out
// (DecodeWTF8) and decoding on the way in (Scan) makes a JS -> Go -> JS
// round trip lossless (issue #201). Valid surrogate pairs are always
// encoded as ordinary UTF-8, and ordinary UTF-8 input (including the
// 0xED-led encodings of U+D000..U+D7FF) is never mistaken for WTF-8.

// AppendWTF8 appends the WTF-8 encoding of the lone surrogate u
// (U+D800..U+DFFF) to dst.
func AppendWTF8(dst []byte, u uint16) []byte {
	return append(dst, 0xED, 0x80|(byte(u>>6)&0x3F), 0x80|(byte(u)&0x3F))
}

// WTF8SurrogateAt reports whether s[i:] starts with a WTF-8 encoding of a
// lone surrogate and, if so, returns that code unit.
func WTF8SurrogateAt(s string, i int) (uint16, bool) {
	if i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
		return 0xD800 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F), true
	}
	return 0, false
}

// DecodeWTF8 converts UTF-16 code units to a Go string. Valid surrogate
// pairs and all other code points are encoded as ordinary UTF-8; lone
// surrogates are encoded as WTF-8 (see AppendWTF8) instead of being
// replaced with U+FFFD the way utf16.Decode does.
func DecodeWTF8(b []uint16) string {
	// Fast path: no lone surrogates, behave exactly like utf16.Decode.
	lone := false
	for i := 0; i < len(b); i++ {
		if c := b[i]; c >= 0xD800 && c <= 0xDFFF {
			if c <= 0xDBFF && i+1 < len(b) && b[i+1] >= 0xDC00 && b[i+1] <= 0xDFFF {
				i++
				continue
			}
			lone = true
			break
		}
	}
	if !lone {
		return string(utf16.Decode(b))
	}
	var sb strings.Builder
	sb.Grow(len(b) + 2)
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c >= 0xD800 && c <= 0xDBFF && i+1 < len(b) && b[i+1] >= 0xDC00 && b[i+1] <= 0xDFFF:
			sb.WriteRune(utf16.DecodeRune(rune(c), rune(b[i+1])))
			i++
		case c >= 0xD800 && c <= 0xDFFF:
			sb.Write(AppendWTF8(nil, c))
		default:
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

// Scan checks if the string contains any unicode characters. If it does, converts to an array suitable for creating
// a String using FromUtf16, otherwise returns nil.
func Scan(s string) []uint16 {
	if strings.IndexByte(s, 0xED) >= 0 {
		// 0xED may introduce a WTF-8 encoded lone surrogate; take the
		// WTF-8-aware path. Strings without 0xED (the overwhelming
		// majority) keep the original implementation below.
		if buf := scanWTF8(s); buf != nil {
			return buf
		}
	}
	utf16Size := 0
	for ; utf16Size < len(s); utf16Size++ {
		if s[utf16Size] >= utf8.RuneSelf {
			goto unicode
		}
	}
	return nil
unicode:
	for _, chr := range s[utf16Size:] {
		utf16Size++
		if chr > 0xFFFF {
			utf16Size++
		}
	}

	buf := make([]uint16, utf16Size+1)
	buf[0] = BOM
	c := 1
	for _, chr := range s {
		if chr <= 0xFFFF {
			buf[c] = uint16(chr)
		} else {
			first, second := utf16.EncodeRune(chr)
			buf[c] = uint16(first)
			c++
			buf[c] = uint16(second)
		}
		c++
	}

	return buf
}

// scanWTF8 is the WTF-8-aware variant of Scan, taken when the string
// contains a 0xED byte. WTF-8 sequences decode to their lone surrogate
// code unit; everything else (including genuinely invalid bytes, which
// decode to U+FFFD) behaves exactly like Scan.
func scanWTF8(s string) []uint16 {
	buf := make([]uint16, 0, len(s)+1)
	buf = append(buf, BOM)
	for i := 0; i < len(s); {
		if s[i] == 0xED {
			if u, ok := WTF8SurrogateAt(s, i); ok {
				buf = append(buf, u)
				i += 3
				continue
			}
		}
		chr, size := utf8.DecodeRuneInString(s[i:])
		if chr > 0xFFFF {
			first, second := utf16.EncodeRune(chr)
			buf = append(buf, uint16(first), uint16(second))
		} else {
			buf = append(buf, uint16(chr))
		}
		i += size
	}
	if len(buf) == 1 {
		return nil
	}
	return buf
}

func NewFromString(s string) String {
	if buf := Scan(s); buf != nil {
		return FromUtf16(buf)
	}
	return String(s)
}

func NewFromRunes(s []rune) String {
	ascii := true
	size := 0
	for _, c := range s {
		if c >= utf8.RuneSelf {
			ascii = false
			if c > 0xFFFF {
				size++
			}
		}
		size++
	}
	if ascii {
		return String(s)
	}
	b := make([]uint16, size+1)
	b[0] = BOM
	i := 1
	for _, c := range s {
		if c <= 0xFFFF {
			b[i] = uint16(c)
		} else {
			first, second := utf16.EncodeRune(c)
			b[i] = uint16(first)
			i++
			b[i] = uint16(second)
		}
		i++
	}
	return FromUtf16(b)
}

func FromUtf16(b []uint16) String {
	return String(unsafe.String((*byte)(unsafe.Pointer(&b[0])), len(b)*2))
}

func (s String) String() string {
	if b := s.AsUtf16(); b != nil {
		return DecodeWTF8(b[1:])
	}

	return string(s)
}

func (s String) AsUtf16() []uint16 {
	if len(s) < 4 || len(s)&1 != 0 {
		return nil
	}

	a := unsafe.Slice((*uint16)(unsafe.Pointer(unsafe.StringData(string(s)))), len(s)/2)

	if a[0] == BOM {
		return a
	}

	return nil
}
