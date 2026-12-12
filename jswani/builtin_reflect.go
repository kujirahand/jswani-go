package jswani

func (r *Runtime) builtin_reflect_apply(call FunctionCall) Value {
	return r.toCallable(call.Argument(0))(FunctionCall{
		This:      call.Argument(1),
		Arguments: r.createListFromArrayLike(call.Argument(2))})
}

func (r *Runtime) toConstructor(v Value) func(args []Value, newTarget *Object) *Object {
	if ctor := r.toObject(v).self.assertConstructor(); ctor != nil {
		return ctor
	}
	panic(r.NewTypeError("Value is not a constructor"))
}

func (r *Runtime) builtin_reflect_construct(call FunctionCall) Value {
	target := call.Argument(0)
	ctor := r.toConstructor(target)
	var newTarget Value
	if len(call.Arguments) > 2 {
		newTarget = call.Argument(2)
		r.toConstructor(newTarget)
	} else {
		newTarget = target
	}
	return valObj(ctor(r.createListFromArrayLike(call.Argument(1)), r.toObject(newTarget)))
}

func (r *Runtime) builtin_reflect_defineProperty(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	key := toPropertyKey(call.Argument(1))
	desc := r.toPropertyDescriptor(call.Argument(2))

	return r.toBoolean(target.defineOwnProperty(key, desc, false))
}

func (r *Runtime) builtin_reflect_deleteProperty(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	key := toPropertyKey(call.Argument(1))

	return r.toBoolean(target.delete(key, false))
}

func (r *Runtime) builtin_reflect_get(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	key := toPropertyKey(call.Argument(1))
	var receiver Value
	if len(call.Arguments) > 2 {
		receiver = call.Arguments[2]
	}
	return target.get(key, receiver)
}

func (r *Runtime) builtin_reflect_getOwnPropertyDescriptor(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	key := toPropertyKey(call.Argument(1))
	return r.valuePropToDescriptorObject(target.getOwnProp(key))
}

func (r *Runtime) builtin_reflect_getPrototypeOf(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	if proto := target.self.proto(); proto != nil {
		return valObj(proto)
	}

	return _null
}

func (r *Runtime) builtin_reflect_has(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	key := toPropertyKey(call.Argument(1))
	return r.toBoolean(target.hasProperty(key))
}

func (r *Runtime) builtin_reflect_isExtensible(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	return r.toBoolean(target.self.isExtensible())
}

func (r *Runtime) builtin_reflect_ownKeys(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	return valObj(r.newArrayValues(target.self.keys(true, nil)))
}

func (r *Runtime) builtin_reflect_preventExtensions(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	return r.toBoolean(target.self.preventExtensions(false))
}

func (r *Runtime) builtin_reflect_set(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	var receiver Value
	if len(call.Arguments) >= 4 {
		receiver = call.Argument(3)
	} else {
		receiver = valObj(target)
	}
	return r.toBoolean(target.set(call.Argument(1), call.Argument(2), receiver, false))
}

func (r *Runtime) builtin_reflect_setPrototypeOf(call FunctionCall) Value {
	target := r.toObject(call.Argument(0))
	var proto *Object
	if arg := call.Argument(1); !isNullValue(arg) {
		proto = r.toObject(arg)
	}
	return r.toBoolean(target.self.setProto(proto, false))
}

func (r *Runtime) createReflect(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.global.ObjectPrototype, classObject)

	o._putProp("apply", valObj(r.newNativeFunc(r.builtin_reflect_apply, "apply", 3)), true, false, true)
	o._putProp("construct", valObj(r.newNativeFunc(r.builtin_reflect_construct, "construct", 2)), true, false, true)
	o._putProp("defineProperty", valObj(r.newNativeFunc(r.builtin_reflect_defineProperty, "defineProperty", 3)), true, false, true)
	o._putProp("deleteProperty", valObj(r.newNativeFunc(r.builtin_reflect_deleteProperty, "deleteProperty", 2)), true, false, true)
	o._putProp("get", valObj(r.newNativeFunc(r.builtin_reflect_get, "get", 2)), true, false, true)
	o._putProp("getOwnPropertyDescriptor", valObj(r.newNativeFunc(r.builtin_reflect_getOwnPropertyDescriptor, "getOwnPropertyDescriptor", 2)), true, false, true)
	o._putProp("getPrototypeOf", valObj(r.newNativeFunc(r.builtin_reflect_getPrototypeOf, "getPrototypeOf", 1)), true, false, true)
	o._putProp("has", valObj(r.newNativeFunc(r.builtin_reflect_has, "has", 2)), true, false, true)
	o._putProp("isExtensible", valObj(r.newNativeFunc(r.builtin_reflect_isExtensible, "isExtensible", 1)), true, false, true)
	o._putProp("ownKeys", valObj(r.newNativeFunc(r.builtin_reflect_ownKeys, "ownKeys", 1)), true, false, true)
	o._putProp("preventExtensions", valObj(r.newNativeFunc(r.builtin_reflect_preventExtensions, "preventExtensions", 1)), true, false, true)
	o._putProp("set", valObj(r.newNativeFunc(r.builtin_reflect_set, "set", 3)), true, false, true)
	o._putProp("setPrototypeOf", valObj(r.newNativeFunc(r.builtin_reflect_setPrototypeOf, "setPrototypeOf", 2)), true, false, true)

	o._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString("Reflect"))), false, false, true))

	return o
}

func (r *Runtime) getReflect() *Object {
	ret := r.global.Reflect
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.Reflect = ret
		ret.self = r.createReflect(ret)
	}
	return ret
}
