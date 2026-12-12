package jswani

func (r *Runtime) builtin_asyncGeneratorFunction(args []Value, proto *Object) *Object {
	return r.functionCtor(args, proto, true, true)
}

// asyncGeneratorFromThis validates the receiver (AsyncGeneratorValidate). A promise capability is created
// first, so that an invalid receiver results in a rejected promise rather than an exception.
func (r *Runtime) asyncGeneratorFromThis(this Value, method string) (*asyncGeneratorObject, *promiseCapability) {
	pcap := r.newPromiseCapability(r.getPromise())
	if o, ok := asObject(this); ok {
		if gen, ok := o.self.(*asyncGeneratorObject); ok {
			return gen, pcap
		}
	}
	pcap.reject(valObj(r.NewTypeError("Method [AsyncGenerator].prototype.%s called on incompatible receiver", method)))
	return nil, pcap
}

func (r *Runtime) builtin_asyncgenproto_next(call FunctionCall) Value {
	gen, pcap := r.asyncGeneratorFromThis(call.This, "next")
	if gen != nil {
		gen.next(call.Argument(0), pcap)
	}
	return valObj(pcap.promise)
}

func (r *Runtime) builtin_asyncgenproto_return(call FunctionCall) Value {
	gen, pcap := r.asyncGeneratorFromThis(call.This, "return")
	if gen != nil {
		gen._return(call.Argument(0), pcap)
	}
	return valObj(pcap.promise)
}

func (r *Runtime) builtin_asyncgenproto_throw(call FunctionCall) Value {
	gen, pcap := r.asyncGeneratorFromThis(call.This, "throw")
	if gen != nil {
		gen.throw(call.Argument(0), pcap)
	}
	return valObj(pcap.promise)
}

func (r *Runtime) createAsyncIteratorProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.global.ObjectPrototype, classObject)

	o._putSym(SymAsyncIterator, valueProp(valObj(r.newNativeFunc(func(call FunctionCall) Value {
		return call.This
	}, "[Symbol.asyncIterator]", 0)), true, false, true))

	return o
}

func (r *Runtime) getAsyncIteratorPrototype() *Object {
	var o *Object
	if o = r.global.AsyncIteratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncIteratorPrototype = o
		o.self = r.createAsyncIteratorProto(o)
	}
	return o
}

func (r *Runtime) createAsyncGeneratorProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.getAsyncIteratorPrototype(), classObject)

	o._putProp("constructor", valObj(r.getAsyncGeneratorFunctionPrototype()), false, false, true)
	o._putProp("next", valObj(r.newNativeFunc(r.builtin_asyncgenproto_next, "next", 1)), true, false, true)
	o._putProp("return", valObj(r.newNativeFunc(r.builtin_asyncgenproto_return, "return", 1)), true, false, true)
	o._putProp("throw", valObj(r.newNativeFunc(r.builtin_asyncgenproto_throw, "throw", 1)), true, false, true)

	o._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString(classAsyncGenerator.String()))), false, false, true))

	return o
}

func (r *Runtime) getAsyncGeneratorPrototype() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorPrototype = o
		o.self = r.createAsyncGeneratorProto(o)
	}
	return o
}

func (r *Runtime) createAsyncGeneratorFunctionProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.getFunctionPrototype(), classObject)

	o._putProp("constructor", valObj(r.getAsyncGeneratorFunction()), false, false, true)
	o._putProp("prototype", valObj(r.getAsyncGeneratorPrototype()), false, false, true)
	o._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString(classAsyncGeneratorFunction.String()))), false, false, true))

	return o
}

func (r *Runtime) getAsyncGeneratorFunctionPrototype() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorFunctionPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorFunctionPrototype = o
		o.self = r.createAsyncGeneratorFunctionProto(o)
	}
	return o
}

func (r *Runtime) createAsyncGeneratorFunction(val *Object) objectImpl {
	o := r.newNativeFuncConstructObj(val, r.builtin_asyncGeneratorFunction, "AsyncGeneratorFunction", r.getAsyncGeneratorFunctionPrototype(), 1)
	// [[Prototype]] of AsyncGeneratorFunction is %Function%
	o.prototype = r.getFunction()
	return o
}

func (r *Runtime) getAsyncGeneratorFunction() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorFunction; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorFunction = o
		o.self = r.createAsyncGeneratorFunction(o)
	}
	return o
}
