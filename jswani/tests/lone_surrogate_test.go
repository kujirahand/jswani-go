package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// WTF-8 encoding of U+D800 (a lone high surrogate) as raw Go string bytes.
// A Go string cannot hold a lone surrogate in valid UTF-8; the engine uses
// the WTF-8 encoding (ED A0 80) at the Go boundary so that lone surrogates
// survive a JS -> Go -> JS round trip (issue #201).
const wtf8D800 = "\xed\xa0\x80"
const wtf8DC00 = "\xed\xb0\x80"

// runCharCodes evaluates expr (a JS string expression) and returns the
// charCodeAt() of every code unit, comma-separated in hex.
func runCharCodes(t *testing.T, r *jswani.Runtime, expr string) string {
	t.Helper()
	v, err := r.RunString(`(()=>{ const s = ` + expr + `; const out=[]; for (let i=0;i<s.length;i++) out.push(s.charCodeAt(i).toString(16)); return out.join(","); })()`)
	if err != nil {
		t.Fatalf("eval %s: %v", expr, err)
	}
	return v.String()
}

func TestLoneSurrogateInEngine(t *testing.T) {
	// These already worked before the fix (the internal representation is
	// UTF-16 based); they guard against regressions of the boundary change.
	r := jswani.New()
	cases := []struct{ expr, want string }{
		{`"\uD800"`, "d800"},
		{`"\uDC00"`, "dc00"},
		{`String.fromCharCode(0xD800)`, "d800"},
		{`"a\uD800b"`, "61,d800,62"},
		{`"\uD83D\uDE00"`, "d83d,de00"}, // valid pair stays a pair
	}
	for _, c := range cases {
		if got := runCharCodes(t, r, c.expr); got != c.want {
			t.Errorf("%s: got %s, want %s", c.expr, got, c.want)
		}
	}
}

func TestLoneSurrogateExportIsWTF8(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`"\uD800"`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != wtf8D800 {
		t.Errorf("String() = %q (bytes % x), want WTF-8 %q", got, []byte(got), wtf8D800)
	}
	if got := v.Export(); got != interface{}(wtf8D800) {
		t.Errorf("Export() = %q, want WTF-8 %q", got, wtf8D800)
	}
	// A valid surrogate pair still exports as ordinary UTF-8.
	v, err = r.RunString(`"\uD83D\uDE00"`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "\U0001F600"; got != want {
		t.Errorf("pair String() = %q, want %q", got, want)
	}
	// A real U+FFFD in JS still exports as U+FFFD, distinct from a surrogate.
	v, err = r.RunString(`"\uFFFD"`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "�"; got != want {
		t.Errorf("FFFD String() = %q, want %q", got, want)
	}
}

func TestLoneSurrogateGoRoundTrip(t *testing.T) {
	r := jswani.New()
	// Embedder pattern (e.g. a DOM implementation): take the string out to
	// Go, store it, hand it back. The surrogate must survive.
	v, err := r.RunString(`"x\uD800y\uDC00z"`)
	if err != nil {
		t.Fatal(err)
	}
	stored := v.String()
	want := "x" + wtf8D800 + "y" + wtf8DC00 + "z"
	if stored != want {
		t.Fatalf("stored = %q (bytes % x), want %q", stored, []byte(stored), want)
	}
	r.Set("stored", stored)
	if got := runCharCodes(t, r, `stored`); got != "78,d800,79,dc00,7a" {
		t.Errorf("round trip char codes = %s, want 78,d800,79,dc00,7a", got)
	}
	// Short strings (<= 16 bytes) go through a different ToValue path;
	// exercise it too.
	r.Set("short", wtf8D800)
	if got := runCharCodes(t, r, `short`); got != "d800" {
		t.Errorf("short round trip = %s, want d800", got)
	}
	// Long imported strings are scanned lazily; charCodeAt/iteration must
	// also see the surrogate, not U+FFFD.
	long := "aaaaaaaaaaaaaaaaa" + wtf8D800 // 20 bytes > 16
	r.Set("long", long)
	if got := runCharCodes(t, r, `long`); got != "61,61,61,61,61,61,61,61,61,61,61,61,61,61,61,61,61,d800" {
		t.Errorf("long round trip = %s", got)
	}
	if got := runCharCodes(t, r, `[...long].join("")`); got != "61,61,61,61,61,61,61,61,61,61,61,61,61,61,61,61,61,d800" {
		t.Errorf("long iteration = %s", got)
	}
}

func TestLoneSurrogateJSONParse(t *testing.T) {
	r := jswani.New()
	if got := runCharCodes(t, r, `JSON.parse('"\\ud800"')`); got != "d800" {
		t.Errorf("JSON.parse lone high surrogate = %s, want d800", got)
	}
	if got := runCharCodes(t, r, `JSON.parse('"\\udc00"')`); got != "dc00" {
		t.Errorf("JSON.parse lone low surrogate = %s, want dc00", got)
	}
	if got := runCharCodes(t, r, `JSON.parse('"\\ud83d\\ude00"')`); got != "d83d,de00" {
		t.Errorf("JSON.parse pair = %s, want d83d,de00", got)
	}
	if got := runCharCodes(t, r, `JSON.parse('"a\\ud800b"')`); got != "61,d800,62" {
		t.Errorf("JSON.parse embedded = %s, want 61,d800,62", got)
	}
	// Two adjacent escapes that do not form a pair stay two lone surrogates.
	if got := runCharCodes(t, r, `JSON.parse('"\\ud800\\ud800"')`); got != "d800,d800" {
		t.Errorf("JSON.parse two highs = %s, want d800,d800", got)
	}
	// Object keys go through the same scanner.
	v, err := r.RunString(`Object.keys(JSON.parse('{"\\ud800": 1}'))[0]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != wtf8D800 {
		t.Errorf("JSON key export = %q, want WTF-8 %q", got, wtf8D800)
	}
}

func TestLoneSurrogateStringFromUTF16Export(t *testing.T) {
	// StringFromUTF16 could already create such strings; exporting them to
	// Go and back must now be lossless as well.
	r := jswani.New()
	s := jswani.StringFromUTF16([]uint16{'a', 0xD800, 'b'})
	r.Set("s16", s)
	if got := runCharCodes(t, r, `s16`); got != "61,d800,62" {
		t.Fatalf("StringFromUTF16 in engine = %s, want 61,d800,62", got)
	}
	exported := s.String()
	if exported != "a"+wtf8D800+"b" {
		t.Fatalf("StringFromUTF16 export = %q, want WTF-8 form", exported)
	}
	r.Set("back", exported)
	if got := runCharCodes(t, r, `back`); got != "61,d800,62" {
		t.Errorf("StringFromUTF16 round trip = %s, want 61,d800,62", got)
	}
}

func TestOrdinaryStringsUnaffectedByWTF8(t *testing.T) {
	r := jswani.New()
	// U+D000..U+D7FF (e.g. Hangul syllables) are valid UTF-8 starting with
	// 0xED too; they must not be mistaken for WTF-8 surrogate encodings.
	r.Set("hangul", "한글")
	if got := runCharCodes(t, r, `hangul`); got != "d55c,ae00" {
		t.Errorf("hangul = %s, want d55c,ae00", got)
	}
	v, err := r.RunString(`"한"`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "한" {
		t.Errorf("hangul export = %q, want 한글 char", got)
	}
	// Genuinely invalid UTF-8 bytes still decode to U+FFFD as before.
	r.Set("bad", "a\xffb")
	if got := runCharCodes(t, r, `bad`); got != "61,fffd,62" {
		t.Errorf("invalid byte = %s, want 61,fffd,62", got)
	}
}
