package jswani

func (r *Runtime) booleanproto_toString(call FunctionCall) Value {
	var b bool
	switch kindOf(call.This) {
	case kindBool:
		b, _ = asBool(call.This)
		goto success
	case kindObject:
		o, _ := asObject(call.This)
		if p, ok := o.self.(*primitiveValueObject); ok {
			if b1, ok := asBool(p.pValue); ok {
				b = b1
				goto success
			}
		}
		if o, ok := o.self.(*objectGoReflect); ok {
			if o.class == classBoolean && o.toString != nil {
				return o.toString()
			}
		}
	}
	r.typeErrorResult(true, "Method Boolean.prototype.toString is called on incompatible receiver")

success:
	if b {
		return valStr(stringTrue)
	}
	return valStr(stringFalse)
}

func (r *Runtime) booleanproto_valueOf(call FunctionCall) Value {
	switch kindOf(call.This) {
	case kindBool:
		return call.This
	case kindObject:
		o, _ := asObject(call.This)
		if p, ok := o.self.(*primitiveValueObject); ok {
			if b, ok := asBool(p.pValue); ok {
				return valBool(b)
			}
		}
		if o, ok := o.self.(*objectGoReflect); ok {
			if o.class == classBoolean && o.valueOf != nil {
				return o.valueOf()
			}
		}
	}

	r.typeErrorResult(true, "Method Boolean.prototype.valueOf is called on incompatible receiver")
	return Value{}
}

func (r *Runtime) getBooleanPrototype() *Object {
	ret := r.global.BooleanPrototype
	if ret == nil {
		ret = r.newPrimitiveObject(valueFalse, r.global.ObjectPrototype, classBoolean)
		r.global.BooleanPrototype = ret
		o := ret.self
		o._putProp("toString", valObj(r.newNativeFunc(r.booleanproto_toString, "toString", 0)), true, false, true)
		o._putProp("valueOf", valObj(r.newNativeFunc(r.booleanproto_valueOf, "valueOf", 0)), true, false, true)
		o._putProp("constructor", valObj(r.getBoolean()), true, false, true)
	}
	return ret
}

func (r *Runtime) getBoolean() *Object {
	ret := r.global.Boolean
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.Boolean = ret
		proto := r.getBooleanPrototype()
		r.newNativeFuncAndConstruct(ret, r.builtin_Boolean,
			r.wrapNativeConstruct(r.builtin_newBoolean, ret, proto), proto, "Boolean", intToValue(1))
	}
	return ret
}
