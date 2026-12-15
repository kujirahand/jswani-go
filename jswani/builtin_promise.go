package jswani

import (
	"reflect"

	"github.com/kujirahand/jswani-go/unistring"
)

type PromiseState int
type PromiseRejectionOperation int

type promiseReactionType int

const (
	PromiseStatePending PromiseState = iota
	PromiseStateFulfilled
	PromiseStateRejected
)

const (
	PromiseRejectionReject PromiseRejectionOperation = iota
	PromiseRejectionHandle
)

const (
	promiseReactionFulfill promiseReactionType = iota
	promiseReactionReject
)

type PromiseRejectionTracker func(p *Promise, operation PromiseRejectionOperation)

type jobCallback struct {
	callback func(FunctionCall) Value

	// obj, when set, is the callable object to invoke instead of
	// callback. Keeping the object avoids materialising a method
	// value (a heap allocation) for every then() handler; the
	// callable is resolved at call time in tryCall/callJobCallback.
	obj *Object
}

type promiseCapability struct {
	promise               *Object
	resolveObj, rejectObj *Object
	resolved              bool // Only for internal capabilities without JS functions.
}

type promiseReaction struct {
	capability  *promiseCapability
	typ         promiseReactionType
	handler     *jobCallback
	asyncRunner *asyncRunner
	asyncCtx    interface{}
}

var typePromise = reflect.TypeOf((*Promise)(nil))

// Promise is a Go wrapper around ECMAScript Promise. Calling Runtime.ToValue() on it
// returns the underlying Object. Calling Export() on a Promise Object returns a Promise.
//
// Use Runtime.NewPromise() to create one. Calling Runtime.ToValue() on a zero object or nil returns null Value.
//
// WARNING: Instances of Promise are not goroutine-safe. See Runtime.NewPromise() for more details.
type Promise struct {
	baseObject
	state            PromiseState
	result           Value
	fulfillReactions []*promiseReaction
	rejectReactions  []*promiseReaction
	handled          bool

	// Inline backing for the first pending reaction of each kind:
	// most promises get at most one then/await attached while pending,
	// and the slice headers above start out pointing here so that
	// first attachment does not allocate.
	fulfillBuf, rejectBuf [1]*promiseReaction
}

func (p *Promise) State() PromiseState {
	return p.state
}

func (p *Promise) Result() Value {
	return p.result
}

func (p *Promise) toValue(r *Runtime) Value {
	if p == nil || p.val == nil {
		return _null
	}
	promise := p.val
	if promise.runtime != r {
		panic(r.NewTypeError("Illegal runtime transition of a Promise"))
	}
	return valObj(promise)
}

// resolvingFunctions holds the shared state and both function objects made by createResolvingFunctions in
// one allocation.
type resolvingFunctions struct {
	alreadyResolved bool
	resolve, reject nativeFuncAlloc
}

func (p *Promise) createResolvingFunctions() (resolve, reject *Object) {
	r := p.val.runtime
	rf := new(resolvingFunctions)
	return r.initNativeFunc(&rf.resolve, func(call FunctionCall) Value {
			if rf.alreadyResolved {
				return _undefined
			}
			rf.alreadyResolved = true
			return p.resolveValue(call.Argument(0))
		}, "", 1),
		r.initNativeFunc(&rf.reject, func(call FunctionCall) Value {
			if rf.alreadyResolved {
				return _undefined
			}
			rf.alreadyResolved = true
			reason := call.Argument(0)
			return p.reject(reason)
		}, "", 1)
}

// The caller must claim the resolving pair before any thenable lookup.
func (p *Promise) resolveValue(resolution Value) Value {
	r := p.val.runtime
	if resolution.SameAs(valObj(p.val)) {
		return p.reject(valObj(r.NewTypeError("Promise self-resolution")))
	}
	if obj, ok := asObject(resolution); ok {
		var thenAction Value
		ex := r.vm.try(func() {
			thenAction = obj.self.getStr("then", Value{})
		})
		if ex != nil {
			return p.reject(ex.val)
		}
		if call, ok := assertCallable(thenAction); ok {
			r.enqueuePromiseJob(promiseJob{
				thenablePromise: p,
				thenable:        resolution,
				then:            &jobCallback{callback: call},
			})
			return _undefined
		}
	}
	return p.fulfill(resolution)
}

func (p *Promise) reject(reason Value) Value {
	reactions := p.rejectReactions
	p.result = reason
	p.fulfillReactions, p.rejectReactions = nil, nil
	p.state = PromiseStateRejected
	r := p.val.runtime
	if !p.handled {
		r.trackPromiseRejection(p, PromiseRejectionReject)
	}
	r.triggerPromiseReactions(reactions, reason)
	return _undefined
}

func (p *Promise) fulfill(value Value) Value {
	reactions := p.fulfillReactions
	p.result = value
	p.fulfillReactions, p.rejectReactions = nil, nil
	p.state = PromiseStateFulfilled
	p.val.runtime.triggerPromiseReactions(reactions, value)
	return _undefined
}

func (p *Promise) exportType() reflect.Type {
	return typePromise
}

func (p *Promise) export(*objectExportCtx) interface{} {
	return p
}

func (p *Promise) addReactions(fulfillReaction *promiseReaction, rejectReaction *promiseReaction) {
	r := p.val.runtime
	if tracker := r.asyncContextTracker; tracker != nil {
		ctx := tracker.Grab()
		fulfillReaction.asyncCtx = ctx
		rejectReaction.asyncCtx = ctx
	}
	switch p.state {
	case PromiseStatePending:
		p.fulfillReactions = append(p.fulfillReactions, fulfillReaction)
		p.rejectReactions = append(p.rejectReactions, rejectReaction)
	case PromiseStateFulfilled:
		r.enqueuePromiseJob(promiseJob{reaction: fulfillReaction, argument: p.result})
	default:
		reason := p.result
		if !p.handled {
			r.trackPromiseRejection(p, PromiseRejectionHandle)
		}
		r.enqueuePromiseJob(promiseJob{reaction: rejectReaction, argument: reason})
	}
	p.handled = true
}

// promiseJob is one queued promise job. Reaction jobs (the vast
// majority) carry the reaction and its argument directly, so queueing
// and running a job does not allocate a closure per job as the
// previous []func() queue did. Thenable jobs are rare; they are the
// jobs with a nil reaction and carry the fields of the thenable
// resolution instead.
type promiseJob struct {
	reaction *promiseReaction
	argument Value

	thenablePromise *Promise
	thenable        Value
	then            *jobCallback
}

func (r *Runtime) enqueuePromiseJob(job promiseJob) {
	r.jobQueue = append(r.jobQueue, job)
}

func (r *Runtime) triggerPromiseReactions(reactions []*promiseReaction, argument Value) {
	for _, reaction := range reactions {
		r.enqueuePromiseJob(promiseJob{reaction: reaction, argument: argument})
	}
}

// runPromiseJob executes one queued job (see leave()).
func (r *Runtime) runPromiseJob(job promiseJob) {
	reaction := job.reaction
	if reaction == nil {
		// PromiseResolveThenableJob: call the thenable's then method
		// with a fresh pair of resolving functions.
		p := job.thenablePromise
		resolve, reject := p.createResolvingFunctions()
		ex := r.vm.try(func() {
			r.callJobCallback(job.then, job.thenable, valObj(resolve), valObj(reject))
		})
		if ex != nil {
			if fn, ok := reject.self.assertCallable(); ok {
				fn(FunctionCall{This: _undefined, Arguments: []Value{ex.val}})
			}
		}
		return
	}

	argument := job.argument
	var handlerResult Value
	fulfill := false
	if reaction.handler == nil {
		handlerResult = argument
		if reaction.typ == promiseReactionFulfill {
			fulfill = true
		}
	} else {
		if tracker := r.asyncContextTracker; tracker != nil {
			tracker.Resumed(reaction.asyncCtx)
		}
		var ex *Exception
		handlerResult, ex = r.vm.tryCall(reaction.handler, argument)
		if ex == nil {
			fulfill = true
		} else {
			handlerResult = ex.val
		}
		if tracker := r.asyncContextTracker; tracker != nil {
			tracker.Exited()
		}
	}
	if reaction.capability != nil {
		if fulfill {
			reaction.capability.resolve(handlerResult)
		} else {
			reaction.capability.reject(handlerResult)
		}
	}
}

// promiseAlloc lets the Object and the Promise share one allocation (see plainObject).
type promiseAlloc struct {
	obj Object
	p   Promise
}

// promiseWithCapability also holds the capability of a promise made by newPromiseCapability.
type promiseWithCapability struct {
	promiseAlloc
	pcap promiseCapability
}

func (r *Runtime) newPromise(proto *Object) *Promise {
	return r.initPromise(new(promiseAlloc), proto)
}

func (r *Runtime) initPromise(a *promiseAlloc, proto *Object) *Promise {
	o := &a.obj
	o.runtime = r

	po := &a.p
	po.class = classObject
	po.val = o
	po.extensible = true
	o.self = po
	po.prototype = proto
	po.init()
	po.fulfillReactions = po.fulfillBuf[:0]
	po.rejectReactions = po.rejectBuf[:0]
	return po
}

func (r *Runtime) builtin_newPromise(args []Value, newTarget *Object) *Object {
	if newTarget == nil {
		panic(r.needNew("Promise"))
	}
	var arg0 Value
	if len(args) > 0 {
		arg0 = args[0]
	}
	executor := r.toCallable(arg0)

	proto := r.getPrototypeFromCtor(newTarget, r.global.Promise, r.getPromisePrototype())
	po := r.newPromise(proto)

	resolve, reject := po.createResolvingFunctions()
	ex := r.vm.try(func() {
		executor(FunctionCall{This: _undefined, Arguments: []Value{valObj(resolve), valObj(reject)}})
	})
	if ex != nil {
		if fn, ok := reject.self.assertCallable(); ok {
			fn(FunctionCall{This: _undefined, Arguments: []Value{ex.val}})
		}
	}
	return po.val
}

func (r *Runtime) promiseProto_then(call FunctionCall) Value {
	thisObj := r.toObject(call.This)
	if p, ok := thisObj.self.(*Promise); ok {
		c := r.speciesConstructorObj(thisObj, r.getPromise())
		resultCapability := r.newPromiseCapability(c)
		return r.performPromiseThen(p, call.Argument(0), call.Argument(1), resultCapability)
	}
	panic(r.NewTypeError("Method Promise.prototype.then called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: valObj(thisObj)})))
}

// Use real function objects whenever the resolving pair can escape to JS.
func (r *Runtime) exposedPromiseCapability(c *Object) *promiseCapability {
	pcap := r.newPromiseCapability(c)
	if pcap.resolveObj == nil {
		pcap.resolveObj, pcap.rejectObj = pcap.promise.self.(*Promise).createResolvingFunctions()
	}
	return pcap
}

func (r *Runtime) newPromiseCapability(c *Object) *promiseCapability {
	if c == r.getPromise() {
		a := new(promiseWithCapability)
		pcap := &a.pcap
		p := r.initPromise(&a.promiseAlloc, r.getPromisePrototype())
		pcap.promise = p.val
		return pcap
	}
	pcap := new(promiseCapability)
	var resolve, reject Value
	executor := r.newNativeFunc(func(call FunctionCall) Value {
		if !isEmptyValue(resolve) {
			panic(r.NewTypeError("resolve is already set"))
		}
		if !isEmptyValue(reject) {
			panic(r.NewTypeError("reject is already set"))
		}
		if arg := call.Argument(0); !isUndefinedValue(arg) {
			resolve = arg
		}
		if arg := call.Argument(1); !isUndefinedValue(arg) {
			reject = arg
		}
		return Value{}
	}, "", 2)
	pcap.promise = r.toConstructor(valObj(c))([]Value{valObj(executor)}, c)
	pcap.resolveObj = r.toObject(resolve)
	r.toCallable(valObj(pcap.resolveObj)) // make sure it's callable
	pcap.rejectObj = r.toObject(reject)
	r.toCallable(valObj(pcap.rejectObj))
	return pcap
}

// thenReactions holds the reactions and handlers of one then() call in a single allocation.
type thenReactions struct {
	fulfill, reject             promiseReaction
	onFulfilledCb, onRejectedCb jobCallback
}

func (r *Runtime) performPromiseThen(p *Promise, onFulfilled, onRejected Value, resultCapability *promiseCapability) Value {
	rs := &thenReactions{}
	rs.fulfill.capability = resultCapability
	rs.fulfill.typ = promiseReactionFulfill
	rs.reject.capability = resultCapability
	rs.reject.typ = promiseReactionReject
	if f, ok := assertCallable(onFulfilled); ok {
		if obj, isObj := asObject(onFulfilled); isObj {
			rs.onFulfilledCb.obj = obj
		} else {
			rs.onFulfilledCb.callback = f
		}
		rs.fulfill.handler = &rs.onFulfilledCb
	}
	if f, ok := assertCallable(onRejected); ok {
		if obj, isObj := asObject(onRejected); isObj {
			rs.onRejectedCb.obj = obj
		} else {
			rs.onRejectedCb.callback = f
		}
		rs.reject.handler = &rs.onRejectedCb
	}
	p.addReactions(&rs.fulfill, &rs.reject)
	if resultCapability == nil {
		return _undefined
	}
	return valObj(resultCapability.promise)
}

func (r *Runtime) promiseProto_catch(call FunctionCall) Value {
	return r.invoke(call.This, "then", _undefined, call.Argument(0))
}

func (r *Runtime) promiseResolve(c *Object, x Value) *Object {
	if obj, ok := asObject(x); ok {
		if _, ok := obj.self.(*Promise); ok {
			xConstructor := nilSafe(obj.self.getStr("constructor", Value{}))
			if xConstructor.SameAs(valObj(c)) {
				return obj
			}
		}
	}
	pcap := r.newPromiseCapability(c)
	pcap.resolve(x)
	return pcap.promise
}

func (r *Runtime) promiseProto_finally(call FunctionCall) Value {
	promise := r.toObject(call.This)
	c := r.speciesConstructorObj(promise, r.getPromise())
	onFinally := call.Argument(0)
	var thenFinally, catchFinally Value
	if onFinallyFn, ok := assertCallable(onFinally); !ok {
		thenFinally, catchFinally = onFinally, onFinally
	} else {
		thenFinally = valObj(r.newNativeFunc(func(call FunctionCall) Value {
			value := call.Argument(0)
			result := onFinallyFn(FunctionCall{This: _undefined})
			promise := r.promiseResolve(c, result)
			valueThunk := r.newNativeFunc(func(call FunctionCall) Value {
				return value
			}, "", 0)
			return r.invoke(valObj(promise), "then", valObj(valueThunk))
		}, "", 1))

		catchFinally = valObj(r.newNativeFunc(func(call FunctionCall) Value {
			reason := call.Argument(0)
			result := onFinallyFn(FunctionCall{This: _undefined})
			promise := r.promiseResolve(c, result)
			thrower := r.newNativeFunc(func(call FunctionCall) Value {
				panic(reason)
			}, "", 0)
			return r.invoke(valObj(promise), "then", valObj(thrower))
		}, "", 1))
	}
	return r.invoke(valObj(promise), "then", thenFinally, catchFinally)
}

func (pcap *promiseCapability) resolve(result Value) {
	if pcap.resolveObj == nil {
		if !pcap.resolved {
			pcap.resolved = true
			pcap.promise.self.(*Promise).resolveValue(nilSafe(result))
		}
		return
	}
	pcap.promise.runtime.toCallable(valObj(pcap.resolveObj))(FunctionCall{This: _undefined, Arguments: []Value{result}})
}

func (pcap *promiseCapability) reject(reason Value) {
	if pcap.resolveObj == nil {
		if !pcap.resolved {
			pcap.resolved = true
			pcap.promise.self.(*Promise).reject(nilSafe(reason))
		}
		return
	}
	pcap.promise.runtime.toCallable(valObj(pcap.rejectObj))(FunctionCall{This: _undefined, Arguments: []Value{reason}})
}

func (pcap *promiseCapability) try(f func()) bool {
	ex := pcap.promise.runtime.vm.try(f)
	if ex != nil {
		pcap.reject(ex.val)
		return false
	}
	return true
}

func asPromise(v Value) (*Promise, bool) {
	if obj, ok := asObject(v); ok {
		p, ok := obj.self.(*Promise)
		return p, ok
	}
	return nil, false
}

// plainPromise reports whether p's observable behaviour for
// PromiseResolve and Promise.prototype.then is exactly the intrinsic
// one, so the Promise combinators may attach reactions to it directly
// instead of going through JS-visible resolve/then calls: p must have
// the intrinsic prototype, no own "then" or "constructor" properties
// (which could be getters or replacements), and Promise.prototype
// must still carry the intrinsic "then" and "constructor" data
// properties (replacing either turns the fast path off globally).
func (r *Runtime) plainPromise(p *Promise) bool {
	proto := r.getPromisePrototype()
	if p.prototype != proto {
		return false
	}
	if p.hasOwnPropertyStr("then") || p.hasOwnPropertyStr("constructor") {
		return false
	}
	if !proto.self.getStr("then", Value{}).SameAs(valObj(r.global.promiseThen)) {
		return false
	}
	if !proto.self.getStr("constructor", Value{}).SameAs(valObj(r.getPromise())) {
		return false
	}
	return true
}

// combinatorResolveFunc returns the resolve function a Promise
// combinator (all/race/any/allSettled) obtained from its constructor,
// plus whether it is the intrinsic Promise.resolve of the intrinsic
// Promise constructor. In the intrinsic case the combinators call
// Runtime.promiseResolve directly, skipping the JS call frame; the
// observable behaviour (including the "constructor" lookup on promise
// elements) is the one of the intrinsic function itself.
func (r *Runtime) combinatorResolveFunc(c *Object) (resolve func(FunctionCall) Value, intrinsic bool) {
	resolveVal := c.self.getStr("resolve", Value{})
	resolve = r.toCallable(resolveVal)
	if c == r.getPromise() && resolveVal.SameAs(valObj(r.global.promiseResolve)) {
		return resolve, true
	}
	return resolve, false
}

// allFastElement holds the reactions of one Promise.all element on
// the fast path in a single allocation.
type allFastElement struct {
	fulfill, reject promiseReaction
	cb              jobCallback
}

// raceFastElement holds the reactions of one Promise.race element on
// the fast path in a single allocation.
type raceFastElement struct {
	fulfill, reject promiseReaction
}

func (r *Runtime) promise_all(call FunctionCall) Value {
	c := r.toObject(call.This)
	pcap := r.exposedPromiseCapability(c)

	pcap.try(func() {
		promiseResolve, intrinsic := r.combinatorResolveFunc(c)
		iter := r.getIterator(call.Argument(0), nil)
		var values []Value
		remainingElementsCount := 1
		iter.iterate(func(nextValue Value) {
			index := len(values)
			values = append(values, _undefined)
			var nextPromise Value
			if intrinsic {
				nextPromise = valObj(r.promiseResolve(c, nextValue))
			} else {
				nextPromise = promiseResolve(FunctionCall{This: valObj(c), Arguments: []Value{nextValue}})
			}
			alreadyCalled := false
			remainingElementsCount++
			if intrinsic {
				if p, ok := asPromise(nextPromise); ok && r.plainPromise(p) {
					el := &allFastElement{}
					el.cb.callback = func(call FunctionCall) Value {
						if alreadyCalled {
							return _undefined
						}
						alreadyCalled = true
						values[index] = call.Argument(0)
						remainingElementsCount--
						if remainingElementsCount == 0 {
							pcap.resolve(valObj(r.newArrayValues(values)))
						}
						return _undefined
					}
					el.fulfill.handler = &el.cb
					el.fulfill.typ = promiseReactionFulfill
					el.reject.capability = pcap
					el.reject.typ = promiseReactionReject
					p.addReactions(&el.fulfill, &el.reject)
					return
				}
			}
			onFulfilled := r.newNativeFunc(func(call FunctionCall) Value {
				if alreadyCalled {
					return _undefined
				}
				alreadyCalled = true
				values[index] = call.Argument(0)
				remainingElementsCount--
				if remainingElementsCount == 0 {
					pcap.resolve(valObj(r.newArrayValues(values)))
				}
				return _undefined
			}, "", 1)
			r.invoke(nextPromise, "then", valObj(onFulfilled), valObj(pcap.rejectObj))
		})
		remainingElementsCount--
		if remainingElementsCount == 0 {
			pcap.resolve(valObj(r.newArrayValues(values)))
		}
	})
	return valObj(pcap.promise)
}

func (r *Runtime) promise_allSettled(call FunctionCall) Value {
	c := r.toObject(call.This)
	pcap := r.newPromiseCapability(c)

	pcap.try(func() {
		promiseResolve, intrinsic := r.combinatorResolveFunc(c)
		iter := r.getIterator(call.Argument(0), nil)
		var values []Value
		remainingElementsCount := 1
		iter.iterate(func(nextValue Value) {
			index := len(values)
			values = append(values, _undefined)
			var nextPromise Value
			if intrinsic {
				nextPromise = valObj(r.promiseResolve(c, nextValue))
			} else {
				nextPromise = promiseResolve(FunctionCall{This: valObj(c), Arguments: []Value{nextValue}})
			}
			alreadyCalled := false
			reaction := func(status Value, valueKey unistring.String) *Object {
				return r.newNativeFunc(func(call FunctionCall) Value {
					if alreadyCalled {
						return _undefined
					}
					alreadyCalled = true
					obj := r.NewObject()
					obj.self._putProp("status", status, true, true, true)
					obj.self._putProp(valueKey, call.Argument(0), true, true, true)
					values[index] = valObj(obj)
					remainingElementsCount--
					if remainingElementsCount == 0 {
						pcap.resolve(valObj(r.newArrayValues(values)))
					}
					return _undefined
				}, "", 1)
			}
			onFulfilled := reaction(valStr(strASCII(asciiString("fulfilled"))), "value")
			onRejected := reaction(valStr(strASCII(asciiString("rejected"))), "reason")
			remainingElementsCount++
			r.invoke(nextPromise, "then", valObj(onFulfilled), valObj(onRejected))
		})
		remainingElementsCount--
		if remainingElementsCount == 0 {
			pcap.resolve(valObj(r.newArrayValues(values)))
		}
	})
	return valObj(pcap.promise)
}

func (r *Runtime) promise_any(call FunctionCall) Value {
	c := r.toObject(call.This)
	pcap := r.exposedPromiseCapability(c)

	pcap.try(func() {
		promiseResolve, intrinsic := r.combinatorResolveFunc(c)
		iter := r.getIterator(call.Argument(0), nil)
		var errors []Value
		remainingElementsCount := 1
		iter.iterate(func(nextValue Value) {
			index := len(errors)
			errors = append(errors, _undefined)
			var nextPromise Value
			if intrinsic {
				nextPromise = valObj(r.promiseResolve(c, nextValue))
			} else {
				nextPromise = promiseResolve(FunctionCall{This: valObj(c), Arguments: []Value{nextValue}})
			}
			alreadyCalled := false
			onRejected := r.newNativeFunc(func(call FunctionCall) Value {
				if alreadyCalled {
					return _undefined
				}
				alreadyCalled = true
				errors[index] = call.Argument(0)
				remainingElementsCount--
				if remainingElementsCount == 0 {
					pcap.reject(valObj(r.newAggregateErrorErrors(errors)))
				}
				return _undefined
			}, "", 1)

			remainingElementsCount++
			r.invoke(nextPromise, "then", valObj(pcap.resolveObj), valObj(onRejected))
		})
		remainingElementsCount--
		if remainingElementsCount == 0 {
			pcap.reject(valObj(r.newAggregateErrorErrors(errors)))
		}
	})
	return valObj(pcap.promise)
}

func (r *Runtime) promise_race(call FunctionCall) Value {
	c := r.toObject(call.This)
	pcap := r.exposedPromiseCapability(c)

	pcap.try(func() {
		promiseResolve, intrinsic := r.combinatorResolveFunc(c)
		iter := r.getIterator(call.Argument(0), nil)
		iter.iterate(func(nextValue Value) {
			var nextPromise Value
			if intrinsic {
				nextPromise = valObj(r.promiseResolve(c, nextValue))
			} else {
				nextPromise = promiseResolve(FunctionCall{This: valObj(c), Arguments: []Value{nextValue}})
			}
			if intrinsic {
				if p, ok := asPromise(nextPromise); ok && r.plainPromise(p) {
					el := &raceFastElement{}
					el.fulfill.capability = pcap
					el.fulfill.typ = promiseReactionFulfill
					el.reject.capability = pcap
					el.reject.typ = promiseReactionReject
					p.addReactions(&el.fulfill, &el.reject)
					return
				}
			}
			r.invoke(nextPromise, "then", valObj(pcap.resolveObj), valObj(pcap.rejectObj))
		})
	})
	return valObj(pcap.promise)
}

func (r *Runtime) promise_reject(call FunctionCall) Value {
	pcap := r.newPromiseCapability(r.toObject(call.This))
	pcap.reject(call.Argument(0))
	return valObj(pcap.promise)
}

func (r *Runtime) promise_resolve(call FunctionCall) Value {
	return valObj(r.promiseResolve(r.toObject(call.This), call.Argument(0)))
}

func (r *Runtime) promise_try(call FunctionCall) Value {
	c := r.toObject(call.This)
	var args []Value
	if len(call.Arguments) > 1 {
		args = call.Arguments[1:]
	}
	var result Value
	if ex := r.vm.try(func() {
		result = r.toCallable(call.Argument(0))(FunctionCall{This: _undefined, Arguments: args})
	}); ex != nil {
		pcap := r.newPromiseCapability(c)
		pcap.reject(ex.val)
		return valObj(pcap.promise)
	}
	return valObj(r.promiseResolve(c, result))
}

func (r *Runtime) promise_withResolvers(call FunctionCall) Value {
	pcap := r.exposedPromiseCapability(r.toObject(call.This))
	obj := r.NewObject()
	obj.self._putProp("promise", valObj(pcap.promise), true, true, true)
	obj.self._putProp("resolve", valObj(pcap.resolveObj), true, true, true)
	obj.self._putProp("reject", valObj(pcap.rejectObj), true, true, true)
	return valObj(obj)
}

func (r *Runtime) createPromiseProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.global.ObjectPrototype, classObject)
	o._putProp("constructor", valObj(r.getPromise()), true, false, true)

	o._putProp("catch", valObj(r.newNativeFunc(r.promiseProto_catch, "catch", 1)), true, false, true)
	o._putProp("finally", valObj(r.newNativeFunc(r.promiseProto_finally, "finally", 1)), true, false, true)
	thenFn := r.newNativeFunc(r.promiseProto_then, "then", 2)
	r.global.promiseThen = thenFn
	o._putProp("then", valObj(thenFn), true, false, true)

	o._putSym(SymToStringTag, valueProp(valStr(strASCII(asciiString(classPromise.String()))), false, false, true))

	return o
}

func (r *Runtime) createPromise(val *Object) objectImpl {
	o := r.newNativeConstructOnly(val, r.builtin_newPromise, r.getPromisePrototype(), "Promise", 1)

	o._putProp("all", valObj(r.newNativeFunc(r.promise_all, "all", 1)), true, false, true)
	o._putProp("allSettled", valObj(r.newNativeFunc(r.promise_allSettled, "allSettled", 1)), true, false, true)
	o._putProp("any", valObj(r.newNativeFunc(r.promise_any, "any", 1)), true, false, true)
	o._putProp("race", valObj(r.newNativeFunc(r.promise_race, "race", 1)), true, false, true)
	o._putProp("reject", valObj(r.newNativeFunc(r.promise_reject, "reject", 1)), true, false, true)
	resolveFn := r.newNativeFunc(r.promise_resolve, "resolve", 1)
	r.global.promiseResolve = resolveFn
	o._putProp("resolve", valObj(resolveFn), true, false, true)
	o._putProp("try", valObj(r.newNativeFunc(r.promise_try, "try", 1)), true, false, true)
	o._putProp("withResolvers", valObj(r.newNativeFunc(r.promise_withResolvers, "withResolvers", 0)), true, false, true)

	r.putSpeciesReturnThis(o)

	return o
}

func (r *Runtime) getPromisePrototype() *Object {
	ret := r.global.PromisePrototype
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.PromisePrototype = ret
		ret.self = r.createPromiseProto(ret)
	}
	return ret
}

func (r *Runtime) getPromise() *Object {
	ret := r.global.Promise
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.Promise = ret
		ret.self = r.createPromise(ret)
	}
	return ret
}

func (r *Runtime) wrapPromiseReaction(fObj *Object) func(interface{}) error {
	f, _ := AssertFunction(valObj(fObj))
	return func(x interface{}) error {
		_, err := f(Value{}, r.ToValue(x))
		return err
	}
}

// NewPromise creates and returns a Promise and resolving functions for it.
// The returned errors will be uncatchable errors, such as InterruptedError or StackOverflowError, which should be propagated upwards.
// Exceptions are handled through [PromiseRejectionTracker].
//
// WARNING: The returned values are not goroutine-safe and must not be called in parallel with VM running.
// In order to make use of this method you need an event loop such as the one in sobek_nodejs (https://github.com/grafana/sobek_nodejs)
// where it can be used like this:
//
//	loop := NewEventLoop()
//	loop.Start()
//	defer loop.Stop()
//	loop.RunOnLoop(func(vm *jswani.Runtime) {
//	    p, resolve, _ := vm.NewPromise()
//	    vm.Set("p", p)
//	    go func() {
//	        time.Sleep(500 * time.Millisecond)   // or perform any other blocking operation
//	        loop.RunOnLoop(func(*jswani.Runtime) { // resolve() must be called on the loop, cannot call it here
//	            err := resolve(result)
//	            // Handle uncatchable errors (e.g. by stopping the loop, panicking or setting a flag)
//	        })
//	    }()
//	}
func (r *Runtime) NewPromise() (promise *Promise, resolve, reject func(reason interface{}) error) {
	p := r.newPromise(r.getPromisePrototype())
	resolveF, rejectF := p.createResolvingFunctions()
	return p, r.wrapPromiseReaction(resolveF), r.wrapPromiseReaction(rejectF)
}

// SetPromiseRejectionTracker registers a function that will be called in two scenarios: when a promise is rejected
// without any handlers (with operation argument set to PromiseRejectionReject), and when a handler is added to a
// rejected promise for the first time (with operation argument set to PromiseRejectionHandle).
//
// Setting a tracker replaces any existing one. Setting it to nil disables the functionality.
//
// See https://tc39.es/ecma262/#sec-host-promise-rejection-tracker for more details.
func (r *Runtime) SetPromiseRejectionTracker(tracker PromiseRejectionTracker) {
	r.promiseRejectionTracker = tracker
}

// SetAsyncContextTracker registers a handler that allows to track async execution contexts. See AsyncContextTracker
// documentation for more details. Setting it to nil disables the functionality.
// This method (as Runtime in general) is not goroutine-safe.
func (r *Runtime) SetAsyncContextTracker(tracker AsyncContextTracker) {
	r.asyncContextTracker = tracker
}
