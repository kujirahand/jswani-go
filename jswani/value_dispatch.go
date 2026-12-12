package jswani

import (
	"hash/maphash"
	"reflect"

	"github.com/kujirahand/jswani-go/unistring"
)

// Code generated from the per-kind payload implementations. Each method
// switches on the kind and delegates to the payload type's own method
// (issue #37 stage 6). The per-kind semantics live in value.go and
// string_*.go; this file is only the dispatch layer.

// Dispatch methods: each switches on the kind and delegates to the per-kind
// payload implementation.
func (v Value) ToInteger() int64 {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).ToInteger()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).ToInteger()
	case kindASCII:
		return asASCIIPayload(v).ToInteger()
	case kindObject:
		return asObjectPtr(v).ToInteger()
	case kindUnicode:
		return asUnicodePayload(v).ToInteger()
	case kindConcat:
		return asConcatPtr(v).ToInteger()
	case kindImported:
		return asImportedPtr(v).ToInteger()
	case kindBool:
		return valueBool(asBoolRaw(v)).ToInteger()
	case kindUndefined:
		return valueUndefined{}.ToInteger()
	case kindNull:
		return valueNull{}.ToInteger()
	case kindSymbol:
		return asSymbolPtr(v).ToInteger()
	case kindBigInt:
		return asBigIntPtr(v).ToInteger()
	case kindProperty:
		return asPropertyPtr(v).ToInteger()
	case kindUnresolved:
		return asUnresolvedPtr(v).ToInteger()
	}
	panic("jswani: ToInteger called on an invalid Value")
}

func (v Value) toString() String {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).toString()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).toString()
	case kindASCII:
		return asASCIIPayload(v).toString()
	case kindObject:
		return asObjectPtr(v).toString()
	case kindUnicode:
		return asUnicodePayload(v).toString()
	case kindConcat:
		return asConcatPtr(v).toString()
	case kindImported:
		return asImportedPtr(v).toString()
	case kindBool:
		return valueBool(asBoolRaw(v)).toString()
	case kindUndefined:
		return valueUndefined{}.toString()
	case kindNull:
		return valueNull{}.toString()
	case kindSymbol:
		return asSymbolPtr(v).toString()
	case kindBigInt:
		return asBigIntPtr(v).toString()
	case kindProperty:
		return asPropertyPtr(v).toString()
	case kindUnresolved:
		return asUnresolvedPtr(v).toString()
	}
	panic("jswani: toString called on an invalid Value")
}

func (v Value) string() unistring.String {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).string()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).string()
	case kindASCII:
		return asASCIIPayload(v).string()
	case kindObject:
		return asObjectPtr(v).string()
	case kindUnicode:
		return asUnicodePayload(v).string()
	case kindConcat:
		return asConcatPtr(v).string()
	case kindImported:
		return asImportedPtr(v).string()
	case kindBool:
		return valueBool(asBoolRaw(v)).string()
	case kindUndefined:
		return valueUndefined{}.string()
	case kindNull:
		return valueNull{}.string()
	case kindSymbol:
		return asSymbolPtr(v).string()
	case kindBigInt:
		return asBigIntPtr(v).string()
	case kindProperty:
		return asPropertyPtr(v).string()
	case kindUnresolved:
		return asUnresolvedPtr(v).string()
	}
	panic("jswani: string called on an invalid Value")
}

func (v Value) ToString() Value {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).ToString()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).ToString()
	case kindASCII:
		return asASCIIPayload(v).ToString()
	case kindObject:
		return asObjectPtr(v).ToString()
	case kindUnicode:
		return asUnicodePayload(v).ToString()
	case kindConcat:
		return asConcatPtr(v).ToString()
	case kindImported:
		return asImportedPtr(v).ToString()
	case kindBool:
		return valueBool(asBoolRaw(v)).ToString()
	case kindUndefined:
		return valueUndefined{}.ToString()
	case kindNull:
		return valueNull{}.ToString()
	case kindSymbol:
		return asSymbolPtr(v).ToString()
	case kindBigInt:
		return asBigIntPtr(v).ToString()
	case kindProperty:
		return asPropertyPtr(v).ToString()
	case kindUnresolved:
		return asUnresolvedPtr(v).ToString()
	}
	panic("jswani: ToString called on an invalid Value")
}

func (v Value) String() string {
	if v.kind() == kindEmpty {
		// Matches the fmt output of a nil Value interface before the flip.
		return "<nil>"
	}
	if y := asYieldPtr(v); y != nil {
		return y.String()
	}
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).String()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).String()
	case kindASCII:
		return asASCIIPayload(v).String()
	case kindObject:
		return asObjectPtr(v).String()
	case kindUnicode:
		return asUnicodePayload(v).String()
	case kindConcat:
		return asConcatPtr(v).String()
	case kindImported:
		return asImportedPtr(v).String()
	case kindBool:
		return valueBool(asBoolRaw(v)).String()
	case kindUndefined:
		return valueUndefined{}.String()
	case kindNull:
		return valueNull{}.String()
	case kindSymbol:
		return asSymbolPtr(v).String()
	case kindBigInt:
		return asBigIntPtr(v).String()
	case kindProperty:
		return asPropertyPtr(v).String()
	case kindUnresolved:
		return asUnresolvedPtr(v).String()
	}
	panic("jswani: String called on an invalid Value")
}

func (v Value) ToFloat() float64 {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).ToFloat()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).ToFloat()
	case kindASCII:
		return asASCIIPayload(v).ToFloat()
	case kindObject:
		return asObjectPtr(v).ToFloat()
	case kindUnicode:
		return asUnicodePayload(v).ToFloat()
	case kindConcat:
		return asConcatPtr(v).ToFloat()
	case kindImported:
		return asImportedPtr(v).ToFloat()
	case kindBool:
		return valueBool(asBoolRaw(v)).ToFloat()
	case kindUndefined:
		return valueUndefined{}.ToFloat()
	case kindNull:
		return valueNull{}.ToFloat()
	case kindSymbol:
		return asSymbolPtr(v).ToFloat()
	case kindBigInt:
		return asBigIntPtr(v).ToFloat()
	case kindProperty:
		return asPropertyPtr(v).ToFloat()
	case kindUnresolved:
		return asUnresolvedPtr(v).ToFloat()
	}
	panic("jswani: ToFloat called on an invalid Value")
}

func (v Value) ToNumber() Value {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).ToNumber()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).ToNumber()
	case kindASCII:
		return asASCIIPayload(v).ToNumber()
	case kindObject:
		return asObjectPtr(v).ToNumber()
	case kindUnicode:
		return asUnicodePayload(v).ToNumber()
	case kindConcat:
		return asConcatPtr(v).ToNumber()
	case kindImported:
		return asImportedPtr(v).ToNumber()
	case kindBool:
		return valueBool(asBoolRaw(v)).ToNumber()
	case kindUndefined:
		return valueUndefined{}.ToNumber()
	case kindNull:
		return valueNull{}.ToNumber()
	case kindSymbol:
		return asSymbolPtr(v).ToNumber()
	case kindBigInt:
		return asBigIntPtr(v).ToNumber()
	case kindProperty:
		return asPropertyPtr(v).ToNumber()
	case kindUnresolved:
		return asUnresolvedPtr(v).ToNumber()
	}
	panic("jswani: ToNumber called on an invalid Value")
}

func (v Value) ToBoolean() bool {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).ToBoolean()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).ToBoolean()
	case kindASCII:
		return asASCIIPayload(v).ToBoolean()
	case kindObject:
		return asObjectPtr(v).ToBoolean()
	case kindUnicode:
		return asUnicodePayload(v).ToBoolean()
	case kindConcat:
		return asConcatPtr(v).ToBoolean()
	case kindImported:
		return asImportedPtr(v).ToBoolean()
	case kindBool:
		return valueBool(asBoolRaw(v)).ToBoolean()
	case kindUndefined:
		return valueUndefined{}.ToBoolean()
	case kindNull:
		return valueNull{}.ToBoolean()
	case kindSymbol:
		return asSymbolPtr(v).ToBoolean()
	case kindBigInt:
		return asBigIntPtr(v).ToBoolean()
	case kindProperty:
		return asPropertyPtr(v).ToBoolean()
	case kindUnresolved:
		return asUnresolvedPtr(v).ToBoolean()
	}
	panic("jswani: ToBoolean called on an invalid Value")
}

func (v Value) ToObject(r *Runtime) *Object {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).ToObject(r)
	case kindFloat:
		return valueFloat(asFloatRaw(v)).ToObject(r)
	case kindASCII:
		return asASCIIPayload(v).ToObject(r)
	case kindObject:
		return asObjectPtr(v).ToObject(r)
	case kindUnicode:
		return asUnicodePayload(v).ToObject(r)
	case kindConcat:
		return asConcatPtr(v).ToObject(r)
	case kindImported:
		return asImportedPtr(v).ToObject(r)
	case kindBool:
		return valueBool(asBoolRaw(v)).ToObject(r)
	case kindUndefined:
		return valueUndefined{}.ToObject(r)
	case kindNull:
		return valueNull{}.ToObject(r)
	case kindSymbol:
		return asSymbolPtr(v).ToObject(r)
	case kindBigInt:
		return asBigIntPtr(v).ToObject(r)
	case kindProperty:
		return asPropertyPtr(v).ToObject(r)
	case kindUnresolved:
		return asUnresolvedPtr(v).ToObject(r)
	}
	panic("jswani: ToObject called on an invalid Value")
}

func (v Value) SameAs(other Value) bool {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).SameAs(other)
	case kindFloat:
		return valueFloat(asFloatRaw(v)).SameAs(other)
	case kindASCII:
		return asASCIIPayload(v).SameAs(other)
	case kindObject:
		return asObjectPtr(v).SameAs(other)
	case kindUnicode:
		return asUnicodePayload(v).SameAs(other)
	case kindConcat:
		return asConcatPtr(v).SameAs(other)
	case kindImported:
		return asImportedPtr(v).SameAs(other)
	case kindBool:
		return valueBool(asBoolRaw(v)).SameAs(other)
	case kindUndefined:
		return valueUndefined{}.SameAs(other)
	case kindNull:
		return valueNull{}.SameAs(other)
	case kindSymbol:
		return asSymbolPtr(v).SameAs(other)
	case kindBigInt:
		return asBigIntPtr(v).SameAs(other)
	case kindProperty:
		return asPropertyPtr(v).SameAs(other)
	case kindUnresolved:
		return asUnresolvedPtr(v).SameAs(other)
	}
	panic("jswani: SameAs called on an invalid Value")
}

func (v Value) Equals(other Value) bool {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).Equals(other)
	case kindFloat:
		return valueFloat(asFloatRaw(v)).Equals(other)
	case kindASCII:
		return asASCIIPayload(v).Equals(other)
	case kindObject:
		return asObjectPtr(v).Equals(other)
	case kindUnicode:
		return asUnicodePayload(v).Equals(other)
	case kindConcat:
		return asConcatPtr(v).Equals(other)
	case kindImported:
		return asImportedPtr(v).Equals(other)
	case kindBool:
		return valueBool(asBoolRaw(v)).Equals(other)
	case kindUndefined:
		return valueUndefined{}.Equals(other)
	case kindNull:
		return valueNull{}.Equals(other)
	case kindSymbol:
		return asSymbolPtr(v).Equals(other)
	case kindBigInt:
		return asBigIntPtr(v).Equals(other)
	case kindProperty:
		return asPropertyPtr(v).Equals(other)
	case kindUnresolved:
		return asUnresolvedPtr(v).Equals(other)
	}
	panic("jswani: Equals called on an invalid Value")
}

func (v Value) StrictEquals(other Value) bool {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).StrictEquals(other)
	case kindFloat:
		return valueFloat(asFloatRaw(v)).StrictEquals(other)
	case kindASCII:
		return asASCIIPayload(v).StrictEquals(other)
	case kindObject:
		return asObjectPtr(v).StrictEquals(other)
	case kindUnicode:
		return asUnicodePayload(v).StrictEquals(other)
	case kindConcat:
		return asConcatPtr(v).StrictEquals(other)
	case kindImported:
		return asImportedPtr(v).StrictEquals(other)
	case kindBool:
		return valueBool(asBoolRaw(v)).StrictEquals(other)
	case kindUndefined:
		return valueUndefined{}.StrictEquals(other)
	case kindNull:
		return valueNull{}.StrictEquals(other)
	case kindSymbol:
		return asSymbolPtr(v).StrictEquals(other)
	case kindBigInt:
		return asBigIntPtr(v).StrictEquals(other)
	case kindProperty:
		return asPropertyPtr(v).StrictEquals(other)
	case kindUnresolved:
		return asUnresolvedPtr(v).StrictEquals(other)
	}
	panic("jswani: StrictEquals called on an invalid Value")
}

func (v Value) Export() interface{} {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).Export()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).Export()
	case kindASCII:
		return asASCIIPayload(v).Export()
	case kindObject:
		return asObjectPtr(v).Export()
	case kindUnicode:
		return asUnicodePayload(v).Export()
	case kindConcat:
		return asConcatPtr(v).Export()
	case kindImported:
		return asImportedPtr(v).Export()
	case kindBool:
		return valueBool(asBoolRaw(v)).Export()
	case kindUndefined:
		return valueUndefined{}.Export()
	case kindNull:
		return valueNull{}.Export()
	case kindSymbol:
		return asSymbolPtr(v).Export()
	case kindBigInt:
		return asBigIntPtr(v).Export()
	case kindProperty:
		return asPropertyPtr(v).Export()
	case kindUnresolved:
		return asUnresolvedPtr(v).Export()
	}
	panic("jswani: Export called on an invalid Value")
}

func (v Value) ExportType() reflect.Type {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).ExportType()
	case kindFloat:
		return valueFloat(asFloatRaw(v)).ExportType()
	case kindASCII:
		return asASCIIPayload(v).ExportType()
	case kindObject:
		return asObjectPtr(v).ExportType()
	case kindUnicode:
		return asUnicodePayload(v).ExportType()
	case kindConcat:
		return asConcatPtr(v).ExportType()
	case kindImported:
		return asImportedPtr(v).ExportType()
	case kindBool:
		return valueBool(asBoolRaw(v)).ExportType()
	case kindUndefined:
		return valueUndefined{}.ExportType()
	case kindNull:
		return valueNull{}.ExportType()
	case kindSymbol:
		return asSymbolPtr(v).ExportType()
	case kindBigInt:
		return asBigIntPtr(v).ExportType()
	case kindProperty:
		return asPropertyPtr(v).ExportType()
	case kindUnresolved:
		return asUnresolvedPtr(v).ExportType()
	}
	panic("jswani: ExportType called on an invalid Value")
}

func (v Value) baseObject(r *Runtime) *Object {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).baseObject(r)
	case kindFloat:
		return valueFloat(asFloatRaw(v)).baseObject(r)
	case kindASCII:
		return asASCIIPayload(v).baseObject(r)
	case kindObject:
		return asObjectPtr(v).baseObject(r)
	case kindUnicode:
		return asUnicodePayload(v).baseObject(r)
	case kindConcat:
		return asConcatPtr(v).baseObject(r)
	case kindImported:
		return asImportedPtr(v).baseObject(r)
	case kindBool:
		return valueBool(asBoolRaw(v)).baseObject(r)
	case kindUndefined:
		return valueUndefined{}.baseObject(r)
	case kindNull:
		return valueNull{}.baseObject(r)
	case kindSymbol:
		return asSymbolPtr(v).baseObject(r)
	case kindBigInt:
		return asBigIntPtr(v).baseObject(r)
	case kindProperty:
		return asPropertyPtr(v).baseObject(r)
	case kindUnresolved:
		return asUnresolvedPtr(v).baseObject(r)
	}
	panic("jswani: baseObject called on an invalid Value")
}

func (v Value) hash(hasher *maphash.Hash) uint64 {
	switch v.kind() {
	case kindInt:
		return valueInt(asIntRaw(v)).hash(hasher)
	case kindFloat:
		return valueFloat(asFloatRaw(v)).hash(hasher)
	case kindASCII:
		return asASCIIPayload(v).hash(hasher)
	case kindObject:
		return asObjectPtr(v).hash(hasher)
	case kindUnicode:
		return asUnicodePayload(v).hash(hasher)
	case kindConcat:
		return asConcatPtr(v).hash(hasher)
	case kindImported:
		return asImportedPtr(v).hash(hasher)
	case kindBool:
		return valueBool(asBoolRaw(v)).hash(hasher)
	case kindUndefined:
		return valueUndefined{}.hash(hasher)
	case kindNull:
		return valueNull{}.hash(hasher)
	case kindSymbol:
		return asSymbolPtr(v).hash(hasher)
	case kindBigInt:
		return asBigIntPtr(v).hash(hasher)
	case kindProperty:
		return asPropertyPtr(v).hash(hasher)
	case kindUnresolved:
		return asUnresolvedPtr(v).hash(hasher)
	}
	panic("jswani: hash called on an invalid Value")
}

