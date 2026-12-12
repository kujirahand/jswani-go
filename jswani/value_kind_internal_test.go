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
		{"nil", Value{}, kindEmpty},
		{"undefined", _undefined, kindUndefined},
		{"valueUndefined", valUndefinedRaw(), kindUndefined},
		{"null", _null, kindNull},
		{"bool", valueTrue, kindBool},
		{"int", valIntRaw(1), kindInt},
		{"float", valFloatRaw(1.5), kindFloat},
		{"object", valObj(obj), kindObject},
		{"symbol", valSym(sym), kindSymbol},
		{"bigint", valBig(bi), kindBigInt},
		{"ascii", valStr(strASCII(asciiString("a"))), kindASCII},
		{"unicode", valStr(strUnicode(unicodeString{0x3042})), kindUnicode},
		{"concat", valStr(strConcat(&concatString{})), kindConcat},
		{"imported", valStr(strImported(&importedString{})), kindImported},
		{"property", valProp(prop), kindProperty},
		{"unresolved", mkUnresolvedValue(valueUnresolved{}), kindUnresolved},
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
	if !identical(valBool(true), valueTrue) || !identical(valBool(false), valueFalse) {
		t.Error("valBool must return the shared singletons")
	}
	if kindOf(valStr(strASCII(asciiString("x")))) != kindASCII {
		t.Error("valStr(ascii)")
	}
	if !identical(valObj(obj), mkObject(obj)) || kindOf(valObj(obj)) != kindObject {
		t.Error("valObj")
	}
	// A typed nil *Object keeps its meaning: non-zero Value, kindObject.
	if v := valObj(nil); v.IsZero() || kindOf(v) != kindObject {
		t.Error("valObj(nil) must remain a typed nil")
	}
	if !identical(valSym(sym), mkSymbol(sym)) || kindOf(valSym(sym)) != kindSymbol {
		t.Error("valSym")
	}
	if kindOf(valBig(bi)) != kindBigInt {
		t.Error("valBig")
	}
	if !identical(valProp(prop), mkProperty(prop)) || kindOf(valProp(prop)) != kindProperty {
		t.Error("valProp")
	}
}

func TestValueKindPredicates(t *testing.T) {
	if !isEmptyValue(Value{}) || isEmptyValue(_undefined) {
		t.Error("isEmptyValue")
	}
	if !isUndefinedValue(_undefined) || isUndefinedValue(_null) || isUndefinedValue(Value{}) {
		t.Error("isUndefinedValue")
	}
	if !isNullValue(_null) || isNullValue(_undefined) || isNullValue(Value{}) {
		t.Error("isNullValue")
	}
	if !isNullishValue(_null) || !isNullishValue(_undefined) || isNullishValue(valIntRaw(0)) || isNullishValue(Value{}) {
		t.Error("isNullishValue")
	}
	if !isNegZeroValue(valFloatRaw(math.Copysign(0, -1))) {
		t.Error("-0 must be negative zero")
	}
	if isNegZeroValue(valFloatRaw(0)) || isNegZeroValue(valIntRaw(0)) || isNegZeroValue(Value{}) || isNegZeroValue(valFloatRaw(-1)) {
		t.Error("only -0 is negative zero")
	}
}

func TestValueKindAccessors(t *testing.T) {
	r := New()
	obj := r.NewObject()
	prop := &valueProperty{}

	if o, ok := asObject(valObj(obj)); !ok || o != obj {
		t.Error("asObject(obj)")
	}
	if _, ok := asObject(valIntRaw(1)); ok {
		t.Error("asObject(int)")
	}
	if _, ok := asObject(Value{}); ok {
		t.Error("asObject(nil)")
	}
	if i, ok := asInt(valIntRaw(7)); !ok || i != 7 {
		t.Error("asInt(int)")
	}
	if _, ok := asInt(valFloatRaw(7.5)); ok {
		t.Error("asInt(float)")
	}
	if f, ok := asFloat(valFloatRaw(7.5)); !ok || f != 7.5 {
		t.Error("asFloat(float)")
	}
	if _, ok := asFloat(valIntRaw(7)); ok {
		t.Error("asFloat(int)")
	}
	for _, s := range []Value{valStr(strASCII(asciiString("a"))), valStr(strUnicode(unicodeString{0x3042})), valStr(strConcat(&concatString{})), valStr(strImported(&importedString{}))} {
		if _, ok := asString(s); !ok {
			t.Errorf("asString(%T) should succeed", s)
		}
	}
	if s, ok := asString(valStr(strASCII(asciiString("hi")))); !ok || s.String() != "hi" {
		t.Error("asString(ascii) content")
	}
	for _, s := range []Value{valStr(strConcat((*concatString)(nil))), valStr(strImported((*importedString)(nil)))} {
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
	if _, ok := asString(valIntRaw(1)); ok {
		t.Error("asString(int)")
	}
	if _, ok := asString(Value{}); ok {
		t.Error("asString(nil)")
	}
	if p, ok := asProp(valProp(prop)); !ok || p != prop {
		t.Error("asProp(prop)")
	}
	if _, ok := asProp(valObj(obj)); ok {
		t.Error("asProp(obj)")
	}
}

func TestValueKindIdentical(t *testing.T) {
	r := New()
	o1, o2 := r.NewObject(), r.NewObject()
	negZero := math.Copysign(0, -1)
	// Built directly via valFloatRaw (bypassing floatToValue's NaN
	// normalization) so the two NaNs differ only in payload.
	nan1 := math.Float64frombits(0x7ff8000000000001)
	nan2 := math.Float64frombits(0x7ff8000000000002)

	type tc struct {
		name string
		a, b Value
		want bool
	}
	cases := []tc{
		{"nil nil", Value{}, Value{}, true},
		{"nil vs value", Value{}, _undefined, false},
		{"value vs nil", valIntRaw(0), Value{}, false},
		{"same object", valObj(o1), valObj(o1), true},
		{"different objects", valObj(o1), valObj(o2), false},
		{"NaN NaN", valFloatRaw(nan1), valFloatRaw(nan1), true},
		{"NaN different payload is not bit-identical", valFloatRaw(nan1), valFloatRaw(nan2), false},
		{"-0 vs +0", valFloatRaw(negZero), valFloatRaw(0), false},
		{"-0 -0", valFloatRaw(negZero), valFloatRaw(negZero), true},
		{"int int", valIntRaw(3), valIntRaw(3), true},
		{"int diff", valIntRaw(3), valIntRaw(4), false},
		{"int vs float", valIntRaw(3), valFloatRaw(3), false},
		{"undefined undefined", _undefined, _undefined, true},
		{"undefined null", _undefined, _null, false},
		{"bool", valueTrue, valueFalse, false},
		{"ascii same content", valStr(strASCII(asciiString("abc"))), valStr(strASCII(asciiString("abc"))), true},
		{"ascii diff content", valStr(strASCII(asciiString("abc"))), valStr(strASCII(asciiString("abd"))), false},
		{"unicode diff content", valStr(strUnicode(unicodeString{0x3042})), valStr(strUnicode(unicodeString{0x3044})), false},
		{"unicode diff length", valStr(strUnicode(unicodeString{0x3042})), valStr(strUnicode(unicodeString{0x3042, 0x3044})), false},
		{"unicode vs ascii", valStr(strUnicode(unicodeString{0x61})), valStr(strASCII(asciiString("a"))), false},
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
		tc{"same symbol", valSym(sym), valSym(sym), true},
		tc{"different symbols", valSym(sym), valSym(NewSymbol("s")), false},
		tc{"null null", _null, _null, true},
		tc{"bigint same pointer", valBig(bi1), valBig(bi1), true},
		tc{"bigint equal value different pointer", valBig(bi1), valBig(bi2), false},
		tc{"property same pointer", valProp(prop), valProp(prop), true},
		tc{"concat same pointer", valStr(strConcat(cc1)), valStr(strConcat(cc1)), true},
		tc{"concat different instance", valStr(strConcat(cc1)), valStr(strConcat(cc2)), false},
		tc{"imported same pointer", valStr(strImported(imp)), valStr(strImported(imp)), true},
		tc{"unresolved equal", mkUnresolvedValue(valueUnresolved{}), mkUnresolvedValue(valueUnresolved{}), true},
		tc{"bool true true", valueTrue, valueTrue, true},
		tc{"+0 +0", valFloatRaw(0), valFloatRaw(0), true},
		tc{"typed nil object pair", valObj((*Object)(nil)), valObj((*Object)(nil)), true},
		tc{"typed nil object vs nil", valObj((*Object)(nil)), Value{}, false},
		tc{"typed nil symbol pair", valSym((*Symbol)(nil)), valSym((*Symbol)(nil)), true},
		tc{"empty unicode pair", valStr(strUnicode(unicodeString{})), valStr(strUnicode(unicodeString{})), true},
		tc{"unicode same backing", valStr(strUnicode(uni)), valStr(strUnicode(uni)), true},
		tc{"unicode same content different allocation", valStr(strUnicode(uni)), valStr(strUnicode(uniCopy)), false},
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
	if !IsNumber(valIntRaw(1)) || !IsNumber(valFloatRaw(1.5)) {
		t.Error("IsNumber must accept int and float")
	}
	for _, v := range []Value{_undefined, _null, valueTrue, valStr(strASCII(asciiString("1"))), valSym(NewSymbol("s")), valBig((*valueBigInt)(big.NewInt(1)))} {
		if IsNumber(v) {
			t.Errorf("IsNumber(%T) = true, want false", v)
		}
	}
	if !IsString(valStr(strASCII(asciiString("a")))) || !IsString(valStr(strUnicode(unicodeString{0x3042}))) {
		t.Error("IsString must accept ascii and unicode strings")
	}
	if IsString(valIntRaw(1)) || IsString(_null) {
		t.Error("IsString must reject non-strings")
	}
	if !IsBigInt(valBig((*valueBigInt)(big.NewInt(1)))) || IsBigInt(valIntRaw(1)) {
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
	ym := mkYield(&yieldMarker{})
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
