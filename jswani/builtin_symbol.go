package jswani

import "github.com/kujirahand/jswani-go/unistring"

var (
	SymAsyncIterator      = newSymbol(strASCII(asciiString("Symbol.asyncIterator")))
	SymHasInstance        = newSymbol(strASCII(asciiString("Symbol.hasInstance")))
	SymIsConcatSpreadable = newSymbol(strASCII(asciiString("Symbol.isConcatSpreadable")))
	SymIterator           = newSymbol(strASCII(asciiString("Symbol.iterator")))
	SymMatch              = newSymbol(strASCII(asciiString("Symbol.match")))
	SymMatchAll           = newSymbol(strASCII(asciiString("Symbol.matchAll")))
	SymReplace            = newSymbol(strASCII(asciiString("Symbol.replace")))
	SymSearch             = newSymbol(strASCII(asciiString("Symbol.search")))
	SymSpecies            = newSymbol(strASCII(asciiString("Symbol.species")))
	SymSplit              = newSymbol(strASCII(asciiString("Symbol.split")))
	SymToPrimitive        = newSymbol(strASCII(asciiString("Symbol.toPrimitive")))
	SymToStringTag        = newSymbol(strASCII(asciiString("Symbol.toStringTag")))
	SymUnscopables        = newSymbol(strASCII(asciiString("Symbol.unscopables")))
)

func (r *Runtime) builtin_symbol(call FunctionCall) Value {
	var desc String
	if arg := call.Argument(0); !IsUndefined(arg) {
		desc = arg.toString()
	}
	return valSym(newSymbol(desc))
}

func (r *Runtime) symbolproto_tostring(call FunctionCall) Value {
	sym, ok := asSymbol(call.This)
	if !ok {
		if obj, ok := asObject(call.This); ok {
			if v, ok := obj.self.(*primitiveValueObject); ok {
				if sym1, ok := asSymbol(v.pValue); ok {
					sym = sym1
				}
			}
		}
	}
	if sym == nil {
		panic(r.NewTypeError("Method Symbol.prototype.toString is called on incompatible receiver"))
	}
	return valStr(sym.descriptiveString())
}

func (r *Runtime) symbolproto_valueOf(call FunctionCall) Value {
	_, ok := asSymbol(call.This)
	if ok {
		return call.This
	}

	if obj, ok := asObject(call.This); ok {
		if v, ok := obj.self.(*primitiveValueObject); ok {
			if sym, ok := asSymbol(v.pValue); ok {
				return valSym(sym)
			}
		}
	}

	panic(r.NewTypeError("Symbol.prototype.valueOf requires that 'this' be a Symbol"))
}

func (r *Runtime) symbol_for(call FunctionCall) Value {
	key := call.Argument(0).toString()
	keyStr := key.string()
	if v := r.symbolRegistry[keyStr]; v != nil {
		return valSym(v)
	}
	if r.symbolRegistry == nil {
		r.symbolRegistry = make(map[unistring.String]*Symbol)
	}
	v := newSymbol(key)
	r.symbolRegistry[keyStr] = v
	return valSym(v)
}

// isRegisteredSymbol reports whether s is in the GlobalSymbolRegistry, i.e. was created by Symbol.for().
func (r *Runtime) isRegisteredSymbol(s *Symbol) bool {
	// Symbol.for() uses the key as the description
	return !s.desc.IsZero() && r.symbolRegistry[s.desc.string()] == s
}

func (r *Runtime) symbol_keyfor(call FunctionCall) Value {
	arg := call.Argument(0)
	sym, ok := asSymbol(arg)
	if !ok {
		panic(r.NewTypeError("%s is not a symbol", arg.String()))
	}
	for key, s := range r.symbolRegistry {
		if s == sym {
			return valStr(stringValueFromRaw(key))
		}
	}
	return _undefined
}

func (r *Runtime) thisSymbolValue(v Value) *Symbol {
	if sym, ok := asSymbol(v); ok {
		return sym
	}
	if obj, ok := asObject(v); ok {
		if pVal, ok := obj.self.(*primitiveValueObject); ok {
			if sym, ok := asSymbol(pVal.pValue); ok {
				return sym
			}
		}
	}
	panic(r.NewTypeError("Value is not a Symbol"))
}

func (r *Runtime) createSymbolProto(val *Object) objectImpl {
	o := &baseObject{
		class:      classObject,
		val:        val,
		extensible: true,
		prototype:  r.global.ObjectPrototype,
	}
	o.init()

	o._putProp("constructor", valObj(r.getSymbol()), true, false, true)
	o.setOwnStr("description", valProp(&valueProperty{
		configurable: true,
		getterFunc: r.newNativeFunc(func(call FunctionCall) Value {
			return valStr(r.thisSymbolValue(call.This).desc)
		}, "get description", 0),
		accessor: true,
	}), false)
	o._putProp("toString", valObj(r.newNativeFunc(r.symbolproto_tostring, "toString", 0)), true, false, true)
	o._putProp("valueOf", valObj(r.newNativeFunc(r.symbolproto_valueOf, "valueOf", 0)), true, false, true)
	o._putSym(SymToPrimitive, valueProp(valObj(r.newNativeFunc(r.symbolproto_valueOf, "[Symbol.toPrimitive]", 1)), false, false, true))
	o._putSym(SymToStringTag, valueProp(valStr(newStringValue("Symbol")), false, false, true))

	return o
}

func (r *Runtime) createSymbol(val *Object) objectImpl {
	o := r.newNativeFuncAndConstruct(val, r.builtin_symbol, func(args []Value, newTarget *Object) *Object {
		panic(r.NewTypeError("Symbol is not a constructor"))
	}, r.getSymbolPrototype(), "Symbol", _positiveZero)

	o._putProp("for", valObj(r.newNativeFunc(r.symbol_for, "for", 1)), true, false, true)
	o._putProp("keyFor", valObj(r.newNativeFunc(r.symbol_keyfor, "keyFor", 1)), true, false, true)

	for _, s := range []*Symbol{
		SymAsyncIterator,
		SymHasInstance,
		SymIsConcatSpreadable,
		SymIterator,
		SymMatch,
		SymMatchAll,
		SymReplace,
		SymSearch,
		SymSpecies,
		SymSplit,
		SymToPrimitive,
		SymToStringTag,
		SymUnscopables,
	} {
		n := asASCIIPayload(s.desc.Value)
		n = n[len("Symbol."):]
		o._putProp(unistring.String(n), valSym(s), false, false, false)
	}

	return o
}

func (r *Runtime) getSymbolPrototype() *Object {
	ret := r.global.SymbolPrototype
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.SymbolPrototype = ret
		ret.self = r.createSymbolProto(ret)
	}
	return ret
}

func (r *Runtime) getSymbol() *Object {
	ret := r.global.Symbol
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.Symbol = ret
		ret.self = r.createSymbol(ret)
	}
	return ret
}
