package jswani

import (
	"math"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kujirahand/jswani-go/unistring"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

const WhitespaceChars = " \f\n\r\t\v\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000\ufeff"

func (r *Runtime) collator() *collate.Collator {
	collator := r._collator
	if collator == nil {
		collator = collate.New(language.Und)
		r._collator = collator
	}
	return collator
}

func toString(arg Value) String {
	if s, ok := asString(arg); ok {
		return s
	}
	if s, ok := asSymbol(arg); ok {
		return s.descriptiveString()
	}
	return arg.toString()
}

func (r *Runtime) builtin_String(call FunctionCall) Value {
	if len(call.Arguments) > 0 {
		return valStr(toString(call.Argument(0)))
	}

	return valStr(stringEmpty)
}

func (r *Runtime) _newString(s String, proto *Object) *Object {
	v := &Object{runtime: r}

	o := &stringObject{}
	o.class = classString
	o.val = v
	o.extensible = true
	v.self = o
	o.prototype = proto
	if !s.IsZero() {
		o.value = s
	}
	o.init()
	return v
}

func (r *Runtime) builtin_newString(args []Value, proto *Object) *Object {
	var s String
	if len(args) > 0 {
		s = args[0].toString()
	} else {
		s = stringEmpty
	}
	return r._newString(s, proto)
}

func (r *Runtime) stringproto_toStringValueOf(this Value, funcName string) Value {
	if str, ok := asString(this); ok {
		return valStr(str)
	}
	if obj, ok := asObject(this); ok {
		if strObj, ok := obj.self.(*stringObject); ok {
			return valStr(strObj.value)
		}
		if reflectObj, ok := obj.self.(*objectGoReflect); ok && reflectObj.class == classString {
			if toString := reflectObj.toString; toString != nil {
				return toString()
			}
			if valueOf := reflectObj.valueOf; valueOf != nil {
				return valueOf()
			}
		}
		if obj == r.global.StringPrototype {
			return valStr(stringEmpty)
		}
	}
	r.typeErrorResult(true, "String.prototype.%s is called on incompatible receiver", funcName)
	return Value{}
}

func (r *Runtime) stringproto_toString(call FunctionCall) Value {
	return r.stringproto_toStringValueOf(call.This, "toString")
}

func (r *Runtime) stringproto_valueOf(call FunctionCall) Value {
	return r.stringproto_toStringValueOf(call.This, "valueOf")
}

func (r *Runtime) stringproto_iterator(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	return r.createStringIterator(call.This.toString())
}

func (r *Runtime) string_fromcharcode(call FunctionCall) Value {
	b := make([]byte, len(call.Arguments))
	for i, arg := range call.Arguments {
		chr := toUint16(arg)
		if chr >= utf8.RuneSelf {
			bb := make([]uint16, len(call.Arguments)+1)
			bb[0] = unistring.BOM
			bb1 := bb[1:]
			for j := 0; j < i; j++ {
				bb1[j] = uint16(b[j])
			}
			bb1[i] = chr
			i++
			for j, arg := range call.Arguments[i:] {
				bb1[i+j] = toUint16(arg)
			}
			return valStr(strUnicode(unicodeString(bb)))
		}
		b[i] = byte(chr)
	}

	return valStr(strASCII(asciiString(b)))
}

func (r *Runtime) string_fromcodepoint(call FunctionCall) Value {
	var sb StringBuilder
	for _, arg := range call.Arguments {
		num := arg.ToNumber()
		var c rune
		if numInt, ok := asInt(num); ok {
			if numInt < 0 || numInt > utf8.MaxRune {
				panic(r.newErrorf(r.getRangeError(), "Invalid code point %d", numInt))
			}
			c = rune(numInt)
		} else {
			f := num.ToFloat()
			if f != math.Trunc(f) || f < 0 || f > utf8.MaxRune {
				panic(r.newErrorf(r.getRangeError(), "Invalid code point %s", num))
			}
			c = rune(f)
		}
		sb.WriteRune(c)
	}
	return valStr(sb.String())
}

func (r *Runtime) string_raw(call FunctionCall) Value {
	cooked := call.Argument(0).ToObject(r)
	raw := nilSafe(cooked.self.getStr("raw", Value{})).ToObject(r)
	literalSegments := toLength(raw.self.getStr("length", Value{}))
	if literalSegments <= 0 {
		return valStr(stringEmpty)
	}
	var stringElements StringBuilder
	nextIndex := int64(0)
	numberOfSubstitutions := int64(len(call.Arguments) - 1)
	for {
		nextSeg := nilSafe(raw.self.getIdx(valueInt(nextIndex), Value{})).toString()
		stringElements.WriteString(nextSeg)
		if nextIndex+1 == literalSegments {
			return valStr(stringElements.String())
		}
		if nextIndex < numberOfSubstitutions {
			stringElements.WriteString(nilSafe(call.Arguments[nextIndex+1]).toString())
		}
		nextIndex++
	}
}

func (r *Runtime) stringproto_at(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	pos := call.Argument(0).ToInteger()
	length := int64(s.Length())
	if pos < 0 {
		pos = length + pos
	}
	if pos >= length || pos < 0 {
		return _undefined
	}
	return valStr(s.Substring(int(pos), int(pos+1)))
}

func (r *Runtime) stringproto_charAt(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	pos := call.Argument(0).ToInteger()
	if pos < 0 || pos >= int64(s.Length()) {
		return valStr(stringEmpty)
	}
	return valStr(s.Substring(int(pos), int(pos+1)))
}

func (r *Runtime) stringproto_charCodeAt(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	pos := call.Argument(0).ToInteger()
	if pos < 0 || pos >= int64(s.Length()) {
		return _NaN
	}
	return intToValue(int64(s.CharAt(toIntStrict(pos)) & 0xFFFF))
}

func (r *Runtime) stringproto_codePointAt(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	p := call.Argument(0).ToInteger()
	size := s.Length()
	if p < 0 || p >= int64(size) {
		return _undefined
	}
	pos := toIntStrict(p)
	first := s.CharAt(pos)
	if isUTF16FirstSurrogate(first) {
		pos++
		if pos < size {
			second := s.CharAt(pos)
			if isUTF16SecondSurrogate(second) {
				return intToValue(int64(utf16.DecodeRune(rune(first), rune(second))))
			}
		}
	}
	return intToValue(int64(first & 0xFFFF))
}

func (r *Runtime) stringproto_concat(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	var local [8]String
	strs := local[:]
	if n := len(call.Arguments) + 1; n <= len(local) {
		strs = strs[:n]
	} else {
		strs = make([]String, n)
	}
	a, u := devirtualizeString(call.This.toString())
	allAscii := true
	totalLen := 0
	if u == nil {
		strs[0] = strASCII(a)
		totalLen = len(a)
	} else {
		strs[0] = strUnicode(u)
		totalLen = u.Length()
		allAscii = false
	}
	// The accumulated length goes through concatLength: the same
	// materialised string can be passed repeatedly, so the sum is not
	// bounded by memory and can overflow int on 32-bit platforms.
	for i, arg := range call.Arguments {
		a, u := devirtualizeString(arg.toString())
		if u != nil {
			allAscii = false
			totalLen = concatLength(totalLen, u.Length())
			strs[i+1] = strUnicode(u)
		} else {
			totalLen = concatLength(totalLen, a.Length())
			strs[i+1] = strASCII(a)
		}
	}

	if allAscii {
		var buf strings.Builder
		buf.Grow(toStringLen(totalLen))
		for _, s := range strs {
			buf.WriteString(s.String())
		}
		return valStr(strASCII(asciiString(buf.String())))
	}

	buf := make([]uint16, totalLen+1)
	buf[0] = unistring.BOM
	pos := 1
	for _, s := range strs {
		switch s.kind() {
		case kindASCII:
			a := asASCIIPayload(s.Value)
			for i := 0; i < len(a); i++ {
				buf[pos] = uint16(a[i])
				pos++
			}
		case kindUnicode:
			u := asUnicodePayload(s.Value)
			copy(buf[pos:], u[1:])
			pos += u.Length()
		}
	}
	return valStr(strUnicode(unicodeString(buf)))
}

func (r *Runtime) stringproto_endsWith(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	searchString := call.Argument(0)
	if isRegexp(searchString) {
		panic(r.NewTypeError("First argument to String.prototype.endsWith must not be a regular expression"))
	}
	searchStr := searchString.toString()
	l := int64(s.Length())
	var pos int64
	if posArg := call.Argument(1); !isUndefinedValue(posArg) {
		pos = posArg.ToInteger()
	} else {
		pos = l
	}
	end := toIntStrict(min(max(pos, 0), l))
	searchLength := searchStr.Length()
	start := end - searchLength
	if start < 0 {
		return valueFalse
	}
	for i := 0; i < searchLength; i++ {
		if s.CharAt(start+i) != searchStr.CharAt(i) {
			return valueFalse
		}
	}
	return valueTrue
}

func (r *Runtime) stringproto_includes(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	searchString := call.Argument(0)
	if isRegexp(searchString) {
		panic(r.NewTypeError("First argument to String.prototype.includes must not be a regular expression"))
	}
	searchStr := searchString.toString()
	var pos int64
	if posArg := call.Argument(1); !isUndefinedValue(posArg) {
		pos = posArg.ToInteger()
	} else {
		pos = 0
	}
	start := toIntStrict(min(max(pos, 0), int64(s.Length())))
	if s.index(searchStr, start) != -1 {
		return valueTrue
	}
	return valueFalse
}

func (r *Runtime) stringproto_indexOf(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	value := call.This.toString()
	target := call.Argument(0).toString()
	pos := call.Argument(1).ToNumber().ToInteger()

	if pos < 0 {
		pos = 0
	} else {
		l := int64(value.Length())
		if pos > l {
			pos = l
		}
	}

	return intToValue(int64(value.index(target, toIntStrict(pos))))
}

func (r *Runtime) stringproto_lastIndexOf(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	value := call.This.toString()
	target := call.Argument(0).toString()
	numPos := call.Argument(1).ToNumber()

	var pos int64
	if f, ok := asFloat(numPos); ok && math.IsNaN(f) {
		pos = int64(value.Length())
	} else {
		pos = numPos.ToInteger()
		if pos < 0 {
			pos = 0
		} else {
			l := int64(value.Length())
			if pos > l {
				pos = l
			}
		}
	}

	return intToValue(int64(value.lastIndex(target, toIntStrict(pos))))
}

func (r *Runtime) stringproto_localeCompare(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	this := norm.NFD.String(call.This.toString().String())
	that := norm.NFD.String(call.Argument(0).toString().String())
	return intToValue(int64(r.collator().CompareString(this, that)))
}

func (r *Runtime) stringproto_match(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	regexp := call.Argument(0)
	if _, ok := asObject(regexp); ok {
		if matcher := toMethod(r.getV(regexp, valSym(SymMatch))); matcher != nil {
			return matcher(FunctionCall{
				This:      regexp,
				Arguments: []Value{call.This},
			})
		}
	}

	var rx *regexpObject
	if regexp, ok := asObject(regexp); ok {
		rx, _ = regexp.self.(*regexpObject)
	}

	if rx == nil {
		rx = r.newRegExp(regexp, Value{}, r.getRegExpPrototype())
	}

	if matcher, ok := r.toObject(rx.getSym(SymMatch, Value{})).self.assertCallable(); ok {
		return matcher(FunctionCall{
			This:      valObj(rx.val),
			Arguments: []Value{valStr(call.This.toString())},
		})
	}

	panic(r.NewTypeError("RegExp matcher is not a function"))
}

func (r *Runtime) stringproto_matchAll(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	regexp := call.Argument(0)
	if o, ok := asObject(regexp); ok {
		if isRegexp(regexp) {
			flags := nilSafe(o.self.getStr("flags", Value{}))
			r.checkObjectCoercible(flags)
			if !strings.Contains(flags.toString().String(), "g") {
				panic(r.NewTypeError("RegExp doesn't have global flag set"))
			}
		}
		if matcher := toMethod(r.getV(regexp, valSym(SymMatchAll))); matcher != nil {
			return matcher(FunctionCall{
				This:      regexp,
				Arguments: []Value{call.This},
			})
		}
	}

	rx := r.newRegExp(regexp, valStr(strASCII(asciiString("g"))), r.getRegExpPrototype())

	if matcher, ok := r.toObject(rx.getSym(SymMatchAll, Value{})).self.assertCallable(); ok {
		return matcher(FunctionCall{
			This:      valObj(rx.val),
			Arguments: []Value{valStr(call.This.toString())},
		})
	}

	panic(r.NewTypeError("RegExp matcher is not a function"))
}

func (r *Runtime) stringproto_normalize(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	var form string
	if formArg := call.Argument(0); !isUndefinedValue(formArg) {
		form = formArg.toString().toString().String()
	} else {
		form = "NFC"
	}
	var f norm.Form
	switch form {
	case "NFC":
		f = norm.NFC
	case "NFD":
		f = norm.NFD
	case "NFKC":
		f = norm.NFKC
	case "NFKD":
		f = norm.NFKD
	default:
		panic(r.newError(r.getRangeError(), "The normalization form should be one of NFC, NFD, NFKC, NFKD"))
	}

	switch s.kind() {
	case kindASCII:
		return valStr(s)
	case kindUnicode:
		return valStr(asUnicodePayload(s.Value).normalize(f))
	case kindImported:
		p := asImportedPtr(s.Value)
		if p.scanned && p.u == nil {
			return valStr(strASCII(asciiString(p.s)))
		}
		return valStr(newStringValue(f.String(p.s)))
	case kindConcat:
		a, u := devirtualizeString(s)
		if u == nil {
			return valStr(strASCII(a))
		}
		return valStr(u.normalize(f))
	default:
		panic(unknownStringTypeErr(valStr(s)))
	}
}

func (r *Runtime) _stringPad(call FunctionCall, start bool) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	maxLength := toLength(call.Argument(0))
	stringLength := int64(s.Length())
	if maxLength <= stringLength {
		return valStr(s)
	}
	strAscii, strUnicode := devirtualizeString(s)
	var filler String
	var fillerAscii asciiString
	var fillerUnicode unicodeString
	if fillString := call.Argument(1); !isUndefinedValue(fillString) {
		filler = fillString.toString()
		if filler.Length() == 0 {
			return valStr(s)
		}
		fillerAscii, fillerUnicode = devirtualizeString(filler)
	} else {
		fillerAscii = " "
		filler = strASCII(fillerAscii)
	}
	remaining := toIntStrict(maxLength - stringLength)
	if fillerUnicode == nil && strUnicode == nil {
		fl := fillerAscii.Length()
		var sb strings.Builder
		sb.Grow(toIntStrict(maxLength))
		if !start {
			sb.WriteString(string(strAscii))
		}
		for remaining >= fl {
			sb.WriteString(string(fillerAscii))
			remaining -= fl
		}
		if remaining > 0 {
			sb.WriteString(string(fillerAscii[:remaining]))
		}
		if start {
			sb.WriteString(string(strAscii))
		}
		return valStr(strASCII(asciiString(sb.String())))
	}
	var sb unicodeStringBuilder
	sb.Grow(toIntStrict(maxLength))
	if !start {
		sb.writeString(s)
	}
	fl := filler.Length()
	for remaining >= fl {
		sb.writeString(filler)
		remaining -= fl
	}
	if remaining > 0 {
		sb.writeString(filler.Substring(0, remaining))
	}
	if start {
		sb.writeString(s)
	}

	return valStr(sb.String())
}

func (r *Runtime) stringproto_padEnd(call FunctionCall) Value {
	return r._stringPad(call, false)
}

func (r *Runtime) stringproto_padStart(call FunctionCall) Value {
	return r._stringPad(call, true)
}

func (r *Runtime) stringproto_repeat(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	n := call.Argument(0).ToNumber()
	if identical(n, _positiveInf) {
		panic(r.newError(r.getRangeError(), "Invalid count value"))
	}
	numInt := n.ToInteger()
	if numInt < 0 {
		panic(r.newError(r.getRangeError(), "Invalid count value"))
	}
	if numInt == 0 || s.Length() == 0 {
		return valStr(stringEmpty)
	}
	num := toIntStrict(numInt)
	a, u := devirtualizeString(s)
	if u == nil {
		var sb strings.Builder
		sb.Grow(safeMul(len(a), num))
		for i := 0; i < num; i++ {
			sb.WriteString(string(a))
		}
		return valStr(strASCII(asciiString(sb.String())))
	}

	var sb unicodeStringBuilder
	sb.Grow(safeMul(u.Length(), num))
	for i := 0; i < num; i++ {
		sb.writeUnicodeString(u)
	}
	return valStr(sb.String())
}

func getReplaceValue(replaceValue Value) (str String, rcall func(FunctionCall) Value) {
	if replaceValue, ok := asObject(replaceValue); ok {
		if c, ok := replaceValue.self.assertCallable(); ok {
			rcall = c
			return
		}
	}
	str = replaceValue.toString()
	return
}

func (r *Runtime) stringReplace(s String, found []regexpResult, newstring String, rcall func(FunctionCall) Value) Value {
	if len(found) == 0 {
		return valStr(s)
	}

	a, u := devirtualizeString(s)

	var buf StringBuilder

	lastIndex := 0
	lengthS := s.Length()
	if rcall != nil {
		for _, item := range found {
			if item.indexes[0] != lastIndex {
				buf.WriteSubstring(s, lastIndex, item.indexes[0])
			}
			matchCount := len(item.indexes) / 2
			argumentList := make([]Value, matchCount+2, matchCount+3)
			for index := 0; index < matchCount; index++ {
				offset := 2 * index
				if item.indexes[offset] != -1 {
					if u == nil {
						argumentList[index] = valStr(strASCII(a[item.indexes[offset]:item.indexes[offset+1]]))
					} else {
						argumentList[index] = valStr(u.Substring(item.indexes[offset], item.indexes[offset+1]))
					}
				} else {
					argumentList[index] = _undefined
				}
			}
			argumentList[matchCount] = intToValue(int64(item.indexes[0]))
			argumentList[matchCount+1] = valStr(s)
			groups := r.createRegexpGroupsObj(argumentList[:matchCount], item.groups)
			if groups != nil {
				argumentList = append(argumentList, valObj(groups))
			}
			replacement := rcall(FunctionCall{
				This:      _undefined,
				Arguments: argumentList,
			}).toString()
			buf.WriteString(replacement)
			lastIndex = item.indexes[1]
		}
	} else {
		// For repeated literal ASCII replacements the output size is known.
		// Avoid reserving the input size when most of it is being removed.
		if len(found) > 1 && u == nil && newstring.kind() == kindASCII {
			literal := string(asASCIIPayload(newstring.Value))
			if !strings.Contains(literal, "$") && len(literal) <= (math.MaxInt-lengthS)/len(found) {
				size := lengthS + len(literal)*len(found)
				for _, item := range found {
					size -= item.indexes[1] - item.indexes[0]
				}
				// Keep very large expansions on the incremental path.
				if size <= max(lengthS, 1<<20) {
					var out strings.Builder
					out.Grow(size)
					for _, item := range found {
						out.WriteString(string(a[lastIndex:item.indexes[0]]))
						out.WriteString(literal)
						lastIndex = item.indexes[1]
					}
					out.WriteString(string(a[lastIndex:]))
					return valStr(strASCII(asciiString(out.String())))
				}
			}
		}
		for _, item := range found {
			if item.indexes[0] != lastIndex {
				buf.WriteString(s.Substring(lastIndex, item.indexes[0]))
			}
			matchCount := len(item.indexes) / 2
			var namedGroups map[unistring.String]int
			writeSubstitution(s, item.indexes[0], matchCount, func(idx int) String {
				if item.indexes[idx*2] != -1 {
					if u == nil {
						return strASCII(a[item.indexes[idx*2]:item.indexes[idx*2+1]])
					}
					return u.Substring(item.indexes[idx*2], item.indexes[idx*2+1])
				}
				return stringEmpty
			}, func(ref String) String {
				if namedGroups == nil {
					namedGroups = createRegexpGroupsMap(item)
				}
				if len(namedGroups) == 0 {
					return String{}
				}
				if idx, exists := namedGroups[ref.string()]; exists {
					if item.indexes[idx] != -1 {
						if u == nil {
							return strASCII(a[item.indexes[idx]:item.indexes[idx+1]])
						}
						return u.Substring(item.indexes[idx], item.indexes[idx+1])
					}
				}
				return stringEmpty
			}, newstring, &buf)
			lastIndex = item.indexes[1]
		}
	}

	if lastIndex != lengthS {
		buf.WriteString(s.Substring(lastIndex, lengthS))
	}

	return valStr(buf.String())
}

// stringContainsDollar reports whether s contains a '$', which
// decides whether a replacement string needs substitution
// processing at all.
func stringContainsDollar(s String) bool {
	a, u := devirtualizeString(s)
	if u != nil {
		for _, c := range u[1:] {
			if c == '$' {
				return true
			}
		}
		return false
	}
	return strings.ContainsRune(string(a), '$')
}

// stringReplacePairs builds a global replacement from the flat match
// ranges collected by findAllMatchPairs and a literal replacement
// string (the caller has checked it contains no '$', so no
// substitution processing applies). It is the counterpart of
// stringReplace for callers that never materialised []regexpResult.
func (r *Runtime) stringReplacePairs(s String, pairs []int, replacement String) Value {
	if len(pairs) == 0 {
		return valStr(s)
	}
	a, u := devirtualizeString(s)
	ra, ru := devirtualizeString(replacement)
	if u == nil && ru == nil {
		// Pre-size the output like stringReplace's literal fast path.
		lengthS := s.Length()
		count := len(pairs) / 2
		if len(ra) <= (math.MaxInt-lengthS)/count {
			size := lengthS + len(ra)*count
			for i := 0; i < len(pairs); i += 2 {
				size -= pairs[i+1] - pairs[i]
			}
			if size <= max(lengthS, 1<<20) {
				var out strings.Builder
				out.Grow(size)
				lastIndex := 0
				for i := 0; i < len(pairs); i += 2 {
					out.WriteString(string(a[lastIndex:pairs[i]]))
					out.WriteString(string(ra))
					lastIndex = pairs[i+1]
				}
				out.WriteString(string(a[lastIndex:]))
				return valStr(strASCII(asciiString(out.String())))
			}
		}
	}
	var buf StringBuilder
	lastIndex := 0
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i] > lastIndex {
			buf.WriteString(s.Substring(lastIndex, pairs[i]))
		}
		buf.WriteString(replacement)
		lastIndex = pairs[i+1]
	}
	if lastIndex < s.Length() {
		buf.WriteString(s.Substring(lastIndex, s.Length()))
	}
	return valStr(buf.String())
}

// stringReplaceEach builds a global replacement by streaming the
// matches of rx over s straight into the output builder, without
// materialising the match ranges (Issue #150). It is the streaming
// counterpart of stringReplacePairs, under the same precondition (a
// literal replacement string with no '$'). ok is false when a match
// reports capture groups; nothing observable has happened then and
// the caller must take the general path. The returned regexpResult
// holds the last match range for the legacy RegExp properties; its
// indexes are nil when nothing matched, in which case the result is
// s itself, exactly as stringReplacePairs returns it.
func (r *Runtime) stringReplaceEach(s String, rx *regexpPattern, replacement String) (Value, regexpResult, bool) {
	a, u := devirtualizeString(s)
	ra, ru := devirtualizeString(replacement)
	lastIndex := 0
	lastStart, lastEnd := -1, -1
	if u == nil && ru == nil {
		var out strings.Builder
		out.Grow(s.Length())
		ok := rx.forEachMatchPair(s, 0, rx.sticky, func(mstart, mend int) bool {
			out.WriteString(string(a[lastIndex:mstart]))
			out.WriteString(string(ra))
			lastIndex = mend
			lastStart, lastEnd = mstart, mend
			return true
		})
		if !ok {
			return Value{}, regexpResult{}, false
		}
		if lastStart == -1 {
			return valStr(s), regexpResult{}, true
		}
		out.WriteString(string(a[lastIndex:]))
		return valStr(strASCII(asciiString(out.String()))), regexpResult{indexes: []int{lastStart, lastEnd}}, true
	}
	var buf StringBuilder
	ok := rx.forEachMatchPair(s, 0, rx.sticky, func(mstart, mend int) bool {
		if mstart > lastIndex {
			buf.WriteString(s.Substring(lastIndex, mstart))
		}
		buf.WriteString(replacement)
		lastIndex = mend
		lastStart, lastEnd = mstart, mend
		return true
	})
	if !ok {
		return Value{}, regexpResult{}, false
	}
	if lastStart == -1 {
		return valStr(s), regexpResult{}, true
	}
	if lastIndex < s.Length() {
		buf.WriteString(s.Substring(lastIndex, s.Length()))
	}
	return valStr(buf.String()), regexpResult{indexes: []int{lastStart, lastEnd}}, true
}

func (r *Runtime) stringproto_replace(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	searchValue := call.Argument(0)
	replaceValue := call.Argument(1)
	if _, ok := asObject(searchValue); ok {
		if replacer := toMethod(r.getV(searchValue, valSym(SymReplace))); replacer != nil {
			return replacer(FunctionCall{
				This:      searchValue,
				Arguments: []Value{call.This, replaceValue},
			})
		}
	}

	s := call.This.toString()
	var found []regexpResult
	searchStr := searchValue.toString()
	pos := s.index(searchStr, 0)
	if pos != -1 {
		found = append(found, regexpResult{indexes: []int{pos, pos + searchStr.Length()}})
	}

	str, rcall := getReplaceValue(replaceValue)
	return r.stringReplace(s, found, str, rcall)
}

func (r *Runtime) stringproto_replaceAll(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	searchValue := call.Argument(0)
	replaceValue := call.Argument(1)
	if o, ok := asObject(searchValue); ok {
		if isRegexp(searchValue) {
			flags := nilSafe(o.self.getStr("flags", Value{}))
			r.checkObjectCoercible(flags)
			if !strings.Contains(flags.toString().String(), "g") {
				panic(r.NewTypeError("String.prototype.replaceAll called with a non-global RegExp argument"))
			}
		}
		if replacer := toMethod(r.getV(searchValue, valSym(SymReplace))); replacer != nil {
			return replacer(FunctionCall{
				This:      searchValue,
				Arguments: []Value{call.This, replaceValue},
			})
		}
	}

	s := call.This.toString()
	var found []regexpResult
	searchStr := searchValue.toString()
	searchLength := searchStr.Length()
	advanceBy := toIntStrict(max(1, int64(searchLength)))

	pos := s.index(searchStr, 0)
	for pos != -1 {
		found = append(found, regexpResult{indexes: []int{pos, pos + searchLength}})
		pos = s.index(searchStr, pos+advanceBy)
	}

	str, rcall := getReplaceValue(replaceValue)
	return r.stringReplace(s, found, str, rcall)
}

func (r *Runtime) stringproto_search(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	regexp := call.Argument(0)
	if _, ok := asObject(regexp); ok {
		if searcher := toMethod(r.getV(regexp, valSym(SymSearch))); searcher != nil {
			return searcher(FunctionCall{
				This:      regexp,
				Arguments: []Value{call.This},
			})
		}
	}

	var rx *regexpObject
	if regexp, ok := asObject(regexp); ok {
		rx, _ = regexp.self.(*regexpObject)
	}

	if rx == nil {
		rx = r.newRegExp(regexp, Value{}, r.getRegExpPrototype())
	}

	if searcher, ok := r.toObject(rx.getSym(SymSearch, Value{})).self.assertCallable(); ok {
		return searcher(FunctionCall{
			This:      valObj(rx.val),
			Arguments: []Value{valStr(call.This.toString())},
		})
	}

	panic(r.NewTypeError("RegExp searcher is not a function"))
}

func (r *Runtime) stringproto_slice(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()

	l := int64(s.Length())
	start := call.Argument(0).ToInteger()
	var end int64
	if arg1 := call.Argument(1); !isUndefinedValue(arg1) {
		end = arg1.ToInteger()
	} else {
		end = l
	}

	if start < 0 {
		start += l
		if start < 0 {
			start = 0
		}
	} else {
		if start > l {
			start = l
		}
	}

	if end < 0 {
		end += l
		if end < 0 {
			end = 0
		}
	} else {
		if end > l {
			end = l
		}
	}

	if end > start {
		return valStr(s.Substring(int(start), int(end)))
	}
	return valStr(stringEmpty)
}

// splitASCII builds the pieces of splitting s at sep directly as
// values, without the intermediate []string that strings.SplitN
// allocates (Issue #141). splitLimit has strings.SplitN semantics
// (the caller's limit+1 for a positive limit, -1 for no limit): the
// result holds at most splitLimit pieces and the last one keeps the
// unsplit remainder; the caller truncates it to the JS limit. An
// empty separator splits after every byte, which for an ASCII string
// (one byte per UTF-16 code unit) is exactly what SplitN's
// UTF-8-aware split produces on ASCII input.
func splitASCII(s, sep asciiString, splitLimit int) []Value {
	str := string(s)
	sepStr := string(sep)
	if sepStr == "" {
		if len(str) == 0 {
			return []Value{} // SplitN("", "") is []
		}
		n := len(str)
		if splitLimit >= 0 && n > splitLimit {
			n = splitLimit
		}
		values := make([]Value, 0, n)
		for i := 0; i < n-1; i++ {
			values = append(values, valStr(strASCII(asciiString(str[i:i+1]))))
		}
		return append(values, valStr(strASCII(asciiString(str[n-1:]))))
	}
	n := strings.Count(str, sepStr) + 1
	if splitLimit >= 0 && n > splitLimit {
		n = splitLimit
	}
	values := make([]Value, 0, n)
	start := 0
	for len(values) < n-1 {
		idx := strings.Index(str[start:], sepStr)
		if idx < 0 {
			break
		}
		values = append(values, valStr(strASCII(asciiString(str[start:start+idx]))))
		start += idx + len(sepStr)
	}
	return append(values, valStr(strASCII(asciiString(str[start:]))))
}

func (r *Runtime) stringproto_split(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	separatorValue := call.Argument(0)
	limitValue := call.Argument(1)
	if _, ok := asObject(separatorValue); ok {
		if splitter := toMethod(r.getV(separatorValue, valSym(SymSplit))); splitter != nil {
			return splitter(FunctionCall{
				This:      separatorValue,
				Arguments: []Value{call.This, limitValue},
			})
		}
	}
	s := call.This.toString()

	limit := -1
	if !isUndefinedValue(limitValue) {
		limit = int(toUint32(limitValue))
	}

	separatorValue = separatorValue.ToString()

	if limit == 0 {
		return valObj(r.newArrayValues(nil))
	}

	if isUndefinedValue(separatorValue) {
		return valObj(r.newArrayValues([]Value{valStr(s)}))
	}

	var valueArray []Value
	sa, su := devirtualizeString(s)
	sepa, sepu := devirtualizeString(separatorValue.toString())
	if su == nil { // ASCII string
		if sepu == nil {
			// Both are ASCII
			splitLimit := limit
			if limit > 0 {
				splitLimit = limit + 1
			}

			split := splitASCII(sa, sepa, splitLimit)

			if limit > 0 && len(split) > limit {
				split = split[:limit]
			}
			valueArray = split
		} else {
			// Unicode separator will never match an ASCII string
			return valObj(r.newArrayValues([]Value{valStr(s)}))
		}
	} else {
		var ss []uint16
		if sepu != nil {
			ss = sepu[1:]
		} else {
			ss = sepa.utf16()
		}
		su = su[1:]
		if len(ss) > 0 {
			idx := utf16Index(su, ss)
			if idx == -1 {
				// Shortcut to avoid creating a copy of s
				return valObj(r.newArrayValues([]Value{valStr(s)}))
			}
			if limit < 0 {
				limit = min(math.MaxInt, math.MaxUint32)
			}
			for ; limit > 0; limit-- {
				var sb strings.Builder
				for i := range idx {
					if su[i] >= utf8.RuneSelf {
						chunk := make(unicodeString, idx+1)
						chunk[0] = unistring.BOM
						copy(chunk[1:], su[:idx])
						valueArray = append(valueArray, valStr(strUnicode(chunk)))
						goto next
					}
				}
				sb.Grow(idx)
				for i := range idx {
					sb.WriteByte((byte)(su[i]))
				}
				valueArray = append(valueArray, valStr(strASCII(asciiString(sb.String()))))
			next:
				if idx == len(su) {
					break
				}
				su = su[idx+len(ss):]
				idx = utf16Index(su, ss)
				if idx == -1 {
					idx = len(su)
				}
			}
		} else {
			if limit > 0 && len(su) > limit {
				su = su[:limit]
			}
			for len(su) > 0 {
				c := su[0]
				if c >= utf8.RuneSelf {
					chunk := unicodeString{unistring.BOM, c}
					valueArray = append(valueArray, valStr(strUnicode(chunk)))
				} else {
					valueArray = append(valueArray, valStr(strASCII(asciiString(rune(c)))))
				}
				su = su[1:]
			}
		}
	}

	return valObj(r.newArrayValues(valueArray))
}

func (r *Runtime) stringproto_startsWith(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	searchString := call.Argument(0)
	if isRegexp(searchString) {
		panic(r.NewTypeError("First argument to String.prototype.startsWith must not be a regular expression"))
	}
	searchStr := searchString.toString()
	l := int64(s.Length())
	var pos int64
	if posArg := call.Argument(1); !isUndefinedValue(posArg) {
		pos = posArg.ToInteger()
	}
	start := toIntStrict(min(max(pos, 0), l))
	searchLength := searchStr.Length()
	if int64(searchLength+start) > l {
		return valueFalse
	}
	for i := 0; i < searchLength; i++ {
		if s.CharAt(start+i) != searchStr.CharAt(i) {
			return valueFalse
		}
	}
	return valueTrue
}

func (r *Runtime) stringproto_substring(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()

	l := int64(s.Length())
	intStart := call.Argument(0).ToInteger()
	var intEnd int64
	if end := call.Argument(1); !isUndefinedValue(end) {
		intEnd = end.ToInteger()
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

	return valStr(s.Substring(int(intStart), int(intEnd)))
}

func (r *Runtime) stringproto_toLowerCase(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()

	return valStr(s.toLower())
}

func (r *Runtime) stringproto_toUpperCase(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()

	return valStr(s.toUpper())
}

func (r *Runtime) stringproto_isWellFormed(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	_, u := devirtualizeString(call.This.toString())
	if u == nil || u.loneSurrogateIndex() == -1 {
		return valueTrue
	}
	return valueFalse
}

func (r *Runtime) stringproto_toWellFormed(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	_, u := devirtualizeString(s)
	if u == nil {
		return valStr(s)
	}
	idx := u.loneSurrogateIndex()
	if idx == -1 {
		return valStr(s)
	}
	b := make(unicodeString, len(u))
	copy(b, u)
	for i := idx + 1; i < len(b); i++ {
		c := b[i]
		if isUTF16FirstSurrogate(c) {
			if i+1 < len(b) && isUTF16SecondSurrogate(b[i+1]) {
				i++
				continue
			}
			b[i] = utf8.RuneError
		} else if isUTF16SecondSurrogate(c) {
			b[i] = utf8.RuneError
		}
	}
	return valStr(strUnicode(b))
}

func (r *Runtime) stringproto_trim(call FunctionCall) Value {
	return r.trimString(call, true, true)
}

func (r *Runtime) stringproto_trimEnd(call FunctionCall) Value {
	return r.trimString(call, false, true)
}

func (r *Runtime) stringproto_trimStart(call FunctionCall) Value {
	return r.trimString(call, true, false)
}

// isASCIIWhitespace reports whether b is one of the ASCII whitespace
// bytes. WhitespaceChars also lists non-ASCII code points, which can
// never occur in an asciiString, so this test is exact there.
func isASCIIWhitespace(b byte) bool {
	return b == ' ' || ('\t' <= b && b <= '\r')
}

func (r *Runtime) trimString(call FunctionCall, left, right bool) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	a, u := devirtualizeString(s)
	if u == nil {
		// ASCII fast path (Issue #150): scan bytes directly instead
		// of the rune-wise cutset scan of strings.TrimLeft/Right.
		// The result is a substring view, like theirs.
		str := string(a)
		if left {
			i := 0
			for i < len(str) && isASCIIWhitespace(str[i]) {
				i++
			}
			str = str[i:]
		}
		if right {
			j := len(str)
			for j > 0 && isASCIIWhitespace(str[j-1]) {
				j--
			}
			str = str[:j]
		}
		return valStr(strASCII(asciiString(str)))
	}

	start, end := 0, u.Length()
	if left {
		for start < end && strings.ContainsRune(WhitespaceChars, rune(u[start+1])) {
			start++
		}
	}
	if right {
		for end > start && strings.ContainsRune(WhitespaceChars, rune(u[end])) {
			end--
		}
	}
	if start == 0 && end == u.Length() {
		return valStr(s)
	}
	return valStr(u.Substring(start, end))
}

func (r *Runtime) stringproto_substr(call FunctionCall) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	start := call.Argument(0).ToInteger()
	var length int64
	sl := int64(s.Length())
	if arg := call.Argument(1); !isUndefinedValue(arg) {
		length = arg.ToInteger()
	} else {
		length = sl
	}

	if start < 0 {
		start = max(sl+start, 0)
	}

	length = min(max(length, 0), sl-start)
	if length <= 0 {
		return valStr(stringEmpty)
	}

	return valStr(s.Substring(int(start), int(start+length)))
}

// createHTML implements the CreateHTML abstract operation (B.2.2.2.1). If attribute is not empty, the first
// argument is used as its value, with any '"' replaced by "&quot;".
func (r *Runtime) createHTML(call FunctionCall, tag, attribute string) Value {
	r.checkObjectCoercible(call.This)
	s := call.This.toString()
	var sb StringBuilder
	sb.writeASCII("<")
	sb.writeASCII(tag)
	if attribute != "" {
		v := call.Argument(0).toString()
		sb.writeASCII(" ")
		sb.writeASCII(attribute)
		sb.writeASCII(`="`)
		start := 0
		for {
			idx := v.index(strASCII(asciiString(`"`)), start)
			if idx < 0 {
				break
			}
			sb.WriteSubstring(v, start, idx)
			sb.writeASCII("&quot;")
			start = idx + 1
		}
		sb.WriteSubstring(v, start, v.Length())
		sb.writeASCII(`"`)
	}
	sb.writeASCII(">")
	sb.WriteString(s)
	sb.writeASCII("</")
	sb.writeASCII(tag)
	sb.writeASCII(">")
	return valStr(sb.String())
}

func (r *Runtime) stringproto_anchor(call FunctionCall) Value {
	return r.createHTML(call, "a", "name")
}

func (r *Runtime) stringproto_big(call FunctionCall) Value {
	return r.createHTML(call, "big", "")
}

func (r *Runtime) stringproto_blink(call FunctionCall) Value {
	return r.createHTML(call, "blink", "")
}

func (r *Runtime) stringproto_bold(call FunctionCall) Value {
	return r.createHTML(call, "b", "")
}

func (r *Runtime) stringproto_fixed(call FunctionCall) Value {
	return r.createHTML(call, "tt", "")
}

func (r *Runtime) stringproto_fontcolor(call FunctionCall) Value {
	return r.createHTML(call, "font", "color")
}

func (r *Runtime) stringproto_fontsize(call FunctionCall) Value {
	return r.createHTML(call, "font", "size")
}

func (r *Runtime) stringproto_italics(call FunctionCall) Value {
	return r.createHTML(call, "i", "")
}

func (r *Runtime) stringproto_link(call FunctionCall) Value {
	return r.createHTML(call, "a", "href")
}

func (r *Runtime) stringproto_small(call FunctionCall) Value {
	return r.createHTML(call, "small", "")
}

func (r *Runtime) stringproto_strike(call FunctionCall) Value {
	return r.createHTML(call, "strike", "")
}

func (r *Runtime) stringproto_sub(call FunctionCall) Value {
	return r.createHTML(call, "sub", "")
}

func (r *Runtime) stringproto_sup(call FunctionCall) Value {
	return r.createHTML(call, "sup", "")
}

func (r *Runtime) stringIterProto_next(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	if iter, ok := thisObj.self.(*stringIterObject); ok {
		return iter.next()
	}
	panic(r.NewTypeError("Method String Iterator.prototype.next called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: valObj(thisObj)})))
}

func (r *Runtime) createStringIterProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.getIteratorPrototype(), classObject)

	o._putProp("next", valObj(r.newIteratorNextFunc(r.stringIterProto_next, 0, func(iterator *Object) func(Value) (Value, bool) {
		if i, ok := iterator.self.(*stringIterObject); ok {
			return i.nextResult
		}
		return nil
	})), true, false, true)
	o._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString(classStringIterator.String()))), false, false, true))

	return o
}

func (r *Runtime) getStringIteratorPrototype() *Object {
	var o *Object
	if o = r.global.StringIteratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.StringIteratorPrototype = o
		o.self = r.createStringIterProto(o)
	}
	return o
}

func createStringProtoTemplate() *objectTemplate {
	t := newObjectTemplate()
	t.protoFactory = func(r *Runtime) *Object {
		return r.global.ObjectPrototype
	}

	t.putStr("length", func(r *Runtime) Value { return valueProp(intToValue(0), false, false, false) })

	t.putStr("constructor", func(r *Runtime) Value { return valueProp(valObj(r.getString()), true, false, true) })

	t.putStr("at", func(r *Runtime) Value { return r.methodProp(r.stringproto_at, "at", 1) })
	t.putStr("charAt", func(r *Runtime) Value { return r.methodProp(r.stringproto_charAt, "charAt", 1) })
	t.putStr("charCodeAt", func(r *Runtime) Value { return r.methodProp(r.stringproto_charCodeAt, "charCodeAt", 1) })
	t.putStr("codePointAt", func(r *Runtime) Value { return r.methodProp(r.stringproto_codePointAt, "codePointAt", 1) })
	t.putStr("concat", func(r *Runtime) Value { return r.methodProp(r.stringproto_concat, "concat", 1) })
	t.putStr("endsWith", func(r *Runtime) Value { return r.methodProp(r.stringproto_endsWith, "endsWith", 1) })
	t.putStr("includes", func(r *Runtime) Value { return r.methodProp(r.stringproto_includes, "includes", 1) })
	t.putStr("indexOf", func(r *Runtime) Value { return r.methodProp(r.stringproto_indexOf, "indexOf", 1) })
	t.putStr("isWellFormed", func(r *Runtime) Value { return r.methodProp(r.stringproto_isWellFormed, "isWellFormed", 0) })
	t.putStr("lastIndexOf", func(r *Runtime) Value { return r.methodProp(r.stringproto_lastIndexOf, "lastIndexOf", 1) })
	t.putStr("localeCompare", func(r *Runtime) Value { return r.methodProp(r.stringproto_localeCompare, "localeCompare", 1) })
	t.putStr("match", func(r *Runtime) Value { return r.methodProp(r.stringproto_match, "match", 1) })
	t.putStr("matchAll", func(r *Runtime) Value { return r.methodProp(r.stringproto_matchAll, "matchAll", 1) })
	t.putStr("normalize", func(r *Runtime) Value { return r.methodProp(r.stringproto_normalize, "normalize", 0) })
	t.putStr("padEnd", func(r *Runtime) Value { return r.methodProp(r.stringproto_padEnd, "padEnd", 1) })
	t.putStr("padStart", func(r *Runtime) Value { return r.methodProp(r.stringproto_padStart, "padStart", 1) })
	t.putStr("repeat", func(r *Runtime) Value { return r.methodProp(r.stringproto_repeat, "repeat", 1) })
	t.putStr("replace", func(r *Runtime) Value { return r.methodProp(r.stringproto_replace, "replace", 2) })
	t.putStr("replaceAll", func(r *Runtime) Value { return r.methodProp(r.stringproto_replaceAll, "replaceAll", 2) })
	t.putStr("search", func(r *Runtime) Value { return r.methodProp(r.stringproto_search, "search", 1) })
	t.putStr("slice", func(r *Runtime) Value { return r.methodProp(r.stringproto_slice, "slice", 2) })
	t.putStr("split", func(r *Runtime) Value { return r.methodProp(r.stringproto_split, "split", 2) })
	t.putStr("startsWith", func(r *Runtime) Value { return r.methodProp(r.stringproto_startsWith, "startsWith", 1) })
	t.putStr("substring", func(r *Runtime) Value { return r.methodProp(r.stringproto_substring, "substring", 2) })
	t.putStr("toLocaleLowerCase", func(r *Runtime) Value { return r.methodProp(r.stringproto_toLowerCase, "toLocaleLowerCase", 0) })
	t.putStr("toLocaleUpperCase", func(r *Runtime) Value { return r.methodProp(r.stringproto_toUpperCase, "toLocaleUpperCase", 0) })
	t.putStr("toLowerCase", func(r *Runtime) Value { return r.methodProp(r.stringproto_toLowerCase, "toLowerCase", 0) })
	t.putStr("toString", func(r *Runtime) Value { return r.methodProp(r.stringproto_toString, "toString", 0) })
	t.putStr("toUpperCase", func(r *Runtime) Value { return r.methodProp(r.stringproto_toUpperCase, "toUpperCase", 0) })
	t.putStr("toWellFormed", func(r *Runtime) Value { return r.methodProp(r.stringproto_toWellFormed, "toWellFormed", 0) })
	t.putStr("trim", func(r *Runtime) Value { return r.methodProp(r.stringproto_trim, "trim", 0) })
	t.putStr("trimEnd", func(r *Runtime) Value { return valueProp(valObj(r.getStringproto_trimEnd()), true, false, true) })
	t.putStr("trimStart", func(r *Runtime) Value { return valueProp(valObj(r.getStringproto_trimStart()), true, false, true) })
	t.putStr("trimRight", func(r *Runtime) Value { return valueProp(valObj(r.getStringproto_trimEnd()), true, false, true) })
	t.putStr("trimLeft", func(r *Runtime) Value { return valueProp(valObj(r.getStringproto_trimStart()), true, false, true) })
	t.putStr("valueOf", func(r *Runtime) Value { return r.methodProp(r.stringproto_valueOf, "valueOf", 0) })

	// Annex B
	t.putStr("anchor", func(r *Runtime) Value { return r.methodProp(r.stringproto_anchor, "anchor", 1) })
	t.putStr("big", func(r *Runtime) Value { return r.methodProp(r.stringproto_big, "big", 0) })
	t.putStr("blink", func(r *Runtime) Value { return r.methodProp(r.stringproto_blink, "blink", 0) })
	t.putStr("bold", func(r *Runtime) Value { return r.methodProp(r.stringproto_bold, "bold", 0) })
	t.putStr("fixed", func(r *Runtime) Value { return r.methodProp(r.stringproto_fixed, "fixed", 0) })
	t.putStr("fontcolor", func(r *Runtime) Value { return r.methodProp(r.stringproto_fontcolor, "fontcolor", 1) })
	t.putStr("fontsize", func(r *Runtime) Value { return r.methodProp(r.stringproto_fontsize, "fontsize", 1) })
	t.putStr("italics", func(r *Runtime) Value { return r.methodProp(r.stringproto_italics, "italics", 0) })
	t.putStr("link", func(r *Runtime) Value { return r.methodProp(r.stringproto_link, "link", 1) })
	t.putStr("small", func(r *Runtime) Value { return r.methodProp(r.stringproto_small, "small", 0) })
	t.putStr("strike", func(r *Runtime) Value { return r.methodProp(r.stringproto_strike, "strike", 0) })
	t.putStr("sub", func(r *Runtime) Value { return r.methodProp(r.stringproto_sub, "sub", 0) })
	t.putStr("substr", func(r *Runtime) Value { return r.methodProp(r.stringproto_substr, "substr", 2) })
	t.putStr("sup", func(r *Runtime) Value { return r.methodProp(r.stringproto_sup, "sup", 0) })

	t.putSym(SymIterator, func(r *Runtime) Value {
		return valueProp(valObj(r.newNativeFunc(r.stringproto_iterator, "[Symbol.iterator]", 0)), true, false, true)
	})

	return t
}

func (r *Runtime) getStringproto_trimEnd() *Object {
	ret := r.global.stringproto_trimEnd
	if ret == nil {
		ret = r.newNativeFunc(r.stringproto_trimEnd, "trimEnd", 0)
		r.global.stringproto_trimEnd = ret
	}
	return ret
}

func (r *Runtime) getStringproto_trimStart() *Object {
	ret := r.global.stringproto_trimStart
	if ret == nil {
		ret = r.newNativeFunc(r.stringproto_trimStart, "trimStart", 0)
		r.global.stringproto_trimStart = ret
	}
	return ret
}

func (r *Runtime) getStringSingleton() *stringObject {
	ret := r.stringSingleton
	if ret == nil {
		ret = r.builtin_new(r.getString(), nil).self.(*stringObject)
		r.stringSingleton = ret
	}
	return ret
}

func (r *Runtime) getString() *Object {
	ret := r.global.String
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.String = ret
		proto := r.getStringPrototype()
		o := r.newNativeFuncAndConstruct(ret, r.builtin_String, r.wrapNativeConstruct(r.builtin_newString, ret, proto), proto, "String", intToValue(1))
		ret.self = o
		o._putProp("fromCharCode", valObj(r.newNativeFunc(r.string_fromcharcode, "fromCharCode", 1)), true, false, true)
		o._putProp("fromCodePoint", valObj(r.newNativeFunc(r.string_fromcodepoint, "fromCodePoint", 1)), true, false, true)
		o._putProp("raw", valObj(r.newNativeFunc(r.string_raw, "raw", 1)), true, false, true)
	}
	return ret
}

var (
	stringProtoTemplate     *objectTemplate
	stringProtoTemplateOnce sync.Once
)

func getStringProtoTemplate() *objectTemplate {
	stringProtoTemplateOnce.Do(func() {
		stringProtoTemplate = createStringProtoTemplate()
	})
	return stringProtoTemplate
}

func (r *Runtime) getStringPrototype() *Object {
	ret := r.global.StringPrototype
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.StringPrototype = ret
		o := r.newTemplatedObject(getStringProtoTemplate(), ret)
		o.class = classString
		r.buildStrMethodTable()
	}
	return ret
}
