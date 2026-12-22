package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// errCategory is a version-independent classification of a JSON.parse
// SyntaxError message.
type errCategory string

const (
	catEOF            errCategory = "eof"             // input ended too early
	catInvalidChar    errCategory = "invalid-char"    // unexpected character outside strings and literals
	catInvalidLiteral errCategory = "invalid-literal" // bad character inside true/false/null
	catInvalidString  errCategory = "invalid-string"  // raw control character inside a string
	catInvalidEscape  errCategory = "invalid-escape"  // malformed escape sequence in a string
	catTrailing       errCategory = "trailing"        // extra content after the top-level value
	catOverflow       errCategory = "overflow"        // number outside the float64 range
)

// classifyJSONError maps an error message to a category. The rules are
// ordered and the first match wins; the order matters because, for
// example, newer Go versions end escape messages with "in string", which
// would otherwise be taken for a raw-character error.
func classifyJSONError(msg string) (errCategory, bool) {
	switch {
	case msg == "unexpected EOF" || strings.HasPrefix(msg, "Unexpected end of JSON input"):
		return catEOF, true
	case strings.HasPrefix(msg, "Unexpected token at the end"):
		return catTrailing, true
	case strings.Contains(msg, "cannot unmarshal number"):
		return catOverflow, true
	case strings.Contains(msg, "invalid escape sequence"),
		strings.Contains(msg, "in string escape code"),
		strings.Contains(msg, "hexadecimal character escape"):
		return catInvalidEscape, true
	case strings.Contains(msg, "in literal "):
		return catInvalidLiteral, true
	case strings.Contains(msg, "missing value"):
		// Newer Go versions report {"a":} this way; older ones give a
		// generic invalid-character message for the same input.
		return catInvalidChar, true
	case strings.HasPrefix(msg, "invalid character") &&
		(strings.Contains(msg, "in string literal") || strings.HasSuffix(msg, "in string")):
		return catInvalidString, true
	case strings.HasPrefix(msg, "invalid character"):
		return catInvalidChar, true
	}
	return "", false
}

// jsonCase is one table entry. Accepted inputs set want to the exact
// "OK|<typeof>|<JSON.stringify(result)>" string; rejected inputs leave
// want empty and set cat to the expected error category.
type jsonCase struct {
	name, input, want string
	cat               errCategory
}

func accept(name, input, want string) jsonCase {
	return jsonCase{name: name, input: input, want: want}
}

func reject(name, input string, cat errCategory) jsonCase {
	return jsonCase{name: name, input: input, cat: cat}
}

// TestJSONScannerSafetyNet pins the observable behaviour of JSON.parse
// as implemented on top of encoding/json's Decoder.Token (the
// implementation before the hand-written scanner of issue #80):
// acceptance/rejection boundaries, resulting values, number handling
// (overflow, underflow, -0, precision) and string handling (escapes,
// surrogate pairs and lone surrogates). The scanner must reproduce every
// entry; inputs it cannot handle identically must be delegated to the
// legacy decoder path.
//
// Error messages, however, are produced by encoding/json (the legacy
// fallback) and their wording differs between Go versions: a raw newline
// in a string is reported "in string literal" by one release and "in
// string" by another, and bad escapes are described with different
// phrases. Rejected cases therefore pin the error category rather than
// the literal message. What is still verified for them: the error is a
// SyntaxError, its message is non-empty, and it classifies into the
// expected category.
//
// The harness returns "OK|<typeof>|<JSON.stringify(result)>" for
// accepted inputs, which is compared exactly, and
// "ERR|<error name>|<error message>" for rejected ones.
//
// One deliberate divergence from the legacy decoder: lone surrogates in
// strings are preserved (and re-escaped by JSON.stringify) instead of
// being replaced with U+FFFD the way encoding/json does. That is the
// ECMAScript behaviour and is required by issue #201; see the
// strLone*/strHigh*/strLow* entries below.
func TestJSONScannerSafetyNet(t *testing.T) {
	tests := []jsonCase{
		// --- accepted scalars and containers ---
		accept("numInt", `123`, "OK|number|123"),
		accept("numNegZero", `-0`, "OK|number|0"),
		accept("numFrac", `0.5e2`, "OK|number|50"),
		accept("numExpUpper", `1E2`, "OK|number|100"),
		accept("numZeroExp", `0e0`, "OK|number|0"),
		accept("numNegExpPlus", `-0.5e+2`, "OK|number|-50"),
		accept("numBigPrecision", `9007199254740993`, "OK|number|9007199254740992"),
		accept("numHugeDigits", `123456789012345678901234567890`, "OK|number|1.2345678901234568e+29"),
		accept("numDenormal", `5e-324`, "OK|number|5e-324"),
		accept("numUnderflowRounds", `2.5e-324`, "OK|number|5e-324"),
		accept("numUnderflowZero", `1e-999`, "OK|number|0"),
		accept("trueTrailingSpace", `true `, "OK|boolean|true"),
		accept("nullValue", `null`, "OK|object|null"),
		accept("emptyString", `""`, "OK|string|\"\""),
		accept("emptyArray", `[]`, "OK|object|[]"),
		accept("emptyObject", `{}`, "OK|object|{}"),
		accept("wsAround", " \r\n\t [ 1 , 2 ] ", "OK|object|[1,2]"),
		accept("dupKeys", `{"a":1,"a":2}`, "OK|object|{\"a\":2}"),
		accept("nestedEmpty", `[[[]]]`, "OK|object|[[[]]]"),
		accept("literalsArray", `[true,false,null]`, "OK|object|[true,false,null]"),

		// --- accepted strings ---
		accept("strEscapes", `"\b\f\n\r\t\\"`, "OK|string|\"\\b\\f\\n\\r\\t\\\\\""),
		accept("strSlash", `"\/"`, "OK|string|\"/\""),
		accept("strUnicodeEscape", `"caf\u00e9"`, "OK|string|\"café\""),
		accept("strCtrlEscapes", `"\u0000\u001f"`, "OK|string|\"\\u0000\\u001f\""),
		accept("strDelRaw", "\"a\x7fb\"", "OK|string|\"a\x7fb\""),
		accept("strLineSepRaw", "\"\u2028\"", "OK|string|\"\u2028\""),
		accept("strSurrogatePair", `"\ud83d\ude00"`, "OK|string|\"😀\""),
		accept("strSurrogatePairUpper", `"\uD83D\uDE00"`, "OK|string|\"😀\""),
		accept("strLoneHigh", `"a\ud800"`, "OK|string|\"a\\ud800\""),
		accept("strLoneLow", `"a\udc00"`, "OK|string|\"a\\udc00\""),
		accept("strHighHigh", `"\ud800\ud800"`, "OK|string|\"\\ud800\\ud800\""),
		accept("strLowHigh", `"\udc00\ud800"`, "OK|string|\"\\udc00\\ud800\""),
		accept("strHighThenA", `"\ud800\u0041"`, "OK|string|\"\\ud800A\""),
		accept("strHighThenEscapeN", `"\ud800\n"`, "OK|string|\"\\ud800\\n\""),
		accept("strHighThenText", `"\ud83d x"`, "OK|string|\"\\ud83d x\""),
		accept("strPairThenText", `"\uD83D\uDE00x"`, "OK|string|\"😀x\""),
		accept("strPairThenEscape", `"\uD83D\uDE00\n"`, "OK|string|\"😀\\n\""),
		accept("strPairMid", `"a\uD800\uDC00b"`, "OK|string|\"a𐀀b\""),
		accept("strPairThenU", `"\uD800\uDC00\u0041"`, "OK|string|\"𐀀A\""),
		accept("strPairBackslashEnd", `["\uD800\uDC00\\",0]`, "OK|object|[\"𐀀\\\\\",0]"),
		reject("strPairEscapedQuoteUnterm", `["\uD800\uDC00\",0]`, catEOF),

		// --- rejected: empty / truncated ---
		reject("empty", ``, catEOF),
		reject("onlySpace", ` `, catEOF),
		reject("onlyTabNl", "\t\n", catEOF),
		reject("openBrace", `{`, catEOF),
		reject("openBracket", `[`, catEOF),
		reject("unterminatedObj", `{"a":1`, catEOF),
		reject("unterminatedArrComma", `[1,`, catEOF),
		reject("deepUnterminated", `[[[]]`, catEOF),
		reject("litTrueTrunc", `tru`, catEOF),
		reject("litNullTrunc", `nul`, catEOF),
		reject("litFalseTrunc", `fals`, catEOF),
		reject("numDotTrunc", `1.`, catEOF),
		reject("numExpTrunc", `1e`, catEOF),
		reject("numExpSignTrunc", `1e+`, catEOF),
		reject("numMinusTrunc", `-`, catEOF),
		reject("strTrunc", `"abc`, catEOF),
		reject("strEscapeQuoteTrunc", `"abc\"`, catEOF),
		reject("strBackslashTrunc", `"abc\`, catEOF),

		// --- rejected: bad leading characters / literals ---
		reject("badX", `x`, catInvalidChar),
		reject("badPlus", `+1`, catInvalidChar),
		reject("badDot", `.5`, catInvalidChar),
		reject("badNaN", `NaN`, catInvalidChar),
		reject("badInfinity", `Infinity`, catInvalidChar),
		reject("badSingleQuote", `'a'`, catInvalidChar),
		reject("badCloseBrace", `}`, catInvalidChar),
		reject("badCloseBracket", `]`, catInvalidChar),
		reject("badBraceBracket", `{]`, catInvalidChar),
		reject("badBracketBrace", `[}`, catInvalidChar),
		reject("badDoubleMinus", `--1`, catInvalidChar),
		reject("badVT", "\v123", catInvalidChar),
		reject("badFF", "\f123", catInvalidChar),
		reject("badNBSP", "\u00a0123", catInvalidChar),
		reject("badObjBareKey", `{a:1}`, catInvalidChar),
		reject("badObjSingleQuoteKey", `{'a':1}`, catInvalidChar),
		reject("litTrueBadEnd", `[tru]`, catInvalidLiteral),
		reject("litNullBadEnd", `[nul]`, catInvalidLiteral),
		reject("litNullBadInObj", `{"a":nul}`, catInvalidLiteral),
		reject("litTrueBadInObj", `{"a":tru}`, catInvalidLiteral),
		reject("litNullSpace", `nul `, catInvalidLiteral),

		// --- rejected: structure ---
		reject("objKeyNoColon", `{"a"}`, catInvalidChar),
		reject("objKeyNum", `{"a" 1}`, catInvalidChar),
		reject("objMissingValue", `{"a":}`, catInvalidChar),
		reject("objTrailingComma", `{"a":1,}`, catInvalidChar),
		reject("objNoComma", `{"a":1 "b":2}`, catInvalidChar),
		reject("objSecondKeyNoValue", `{"a":1,"b"}`, catInvalidChar),
		reject("objLeadingComma", `{,}`, catInvalidChar),
		reject("objDoubleComma", `{"a":1,, "b":2}`, catInvalidChar),
		reject("objCommaThenClose", `{"a" : 1 , }`, catInvalidChar),
		reject("arrTrailingComma", `[1,]`, catInvalidChar),
		reject("arrLeadingComma", `[,1]`, catInvalidChar),
		reject("arrStringTrailingComma", `["a",]`, catInvalidChar),
		reject("arrNoComma", `[1 2]`, catInvalidChar),
		reject("arrTrueExtra", `[truee]`, catInvalidChar),
		reject("arrNullExtra", `[nullx]`, catInvalidChar),
		reject("arrLeadingZero", `[01]`, catInvalidChar),
		reject("objLeadingZero", `{"a":01}`, catInvalidChar),
		reject("objNullExtra", `{"a":nulll}`, catInvalidChar),
		reject("arrVT", "[1,\v2]", catInvalidChar),

		// --- rejected: trailing content after the top-level value ---
		reject("trailTrueX", `truex`, catTrailing),
		reject("trailNullL", `nulll`, catTrailing),
		reject("trailNumAbc", `123abc`, catTrailing),
		reject("trailNumNum", `123 456`, catTrailing),
		reject("trailLeadingZeroTop", `01`, catTrailing),
		reject("trailObjObj", `{"a":1} {}`, catTrailing),
		reject("trailObjX", `{"a":1} x`, catTrailing),
		reject("trailStrStr", `"a" "b"`, catTrailing),
		reject("trailTrueFalse", `true false`, catTrailing),
		reject("trailArrBracket", `[1,2]]`, catTrailing),
		reject("trailObjBrace", `{"a":1}}`, catTrailing),
		reject("trailNulByte", "123\x00456", catTrailing),

		// --- rejected: strings ---
		reject("strBadEscapeX", `"a\x"`, catInvalidEscape),
		reject("strBadEscapeQ", `"a\q"`, catInvalidEscape),
		reject("strBadEscapeShortU", `"a\u12"`, catInvalidEscape),
		reject("strBadEscapeU4", `"\u004"`, catInvalidEscape),
		reject("strBadEscapeHex", `"a\uZZZZ"`, catInvalidEscape),
		reject("strBadEscapeHexG", `"\u00g0"`, catInvalidEscape),
		reject("strRawNewline", "\"a\nb\"", catInvalidString),
		reject("strRawTab", "\"a\tb\"", catInvalidString),
		reject("strRawCR", "\"line1\rline2\"", catInvalidString),
		reject("strRawCtrl01", "\"\x01\"", catInvalidString),
		reject("strRawCtrl1f", "\"\x1f\"", catInvalidString),

		// --- rejected: number overflow (underflow is accepted, above) ---
		reject("numOverflow", `1e999`, catOverflow),
		reject("numOverflowArr", `[1e999]`, catOverflow),
		reject("numOverflowObj", `{"a":1e999}`, catOverflow),
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			r.Set("__inp", tc.input)
			out, err := r.RunString(`try { var p = JSON.parse(__inp); "OK|" + typeof p + "|" + JSON.stringify(p) } catch (e) { "ERR|" + e.name + "|" + e.message }`)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			got := out.String()
			if tc.cat == "" {
				if got != tc.want {
					t.Errorf("input %q:\n got %q\nwant %q", tc.input, got, tc.want)
				}
				return
			}
			parts := strings.SplitN(got, "|", 3)
			if len(parts) != 3 || parts[0] != "ERR" {
				t.Fatalf("input %q: expected a rejection, got %q", tc.input, got)
			}
			name, msg := parts[1], parts[2]
			if name != "SyntaxError" {
				t.Errorf("input %q: error name %q, want SyntaxError", tc.input, name)
			}
			if msg == "" {
				t.Errorf("input %q: empty error message", tc.input)
			}
			cat, ok := classifyJSONError(msg)
			if !ok {
				t.Errorf("input %q: unclassified error message %q (want category %q)", tc.input, msg, tc.cat)
			} else if cat != tc.cat {
				t.Errorf("input %q: message %q is category %q, want %q", tc.input, msg, cat, tc.cat)
			}
		})
	}
}
