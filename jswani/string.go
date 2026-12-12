package jswani

import (
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kujirahand/jswani-go/unistring"
)

const (
	__proto__ = "__proto__"
)

var (
	stringTrue        String = strASCII(asciiString("true"))
	stringFalse       String = strASCII(asciiString("false"))
	stringNull        String = strASCII(asciiString("null"))
	stringUndefined   String = strASCII(asciiString("undefined"))
	stringObjectC     String = strASCII(asciiString("object"))
	stringFunction    String = strASCII(asciiString("function"))
	stringBoolean     String = strASCII(asciiString("boolean"))
	stringString      String = strASCII(asciiString("string"))
	stringSymbol      String = strASCII(asciiString("symbol"))
	stringNumber      String = strASCII(asciiString("number"))
	stringBigInt      String = strASCII(asciiString("bigint"))
	stringNaN         String = strASCII(asciiString("NaN"))
	stringInfinity           = asciiString("Infinity")
	stringNegInfinity        = asciiString("-Infinity")
	stringBound_      String = strASCII(asciiString("bound "))
	stringEmpty       String = strASCII(asciiString(""))

	stringError          String = strASCII(asciiString("Error"))
	stringAggregateError String = strASCII(asciiString("AggregateError"))
	stringTypeError      String = strASCII(asciiString("TypeError"))
	stringReferenceError String = strASCII(asciiString("ReferenceError"))
	stringSyntaxError    String = strASCII(asciiString("SyntaxError"))
	stringRangeError     String = strASCII(asciiString("RangeError"))
	stringEvalError      String = strASCII(asciiString("EvalError"))
	stringURIError       String = strASCII(asciiString("URIError"))
	stringGoError        String = strASCII(asciiString("GoError"))

	stringObjectNull      String = strASCII(asciiString("[object Null]"))
	stringObjectUndefined String = strASCII(asciiString("[object Undefined]"))
	stringInvalidDate     String = strASCII(asciiString("Invalid Date"))
)

type utf16Reader interface {
	readChar() (c uint16, err error)
}

// String represents an ECMAScript string Value. Its internal representation depends on the contents of the
// string, but in any case it is capable of holding any UTF-16 string, either valid or invalid.
// Instances of this type, as any other primitive values, are goroutine-safe and can be passed between runtimes.
// Strings can be created using Runtime.ToValue(goString) or StringFromUTF16.
type String struct {
	Value
}

// stringFromValue wraps a Value known to hold a string payload as a String.
func stringFromValue(v Value) String { return String{v} }

type stringIterObject struct {
	baseObject
	reader io.RuneReader
}

func isUTF16FirstSurrogate(c uint16) bool {
	return c >= 0xD800 && c <= 0xDBFF
}

func isUTF16SecondSurrogate(c uint16) bool {
	return c >= 0xDC00 && c <= 0xDFFF
}

func (si *stringIterObject) nextResult(Value) (Value, bool) {
	if si.reader == nil {
		return _undefined, false
	}
	r, _, err := si.reader.ReadRune()
	if err == io.EOF {
		si.reader = nil
		return _undefined, false
	}
	return valStr(stringFromRune(r)), true
}

func (si *stringIterObject) next() Value {
	value, valid := si.nextResult(Value{})
	return si.val.runtime.createIterResultObject(value, !valid)
}

func stringFromRune(r rune) String {
	if r < utf8.RuneSelf {
		var sb strings.Builder
		sb.WriteByte(byte(r))
		return strASCII(asciiString(sb.String()))
	}
	var sb unicodeStringBuilder
	sb.WriteRune(r)
	return sb.String()
}

func (r *Runtime) createStringIterator(s String) Value {
	o := &Object{runtime: r}

	si := &stringIterObject{
		reader: &lenientUtf16Decoder{utf16Reader: s.utf16Reader()},
	}
	si.class = classObject
	si.val = o
	si.extensible = true
	o.self = si
	si.prototype = r.getStringIteratorPrototype()
	si.init()

	return valObj(o)
}

type stringObject struct {
	baseObject
	value      String
	length     int
	lengthProp valueProperty
}

func newStringValue(s string) String {
	if u := unistring.Scan(s); u != nil {
		return strUnicode(unicodeString(u))
	}
	return strASCII(asciiString(s))
}

func stringValueFromRaw(raw unistring.String) String {
	if b := raw.AsUtf16(); b != nil {
		return strUnicode(unicodeString(b))
	}
	return strASCII(asciiString(raw))
}

func (s *stringObject) init() {
	s.baseObject.init()
	s.setLength()
}

func (s *stringObject) setLength() {
	if !s.value.IsZero() {
		s.length = s.value.Length()
	}
	s.lengthProp.value = intToValue(int64(s.length))
	s._put("length", valProp(&s.lengthProp))
}

func (s *stringObject) hasAndGetStr(name unistring.String, receiver Value) (Value, bool) {
	return s.hasAndGetOwnStr(name, s.getOwnPropStr(name), receiver)
}

func (s *stringObject) getStr(name unistring.String, receiver Value) Value {
	if i := strToGoIdx(name); i >= 0 && i < s.length {
		return s._getIdx(i)
	}
	return s.baseObject.getStr(name, receiver)
}

func (s *stringObject) getIdx(idx valueInt, receiver Value) Value {
	i := int(idx)
	if i >= 0 && i < s.length {
		return s._getIdx(i)
	}
	return s.baseObject.getStr(idx.string(), receiver)
}

func (s *stringObject) getOwnPropStr(name unistring.String) Value {
	if i := strToGoIdx(name); i >= 0 && i < s.length {
		val := s._getIdx(i)
		return valProp(&valueProperty{
			value:      val,
			enumerable: true,
		})
	}

	return s.baseObject.getOwnPropStr(name)
}

func (s *stringObject) getOwnPropIdx(idx valueInt) Value {
	i := int64(idx)
	if i >= 0 {
		if i < int64(s.length) {
			val := s._getIdx(int(i))
			return valProp(&valueProperty{
				value:      val,
				enumerable: true,
			})
		}
		return Value{}
	}

	return s.baseObject.getOwnPropStr(idx.string())
}

func (s *stringObject) _getIdx(idx int) Value {
	return valStr(s.value.Substring(idx, idx+1))
}

func (s *stringObject) setOwnStr(name unistring.String, val Value, throw bool) bool {
	if i := strToGoIdx(name); i >= 0 && i < s.length {
		s.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%d' of a String", i)
		return false
	}

	return s.baseObject.setOwnStr(name, val, throw)
}

func (s *stringObject) setOwnIdx(idx valueInt, val Value, throw bool) bool {
	i := int64(idx)
	if i >= 0 && i < int64(s.length) {
		s.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%d' of a String", i)
		return false
	}

	return s.baseObject.setOwnStr(idx.string(), val, throw)
}

func (s *stringObject) setForeignStr(name unistring.String, val, receiver Value, throw bool) (bool, bool) {
	return s._setForeignStr(name, s.getOwnPropStr(name), val, receiver, throw)
}

func (s *stringObject) setForeignIdx(idx valueInt, val, receiver Value, throw bool) (bool, bool) {
	return s._setForeignIdx(idx, s.getOwnPropIdx(idx), val, receiver, throw)
}

func (s *stringObject) defineOwnPropertyStr(name unistring.String, descr PropertyDescriptor, throw bool) bool {
	if i := strToGoIdx(name); i >= 0 && i < s.length {
		_, ok := s._defineOwnProperty(name, nil, valProp(&valueProperty{enumerable: true}), descr, throw)
		return ok
	}

	return s.baseObject.defineOwnPropertyStr(name, descr, throw)
}

func (s *stringObject) defineOwnPropertyIdx(idx valueInt, descr PropertyDescriptor, throw bool) bool {
	i := int64(idx)
	if i >= 0 && i < int64(s.length) {
		s.val.runtime.typeErrorResult(throw, "Cannot redefine property: %d", i)
		return false
	}

	return s.baseObject.defineOwnPropertyStr(idx.string(), descr, throw)
}

type stringPropIter struct {
	str         String // separate, because obj can be the singleton
	obj         *stringObject
	idx, length int
}

func (i *stringPropIter) next() (propIterItem, iterNextFunc) {
	if i.idx < i.length {
		name := strconv.Itoa(i.idx)
		i.idx++
		return propIterItem{name: valStr(strASCII(asciiString(name))), enumerable: _ENUM_TRUE}, i.next
	}

	return i.obj.baseObject.iterateStringKeys()()
}

func (s *stringObject) iterateStringKeys() iterNextFunc {
	return (&stringPropIter{
		str:    s.value,
		obj:    s,
		length: s.length,
	}).next
}

func (s *stringObject) stringKeys(all bool, accum []Value) []Value {
	for i := 0; i < s.length; i++ {
		accum = append(accum, valStr(strASCII(asciiString(strconv.Itoa(i)))))
	}

	return s.baseObject.stringKeys(all, accum)
}

func (s *stringObject) deleteStr(name unistring.String, throw bool) bool {
	if i := strToGoIdx(name); i >= 0 && i < s.length {
		s.val.runtime.typeErrorResult(throw, "Cannot delete property '%d' of a String", i)
		return false
	}

	return s.baseObject.deleteStr(name, throw)
}

func (s *stringObject) deleteIdx(idx valueInt, throw bool) bool {
	i := int64(idx)
	if i >= 0 && i < int64(s.length) {
		s.val.runtime.typeErrorResult(throw, "Cannot delete property '%d' of a String", i)
		return false
	}

	return s.baseObject.deleteStr(idx.string(), throw)
}

func (s *stringObject) hasOwnPropertyStr(name unistring.String) bool {
	if i := strToGoIdx(name); i >= 0 && i < s.length {
		return true
	}
	return s.baseObject.hasOwnPropertyStr(name)
}

func (s *stringObject) hasOwnPropertyIdx(idx valueInt) bool {
	i := int64(idx)
	if i >= 0 && i < int64(s.length) {
		return true
	}
	return s.baseObject.hasOwnPropertyStr(idx.string())
}

func devirtualizeString(s String) (asciiString, unicodeString) {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value), nil
	case kindUnicode:
		return "", asUnicodePayload(s.Value)
	case kindImported:
		p := asImportedPtr(s.Value)
		p.ensureScanned()
		if p.u != nil {
			return "", p.u
		}
		return asciiString(p.s), nil
	case kindConcat:
		return devirtualizeString(asConcatPtr(s.Value).flatten())
	default:
		panic(unknownStringTypeErr(valStr(s)))
	}
}

func unknownStringTypeErr(v Value) interface{} {
	return newTypeError("Internal bug: unknown string type: %T", v)
}

// StringFromUTF16 creates a string value from an array of UTF-16 code units. The result is a copy, so the initial
// slice can be modified after calling this function (but it must not be modified while the function is running).
// No validation of any kind is performed.
func StringFromUTF16(chars []uint16) String {
	isAscii := true
	for _, c := range chars {
		if c >= utf8.RuneSelf {
			isAscii = false
			break
		}
	}
	if isAscii {
		var sb strings.Builder
		sb.Grow(len(chars))
		for _, c := range chars {
			sb.WriteByte(byte(c))
		}
		return strASCII(asciiString(sb.String()))
	}
	buf := make([]uint16, len(chars)+1)
	buf[0] = unistring.BOM
	copy(buf[1:], chars)
	return strUnicode(unicodeString(buf))
}

// Payload-to-String constructors (issue #37 stage 6).
func strASCII(s asciiString) String       { return String{mkASCII(s)} }
func strUnicode(s unicodeString) String   { return String{mkUnicode(s)} }
func strConcat(s *concatString) String    { return String{mkConcat(s)} }
func strImported(s *importedString) String { return String{mkImported(s)} }
