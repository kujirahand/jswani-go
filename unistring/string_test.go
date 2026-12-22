package unistring

import "testing"

func TestString_AsUtf16(t *testing.T) {
	const str = "más"
	s := NewFromString(str)

	if b := s.AsUtf16(); len(b) != 4 || b[0] != BOM {
		t.Fatal(b)
	}

	if s.String() != str {
		t.Fatal(s)
	}
}

func TestWTF8RoundTrip(t *testing.T) {
	// A lone surrogate encodes as WTF-8 and scans back to the same unit.
	const wtf8 = "a\xed\xa0\x80b\xed\xb0\x80" // a, U+D800, b, U+DC00 in WTF-8
	b := Scan(wtf8)
	if b == nil {
		t.Fatal("Scan returned nil")
	}
	units := b[1:]
	want := []uint16{'a', 0xD800, 'b', 0xDC00}
	if len(units) != len(want) {
		t.Fatalf("units = %v, want %v", units, want)
	}
	for i := range want {
		if units[i] != want[i] {
			t.Fatalf("units = %v, want %v", units, want)
		}
	}
	if got := DecodeWTF8(units); got != wtf8 {
		t.Fatalf("DecodeWTF8 = %q, want %q", got, wtf8)
	}
	// Through the String type as well.
	if got := FromUtf16(b).String(); got != wtf8 {
		t.Fatalf("String() = %q, want %q", got, wtf8)
	}
	// A valid pair is ordinary UTF-8, not WTF-8.
	if got := DecodeWTF8([]uint16{0xD83D, 0xDE00}); got != "\U0001F600" {
		t.Fatalf("pair DecodeWTF8 = %q", got)
	}
	// 0xED-led UTF-8 for U+D000..U+D7FF is not WTF-8.
	const hangul = "한"
	if b := Scan(hangul); b == nil || len(b) != 2 || b[1] != 0xD55C {
		t.Fatalf("hangul Scan = %v", b)
	}
}
