package jswani

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kujirahand/jswani-go/unistring"
)

const hex = "0123456789abcdef"

func (r *Runtime) builtinJSON_parse(call FunctionCall) Value {
	text := call.Argument(0).toString().String()

	var reviver func(FunctionCall) Value

	// A reviver that is not a callable object is ignored (the spec only
	// internalizes when IsCallable(reviver)); in particular null must not
	// throw here, and a syntax error in the text takes precedence anyway.
	if arg1 := call.Argument(1); !isUndefinedValue(arg1) {
		if o, ok := asObject(arg1); ok {
			reviver, _ = o.self.assertCallable()
		}
	}

	// Fast path: hand-written scanner. Anything it does not accept cleanly is
	// re-run through the legacy decoder so error messages stay identical.
	// The legacy path builds no source tree, so contexts then have no source.
	value, node, err := r.builtinJSON_scanSource(text, reviver != nil)
	if err != nil {
		var msg string
		node = nil
		value, msg = r.builtinJSON_parseLegacy(text)
		if msg != "" {
			panic(r.newError(r.getSyntaxError(), msg))
		}
	}

	if reviver != nil {
		root := r.NewObject()
		createDataPropertyOrThrow(root, valStr(stringEmpty), value)
		return r.builtinJSON_reviveWalk(reviver, root, valStr(stringEmpty), node)
	}

	return value
}

// builtinJSON_parseLegacy parses text with encoding/json's Decoder. On failure
// it returns the exact SyntaxError message JSON.parse has always produced.
func (r *Runtime) builtinJSON_parseLegacy(text string) (Value, string) {
	d := json.NewDecoder(strings.NewReader(text))

	value, err := r.builtinJSON_decodeValue(d)
	if errors.Is(err, io.EOF) {
		return Value{}, fmt.Sprintf("Unexpected end of JSON input (%v)", err.Error())
	}
	if err != nil {
		return Value{}, err.Error()
	}

	if tok, err := d.Token(); err != io.EOF {
		return Value{}, fmt.Sprintf("Unexpected token at the end: %v", tok)
	}
	return value, ""
}

func (r *Runtime) builtinJSON_decodeToken(d *json.Decoder, tok json.Token) (Value, error) {
	switch tok := tok.(type) {
	case json.Delim:
		switch tok {
		case '{':
			o, err := r.builtinJSON_decodeObject(d)
			return valObj(o), err
		case '[':
			o, err := r.builtinJSON_decodeArray(d)
			return valObj(o), err
		}
	case nil:
		return _null, nil
	case string:
		return valStr(newStringValue(tok)), nil
	case float64:
		return floatToValue(tok), nil
	case bool:
		if tok {
			return valueTrue, nil
		}
		return valueFalse, nil
	}
	return Value{}, fmt.Errorf("Unexpected token (%T): %v", tok, tok)
}

func (r *Runtime) builtinJSON_decodeValue(d *json.Decoder) (Value, error) {
	tok, err := d.Token()
	if err != nil {
		return Value{}, err
	}
	return r.builtinJSON_decodeToken(d, tok)
}

func (r *Runtime) builtinJSON_decodeObject(d *json.Decoder) (*Object, error) {
	object := r.NewObject()
	for {
		key, end, err := r.builtinJSON_decodeObjectKey(d)
		if err != nil {
			return nil, err
		}
		if end {
			break
		}
		value, err := r.builtinJSON_decodeValue(d)
		if err != nil {
			return nil, err
		}

		object.self._putProp(unistring.NewFromString(key), value, true, true, true)
	}
	return object, nil
}

func (r *Runtime) builtinJSON_decodeObjectKey(d *json.Decoder) (string, bool, error) {
	tok, err := d.Token()
	if err != nil {
		return "", false, err
	}
	switch tok := tok.(type) {
	case json.Delim:
		if tok == '}' {
			return "", true, nil
		}
	case string:
		return tok, false, nil
	}

	return "", false, fmt.Errorf("Unexpected token (%T): %v", tok, tok)
}

func (r *Runtime) builtinJSON_decodeArray(d *json.Decoder) (*Object, error) {
	arrayValue := make([]Value, 0, 8)
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		if delim, ok := tok.(json.Delim); ok {
			if delim == ']' {
				break
			}
		}
		value, err := r.builtinJSON_decodeToken(d, tok)
		if err != nil {
			return nil, err
		}
		arrayValue = append(arrayValue, value)
	}
	return r.newArrayValues(arrayValue), nil
}

func (r *Runtime) builtinJSON_reviveWalk(reviver func(FunctionCall) Value, holder *Object, name Value, node *jsonSrcNode) Value {
	value := nilSafe(holder.get(name, Value{}))

	// The source node only applies while the value is still the one parsed
	// from the text; a replaced value has no source.
	if node != nil {
		o, isObj := asObject(value)
		po, _ := asObject(node.val)
		if isObj {
			if po != o {
				node = nil
			}
		} else if !node.primitive || !value.SameAs(node.val) {
			node = nil
		}
	}

	if object, ok := asObject(value); ok {
		if isArray(object) {
			length := toLength(object.self.getStr("length", Value{}))
			for index := int64(0); index < length; index++ {
				name := asciiString(strconv.FormatInt(index, 10))
				var child *jsonSrcNode
				if node != nil && index < int64(len(node.elems)) {
					child = node.elems[index]
				}
				value := r.builtinJSON_reviveWalk(reviver, object, valStr(strASCII(name)), child)
				if isUndefinedValue(value) {
					object.delete(valStr(strASCII(name)), false)
				} else {
					createDataProperty(object, valStr(strASCII(name)), value)
				}
			}
		} else {
			for _, name := range object.self.stringKeys(false, nil) {
				var child *jsonSrcNode
				if node != nil {
					child = node.props[name.String()]
				}
				value := r.builtinJSON_reviveWalk(reviver, object, name, child)
				if isUndefinedValue(value) {
					object.self.deleteStr(name.string(), false)
				} else {
					createDataProperty(object, name, value)
				}
			}
		}
	}
	context := r.NewObject()
	if node != nil && node.primitive {
		createDataPropertyOrThrow(context, valStr(strASCII("source")), valStr(newStringValue(node.src)))
	}
	return reviver(FunctionCall{
		This:      valObj(holder),
		Arguments: []Value{name, value, valObj(context)},
	})
}

type _builtinJSON_stringifyContext struct {
	r                *Runtime
	stack            []*Object
	keysStack        [][]Value
	propertyList     []Value
	replacerFunction func(FunctionCall) Value
	gap, indent      string
	buf              *bytes.Buffer
	allAscii         bool
	// pooled is true when buf is the Runtime's cached buffer, to be
	// returned when the outermost stringify finishes.
	pooled bool

	// toJSONFlagsReady is set only by builtinJSON_stringify. Together with
	// the shape's recorded toJSON slot it lets strFetched skip the
	// per-object toJSON lookup for plain objects and arrays whose standard
	// prototype chain provably has no "toJSON". The chain is re-examined
	// for every value (see toJSONSkippable), because user code can run
	// during serialization — a getter, an accessor element or a Proxy
	// trap, not just a toJSON call — and install a prototype toJSON
	// mid-serialization. toJSONInvoked additionally disables the skip
	// once a toJSON has actually been called, as defence in depth.
	toJSONFlagsReady, toJSONInvoked bool
}

// protoChainHasToJSON reports whether any object in proto's prototype
// chain has an own "toJSON" property.
func protoChainHasToJSON(proto *Object) bool {
	for p := proto; p != nil; p = p.Prototype() {
		if !isEmptyValue(p.self.getOwnPropStr("toJSON")) {
			return true
		}
	}
	return false
}

// toJSONSkippable reports whether the toJSON lookup for value can be
// skipped because the value provably has no toJSON: its own shape records
// no "toJSON" slot and its prototype is a standard prototype whose chain
// currently has no "toJSON". The chain walk is repeated for every value
// rather than snapshotted when the stringify call started: user code may
// run at any point during serialization (getters, Proxy traps, a nested
// toJSON) and install a prototype toJSON that later values must observe.
// Walking the one or two standard prototypes stays cheaper than the full
// property lookup being skipped.
func (ctx *_builtinJSON_stringifyContext) toJSONSkippable(value Value) bool {
	if !ctx.toJSONFlagsReady || ctx.toJSONInvoked || ctx.replacerFunction != nil {
		return false
	}
	o, ok := asObject(value)
	if !ok {
		return false
	}
	if self, ok := o.self.(*baseObject); ok {
		if self.dict() || self.shape == nil || self.shape.toJSONPlus != 0 {
			return false
		}
		if self.prototype == ctx.r.global.ObjectPrototype {
			return !protoChainHasToJSON(ctx.r.global.ObjectPrototype)
		}
		return false
	}
	if self, ok := o.self.(*arrayObject); ok {
		if self.dict() || (self.shape != nil && self.shape.toJSONPlus != 0) {
			return false
		}
		if self.prototype == ctx.r.getArrayPrototype() {
			return !protoChainHasToJSON(ctx.r.getArrayPrototype())
		}
	}
	return false
}

// jsonStringifyBufMaxCache bounds the capacity of the cached stringify
// buffer; larger outputs do not pin their memory in the Runtime.
const jsonStringifyBufMaxCache = 32 << 20

// takeJSONStringifyBuf returns an output buffer for a stringify call. The
// outermost call (depth 0) gets the Runtime's cached buffer, or a fresh
// one that becomes the cache when returned; nested calls (via toJSON or a
// replacer) always get a fresh buffer.
func (r *Runtime) takeJSONStringifyBuf() (*bytes.Buffer, bool) {
	if r.jsonStringifyDepth != 0 {
		return &bytes.Buffer{}, false
	}
	if r.jsonStringifyBuf != nil {
		buf := r.jsonStringifyBuf
		r.jsonStringifyBuf = nil
		return buf, true
	}
	return &bytes.Buffer{}, true
}

// putJSONStringifyBuf returns a buffer obtained from takeJSONStringifyBuf
// to the Runtime cache, provided it did not grow unboundedly.
func (r *Runtime) putJSONStringifyBuf(buf *bytes.Buffer, pooled bool) {
	if !pooled {
		return
	}
	if buf.Cap() <= jsonStringifyBufMaxCache {
		buf.Reset()
		r.jsonStringifyBuf = buf
	}
}

func (r *Runtime) builtinJSON_stringify(call FunctionCall) Value {
	buf, pooled := r.takeJSONStringifyBuf()
	r.jsonStringifyDepth++
	defer func() { r.jsonStringifyDepth-- }()

	ctx := _builtinJSON_stringifyContext{
		r:        r,
		allAscii: true,
		buf:      buf,
		pooled:   pooled,
	}

	replacer, _ := asObject(call.Argument(1))
	if replacer != nil {
		if isArray(replacer) {
			length := toLength(replacer.self.getStr("length", Value{}))
			seen := map[string]bool{}
			propertyList := make([]Value, length)
			length = 0
			for index := range propertyList {
				var name string
				value := replacer.self.getIdx(valueInt(int64(index)), Value{})
				switch kindOf(value) {
				case kindFloat, kindInt, kindASCII, kindUnicode, kindConcat, kindImported:
					name = value.String()
				case kindObject:
					v, _ := asObject(value)
					switch v.self.className() {
					case classNumber.String(), classString.String():
						name = value.String()
					default:
						continue
					}
				default:
					continue
				}
				if seen[name] {
					continue
				}
				seen[name] = true
				propertyList[length] = valStr(newStringValue(name))
				length += 1
			}
			ctx.propertyList = propertyList[0:length]
		} else if c, ok := replacer.self.assertCallable(); ok {
			ctx.replacerFunction = c
		}
	}
	if spaceValue := call.Argument(2); !isUndefinedValue(spaceValue) {
		if o, ok := asObject(spaceValue); ok {
			switch oImpl := o.self.(type) {
			case *primitiveValueObject:
				switch kindOf(oImpl.pValue) {
				case kindInt, kindFloat:
					spaceValue = o.ToNumber()
				}
			case *stringObject:
				spaceValue = o.ToString()
			}
		}
		isNum := false
		var num int64
		if i, ok := asInt(spaceValue); ok {
			num = i
			isNum = true
		} else if f, ok := asFloat(spaceValue); ok {
			num = int64(f)
			isNum = true
		}
		if isNum {
			if num > 0 {
				if num > 10 {
					num = 10
				}
				ctx.gap = strings.Repeat(" ", int(num))
			}
		} else {
			if s, ok := asString(spaceValue); ok {
				str := s.String()
				if len(str) > 10 {
					ctx.gap = str[:10]
				} else {
					ctx.gap = str
				}
			}
		}
	}

	ctx.toJSONFlagsReady = true

	if ctx.do(call.Argument(0)) {
		text := ctx.buf.String()
		r.putJSONStringifyBuf(ctx.buf, ctx.pooled)
		if ctx.allAscii {
			return valStr(strASCII(asciiString(text)))
		} else {
			return valStr(strImported(&importedString{
				s: text,
			}))
		}
	}
	r.putJSONStringifyBuf(ctx.buf, ctx.pooled)
	return _undefined
}

func (ctx *_builtinJSON_stringifyContext) do(v Value) bool {
	holder := ctx.r.NewObject()
	createDataPropertyOrThrow(holder, valStr(stringEmpty), v)
	return ctx.str(valStr(stringEmpty), holder)
}

func (ctx *_builtinJSON_stringifyContext) str(key Value, holder *Object) bool {
	return ctx.strFetched(key, holder, nilSafe(holder.get(key, Value{})))
}

// strFetched is str with the holder lookup already done. Callers that hold
// the value directly (dense array elements, shape slots) use it to skip the
// per-key property lookup; the value must be exactly what
// holder.get(key) would return for an own data property.
func (ctx *_builtinJSON_stringifyContext) strFetched(key Value, holder *Object, value Value) bool {

	switch kindOf(value) {
	case kindObject, kindBigInt:
		if !ctx.toJSONSkippable(value) {
			if toJSON, ok := asObject(ctx.r.getVStr(value, "toJSON")); ok {
				if c, ok := toJSON.self.assertCallable(); ok {
					ctx.toJSONInvoked = true
					value = c(FunctionCall{
						This:      value,
						Arguments: []Value{key},
					})
				}
			}
		}
	}

	if ctx.replacerFunction != nil {
		value = ctx.replacerFunction(FunctionCall{
			This:      valObj(holder),
			Arguments: []Value{key, value},
		})
	}

	if o, ok := asObject(value); ok {
		switch o1 := o.self.(type) {
		case *primitiveValueObject:
			switch kindOf(o1.pValue) {
			case kindInt, kindFloat:
				value = o.ToNumber()
			default:
				value = o1.pValue
			}
		case *stringObject:
			value = valStr(o.toString())
		case *objectGoReflect:
			if o1.toJson != nil {
				value = ctx.r.ToValue(o1.toJson())
			} else if v, ok := o1.origValue.Interface().(json.Marshaler); ok {
				b, err := v.MarshalJSON()
				if err != nil {
					panic(ctx.r.NewGoError(err))
				}
				ctx.buf.Write(b)
				ctx.allAscii = false
				return true
			} else {
				switch o1.className() {
				case classNumber.String():
					value = o1.val.ordinaryToPrimitiveNumber()
				case classString.String():
					value = o1.val.ordinaryToPrimitiveString()
				case classBoolean.String():
					if o.ToInteger() != 0 {
						value = valueTrue
					} else {
						value = valueFalse
					}
				}
				if o1.exportType() == typeBigInt {
					value = o1.val.ordinaryToPrimitiveNumber()
				}
			}
		}
	}

	// Stage 6 (issue #37): the stage-3 residual type switch is now a kind
	// switch. With String a struct sharing the Value representation, the
	// kindOf + asString form no longer boxes (the +75,009 allocs/op measured
	// at stage 3 came from returning a String interface across a function
	// boundary).
	switch value.kind() {
	case kindBool:
		if asBoolRaw(value) {
			ctx.buf.WriteString("true")
		} else {
			ctx.buf.WriteString("false")
		}
	case kindASCII, kindUnicode, kindConcat, kindImported:
		s, _ := asString(value)
		ctx.quote(s)
	case kindInt:
		var tmp [20]byte
		ctx.buf.Write(strconv.AppendInt(tmp[:0], asIntRaw(value), 10))
	case kindFloat:
		if f := asFloatRaw(value); !math.IsNaN(f) && !math.IsInf(f, 0) {
			ctx.buf.WriteString(value.String())
		} else {
			ctx.buf.WriteString("null")
		}
	case kindNull:
		ctx.buf.WriteString("null")
	case kindBigInt:
		ctx.r.typeErrorResult(true, "Do not know how to serialize a BigInt")
	case kindObject:
		value1 := asObjectPtr(value)
		if value1.self.className() == classRawJSON.String() {
			ctx.buf.WriteString(value1.self.getStr("rawJSON", Value{}).String())
			return true
		}
		for _, object := range ctx.stack {
			if value1.SameAs(valObj(object)) {
				ctx.r.typeErrorResult(true, "Converting circular structure to JSON")
			}
		}
		ctx.stack = append(ctx.stack, value1)
		defer func() { ctx.stack = ctx.stack[:len(ctx.stack)-1] }()
		if _, ok := value1.self.assertCallable(); !ok {
			if isArray(value1) {
				ctx.ja(value1)
			} else {
				ctx.jo(value1)
			}
		} else {
			return false
		}
	default:
		return false
	}
	return true
}

func (ctx *_builtinJSON_stringifyContext) ja(array *Object) {
	var stepback string
	if ctx.gap != "" {
		stepback = ctx.indent
		ctx.indent += ctx.gap
	}
	length := toLength(array.self.getStr("length", Value{}))
	if length == 0 {
		ctx.indent = stepback
		ctx.buf.WriteString("[]")
		return
	}

	ctx.buf.WriteByte('[')
	var separator string
	if ctx.gap != "" {
		ctx.buf.WriteByte('\n')
		ctx.buf.WriteString(ctx.indent)
		separator = ",\n" + ctx.indent
	} else {
		separator = ","
	}

	// Without a replacer function, elements held directly in a dense
	// array's storage are exactly what the generic lookup would return for
	// an own data property, so they can be serialized without building the
	// index key and going through the property machinery. Holes and
	// wrapped properties (accessors, non-default attributes) may consult
	// the prototype chain or run user code and keep the generic path.
	var dense *arrayObject
	if ctx.replacerFunction == nil {
		dense, _ = array.self.(*arrayObject)
	}
	for i := int64(0); i < length; i++ {
		if !ctx.strArrayElem(array, dense, i) {
			ctx.buf.WriteString("null")
		}
		if i < length-1 {
			ctx.buf.WriteString(separator)
		}
	}
	if ctx.gap != "" {
		ctx.buf.WriteByte('\n')
		ctx.buf.WriteString(stepback)
		ctx.indent = stepback
	}
	ctx.buf.WriteByte(']')
}

// strArrayElem serializes one array element, returning false when the
// element must be written as null. dense, when non-nil, is the array's own
// dense storage (see ja). The storage is revalidated on every element:
// serializing an earlier element can run user code (a toJSON or a getter)
// that grows the array past the dense threshold, replacing array.self
// with a sparse array object; the captured dense storage is stale from
// that point on and writes or deletes made during the migration would be
// missed, so the element falls back to the generic lookup.
func (ctx *_builtinJSON_stringifyContext) strArrayElem(array *Object, dense *arrayObject, i int64) bool {
	if dense != nil {
		if cur, ok := array.self.(*arrayObject); !ok || cur != dense {
			dense = nil
		}
	}
	if dense != nil && i < int64(len(dense.values)) {
		if prop := dense.values[i]; !isEmptyValue(prop) {
			if _, isProp := asProp(prop); !isProp {
				if prop.kind() == kindObject || prop.kind() == kindBigInt {
					// toJSON processing needs the real key.
					return ctx.strFetched(valStr(strASCII(asciiString(strconv.FormatInt(i, 10)))), array, prop)
				}
				// For non-object values the key is never consulted (no
				// replacer function in this path), so it is not built.
				return ctx.strFetched(Value{}, array, prop)
			}
		}
	}
	return ctx.str(valStr(strASCII(asciiString(strconv.FormatInt(i, 10)))), array)
}

func (ctx *_builtinJSON_stringifyContext) jo(object *Object) {
	// Fast path: without a replacer (function or property list), a plain
	// shape-mode object whose keys are all non-index names enumerates in
	// shape order, which is exactly the [[OwnPropertyKeys]] order for such
	// objects, and raw slots are enumerable data properties with default
	// attributes. Reading them directly skips the per-key lookup.
	if ctx.propertyList == nil && ctx.replacerFunction == nil {
		if bo, ok := object.self.(*baseObject); ok && !bo.dict() && bo.shape != nil && !shapeHasIndexName(bo.shape.names) {
			ctx.joRun(object, bo)
			return
		}
	}
	ctx.joRun(object, nil)
}

func shapeHasIndexName(names []unistring.String) bool {
	for _, name := range names {
		if isArrayIdxName(name) {
			return true
		}
	}
	return false
}

// joRun serializes an object. When bo is non-nil, the member names and
// their enumerability are snapshotted from bo's shape on entry (mirroring
// EnumerableOwnPropertyNames), while the values are read live: raw slots
// are read directly, and everything else — including every member once
// user code (a getter or toJSON) has changed the shape, which invalidates
// the slot indices — goes through the generic per-key lookup with the
// snapshotted name.
func (ctx *_builtinJSON_stringifyContext) joRun(object *Object, bo *baseObject) {
	var sh *shape
	if bo != nil {
		sh = bo.shape
	}
	var stepback string
	if ctx.gap != "" {
		stepback = ctx.indent
		ctx.indent += ctx.gap
	}

	ctx.buf.WriteByte('{')
	mark := ctx.buf.Len()
	var separator string
	if ctx.gap != "" {
		ctx.buf.WriteByte('\n')
		ctx.buf.WriteString(ctx.indent)
		separator = ",\n" + ctx.indent
	} else {
		separator = ","
	}

	empty := true
	if bo != nil {
		// Snapshot enumerability on entry; shape.n <= shapeMaxProps (64),
		// so a uint64 mask covers every slot.
		var enumMask uint64
		for idx := range sh.names {
			if prop, isProp := asProp(*bo.shapeSlot(idx)); !isProp || prop.enumerable {
				enumMask |= 1 << uint(idx)
			}
		}
		for idx, name := range sh.names {
			if enumMask&(1<<uint(idx)) == 0 {
				continue
			}
			key := valStr(stringValueFromRaw(name))
			if bo.shape == sh {
				slot := *bo.shapeSlot(idx)
				if _, isProp := asProp(slot); !isProp {
					ctx.joWriteProp(key, &empty, separator, func() bool { return ctx.strFetched(key, object, slot) })
					continue
				}
			}
			// Accessor or non-default data property, or the shape changed
			// while serializing: read through the regular per-key path.
			ctx.joWriteProp(key, &empty, separator, func() bool { return ctx.str(key, object) })
		}
	} else {
		var props []Value
		if ctx.propertyList == nil {
			// Reuse the key slice for this nesting depth: a nested jo() call
			// uses a deeper slot, so this slice is not overwritten while it
			// is being iterated here.
			depth := len(ctx.stack) - 1
			for len(ctx.keysStack) <= depth {
				ctx.keysStack = append(ctx.keysStack, nil)
			}
			props = object.self.stringKeys(false, ctx.keysStack[depth][:0])
			ctx.keysStack[depth] = props
		} else {
			props = ctx.propertyList
		}
		for _, name := range props {
			ctx.joWriteProp(name, &empty, separator, func() bool { return ctx.str(name, object) })
		}
	}

	if empty {
		ctx.buf.Truncate(mark)
		ctx.indent = stepback
	} else {
		if ctx.gap != "" {
			ctx.buf.WriteByte('\n')
			ctx.buf.WriteString(stepback)
			ctx.indent = stepback
		}
	}
	ctx.buf.WriteByte('}')
}

// joWriteProp writes one object member (separator, quoted key, colon and
// value) at the current buffer position. writeVal serializes the value and
// returns false when the member must be omitted, in which case the buffer
// is rolled back to where the member started.
func (ctx *_builtinJSON_stringifyContext) joWriteProp(key Value, empty *bool, separator string, writeVal func() bool) {
	off := ctx.buf.Len()
	if !*empty {
		ctx.buf.WriteString(separator)
	}
	ctx.quote(key.toString())
	if ctx.gap != "" {
		ctx.buf.WriteString(": ")
	} else {
		ctx.buf.WriteByte(':')
	}
	if writeVal() {
		*empty = false
	} else {
		ctx.buf.Truncate(off)
	}
}

func (ctx *_builtinJSON_stringifyContext) quote(str String) {
	ctx.buf.WriteByte('"')
	if str.kind() == kindASCII {
		// Fast path: quote an ASCII string byte-wise without allocating
		// a utf16Reader. Escaping matches the generic path below exactly;
		// a byte >= 0x80 (not expected in an asciiString, handled for
		// safety) is written as the corresponding rune, as the generic
		// path's reader would yield it.
		s := asASCIIPayload(str.Value)
		start := 0
		for i := 0; i < len(s); i++ {
			c := s[i]
			var esc string
			escByte := byte(0)
			switch c {
			case '"', '\\':
				escByte = c
			case 0x08:
				esc = `\b`
			case 0x09:
				esc = `\t`
			case 0x0A:
				esc = `\n`
			case 0x0C:
				esc = `\f`
			case 0x0D:
				esc = `\r`
			default:
				if c >= 0x20 && c < 0x80 {
					continue
				}
			}
			if start < i {
				ctx.buf.WriteString(string(s[start:i]))
			}
			if escByte != 0 {
				ctx.buf.WriteByte('\\')
				ctx.buf.WriteByte(escByte)
			} else if esc != "" {
				ctx.buf.WriteString(esc)
			} else if c < 0x20 {
				ctx.buf.WriteString(`\u00`)
				ctx.buf.WriteByte(hex[c>>4])
				ctx.buf.WriteByte(hex[c&0xF])
			} else {
				ctx.buf.WriteRune(rune(c))
				ctx.allAscii = false
			}
			start = i + 1
		}
		if start < len(s) {
			ctx.buf.WriteString(string(s[start:]))
		}
		ctx.buf.WriteByte('"')
		return
	}
	reader := &lenientUtf16Decoder{utf16Reader: str.utf16Reader()}
	for {
		r, _, err := reader.ReadRune()
		if err != nil {
			break
		}
		switch r {
		case '"', '\\':
			ctx.buf.WriteByte('\\')
			ctx.buf.WriteByte(byte(r))
		case 0x08:
			ctx.buf.WriteString(`\b`)
		case 0x09:
			ctx.buf.WriteString(`\t`)
		case 0x0A:
			ctx.buf.WriteString(`\n`)
		case 0x0C:
			ctx.buf.WriteString(`\f`)
		case 0x0D:
			ctx.buf.WriteString(`\r`)
		default:
			if r < 0x20 {
				ctx.buf.WriteString(`\u00`)
				ctx.buf.WriteByte(hex[r>>4])
				ctx.buf.WriteByte(hex[r&0xF])
			} else {
				if utf16.IsSurrogate(r) {
					ctx.buf.WriteString(`\u`)
					ctx.buf.WriteByte(hex[r>>12])
					ctx.buf.WriteByte(hex[(r>>8)&0xF])
					ctx.buf.WriteByte(hex[(r>>4)&0xF])
					ctx.buf.WriteByte(hex[r&0xF])
				} else {
					ctx.buf.WriteRune(r)
					if ctx.allAscii && r >= utf8.RuneSelf {
						ctx.allAscii = false
					}
				}
			}
		}
	}
	ctx.buf.WriteByte('"')
}

func (r *Runtime) builtinJSON_rawJSON(call FunctionCall) Value {
	arg := call.Argument(0)

	var jsonString String
	switch kindOf(arg) {
	case kindASCII, kindUnicode, kindConcat, kindImported:
		jsonString, _ = asString(arg)
		if jsonString.Length() == 0 {
			panic(r.newSyntaxError("\"\" is unacceptable as raw JSON"))
		}
		first := jsonString.CharAt(0)
		last := jsonString.CharAt(jsonString.Length() - 1)
		if first == '{' || first == '[' ||
			first == ' ' || first == '\n' || first == '\r' || first == '\t' ||
			last == ' ' || last == '\n' || last == '\r' || last == '\t' {
			panic(r.newSyntaxError("\"" + arg.String() + "\" is unacceptable as raw JSON"))
		}
		if !json.Valid([]byte(jsonString.String())) {
			panic(r.newSyntaxError("\"" + arg.String() + "\" is not a valid JSON"))
		}
	case kindBool, kindInt, kindBigInt, kindFloat, kindNull:
		jsonString = arg.toString()
	case kindSymbol:
		panic(r.NewTypeError("Cannot convert a Symbol value to a string"))
	default:
		panic(r.newSyntaxError(arg.String() + " is not a valid JSON"))
	}

	o := r.newBaseObject(nil, classRawJSON)
	o._putProp("rawJSON", valStr(jsonString), false, true, false)
	o.preventExtensions(true)
	return valObj(o.val)
}

func (r *Runtime) builtinJSON_isRawJSON(call FunctionCall) Value {
	arg := call.Argument(0)
	if o, ok := asObject(arg); ok {
		if o.self.className() == classRawJSON.String() {
			return valueTrue
		}
	}
	return valueFalse
}

func (r *Runtime) getJSON() *Object {
	ret := r.global.JSON
	if ret == nil {
		JSON := r.newBaseObject(r.global.ObjectPrototype, classObject)
		ret = JSON.val
		r.global.JSON = ret
		JSON._putProp("parse", valObj(r.newNativeFunc(r.builtinJSON_parse, "parse", 2)), true, false, true)
		JSON._putProp("stringify", valObj(r.newNativeFunc(r.builtinJSON_stringify, "stringify", 3)), true, false, true)
		JSON._putProp("rawJSON", valObj(r.newNativeFunc(r.builtinJSON_rawJSON, "rawJSON", 1)), true, false, true)
		JSON._putProp("isRawJSON", valObj(r.newNativeFunc(r.builtinJSON_isRawJSON, "isRawJSON", 1)), true, false, true)
		JSON._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString(classJSON.String()))), false, false, true))
	}
	return ret
}
