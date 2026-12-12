package jswani

type asyncGenState uint8

const (
	asyncGenStateSuspendedStart asyncGenState = iota
	asyncGenStateSuspendedYield
	asyncGenStateExecuting     // also while blocked on an internal await
	asyncGenStateDrainingQueue // spec "draining-queue"
	asyncGenStateCompleted
)

type completionType uint8

const (
	completionNormal completionType = iota
	completionThrow
	completionReturn
)

type asyncGenRequest struct {
	typ   completionType
	value Value
	pcap  *promiseCapability
}

// asyncGeneratorObject implements the AsyncGenerator objects of ECMAScript 27.6.
//
// The body runs on the shared generator machinery. All requests are kept in a queue; the head of the queue
// stays there until it is settled by completeStep.
type asyncGeneratorObject struct {
	baseObject
	gen        generator
	state      asyncGenState
	wantsValue bool              // suspended at yieldRes / yieldDelegateRes
	queue      []asyncGenRequest // head = queue[0]
	delegated  *iteratorRecord   // async iterator of an active yield*
}

// tryPromiseResolve is PromiseResolve(%Promise%, v) that returns a thrown exception (e.g. from a throwing
// 'constructor' getter) instead of letting it propagate.
func (r *Runtime) tryPromiseResolve(v Value) (promise *Object, ex *Exception) {
	ex = r.vm.try(func() {
		promise = r.promiseResolve(r.getPromise(), v)
	})
	return
}

// awaitValue implements Await(v) for native code: it resolves v with %Promise% and calls onFulfilled or
// onRejected from a promise job. If the resolution itself throws (e.g. a throwing 'constructor' getter),
// onRejected is called synchronously, like a throwing Await would throw in place.
// No derived promise is created, so the tick count is the same as for await in async functions.
func (r *Runtime) awaitValue(v Value, onFulfilled, onRejected func(Value)) {
	promise, ex := r.tryPromiseResolve(v)
	if ex != nil {
		onRejected(ex.val)
		return
	}
	promise.self.(*Promise).addReactions(&promiseReaction{
		typ: promiseReactionFulfill,
		handler: &jobCallback{callback: func(call FunctionCall) Value {
			onFulfilled(call.Argument(0))
			return _undefined
		}},
	}, &promiseReaction{
		typ: promiseReactionReject,
		handler: &jobCallback{callback: func(call FunctionCall) Value {
			onRejected(call.Argument(0))
			return _undefined
		}},
	})
}

func (g *asyncGeneratorObject) init(vmCall func(*vm, int), nArgs int) {
	g.baseObject.init()
	g.gen.vm = g.val.runtime.vm

	if ex := g.gen.start(vmCall, nArgs); ex != nil {
		panic(ex)
	}

	g.state = asyncGenStateSuspendedStart
}

// AsyncGenerator.prototype.next (27.6.1.2) after the receiver has been validated
func (g *asyncGeneratorObject) next(v Value, pcap *promiseCapability) {
	if g.state == asyncGenStateCompleted {
		pcap.resolve(g.val.runtime.createIterResultObject(_undefined, true))
		return
	}
	g.queue = append(g.queue, asyncGenRequest{typ: completionNormal, value: v, pcap: pcap})
	if g.state == asyncGenStateSuspendedStart || g.state == asyncGenStateSuspendedYield {
		g.resumeNext()
	}
}

// AsyncGenerator.prototype.return (27.6.1.3)
func (g *asyncGeneratorObject) _return(v Value, pcap *promiseCapability) {
	g.queue = append(g.queue, asyncGenRequest{typ: completionReturn, value: v, pcap: pcap})
	switch g.state {
	case asyncGenStateSuspendedStart, asyncGenStateCompleted:
		g.state = asyncGenStateDrainingQueue
		g.gen.ctx = execCtx{}
		g.awaitReturn()
	case asyncGenStateSuspendedYield:
		g.resumeNext()
	}
}

// AsyncGenerator.prototype.throw (27.6.1.4)
func (g *asyncGeneratorObject) throw(v Value, pcap *promiseCapability) {
	if g.state == asyncGenStateSuspendedStart {
		g.state = asyncGenStateCompleted
		g.gen.ctx = execCtx{}
	}
	if g.state == asyncGenStateCompleted {
		pcap.reject(v)
		return
	}
	g.queue = append(g.queue, asyncGenRequest{typ: completionThrow, value: v, pcap: pcap})
	if g.state == asyncGenStateSuspendedYield {
		g.resumeNext()
	}
}

// resumeNext resumes the body with the request at the head of the queue (AsyncGeneratorResume +
// AsyncGeneratorUnwrapYieldResumption). It is only called in the suspendedStart and suspendedYield states.
// A return request at suspendedStart never gets here, it is handled by awaitReturn().
func (g *asyncGeneratorObject) resumeNext() {
	req := g.queue[0]
	g.state = asyncGenStateExecuting
	r := g.val.runtime
	switch req.typ {
	case completionNormal:
		if g.delegated != nil {
			g.delegateStep(completionNormal, req.value)
			return
		}
		v := req.value
		if !g.wantsValue {
			v = Value{}
		}
		g.handleStep(g.gen.next(v))
	case completionThrow:
		if g.delegated != nil {
			g.delegateStep(completionThrow, req.value)
			return
		}
		g.handleStep(g.gen.nextThrow(req.value))
	case completionReturn:
		r.awaitValue(req.value, func(v Value) {
			if g.delegated != nil {
				g.delegateStep(completionReturn, v)
				return
			}
			g.handleStep(g.gen.resumeReturn(v))
		}, func(reason Value) {
			if g.delegated != nil {
				// the rejection is delivered to the inner iterator as a throw completion
				g.delegateStep(completionThrow, reason)
				return
			}
			g.handleStep(g.gen.nextThrow(reason))
		})
	}
}

// delegation modes of delegateStep
const (
	delegateAwaitResult   = iota // await the result of the inner next/throw/return call
	delegateCloseForThrow        // the inner iterator has no 'throw': await the result of its return()
	delegateAwaitReturn          // the inner iterator has no 'return': await the value
	delegateNoThrowError         // the inner iterator has no 'throw' and no 'return'
)

// delegateStep performs one step of the async case of yield* (the inner iterator is g.delegated). It is called
// in the executing state, with the request at the head of the queue still pending.
func (g *asyncGeneratorObject) delegateStep(typ completionType, v Value) {
	r := g.val.runtime
	rec := g.delegated
	iter := rec.iterator
	mode := delegateAwaitResult
	var inner Value
	ex := r.vm.try(func() {
		switch typ {
		case completionNormal:
			if rec.next == nil {
				panic(r.NewTypeError("iterator.next is not a function"))
			}
			inner = rec.next(FunctionCall{This: valObj(iter), Arguments: []Value{v}})
		case completionThrow:
			if method := toMethod(iter.self.getStr("throw", Value{})); method != nil {
				inner = method(FunctionCall{This: valObj(iter), Arguments: []Value{v}})
				return
			}
			// The generator is not going to call the iterator again, so close it.
			g.delegated = nil
			if method := toMethod(iter.self.getStr("return", Value{})); method != nil {
				mode = delegateCloseForThrow
				inner = method(FunctionCall{This: valObj(iter)})
			} else {
				mode = delegateNoThrowError
			}
		case completionReturn:
			method := toMethod(iter.self.getStr("return", Value{}))
			if method == nil {
				g.delegated = nil
				mode = delegateAwaitReturn
				inner = v
				return
			}
			inner = method(FunctionCall{This: valObj(iter), Arguments: []Value{v}})
		}
	})
	if ex != nil {
		g.delegated = nil
		g.handleStep(g.gen.nextThrow(ex.val))
		return
	}

	throwIntoGenerator := func(reason Value) {
		g.delegated = nil
		g.handleStep(g.gen.nextThrow(reason))
	}
	switch mode {
	case delegateNoThrowError:
		throwIntoGenerator(valObj(r.NewTypeError("The iterator does not provide a 'throw' method")))
	case delegateAwaitReturn:
		r.awaitValue(inner, func(v Value) {
			g.handleStep(g.gen.resumeReturn(v))
		}, throwIntoGenerator)
	case delegateCloseForThrow:
		r.awaitValue(inner, func(res Value) {
			if _, ok := asObject(res); !ok {
				throwIntoGenerator(valObj(r.NewTypeError("iterator.return() did not return an object")))
				return
			}
			throwIntoGenerator(valObj(r.NewTypeError("The iterator does not provide a 'throw' method")))
		}, throwIntoGenerator)
	default:
		r.awaitValue(inner, func(res Value) {
			g.delegateResult(typ, res)
		}, throwIntoGenerator)
	}
}

// delegateResult processes the awaited result of an inner next/throw/return call.
func (g *asyncGeneratorObject) delegateResult(typ completionType, res Value) {
	r := g.val.runtime
	obj, ok := asObject(res)
	if !ok {
		g.delegated = nil
		g.handleStep(g.gen.nextThrow(r.NewTypeError("iterator result is not an object")))
		return
	}
	var done bool
	var value Value
	if ex := r.vm.try(func() {
		done = iteratorComplete(obj)
		value = iteratorValue(obj)
	}); ex != nil {
		g.delegated = nil
		g.handleStep(g.gen.nextThrow(ex.val))
		return
	}
	if !done {
		// AsyncGeneratorYield: the value is not awaited again
		g.yieldValue(value)
		return
	}
	g.delegated = nil
	if typ == completionReturn {
		g.handleStep(g.gen.resumeReturn(value))
		return
	}
	if !g.wantsValue {
		value = Value{}
	}
	g.handleStep(g.gen.next(value))
}

// handleStep processes the outcome of running the body until it yields, awaits or completes.
func (g *asyncGeneratorObject) handleStep(res Value, rt resultType, ex *Exception) {
	if ex != nil {
		g.delegated = nil
		g.state = asyncGenStateDrainingQueue
		g.completeStep(completionThrow, ex.val, true)
		g.drainQueue()
		return
	}
	switch rt {
	case resultNormal:
		// The return value has already been awaited by the compiled 'return' statement (or by resumeReturn).
		g.state = asyncGenStateDrainingQueue
		g.completeStep(completionNormal, res, true)
		g.drainQueue()
	case resultAwait:
		g.val.runtime.awaitValue(res, func(v Value) {
			g.handleStep(g.gen.next(v))
		}, func(reason Value) {
			g.handleStep(g.gen.nextThrow(reason))
		})
	case resultYield, resultYieldRes:
		g.wantsValue = rt == resultYieldRes
		g.yieldValue(res)
	case resultYieldDelegate, resultYieldDelegateRes:
		g.wantsValue = rt == resultYieldDelegateRes
		var rec *iteratorRecord
		if ex := g.val.runtime.vm.try(func() {
			rec = g.val.runtime.getAsyncIterator(res)
		}); ex != nil {
			g.handleStep(g.gen.nextThrow(ex.val))
			return
		}
		g.delegated = rec
		g.delegateStep(completionNormal, _undefined)
	default:
		panic(g.val.runtime.NewTypeError("Runtime bug: unexpected result type in async generator: %v", rt))
	}
}

// yieldValue implements AsyncGeneratorYield (after the operand has been awaited by the compiled code).
func (g *asyncGeneratorObject) yieldValue(v Value) {
	// The state must remain 'executing' during completeStep(): resolving the request promise with an iterator
	// result object does a synchronous Get(then), and a user-defined getter may call next().
	g.completeStep(completionNormal, v, false)
	if len(g.queue) > 0 {
		g.resumeNext()
		return
	}
	g.state = asyncGenStateSuspendedYield
}

// completeStep settles the promise of the request at the head of the queue and removes it.
func (g *asyncGeneratorObject) completeStep(typ completionType, v Value, done bool) {
	req := g.queue[0]
	copy(g.queue, g.queue[1:])
	g.queue[len(g.queue)-1] = asyncGenRequest{}
	g.queue = g.queue[:len(g.queue)-1]
	if typ == completionThrow {
		req.pcap.reject(v)
	} else {
		req.pcap.resolve(g.val.runtime.createIterResultObject(v, done))
	}
}

// drainQueue settles all the remaining requests after the body has completed.
func (g *asyncGeneratorObject) drainQueue() {
	// The queue length is re-checked on every iteration because user code (then getters) may enqueue requests.
	for {
		if len(g.queue) == 0 {
			g.state = asyncGenStateCompleted
			g.gen.ctx = execCtx{}
			return
		}
		req := g.queue[0]
		switch req.typ {
		case completionReturn:
			g.awaitReturn()
			return
		case completionThrow:
			g.completeStep(completionThrow, req.value, true)
		default:
			g.completeStep(completionNormal, _undefined, true)
		}
	}
}

// awaitReturn implements AsyncGeneratorAwaitReturn for the return request at the head of the queue.
func (g *asyncGeneratorObject) awaitReturn() {
	g.val.runtime.awaitValue(g.queue[0].value, func(v Value) {
		g.completeStep(completionNormal, v, true)
		g.drainQueue()
	}, func(reason Value) {
		g.completeStep(completionThrow, reason, true)
		g.drainQueue()
	})
}
