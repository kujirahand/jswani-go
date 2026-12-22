package jswani

import (
	"errors"
	"math"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kujirahand/jswani-go/unistring"
)

// jsonScanMaxDepth matches encoding/json's nesting limit; deeper input falls
// back to the legacy decoder.
const jsonScanMaxDepth = 10000

var errJSONScan = errors.New("json scan: unsupported input")

// jsonScanner is a hand-written JSON parser used as the JSON.parse fast path.
// It accepts exactly the valid documents encoding/json accepts; on anything
// else it fails with errJSONScan and the caller falls back to the legacy path.
type jsonScanner struct {
	r     *Runtime
	s     string
	pos   int
	depth int
	buf   []byte

	// Scratch stacks shared by all nested containers in one scan: array
	// elements are collected in vals, object members in keys/vals pairs.
	// Each container records the stack heights on entry and restores them
	// when it closes, so the backing arrays are allocated once and reused
	// for the whole document instead of growing a fresh slice per container.
	vals []Value
	keys []unistring.String

	// One-entry memo of the last directly built member key sequence and
	// its folded shape. JSON documents commonly repeat the same object
	// shape (arrays of records), and comparing the key sequence is much
	// cheaper than re-folding every transition through the shape table.
	shapeKeys   []unistring.String
	shapeCached *shape

	// Source tracking for the reviver context argument. When track is set,
	// every value() call leaves its node in last, and nodes is a scratch
	// stack of child nodes parallel to vals.
	track bool
	last  *jsonSrcNode
	nodes []*jsonSrcNode
}

// jsonSrcNode records where a parsed value came from, for the "source"
// property of the JSON.parse reviver context. Primitive nodes keep their raw
// text; container nodes keep their children.
type jsonSrcNode struct {
	val       Value
	src       string
	primitive bool
	elems     []*jsonSrcNode          // array elements
	props     map[string]*jsonSrcNode // object members (last duplicate wins)
}

func (r *Runtime) builtinJSON_scan(text string) (Value, error) {
	v, _, err := r.builtinJSON_scanSource(text, false)
	return v, err
}

// builtinJSON_scanSource is builtinJSON_scan that additionally builds the
// source tree when track is set.
func (r *Runtime) builtinJSON_scanSource(text string, track bool) (Value, *jsonSrcNode, error) {
	sc := jsonScanner{r: r, s: text, track: track}
	sc.skipWS()
	v, err := sc.value()
	if err != nil {
		return Value{}, nil, err
	}
	sc.skipWS()
	if sc.pos != len(sc.s) {
		return Value{}, nil, errJSONScan
	}
	return v, sc.last, nil
}

func (sc *jsonScanner) skipWS() {
	for sc.pos < len(sc.s) {
		switch sc.s[sc.pos] {
		case ' ', '\t', '\n', '\r':
			sc.pos++
		default:
			return
		}
	}
}

func (sc *jsonScanner) literal(word string, v Value) (Value, error) {
	if len(sc.s)-sc.pos < len(word) || sc.s[sc.pos:sc.pos+len(word)] != word {
		return Value{}, errJSONScan
	}
	sc.pos += len(word)
	return v, nil
}

func (sc *jsonScanner) value() (Value, error) {
	start := sc.pos
	v, err := sc.valueInner()
	if err == nil && sc.track && sc.s[start] != '{' && sc.s[start] != '[' {
		sc.last = &jsonSrcNode{val: v, src: sc.s[start:sc.pos], primitive: true}
	}
	return v, err
}

func (sc *jsonScanner) valueInner() (Value, error) {
	if sc.pos >= len(sc.s) {
		return Value{}, errJSONScan
	}
	switch c := sc.s[sc.pos]; {
	case c == '{':
		return sc.object()
	case c == '[':
		return sc.array()
	case c == '"':
		str, err := sc.str()
		if err != nil {
			return Value{}, err
		}
		return valStr(newStringValue(str)), nil
	case c == 't':
		return sc.literal("true", valueTrue)
	case c == 'f':
		return sc.literal("false", valueFalse)
	case c == 'n':
		return sc.literal("null", _null)
	case c == '-' || (c >= '0' && c <= '9'):
		return sc.number()
	}
	return Value{}, errJSONScan
}

func (sc *jsonScanner) object() (Value, error) {
	sc.depth++
	if sc.depth > jsonScanMaxDepth {
		return Value{}, errJSONScan
	}
	sc.pos++ // '{'
	keyMark := len(sc.keys)
	valMark := len(sc.vals)
	nodeMark := len(sc.nodes)
	sc.skipWS()
	if sc.pos < len(sc.s) && sc.s[sc.pos] == '}' {
		sc.pos++
		sc.depth--
		v := valObj(sc.r.NewObject())
		if sc.track {
			sc.last = &jsonSrcNode{val: v}
		}
		return v, nil
	}
	for {
		sc.skipWS()
		if sc.pos >= len(sc.s) || sc.s[sc.pos] != '"' {
			return Value{}, errJSONScan
		}
		key, err := sc.str()
		if err != nil {
			return Value{}, errJSONScan
		}
		sc.skipWS()
		if sc.pos >= len(sc.s) || sc.s[sc.pos] != ':' {
			return Value{}, errJSONScan
		}
		sc.pos++
		sc.skipWS()
		v, err := sc.value()
		if err != nil {
			return Value{}, errJSONScan
		}
		sc.keys = append(sc.keys, unistring.NewFromString(key))
		sc.vals = append(sc.vals, v)
		if sc.track {
			sc.nodes = append(sc.nodes, sc.last)
		}
		sc.skipWS()
		if sc.pos >= len(sc.s) {
			return Value{}, errJSONScan
		}
		switch sc.s[sc.pos] {
		case ',':
			sc.pos++
		case '}':
			sc.pos++
			sc.depth--
			object := sc.buildObject(sc.keys[keyMark:], sc.vals[valMark:])
			if sc.track {
				node := &jsonSrcNode{val: valObj(object), props: make(map[string]*jsonSrcNode, len(sc.nodes)-nodeMark)}
				for i, n := range sc.nodes[nodeMark:] {
					node.props[sc.keys[keyMark+i].String()] = n
				}
				sc.nodes = sc.nodes[:nodeMark]
				sc.last = node
			}
			sc.keys = sc.keys[:keyMark]
			sc.vals = sc.vals[:valMark]
			return valObj(object), nil
		default:
			return Value{}, errJSONScan
		}
	}
}

// jsonScanDirectBuildMax is the largest member count for which buildObject
// checks for duplicate keys with a linear scan. Larger objects are built
// with the regular per-key path, which handles duplicates natively.
const jsonScanDirectBuildMax = 128

// buildObject constructs the object for one scanned object literal from its
// member keys and values. When the members are eligible (no duplicate keys,
// no integer-index keys, within the shape size limit) the shape is folded in
// one pass and the slots are filled at their final size; otherwise the
// members are stored with the regular per-key path, which yields identical
// property order and duplicate handling.
func (sc *jsonScanner) buildObject(keys []unistring.String, values []Value) *Object {
	object := sc.r.NewObject()
	n := len(keys)
	if n == 0 || n > shapeMaxProps || n > jsonScanDirectBuildMax {
		for i, key := range keys {
			object.self._putProp(key, values[i], true, true, true)
		}
		return object
	}
	if cached := sc.memoizedShape(keys); cached != nil {
		object.self.(*baseObject).initShapeSlots(cached, values)
		return object
	}
	shape := sc.r.shapes.child(nil, keys[0])
	if shape == nil {
		return sc.buildObjectSlow(object, keys, values)
	}
	for i := 1; i < n; i++ {
		key := keys[i]
		if isArrayIdxName(key) {
			return sc.buildObjectSlow(object, keys, values)
		}
		for j := 0; j < i; j++ {
			if keys[j] == key {
				return sc.buildObjectSlow(object, keys, values)
			}
		}
		shape = sc.r.shapes.child(shape, key)
		if shape == nil {
			return sc.buildObjectSlow(object, keys, values)
		}
	}
	if isArrayIdxName(keys[0]) {
		return sc.buildObjectSlow(object, keys, values)
	}
	sc.shapeKeys = append(sc.shapeKeys[:0], keys...)
	sc.shapeCached = shape
	object.self.(*baseObject).initShapeSlots(shape, values)
	return object
}

// memoizedShape returns the folded shape for an exact repeat of the last
// directly built key sequence, or nil. A hit implies the sequence passed
// the direct-build eligibility checks (no duplicates, no index names,
// within the shape limit) when it was memoized.
func (sc *jsonScanner) memoizedShape(keys []unistring.String) *shape {
	if sc.shapeCached == nil || len(keys) != len(sc.shapeKeys) {
		return nil
	}
	for i, key := range keys {
		if sc.shapeKeys[i] != key {
			return nil
		}
	}
	return sc.shapeCached
}

func (sc *jsonScanner) buildObjectSlow(object *Object, keys []unistring.String, values []Value) *Object {
	for i, key := range keys {
		object.self._putProp(key, values[i], true, true, true)
	}
	return object
}

func (sc *jsonScanner) array() (Value, error) {
	sc.depth++
	if sc.depth > jsonScanMaxDepth {
		return Value{}, errJSONScan
	}
	sc.pos++ // '['
	mark := len(sc.vals)
	nodeMark := len(sc.nodes)
	sc.skipWS()
	if sc.pos < len(sc.s) && sc.s[sc.pos] == ']' {
		sc.pos++
		sc.depth--
		v := valObj(sc.r.newArrayValues(make([]Value, 0)))
		if sc.track {
			sc.last = &jsonSrcNode{val: v}
		}
		return v, nil
	}
	for {
		sc.skipWS()
		v, err := sc.value()
		if err != nil {
			return Value{}, err
		}
		sc.vals = append(sc.vals, v)
		if sc.track {
			sc.nodes = append(sc.nodes, sc.last)
		}
		sc.skipWS()
		if sc.pos >= len(sc.s) {
			return Value{}, errJSONScan
		}
		switch sc.s[sc.pos] {
		case ',':
			sc.pos++
		case ']':
			sc.pos++
			sc.depth--
			values := make([]Value, len(sc.vals)-mark)
			copy(values, sc.vals[mark:])
			sc.vals = sc.vals[:mark]
			arr := valObj(sc.r.newArrayValues(values))
			if sc.track {
				elems := make([]*jsonSrcNode, len(sc.nodes)-nodeMark)
				copy(elems, sc.nodes[nodeMark:])
				sc.nodes = sc.nodes[:nodeMark]
				sc.last = &jsonSrcNode{val: arr, elems: elems}
			}
			return arr, nil
		default:
			return Value{}, errJSONScan
		}
	}
}

func (sc *jsonScanner) number() (Value, error) {
	s := sc.s
	start := sc.pos
	i := start
	neg := false
	if s[i] == '-' {
		neg = true
		i++
	}
	if i >= len(s) {
		return Value{}, errJSONScan
	}
	intStart := i
	if s[i] == '0' {
		i++
	} else if s[i] >= '1' && s[i] <= '9' {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	} else {
		return Value{}, errJSONScan
	}
	intEnd := i
	simple := true
	if i < len(s) && s[i] == '.' {
		simple = false
		i++
		d := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == d {
			return Value{}, errJSONScan
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		simple = false
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		d := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == d {
			return Value{}, errJSONScan
		}
	}
	sc.pos = i

	if simple && !neg && intEnd-intStart <= 15 {
		var n int64
		for j := intStart; j < intEnd; j++ {
			n = n*10 + int64(s[j]-'0')
		}
		return floatToValue(float64(n)), nil
	}

	f, err := strconv.ParseFloat(s[start:i], 64)
	if err != nil {
		// encoding/json accepts any non-overflow ParseFloat result,
		// including denormals and underflow to zero (both report
		// ErrRange); only overflow to ±Inf is an error there.
		if math.IsInf(f, 0) {
			return Value{}, errJSONScan
		}
	}
	return floatToValue(f), nil
}

// appendJSONRaw copies a raw (escape-free) string segment, replacing
// invalid UTF-8 bytes with U+FFFD exactly as encoding/json's string
// coercion does.
func appendJSONRaw(buf []byte, seg string) []byte {
	for len(seg) > 0 {
		if seg[0] < utf8.RuneSelf {
			buf = append(buf, seg[0])
			seg = seg[1:]
			continue
		}
		r, size := utf8.DecodeRuneInString(seg)
		if r == utf8.RuneError && size == 1 {
			buf = utf8.AppendRune(buf, utf8.RuneError)
			seg = seg[1:]
			continue
		}
		buf = append(buf, seg[:size]...)
		seg = seg[size:]
	}
	return buf
}

// str scans a string literal starting at the opening quote and returns its
// decoded contents.
func (sc *jsonScanner) str() (string, error) {
	s := sc.s
	start := sc.pos + 1
	i := start
	for i < len(s) {
		c := s[i]
		if c == '"' {
			sc.pos = i + 1
			return s[start:i], nil
		}
		if c == '\\' {
			break
		}
		if c < 0x20 {
			return "", errJSONScan
		}
		if c >= utf8.RuneSelf {
			if r, size := utf8.DecodeRuneInString(s[i:]); r == utf8.RuneError && size == 1 {
				break // invalid UTF-8: slow path coerces it to U+FFFD
			} else {
				i += size
				continue
			}
		}
		i++
	}
	if i >= len(s) {
		return "", errJSONScan
	}

	// Slow path: the string contains escapes or invalid UTF-8.
	buf := appendJSONRaw(sc.buf[:0], s[start:i])
	for i < len(s) {
		c := s[i]
		switch {
		case c == '"':
			sc.buf = buf
			sc.pos = i + 1
			return string(buf), nil
		case c == '\\':
			i++
			if i >= len(s) {
				return "", errJSONScan
			}
			switch s[i] {
			case '"', '\\', '/':
				buf = append(buf, s[i])
			case 'b':
				buf = append(buf, '\b')
			case 'f':
				buf = append(buf, '\f')
			case 'n':
				buf = append(buf, '\n')
			case 'r':
				buf = append(buf, '\r')
			case 't':
				buf = append(buf, '\t')
			case 'u':
				rr, ok := jsonHex4(s, i+1)
				if !ok {
					return "", errJSONScan
				}
				i += 4
				if utf16.IsSurrogate(rr) {
					if i+6 < len(s) && s[i+1] == '\\' && s[i+2] == 'u' {
						if rr1, ok := jsonHex4(s, i+3); ok {
							if dec := utf16.DecodeRune(rr, rr1); dec != utf8.RuneError {
								buf = utf8.AppendRune(buf, dec)
								i += 6
								break
							}
						}
					}
					// Lone surrogate: carry it as WTF-8 instead of
					// replacing it with U+FFFD, so unistring.Scan
					// reconstructs the original code unit when this
					// buffer becomes a String (issue #201).
					buf = unistring.AppendWTF8(buf, uint16(rr))
				} else {
					buf = utf8.AppendRune(buf, rr)
				}
			default:
				return "", errJSONScan
			}
			i++
		case c < 0x20:
			return "", errJSONScan
		case c >= utf8.RuneSelf:
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && size == 1 {
				buf = utf8.AppendRune(buf, utf8.RuneError)
				i++
			} else {
				buf = append(buf, s[i:i+size]...)
				i += size
			}
		default:
			buf = append(buf, c)
			i++
		}
	}
	return "", errJSONScan
}

func jsonHex4(s string, i int) (rune, bool) {
	if i+4 > len(s) {
		return 0, false
	}
	var r rune
	for j := i; j < i+4; j++ {
		c := s[j]
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		case c >= 'a' && c <= 'f':
			c = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			c = c - 'A' + 10
		default:
			return 0, false
		}
		r = r<<4 | rune(c)
	}
	return r, true
}
