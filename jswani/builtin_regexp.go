package jswani

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kujirahand/jswani-go/unistring"
)

// regexpObjectAlloc lets the Object and the regexpObject share one allocation (see plainObject).
type regexpObjectAlloc struct {
	obj Object
	o   regexpObject
}

func (r *Runtime) newRegexpObject(proto *Object) *regexpObject {
	a := new(regexpObjectAlloc)
	v := &a.obj
	v.runtime = r

	o := &a.o
	o.class = classRegExp
	o.val = v
	o.extensible = true
	v.self = o
	o.prototype = proto
	o.init()
	return o
}

func (r *Runtime) newRegExpp(pattern *regexpPattern, patternStr String, proto *Object) *regexpObject {
	o := r.newRegexpObject(proto)

	o.pattern = pattern
	o.source = patternStr

	return o
}

func decodeHex(s string) (int, bool) {
	var hex int
	for i := 0; i < len(s); i++ {
		var n byte
		chr := s[i]
		switch {
		case '0' <= chr && chr <= '9':
			n = chr - '0'
		case 'a' <= chr && chr <= 'f':
			n = chr - 'a' + 10
		case 'A' <= chr && chr <= 'F':
			n = chr - 'A' + 10
		default:
			return 0, false
		}
		hex = hex*16 + int(n)
	}
	return hex, true
}

func writeHex4(b *strings.Builder, i int) {
	b.WriteByte(hex[i>>12])
	b.WriteByte(hex[(i>>8)&0xF])
	b.WriteByte(hex[(i>>4)&0xF])
	b.WriteByte(hex[i&0xF])
}

// Convert any valid surrogate pairs in the form of \uXXXX\uXXXX to unicode characters
func convertRegexpToUnicode(patternStr string) string {
	var sb strings.Builder
	pos := 0
	for i := 0; i < len(patternStr)-11; {
		r, size := utf8.DecodeRuneInString(patternStr[i:])
		if r == '\\' {
			i++
			if patternStr[i] == 'u' && patternStr[i+5] == '\\' && patternStr[i+6] == 'u' {
				if first, ok := decodeHex(patternStr[i+1 : i+5]); ok {
					if isUTF16FirstSurrogate(uint16(first)) {
						if second, ok := decodeHex(patternStr[i+7 : i+11]); ok {
							if isUTF16SecondSurrogate(uint16(second)) {
								r = utf16.DecodeRune(rune(first), rune(second))
								sb.WriteString(patternStr[pos : i-1])
								sb.WriteRune(r)
								i += 11
								pos = i
								continue
							}
						}
					}
				}
			}
			i++
		} else {
			i += size
		}
	}
	if pos > 0 {
		sb.WriteString(patternStr[pos:])
		return sb.String()
	}
	return patternStr
}

// Convert any extended unicode characters to UTF-16 in the form of \uXXXX\uXXXX
func convertRegexpToUtf16(patternStr string) string {
	var sb strings.Builder
	pos := 0
	var prevRune rune
	for i := 0; i < len(patternStr); {
		r, size := utf8.DecodeRuneInString(patternStr[i:])
		if r > 0xFFFF {
			sb.WriteString(patternStr[pos:i])
			if prevRune == '\\' {
				sb.WriteRune('\\')
			}
			first, second := utf16.EncodeRune(r)
			sb.WriteString(`\u`)
			writeHex4(&sb, int(first))
			sb.WriteString(`\u`)
			writeHex4(&sb, int(second))
			pos = i + size
		}
		i += size
		prevRune = r
	}
	if pos > 0 {
		sb.WriteString(patternStr[pos:])
		return sb.String()
	}
	return patternStr
}

// convert any broken UTF-16 surrogate pairs to \uXXXX
func escapeInvalidUtf16(s String) string {
	res, _, _ := escapeInvalidUtf16WithPositions(s)
	return res
}

// escapeInvalidUtf16WithPositions converts any broken UTF-16 surrogate
// pairs to \uXXXX. It also reports, for each inserted escape, the byte
// offset of its backslash in the result and whether the escape replaced
// a backslash that immediately preceded the surrogate. In every context
// this function feeds (string literals, regexp patterns, eval source) a
// backslash before a character is an escape introducer, so a surrogate
// preceded by an odd run of backslashes is itself escaped and the last
// backslash is dropped; with an even run the backslashes are kept.
func escapeInvalidUtf16WithPositions(s String) (string, []int, []bool) {
	if s.kind() == kindImported {
		return asImportedPtr(s.Value).s, nil, nil
	}
	if s.kind() == kindASCII {
		return asASCIIPayload(s.Value).String(), nil, nil
	}
	var buf bytes.Buffer
	var positions []int
	var backslashes []bool
	rd := &lenientUtf16Decoder{utf16Reader: s.utf16Reader()}
	trailingBackslashes := 0
	changed := false
	for {
		c, _, err := rd.ReadRune()
		if err != nil {
			break
		}
		if utf16.IsSurrogate(c) {
			changed = true
			hadBackslash := false
			if trailingBackslashes%2 == 1 {
				buf.Truncate(buf.Len() - 1)
				hadBackslash = true
			}
			positions = append(positions, buf.Len())
			backslashes = append(backslashes, hadBackslash)
			buf.WriteString(`\u`)
			buf.WriteByte(hex[c>>12])
			buf.WriteByte(hex[(c>>8)&0xF])
			buf.WriteByte(hex[(c>>4)&0xF])
			buf.WriteByte(hex[c&0xF])
			trailingBackslashes = 0
			continue
		}
		buf.WriteRune(c)
		if c == '\\' {
			trailingBackslashes++
		} else {
			trailingBackslashes = 0
		}
	}
	if !changed {
		return s.String(), nil, nil
	}
	return buf.String(), positions, backslashes
}

// stringFromRawPattern converts a pattern that may contain WTF-8 encoded lone surrogates into a String.
func stringFromRawPattern(s string) String {
	// unistring.FromUtf16 expects the leading BOM unit.
	units := make([]uint16, 1, len(s)+1)
	units[0] = unistring.BOM
	for i := 0; i < len(s); {
		if s[i] == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
			units = append(units, uint16(0xD000|((rune(s[i+1])&0x3F)<<6)|(rune(s[i+2])&0x3F)))
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r > 0xFFFF {
			r1, r2 := utf16.EncodeRune(r)
			units = append(units, uint16(r1), uint16(r2))
		} else {
			units = append(units, uint16(r))
		}
		i += size
	}
	return stringValueFromRaw(unistring.FromUtf16(units))
}

func compileRegexpFromValueString(patternStr String, flags string) (*regexpPattern, error) {
	return compileRegexp(escapeInvalidUtf16(patternStr), flags)
}

func compileRegexp(patternStr, flags string) (p *regexpPattern, err error) {
	var global, ignoreCase, multiline, dotAll, sticky, unicode, unicodeSets bool
	var wrapper2 *regexp2Wrapper

	if flags != "" {
		invalidFlags := func() {
			err = fmt.Errorf("Invalid flags supplied to RegExp constructor '%s'", flags)
		}
		for _, chr := range flags {
			switch chr {
			case 'g':
				if global {
					invalidFlags()
					return
				}
				global = true
			case 'm':
				if multiline {
					invalidFlags()
					return
				}
				multiline = true
			case 's':
				if dotAll {
					invalidFlags()
					return
				}
				dotAll = true
			case 'i':
				if ignoreCase {
					invalidFlags()
					return
				}
				ignoreCase = true
			case 'y':
				if sticky {
					invalidFlags()
					return
				}
				sticky = true
			case 'u':
				if unicode {
					invalidFlags()
					return
				}
				unicode = true
			case 'v':
				if unicodeSets {
					invalidFlags()
					return
				}
				unicodeSets = true
			default:
				invalidFlags()
				return
			}
		}
		if unicode && unicodeSets {
			invalidFlags()
			return
		}
	}

	origPatternStr := patternStr
	if strings.IndexByte(patternStr, '{') >= 0 {
		patternStr = clampRegexpQuantifiers(patternStr)
	}

	if unicode || unicodeSets {
		if verr := validateUnicodeRegexpMode(patternStr, unicodeSets); verr != nil {
			err = fmt.Errorf("Invalid regular expression: /%s/: %v", origPatternStr, verr)
			return
		}
		if unicodeSets {
			patternStr = flattenVClassUnions(patternStr)
		}
		patternStr = convertRegexpToUnicode(patternStr)
		if unicodeSets {
			expanded, serr := expandVSetOps(patternStr, ignoreCase)
			if serr != nil {
				err = fmt.Errorf("Invalid regular expression: /%s/: %v", origPatternStr, serr)
				return
			}
			patternStr = expanded
		}
	} else {
		patternStr = convertRegexpToUtf16(patternStr)
	}

	wrapper2, err = compileRegexp2(patternStr, multiline, dotAll, ignoreCase, unicode || unicodeSets)
	if err != nil {
		err = fmt.Errorf("Invalid regular expression (regexp2): %s (%v)", origPatternStr, err)
		return
	}

	p = &regexpPattern{
		src:            patternStr,
		regexp2Wrapper: wrapper2,
		global:         global,
		ignoreCase:     ignoreCase,
		multiline:      multiline,
		dotAll:         dotAll,
		sticky:         sticky,
		unicode:        unicode,
		unicodeSets:    unicodeSets,
	}
	// The simple matcher is case-sensitive and code-unit based, and its
	// anchors only match at the ends of the input (Issue #217).
	if !ignoreCase && !unicode && !unicodeSets {
		if s := parseSimplePattern(origPatternStr); s != nil && !(multiline && (s.anchorStart || s.anchorEnd)) {
			p.simple = s
		}
	}
	return
}

func (r *Runtime) _newRegExp(patternStr String, flags string, proto *Object) *regexpObject {
	pattern, err := compileRegexpFromValueString(patternStr, flags)
	if err != nil {
		panic(r.newSyntaxError(err.Error()))
	}
	return r.newRegExpp(pattern, patternStr, proto)
}

func (r *Runtime) builtin_newRegExp(args []Value, proto *Object) *Object {
	var patternVal, flagsVal Value
	if len(args) > 0 {
		patternVal = args[0]
	}
	if len(args) > 1 {
		flagsVal = args[1]
	}
	return r.newRegExp(patternVal, flagsVal, proto).val
}

func (r *Runtime) newRegExp(patternVal, flagsVal Value, proto *Object) *regexpObject {
	var pattern String
	var flags string
	if isRegexp(patternVal) { // this may have side effects so need to call it anyway
		if obj, ok := asObject(patternVal); ok {
			if rx, ok := obj.self.(*regexpObject); ok {
				if isEmptyValue(flagsVal) || isUndefinedValue(flagsVal) {
					return rx.clone()
				} else {
					return r._newRegExp(rx.source, flagsVal.toString().String(), proto)
				}
			} else {
				pattern = nilSafe(obj.self.getStr("source", Value{})).toString()
				if isEmptyValue(flagsVal) || isUndefinedValue(flagsVal) {
					flags = nilSafe(obj.self.getStr("flags", Value{})).toString().String()
				} else {
					flags = flagsVal.toString().String()
				}
				goto exit
			}
		}
	}

	if !isEmptyValue(patternVal) && !isUndefinedValue(patternVal) {
		pattern = patternVal.toString()
	}
	if !isEmptyValue(flagsVal) && !isUndefinedValue(flagsVal) {
		flags = flagsVal.toString().String()
	}

	if pattern.IsZero() {
		pattern = stringEmpty
	}
exit:
	return r._newRegExp(pattern, flags, proto)
}

func (r *Runtime) builtin_RegExp(call FunctionCall) Value {
	pattern := call.Argument(0)
	patternIsRegExp := isRegexp(pattern)
	flags := call.Argument(1)
	if patternIsRegExp && isUndefinedValue(flags) {
		if obj, ok := asObject(call.Argument(0)); ok {
			patternConstructor := obj.self.getStr("constructor", Value{})
			if identical(patternConstructor, valObj(r.global.RegExp)) {
				return pattern
			}
		}
	}
	return valObj(r.newRegExp(pattern, flags, r.getRegExpPrototype()).val)
}

func (r *Runtime) regexp_escape(call FunctionCall) Value {
	s, ok := asString(call.Argument(0))
	if !ok {
		panic(r.NewTypeError("RegExp.escape requires a string argument"))
	}
	var sb StringBuilder
	sb.Grow(s.Length())
	rd := &lenientUtf16Decoder{utf16Reader: s.utf16Reader()}
	for first := true; ; first = false {
		c, _, err := rd.ReadRune()
		if err != nil {
			break
		}
		// A leading digit or ASCII letter is escaped so that it cannot extend a preceding escape like \0 or \c.
		if first && (c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			writeRegExpHexEscape(&sb, c)
		} else {
			encodeForRegExpEscape(&sb, c)
		}
	}
	return valStr(sb.String())
}

func encodeForRegExpEscape(sb *StringBuilder, c rune) {
	switch c {
	case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|', '/':
		sb.WriteRune('\\')
		sb.WriteRune(c)
	case '\t':
		sb.writeASCII(`\t`)
	case '\n':
		sb.writeASCII(`\n`)
	case '\v':
		sb.writeASCII(`\v`)
	case '\f':
		sb.writeASCII(`\f`)
	case '\r':
		sb.writeASCII(`\r`)
	case ',', '-', '=', '<', '>', '#', '&', '!', '%', ':', ';', '@', '~', '\'', '`', '"':
		writeRegExpHexEscape(sb, c)
	default:
		if c == '\ufeff' || c == '\u2028' || c == '\u2029' || unicode.Is(unicode.Zs, c) || utf16.IsSurrogate(c) {
			writeRegExpHexEscape(sb, c)
		} else {
			sb.WriteRune(c)
		}
	}
}

// writeRegExpHexEscape writes c as \xHH if c <= 0xFF, otherwise as \uHHHH. c must be in the BMP.
func writeRegExpHexEscape(sb *StringBuilder, c rune) {
	if c <= 0xFF {
		sb.writeASCII(`\x`)
	} else {
		sb.writeASCII(`\u`)
		sb.WriteRune(rune(hex[c>>12]))
		sb.WriteRune(rune(hex[(c>>8)&0xF]))
	}
	sb.WriteRune(rune(hex[(c>>4)&0xF]))
	sb.WriteRune(rune(hex[c&0xF]))
}

func (r *Runtime) regexpproto_compile(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		var (
			pattern *regexpPattern
			source  String
			flags   string
			err     error
		)
		patternVal := call.Argument(0)
		flagsVal := call.Argument(1)
		if o, ok := asObject(patternVal); ok {
			if p, ok := o.self.(*regexpObject); ok {
				if !isUndefinedValue(flagsVal) {
					panic(r.NewTypeError("Cannot supply flags when constructing one RegExp from another"))
				}
				this.pattern = p.pattern
				this.source = p.source
				goto exit
			}
		}
		if !isUndefinedValue(patternVal) {
			source = patternVal.toString()
		} else {
			source = stringEmpty
		}
		if !isUndefinedValue(flagsVal) {
			flags = flagsVal.toString().String()
		}
		pattern, err = compileRegexpFromValueString(source, flags)
		if err != nil {
			panic(r.newSyntaxError(err.Error()))
		}
		this.pattern = pattern
		this.source = source
	exit:
		this.setOwnStr("lastIndex", intToValue(0), true)
		return call.This
	}

	panic(r.NewTypeError("Method RegExp.prototype.compile called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
}

func (r *Runtime) regexpproto_exec(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		return this.exec(call.Argument(0).toString())
	} else {
		r.typeErrorResult(true, "Method RegExp.prototype.exec called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This}))
		return Value{}
	}
}

func (r *Runtime) regexpproto_test(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	s := call.Argument(0).toString()
	if this := r.checkStdRegexp(thisObj); this != nil {
		if this.test(s) {
			return valueTrue
		} else {
			return valueFalse
		}
	}
	if isNullValue(regExpExec(thisObj, s)) {
		return valueFalse
	}
	return valueTrue
}

func (r *Runtime) regexpproto_toString(call FunctionCall) Value {
	obj := r.toObject(call.This)
	if this := r.checkStdRegexp(obj); this != nil {
		var sb StringBuilder
		sb.WriteRune('/')
		if !this.writeEscapedSource(&sb) {
			sb.WriteString(this.source)
		}
		sb.WriteRune('/')
		if this.pattern.global {
			sb.WriteRune('g')
		}
		if this.pattern.ignoreCase {
			sb.WriteRune('i')
		}
		if this.pattern.multiline {
			sb.WriteRune('m')
		}
		if this.pattern.dotAll {
			sb.WriteRune('s')
		}
		if this.pattern.unicode {
			sb.WriteRune('u')
		}
		if this.pattern.unicodeSets {
			sb.WriteRune('v')
		}
		if this.pattern.sticky {
			sb.WriteRune('y')
		}
		return valStr(sb.String())
	}
	pattern := nilSafe(obj.self.getStr("source", Value{})).toString()
	flags := nilSafe(obj.self.getStr("flags", Value{})).toString()
	var sb StringBuilder
	sb.WriteRune('/')
	sb.WriteString(pattern)
	sb.WriteRune('/')
	sb.WriteString(flags)
	return valStr(sb.String())
}

func (r *regexpObject) writeEscapedSource(sb *StringBuilder) bool {
	if r.source.Length() == 0 {
		sb.WriteString(strASCII(asciiString("(?:)")))
		return true
	}
	pos := 0
	lastPos := 0
	rd := &lenientUtf16Decoder{utf16Reader: r.source.utf16Reader()}
L:
	for {
		c, size, err := rd.ReadRune()
		if err != nil {
			break
		}
		switch c {
		case '\\':
			pos++
			_, size, err = rd.ReadRune()
			if err != nil {
				break L
			}
		case '/', '\u000a', '\u000d', '\u2028', '\u2029':
			sb.WriteSubstring(r.source, lastPos, pos)
			sb.WriteRune('\\')
			switch c {
			case '\u000a':
				sb.WriteRune('n')
			case '\u000d':
				sb.WriteRune('r')
			default:
				sb.WriteRune('u')
				sb.WriteRune(rune(hex[c>>12]))
				sb.WriteRune(rune(hex[(c>>8)&0xF]))
				sb.WriteRune(rune(hex[(c>>4)&0xF]))
				sb.WriteRune(rune(hex[c&0xF]))
			}
			lastPos = pos + size
		}
		pos += size
	}
	if lastPos > 0 {
		sb.WriteSubstring(r.source, lastPos, r.source.Length())
		return true
	}
	return false
}

func (r *Runtime) regexpproto_getSource(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		var sb StringBuilder
		if this.writeEscapedSource(&sb) {
			return valStr(sb.String())
		}
		return valStr(this.source)
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return valStr(strASCII(asciiString("(?:)")))
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.source getter called on incompatible receiver"))
	}
}

func (r *Runtime) regexpproto_getGlobal(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		if this.pattern.global {
			return valueTrue
		} else {
			return valueFalse
		}
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return _undefined
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.global getter called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
}

func (r *Runtime) regexpproto_getMultiline(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		if this.pattern.multiline {
			return valueTrue
		} else {
			return valueFalse
		}
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return _undefined
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.multiline getter called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
}

func (r *Runtime) regexpproto_getDotAll(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		if this.pattern.dotAll {
			return valueTrue
		} else {
			return valueFalse
		}
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return _undefined
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.dotAll getter called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
}

func (r *Runtime) regexpproto_getIgnoreCase(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		if this.pattern.ignoreCase {
			return valueTrue
		} else {
			return valueFalse
		}
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return _undefined
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.ignoreCase getter called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
}

func (r *Runtime) regexpproto_getUnicode(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		if this.pattern.unicode {
			return valueTrue
		} else {
			return valueFalse
		}
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return _undefined
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.unicode getter called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
}

func (r *Runtime) regexpproto_getUnicodeSets(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		if this.pattern.unicodeSets {
			return valueTrue
		} else {
			return valueFalse
		}
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return _undefined
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.unicodeSets getter called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
}

func (r *Runtime) regexpproto_getSticky(call FunctionCall) Value {
	if this, ok := r.toObject(call.This).self.(*regexpObject); ok {
		if this.pattern.sticky {
			return valueTrue
		} else {
			return valueFalse
		}
	} else if identical(call.This, valObj(r.global.RegExpPrototype)) {
		return _undefined
	} else {
		panic(r.NewTypeError("Method RegExp.prototype.sticky getter called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
}

func (r *Runtime) regexpproto_getFlags(call FunctionCall) Value {
	var global, ignoreCase, multiline, dotAll, sticky, unicode, unicodeSets bool

	thisObj := r.toObject(call.This)
	size := 0
	if v := thisObj.self.getStr("global", Value{}); !isEmptyValue(v) {
		global = v.ToBoolean()
		if global {
			size++
		}
	}
	if v := thisObj.self.getStr("ignoreCase", Value{}); !isEmptyValue(v) {
		ignoreCase = v.ToBoolean()
		if ignoreCase {
			size++
		}
	}
	if v := thisObj.self.getStr("multiline", Value{}); !isEmptyValue(v) {
		multiline = v.ToBoolean()
		if multiline {
			size++
		}
	}
	if v := thisObj.self.getStr("dotAll", Value{}); !isEmptyValue(v) {
		dotAll = v.ToBoolean()
		if dotAll {
			size++
		}
	}
	if v := thisObj.self.getStr("sticky", Value{}); !isEmptyValue(v) {
		sticky = v.ToBoolean()
		if sticky {
			size++
		}
	}
	if v := thisObj.self.getStr("unicode", Value{}); !isEmptyValue(v) {
		unicode = v.ToBoolean()
		if unicode {
			size++
		}
	}
	if v := thisObj.self.getStr("unicodeSets", Value{}); !isEmptyValue(v) {
		unicodeSets = v.ToBoolean()
		if unicodeSets {
			size++
		}
	}

	var sb strings.Builder
	sb.Grow(size)
	if global {
		sb.WriteByte('g')
	}
	if ignoreCase {
		sb.WriteByte('i')
	}
	if multiline {
		sb.WriteByte('m')
	}
	if dotAll {
		sb.WriteByte('s')
	}
	if unicode {
		sb.WriteByte('u')
	}
	if unicodeSets {
		sb.WriteByte('v')
	}
	if sticky {
		sb.WriteByte('y')
	}

	return valStr(strASCII(asciiString(sb.String())))
}

func (r *Runtime) regExpExec(execFn func(FunctionCall) Value, rxObj *Object, arg Value) Value {
	res := execFn(FunctionCall{
		This:      valObj(rxObj),
		Arguments: []Value{arg},
	})

	if !isNullValue(res) {
		if _, ok := asObject(res); !ok {
			panic(r.NewTypeError("RegExp exec method returned something other than an Object or null"))
		}
	}

	return res
}

func (r *Runtime) getGlobalRegexpMatches(rxObj *Object, s String, fullUnicode bool) []Value {
	rxObj.self.setOwnStr("lastIndex", intToValue(0), true)
	var a []Value
	for {
		res := regExpExec(rxObj, s)
		if isNullValue(res) {
			break
		}
		a = append(a, res)
		matchStr := nilSafe(r.toObject(res).self.getIdx(valueInt(0), Value{})).toString()
		if matchStr.Length() == 0 {
			thisIndex := toLength(rxObj.self.getStr("lastIndex", Value{}))
			rxObj.self.setOwnStr("lastIndex", valInt(int64(valueInt(advanceStringIndex64(s, thisIndex, fullUnicode)))), true)
		}
	}

	return a
}

func (r *Runtime) regexpproto_stdMatcherGeneric(rxObj *Object, s String) Value {
	rx := rxObj.self
	flags := nilSafe(rx.getStr("flags", Value{})).String()
	global := strings.ContainsRune(flags, 'g')
	if global {
		a := r.getGlobalRegexpMatches(rxObj, s, strings.ContainsAny(flags, "uv"))
		if len(a) == 0 {
			return _null
		}
		ar := make([]Value, 0, len(a))
		for _, result := range a {
			obj := r.toObject(result)
			matchStr := nilSafe(obj.self.getIdx(valueInt(0), Value{})).ToString()
			ar = append(ar, matchStr)
		}
		return valObj(r.newArrayValues(ar))
	}

	return regExpExec(rxObj, s)
}

func (r *Runtime) checkStdRegexp(rxObj *Object) *regexpObject {
	if deoptimiseRegexp {
		return nil
	}

	rx, ok := rxObj.self.(*regexpObject)
	if !ok {
		return nil
	}

	if !rx.standard || rx.prototype == nil || rx.prototype.self != r.global.stdRegexpProto {
		return nil
	}

	return rx
}

func (r *Runtime) regexpproto_stdMatcher(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	s := call.Argument(0).toString()
	rx := r.checkStdRegexp(thisObj)
	if rx == nil {
		return r.regexpproto_stdMatcherGeneric(thisObj, s)
	}
	if rx.pattern.global {
		rx.setOwnStr("lastIndex", intToValue(0), true)
		// Issue #141: for a pattern without capture groups only the
		// match ranges are needed; collect flat pairs instead of
		// []regexpResult. Grouped patterns take the general path.
		if pairs, ok := rx.pattern.findAllMatchPairs(s, 0, rx.pattern.sticky); ok {
			if len(pairs) == 0 {
				return _null
			}
			r.updateRegExpLegacyProps(s, regexpResult{indexes: pairs[len(pairs)-2:]})
			a := make([]Value, 0, len(pairs)/2)
			for i := 0; i < len(pairs); i += 2 {
				a = append(a, valStr(s.Substring(pairs[i], pairs[i+1])))
			}
			return valObj(r.newArrayValues(a))
		}
		results := rx.pattern.findAllSubmatchIndex(s, 0, -1, rx.pattern.sticky)
		if len(results) == 0 {
			return _null
		}
		r.updateRegExpLegacyProps(s, results[len(results)-1])
		a := make([]Value, 0, len(results))
		for _, result := range results {
			a = append(a, valStr(s.Substring(result.indexes[0], result.indexes[1])))
		}
		return valObj(r.newArrayValues(a))
	} else {
		return rx.exec(s)
	}
}

func (r *Runtime) regexpproto_stdSearchGeneric(rxObj *Object, arg String) Value {
	rx := rxObj.self
	previousLastIndex := nilSafe(rx.getStr("lastIndex", Value{}))
	zero := intToValue(0)
	if !previousLastIndex.SameAs(zero) {
		rx.setOwnStr("lastIndex", zero, true)
	}
	result := regExpExec(rxObj, arg)
	currentLastIndex := nilSafe(rx.getStr("lastIndex", Value{}))
	if !currentLastIndex.SameAs(previousLastIndex) {
		rx.setOwnStr("lastIndex", previousLastIndex, true)
	}

	if isNullValue(result) {
		return intToValue(-1)
	}

	return r.toObject(result).self.getStr("index", Value{})
}

func (r *Runtime) regexpproto_stdMatcherAll(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	s := call.Argument(0).toString()
	flags := nilSafe(thisObj.self.getStr("flags", Value{})).toString()
	// Stage 3 (issue #37) residual: this assertion is the check itself.
	// call.This is not guaranteed to be an *Object here (toObject above
	// boxes primitives), and the assertion panic is the current failure
	// behaviour; replacing it needs a semantics decision, not a
	// mechanical rewrite.
	c := r.speciesConstructorObj(mustObject(call.This), r.getRegExp())
	matcher := r.toConstructor(valObj(c))([]Value{call.This, valStr(flags)}, nil)
	matcher.self.setOwnStr("lastIndex", valInt(int64(valueInt(toLength(thisObj.self.getStr("lastIndex", Value{}))))), true)
	flagsStr := flags.String()
	global := strings.Contains(flagsStr, "g")
	fullUnicode := strings.ContainsAny(flagsStr, "uv")
	return r.createRegExpStringIterator(matcher, s, global, fullUnicode)
}

func (r *Runtime) createRegExpStringIterator(matcher *Object, s String, global, fullUnicode bool) Value {
	o := &Object{runtime: r}

	ri := &regExpStringIterObject{
		matcher:     matcher,
		s:           s,
		global:      global,
		fullUnicode: fullUnicode,
	}
	ri.class = classObject
	ri.val = o
	ri.extensible = true
	o.self = ri
	ri.prototype = r.getRegExpStringIteratorPrototype()
	ri.init()

	return valObj(o)
}

type regExpStringIterObject struct {
	baseObject
	matcher                   *Object
	s                         String
	global, fullUnicode, done bool
}

// RegExpExec as defined in 21.2.5.2.1
func regExpExec(r *Object, s String) Value {
	exec := r.self.getStr("exec", Value{})
	if execObject, ok := asObject(exec); ok {
		if execFn, ok := execObject.self.assertCallable(); ok {
			return r.runtime.regExpExec(execFn, r, valStr(s))
		}
	}
	if rx, ok := r.self.(*regexpObject); ok {
		return rx.exec(s)
	}
	panic(r.runtime.NewTypeError("no RegExpMatcher internal slot"))
}

func (ri *regExpStringIterObject) nextResult(Value) (Value, bool) {
	if ri.done {
		return _undefined, false
	}

	match := regExpExec(ri.matcher, ri.s)
	if IsNull(match) {
		ri.done = true
		return _undefined, false
	}
	if !ri.global {
		ri.done = true
		return match, true
	}

	matchStr := nilSafe(ri.val.runtime.toObject(match).self.getIdx(valueInt(0), Value{})).toString()
	if matchStr.Length() == 0 {
		thisIndex := toLength(ri.matcher.self.getStr("lastIndex", Value{}))
		ri.matcher.self.setOwnStr("lastIndex", valInt(int64(valueInt(advanceStringIndex64(ri.s, thisIndex, ri.fullUnicode)))), true)
	}
	return match, true
}

func (ri *regExpStringIterObject) next() (v Value) {
	value, valid := ri.nextResult(Value{})
	return ri.val.runtime.createIterResultObject(value, !valid)
}

func (r *Runtime) regexpproto_stdSearch(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	s := call.Argument(0).toString()
	rx := r.checkStdRegexp(thisObj)
	if rx == nil {
		return r.regexpproto_stdSearchGeneric(thisObj, s)
	}

	previousLastIndex := rx.getStr("lastIndex", Value{})
	rx.setOwnStr("lastIndex", intToValue(0), true)

	match, result := rx.execRegexp(s)
	rx.setOwnStr("lastIndex", previousLastIndex, true)

	if !match {
		return intToValue(-1)
	}
	return intToValue(int64(result.indexes[0]))
}

func (r *Runtime) regexpproto_stdSplitterGeneric(splitter *Object, s String, limit Value, unicodeMatching bool) Value {
	var a []Value
	var lim int64
	if isEmptyValue(limit) || isUndefinedValue(limit) {
		lim = maxInt - 1
	} else {
		lim = toLength(limit)
	}
	if lim == 0 {
		return valObj(r.newArrayValues(a))
	}
	size := s.Length()
	p := 0

	if size == 0 {
		if isNullValue(regExpExec(splitter, s)) {
			a = append(a, valStr(s))
		}
		return valObj(r.newArrayValues(a))
	}

	q := p
	for q < size {
		splitter.self.setOwnStr("lastIndex", intToValue(int64(q)), true)
		z := regExpExec(splitter, s)
		if isNullValue(z) {
			q = advanceStringIndex(s, q, unicodeMatching)
		} else {
			z := r.toObject(z)
			e := toLength(splitter.self.getStr("lastIndex", Value{}))
			if e == int64(p) {
				q = advanceStringIndex(s, q, unicodeMatching)
			} else {
				a = append(a, valStr(s.Substring(p, q)))
				if int64(len(a)) == lim {
					return valObj(r.newArrayValues(a))
				}
				if e > int64(size) {
					p = size
				} else {
					p = int(e)
				}
				numberOfCaptures := max(toLength(z.self.getStr("length", Value{}))-1, 0)
				for i := int64(1); i <= numberOfCaptures; i++ {
					a = append(a, nilSafe(z.self.getIdx(valueInt(i), Value{})))
					if int64(len(a)) == lim {
						return valObj(r.newArrayValues(a))
					}
				}
				q = p
			}
		}
	}
	a = append(a, valStr(s.Substring(p, size)))
	return valObj(r.newArrayValues(a))
}

func advanceStringIndex(s String, pos int, unicode bool) int {
	next := pos + 1
	if !unicode {
		return next
	}
	l := s.Length()
	if next >= l {
		return next
	}
	if !isUTF16FirstSurrogate(s.CharAt(pos)) {
		return next
	}
	if !isUTF16SecondSurrogate(s.CharAt(next)) {
		return next
	}
	return next + 1
}

func advanceStringIndex64(s String, pos int64, unicode bool) int64 {
	next := pos + 1
	if !unicode {
		return next
	}
	l := int64(s.Length())
	if next >= l {
		return next
	}
	if !isUTF16FirstSurrogate(s.CharAt(int(pos))) {
		return next
	}
	if !isUTF16SecondSurrogate(s.CharAt(int(next))) {
		return next
	}
	return next + 1
}

// splitFieldBuilder accumulates the fields of a split while the
// match ranges stream past (see regexpproto_stdSplitter). Its
// per-match step mirrors the field construction of the collected
// path in regexpproto_stdSplitter exactly, including the
// empty-match handling; the only difference is that reaching the
// limit records limitReached instead of leaving the loop, because
// the scan must run to completion for the legacy RegExp
// properties.
type splitFieldBuilder struct {
	s            String
	targetLength int
	limit        int

	valueArray   []Value
	lastIndex    int
	found        int
	limitReached bool
	count        int
	lastStart    int
	lastEnd      int
}

func (b *splitFieldBuilder) add(mstart, mend int) bool {
	b.count++
	b.lastStart, b.lastEnd = mstart, mend
	if b.limitReached {
		return true
	}
	if mstart == mend {
		// FIXME Ugh, this is a hack (mirrors the collected path)
		if mstart == 0 || mstart == b.targetLength || mstart == b.lastIndex {
			return true
		}
	}
	if b.lastIndex != mstart {
		b.valueArray = append(b.valueArray, valStr(b.s.Substring(b.lastIndex, mstart)))
		b.found++
	} else if b.lastIndex != -1 {
		b.valueArray = append(b.valueArray, valStr(stringEmpty))
		b.found++
	}
	b.lastIndex = mend
	if b.found == b.limit {
		b.limitReached = true
	}
	return true
}

func (r *Runtime) regexpproto_stdSplitter(call FunctionCall) Value {
	rxObj := r.toObject(call.This)
	s := call.Argument(0).toString()
	limitValue := call.Argument(1)
	var splitter *Object
	search := r.checkStdRegexp(rxObj)
	c := r.speciesConstructorObj(rxObj, r.getRegExp())
	if search == nil || c != r.global.RegExp {
		flags := nilSafe(rxObj.self.getStr("flags", Value{})).toString()
		flagsStr := flags.String()

		// Add 'y' flag if missing
		if !strings.Contains(flagsStr, "y") {
			flags = flags.Concat(strASCII(asciiString("y")))
		}
		splitter = r.toConstructor(valObj(c))([]Value{valObj(rxObj), valStr(flags)}, nil)
		search = r.checkStdRegexp(splitter)
		if search == nil {
			return r.regexpproto_stdSplitterGeneric(splitter, s, limitValue, strings.ContainsAny(flagsStr, "uv"))
		}
	}

	pattern := search.pattern // toUint32() may recompile the pattern, but we still need to use the original
	limit := -1
	if !isUndefinedValue(limitValue) {
		limit = int(toUint32(limitValue))
	}

	if limit == 0 {
		return valObj(r.newArrayValues(nil))
	}

	targetLength := s.Length()

	// Issue #168: a pattern without capture groups only needs the
	// match ranges to build the fields, so stream them through
	// forEachMatchPair instead of materialising capture results.
	// The scan runs to completion even after the limit is reached,
	// because the legacy RegExp properties reflect the last match
	// of the whole scan, exactly as on the collected path below.
	// A pattern with capture groups makes the scan report failure
	// before the callback observes a single match, and the
	// collected path is taken instead; the fields are local to
	// this call, so abandoning the streamed attempt is invisible.
	b := &splitFieldBuilder{s: s, targetLength: targetLength, limit: limit}
	if pattern.forEachMatchPair(s, 0, false, b.add) {
		countSplitStream()
		if b.count > 0 {
			r.updateRegExpLegacyProps(s, regexpResult{indexes: []int{b.lastStart, b.lastEnd}})
		}
		if targetLength == 0 {
			if b.count == 0 {
				return valObj(r.newArrayValues([]Value{valStr(s)}))
			}
			return valObj(r.newArrayValues(nil))
		}
		if !b.limitReached {
			if b.lastIndex != targetLength {
				b.valueArray = append(b.valueArray, valStr(s.Substring(b.lastIndex, targetLength)))
			} else {
				b.valueArray = append(b.valueArray, valStr(stringEmpty))
			}
		}
		return valObj(r.newArrayValues(b.valueArray))
	}

	var valueArray []Value
	lastIndex := 0
	found := 0

	results := pattern.findAllSubmatchIndex(s, 0, -1, false)
	if len(results) > 0 {
		r.updateRegExpLegacyProps(s, results[len(results)-1])
	}
	if targetLength == 0 {
		if len(results) == 0 {
			valueArray = append(valueArray, valStr(s))
		}
		goto RETURN
	}

	for _, result := range results {
		if result.indexes[0] == result.indexes[1] {
			// FIXME Ugh, this is a hack
			if result.indexes[0] == 0 || result.indexes[0] == targetLength || result.indexes[0] == lastIndex {
				continue
			}
		}

		if lastIndex != result.indexes[0] {
			valueArray = append(valueArray, valStr(s.Substring(lastIndex, result.indexes[0])))
			found++
		} else if lastIndex == result.indexes[0] {
			if lastIndex != -1 {
				valueArray = append(valueArray, valStr(stringEmpty))
				found++
			}
		}

		lastIndex = result.indexes[1]
		if found == limit {
			goto RETURN
		}

		captureCount := len(result.indexes) / 2
		for index := 1; index < captureCount; index++ {
			offset := index * 2
			var value Value
			if result.indexes[offset] != -1 {
				value = valStr(s.Substring(result.indexes[offset], result.indexes[offset+1]))
			} else {
				value = _undefined
			}
			valueArray = append(valueArray, value)
			found++
			if found == limit {
				goto RETURN
			}
		}
	}

	if found != limit {
		if lastIndex != targetLength {
			valueArray = append(valueArray, valStr(s.Substring(lastIndex, targetLength)))
		} else {
			valueArray = append(valueArray, valStr(stringEmpty))
		}
	}

RETURN:
	return valObj(r.newArrayValues(valueArray))
}

func (r *Runtime) regexpproto_stdReplacerGeneric(rxObj *Object, s, replaceStr String, rcall func(FunctionCall) Value) Value {
	var results []Value
	flags := nilSafe(rxObj.self.getStr("flags", Value{})).String()
	isGlobal := strings.ContainsRune(flags, 'g')
	isUnicode := strings.ContainsAny(flags, "uv")
	if isGlobal {
		results = r.getGlobalRegexpMatches(rxObj, s, isUnicode)
	} else {
		result := regExpExec(rxObj, s)
		if !isNullValue(result) {
			results = append(results, result)
		}
	}
	lengthS := s.Length()
	nextSourcePosition := 0
	var resultBuf StringBuilder
	for _, result := range results {
		obj := r.toObject(result)
		nCaptures := max(toLength(obj.self.getStr("length", Value{}))-1, 0)
		matched := nilSafe(obj.self.getIdx(valueInt(0), Value{})).toString()
		matchLength := matched.Length()
		position := toIntStrict(max(min(nilSafe(obj.self.getStr("index", Value{})).ToInteger(), int64(lengthS)), 0))
		var captures []Value
		if rcall != nil {
			captures = make([]Value, 0, nCaptures+3)
		} else {
			captures = make([]Value, 0, nCaptures+1)
		}
		captures = append(captures, valStr(matched))
		for n := int64(1); n <= nCaptures; n++ {
			capN := nilSafe(obj.self.getIdx(valueInt(n), Value{}))
			if !isUndefinedValue(capN) {
				capN = capN.ToString()
			}
			captures = append(captures, capN)
		}
		var replacement String
		if rcall != nil {
			captures = append(captures, intToValue(int64(position)), valStr(s))
			if namedCaptures := nilSafe(obj.self.getStr("groups", Value{})); !isUndefinedValue(namedCaptures) {
				captures = append(captures, namedCaptures)
			}
			replacement = rcall(FunctionCall{
				This:      _undefined,
				Arguments: captures,
			}).toString()
			if position >= nextSourcePosition {
				resultBuf.WriteString(s.Substring(nextSourcePosition, position))
				resultBuf.WriteString(replacement)
				nextSourcePosition = position + matchLength
			}
		} else {
			var namedCaptures *Object
			if c := nilSafe(obj.self.getStr("groups", Value{})); !isUndefinedValue(c) {
				namedCaptures = c.ToObject(r)
			}
			if position >= nextSourcePosition {
				resultBuf.WriteString(s.Substring(nextSourcePosition, position))
				writeSubstitution(s, position, len(captures), func(idx int) String {
					capture := captures[idx]
					if !isUndefinedValue(capture) {
						return capture.toString()
					}
					return stringEmpty
				}, func(ref String) String {
					if namedCaptures != nil {
						capture := nilSafe(namedCaptures.self.getStr(ref.string(), Value{}))
						if !isUndefinedValue(capture) {
							return capture.toString()
						}
						return stringEmpty
					}
					return String{}
				}, replaceStr, &resultBuf)
				nextSourcePosition = position + matchLength
			}
		}
	}
	if nextSourcePosition < lengthS {
		resultBuf.WriteString(s.Substring(nextSourcePosition, lengthS))
	}
	return valStr(resultBuf.String())
}

func writeSubstitution(s String, position int, numCaptures int, getCapture func(int) String, getNamedCapture func(String) String, replaceStr String, buf *StringBuilder) {
	l := s.Length()
	rl := replaceStr.Length()
	matched := getCapture(0)
	tailPos := position + matched.Length()

	for i := 0; i < rl; i++ {
		c := replaceStr.CharAt(i)
		if c == '$' && i < rl-1 {
			ch := replaceStr.CharAt(i + 1)
			switch ch {
			case '$':
				buf.WriteRune('$')
			case '`':
				buf.WriteString(s.Substring(0, position))
			case '\'':
				if tailPos < l {
					buf.WriteString(s.Substring(tailPos, l))
				}
			case '&':
				buf.WriteString(matched)
			case '<':
				var ref String
				j := i + 2
				for ; j < rl; j++ {
					ch := replaceStr.CharAt(j)
					if ch == '>' {
						ref = replaceStr.Substring(i+2, j)
						break
					}
				}
				if !ref.IsZero() {
					capture := getNamedCapture(ref)
					if !capture.IsZero() {
						buf.WriteString(capture)
						i = j
						continue
					}
				}
				buf.WriteRune('$')
				buf.WriteRune('<')
			default:
				index := 0
				j := i + 1
				lim := min(j+2, rl)

				for ; j < lim; j++ {
					ch := replaceStr.CharAt(j)
					if ch >= '0' && ch <= '9' {
						m := index*10 + int(ch-'0')
						if m >= numCaptures {
							break
						}
						index = m
					} else {
						break
					}
				}
				if index > 0 {
					buf.WriteString(getCapture(index))
					i = j - 1
					continue
				} else {
					buf.WriteRune('$')
					buf.WriteRune(rune(ch))
				}
			}
			i++
		} else {
			buf.WriteRune(rune(c))
		}
	}
}

func (r *Runtime) regexpproto_stdReplacer(call FunctionCall) Value {
	rxObj := r.toObject(call.This)
	s := call.Argument(0).toString()
	replaceStr, rcall := getReplaceValue(call.Argument(1))

	rx := r.checkStdRegexp(rxObj)
	if rx == nil {
		return r.regexpproto_stdReplacerGeneric(rxObj, s, replaceStr, rcall)
	}

	// Issue #141: a global replace whose replacement string contains
	// no '$' never uses capture groups, so the matches only need
	// their ranges. Issue #150: stream the matches into the result
	// builder instead of materialising the ranges at all. Patterns
	// with capture groups make the scan report failure and take the
	// general path.
	if rcall == nil && rx.pattern.global && !stringContainsDollar(replaceStr) {
		if res, last, ok := r.stringReplaceEach(s, rx.pattern, replaceStr); ok {
			if last.indexes != nil {
				r.updateRegExpLegacyProps(s, last)
			}
			rx.setOwnStr("lastIndex", intToValue(0), true)
			return res
		}
	}

	var index int64
	find := 1
	if rx.pattern.global {
		find = -1
	} else {
		index = rx.getLastIndex()
	}
	found := rx.pattern.findAllSubmatchIndex(s, toIntStrict(index), find, rx.pattern.sticky)
	if len(found) > 0 {
		r.updateRegExpLegacyProps(s, found[len(found)-1])
	}
	if rx.pattern.global || rx.pattern.sticky {
		var newLastIndex int64
		if !rx.pattern.global && len(found) > 0 {
			newLastIndex = int64(found[len(found)-1].indexes[1])
		}
		rx.setOwnStr("lastIndex", intToValue(newLastIndex), true)
	}
	return r.stringReplace(s, found, replaceStr, rcall)
}

func (r *Runtime) regExpStringIteratorProto_next(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	if iter, ok := thisObj.self.(*regExpStringIterObject); ok {
		return iter.next()
	}
	panic(r.NewTypeError("Method RegExp String Iterator.prototype.next called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: valObj(thisObj)})))
}

func (r *Runtime) createRegExpStringIteratorPrototype(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.getIteratorPrototype(), classObject)

	o._putProp("next", valObj(r.newIteratorNextFunc(r.regExpStringIteratorProto_next, 0, func(iterator *Object) func(Value) (Value, bool) {
		if i, ok := iterator.self.(*regExpStringIterObject); ok {
			return i.nextResult
		}
		return nil
	})), true, false, true)
	o._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString(classRegExpStringIterator.String()))), false, false, true))

	return o
}

func (r *Runtime) getRegExpStringIteratorPrototype() *Object {
	var o *Object
	if o = r.global.RegExpStringIteratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.RegExpStringIteratorPrototype = o
		o.self = r.createRegExpStringIteratorPrototype(o)
	}
	return o
}

// installRegExpLegacyProps registers the legacy RegExp constructor
// properties (Annex B): $1-$9, input/$_, lastMatch/$&, lastParen/$+,
// leftContext/$` and rightContext/$'. Each is an accessor with
// Enumerable=false and Configurable=true; aliases share the same
// getter (and, for input/$_, setter) function objects. Only input/$_
// has a setter, which sets the input slot.
func (r *Runtime) installRegExpLegacyProps(rx objectImpl) {
	put := func(name string, getter *Object, setter *Object) {
		rx.setOwnStr(unistring.String(name), valProp(&valueProperty{
			configurable: true,
			getterFunc:   getter,
			setterFunc:   setter,
			accessor:     true,
		}), false)
	}
	checkThis := func(call FunctionCall) {
		// GetLegacyRegExpStaticProperty / SetLegacyRegExpStaticProperty
		// throw a TypeError unless the receiver is this realm's RegExp
		// constructor itself.
		if !call.This.SameAs(valObj(r.getRegExp())) {
			panic(r.NewTypeError("Legacy RegExp static property accessor called on incompatible receiver"))
		}
	}
	getter := func(name string, get func() String) *Object {
		return r.newNativeFunc(func(call FunctionCall) Value {
			checkThis(call)
			return valStr(legacyString(get()))
		}, unistring.String(name), 0)
	}

	for i := 0; i < 9; i++ {
		idx := i
		name := fmt.Sprintf("$%d", i+1)
		put(name, getter("get "+name, func() String { return r.regexpLegacy.captures[idx] }), nil)
	}

	inputGetter := getter("get input", func() String { return r.regexpLegacy.input })
	inputSetter := r.newNativeFunc(func(call FunctionCall) Value {
		checkThis(call)
		r.regexpLegacy.input = call.Argument(0).toString()
		return _undefined
	}, "set input", 1)
	put("input", inputGetter, inputSetter)
	put("$_", inputGetter, inputSetter)

	lastMatchGetter := getter("get lastMatch", func() String { return r.regexpLegacy.lastMatch })
	put("lastMatch", lastMatchGetter, nil)
	put("$&", lastMatchGetter, nil)

	lastParenGetter := getter("get lastParen", func() String { return r.regexpLegacy.lastParen })
	put("lastParen", lastParenGetter, nil)
	put("$+", lastParenGetter, nil)

	leftContextGetter := getter("get leftContext", func() String { return r.regexpLegacy.leftContext })
	put("leftContext", leftContextGetter, nil)
	put("$`", leftContextGetter, nil)

	rightContextGetter := getter("get rightContext", func() String { return r.regexpLegacy.rightContext })
	put("rightContext", rightContextGetter, nil)
	put("$'", rightContextGetter, nil)
}

func (r *Runtime) getRegExp() *Object {
	ret := r.global.RegExp
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.RegExp = ret
		proto := r.getRegExpPrototype()
		r.newNativeFuncAndConstruct(ret, r.builtin_RegExp,
			r.wrapNativeConstruct(r.builtin_newRegExp, ret, proto), proto, "RegExp", intToValue(2))
		rx := ret.self
		rx._putProp("escape", valObj(r.newNativeFunc(r.regexp_escape, "escape", 1)), true, false, true)
		r.installRegExpLegacyProps(rx)
		r.putSpeciesReturnThis(rx)
	}
	return ret
}

func (r *Runtime) getRegExpPrototype() *Object {
	ret := r.global.RegExpPrototype
	if ret == nil {
		o := r.newGuardedObject(r.global.ObjectPrototype, classObject)
		ret = o.val
		r.global.RegExpPrototype = ret
		r.global.stdRegexpProto = o

		o._putProp("constructor", valObj(r.getRegExp()), true, false, true)
		o._putProp("compile", valObj(r.newNativeFunc(r.regexpproto_compile, "compile", 2)), true, false, true)
		o._putProp("exec", valObj(r.newNativeFunc(r.regexpproto_exec, "exec", 1)), true, false, true)
		o._putProp("test", valObj(r.newNativeFunc(r.regexpproto_test, "test", 1)), true, false, true)
		o._putProp("toString", valObj(r.newNativeFunc(r.regexpproto_toString, "toString", 0)), true, false, true)
		o.setOwnStr("source", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getSource, "get source", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("global", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getGlobal, "get global", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("multiline", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getMultiline, "get multiline", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("dotAll", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getDotAll, "get dotAll", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("ignoreCase", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getIgnoreCase, "get ignoreCase", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("unicode", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getUnicode, "get unicode", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("unicodeSets", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getUnicodeSets, "get unicodeSets", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("sticky", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getSticky, "get sticky", 0),
			accessor:     true,
		}), false)
		o.setOwnStr("flags", valProp(&valueProperty{
			configurable: true,
			getterFunc:   r.newNativeFunc(r.regexpproto_getFlags, "get flags", 0),
			accessor:     true,
		}), false)

		o._putSym(SymMatch, valueProp(valObj(r.newNativeFunc(r.regexpproto_stdMatcher, "[Symbol.match]", 1)), true, false, true))
		o._putSym(SymMatchAll, valueProp(valObj(r.newNativeFunc(r.regexpproto_stdMatcherAll, "[Symbol.matchAll]", 1)), true, false, true))
		o._putSym(SymSearch, valueProp(valObj(r.newNativeFunc(r.regexpproto_stdSearch, "[Symbol.search]", 1)), true, false, true))
		o._putSym(SymSplit, valueProp(valObj(r.newNativeFunc(r.regexpproto_stdSplitter, "[Symbol.split]", 2)), true, false, true))
		o._putSym(SymReplace, valueProp(valObj(r.newNativeFunc(r.regexpproto_stdReplacer, "[Symbol.replace]", 2)), true, false, true))
		o.guard("exec", "global", "multiline", "ignoreCase", "unicode", "unicodeSets", "sticky")
	}
	return ret
}
