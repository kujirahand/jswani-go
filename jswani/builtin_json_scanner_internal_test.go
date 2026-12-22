package jswani

import (
	"testing"
)

var jsonScannerSeeds = []string{
	`null`, `true`, `false`, `0`, `-0`, `12`, `-3.5`, `1e5`, `1E+2`, `2.5e-3`, `1e-999`, `1e999`, `01`,
	`""`, `"abc"`, `"a\"b\\c\/d\b\f\n\r\t"`, `"Aé€"`, `"😀"`,
	`"\ud83d"`, `"\ude00"`, `"\ud83dA"`, `"\ud83d😀"`, "\"héllo 世界 \x7f\"",
	`[]`, `[1,2,3]`, `[ 1 , [ 2 , [ 3 ] ] ]`, `{}`, `{"a":1}`, `{"a":1,"a":2}`,
	`{"a":[1,{"b":null}],"c":"d","":true}`,
	" \t\r\n{\"k\" : [ true , false , null ] }\n",
	`{"nested":{"deep":{"deeper":[1,2,{"x":"é"}]}}}`,
}

var jsonScannerMutationAlphabet = []byte{'{', '}', '[', ']', '"', '\\', ',', ':', '-', '0', '1', '.', 'e', 'u', 'x', ' ', 0x01, 0xff}

func jsonScannerStringify(r *Runtime, v Value) string {
	return r.builtinJSON_stringify(FunctionCall{Arguments: []Value{v}}).String()
}

// jsonDocHasSurrogateEscape reports whether doc contains a \uXXXX escape
// in the surrogate range U+D800..U+DFFF.
func jsonDocHasSurrogateEscape(doc string) bool {
	for i := 0; i+5 < len(doc); i++ {
		if doc[i] == '\\' && doc[i+1] == 'u' {
			if rr, ok := jsonHex4(doc, i+2); ok && rr >= 0xD800 && rr <= 0xDFFF {
				return true
			}
		}
	}
	return false
}

func checkJSONScannerAgreement(t *testing.T, r *Runtime, doc string) {
	t.Helper()
	legacyVal, msg := r.builtinJSON_parseLegacy(doc)
	scanVal, err := r.builtinJSON_scan(doc)
	if msg != "" {
		if err == nil {
			t.Fatalf("scanner accepted %q but legacy rejected it: %s", doc, msg)
		}
		return
	}
	if err != nil {
		t.Fatalf("scanner rejected %q but legacy accepted it", doc)
	}
	if jsonDocHasSurrogateEscape(doc) {
		// Deliberate divergence (issue #201): the scanner preserves
		// lone surrogates, encoding/json replaces them with U+FFFD.
		// Only acceptance must agree for such documents.
		return
	}
	if a, b := jsonScannerStringify(r, scanVal), jsonScannerStringify(r, legacyVal); a != b {
		t.Fatalf("value mismatch for %q: scanner %s, legacy %s", doc, a, b)
	}
}

func TestJSONScannerDifferential(t *testing.T) {
	r := New()
	for _, seed := range jsonScannerSeeds {
		checkJSONScannerAgreement(t, r, seed)
		for i := 0; i <= len(seed); i++ {
			checkJSONScannerAgreement(t, r, seed[:i])
		}
		for i := 0; i < len(seed); i++ {
			checkJSONScannerAgreement(t, r, seed[:i]+seed[i+1:])
		}
		step := 1
		if len(seed) > 24 {
			step = 3
		}
		for i := 0; i <= len(seed); i += step {
			for _, b := range jsonScannerMutationAlphabet {
				checkJSONScannerAgreement(t, r, seed[:i]+string([]byte{b})+seed[i:])
			}
		}
	}
}

func TestJSONScannerDepthFallback(t *testing.T) {
	r := New()
	deep := ""
	for i := 0; i < jsonScanMaxDepth+5; i++ {
		deep += "["
	}
	if _, err := r.builtinJSON_scan(deep); err == nil {
		t.Fatal("expected scanner to reject over-deep input")
	}
	ok := ""
	for i := 0; i < 100; i++ {
		ok += "["
	}
	for i := 0; i < 100; i++ {
		ok += "]"
	}
	checkJSONScannerAgreement(t, r, ok)
}
