package jswani

import (
	"math"
	"unsafe"
)

// Value represents an ECMAScript value (issue #37, representation 2-E).
//
// It is a 16-byte struct of one pointer word and one number word:
//
//   - scalar kinds (undefined, null, bool, int, float): p points at a sentinel
//     inside kindAnchor, bits holds the payload;
//   - empty: the zero value (p == nil, bits == 0);
//   - heap kinds (object, symbol, bigint, concat, imported, property,
//     unresolved): p is the real Go pointer, bits == kind;
//   - ASCII string: p points at the first byte (nil when empty),
//     bits == len<<8 | kind;
//   - unicode string: p points at the first uint16 (nil when empty),
//     bits == len<<8 | kind (len includes the BOM).
//
// Pointers are only ever stored in p and numbers only in bits, so the GC sees
// every reference. Never build a pointer from bits and never do arithmetic on
// p. This file is the only place that uses unsafe for the representation.
//
// Value is not comparable: == is a compile error. Use identical(), SameAs,
// StrictEquals or the kind predicates instead.
//
// Export returns a "plain" Go value which type depends on the type of the Value.
//
// For integer numbers it's int64.
//
// For any other numbers (including Infinities, NaN and negative zero) it's float64.
//
// For string it's a string. Note that unicode strings are converted into UTF-8 with invalid code points replaced with utf8.RuneError.
//
// For boolean it's bool.
//
// For null and undefined it's nil.
//
// For Object it depends on the Object type, see Object.Export() for more details.
type Value struct {
	_    [0]func()
	p    unsafe.Pointer
	bits uint64
}

// kindAnchor provides the sentinel addresses of the scalar kinds.
var kindAnchor [8]byte

func anchorOf(k valueKind) unsafe.Pointer { return unsafe.Pointer(&kindAnchor[k]) }

// bits flags (above the kind byte) for variants that share a kind.
const (
	flagMapped = 1 << 8 // kindProperty holding a *mappedProperty
	flagMember = 1 << 8 // kindUnresolved holding a member (property) reference
)

// kind reports the kind of v.
func (v Value) kind() valueKind {
	// pointer->uintptr is only used for comparison, never converted back.
	if d := uintptr(v.p) - uintptr(unsafe.Pointer(&kindAnchor)); d < uintptr(len(kindAnchor)) {
		return valueKind(d)
	}
	return valueKind(v.bits & 0xff)
}

func (v Value) check(k valueKind) {
	if reprCheck && v.kind() != k {
		reprCheckFail(v, k)
	}
}

// Raw constructors: no normalization.

func valIntRaw(i int64) Value {
	return Value{p: anchorOf(kindInt), bits: uint64(i)}
}

func valFloatRaw(f float64) Value {
	return Value{p: anchorOf(kindFloat), bits: math.Float64bits(f)}
}

func valBoolRaw(b bool) Value {
	v := Value{p: anchorOf(kindBool)}
	if b {
		v.bits = 1
	}
	return v
}

func valUndefinedRaw() Value { return Value{p: anchorOf(kindUndefined)} }
func valNullRaw() Value      { return Value{p: anchorOf(kindNull)} }

func mkObject(o *Object) Value {
	return Value{p: unsafe.Pointer(o), bits: uint64(kindObject)}
}

func mkSymbol(s *Symbol) Value {
	return Value{p: unsafe.Pointer(s), bits: uint64(kindSymbol)}
}

func mkBigInt(b *valueBigInt) Value {
	return Value{p: unsafe.Pointer(b), bits: uint64(kindBigInt)}
}

func mkConcat(s *concatString) Value {
	return Value{p: unsafe.Pointer(s), bits: uint64(kindConcat)}
}

func mkImported(s *importedString) Value {
	return Value{p: unsafe.Pointer(s), bits: uint64(kindImported)}
}

func mkProperty(p *valueProperty) Value {
	return Value{p: unsafe.Pointer(p), bits: uint64(kindProperty)}
}

// mkMappedProperty stores a *mappedProperty. mappedProperty embeds valueProperty
// as its first field, so the pointer is also a valid *valueProperty.
func mkMappedProperty(p *mappedProperty) Value {
	return Value{p: unsafe.Pointer(p), bits: uint64(kindProperty) | flagMapped}
}

func mkUnresolved(u *valueUnresolved, member bool) Value {
	v := Value{p: unsafe.Pointer(u), bits: uint64(kindUnresolved)}
	if member {
		v.bits |= flagMember
	}
	return v
}

// mkYield stores a *yieldMarker. It has kind null (a yieldMarker embeds
// valueNull) but, unlike plain null, carries its pointer in p.
func mkYield(y *yieldMarker) Value {
	return Value{p: unsafe.Pointer(y), bits: uint64(kindNull)}
}

func mkASCII(s asciiString) Value {
	if len(s) == 0 {
		return Value{bits: uint64(kindASCII)}
	}
	return Value{p: unsafe.Pointer(unsafe.StringData(string(s))), bits: uint64(len(s))<<8 | uint64(kindASCII)}
}

func mkUnicode(u unicodeString) Value {
	if len(u) == 0 {
		return Value{bits: uint64(kindUnicode)}
	}
	return Value{p: unsafe.Pointer(unsafe.SliceData(u)), bits: uint64(len(u))<<8 | uint64(kindUnicode)}
}

// Unchecked accessors (kind-verified under the jswani_reprcheck build tag).

func asIntRaw(v Value) int64 {
	v.check(kindInt)
	return int64(v.bits)
}

func asFloatRaw(v Value) float64 {
	v.check(kindFloat)
	return math.Float64frombits(v.bits)
}

func asBoolRaw(v Value) bool {
	v.check(kindBool)
	return v.bits != 0
}

func asObjectPtr(v Value) *Object {
	v.check(kindObject)
	return (*Object)(v.p)
}

func asSymbolPtr(v Value) *Symbol {
	v.check(kindSymbol)
	return (*Symbol)(v.p)
}

func asBigIntPtr(v Value) *valueBigInt {
	v.check(kindBigInt)
	return (*valueBigInt)(v.p)
}

func asConcatPtr(v Value) *concatString {
	v.check(kindConcat)
	return (*concatString)(v.p)
}

func asImportedPtr(v Value) *importedString {
	v.check(kindImported)
	return (*importedString)(v.p)
}

func asPropertyPtr(v Value) *valueProperty {
	v.check(kindProperty)
	return (*valueProperty)(v.p)
}

func isMappedProperty(v Value) bool {
	return v.kind() == kindProperty && v.bits&flagMapped != 0
}

func asMappedPropertyPtr(v Value) *mappedProperty {
	v.check(kindProperty)
	return (*mappedProperty)(v.p)
}

func asUnresolvedPtr(v Value) *valueUnresolved {
	v.check(kindUnresolved)
	return (*valueUnresolved)(v.p)
}

func isMemberUnresolved(v Value) bool {
	return v.kind() == kindUnresolved && v.bits&flagMember != 0
}

// asYieldPtr returns the *yieldMarker of a marker value, or nil for any other
// value (plain null carries a kindAnchor sentinel in p).
func asYieldPtr(v Value) *yieldMarker {
	if v.p == nil || v.kind() != kindNull {
		return nil
	}
	if d := uintptr(v.p) - uintptr(unsafe.Pointer(&kindAnchor)); d < uintptr(len(kindAnchor)) {
		return nil
	}
	return (*yieldMarker)(v.p)
}

func asASCIIPayload(v Value) asciiString {
	v.check(kindASCII)
	return asciiString(unsafe.String((*byte)(v.p), int(v.bits>>8)))
}

func asUnicodePayload(v Value) unicodeString {
	v.check(kindUnicode)
	return unicodeString(unsafe.Slice((*uint16)(v.p), int(v.bits>>8)))
}

// sameDataWord reports whether a and b hold the same pointer word (and for
// strings, with the same length word).
func sameDataWord(a, b Value) bool { return a.p == b.p && a.bits == b.bits }

// mkUnresolvedValue stores a copy of u (the pre-flip representation held
// valueUnresolved by value; the copy keeps that semantics).
func mkUnresolvedValue(u valueUnresolved) Value {
	return Value{p: unsafe.Pointer(&u), bits: uint64(kindUnresolved)}
}

// mkMemberUnresolvedValue stores a member reference; only the embedded
// valueUnresolved is referenced, with the member flag set.
func mkMemberUnresolvedValue(m memberUnresolved) Value {
	return Value{p: unsafe.Pointer(&m.valueUnresolved), bits: uint64(kindUnresolved) | flagMember}
}
