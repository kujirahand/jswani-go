package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestJSONScannerSafetyNet pins the exact observable behaviour of
// JSON.parse as implemented on top of encoding/json's Decoder.Token
// (the implementation before the hand-written scanner of issue #80):
// acceptance/rejection boundaries, exact SyntaxError messages, number
// handling (overflow, underflow, -0, precision) and string handling
// (escapes, surrogate pairs and lone surrogates). The scanner must
// reproduce every entry; inputs it cannot handle identically must be
// delegated to the legacy decoder path.
//
// The harness returns "OK|<typeof>|<JSON.stringify(result)>" for
// accepted inputs and "ERR|<error name>|<error message>" for rejected
// ones, so both the value and the exact message are compared.
func TestJSONScannerSafetyNet(t *testing.T) {
	tests := []struct{ name, input, want string }{
		// --- accepted scalars and containers ---
		{"numInt", `123`, "OK|number|123"},
		{"numNegZero", `-0`, "OK|number|0"},
		{"numFrac", `0.5e2`, "OK|number|50"},
		{"numExpUpper", `1E2`, "OK|number|100"},
		{"numZeroExp", `0e0`, "OK|number|0"},
		{"numNegExpPlus", `-0.5e+2`, "OK|number|-50"},
		{"numBigPrecision", `9007199254740993`, "OK|number|9007199254740992"},
		{"numHugeDigits", `123456789012345678901234567890`, "OK|number|1.2345678901234568e+29"},
		{"numDenormal", `5e-324`, "OK|number|5e-324"},
		{"numUnderflowRounds", `2.5e-324`, "OK|number|5e-324"},
		{"numUnderflowZero", `1e-999`, "OK|number|0"},
		{"trueTrailingSpace", `true `, "OK|boolean|true"},
		{"nullValue", `null`, "OK|object|null"},
		{"emptyString", `""`, "OK|string|\"\""},
		{"emptyArray", `[]`, "OK|object|[]"},
		{"emptyObject", `{}`, "OK|object|{}"},
		{"wsAround", " \r\n\t [ 1 , 2 ] ", "OK|object|[1,2]"},
		{"dupKeys", `{"a":1,"a":2}`, "OK|object|{\"a\":2}"},
		{"nestedEmpty", `[[[]]]`, "OK|object|[[[]]]"},
		{"literalsArray", `[true,false,null]`, "OK|object|[true,false,null]"},

		// --- accepted strings ---
		{"strEscapes", `"\b\f\n\r\t\\"`, "OK|string|\"\\b\\f\\n\\r\\t\\\\\""},
		{"strSlash", `"\/"`, "OK|string|\"/\""},
		{"strUnicodeEscape", `"caf\u00e9"`, "OK|string|\"café\""},
		{"strCtrlEscapes", `"\u0000\u001f"`, "OK|string|\"\\u0000\\u001f\""},
		{"strDelRaw", "\"a\x7fb\"", "OK|string|\"a\x7fb\""},
		{"strLineSepRaw", "\"\u2028\"", "OK|string|\"\u2028\""},
		{"strSurrogatePair", `"\ud83d\ude00"`, "OK|string|\"😀\""},
		{"strSurrogatePairUpper", `"\uD83D\uDE00"`, "OK|string|\"😀\""},
		{"strLoneHigh", `"a\ud800"`, "OK|string|\"a\ufffd\""},
		{"strLoneLow", `"a\udc00"`, "OK|string|\"a\ufffd\""},
		{"strHighHigh", `"\ud800\ud800"`, "OK|string|\"\ufffd\ufffd\""},
		{"strLowHigh", `"\udc00\ud800"`, "OK|string|\"\ufffd\ufffd\""},
		{"strHighThenA", `"\ud800\u0041"`, "OK|string|\"\ufffdA\""},
		{"strHighThenEscapeN", `"\ud800\n"`, "OK|string|\"\ufffd\\n\""},
		{"strHighThenText", `"\ud83d x"`, "OK|string|\"\ufffd x\""},
		{"strPairThenText", `"\uD83D\uDE00x"`, "OK|string|\"😀x\""},
		{"strPairThenEscape", `"\uD83D\uDE00\n"`, "OK|string|\"😀\\n\""},
		{"strPairMid", `"a\uD800\uDC00b"`, "OK|string|\"a𐀀b\""},
		{"strPairThenU", `"\uD800\uDC00\u0041"`, "OK|string|\"𐀀A\""},
		{"strPairBackslashEnd", `["\uD800\uDC00\\",0]`, "OK|object|[\"𐀀\\\\\",0]"},
		{"strPairEscapedQuoteUnterm", `["\uD800\uDC00\",0]`, "ERR|SyntaxError|unexpected EOF"},

		// --- rejected: empty / truncated ---
		{"empty", ``, "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"onlySpace", ` `, "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"onlyTabNl", "\t\n", "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"openBrace", `{`, "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"openBracket", `[`, "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"unterminatedObj", `{"a":1`, "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"unterminatedArrComma", `[1,`, "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"deepUnterminated", `[[[]]`, "ERR|SyntaxError|Unexpected end of JSON input (EOF)"},
		{"litTrueTrunc", `tru`, "ERR|SyntaxError|unexpected EOF"},
		{"litNullTrunc", `nul`, "ERR|SyntaxError|unexpected EOF"},
		{"litFalseTrunc", `fals`, "ERR|SyntaxError|unexpected EOF"},
		{"numDotTrunc", `1.`, "ERR|SyntaxError|unexpected EOF"},
		{"numExpTrunc", `1e`, "ERR|SyntaxError|unexpected EOF"},
		{"numExpSignTrunc", `1e+`, "ERR|SyntaxError|unexpected EOF"},
		{"numMinusTrunc", `-`, "ERR|SyntaxError|unexpected EOF"},
		{"strTrunc", `"abc`, "ERR|SyntaxError|unexpected EOF"},
		{"strEscapeQuoteTrunc", `"abc\"`, "ERR|SyntaxError|unexpected EOF"},
		{"strBackslashTrunc", `"abc\`, "ERR|SyntaxError|unexpected EOF"},

		// --- rejected: bad leading characters / literals ---
		{"badX", `x`, "ERR|SyntaxError|invalid character 'x' looking for beginning of value"},
		{"badPlus", `+1`, "ERR|SyntaxError|invalid character '+' looking for beginning of value"},
		{"badDot", `.5`, "ERR|SyntaxError|invalid character '.' looking for beginning of value"},
		{"badNaN", `NaN`, "ERR|SyntaxError|invalid character 'N' looking for beginning of value"},
		{"badInfinity", `Infinity`, "ERR|SyntaxError|invalid character 'I' looking for beginning of value"},
		{"badSingleQuote", `'a'`, "ERR|SyntaxError|invalid character '\\'' looking for beginning of value"},
		{"badCloseBrace", `}`, "ERR|SyntaxError|invalid character '}' looking for beginning of value"},
		{"badCloseBracket", `]`, "ERR|SyntaxError|invalid character ']' looking for beginning of value"},
		{"badBraceBracket", `{]`, "ERR|SyntaxError|invalid character ']' looking for beginning of value"},
		{"badBracketBrace", `[}`, "ERR|SyntaxError|invalid character '}' looking for beginning of value"},
		{"badDoubleMinus", `--1`, "ERR|SyntaxError|invalid character '-' in numeric literal"},
		{"badVT", "\v123", "ERR|SyntaxError|invalid character '\\v' looking for beginning of value"},
		{"badFF", "\f123", "ERR|SyntaxError|invalid character '\\f' looking for beginning of value"},
		{"badNBSP", "\u00a0123", "ERR|SyntaxError|invalid character '\\u00a0' looking for beginning of value"},
		{"badObjBareKey", `{a:1}`, "ERR|SyntaxError|invalid character 'a' looking for beginning of value"},
		{"badObjSingleQuoteKey", `{'a':1}`, "ERR|SyntaxError|invalid character '\\'' looking for beginning of value"},
		{"litTrueBadEnd", `[tru]`, "ERR|SyntaxError|invalid character ']' in literal true (expecting 'e')"},
		{"litNullBadEnd", `[nul]`, "ERR|SyntaxError|invalid character ']' in literal null (expecting 'l')"},
		{"litNullBadInObj", `{"a":nul}`, "ERR|SyntaxError|invalid character '}' in literal null (expecting 'l')"},
		{"litTrueBadInObj", `{"a":tru}`, "ERR|SyntaxError|invalid character '}' in literal true (expecting 'e')"},
		{"litNullSpace", `nul `, "ERR|SyntaxError|invalid character ' ' in literal null (expecting 'l')"},

		// --- rejected: structure ---
		{"objKeyNoColon", `{"a"}`, "ERR|SyntaxError|invalid character '}' after object key"},
		{"objKeyNum", `{"a" 1}`, "ERR|SyntaxError|invalid character '1' after object key"},
		{"objMissingValue", `{"a":}`, "ERR|SyntaxError|missing value after object key"},
		{"objTrailingComma", `{"a":1,}`, "ERR|SyntaxError|invalid character ',' looking for beginning of value"},
		{"objNoComma", `{"a":1 "b":2}`, "ERR|SyntaxError|invalid character '\"' after object key:value pair"},
		{"objSecondKeyNoValue", `{"a":1,"b"}`, "ERR|SyntaxError|invalid character '}' after object key"},
		{"objLeadingComma", `{,}`, "ERR|SyntaxError|invalid character ',' looking for beginning of value"},
		{"objDoubleComma", `{"a":1,, "b":2}`, "ERR|SyntaxError|invalid character ',' looking for beginning of value"},
		{"objCommaThenClose", `{"a" : 1 , }`, "ERR|SyntaxError|invalid character ',' looking for beginning of value"},
		{"arrTrailingComma", `[1,]`, "ERR|SyntaxError|invalid character ',' looking for beginning of value"},
		{"arrLeadingComma", `[,1]`, "ERR|SyntaxError|invalid character ',' looking for beginning of value"},
		{"arrStringTrailingComma", `["a",]`, "ERR|SyntaxError|invalid character ',' looking for beginning of value"},
		{"arrNoComma", `[1 2]`, "ERR|SyntaxError|invalid character '2' after array element"},
		{"arrTrueExtra", `[truee]`, "ERR|SyntaxError|invalid character 'e' after array element"},
		{"arrNullExtra", `[nullx]`, "ERR|SyntaxError|invalid character 'x' after array element"},
		{"arrLeadingZero", `[01]`, "ERR|SyntaxError|invalid character '1' after array element"},
		{"objLeadingZero", `{"a":01}`, "ERR|SyntaxError|invalid character '1' after object key:value pair"},
		{"objNullExtra", `{"a":nulll}`, "ERR|SyntaxError|invalid character 'l' after object key:value pair"},
		{"arrVT", "[1,\v2]", "ERR|SyntaxError|invalid character '\\v' looking for beginning of value"},

		// --- rejected: trailing content after the top-level value ---
		{"trailTrueX", `truex`, "ERR|SyntaxError|Unexpected token at the end: <nil>"},
		{"trailNullL", `nulll`, "ERR|SyntaxError|Unexpected token at the end: <nil>"},
		{"trailNumAbc", `123abc`, "ERR|SyntaxError|Unexpected token at the end: <nil>"},
		{"trailNumNum", `123 456`, "ERR|SyntaxError|Unexpected token at the end: 456"},
		{"trailLeadingZeroTop", `01`, "ERR|SyntaxError|Unexpected token at the end: 1"},
		{"trailObjObj", `{"a":1} {}`, "ERR|SyntaxError|Unexpected token at the end: {"},
		{"trailObjX", `{"a":1} x`, "ERR|SyntaxError|Unexpected token at the end: <nil>"},
		{"trailStrStr", `"a" "b"`, "ERR|SyntaxError|Unexpected token at the end: b"},
		{"trailTrueFalse", `true false`, "ERR|SyntaxError|Unexpected token at the end: false"},
		{"trailArrBracket", `[1,2]]`, "ERR|SyntaxError|Unexpected token at the end: <nil>"},
		{"trailObjBrace", `{"a":1}}`, "ERR|SyntaxError|Unexpected token at the end: <nil>"},
		{"trailNulByte", "123\x00456", "ERR|SyntaxError|Unexpected token at the end: <nil>"},

		// --- rejected: strings ---
		{"strBadEscapeX", `"a\x"`, "ERR|SyntaxError|invalid escape sequence `\\x` in string"},
		{"strBadEscapeQ", `"a\q"`, "ERR|SyntaxError|invalid escape sequence `\\q` in string"},
		{"strBadEscapeShortU", `"a\u12"`, "ERR|SyntaxError|invalid escape sequence `\\u12\"` in string"},
		{"strBadEscapeU4", `"\u004"`, "ERR|SyntaxError|invalid escape sequence `\\u004\"` in string"},
		{"strBadEscapeHex", `"a\uZZZZ"`, "ERR|SyntaxError|invalid escape sequence `\\uZZZZ` in string"},
		{"strBadEscapeHexG", `"\u00g0"`, "ERR|SyntaxError|invalid escape sequence `\\u00g0` in string"},
		{"strRawNewline", "\"a\nb\"", "ERR|SyntaxError|invalid character '\\n' in string"},
		{"strRawTab", "\"a\tb\"", "ERR|SyntaxError|invalid character '\\t' in string"},
		{"strRawCR", "\"line1\rline2\"", "ERR|SyntaxError|invalid character '\\r' in string"},
		{"strRawCtrl01", "\"\x01\"", "ERR|SyntaxError|invalid character '\\x01' in string"},
		{"strRawCtrl1f", "\"\x1f\"", "ERR|SyntaxError|invalid character '\\x1f' in string"},

		// --- rejected: number overflow (underflow is accepted, above) ---
		{"numOverflow", `1e999`, "ERR|SyntaxError|json: cannot unmarshal number 1e999 into Go value of type float64"},
		{"numOverflowArr", `[1e999]`, "ERR|SyntaxError|json: cannot unmarshal number 1e999 into Go value of type float64"},
		{"numOverflowObj", `{"a":1e999}`, "ERR|SyntaxError|json: cannot unmarshal number 1e999 into Go value of type float64"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			r.Set("__inp", tc.input)
			out, err := r.RunString(`try { var p = JSON.parse(__inp); "OK|" + typeof p + "|" + JSON.stringify(p) } catch (e) { "ERR|" + e.name + "|" + e.message }`)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := out.String(); got != tc.want {
				t.Errorf("input %q:\n got %q\nwant %q", tc.input, got, tc.want)
			}
		})
	}
}
