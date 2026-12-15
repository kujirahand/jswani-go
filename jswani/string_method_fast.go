package jswani

import (
	"math"
	"unicode/utf16"

	"github.com/kujirahand/jswani-go/unistring"
)

// Direct dispatch for standard String.prototype methods (Issue #150).
//
// A method call on a primitive string whose callee resolves (through
// the string inline cache) to one of the standard String.prototype
// method objects can run the method body directly: the generic path
// spends most of its time on callee resolution, context push/pop and
// FunctionCall plumbing, while the bodies themselves are a few
// nanoseconds. The identity table below maps each standard method
// object of this Runtime to a kind; a call whose resolved callee is
// not in the table (replaced, deleted, user-defined, a getter, ...)
// never reaches this code and takes the generic path unchanged.
//
// The direct bodies mirror the corresponding stringproto_*
// implementations statement for statement, restricted to argument
// shapes whose conversions are side-effect free: position arguments
// must be int/float/undefined (ToInteger on those kinds is pure) and
// search arguments must already be strings. Anything else reports
// not-handled and the caller falls back to the generic call, which
// performs the full conversions (including the TypeError that
// startsWith/includes/endsWith owe a RegExp argument).

type strMethodKind uint8

const (
	strMethodNone strMethodKind = iota
	strMethodCharCodeAt
	strMethodCharAt
	strMethodCodePointAt
	strMethodAt
	strMethodIndexOf
	strMethodLastIndexOf
	strMethodIncludes
	strMethodStartsWith
	strMethodEndsWith
	strMethodSlice
	strMethodSubstring
	strMethodTrim
	strMethodTrimStart
	strMethodTrimEnd
	strMethodToUpperCase
	strMethodToLowerCase
)

// strMethodNameKinds lists the String.prototype properties whose
// standard values the direct dispatch supports. toLocaleUpperCase and
// toLocaleLowerCase share the toUpperCase/toLowerCase implementations
// in this engine, so they map to the same kinds. trimLeft/trimRight
// are the same objects as trimStart/trimEnd.
var strMethodNameKinds = []struct {
	name unistring.String
	kind strMethodKind
}{
	{"at", strMethodAt},
	{"charAt", strMethodCharAt},
	{"charCodeAt", strMethodCharCodeAt},
	{"codePointAt", strMethodCodePointAt},
	{"endsWith", strMethodEndsWith},
	{"includes", strMethodIncludes},
	{"indexOf", strMethodIndexOf},
	{"lastIndexOf", strMethodLastIndexOf},
	{"slice", strMethodSlice},
	{"startsWith", strMethodStartsWith},
	{"substring", strMethodSubstring},
	{"toLocaleLowerCase", strMethodToLowerCase},
	{"toLocaleUpperCase", strMethodToUpperCase},
	{"toLowerCase", strMethodToLowerCase},
	{"toUpperCase", strMethodToUpperCase},
	{"trim", strMethodTrim},
	{"trimEnd", strMethodTrimEnd},
	{"trimLeft", strMethodTrimStart},
	{"trimRight", strMethodTrimEnd},
	{"trimStart", strMethodTrimStart},
}

// strMethodNameSet is the compile-time view of strMethodNameKinds,
// used by the call fusion to decide which method names are worth
// fusing for.
var strMethodNameSet = func() map[unistring.String]bool {
	m := make(map[unistring.String]bool, len(strMethodNameKinds))
	for _, e := range strMethodNameKinds {
		m[e.name] = true
	}
	return m
}()

// buildStrMethodTable snapshots the standard method objects of this
// Runtime's String.prototype into the identity table. It runs once,
// when the prototype is created.
func (r *Runtime) buildStrMethodTable() {
	proto := r.global.StringPrototype
	m := make(map[*Object]strMethodKind, len(strMethodNameKinds))
	for _, e := range strMethodNameKinds {
		v := proto.self.getStr(e.name, Value{})
		if obj, ok := asObject(v); ok {
			m[obj] = e.kind
		}
	}
	r.strMethodTable = m
}

// strMethodKindOf reports the direct-dispatch kind of a callee, or
// false when the callee is not one of the standard method objects.
func (r *Runtime) strMethodKindOf(callee Value) (strMethodKind, bool) {
	obj, ok := asObject(callee)
	if !ok || r.strMethodTable == nil {
		return strMethodNone, false
	}
	kind, ok := r.strMethodTable[obj]
	return kind, ok
}

// strMethodArg returns the i-th call argument, or undefined when the
// call passed fewer arguments, exactly like FunctionCall.Argument.
func strMethodArg(args []Value, i int) Value {
	if i < len(args) {
		return args[i]
	}
	return _undefined
}

// strPosArg converts a position argument with ToInteger, restricted
// to the kinds whose conversion cannot run user code (numbers and
// undefined). ok is false for every other kind.
func strPosArg(v Value) (int64, bool) {
	if _, ok := asInt(v); ok {
		return v.ToInteger(), true
	}
	if _, ok := asFloat(v); ok {
		return v.ToInteger(), true
	}
	if isUndefinedValue(v) {
		return v.ToInteger(), true
	}
	return 0, false
}

// strPosArgNumber converts a position argument the way indexOf and
// lastIndexOf do: ToNumber first, then ToInteger. Same kind
// restriction as strPosArg (undefined becomes NaN, then 0, or the
// string length for lastIndexOf's NaN rule, applied by the caller).
func strPosArgNumber(v Value) (int64, bool) {
	if _, ok := asInt(v); ok {
		return v.ToNumber().ToInteger(), true
	}
	if _, ok := asFloat(v); ok {
		return v.ToNumber().ToInteger(), true
	}
	if isUndefinedValue(v) {
		return v.ToNumber().ToInteger(), true
	}
	return 0, false
}

// callStringMethod runs the standard method kind on the string
// receiver recv with the given arguments. handled is false when an
// argument shape is outside the side-effect-free subset; the caller
// must then perform the generic call instead. No user code can run
// on the handled path, and nothing observable has happened when
// handled is false.
func (r *Runtime) callStringMethod(kind strMethodKind, recv Value, args []Value) (result Value, handled bool) {
	s := recv.toString()
	switch kind {
	case strMethodCharCodeAt:
		pos, ok := strPosArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		if pos < 0 || pos >= int64(s.Length()) {
			return _NaN, true
		}
		return intToValue(int64(s.CharAt(toIntStrict(pos)) & 0xFFFF)), true
	case strMethodCharAt:
		pos, ok := strPosArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		if pos < 0 || pos >= int64(s.Length()) {
			return valStr(stringEmpty), true
		}
		return valStr(s.Substring(toIntStrict(pos), toIntStrict(pos)+1)), true
	case strMethodCodePointAt:
		p, ok := strPosArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		size := s.Length()
		if p < 0 || p >= int64(size) {
			return _undefined, true
		}
		pos := toIntStrict(p)
		first := s.CharAt(pos)
		if isUTF16FirstSurrogate(first) {
			pos++
			if pos < size {
				second := s.CharAt(pos)
				if isUTF16SecondSurrogate(second) {
					return intToValue(int64(utf16.DecodeRune(rune(first), rune(second)))), true
				}
			}
		}
		return intToValue(int64(first & 0xFFFF)), true
	case strMethodAt:
		pos, ok := strPosArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		length := int64(s.Length())
		if pos < 0 {
			pos = length + pos
		}
		if pos >= length || pos < 0 {
			return _undefined, true
		}
		return valStr(s.Substring(toIntStrict(pos), toIntStrict(pos)+1)), true
	case strMethodIndexOf:
		target, ok := asString(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		pos, ok := strPosArgNumber(strMethodArg(args, 1))
		if !ok {
			return Value{}, false
		}
		if pos < 0 {
			pos = 0
		} else {
			l := int64(s.Length())
			if pos > l {
				pos = l
			}
		}
		return intToValue(int64(s.index(target, toIntStrict(pos)))), true
	case strMethodLastIndexOf:
		target, ok := asString(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		posArg := strMethodArg(args, 1)
		var numPos Value
		if _, ok := asInt(posArg); ok {
			numPos = posArg
		} else if _, ok := asFloat(posArg); ok {
			numPos = posArg
		} else if isUndefinedValue(posArg) {
			numPos = _NaN
		} else {
			return Value{}, false
		}
		var pos int64
		if f, ok := asFloat(numPos); ok && math.IsNaN(f) {
			pos = int64(s.Length())
		} else {
			pos = numPos.ToInteger()
			if pos < 0 {
				pos = 0
			} else {
				l := int64(s.Length())
				if pos > l {
					pos = l
				}
			}
		}
		return intToValue(int64(s.lastIndex(target, toIntStrict(pos)))), true
	case strMethodIncludes:
		searchStr, ok := asString(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		var pos int64
		if posArg := strMethodArg(args, 1); !isUndefinedValue(posArg) {
			p, ok := strPosArg(posArg)
			if !ok {
				return Value{}, false
			}
			pos = p
		}
		start := toIntStrict(min(max(pos, 0), int64(s.Length())))
		if s.index(searchStr, start) != -1 {
			return valueTrue, true
		}
		return valueFalse, true
	case strMethodStartsWith:
		searchStr, ok := asString(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		l := int64(s.Length())
		var pos int64
		if posArg := strMethodArg(args, 1); !isUndefinedValue(posArg) {
			p, ok := strPosArg(posArg)
			if !ok {
				return Value{}, false
			}
			pos = p
		}
		start := toIntStrict(min(max(pos, 0), l))
		searchLength := searchStr.Length()
		if int64(searchLength+start) > l {
			return valueFalse, true
		}
		for i := 0; i < searchLength; i++ {
			if s.CharAt(start+i) != searchStr.CharAt(i) {
				return valueFalse, true
			}
		}
		return valueTrue, true
	case strMethodEndsWith:
		searchStr, ok := asString(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		l := int64(s.Length())
		var pos int64
		if posArg := strMethodArg(args, 1); !isUndefinedValue(posArg) {
			p, ok := strPosArg(posArg)
			if !ok {
				return Value{}, false
			}
			pos = p
		} else {
			pos = l
		}
		end := toIntStrict(min(max(pos, 0), l))
		searchLength := searchStr.Length()
		start := end - searchLength
		if start < 0 {
			return valueFalse, true
		}
		for i := 0; i < searchLength; i++ {
			if s.CharAt(start+i) != searchStr.CharAt(i) {
				return valueFalse, true
			}
		}
		return valueTrue, true
	case strMethodSlice:
		l := int64(s.Length())
		start, ok := strPosArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		var end int64
		if arg1 := strMethodArg(args, 1); !isUndefinedValue(arg1) {
			e, ok := strPosArg(arg1)
			if !ok {
				return Value{}, false
			}
			end = e
		} else {
			end = l
		}
		if start < 0 {
			start += l
			if start < 0 {
				start = 0
			}
		} else if start > l {
			start = l
		}
		if end < 0 {
			end += l
			if end < 0 {
				end = 0
			}
		} else if end > l {
			end = l
		}
		if end > start {
			return valStr(s.Substring(toIntStrict(start), toIntStrict(end))), true
		}
		return valStr(stringEmpty), true
	case strMethodSubstring:
		l := int64(s.Length())
		intStart, ok := strPosArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		var intEnd int64
		if end := strMethodArg(args, 1); !isUndefinedValue(end) {
			e, ok := strPosArg(end)
			if !ok {
				return Value{}, false
			}
			intEnd = e
		} else {
			intEnd = l
		}
		if intStart < 0 {
			intStart = 0
		} else if intStart > l {
			intStart = l
		}
		if intEnd < 0 {
			intEnd = 0
		} else if intEnd > l {
			intEnd = l
		}
		if intStart > intEnd {
			intStart, intEnd = intEnd, intStart
		}
		return valStr(s.Substring(toIntStrict(intStart), toIntStrict(intEnd))), true
	case strMethodTrim:
		return r.trimString(FunctionCall{This: recv}, true, true), true
	case strMethodTrimStart:
		return r.trimString(FunctionCall{This: recv}, true, false), true
	case strMethodTrimEnd:
		return r.trimString(FunctionCall{This: recv}, false, true), true
	case strMethodToUpperCase:
		return r.stringproto_toUpperCase(FunctionCall{This: recv}), true
	case strMethodToLowerCase:
		return r.stringproto_toLowerCase(FunctionCall{This: recv}), true
	}
	return Value{}, false
}
