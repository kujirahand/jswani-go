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

	// Fast path: hand-written scanner. Anything it does not accept cleanly is
	// re-run through the legacy decoder so error messages stay identical.
	value, err := r.builtinJSON_scan(text)
	if err != nil {
		var msg string
		value, msg = r.builtinJSON_parseLegacy(text)
		if msg != "" {
			panic(r.newError(r.getSyntaxError(), msg))
		}
	}

	var reviver func(FunctionCall) Value

	if arg1 := call.Argument(1); !isUndefinedValue(arg1) {
		reviver, _ = arg1.ToObject(r).self.assertCallable()
	}

	if reviver != nil {
		root := r.NewObject()
		createDataPropertyOrThrow(root, valStr(stringEmpty), value)
		return r.builtinJSON_reviveWalk(reviver, root, valStr(stringEmpty))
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

func (r *Runtime) builtinJSON_reviveWalk(reviver func(FunctionCall) Value, holder *Object, name Value) Value {
	value := nilSafe(holder.get(name, Value{}))

	if object, ok := asObject(value); ok {
		if isArray(object) {
			length := toLength(object.self.getStr("length", Value{}))
			for index := int64(0); index < length; index++ {
				name := asciiString(strconv.FormatInt(index, 10))
				value := r.builtinJSON_reviveWalk(reviver, object, valStr(strASCII(name)))
				if isUndefinedValue(value) {
					object.delete(valStr(strASCII(name)), false)
				} else {
					createDataProperty(object, valStr(strASCII(name)), value)
				}
			}
		} else {
			for _, name := range object.self.stringKeys(false, nil) {
				value := r.builtinJSON_reviveWalk(reviver, object, name)
				if isUndefinedValue(value) {
					object.self.deleteStr(name.string(), false)
				} else {
					createDataProperty(object, name, value)
				}
			}
		}
	}
	return reviver(FunctionCall{
		This:      valObj(holder),
		Arguments: []Value{name, value},
	})
}

type _builtinJSON_stringifyContext struct {
	r                *Runtime
	stack            []*Object
	keysStack        [][]Value
	propertyList     []Value
	replacerFunction func(FunctionCall) Value
	gap, indent      string
	buf              bytes.Buffer
	allAscii         bool
}

func (r *Runtime) builtinJSON_stringify(call FunctionCall) Value {
	ctx := _builtinJSON_stringifyContext{
		r:        r,
		allAscii: true,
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

	if ctx.do(call.Argument(0)) {
		if ctx.allAscii {
			return valStr(strASCII(asciiString(ctx.buf.String())))
		} else {
			return valStr(strImported(&importedString{
				s: ctx.buf.String(),
			}))
		}
	}
	return _undefined
}

func (ctx *_builtinJSON_stringifyContext) do(v Value) bool {
	holder := ctx.r.NewObject()
	createDataPropertyOrThrow(holder, valStr(stringEmpty), v)
	return ctx.str(valStr(stringEmpty), holder)
}

func (ctx *_builtinJSON_stringifyContext) str(key Value, holder *Object) bool {
	value := nilSafe(holder.get(key, Value{}))

	switch kindOf(value) {
	case kindObject, kindBigInt:
		if toJSON, ok := asObject(ctx.r.getVStr(value, "toJSON")); ok {
			if c, ok := toJSON.self.assertCallable(); ok {
				value = c(FunctionCall{
					This:      value,
					Arguments: []Value{key},
				})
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
		ctx.buf.WriteString(value.String())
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

	for i := int64(0); i < length; i++ {
		if !ctx.str(valStr(strASCII(asciiString(strconv.FormatInt(i, 10)))), array) {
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

func (ctx *_builtinJSON_stringifyContext) jo(object *Object) {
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

	empty := true
	for _, name := range props {
		off := ctx.buf.Len()
		if !empty {
			ctx.buf.WriteString(separator)
		}
		ctx.quote(name.toString())
		if ctx.gap != "" {
			ctx.buf.WriteString(": ")
		} else {
			ctx.buf.WriteByte(':')
		}
		if ctx.str(name, object) {
			if empty {
				empty = false
			}
		} else {
			ctx.buf.Truncate(off)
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
