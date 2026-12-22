[日本語版はこちら](lone-surrogate-wtf8-201-ja.md)

# Lone surrogates at the Go boundary: WTF-8 round trip (Issue #201)

## Problem

ECMAScript strings are sequences of UTF-16 code units and may contain
lone surrogates (e.g. `"\uD800"`). Inside the engine this already worked:
the internal representation is UTF-16 based, and every in-engine operation
(length, charCodeAt, concatenation, case conversion, property keys,
JSON.stringify, ...) preserved lone surrogates.

The loss was at the Go boundary, in three places:

1. **Export (JS -> Go).** `unicodeString.String()` used `utf16.Decode`,
   which replaces lone surrogates with U+FFFD. `Value.String()` and
   `Value.Export()` therefore destroyed them.
2. **Import (Go -> JS).** `unistring.Scan` decoded Go strings rune by
   rune; the WTF-8 byte sequences produced by (1) — had they existed —
   and any other invalid bytes became U+FFFD, so nothing could round-trip.
3. **JSON.parse.** The hand-written scanner turned a `\uXXXX` escape
   naming a lone surrogate into U+FFFD.

Impact measured downstream: 10 WPT dom/nodes subtests in asagao-browser
(CharacterData-surrogates 8, querySelector-escapes 2) failed on this alone
(asagao-browser issue #866).

## Design: symmetric WTF-8 at the boundary

[WTF-8](https://wtf-8.spec.whatwg.org/) encodes a lone surrogate
U+D800..U+DFFF as the three bytes `ED A0..BF 80..BF` — the UTF-8-shaped
encoding of the code point, which RFC 3629 forbids for real scalar values,
so it can never collide with valid UTF-8 output.

- Export: `unistring.DecodeWTF8` converts UTF-16 units to a Go string.
  Valid surrogate pairs and all other code points use ordinary UTF-8;
  only lone surrogates use WTF-8. `unicodeString.String()` and
  `unistring.String.String()` both go through it.
- Import: `unistring.Scan` recognises WTF-8 sequences and restores the
  original code unit. The unscanned `importedString` reader
  (`stringUtf16Reader`) does the same for iteration before a scan.
- JSON.parse: the scanner appends the WTF-8 encoding of a lone surrogate
  instead of U+FFFD; the buffer becomes a `String` via `unistring.Scan`,
  which restores the unit. JSON.stringify already escaped lone surrogates
  as `\ud800`, so parse/stringify now round-trip.

The guarantee is: **JS -> Go -> JS is lossless.** The converse direction
may normalise: a Go string holding a valid pair in CESU-8/WTF-8 form
(two 3-byte sequences) imports as the pair and re-exports as ordinary
UTF-8.

### Performance

Ordinary strings must not pay for this.

- `Scan` takes the WTF-8-aware path only when the string contains a
  `0xED` byte (`strings.IndexByte`, a memchr); all other strings run the
  original implementation unchanged. `0xED` is also the lead byte of
  U+D000..U+D7FF (e.g. Hangul), which the aware path decodes as ordinary
  UTF-8 — it only treats `ED A0..BF 80..BF` as WTF-8.
- `DecodeWTF8` first scans for lone surrogates; if there are none it
  delegates to `utf16.Decode` exactly as before.
- Spot benchmarks before/after (ns/op): BenchmarkToUTF8String
  4.44 -> 4.56, BenchmarkJSONStringify 5324 -> 5353, BenchmarkToString1/2
  unchanged within noise.

## Deliberate divergences and limits

- `Value.String()` / `Export()` of a string containing lone surrogates
  now return WTF-8 bytes, which are not valid UTF-8. Code that prints or
  stores them as text will see the raw bytes; code that hands them back
  to the engine (the embedder storage pattern this fixes) gets the exact
  original string.
- The legacy JSON fallback (encoding/json) still replaces lone
  surrogates with U+FFFD. It only runs for documents the scanner rejects,
  which valid documents with lone surrogates are not.
  `TestJSONScannerDifferential` therefore only requires
  acceptance-agreement for documents containing surrogate escapes, and
  `TestJSONScannerSafetyNet` pins the new values.
- JS source text is still expected to be valid UTF-8; escapes such as
  `"\uD800"` in source were and are handled by the parser directly.

## Downstream note (asagao-browser)

With this engine fix alone, the 10 WPT subtests still fail: asagao's own
CharacterData code slices text with `string(utf16.Decode(...))` in
`internal/scripting/dom_jswani.go`, which replaces lone units on the
asagao side. The primitives exported here (`unistring.DecodeWTF8`,
`unistring.AppendWTF8`, `unistring.WTF8SurrogateAt`, and the WTF-8-aware
`unistring.Scan`) are what asagao needs to make its side lossless too.

## Tests

- `jswani/tests/lone_surrogate_test.go`: in-engine preservation, WTF-8
  export, Go round trips (short/long imported strings, iteration),
  JSON.parse of lone surrogates and keys, `StringFromUTF16` round trip,
  and non-regression for Hangul and invalid bytes.
- `unistring/string_test.go`: `TestWTF8RoundTrip`.
- Full `go test ./...` passes. Test262 subsets built-ins/String (1249
  subtests), built-ins/JSON (167), StringIteratorPrototype, and
  language/literals/string pass identically to pristine main.
- Mutation testing: changing the WTF-8 lead byte (0xED -> 0xEE) and
  narrowing the second-byte range (0xA0 -> 0xB0) each made the new tests
  fail; both were reverted from backup copies and the tests pass again.
