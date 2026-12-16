package jswani

import (
	"errors"
	"hash/maphash"
	"io"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"

	"github.com/kujirahand/jswani-go/unistring"
)

type asciiString string

type asciiRuneReader struct {
	s   asciiString
	pos int
}

func (rr *asciiRuneReader) ReadRune() (r rune, size int, err error) {
	if rr.pos < len(rr.s) {
		r = rune(rr.s[rr.pos])
		size = 1
		rr.pos++
	} else {
		err = io.EOF
	}
	return
}

type asciiUtf16Reader struct {
	s   asciiString
	pos int
}

func (rr *asciiUtf16Reader) readChar() (c uint16, err error) {
	if rr.pos < len(rr.s) {
		c = uint16(rr.s[rr.pos])
		rr.pos++
	} else {
		err = io.EOF
	}
	return
}

func (rr *asciiUtf16Reader) ReadRune() (r rune, size int, err error) {
	if rr.pos < len(rr.s) {
		r = rune(rr.s[rr.pos])
		rr.pos++
		size = 1
	} else {
		err = io.EOF
	}
	return
}

func (s asciiString) Reader() io.RuneReader {
	return &asciiRuneReader{
		s: s,
	}
}

func (s asciiString) utf16Reader() utf16Reader {
	return &asciiUtf16Reader{
		s: s,
	}
}

func (s asciiString) utf16RuneReader() io.RuneReader {
	return &asciiUtf16Reader{
		s: s,
	}
}

func (s asciiString) utf16Runes() []rune {
	runes := make([]rune, len(s))
	for i := 0; i < len(s); i++ {
		runes[i] = rune(s[i])
	}
	return runes
}

func (s asciiString) utf16() []uint16 {
	u := make([]uint16, len(s))
	for i := 0; i < len(s); i++ {
		u[i] = uint16(s[i])
	}
	return u
}

// ss must be trimmed
func stringToInt(ss string) (int64, error) {
	if ss == "" {
		return 0, nil
	}
	if ss == "-0" {
		return 0, strconv.ErrSyntax
	}
	if len(ss) > 2 && ss[0] == '0' {
		switch ss[1] {
		case 'x', 'X':
			return strconv.ParseInt(ss[2:], 16, 64)
		case 'b', 'B':
			return strconv.ParseInt(ss[2:], 2, 64)
		case 'o', 'O':
			return strconv.ParseInt(ss[2:], 8, 64)
		}
	}
	return strconv.ParseInt(ss, 10, 64)
}

func (s asciiString) _toInt(trimmed string) (int64, error) {
	return stringToInt(trimmed)
}

func isRangeErr(err error) bool {
	return errors.Is(err, strconv.ErrRange)
}

func (s asciiString) _toFloat(trimmed string) (float64, error) {
	return stringToFloat(trimmed)
}

func stringToFloat(trimmed string) (float64, error) {
	if trimmed == "" {
		return 0, nil
	}
	if trimmed == "-0" {
		var f float64
		return -f, nil
	}

	// Go allows underscores in numbers, when parsed as floats, but ECMAScript expect them to be interpreted as NaN.
	if strings.ContainsRune(trimmed, '_') {
		return 0, strconv.ErrSyntax
	}

	// Hexadecimal floats are not supported by ECMAScript.
	if len(trimmed) >= 2 {
		var prefix string
		if trimmed[0] == '-' || trimmed[0] == '+' {
			prefix = trimmed[1:]
		} else {
			prefix = trimmed
		}
		if len(prefix) >= 2 && prefix[0] == '0' && (prefix[1] == 'x' || prefix[1] == 'X') {
			return 0, strconv.ErrSyntax
		}
	}

	f, err := strconv.ParseFloat(trimmed, 64)
	if err == nil && math.IsInf(f, 0) {
		ss := strings.ToLower(trimmed)
		if strings.HasPrefix(ss, "inf") || strings.HasPrefix(ss, "-inf") || strings.HasPrefix(ss, "+inf") {
			// We handle "Infinity" separately, prevent from being parsed as Infinity due to strconv.ParseFloat() permissive syntax
			return 0, strconv.ErrSyntax
		}
	}
	if isRangeErr(err) {
		err = nil
	}
	return f, err
}

// prefixedIntToFloat converts a trimmed 0x, 0o or 0b integer that does not fit into int64 to the nearest float64.
func prefixedIntToFloat(ss string) (float64, error) {
	if len(ss) > 2 && ss[0] == '0' {
		var base int
		switch ss[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		// big.Int accepts a sign after the prefix, ECMAScript does not.
		if base != 0 && ss[2] != '+' && ss[2] != '-' {
			if n, ok := new(big.Int).SetString(ss[2:], base); ok {
				f, _ := n.Float64()
				return f, nil
			}
		}
	}
	return 0, strconv.ErrSyntax
}

func (s asciiString) ToInteger() int64 {
	return trimmedToInteger(strings.TrimSpace(string(s)))
}

func trimmedToInteger(ss string) int64 {
	if ss == "" {
		return 0
	}
	if ss == "Infinity" || ss == "+Infinity" {
		return math.MaxInt64
	}
	if ss == "-Infinity" {
		return math.MinInt64
	}
	i, err := stringToInt(ss)
	if err != nil {
		f, err := stringToFloat(ss)
		if err == nil {
			return int64(f)
		}
	}
	return i
}

func (s asciiString) toString() String {
	return strASCII(s)
}

func (s asciiString) ToString() Value {
	return valStr(strASCII(s))
}

func (s asciiString) String() string {
	return string(s)
}

func (s asciiString) ToFloat() float64 {
	return trimmedToFloat(strings.TrimSpace(string(s)))
}

func trimmedToFloat(ss string) float64 {
	if ss == "" {
		return 0
	}
	if ss == "Infinity" || ss == "+Infinity" {
		return math.Inf(1)
	}
	if ss == "-Infinity" {
		return math.Inf(-1)
	}
	f, err := stringToFloat(ss)
	if err != nil {
		i, err := stringToInt(ss)
		if err == nil {
			return float64(i)
		}
		if f, err := prefixedIntToFloat(ss); err == nil {
			return f
		}
		f = math.NaN()
	}
	return f
}

func (s asciiString) ToBoolean() bool {
	return s != ""
}

func (s asciiString) ToNumber() Value {
	ss := strings.TrimSpace(string(s))
	if ss == "" {
		return intToValue(0)
	}
	if ss == "Infinity" || ss == "+Infinity" {
		return _positiveInf
	}
	if ss == "-Infinity" {
		return _negativeInf
	}

	if i, err := s._toInt(ss); err == nil {
		return intToValue(i)
	}

	if f, err := s._toFloat(ss); err == nil {
		return floatToValue(f)
	}

	if f, err := prefixedIntToFloat(ss); err == nil {
		return floatToValue(f)
	}

	return _NaN
}

func (s asciiString) ToObject(r *Runtime) *Object {
	return r._newString(strASCII(s), r.getStringPrototype())
}

func (s asciiString) SameAs(other Value) bool {
	return s.StrictEquals(other)
}

func (s asciiString) Equals(other Value) bool {
	if s.StrictEquals(other) {
		return true
	}

	if o, ok := asInt(other); ok {
		ss := strings.TrimSpace(string(s))
		if o1, e := s._toInt(ss); e == nil {
			return o1 == int64(o)
		}
		if f, e := s._toFloat(ss); e == nil {
			return f == float64(o)
		}
		return false
	}

	if o, ok := asFloat(other); ok {
		return s.ToFloat() == o
	}

	if b, ok := asBool(other); ok {
		if o1, e := s._toFloat(strings.TrimSpace(string(s))); e == nil {
			return o1 == valueBool(b).ToFloat()
		}
		return false
	}

	if o, ok := asBigInt(other); ok {
		bigInt, err := stringToBigInt(s.toTrimmedUTF8())
		if err != nil {
			return false
		}
		return bigInt.Cmp((*big.Int)(o)) == 0
	}

	if o, ok := asObject(other); ok {
		return s.Equals(o.toPrimitive())
	}
	return false
}

func (s asciiString) StrictEquals(other Value) bool {
	// Stage 3 (issue #37) residual: this switch is the string type's own
	// representation dispatch. The cases use concrete internals (an
	// importedString's unscanned raw string, a concatString's flatten)
	// that the stage-1 accessors do not expose; it belongs to the
	// representation implementation itself, like value.go.
	switch other.kind() {
	case kindASCII:
		return s == asASCIIPayload(other)
	case kindImported:
		o := asImportedPtr(other)
		if o.u == nil {
			return string(s) == o.s
		}
	case kindConcat:
		return s.StrictEquals(valStr(asConcatPtr(other).flatten()))
	}
	return false
}

func (s asciiString) baseObject(r *Runtime) *Object {
	ss := r.getStringSingleton()
	ss.value = strASCII(s)
	ss.setLength()
	return ss.val
}

func (s asciiString) hash(hash *maphash.Hash) uint64 {
	_, _ = hash.WriteString(string(s))
	h := hash.Sum64()
	hash.Reset()
	return h
}

func (s asciiString) CharAt(idx int) uint16 {
	return uint16(s[idx])
}

func (s asciiString) Length() int {
	return len(s)
}

func (s asciiString) Concat(other String) String {
	switch other.kind() {
	case kindASCII:
		o := asASCIIPayload(other.Value)
		totalLen := concatLength(len(s), len(o))
		if totalLen > concatThreshold {
			return strConcat(&concatString{left: strASCII(s), right: strASCII(o), length: totalLen})
		}
		return strASCII(s + o)
	case kindUnicode:
		o := asUnicodePayload(other.Value)
		totalLen := concatLength(len(s), o.Length())
		if totalLen > concatThreshold {
			return strConcat(&concatString{left: strASCII(s), right: strUnicode(o), length: totalLen})
		}
		b := make([]uint16, len(s)+len(o))
		b[0] = unistring.BOM
		for i := 0; i < len(s); i++ {
			b[i+1] = uint16(s[i])
		}
		copy(b[len(s)+1:], o[1:])
		return strUnicode(unicodeString(b))
	case kindImported:
		o := asImportedPtr(other.Value)
		o.ensureScanned()
		if o.u != nil {
			totalLen := concatLength(len(s), o.u.Length())
			if totalLen > concatThreshold {
				return strConcat(&concatString{left: strASCII(s), right: strUnicode(o.u), length: totalLen})
			}
			b := make([]uint16, len(s)+len(o.u))
			b[0] = unistring.BOM
			for i := 0; i < len(s); i++ {
				b[i+1] = uint16(s[i])
			}
			copy(b[len(s)+1:], o.u[1:])
			return strUnicode(unicodeString(b))
		}
		totalLen := concatLength(len(s), len(o.s))
		if totalLen > concatThreshold {
			return strConcat(&concatString{left: strASCII(s), right: strASCII(asciiString(o.s)), length: totalLen})
		}
		return strASCII(s + asciiString(o.s))
	case kindConcat:
		o := asConcatPtr(other.Value)
		return strConcat(&concatString{left: strASCII(s), right: strConcat(o), length: concatLength(len(s), o.length)})
	default:
		panic(unknownStringTypeErr(valStr(other)))
	}
}

func (s asciiString) Substring(start, end int) String {
	return strASCII(s[start:end])
}

func (s asciiString) CompareTo(other String) int {
	a, u := devirtualizeString(other)
	if u != nil {
		return -u.compareToAscii(s)
	}
	return strings.Compare(string(s), string(a))
}

func (s asciiString) index(substr String, start int) int {
	a, u := devirtualizeString(substr)
	if u == nil {
		if start > len(s) {
			return -1
		}
		p := strings.Index(string(s[start:]), string(a))
		if p >= 0 {
			return p + start
		}
	}
	return -1
}

func (s asciiString) lastIndex(substr String, pos int) int {
	a, u := devirtualizeString(substr)
	if u == nil {
		end := pos + len(a)
		var ss string
		if end > len(s) {
			ss = string(s)
		} else {
			ss = string(s[:end])
		}
		return strings.LastIndex(ss, string(a))
	}
	return -1
}

func (s asciiString) toLower() String {
	return strASCII(asciiString(strings.ToLower(string(s))))
}

func (s asciiString) toUpper() String {
	return strASCII(asciiString(strings.ToUpper(string(s))))
}

func (s asciiString) toTrimmedUTF8() string {
	return strings.TrimSpace(string(s))
}

func (s asciiString) string() unistring.String {
	return unistring.String(s)
}

func (s asciiString) Export() interface{} {
	return string(s)
}

func (s asciiString) ExportType() reflect.Type {
	return reflectTypeString
}
