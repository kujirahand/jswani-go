package jswani

import (
	"fmt"
	"math"
	"reflect"

	"github.com/kujirahand/jswani-go/unistring"
)

type resultType uint8

const (
	resultNormal resultType = iota
	resultYield
	resultYieldRes      // a yield that expects a value in return
	resultYieldDelegate // yield*
	resultYieldDelegateRes
	resultAwait
)

// used both as an instruction and as a Value
type yieldMarker struct {
	valueNull
	resultType resultType
}

var (
	await = &yieldMarker{resultType: resultAwait}

	yield            = &yieldMarker{resultType: resultYield}
	yieldRes         = &yieldMarker{resultType: resultYieldRes}
	yieldDelegate    = &yieldMarker{resultType: resultYieldDelegate}
	yieldDelegateRes = &yieldMarker{resultType: resultYieldDelegateRes}
	yieldEmpty       = &yieldMarker{resultType: resultYield}
)

// AsyncContextTracker is a handler that allows to track an async execution context to ensure it remains
// consistent across all callback invocations.
// Whenever a Promise reaction job is scheduled the Grab method is called. It is supposed to return the
// current context. The same context will be supplied to the Resumed method before the reaction job is
// executed. The Exited method is called after the reaction job is finished.
// This means that for each invocation of the Grab method there will be exactly one subsequent invocation
// of Resumed and then Exited methods (assuming the Promise is fulfilled or rejected). Also, the Resumed/Exited
// calls cannot be nested, so Exited can simply clear the current context instead of popping from a stack.
// Note, this works for both async functions and regular Promise.then()/Promise.catch() callbacks.
// See TestAsyncContextTracker for more insight.
//
// To register it call Runtime.SetAsyncContextTracker().
type AsyncContextTracker interface {
	Grab() (trackingObject interface{})
	Resumed(trackingObject interface{})
	Exited()
}

type funcObjectImpl interface {
	source() String
}

type baseFuncObject struct {
	baseObject

	// funcName and funcLength hold the "name" and "length" properties in
	// plain form. The properties are virtual (served from these fields by
	// the accessors below) until user code redefines or deletes them,
	// which materialises them as real own properties. Keeping two
	// valueProperty structs (80 bytes) out of every function object
	// matters because functions are created in bulk by closure-heavy
	// code. The only length that cannot be served this way is a
	// non-integer one (+Infinity, produced by Function.prototype.bind);
	// init installs the properties eagerly for that case.
	funcName   unistring.String
	funcLength int64

	// lenName caches the materialised property pair, allocated on first
	// use (a descriptor read, a redefinition, ...). Once a property is
	// installed for real, its slot points at the corresponding field
	// here, so in-place descriptor updates (Object.seal,
	// defineProperty) observe a single identity.
	lenName *lenNameProps

	// lenState and nameState track how the two properties are currently
	// represented (see lenNameState).
	lenState  lenNameState
	nameState lenNameState
}

// lenNameState describes how a function object's "length" or "name"
// property is currently represented.
type lenNameState uint8

const (
	// lenNameVirtual: the property is served from the plain fields.
	lenNameVirtual lenNameState = iota
	// lenNameOriginal: the property was materialised as a real own
	// property but still counts as created at function creation time
	// for property key order.
	lenNameOriginal
	// lenNameGone: the property was deleted. Without this state a
	// deleted property would resurrect from the plain fields.
	lenNameGone
	// lenNameRecreated: the property was re-created after a deletion:
	// a normal own property at its stored position in the key order.
	lenNameRecreated
)

// lenNameProps is the lazily allocated backing pair for the "length" and
// "name" properties of a function object.
type lenNameProps struct {
	length valueProperty
	name   valueProperty
}

type baseJsFuncObject struct {
	baseFuncObject

	stash   *stash
	privEnv *privateEnv

	prg    *Program
	src    string
	strict bool
}

type funcObject struct {
	baseJsFuncObject
}

type generatorFuncObject struct {
	baseJsFuncObject
}

type asyncFuncObject struct {
	baseJsFuncObject
}

type asyncGeneratorFuncObject struct {
	baseJsFuncObject
}

type classFuncObject struct {
	baseJsFuncObject
	initFields   *Program
	computedKeys []Value

	privateEnvType *privateEnvType
	privateMethods []Value

	derived bool
}

type methodFuncObject struct {
	baseJsFuncObject
	homeObject *Object
}

type generatorMethodFuncObject struct {
	methodFuncObject
}

type asyncMethodFuncObject struct {
	methodFuncObject
}

type asyncGeneratorMethodFuncObject struct {
	methodFuncObject
}

type arrowFuncObject struct {
	baseJsFuncObject
	funcObj   *Object
	newTarget Value
}

type asyncArrowFuncObject struct {
	arrowFuncObject
}

type nativeFuncObject struct {
	baseFuncObject

	f         func(FunctionCall) Value
	construct func(args []Value, newTarget *Object) *Object
}

// iteratorNextFunction contains a special shortcut which can be used to get the next iterator result without
// creating an IteratorResult object. This saves memory for for-of loops.
type iteratorNextFunction struct {
	nativeFuncObject
	getNextResult func(this *Object) func(Value) (Value, bool)
}

type wrappedFuncObject struct {
	nativeFuncObject
	wrapped reflect.Value
}

type boundFuncObject struct {
	nativeFuncObject
	wrapped *Object
}

type generatorState uint8

const (
	genStateUndefined generatorState = iota
	genStateSuspendedStart
	genStateExecuting
	genStateSuspendedYield
	genStateSuspendedYieldRes
	genStateCompleted
)

type generatorObject struct {
	baseObject
	gen       generator
	delegated *iteratorRecord
	state     generatorState
}

func (f *nativeFuncObject) source() String {
	return newStringValue(fmt.Sprintf("function %s() { [native code] }", nilSafe(f.getStr("name", Value{})).toString()))
}

func (f *nativeFuncObject) export(*objectExportCtx) interface{} {
	return f.f
}

func (f *wrappedFuncObject) exportType() reflect.Type {
	return f.wrapped.Type()
}

func (f *wrappedFuncObject) export(*objectExportCtx) interface{} {
	return f.wrapped.Interface()
}

func (f *funcObject) _addProto(n unistring.String) Value {
	if n == "prototype" {
		if _, exists := f.ownGet(n); !exists {
			return f.addPrototype()
		}
	}
	return Value{}
}

func (f *funcObject) hasAndGetStr(name unistring.String, receiver Value) (Value, bool) {
	return f.hasAndGetOwnStr(name, f.getOwnPropStr(name), receiver)
}

func (f *funcObject) getStr(p unistring.String, receiver Value) Value {
	return f.getStrWithOwnProp(f.getOwnPropStr(p), p, receiver)
}

func (f *funcObject) getOwnPropStr(name unistring.String) Value {
	// The existence check for the lazy prototype also retrieves the descriptor.
	if name == "prototype" {
		if v, exists := f.ownGet(name); exists {
			return v
		}
		return f.addPrototype()
	}

	return f.baseFuncObject.getOwnPropStr(name)
}

func (f *funcObject) setOwnStr(name unistring.String, val Value, throw bool) bool {
	f._addProto(name)
	return f.baseFuncObject.setOwnStr(name, val, throw)
}

func (f *funcObject) setForeignStr(name unistring.String, val, receiver Value, throw bool) (bool, bool) {
	return f._setForeignStr(name, f.getOwnPropStr(name), val, receiver, throw)
}

func (f *funcObject) defineOwnPropertyStr(name unistring.String, descr PropertyDescriptor, throw bool) bool {
	f._addProto(name)
	return f.baseFuncObject.defineOwnPropertyStr(name, descr, throw)
}

func (f *funcObject) deleteStr(name unistring.String, throw bool) bool {
	f._addProto(name)
	return f.baseFuncObject.deleteStr(name, throw)
}

func (f *funcObject) addPrototype() Value {
	proto := f.val.runtime.NewObject()
	proto.self._putProp("constructor", valObj(f.val), true, false, true)
	return f._putProp("prototype", valObj(proto), true, false, false)
}

func (f *funcObject) hasOwnPropertyStr(name unistring.String) bool {
	if f.baseFuncObject.hasOwnPropertyStr(name) {
		return true
	}

	if name == "prototype" {
		return true
	}
	return false
}

func (f *funcObject) stringKeys(all bool, accum []Value) []Value {
	if all {
		if _, exists := f.ownGet("prototype"); !exists {
			accum = append(accum, valStr(strASCII(asciiString("prototype"))))
		}
	}
	return f.baseFuncObject.stringKeys(all, accum)
}

func (f *funcObject) iterateStringKeys() iterNextFunc {
	if _, exists := f.ownGet("prototype"); !exists {
		f.addPrototype()
	}
	return f.baseFuncObject.iterateStringKeys()
}

func (f *baseFuncObject) createInstance(newTarget *Object) *Object {
	r := f.val.runtime
	if newTarget == nil {
		newTarget = f.val
	}
	proto := r.getPrototypeFromCtor(newTarget, nil, r.global.ObjectPrototype)

	return f.val.runtime.newBaseObject(proto, classObject).val
}

func (f *baseJsFuncObject) source() String {
	return newStringValue(f.src)
}

func (f *baseJsFuncObject) construct(args []Value, newTarget *Object) *Object {
	if newTarget == nil {
		newTarget = f.val
	}
	r := f.val.runtime
	proto := r.getPrototypeFromCtor(newTarget, nil, r.global.ObjectPrototype)

	obj := r.newBaseObject(proto, classObject).val
	ret := f.call(FunctionCall{
		This:      valObj(obj),
		Arguments: args,
	}, valObj(newTarget))

	if ret, ok := asObject(ret); ok {
		return ret
	}
	return obj
}

func (f *classFuncObject) Call(FunctionCall) Value {
	panic(f.val.runtime.NewTypeError("Class constructor cannot be invoked without 'new'"))
}

func (f *classFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *classFuncObject) vmCall(vm *vm, n int) {
	f.Call(FunctionCall{This: _undefined})
}

func (f *classFuncObject) exportType() reflect.Type {
	return reflectTypeCtor
}

func (f *classFuncObject) Construct(ccall ConstructorCall) *Object {
	return f.construct(ccall.Arguments, ccall.NewTarget)
}

func (f *classFuncObject) export(*objectExportCtx) interface{} {
	return f.Construct
}

func (f *classFuncObject) createInstance(args []Value, newTarget *Object) (instance *Object) {
	if f.derived {
		if ctor := f.prototype.self.assertConstructor(); ctor != nil {
			instance = ctor(args, newTarget)
		} else {
			panic(f.val.runtime.NewTypeError("Super constructor is not a constructor"))
		}
	} else {
		instance = f.baseFuncObject.createInstance(newTarget)
	}
	return
}

func (f *classFuncObject) _initFields(instance *Object) {
	if f.privateEnvType != nil {
		if len(f.privateMethods) > 0 && !instance.self.isExtensible() {
			panic(f.val.runtime.NewTypeError("Cannot add private methods to non-extensible object"))
		}
		penv := instance.self.getPrivateEnv(f.privateEnvType, true)
		penv.methods = f.privateMethods
	}
	if f.initFields != nil {
		vm := f.val.runtime.vm
		vm.pushCtx()
		vm.prg = f.initFields
		vm.stash = f.stash
		vm.privEnv = f.privEnv
		vm.newTarget = Value{}
		// enterFunc derives the stack base from vm.args, which otherwise still
		// holds the argument count of whichever function is executing 'new'.
		vm.args = 0

		// so that 'super' base could be correctly resolved (including from direct eval())
		vm.push(valObj(f.val))

		vm.sb = vm.sp
		vm.push(valObj(instance))
		vm.pc = 0
		ex := vm.runTry()
		vm.popCtx()
		if ex != nil {
			panic(ex)
		}
		vm.sp -= 2
	}
}

func (f *classFuncObject) construct(args []Value, newTarget *Object) *Object {
	if newTarget == nil {
		newTarget = f.val
	}
	if f.prg == nil {
		instance := f.createInstance(args, newTarget)
		f._initFields(instance)
		return instance
	} else {
		var instance *Object
		var thisVal Value
		if !f.derived {
			instance = f.createInstance(args, newTarget)
			f._initFields(instance)
			thisVal = valObj(instance)
		}
		ret := f._call(args, valObj(newTarget), thisVal)

		if ret, ok := asObject(ret); ok {
			return ret
		}
		if f.derived {
			r := f.val.runtime
			if !isUndefinedValue(ret) {
				panic(r.NewTypeError("Derived constructors may only return object or undefined"))
			}
			if v := r.vm.stack[r.vm.sp+1]; !isEmptyValue(v) { // using residual 'this' value (a bit hacky)
				instance = r.toObject(v)
			} else {
				panic(r.newError(r.getReferenceError(), "Must call super constructor in derived class before returning from derived constructor"))
			}
		}
		return instance
	}
}

func (f *classFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return f.construct
}

func (f *baseJsFuncObject) Call(call FunctionCall) Value {
	return f.call(call, Value{})
}

func (f *arrowFuncObject) Call(call FunctionCall) Value {
	return f._call(call.Arguments, f.newTarget, Value{})
}

func (f *baseJsFuncObject) __call(args []Value, newTarget, this Value) (Value, *Exception) {
	vm := f.val.runtime.vm

	vm.stack.expand(vm.sp + len(args) + 1)
	vm.stack[vm.sp] = valObj(f.val)
	vm.sp++
	vm.stack[vm.sp] = this
	vm.sp++
	for _, arg := range args {
		if !isEmptyValue(arg) {
			vm.stack[vm.sp] = arg
		} else {
			vm.stack[vm.sp] = _undefined
		}
		vm.sp++
	}

	vm.pushTryFrame(tryPanicMarker, -1)
	defer vm.popTryFrame()

	var needPop bool
	if vm.prg != nil {
		vm.pushCtx()
		vm.callStack = append(vm.callStack, context{pc: -2}) // extra frame so that run() halts after ret
		needPop = true
	} else {
		vm.pc = -2
		vm.pushCtx()
	}

	vm.args = len(args)
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.newTarget = newTarget
	vm.pc = 0
	for {
		ex := vm.runTryInner()
		if ex != nil {
			return Value{}, ex
		}
		if vm.halted() {
			break
		}
	}
	if needPop {
		vm.popCtx()
	}

	return vm.pop(), nil
}

func (f *baseJsFuncObject) _call(args []Value, newTarget, this Value) Value {
	res, ex := f.__call(args, newTarget, this)
	if ex != nil {
		panic(ex)
	}
	return res
}

func (f *baseJsFuncObject) call(call FunctionCall, newTarget Value) Value {
	return f._call(call.Arguments, newTarget, nilSafe(call.This))
}

func (f *baseJsFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *baseFuncObject) exportType() reflect.Type {
	return reflectTypeFunc
}

func (f *baseFuncObject) typeOf() String {
	return stringFunction
}

func (f *baseJsFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *funcObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return f.construct
}

func (f *baseJsFuncObject) vmCall(vm *vm, n int) {
	vm.pushCtx()
	vm.args = n
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.pc = 0
	vm.stack[vm.sp-n-1], vm.stack[vm.sp-n-2] = vm.stack[vm.sp-n-2], vm.stack[vm.sp-n-1]
}

// vmCall for plain functions shadows baseJsFuncObject.vmCall: when the
// callee's Program provably never touches the numeric slot state
// (Program.noNumSlots), the context switch can use pushCtxSlim and skip
// the fusedTmp/slotGen swap. All other function kinds keep the full
// pushCtx via baseJsFuncObject.vmCall.
func (f *funcObject) vmCall(vm *vm, n int) {
	vm.enterFuncObject(f, n)
}

// enterFuncObject is the body of funcObject.vmCall, shared with
// vm.callDirect (Issue #78).
func (vm *vm) enterFuncObject(f *funcObject, n int) {
	if f.prg.noNumSlots {
		vm.pushCtxSlim()
		countCtxSlim()
	} else {
		vm.pushCtx()
	}
	vm.args = n
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.pc = 0
	vm.stack[vm.sp-n-1], vm.stack[vm.sp-n-2] = vm.stack[vm.sp-n-2], vm.stack[vm.sp-n-1]
}

// enterFuncObjectMicro is enterFuncObject on a micro context, used by
// vm.callDirect when the callee is noNumSlots and the caller has no
// live try frame of its own (Issue #147 S5).
func (vm *vm) enterFuncObjectMicro(f *funcObject, n int) {
	vm.pushCtxMicro()
	vm.args = n
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.pc = 0
	vm.stack[vm.sp-n-1], vm.stack[vm.sp-n-2] = vm.stack[vm.sp-n-2], vm.stack[vm.sp-n-1]
}

func (f *arrowFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *arrowFuncObject) vmCall(vm *vm, n int) {
	vm.pushCtx()
	vm.args = n
	vm.prg = f.prg
	vm.stash = f.stash
	vm.privEnv = f.privEnv
	vm.pc = 0
	vm.stack[vm.sp-n-1], vm.stack[vm.sp-n-2] = Value{}, vm.stack[vm.sp-n-1]
	vm.newTarget = f.newTarget
}

func (f *arrowFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *baseFuncObject) init(name unistring.String, length Value) {
	f.baseObject.init()

	f.funcName = name
	if kindOf(length) == kindInt {
		f.funcLength, _ = asInt(length)
		return
	}

	// A non-integer length (only +Infinity, produced by
	// Function.prototype.bind) cannot be served from the plain fields:
	// install the properties eagerly, as before.
	props := &lenNameProps{
		length: valueProperty{value: length, configurable: true},
		name:   valueProperty{value: valStr(stringValueFromRaw(name)), configurable: true},
	}
	f.lenName = props
	f.lenState = lenNameOriginal
	f.nameState = lenNameOriginal
	if f.initLengthNameSlots(props) {
		return
	}
	f._put("length", valProp(&props.length))
	f._put("name", valProp(&props.name))
}

// initLengthNameSlots installs the "length" and "name" properties of a
// freshly initialised function object by transitioning its (empty) shape
// directly, instead of going through the generic _put path (an own-property
// lookup plus a slot append per property). It reports false when the direct
// transition is unavailable (no runtime, or the shape table cannot grow),
// in which case the caller falls back to _put, which demotes the object to
// dictionary mode exactly as before.
func (f *baseFuncObject) initLengthNameSlots(props *lenNameProps) bool {
	o := &f.baseObject
	if o.shape != nil || o.dict() || o.val == nil || o.val.runtime == nil {
		return false
	}
	withName := o.val.runtime.shapes.funcLenNameShape()
	if withName == nil {
		return false
	}
	o.inl[0] = valProp(&props.length)
	o.inl[1] = valProp(&props.name)
	o.shape = withName
	return true
}

// isLenName reports whether name is one of the two virtualised properties.
func isLenName(name unistring.String) bool {
	return name == "length" || name == "name"
}

// lenNameStateOf returns the representation state of the named property.
func (f *baseFuncObject) lenNameStateOf(name unistring.String) lenNameState {
	if name == "length" {
		return f.lenState
	}
	return f.nameState
}

func (f *baseFuncObject) setLenNameState(name unistring.String, state lenNameState) {
	if name == "length" {
		f.lenState = state
	} else {
		f.nameState = state
	}
}

// lenNameVirtual reports whether the named property is still served from
// the plain fields.
func (f *baseFuncObject) lenNameVirtual(name unistring.String) bool {
	return isLenName(name) && f.lenNameStateOf(name) == lenNameVirtual
}

// lenNameExists reports whether the named property exists as an own
// property, virtually or for real.
func (f *baseFuncObject) lenNameExists(name unistring.String) bool {
	return isLenName(name) && f.lenNameStateOf(name) != lenNameGone
}

// lenNameValue returns the value of a virtual "length" or "name" property.
func (f *baseFuncObject) lenNameValue(name unistring.String) Value {
	if name == "length" {
		return intToValue(f.funcLength)
	}
	return valStr(stringValueFromRaw(f.funcName))
}

// ensureLenName returns the backing property pair, building it from the
// plain fields on first use.
func (f *baseFuncObject) ensureLenName() *lenNameProps {
	if f.lenName == nil {
		f.lenName = &lenNameProps{
			length: valueProperty{value: intToValue(f.funcLength), configurable: true},
			name:   valueProperty{value: valStr(stringValueFromRaw(f.funcName)), configurable: true},
		}
	}
	return f.lenName
}

// lenNameProp returns the backing property for the named virtual property.
func (f *baseFuncObject) lenNameProp(name unistring.String) *valueProperty {
	props := f.ensureLenName()
	if name == "length" {
		return &props.length
	}
	return &props.name
}

// materialiseLenName installs the named virtual property as a real own
// property, backed by the cached valueProperty, so that the generic
// property machinery can operate on it.
func (f *baseFuncObject) materialiseLenName(name unistring.String) {
	f.baseObject._put(name, valProp(f.lenNameProp(name)))
}

func (f *baseFuncObject) getOwnPropStr(name unistring.String) Value {
	if f.lenNameVirtual(name) {
		return valProp(f.lenNameProp(name))
	}
	return f.baseObject.getOwnPropStr(name)
}

func (f *baseFuncObject) getStr(name unistring.String, receiver Value) Value {
	if f.lenNameVirtual(name) {
		return f.lenNameValue(name)
	}
	return f.baseObject.getStr(name, receiver)
}

func (f *baseFuncObject) hasAndGetStr(name unistring.String, receiver Value) (Value, bool) {
	if f.lenNameVirtual(name) {
		return f.lenNameValue(name), true
	}
	return f.baseObject.hasAndGetStr(name, receiver)
}

func (f *baseFuncObject) hasOwnPropertyStr(name unistring.String) bool {
	if f.lenNameVirtual(name) {
		return true
	}
	return f.baseObject.hasOwnPropertyStr(name)
}

func (f *baseFuncObject) setOwnStr(name unistring.String, val Value, throw bool) bool {
	if f.lenNameVirtual(name) {
		// The virtual properties are non-writable: fail exactly like the
		// generic path does for the installed property.
		f.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
		return false
	}
	ok := f.baseObject.setOwnStr(name, val, throw)
	if ok && isLenName(name) && f.lenNameStateOf(name) == lenNameGone {
		// The assignment re-created the property after a deletion.
		if _, exists := f.baseObject.ownGet(name); exists {
			f.setLenNameState(name, lenNameRecreated)
		}
	}
	return ok
}

func (f *baseFuncObject) setForeignStr(name unistring.String, val, receiver Value, throw bool) (bool, bool) {
	if f.lenNameVirtual(name) {
		return f.baseObject._setForeignStr(name, valProp(f.lenNameProp(name)), val, receiver, throw)
	}
	return f.baseObject.setForeignStr(name, val, receiver, throw)
}

func (f *baseFuncObject) deleteStr(name unistring.String, throw bool) bool {
	if !isLenName(name) {
		return f.baseObject.deleteStr(name, throw)
	}
	switch f.lenNameStateOf(name) {
	case lenNameGone:
		return true
	case lenNameVirtual:
		// Deletion succeeds while the property is configurable. The
		// backing property may have been made non-configurable in
		// place (Object.seal) without materialising it.
		if f.lenName != nil && !f.baseObject.checkDeleteProp(name, f.lenNameProp(name), throw) {
			return false
		}
		f.setLenNameState(name, lenNameGone)
		return true
	default: // lenNameOriginal, lenNameRecreated: a real own property
		if !f.baseObject.deleteStr(name, throw) {
			return false
		}
		f.setLenNameState(name, lenNameGone)
		return true
	}
}

func (f *baseFuncObject) defineOwnPropertyStr(name unistring.String, descr PropertyDescriptor, throw bool) bool {
	if !isLenName(name) {
		return f.baseObject.defineOwnPropertyStr(name, descr, throw)
	}
	switch f.lenNameStateOf(name) {
	case lenNameVirtual:
		f.materialiseLenName(name)
		f.setLenNameState(name, lenNameOriginal)
		return f.baseObject.defineOwnPropertyStr(name, descr, throw)
	case lenNameGone:
		ok := f.baseObject.defineOwnPropertyStr(name, descr, throw)
		if ok {
			f.setLenNameState(name, lenNameRecreated)
		}
		return ok
	default:
		return f.baseObject.defineOwnPropertyStr(name, descr, throw)
	}
}

// lenNameOrderedNames returns the own string property names with the
// "length" and "name" properties that still count as created at function
// creation time (virtual or materialised, in that order) first, followed
// by the remaining stored names in their stored order. A property
// re-created after a deletion keeps its stored position.
func (f *baseFuncObject) lenNameOrderedNames(stored []unistring.String) []unistring.String {
	frontLen := f.lenNameStateOf("length") == lenNameVirtual || f.lenNameStateOf("length") == lenNameOriginal
	frontName := f.lenNameStateOf("name") == lenNameVirtual || f.lenNameStateOf("name") == lenNameOriginal
	if !frontLen && !frontName {
		return stored
	}
	// length and name are the first string properties created on a
	// function object, but array-index keys always sort before all
	// string keys: keep the leading index run (the stored order is
	// already normalised by ensurePropOrder) ahead of them.
	i := 0
	for i < len(stored) && strToArrayIdx(stored[i]) != math.MaxUint32 {
		i++
	}
	names := make([]unistring.String, 0, len(stored)+2)
	names = append(names, stored[:i]...)
	if frontLen {
		names = append(names, "length")
	}
	if frontName {
		names = append(names, "name")
	}
	for _, n := range stored[i:] {
		if n == "length" && frontLen || n == "name" && frontName {
			continue
		}
		names = append(names, n)
	}
	return names
}

func (f *baseFuncObject) stringKeys(all bool, keys []Value) []Value {
	f.baseObject.ensurePropOrder()
	names := f.lenNameOrderedNames(f.baseObject.ownNames())
	if keys == nil {
		keys = make([]Value, 0, len(names))
	}
	for _, k := range names {
		if !all {
			if f.lenNameVirtual(k) {
				continue // the virtual properties are non-enumerable
			}
			prop := f.baseObject.ownProp(k)
			if prop, ok := asProp(prop); ok && !prop.enumerable {
				continue
			}
		}
		keys = append(keys, valStr(stringValueFromRaw(k)))
	}
	return keys
}

// funcPropIter iterates the own string properties of a function object in
// lenNameOrderedNames order, serving virtual properties from the cached
// backing pair. It mirrors objectPropIter, including the copy-on-write
// marker cleanup on the stored names.
type funcPropIter struct {
	f      *baseFuncObject
	names  []unistring.String
	stored []unistring.String
	idx    int
	nextFn iterNextFunc
}

func (i *funcPropIter) iter() iterNextFunc {
	if i.nextFn == nil {
		i.nextFn = i.next
	}
	return i.nextFn
}

func (i *funcPropIter) next() (propIterItem, iterNextFunc) {
	for i.idx < len(i.names) {
		name := i.names[i.idx]
		i.idx++
		var prop Value
		if i.f.lenNameVirtual(name) {
			prop = valProp(i.f.lenNameProp(name))
		} else {
			prop = i.f.baseObject.ownProp(name)
		}
		if !isEmptyValue(prop) {
			return propIterItem{name: valStr(stringValueFromRaw(name)), value: prop}, i.iter()
		}
	}
	clearNamesCopyMarker(i.stored)
	return propIterItem{}, nil
}

func (f *baseFuncObject) iterateStringKeys() iterNextFunc {
	f.baseObject.ensurePropOrder()
	stored := f.baseObject.ownNamesForIter()
	return (&funcPropIter{
		f:      f,
		names:  f.lenNameOrderedNames(stored),
		stored: stored,
	}).iter()
}

func hasInstance(val *Object, v Value) bool {
	if v, ok := asObject(v); ok {
		o := val.self.getStr("prototype", Value{})
		if o1, ok := asObject(o); ok {
			for {
				v = v.self.proto()
				if v == nil {
					return false
				}
				if o1 == v {
					return true
				}
			}
		} else {
			panic(val.runtime.NewTypeError("prototype is not an object"))
		}
	}

	return false
}

func (f *baseFuncObject) hasInstance(v Value) bool {
	return hasInstance(f.val, v)
}

func (f *nativeFuncObject) defaultConstruct(ccall func(ConstructorCall) *Object, args []Value, newTarget *Object) *Object {
	obj := f.createInstance(newTarget)
	ret := ccall(ConstructorCall{
		This:      obj,
		Arguments: args,
		NewTarget: newTarget,
	})

	if ret != nil {
		return ret
	}
	return obj
}

func (f *nativeFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	if f.f != nil {
		return f.f, true
	}
	return nil, false
}

func (f *nativeFuncObject) vmCall(vm *vm, n int) {
	if f.f != nil {
		// Native code does not execute numeric instructions. Re-entry into
		// JavaScript pushes its own frame before touching numeric slots.
		vm.pushCtxSlim()
		vm.prg = nil
		vm.sb = vm.sp - n // so that [sb-1] points to the callee
		ret := f.f(FunctionCall{
			Arguments: vm.stack[vm.sp-n : vm.sp],
			This:      vm.stack[vm.sp-n-2],
		})
		if isEmptyValue(ret) {
			ret = _undefined
		}
		vm.stack[vm.sp-n-2] = ret
		vm.popCtx()
	} else {
		vm.stack[vm.sp-n-2] = _undefined
	}
	vm.sp -= n + 1
	vm.pc++
}

func (f *nativeFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return f.construct
}

func (f *boundFuncObject) hasInstance(v Value) bool {
	return instanceOfOperator(v, f.wrapped)
}

func (f *baseJsFuncObject) prepareForVmCall(call FunctionCall) {
	vm := f.val.runtime.vm
	args := call.Arguments
	vm.stack.expand(vm.sp + len(args) + 1)
	vm.stack[vm.sp] = call.This
	vm.sp++
	vm.stack[vm.sp] = valObj(f.val)
	vm.sp++
	for _, arg := range args {
		if !isEmptyValue(arg) {
			vm.stack[vm.sp] = arg
		} else {
			vm.stack[vm.sp] = _undefined
		}
		vm.sp++
	}
}

func (f *baseJsFuncObject) asyncCall(call FunctionCall, vmCall func(*vm, int)) Value {
	f.prepareForVmCall(call)
	ar := &asyncRunner{
		f:      f.val,
		vmCall: vmCall,
	}
	ar.start(len(call.Arguments))
	return valObj(ar.promiseCap.promise)
}

func (f *asyncFuncObject) Call(call FunctionCall) Value {
	return f.asyncCall(call, f.baseJsFuncObject.vmCall)
}

func (f *asyncFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncArrowFuncObject) Call(call FunctionCall) Value {
	return f.asyncCall(call, f.arrowFuncObject.vmCall)
}

func (f *asyncArrowFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncArrowFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncArrowFuncObject) vmCall(vm *vm, n int) {
	f.asyncVmCall(vm, n, f.arrowFuncObject.vmCall)
}

func (f *asyncMethodFuncObject) Call(call FunctionCall) Value {
	return f.asyncCall(call, f.methodFuncObject.vmCall)
}

func (f *asyncMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncMethodFuncObject) export(ctx *objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncMethodFuncObject) vmCall(vm *vm, n int) {
	f.asyncVmCall(vm, n, f.methodFuncObject.vmCall)
}

func (f *baseJsFuncObject) asyncVmCall(vm *vm, n int, vmCall func(*vm, int)) {
	ar := &asyncRunner{
		f:      f.val,
		vmCall: vmCall,
	}
	ar.start(n)
	vm.push(valObj(ar.promiseCap.promise))
	vm.pc++
}

func (f *asyncFuncObject) vmCall(vm *vm, n int) {
	f.asyncVmCall(vm, n, f.baseJsFuncObject.vmCall)
}

type asyncRunner struct {
	gen        generator
	promiseCap *promiseCapability
	f          *Object
	vmCall     func(*vm, int)

	// onFulfilledCb and onRejectedCb are the handlers of every await of this runner. They are created on the
	// first await, so that later awaits do not allocate the method values again.
	onFulfilledCb, onRejectedCb jobCallback
}

// awaitReactions holds the two reactions of one await in a single allocation.
type awaitReactions struct {
	fulfill, reject promiseReaction
}

func (ar *asyncRunner) onFulfilled(call FunctionCall) Value {
	ar.gen.vm.curAsyncRunner = ar
	defer func() {
		ar.gen.vm.curAsyncRunner = nil
	}()
	arg := call.Argument(0)
	res, resType, ex := ar.gen.next(arg)
	ar.step(res, resType == resultNormal, ex)
	return _undefined
}

func (ar *asyncRunner) onRejected(call FunctionCall) Value {
	ar.gen.vm.curAsyncRunner = ar
	defer func() {
		ar.gen.vm.curAsyncRunner = nil
	}()
	reason := call.Argument(0)
	res, resType, ex := ar.gen.nextThrow(reason)
	ar.step(res, resType == resultNormal, ex)
	return _undefined
}

func (ar *asyncRunner) step(res Value, done bool, ex *Exception) {
	r := ar.f.runtime
	if done || ex != nil {
		if ex == nil {
			ar.promiseCap.resolve(res)
		} else {
			ar.promiseCap.reject(ex.val)
		}
		return
	}

	// await
	promise, rex := r.tryPromiseResolve(res)
	if rex != nil {
		// Throw into the async function in place, like a throwing Await.
		ar.onRejected(FunctionCall{Arguments: []Value{rex.val}})
		return
	}
	if ar.onFulfilledCb.callback == nil {
		ar.onFulfilledCb.callback = ar.onFulfilled
		ar.onRejectedCb.callback = ar.onRejected
	}
	rs := &awaitReactions{
		fulfill: promiseReaction{
			typ:         promiseReactionFulfill,
			handler:     &ar.onFulfilledCb,
			asyncRunner: ar,
		},
		reject: promiseReaction{
			typ:         promiseReactionReject,
			handler:     &ar.onRejectedCb,
			asyncRunner: ar,
		},
	}
	promise.self.(*Promise).addReactions(&rs.fulfill, &rs.reject)
}

func (ar *asyncRunner) start(nArgs int) {
	r := ar.f.runtime
	ar.gen.vm = r.vm
	ar.promiseCap = r.newPromiseCapability(r.getPromise())
	sp := r.vm.sp
	ar.gen.enter()
	ar.vmCall(r.vm, nArgs)
	res, resType, ex := ar.gen.step()
	ar.step(res, resType == resultNormal, ex)
	if ex != nil {
		r.vm.sp = sp - nArgs - 2
	}
	r.vm.popTryFrame()
	r.vm.popCtx()
}

type generator struct {
	ctx       execCtx
	vm        *vm
	returning Value

	tryStackLen, iterStackLen, refStackLen uint32
}

func (g *generator) storeLengths() {
	g.tryStackLen, g.iterStackLen, g.refStackLen = uint32(len(g.vm.tryStack)), uint32(len(g.vm.iterStack)), uint32(len(g.vm.refStack))
}

func (g *generator) enter() {
	g.vm.pushCtx()
	g.vm.pushTryFrame(tryPanicMarker, -1)
	g.vm.prg, g.vm.sb, g.vm.pc = nil, -1, -2 // so that vm.run() halts after ret
	g.storeLengths()
}

func (g *generator) enterNextFinallyFrame() (canContinue bool) {
	vm := g.vm
	callStackLen := len(vm.callStack)

	for len(vm.tryStack) > 0 {
		tf := &vm.tryStack[len(vm.tryStack)-1]
		if int(tf.callStackLen) != callStackLen { // have we breached the function boundary?
			break
		}
		ex := vm.restoreStacks(tf.iterLen, tf.refLen)
		if ex != nil {
			vm.throw(ex)
			return true
		}
		if tf.finallyPos >= 0 {
			vm.sp = int(tf.sp)
			vm.stash = tf.stash
			vm.privEnv = tf.privEnv
			vm.pc = int(tf.finallyPos)
			// Use -1 rather than tryPanicMarker so that handleThrow() treats this as a regular
			// frame with no handler: it will pop the frame and continue unwinding through any
			// enclosing finally blocks. If this state ever needs to be distinguished from an
			// ordinary no-handler frame, this should become a dedicated marker instead.
			tf.catchPos = -1
			tf.finallyPos = -1
			tf.finallyRet = -2 // -1 would cause it to continue after leaveFinally
			return true
		}
		vm.popTryFrame()
	}
	return
}

func (g *generator) step() (res Value, resultType resultType, ex *Exception) {
	vm := g.vm
	if isEmptyValue(g.returning) {
		for {
			ex = vm.runTryInner()
			if ex != nil {
				return
			}
			if vm.halted() {
				break
			}
		}
		res = vm.pop()
	} else {
		for {
			ex = vm.runTryInner()
			if ex != nil {
				if vm.prg != nil || vm.pc != -2 {
					// The exception was thrown in the outermost finally block, it never got to leaveFinally
					// which does popTryFrame()
					vm.popTryFrame()
				}
				return
			}

			if !vm.halted() {
				// An exception thrown by a nested call (e.g. a constructor) was caught by
				// handleThrow(), which set pc to a catch/finally handler. runTryInner() returned
				// without executing it, so continue running.
				continue
			}

			if vm.prg != nil && vm.pc == -2 { // normal exit from finally
				if g.enterNextFinallyFrame() {
					continue
				}

				// All finally blocks have exited without result
				res, g.returning = g.returning, Value{}
				ex = vm.restoreStacks(g.iterStackLen, g.refStackLen)
				if ex != nil {
					return
				}
				vm.sp = vm.sb - 1
				vm.callStack = vm.callStack[:len(vm.callStack)-1]

				return
			}
			res = vm.pop()
			if vm.prg == nil { // It was a return, not a yield
				return
			}
			break
		}
	}

	if ym, ok := asYieldMarker(res); ok {
		resultType = ym.resultType
		// The saved context is not reset here: suspend() overwrites
		// every field of it (including truncating the stack buffers
		// it does not refill), so the buffers keep their capacities
		// across yields and are reused instead of being reallocated
		// on every yield/await of a long-lived generator.
		vm.pc = -vm.pc + 1
		if asYieldPtr(res) != yieldEmpty {
			res = vm.pop()
		} else {
			res = Value{}
		}
		vm.suspend(&g.ctx, g.tryStackLen, g.iterStackLen, g.refStackLen)
		vm.sp = vm.sb - 1
		vm.callStack = vm.callStack[:len(vm.callStack)-1] // remove the frame with pc == -2, as ret would do
	}
	return
}

type genEnterNextCtx struct {
	callStackLen, tryStackLen int
}

func (g *generator) enterNext() (ctx genEnterNextCtx) {
	g.vm.pushCtx()
	ctx.callStackLen, ctx.tryStackLen = len(g.vm.callStack), len(g.vm.tryStack)
	g.vm.pushTryFrame(tryPanicMarker, -1)
	g.vm.callStack = append(g.vm.callStack, context{pc: -2}) // extra frame so that vm.run() halts after ret
	g.storeLengths()
	g.vm.resume(&g.ctx)
	return
}

func (g *generator) leaveNext(ctx genEnterNextCtx) {
	g.vm.callStack = g.vm.callStack[:ctx.callStackLen]
	g.vm.tryStack = g.vm.tryStack[:ctx.tryStackLen]
	g.vm.popCtx()
}

func (g *generator) next(v Value) (Value, resultType, *Exception) {
	ctx := g.enterNext()
	defer g.leaveNext(ctx)

	if !isEmptyValue(v) {
		g.vm.push(v)
	}
	res, done, ex := g.step()
	return res, done, ex
}

func (g *generator) nextThrow(v interface{}) (Value, resultType, *Exception) {
	ctx := g.enterNext()
	defer g.leaveNext(ctx)

	ex := g.vm.handleThrow(v)
	if ex != nil {
		return Value{}, resultNormal, ex
	}

	res, resType, ex := g.step()
	return res, resType, ex
}

// resumeReturn injects a return completion with value v into a suspended generator: it runs the pending
// finally blocks (if any) and either finishes immediately with (v, resultNormal, nil) or steps the generator
// until it yields, awaits or completes. g.vm must be set.
func (g *generator) resumeReturn(v Value) (Value, resultType, *Exception) {
	g.returning = v
	ctx := g.enterNext()
	canContinue := g.enterNextFinallyFrame()
	if !canContinue {
		vm := g.vm

		vm.popTryFrame()

		ex := vm.restoreStacks(g.iterStackLen, g.refStackLen)

		vm.callStack = vm.callStack[:len(vm.callStack)-1]
		vm.sp = vm.sb - 1
		vm.popCtx()

		if ex != nil {
			return Value{}, resultNormal, ex
		}
		return v, resultNormal, nil
	}
	defer g.leaveNext(ctx)
	return g.step()
}

// start runs the generator prologue (up to the initial yieldEmpty). g.vm must be set.
func (g *generator) start(vmCall func(*vm, int), nArgs int) *Exception {
	vm := g.vm

	g.enter()
	vmCall(vm, nArgs)

	_, _, ex := g.step()

	vm.popTryFrame()
	if ex != nil {
		return ex
	}

	vm.popCtx()
	return nil
}

func (g *generatorObject) init(vmCall func(*vm, int), nArgs int) {
	g.baseObject.init()
	vm := g.val.runtime.vm
	g.gen.vm = vm

	if ex := g.gen.start(vmCall, nArgs); ex != nil {
		panic(ex)
	}

	g.state = genStateSuspendedStart
}

func (g *generatorObject) validate() {
	if g.state == genStateExecuting {
		panic(g.val.runtime.NewTypeError("Illegal generator state"))
	}
}

func (g *generatorObject) step(res Value, resType resultType, ex *Exception) Value {
	if ex != nil {
		g.delegated = nil
		g.state = genStateCompleted
		panic(ex)
	}
	switch resType {
	case resultYield:
		g.state = genStateSuspendedYield
		return g.val.runtime.createIterResultObject(res, false)
	case resultYieldDelegate:
		g.state = genStateSuspendedYield
		return g.delegate(res)
	case resultYieldRes:
		g.state = genStateSuspendedYieldRes
		return g.val.runtime.createIterResultObject(res, false)
	case resultYieldDelegateRes:
		g.state = genStateSuspendedYieldRes
		return g.delegate(res)
	case resultNormal:
		g.state = genStateCompleted
		return g.val.runtime.createIterResultObject(res, true)
	default:
		panic(g.val.runtime.NewTypeError("Runtime bug: unexpected result type: %v", resType))
	}
}

func (g *generatorObject) stepResult(res Value, resType resultType, ex *Exception) (Value, bool) {
	if ex != nil {
		g.delegated = nil
		g.state = genStateCompleted
		panic(ex)
	}
	switch resType {
	case resultYield:
		g.state = genStateSuspendedYield
		return res, true
	case resultYieldDelegate:
		g.state = genStateSuspendedYield
		return g.delegateResult(res)
	case resultYieldRes:
		g.state = genStateSuspendedYieldRes
		return res, true
	case resultYieldDelegateRes:
		g.state = genStateSuspendedYieldRes
		return g.delegateResult(res)
	case resultNormal:
		g.state = genStateCompleted
		return res, false
	default:
		panic(g.val.runtime.NewTypeError("Runtime bug: unexpected result type: %v", resType))
	}
}

func (g *generatorObject) delegate(v Value) Value {
	ex := g.val.runtime.try(func() {
		// Delegation calls the iterator's methods directly, so a direct
		// array cursor must be materialised into a real iterator first.
		g.delegated = g.val.runtime.getIterator(v, nil).materialise()
	})
	if ex != nil {
		g.delegated = nil
		g.state = genStateCompleted
		return g.step(g.gen.nextThrow(ex))
	}
	return g.next(_undefined)
}

func (g *generatorObject) delegateResult(v Value) (Value, bool) {
	ex := g.val.runtime.try(func() {
		// Delegation calls the iterator's methods directly, so a direct
		// array cursor must be materialised into a real iterator first.
		g.delegated = g.val.runtime.getIterator(v, nil).materialise()
	})
	if ex != nil {
		g.delegated = nil
		g.state = genStateCompleted
		return g.stepResult(g.gen.nextThrow(ex))
	}
	return g.nextResult(_undefined)
}

func (g *generatorObject) tryCallDelegated(fn func() (Value, bool)) (ret Value, done bool) {
	ex := g.val.runtime.try(func() {
		ret, done = fn()
	})
	if ex != nil {
		g.delegated = nil
		g.state = genStateExecuting
		return g.step(g.gen.nextThrow(ex)), false
	}
	return
}

func (g *generatorObject) callDelegated(method func(FunctionCall) Value, v Value) (Value, bool) {
	res := g.val.runtime.toObject(method(FunctionCall{This: valObj(g.delegated.iterator), Arguments: []Value{v}}))
	if iteratorComplete(res) {
		g.delegated = nil
		return iteratorValue(res), true
	}
	return valObj(res), false
}

func (g *generatorObject) nextResult(v Value) (Value, bool) {
	g.validate()
	if g.state == genStateCompleted {
		return _undefined, false
	}
	if g.delegated != nil {
		var value Value
		var valid bool
		ex := g.val.runtime.try(func() {
			if g.delegated.nextRes != nil {
				value, valid = g.delegated.nextRes(v)
			} else {
				res := g.val.runtime.toObject(g.delegated.next(FunctionCall{This: valObj(g.delegated.iterator), Arguments: []Value{v}}))
				value = iteratorValue(res)
				valid = !iteratorComplete(res)
			}
		})
		if ex != nil {
			g.delegated = nil
			g.state = genStateExecuting
			return g.stepResult(g.gen.nextThrow(ex))
		}

		if valid {
			return value, true
		} else {
			g.delegated = nil
			v = value
		}
	}
	if g.state != genStateSuspendedYieldRes {
		v = Value{}
	}
	g.state = genStateExecuting
	return g.stepResult(g.gen.next(v))
}

func (g *generatorObject) next(v Value) Value {
	g.validate()
	if g.state == genStateCompleted {
		return g.val.runtime.createIterResultObject(_undefined, true)
	}
	if g.delegated != nil {
		res, done := g.tryCallDelegated(func() (Value, bool) {
			return g.callDelegated(g.delegated.next, v)
		})
		if !done {
			return res
		} else {
			v = res
		}
	}
	if g.state != genStateSuspendedYieldRes {
		v = Value{}
	}
	g.state = genStateExecuting
	return g.step(g.gen.next(v))
}

func (g *generatorObject) throw(v Value) Value {
	g.validate()
	if g.state == genStateSuspendedStart {
		g.state = genStateCompleted
	}
	if g.state == genStateCompleted {
		panic(v)
	}
	if d := g.delegated; d != nil {
		res, done := g.tryCallDelegated(func() (Value, bool) {
			method := toMethod(g.delegated.iterator.self.getStr("throw", Value{}))
			if method != nil {
				return g.callDelegated(method, v)
			}
			g.delegated = nil
			d.returnIter()
			panic(g.val.runtime.NewTypeError("The iterator does not provide a 'throw' method"))
		})
		if !done {
			return res
		}
		if g.state != genStateSuspendedYieldRes {
			res = Value{}
		}
		g.state = genStateExecuting
		return g.step(g.gen.next(res))
	}
	g.state = genStateExecuting
	return g.step(g.gen.nextThrow(v))
}

func (g *generatorObject) _return(v Value) Value {
	g.validate()
	if g.state == genStateSuspendedStart {
		g.state = genStateCompleted
	}

	if g.state == genStateCompleted {
		return g.val.runtime.createIterResultObject(v, true)
	}

	if d := g.delegated; d != nil {
		res, done := g.tryCallDelegated(func() (Value, bool) {
			method := toMethod(g.delegated.iterator.self.getStr("return", Value{}))
			if method != nil {
				return g.callDelegated(method, v)
			}
			g.delegated = nil
			return v, true
		})
		if !done {
			return res
		} else {
			v = res
		}
	}

	g.state = genStateExecuting
	return g.step(g.gen.resumeReturn(v))
}

func (f *baseJsFuncObject) generatorCall(vmCall func(*vm, int), nArgs int) Value {
	o := &Object{runtime: f.val.runtime}

	genObj := &generatorObject{
		baseObject: baseObject{
			class:      classObject,
			val:        o,
			extensible: true,
		},
	}
	o.self = genObj
	genObj.init(vmCall, nArgs)
	genObj.prototype = o.runtime.getPrototypeFromCtor(f.val, nil, o.runtime.getGeneratorPrototype())
	return valObj(o)
}

func (f *baseJsFuncObject) generatorVmCall(vmCall func(*vm, int), nArgs int) {
	vm := f.val.runtime.vm
	vm.push(f.generatorCall(vmCall, nArgs))
	vm.pc++
}

func (f *generatorFuncObject) vmCall(_ *vm, nArgs int) {
	f.generatorVmCall(f.baseJsFuncObject.vmCall, nArgs)
}

func (f *generatorFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.generatorCall(f.baseJsFuncObject.vmCall, len(call.Arguments))
}

func (f *generatorFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *generatorFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *generatorFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return nil
}

func (f *generatorMethodFuncObject) vmCall(_ *vm, nArgs int) {
	f.generatorVmCall(f.methodFuncObject.vmCall, nArgs)
}

func (f *generatorMethodFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.generatorCall(f.methodFuncObject.vmCall, len(call.Arguments))
}

func (f *generatorMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *generatorMethodFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *baseJsFuncObject) asyncGeneratorCall(vmCall func(*vm, int), nArgs int) Value {
	r := f.val.runtime
	o := &Object{runtime: r}

	genObj := &asyncGeneratorObject{
		baseObject: baseObject{
			class:      classObject,
			val:        o,
			extensible: true,
		},
	}
	o.self = genObj
	genObj.init(vmCall, nArgs)
	genObj.prototype = r.getPrototypeFromCtor(f.val, nil, r.getAsyncGeneratorPrototype())
	return valObj(o)
}

func (f *baseJsFuncObject) asyncGeneratorVmCall(vmCall func(*vm, int), nArgs int) {
	vm := f.val.runtime.vm
	vm.push(f.asyncGeneratorCall(vmCall, nArgs))
	vm.pc++
}

func (f *asyncGeneratorFuncObject) vmCall(_ *vm, nArgs int) {
	f.asyncGeneratorVmCall(f.baseJsFuncObject.vmCall, nArgs)
}

func (f *asyncGeneratorFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.baseJsFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncGeneratorFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return nil
}

func (f *asyncGeneratorMethodFuncObject) vmCall(_ *vm, nArgs int) {
	f.asyncGeneratorVmCall(f.methodFuncObject.vmCall, nArgs)
}

func (f *asyncGeneratorMethodFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.methodFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorMethodFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}
