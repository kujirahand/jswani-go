package jswani

import "math"

// valueKind is the dynamic kind of a Value. It is the abstraction layer for the
// value-representation migration (issue #37, stage 1): while Value is still an
// interface, kinds are reported by the kind() method of each implementation.
type valueKind uint8

const (
	// kindEmpty is the zero kind. It is reserved as the sentinel corresponding to
	// the current nil Value.
	kindEmpty valueKind = iota
	kindUndefined
	kindNull
	kindBool
	kindInt
	kindFloat
	kindObject
	kindSymbol
	kindBigInt
	kindASCII
	kindUnicode
	kindConcat
	kindImported
	kindProperty
	kindUnresolved
)

func (valueInt) kind() valueKind        { return kindInt }
func (valueFloat) kind() valueKind      { return kindFloat }
func (valueBool) kind() valueKind       { return kindBool }
func (valueNull) kind() valueKind       { return kindNull }
func (valueUndefined) kind() valueKind  { return kindUndefined }
func (*Object) kind() valueKind         { return kindObject }
func (*Symbol) kind() valueKind         { return kindSymbol }
func (*valueBigInt) kind() valueKind    { return kindBigInt }
func (asciiString) kind() valueKind     { return kindASCII }
func (unicodeString) kind() valueKind   { return kindUnicode }
func (*concatString) kind() valueKind   { return kindConcat }
func (*importedString) kind() valueKind { return kindImported }
func (*valueProperty) kind() valueKind  { return kindProperty }
func (valueUnresolved) kind() valueKind { return kindUnresolved }

// kindOf returns the kind of v; a nil Value is kindEmpty.
func kindOf(v Value) valueKind {
	if v == nil {
		return kindEmpty
	}
	return v.kind()
}

// Constructors. While Value is an interface they reuse the existing normalization.

func valInt(i int64) Value     { return intToValue(i) }
func valFloat(f float64) Value { return floatToValue(f) }

func valBool(b bool) Value {
	if b {
		return valueTrue
	}
	return valueFalse
}

func valStr(s String) Value          { return s }
func valObj(o *Object) Value         { return o }
func valSym(s *Symbol) Value         { return s }
func valBig(b *valueBigInt) Value    { return b }
func valProp(p *valueProperty) Value { return p }

// Predicates.

func isEmptyValue(v Value) bool     { return v == nil }
func isUndefinedValue(v Value) bool { return IsUndefined(v) }
func isNullValue(v Value) bool      { return IsNull(v) }
func isNullishValue(v Value) bool   { return IsUndefined(v) || IsNull(v) }

// isNegZeroValue reports whether v is a valueFloat holding -0.
func isNegZeroValue(v Value) bool {
	f, ok := v.(valueFloat)
	return ok && math.Float64bits(float64(f)) == math.Float64bits(math.Copysign(0, -1))
}

// isFloatZeroValue reports whether v is a valueFloat holding +0 or -0. It is
// exactly what comparing a Value against the _negativeZero sentinel means today
// (an IEEE comparison after the dynamic-type check), and is deliberately NOT isNegZeroValue: unnormalized
// valueFloat(+0) values can be produced (e.g. by _inc/_dec on non-int operands
// and by parseFloat), and the key-normalization call sites rely on catching
// both signs so that +0 and -0 hash and compare as the same Map/Set key.
func isFloatZeroValue(v Value) bool {
	f, ok := v.(valueFloat)
	return ok && f == 0
}

// Accessors.

func asObject(v Value) (*Object, bool) {
	o, ok := v.(*Object)
	return o, ok
}

func asInt(v Value) (int64, bool) {
	i, ok := v.(valueInt)
	return int64(i), ok
}

func asFloat(v Value) (float64, bool) {
	f, ok := v.(valueFloat)
	return float64(f), ok
}

// asString succeeds for any of the four string representations.
func asString(v Value) (String, bool) {
	switch s := v.(type) {
	case asciiString, unicodeString:
		return v.toString(), true
	case *concatString:
		if s == nil {
			return nil, false
		}
		return v.toString(), true
	case *importedString:
		if s == nil {
			return nil, false
		}
		return v.toString(), true
	}
	return nil, false
}

func asProp(v Value) (*valueProperty, bool) {
	p, ok := v.(*valueProperty)
	return p, ok
}

// asMappedProperty succeeds only for a *mappedProperty. mappedProperty embeds
// valueProperty, so its kind is kindProperty and kindOf cannot tell it apart
// from a plain valueProperty; the dynamic type assertion is still required.
func asMappedProperty(v Value) (*mappedProperty, bool) {
	p, ok := v.(*mappedProperty)
	return p, ok
}

// asYieldMarker succeeds only for a *yieldMarker. yieldMarker embeds valueNull,
// so its kind is kindNull and kindOf cannot tell it apart from a plain null;
// the dynamic type assertion is still required.
func asYieldMarker(v Value) (*yieldMarker, bool) {
	m, ok := v.(*yieldMarker)
	return m, ok
}

// asBigInt succeeds only for a BigInt value.
func asBigInt(v Value) (*valueBigInt, bool) {
	b, ok := v.(*valueBigInt)
	return b, ok
}

// asSymbol succeeds only for a Symbol value.
func asSymbol(v Value) (*Symbol, bool) {
	s, ok := v.(*Symbol)
	return s, ok
}

// asBool succeeds only for a Boolean value and returns its Go bool.
func asBool(v Value) (bool, bool) {
	b, ok := v.(valueBool)
	return bool(b), ok
}

// identical reports representation identity: true only for values that would be
// bit-identical in the target representation (the tagged struct). It never panics
// (a plain interface == would for unicodeString, which is a slice).
//
// Identity per kind:
//   - Object, Symbol, BigInt, Property, Concat, Imported: pointer identity
//     (a typed nil pointer is identical to another typed nil of the same kind,
//     but not to a nil Value).
//   - Float: bit identity. NaN is normalized to a single bit pattern, so
//     ordinary NaNs are identical; -0 and +0 are not.
//   - Int, Bool, Unresolved: value identity.
//   - Undefined, Null: identical by kind alone.
//   - Unicode: same data pointer and same length (both empty is identical).
//   - ASCII: exception — compared by content, because Go strings do not expose
//     their data pointer without unsafe. This is an approximation for now; in
//     stage 6 it becomes strict (pointer, length) identity.
func identical(a, b Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ka := a.kind()
	if ka != b.kind() {
		return false
	}
	switch ka {
	case kindUndefined, kindNull:
		return true
	case kindBool:
		return a.(valueBool) == b.(valueBool)
	case kindInt:
		return a.(valueInt) == b.(valueInt)
	case kindFloat:
		// Pure bit comparison. The engine normalizes NaN to the single _NaN in
		// floatToValue, so ordinary NaNs are bit-identical to each other; a NaN
		// with a different payload is not bit-identical and is not treated as such.
		return math.Float64bits(float64(a.(valueFloat))) == math.Float64bits(float64(b.(valueFloat)))
	case kindObject:
		return a.(*Object) == b.(*Object)
	case kindSymbol:
		return a.(*Symbol) == b.(*Symbol)
	case kindBigInt:
		return a.(*valueBigInt) == b.(*valueBigInt)
	case kindProperty:
		return a.(*valueProperty) == b.(*valueProperty)
	case kindConcat:
		return a.(*concatString) == b.(*concatString)
	case kindImported:
		return a.(*importedString) == b.(*importedString)
	case kindASCII:
		return a.(asciiString) == b.(asciiString)
	case kindUnicode:
		x, y := a.(unicodeString), b.(unicodeString)
		return len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0])
	case kindUnresolved:
		return a.(valueUnresolved) == b.(valueUnresolved)
	}
	return false
}
