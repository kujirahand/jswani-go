package jswani

// This is an internal (package jswani) test on purpose. JS-level behaviour tests
// belong in jswani/tests/, but the kind/constructor/accessor/identical API is
// unexported and cannot be called from an external package, so it follows the
// existing *_internal_test.go precedent (e.g. append_guard_internal_test.go).

import (
	"math"
	"math/big"
	"testing"
)

func TestValueKindOf(t *testing.T) {
	r := New()
	obj := r.NewObject()
	sym := NewSymbol("s")
	bi := (*valueBigInt)(big.NewInt(1))
	prop := &valueProperty{}
	cases := []struct {
		name string
		v    Value
		want valueKind
	}{
		{"nil", nil, kindEmpty},
		{"undefined", _undefined, kindUndefined},
		{"valueUndefined", valueUndefined{}, kindUndefined},
		{"null", _null, kindNull},
		{"bool", valueTrue, kindBool},
		{"int", valueInt(1), kindInt},
		{"float", valueFloat(1.5), kindFloat},
		{"object", obj, kindObject},
		{"symbol", sym, kindSymbol},
		{"bigint", bi, kindBigInt},
		{"ascii", asciiString("a"), kindASCII},
		{"unicode", unicodeString{0x3042}, kindUnicode},
		{"concat", &concatString{}, kindConcat},
		{"imported", &importedString{}, kindImported},
		{"property", prop, kindProperty},
		{"unresolved", valueUnresolved{}, kindUnresolved},
	}
	for _, c := range cases {
		if got := kindOf(c.v); got != c.want {
			t.Errorf("%s: kindOf = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestValueKindConstructorsRoundTrip(t *testing.T) {
	r := New()
	obj := r.NewObject()
	sym := NewSymbol("s")
	bi := (*valueBigInt)(big.NewInt(1))
	prop := &valueProperty{}

	if k := kindOf(valInt(5)); k != kindInt {
		t.Errorf("valInt(5) kind = %d", k)
	}
	// Out-of-safe-range ints are normalized to floats by intToValue.
	if k := kindOf(valInt(math.MaxInt64)); k != kindFloat {
		t.Errorf("valInt(MaxInt64) kind = %d", k)
	}
	if k := kindOf(valFloat(2)); k != kindInt {
		t.Errorf("valFloat(2) kind = %d, want int (normalized)", k)
	}
	if k := kindOf(valFloat(2.5)); k != kindFloat {
		t.Errorf("valFloat(2.5) kind = %d", k)
	}
	if !isNegZeroValue(valFloat(math.Copysign(0, -1))) {
		t.Error("valFloat(-0) must stay -0")
	}
	if valBool(true) != valueTrue || valBool(false) != valueFalse {
		t.Error("valBool must return the shared singletons")
	}
	if kindOf(valStr(asciiString("x"))) != kindASCII {
		t.Error("valStr(ascii)")
	}
	if valObj(obj) != Value(obj) || kindOf(valObj(obj)) != kindObject {
		t.Error("valObj")
	}
	// A typed nil *Object keeps its meaning: non-nil interface, kindObject.
	if v := valObj(nil); v == nil || kindOf(v) != kindObject {
		t.Error("valObj(nil) must remain a typed nil")
	}
	if valSym(sym) != Value(sym) || kindOf(valSym(sym)) != kindSymbol {
		t.Error("valSym")
	}
	if kindOf(valBig(bi)) != kindBigInt {
		t.Error("valBig")
	}
	if valProp(prop) != Value(prop) || kindOf(valProp(prop)) != kindProperty {
		t.Error("valProp")
	}
}

func TestValueKindPredicates(t *testing.T) {
	if !isEmptyValue(nil) || isEmptyValue(_undefined) {
		t.Error("isEmptyValue")
	}
	if !isUndefinedValue(_undefined) || isUndefinedValue(_null) || isUndefinedValue(nil) {
		t.Error("isUndefinedValue")
	}
	if !isNullValue(_null) || isNullValue(_undefined) || isNullValue(nil) {
		t.Error("isNullValue")
	}
	if !isNullishValue(_null) || !isNullishValue(_undefined) || isNullishValue(valueInt(0)) || isNullishValue(nil) {
		t.Error("isNullishValue")
	}
	if !isNegZeroValue(valueFloat(math.Copysign(0, -1))) {
		t.Error("-0 must be negative zero")
	}
	if isNegZeroValue(valueFloat(0)) || isNegZeroValue(valueInt(0)) || isNegZeroValue(nil) || isNegZeroValue(valueFloat(-1)) {
		t.Error("only -0 is negative zero")
	}
}

func TestValueKindAccessors(t *testing.T) {
	r := New()
	obj := r.NewObject()
	prop := &valueProperty{}

	if o, ok := asObject(obj); !ok || o != obj {
		t.Error("asObject(obj)")
	}
	if _, ok := asObject(valueInt(1)); ok {
		t.Error("asObject(int)")
	}
	if _, ok := asObject(nil); ok {
		t.Error("asObject(nil)")
	}
	if i, ok := asInt(valueInt(7)); !ok || i != 7 {
		t.Error("asInt(int)")
	}
	if _, ok := asInt(valueFloat(7.5)); ok {
		t.Error("asInt(float)")
	}
	if f, ok := asFloat(valueFloat(7.5)); !ok || f != 7.5 {
		t.Error("asFloat(float)")
	}
	if _, ok := asFloat(valueInt(7)); ok {
		t.Error("asFloat(int)")
	}
	for _, s := range []Value{asciiString("a"), unicodeString{0x3042}, &concatString{}, &importedString{}} {
		if _, ok := asString(s); !ok {
			t.Errorf("asString(%T) should succeed", s)
		}
	}
	if s, ok := asString(asciiString("hi")); !ok || s.String() != "hi" {
		t.Error("asString(ascii) content")
	}
	for _, s := range []Value{(*concatString)(nil), (*importedString)(nil)} {
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("asString(typed nil %T) panicked: %v", s, p)
				}
			}()
			if _, ok := asString(s); ok {
				t.Errorf("asString(typed nil %T) must report ok=false", s)
			}
		}()
	}
	if _, ok := asString(valueInt(1)); ok {
		t.Error("asString(int)")
	}
	if _, ok := asString(nil); ok {
		t.Error("asString(nil)")
	}
	if p, ok := asProp(prop); !ok || p != prop {
		t.Error("asProp(prop)")
	}
	if _, ok := asProp(obj); ok {
		t.Error("asProp(obj)")
	}
}

func TestValueKindIdentical(t *testing.T) {
	r := New()
	o1, o2 := r.NewObject(), r.NewObject()
	negZero := valueFloat(math.Copysign(0, -1))
	// Built directly via valueFloat (bypassing floatToValue's NaN
	// normalization) so the two NaNs differ only in payload.
	nan1 := valueFloat(math.Float64frombits(0x7ff8000000000001))
	nan2 := valueFloat(math.Float64frombits(0x7ff8000000000002))

	type tc struct {
		name string
		a, b Value
		want bool
	}
	cases := []tc{
		{"nil nil", nil, nil, true},
		{"nil vs value", nil, _undefined, false},
		{"value vs nil", valueInt(0), nil, false},
		{"same object", o1, o1, true},
		{"different objects", o1, o2, false},
		{"NaN NaN", nan1, nan1, true},
		{"NaN different payload is not bit-identical", nan1, nan2, false},
		{"-0 vs +0", negZero, valueFloat(0), false},
		{"-0 -0", negZero, negZero, true},
		{"int int", valueInt(3), valueInt(3), true},
		{"int diff", valueInt(3), valueInt(4), false},
		{"int vs float", valueInt(3), valueFloat(3), false},
		{"undefined undefined", _undefined, _undefined, true},
		{"undefined null", _undefined, _null, false},
		{"bool", valueTrue, valueFalse, false},
		{"ascii same content", asciiString("abc"), asciiString("abc"), true},
		{"ascii diff content", asciiString("abc"), asciiString("abd"), false},
		{"unicode diff content", unicodeString{0x3042}, unicodeString{0x3044}, false},
		{"unicode diff length", unicodeString{0x3042}, unicodeString{0x3042, 0x3044}, false},
		{"unicode vs ascii", unicodeString{0x61}, asciiString("a"), false},
	}
	sym := NewSymbol("s")
	bi1 := (*valueBigInt)(big.NewInt(1))
	bi2 := (*valueBigInt)(big.NewInt(1))
	prop := &valueProperty{}
	cc1, cc2 := &concatString{}, &concatString{}
	imp := &importedString{}
	uni := unicodeString{0x3042, 0x3044}
	uniCopy := unicodeString{0x3042, 0x3044}
	cases = append(cases,
		tc{"same symbol", sym, sym, true},
		tc{"different symbols", sym, NewSymbol("s"), false},
		tc{"null null", _null, _null, true},
		tc{"bigint same pointer", bi1, bi1, true},
		tc{"bigint equal value different pointer", bi1, bi2, false},
		tc{"property same pointer", prop, prop, true},
		tc{"concat same pointer", cc1, cc1, true},
		tc{"concat different instance", cc1, cc2, false},
		tc{"imported same pointer", imp, imp, true},
		tc{"unresolved equal", valueUnresolved{}, valueUnresolved{}, true},
		tc{"bool true true", valueTrue, valueTrue, true},
		tc{"+0 +0", valueFloat(0), valueFloat(0), true},
		tc{"typed nil object pair", (*Object)(nil), (*Object)(nil), true},
		tc{"typed nil object vs nil", (*Object)(nil), nil, false},
		tc{"typed nil symbol pair", (*Symbol)(nil), (*Symbol)(nil), true},
		tc{"empty unicode pair", unicodeString{}, unicodeString{}, true},
		tc{"unicode same backing", uni, uni, true},
		tc{"unicode same content different allocation", uni, uniCopy, false},
	)
	for _, c := range cases {
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%s: identical panicked: %v", c.name, p)
				}
			}()
			if got := identical(c.a, c.b); got != c.want {
				t.Errorf("%s: identical = %v, want %v", c.name, got, c.want)
			}
			if got := identical(c.b, c.a); got != c.want {
				t.Errorf("%s (swapped): identical = %v, want %v", c.name, got, c.want)
			}
		}()
	}
}

// TestPublicValuePredicates pins the exported IsNumber / IsString /
// IsBigInt helpers. Stage 3c rewrote them on top of kindOf and the
// accessors; they have no in-repo callers (they are public API for
// embedders), so no JS-level test can detect a regression in them —
// a mutant dropping kindFloat from IsNumber survived the whole
// suite including Test262 before this test existed.
func TestPublicValuePredicates(t *testing.T) {
	if !IsNumber(valueInt(1)) || !IsNumber(valueFloat(1.5)) {
		t.Error("IsNumber must accept int and float")
	}
	for _, v := range []Value{_undefined, _null, valueTrue, asciiString("1"), NewSymbol("s"), (*valueBigInt)(big.NewInt(1))} {
		if IsNumber(v) {
			t.Errorf("IsNumber(%T) = true, want false", v)
		}
	}
	if !IsString(asciiString("a")) || !IsString(unicodeString{0x3042}) {
		t.Error("IsString must accept ascii and unicode strings")
	}
	if IsString(valueInt(1)) || IsString(_null) {
		t.Error("IsString must reject non-strings")
	}
	if !IsBigInt((*valueBigInt)(big.NewInt(1))) || IsBigInt(valueInt(1)) {
		t.Error("IsBigInt must accept only *valueBigInt")
	}
}

// TestToPropertyKeyYieldMarker pins the one place where kindOf is wider
// than the original type switch in stage 3c: *yieldMarker embeds
// valueNull, so kindOf reports kindNull, but the original toPropertyKey
// type switch did not list *yieldMarker and sent it through ToString().
// The kindNull case in toPropertyKey therefore re-checks with
// isNullValue (an exact dynamic-type comparison). A Codex Sol review
// flagged this; the same review's related claims about
// valueNull.SameAs/Equals and checkObjectCoercible were checked and do
// not apply, because isNullValue/isUndefinedValue are interface ==
// comparisons against the sentinels and already reject *yieldMarker.
func TestToPropertyKeyYieldMarker(t *testing.T) {
	var ym Value = &yieldMarker{}
	if isNullValue(ym) || isUndefinedValue(ym) {
		t.Error("the sentinel predicates must reject *yieldMarker")
	}
	if _null.SameAs(ym) || _null.StrictEquals(ym) || _null.Equals(ym) {
		t.Error("valueNull comparisons against *yieldMarker must all be false")
	}
	if got := toPropertyKey(ym); got.String() != "null" {
		t.Errorf("toPropertyKey(yieldMarker) = %#v, want the ToString() form \"null\"", got)
	}
	if got := toPropertyKey(_null); !identical(got, _null) {
		t.Errorf("toPropertyKey(_null) should return _null itself, got %#v", got)
	}
}
