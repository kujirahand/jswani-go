package jswani

import "math"

// valueKind is the dynamic kind of a Value (issue #37). Value.kind() lives in
// value_repr.go together with the representation.
type valueKind uint8

const (
	// kindEmpty is the zero kind: the zero Value (a missing property, an array
	// hole, "not found").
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

// kindOf returns the kind of v; the zero Value is kindEmpty.
func kindOf(v Value) valueKind { return v.kind() }

// Constructors. valInt and valFloat apply the engine's number normalization
// (intToValue / floatToValue); the raw constructors in value_repr.go do not.

func valInt(i int64) Value     { return intToValue(i) }
func valFloat(f float64) Value { return floatToValue(f) }

func valBool(b bool) Value {
	if b {
		return valueTrue
	}
	return valueFalse
}

func valStr(s String) Value          { return s.Value }
func valObj(o *Object) Value         { return mkObject(o) }
func valSym(s *Symbol) Value         { return mkSymbol(s) }
func valBig(b *valueBigInt) Value    { return mkBigInt(b) }
func valProp(p *valueProperty) Value { return mkProperty(p) }

// Predicates.

func isEmptyValue(v Value) bool     { return v.p == nil && v.bits == 0 }
func isUndefinedValue(v Value) bool { return v.p == anchorOf(kindUndefined) }
func isNullValue(v Value) bool      { return v.p == anchorOf(kindNull) }
func isNullishValue(v Value) bool {
	return isUndefinedValue(v) || isNullValue(v)
}

// isNegZeroValue reports whether v is a float holding -0.
func isNegZeroValue(v Value) bool {
	return v.kind() == kindFloat && v.bits == math.Float64bits(math.Copysign(0, -1))
}

// isFloatZeroValue reports whether v is a float holding +0 or -0. It is
// exactly what comparing a Value against the _negativeZero sentinel means today
// (an IEEE comparison after the kind check), and is deliberately NOT isNegZeroValue: unnormalized
// float +0 values can be produced (e.g. by _inc/_dec on non-int operands
// and by parseFloat), and the key-normalization call sites rely on catching
// both signs so that +0 and -0 hash and compare as the same Map/Set key.
func isFloatZeroValue(v Value) bool {
	return v.kind() == kindFloat && math.Float64frombits(v.bits) == 0
}

// Accessors.

func asObject(v Value) (*Object, bool) {
	if v.kind() != kindObject {
		return nil, false
	}
	return asObjectPtr(v), true
}

func asInt(v Value) (int64, bool) {
	if v.p != anchorOf(kindInt) {
		return 0, false
	}
	return int64(v.bits), true
}

func asFloat(v Value) (float64, bool) {
	if v.p != anchorOf(kindFloat) {
		return 0, false
	}
	return math.Float64frombits(v.bits), true
}

// asString succeeds for any of the four string representations. It is a kind
// check plus a wrap: it never flattens or re-wraps the payload.
func asString(v Value) (String, bool) {
	switch v.kind() {
	case kindASCII, kindUnicode:
		return String{v}, true
	case kindConcat, kindImported:
		if v.p == nil {
			return String{}, false
		}
		return String{v}, true
	}
	return String{}, false
}

func asProp(v Value) (*valueProperty, bool) {
	if v.kind() != kindProperty {
		return nil, false
	}
	return asPropertyPtr(v), true
}

// asMappedProperty succeeds only for a *mappedProperty (kindProperty with the
// mapped flag).
func asMappedProperty(v Value) (*mappedProperty, bool) {
	if !isMappedProperty(v) {
		return nil, false
	}
	return asMappedPropertyPtr(v), true
}

// asYieldMarker succeeds only for a *yieldMarker. A yieldMarker has kind null,
// so kindOf cannot tell it apart from a plain null.
func asYieldMarker(v Value) (*yieldMarker, bool) {
	m := asYieldPtr(v)
	return m, m != nil
}

// asBigInt succeeds only for a BigInt value.
func asBigInt(v Value) (*valueBigInt, bool) {
	if v.kind() != kindBigInt {
		return nil, false
	}
	return asBigIntPtr(v), true
}

// asSymbol succeeds only for a Symbol value.
func asSymbol(v Value) (*Symbol, bool) {
	if v.kind() != kindSymbol {
		return nil, false
	}
	return asSymbolPtr(v), true
}

// asBool succeeds only for a Boolean value and returns its Go bool.
func asBool(v Value) (bool, bool) {
	if v.p != anchorOf(kindBool) {
		return false, false
	}
	return v.bits != 0, true
}

// identical reports representation identity: true only for values that are
// bit-identical in the tagged struct (with the ASCII string exception below).
// It never panics.
//
// Identity per kind:
//   - Object, Symbol, BigInt, Property, Concat, Imported: pointer identity
//     (a typed nil pointer is identical to another typed nil of the same kind,
//     but not to the zero Value).
//   - Float: bit identity. NaN is normalized to a single bit pattern, so
//     ordinary NaNs are identical; -0 and +0 are not.
//   - Int, Bool: value identity.
//   - Undefined, Null: identical by kind alone.
//   - Unresolved: same referent (r, ref) and same variant.
//   - Unicode: same data pointer and same length (both empty is identical).
//   - ASCII: same (pointer, length), falling back to a content comparison when
//     the pointers differ (equal-content strings are identical).
func identical(a, b Value) bool {
	ka := a.kind()
	if ka != b.kind() {
		return false
	}
	switch ka {
	case kindEmpty, kindUndefined, kindNull:
		return true
	case kindBool, kindInt, kindFloat:
		return a.bits == b.bits
	case kindASCII:
		if a.bits != b.bits {
			return false
		}
		return a.p == b.p || asASCIIPayload(a) == asASCIIPayload(b)
	case kindUnresolved:
		if a.bits != b.bits {
			return false
		}
		return a.p == b.p || *asUnresolvedPtr(a) == *asUnresolvedPtr(b)
	}
	// Object, Symbol, BigInt, Property, Concat, Imported, Unicode: same
	// pointer word (and for Unicode the same length).
	return a.p == b.p && a.bits == b.bits
}

// IsZero reports whether v is the zero Value (the pre-flip nil Value: a
// missing property, an array hole, "not found").
func (v Value) IsZero() bool { return v.p == nil && v.bits == 0 }

// AsObject returns the *Object held by v, if any.
func (v Value) AsObject() (*Object, bool) { return asObject(v) }

// AsString returns the String held by v, if any.
func (v Value) AsString() (String, bool) { return asString(v) }

// Val returns o as a Value.
func (o *Object) Val() Value { return mkObject(o) }

// mustObject returns v's *Object or panics. It mirrors the pre-flip type
// assertion `v.(*Object)`, whose panic was the failure behaviour at a few
// call sites where the assertion itself is the check (stage 3 residuals).
func mustObject(v Value) *Object {
	if o, ok := asObject(v); ok {
		return o
	}
	panic("interface conversion: jswani.Value is not an Object")
}

// mustBigInt returns v's *valueBigInt or panics, mirroring the pre-flip
// type assertion (see mustObject).
func mustBigInt(v Value) *valueBigInt {
	if b, ok := asBigInt(v); ok {
		return b
	}
	panic("interface conversion: jswani.Value is not a BigInt")
}
