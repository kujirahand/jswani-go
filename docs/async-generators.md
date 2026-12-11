# Async Generators and Async Iteration — Design (Issue #3)

## Context

jswani (a goja/sobek fork) supports sync generators, async functions and `for await...of`. It rejects `async function*` at compile time: `compiler_expr.go:1754` raises "Async generators are not supported yet". Test262 coverage is held back by two things in `jswani/tc39_test.go`: the `async-iteration` feature blacklist and about 40 skip-list entries. This document maps the existing code and describes how to add async generators in 3 staged PRs, reusing the generator suspend/resume core.

---

## 1. Current state map

### 1.1 Parser / AST — already done
- **AST flags:** `ast.FunctionLiteral` (`ast/node.go:164`) has `Async, Generator bool`. Arrow functions only have `Async`.
- **Declarations and expressions:** `parser/statement.go:245 parseFunction(declaration, async, start)` sets `Generator` when it sees `*` after `function`.
  - So `async function* f(){}` already parses with both flags set, as a declaration, an expression, or `export default`.
  - The `allowAwait`/`allowYield` scope flags are set correctly.
- **Object literals:** `parser/expression.go:482-506` handles `async *m(){}` (it sets `generator = true`).
- **Classes:** `parser/statement.go:398-459` handles `async *m`, `static async *m` and `async *#m`.
  - `parseMethodDefinition(..., generator, async)` builds the FunctionLiteral with both flags.
- **`for await`:** parsing (`parser/statement.go:699`) is gated on `scope.inAsync`.
  - `parseFunctionBlock(async, ...)` sets that flag for async generators too.
  - Parser tests are in `parser/for_await_test.go`.

**Conclusion: no parser or AST changes are needed.** Everything fails in the compiler.

### 1.2 Compiler
- **The blocking check:** `compileFunctionLiteral` (`compiler_expr.go:1748`) throws a SyntaxError when `v.Async && v.Generator`. Every path goes through it:
  - declarations (`compiler.go:1335-1356`, `1534`)
  - expressions (`compiler_expr.go:250`)
  - class methods (`compiler_expr.go:1994`, followed by `lit.typ = funcMethod`)
  - object literal methods

  This is why the class/elements `*-async-generator-*` tests are skipped.
- **`compiledFunctionLiteral`** (`compiler_expr.go:116`) has `typ funcType` and `isAsync, isGenerator`.
  - When `isGenerator` is set, `compile()` emits `yieldEmpty` after parameter and function setup (`compiler_expr.go:1541`).
  - That marker is the "suspended at start" point.
- **Creating the function object:** `emitGetter` (`compiler_expr.go:1712`) picks the opcode: `newAsyncFunc`, `newAsyncMethod`, `newAsyncArrowFunc`, `newGeneratorFunc`, `newGeneratorMethod`, `newFunc` or `newMethod`.
- **`yield` and `await`:**
  - `yield` (`compiler_expr.go:3637`) emits `yield`, `yieldRes`, `yieldDelegate` or `yieldDelegateRes`. The `*Res` variants are used when the expression's result is used.
  - `await` (`:3629`) emits `await`.
- **`return`:** `compileReturnStatement` (`compiler_stmt.go:778`) evaluates the argument, closes loop iterators (`emitIterClose(b.async)`), runs `leaveTry` for enclosing try blocks, then emits `ret`. It never awaits.
- **`for await`:** `compiler_stmt.go:412 compileLabeledForInOfStatement(..., async, ...)` emits:
  - `iterateAsyncP`
  - `asyncIterNext`, which calls `next` and pushes `await`
  - `asyncIterStep(jmp)`
  - on exit, `asyncIterClose(jmp)` + `checkObjectP` (`emitIterClose`, `compiler_stmt.go:516`)

  It only depends on the `await` marker, so **it works unchanged inside an async generator body**.

### 1.3 VM suspend/resume (shared by generators and async functions)
- **`yieldMarker`** (`func.go:22`) is both an instruction and a Value.
  - Its `resultType` is one of `resultNormal`, `resultYield`, `resultYieldRes`, `resultYieldDelegate`, `resultYieldDelegateRes` or `resultAwait`.
  - `(*yieldMarker).exec` (`vm.go:6355`) sets `vm.pc = -vm.pc`, which stops the run loop, and pushes itself.
- **`generator`** (`func.go:752`) holds `ctx execCtx`, `vm`, `returning Value` and saved stack lengths.
  - `enter()` / `step()` (`func.go:808`) run until the VM halts. If the top of the stack is a `yieldMarker`, `step()` pops the operand, calls `vm.suspend(&g.ctx, ...)` and returns `(value, resultType, ex)`.
  - `next(v)` / `nextThrow(v)` (`func.go:906-928`) call `enterNext()`, which does `vm.resume(&g.ctx)`. Then they push `v` or call `vm.handleThrow(v)`, and call `step()`.
  - **Return injection:** set `g.returning`, then `enterNextFinallyFrame()` (`func.go:772`) jumps into the innermost `finally` and runs it. `step()` has a separate "returning" loop. That loop handles finally blocks that yield or await again, and finishes with `(returning, resultNormal)`.
- **`generatorObject`** (`func.go:157`) holds `gen`, `delegated *iteratorRecord` and `state generatorState`.
  - States: `genStateSuspendedStart`, `Executing`, `SuspendedYield`, `SuspendedYieldRes`, `Completed`.
  - `init()` runs the prologue up to `yieldEmpty`, so parameter errors throw synchronously.
  - `next`, `throw` and `_return` (`func.go:1091-1196`) handle `yield*` **in Go** through `g.delegated`. The delegation loop is not compiled to bytecode.
  - The tail of `_return`, from `g.gen.returning = v` on, is the return-injection procedure.
- **Function objects:**
  - Types: `generatorFuncObject` and `generatorMethodFuncObject` (`func.go:78-105`).
  - Call paths: `generatorCall` / `generatorVmCall` (`func.go:1198`).
  - Constructors are in `runtime.go:591, 635`; opcodes are in `vm.go:4219, 4263`.

### 1.4 Async functions
- **Types:** `asyncFuncObject`, `asyncMethodFuncObject` and `asyncArrowFuncObject`. Their `asyncCall`/`asyncVmCall` create an `asyncRunner` (`func.go:693`) that holds a `generator` and a `promiseCapability`.
- **Running:** `asyncRunner.start` runs synchronously until the first `await` marker.
  - `step(res, done, ex)` resolves or rejects `promiseCap` when the function completes.
  - On `resultAwait`, it calls `r.promiseResolve(%Promise%, res)` and then `addReactions` with `jobCallback{callback: ar.onFulfilled/onRejected}`.
  - That creates no derived promise, like the spec's PerformPromiseThen with an undefined capability.
  - `onFulfilled` calls `gen.next(arg)`; `onRejected` calls `gen.nextThrow(reason)`.
- **Async stack traces:** fed by `vm.curAsyncRunner` and `promiseReaction.asyncRunner` (`vm.go:804 captureAsyncStack`).
- **Job queue:** `Runtime.jobQueue []func()` (`runtime.go:216`), filled by `enqueuePromiseJob` (`builtin_promise.go:190`).
  - `Runtime.leave()` (`runtime.go:3089`) drains it when the outermost call returns.
  - `addReactions` also calls `asyncContextTracker.Grab()`.
- **Known gap:** `asyncRunner.step` does not guard `promiseResolve`. If an awaited promise has a `constructor` getter that throws, the error escapes the job instead of being thrown into the function. The new code must handle this; see the shared helper in §2.3.

### 1.5 Async iteration helpers
- **`SymAsyncIterator`** exists (`builtin_symbol.go:6`). There is **no `%AsyncIteratorPrototype%`**: nothing defines `[Symbol.asyncIterator]() { return this }`.
- **`Runtime.getAsyncIterator(obj)`** (`runtime.go:2914`) uses `@@asyncIterator`, or falls back to `createAsyncFromSyncIterator` (`runtime.go:2923`). The fallback wrapper is minimal:
  - The wrapper object only has `return()`, which takes no value.
  - `next` lives only in the record and ignores its argument.
  - There is no `throw`.

  That is enough for `for await`, but **not enough for `yield*`**, which passes values and calls `throw`.
- **`Array.fromAsync`** (`builtin_array.go:1571`, `fromAsyncState`):
  - It gets `@@asyncIterator` via `getV` and falls back to `createAsyncFromSyncIterator`.
  - It steps with its own Go-level helper, `fromAsyncState.await`, which uses `promiseResolve` + `performPromiseThen`.
  - It will consume async generators unchanged once they exist.

### 1.6 Test262 gating (`jswani/tc39_test.go`)
- **Feature blacklist:** `featuresBlackList` contains `"async-iteration"` (line 175). `featuresBlackListExceptions` (line 205) re-enables `test/language/statements/for-await-of/`.
- **`skip(...)` prefixes** (lines 238-288):
  - `"test/built-ins/Async"`. This prefix also covers AsyncFunction, AsyncGeneratorFunction, AsyncGeneratorPrototype, AsyncIteratorPrototype and AsyncFromSyncIteratorPrototype, because those tests need `harness/hidden-constructors.js`, which evaluates `async function*(){}`.
  - 22 class/elements `*-rs-static-async-generator-` prefixes
  - `eval-code/direct/async-gen-`
  - `module-code/export-default-asyncgenerator-declaration-binding.js`
  - `for-await-of/async-gen-`
  - `for-await-of/async-func-dstr-{const,let,var}-async-`
  - `for-await-of/let-{block,identifier}-with-newline.js`
- **`skipList` entries** (lines 59-92, under the comment "async generator"):
  - about 30 class/elements privatename files
  - `switch/scope-lex-async-generator.js`
  - `private-async-generator-method-name.js`
  - `expressions/async-generator/name.js`
  - `optional-chaining/member-expression.js`

---

## 2. Design

### 2.1 Compiler (`compiler_expr.go`, `compiler_stmt.go`, `compiler.go`)
1. Remove the SyntaxError in `compileFunctionLiteral`.
2. Track async-generator scope:
   - Add `asyncGenerator bool` to the compiler `scope` struct (`compiler.go:~316`).
   - Set it in `compiledFunctionLiteral.compile()` next to `s.funcType = e.typ` (`compiler_expr.go:1339`): `s.asyncGenerator = e.isAsync && e.isGenerator`.
   - Add a helper, `c.inAsyncGenerator()`, that checks `nearestFunction().asyncGenerator`.
3. In `emitGetter`, pick the new opcodes:
   - for `funcRegular`, emit `newAsyncGeneratorFunc` when `isAsync && isGenerator`
   - for `funcMethod`/`funcClsInit`, emit `newAsyncGeneratorMethod`
   - arrows cannot be generators
4. In `compiledYieldExpression.emitGetter`, for a plain (non-delegate) `yield` inside an async generator, emit `await` after the operand and before `yield`/`yieldRes`. The spec's Yield does `AsyncGeneratorYield(? Await(value))`. Do **not** emit it for `yield*`; delegation does its own awaits in Go.
5. In `compileReturnStatement`, if `c.inAsyncGenerator()` and there is an argument, emit `await` right after the argument. It goes before the `leaveTry`/iterator-close loop, because spec 14.10.1 says `return expr` awaits in async generators. A bare `return;` and the implicit `loadUndef, ret` are not awaited.
6. `yieldEmpty` stays as is (`isGenerator` is true). So parameter errors throw synchronously from the call, as the spec requires for async generators. This differs from async functions.

### 2.2 Function objects, opcodes and intrinsics
**`func.go`** — add `asyncGeneratorFuncObject{baseJsFuncObject}` and `asyncGeneratorMethodFuncObject{methodFuncObject}`.
- Mirror `generatorFuncObject`: `vmCall`, `Call`, `assertCallable`, `export`, and `assertConstructor()` returning nil.
- Add `(*baseJsFuncObject).asyncGeneratorCall(vmCall, nArgs)`. It builds an `asyncGeneratorObject`, calls `init`, and sets the prototype to `getPrototypeFromCtor(f.val, nil, r.getAsyncGeneratorPrototype())`.

**`runtime.go`**
- Add `newAsyncGeneratorFunc` / `newAsyncGeneratorMethod`, copied from `newGeneratorFunc/Method`.
  - Set `prototype = getAsyncGeneratorFunctionPrototype()`.
  - Set the own `"prototype"` property to `newBaseObject(getAsyncGeneratorPrototype())` (writable, not enumerable, not configurable).
- Add `global` fields: `AsyncGeneratorFunction`, `AsyncGeneratorFunctionPrototype`, `AsyncGeneratorPrototype`, `AsyncIteratorPrototype`.
- Add class constants `classAsyncGenerator` and `classAsyncGeneratorFunction` next to `classGenerator`.

**`vm.go`** — add opcodes `newAsyncGeneratorFunc{newFunc}` and `newAsyncGeneratorMethod{newMethod}`, copied from `newGeneratorFunc` (`vm.go:4219`) and `newGeneratorMethod` (`vm.go:4263`).

**New `builtin_asyncgenerator.go`** — follow the lazy-getter pattern in `builtin_function.go:300-410`:
- **`getAsyncIteratorPrototype()`:** prototype is `%Object.prototype%`. It has `[Symbol.asyncIterator]`, named `"[Symbol.asyncIterator]"`, which returns `this`.
- **`getAsyncGeneratorPrototype()`:** prototype is `%AsyncIteratorPrototype%`.
  - `constructor` points to `%AsyncGeneratorFunction.prototype%` (not writable, configurable).
  - `next`/`return`/`throw` have length 1.
  - `@@toStringTag` is `"AsyncGenerator"`.
- **`getAsyncGeneratorFunctionPrototype()`:** prototype is `%Function.prototype%`.
  - `constructor` and `prototype` are not writable and are configurable.
  - `@@toStringTag` is `"AsyncGeneratorFunction"`.
- **`getAsyncGeneratorFunction()`:** `newNativeFuncConstructObj(..., r.builtin_asyncGeneratorFunction, "AsyncGeneratorFunction", ..., 1)`.
  - Its prototype must be `%Function%`; check how GeneratorFunction does this.
  - `builtin_asyncGeneratorFunction` calls `functionCtor(args, proto, true, true)`, which already generates the string `(async function* anonymous(`.
  - It is not a global binding.
- **`builtin_asyncgenproto_{next,return,throw}`:** create a promise capability first. If the receiver is not an `*asyncGeneratorObject`, **reject** the capability with a TypeError and return the promise. They must never throw (the spec's AsyncGeneratorValidate plus IfAbruptRejectPromise).

### 2.3 The async generator object (new `asyncgen.go`)
```go
type asyncGenState uint8
const (
    asyncGenStateSuspendedStart asyncGenState = iota
    asyncGenStateSuspendedYield
    asyncGenStateExecuting      // also while blocked on an internal await
    asyncGenStateDrainingQueue  // spec "draining-queue"
    asyncGenStateCompleted
)
type completionType uint8 // completionNormal, completionThrow, completionReturn
type asyncGenRequest struct { typ completionType; value Value; pcap *promiseCapability }
type asyncGeneratorObject struct {
    baseObject
    gen        generator
    state      asyncGenState
    wantsValue bool              // suspended at yieldRes / yieldDelegateRes
    queue      []asyncGenRequest // head = queue[0]; it stays queued until completeStep
    delegated  *iteratorRecord   // async iterator for an active yield*
}
```

**Shared refactors in `func.go`** (sync generator behaviour must stay identical):
- **`generator.start(vmCall, nArgs) *Exception`:** extracted from `generatorObject.init`.
- **`generator.resumeReturn(v) (Value, resultType, *Exception)`:** extracted from the tail of `generatorObject._return`.
  - It sets `returning`, calls `enterNext` and `enterNextFinallyFrame`, then either finishes immediately with `(v, resultNormal, nil)` or calls `step()`.
  - `_return` calls it and passes the result through `g.step`.
- **`Runtime.awaitValue(v, onF, onR func(Value))`:**
  - It calls `promiseResolve` inside `vm.try`. If that throws, it calls `onR(ex.val)` synchronously, which matches `? Await` throwing in place.
  - Otherwise it calls `addReactions` with `jobCallback` handlers, which gives the same tick count as `asyncRunner.step`.
  - Optionally switch `asyncRunner.step` to it, which fixes the gap in §1.4.

**Entry points** (spec 27.6.3):
- **`next(v)`:** if completed, resolve `{undefined, true}` and return. Otherwise enqueue; if the state is suspendedStart or suspendedYield, call `resumeNext()`.
- **`return(v)`:** enqueue.
  - If suspendedStart or completed: set `state = drainingQueue` and call `awaitReturn()`.
  - Else if suspendedYield: call `resumeNext()`.
- **`throw(v)`:** if suspendedStart, set `state = completed`. If completed, reject with `v` and return. Otherwise enqueue; if suspendedYield, call `resumeNext()`.
- **The reentrancy rule:** in `executing` or `drainingQueue`, these methods only enqueue. The VM is never re-entered for a generator that is already running.

**`resumeNext()`** (the spec's AsyncGeneratorResume plus AsyncGeneratorUnwrapYieldResumption) takes `queue[0]` and sets `state = executing`:
- **normal:** if `delegated`, call `delegateStep(normal, v)`. Else `handleStep(gen.next(v if wantsValue else nil))`.
- **throw:** if `delegated`, call `delegateStep(throw, v)`. Else `handleStep(gen.nextThrow(v))`.
- **return:** at suspendedStart it never gets here; that case goes to `awaitReturn`. At a yield, first `awaitValue(v)`:
  - on fulfil: if `delegated`, `delegateStep(return, awaited)`; else `handleStep(gen.resumeReturn(awaited))`
  - on reject: if `delegated`, `delegateStep(throw, reason)`, because the throw goes to the inner iterator; else `handleStep(gen.nextThrow(reason))`

**`handleStep(res, rt, ex)`:**
- **`ex != nil`:** set `delegated = nil` and `state = drainingQueue`, call `completeStep(throw, ex.val, true)`, then `drainQueue()`.
- **`resultNormal`:** set `state = drainingQueue`, call `completeStep(normal, res, true)`, then `drainQueue()`. The value was already awaited by the compiled `return` or by `resumeReturn`.
- **`resultAwait`:** `awaitValue(res, v → handleStep(gen.next(v)), r → handleStep(gen.nextThrow(r)))`. The state stays `executing`.
- **`resultYield` / `resultYieldRes`:** set `wantsValue`, then call `yieldValue(res)`.
- **`resultYieldDelegate` / `resultYieldDelegateRes`:** set `wantsValue`.
  - Inside a try, set `delegated = r.getAsyncIterator(res)`. If that throws, call `handleStep(gen.nextThrow(err))`.
  - Otherwise call `delegateStep(normal, _undefined)`.

**`yieldValue(v)`** (the spec's AsyncGeneratorYield):
- Call `completeStep(normal, v, false)` while the state is still `executing`.
- Afterwards, if the queue is not empty, call `resumeNext()` and continue without suspending. Otherwise set `state = suspendedYield`.
- **Set the state only after the queue check.** Resolving with an iteration result object does a synchronous `Get(then)`, and a user `Object.prototype.then` getter may call `next()`. That call must see `executing` and only enqueue.

**`completeStep(typ, v, done)`:** pop `queue[0]`. For a throw, call `pcap.reject(v)`; otherwise `pcap.resolve(createIterResultObject(v, done))`.

**`drainQueue()`** loops and re-checks the queue length each time, because user `then` getters can enqueue:
- empty: set `state = completed`, release `gen.ctx`, and return
- return request: call `awaitReturn()` and return
- throw request: `completeStep(throw, v)`
- normal request: `completeStep(normal, undefined, true)`

**`awaitReturn()`:** calls `awaitValue(queue[0].value)`.
- On fulfil: `completeStep(normal, v, true)`. On reject: `completeStep(throw, r)`. Both then call `drainQueue()`.
- It is also used for `return()` on a generator that is suspendedStart or completed; the body never runs.

**Recursion depth is bounded.** Every path back into the body awaits at least once before it can yield again: plain yields, delegate steps, and the return unwrap. So the `yieldValue → resumeNext → handleStep` chain is cut at microtask boundaries.

**Async stack traces:** leave `promiseReaction.asyncRunner` nil in v1.

### 2.4 `yield*` (in Go, like `generatorObject.delegated`)
**`delegateStep(typ, v)`** runs while `state = executing` (spec 14.4.14, async case). First it calls the inner iterator:
- **normal:** `inner := next(v)`.
- **throw:** call `throw` if the inner iterator has one. Otherwise:
  1. Set `delegated = nil`.
  2. Close the inner iterator: call `return()`, await its result, and require an object. An error from this step is what gets thrown.
  3. Otherwise throw a TypeError into the generator.
- **return:**
  - If the inner iterator has no `return` method: set `delegated = nil`, **await `v` a second time** (spec step 7.c.iii.2), then call `resumeReturn`.
  - Otherwise `inner := return(v)`.
- **Synchronous throws** from any of these calls clear `delegated` and go to `handleStep(gen.nextThrow(err))`.

**Then `awaitValue(inner)`:**
- **On reject:** clear `delegated` and call `gen.nextThrow(r)`.
- **On fulfil:** the result must be an object, otherwise throw a TypeError into the generator. Read `done`; errors from its getter are also thrown into the generator.
  - **If done:** clear `delegated`. For normal or throw, resume with `gen.next(value if wantsValue else nil)`. For return, call `gen.resumeReturn(value)`.
  - **If not done:** call `yieldValue(IteratorValue(inner))`. **Do not await the value again.** The spec's `yield*` calls AsyncGeneratorYield directly. The next request goes back through `resumeNext` to `delegateStep`.

**AsyncFromSyncIterator upgrade** (`runtime.go:2923`), needed for `yield*` over a sync iterable:
- **`next(v)`** forwards `v` when one is given.
- **`return(v)`** resolves `{value: v, done: true}` when the sync iterator has no `return`.
- **New `throw(v)`** forwards to the sync `throw`. If that is missing, it closes the sync iterator and rejects with a TypeError (current spec).
- **Expose all three methods.** Every async-from-sync object must have `next`, `return` and `throw`.
  - Best option: a shared `%AsyncFromSyncIteratorPrototype%` with an `asyncFromSyncIterObject{baseObject; sync *iteratorRecord}` type.
  - Keep the record's `next` fast path for `for await`.

### 2.5 Reuse summary
- **Reused unchanged:**
  - the parser
  - `yieldMarker`
  - `generator.step`, `next`, `nextThrow` and `enterNextFinallyFrame`
  - the `for await` opcodes and `getAsyncIterator`
  - the promise helpers (`promiseResolve`, `addReactions`, `newPromiseCapability`)
  - `functionCtor`, the `yieldEmpty` prologue and `getPrototypeFromCtor`
- **Extracted for sharing:** `generator.start`, `generator.resumeReturn`, `Runtime.awaitValue`.
- **New:**
  - the function object types and opcodes
  - four intrinsics
  - `asyncGeneratorObject` with its queue state machine
  - async delegation in Go
  - the completed AsyncFromSyncIterator
  - two compiler changes (the extra `await` on `yield` and on `return expr`)

---

## 3. Risks and hard parts
1. **Return injection does not match the spec's return completion.** The VM cannot express "resume with a return completion" as a value; it uses `generator.returning` plus `enterNextFinallyFrame`.
   - So the await on the return value must happen in Go **before** injection.
   - A rejected await must become a throw injection, or a throw to the inner iterator when `yield*` is active.
   - The branches to get right are the return case in `resumeNext` and the return case in `delegateStep`.
2. **Finally blocks that await or yield during return.** `step()`'s returning loop treats any `yieldMarker` as a suspension and keeps `g.returning` set.
   - `resultAwait` inside that loop is new; sync generators never produce it.
   - Test `try { yield 1 } finally { await p; yield 2 }` followed by `return(9)`. Expected: `{2, false}`, then `{9, true}`.
   - Also test a `return` statement inside such a finally overriding the value.
3. **Microtask tick counts.** Test262 has many ordering tests: `yield-star-async-*`, `return-await-*`, `yield-promise-reject-next-*`, and the AsyncFromSyncIterator tick tests. The rules:
   - Never use `.then`. Use `addReactions` with no derived promise.
   - Await exactly where the spec does:
     - the yield operand
     - `return expr`
     - the return-resumption unwrap
     - the second await when the inner iterator has no `return`
     - `awaitReturn`
   - Never await the inner iterator's `value` in `yield*`.
   - Check expectations against the pinned test262 revision, because the spec changed in 2022-2024.
4. **Reentrancy.** These calls to `next()` must only enqueue:
   - from inside the body (state `executing`)
   - from a `then` getter during `completeStep` (state `executing` or `drainingQueue`)
   - from a job while the generator is blocked on an await

   Never set `suspendedYield` before the queue check.
5. **Interaction with `asyncRunner`.** An async generator body can call async functions and vice versa. Both share one `vm`, and nested `enterNext`/`leaveNext` pairs already work for sync generators.
   - Don't touch `vm.curAsyncRunner` from async generators.
   - Handle VM interrupts the same way `asyncRunner` does.
6. **The `test/built-ins/Async` skip prefix also hides AsyncFunction tests.** Narrow it step by step rather than deleting it, and expect some unrelated AsyncFunction failures. One likely source: `newAsyncMethod` (`runtime.go:645`) does not set `%AsyncFunction.prototype%` as the prototype.
7. **Abrupt completion while suspended at start.** `throw()` completes the generator without running the body; `return()` goes through `awaitReturn`. Both must drop `gen.ctx`, as `generatorObject._return` does.

---

## 4. Staged PR plan

### PR 1: Core async generators (no `yield*`)
- **Code:**
  - the compiler changes (§2.1)
  - function objects, opcodes and intrinsics (§2.2)
  - `asyncgen.go` with the shared refactors (§2.3)
  - in async generators, `yield*` raises a compile-time SyntaxError "yield* in async generators is not supported yet" until PR 2
- **`featuresBlackListExceptions["async-iteration"]`:** add these prefixes:
  - `language/{statements,expressions}/async-generator/`
  - `language/{expressions,statements}/class/async-gen-method*`
  - `language/expressions/object/method-definition/async-gen-`
  - `built-ins/AsyncGeneratorPrototype/`, `built-ins/AsyncGeneratorFunction/`, `built-ins/AsyncIteratorPrototype/`
  - `language/{statements,expressions}/class/elements/`
  - `language/eval-code/direct/`

  Add temporary `.../yield-star-` skip prefixes in those directories.
- **Remove from `skip(...)`:**
  - the 22 `*-rs-static-async-generator-` prefixes
  - `eval-code/direct/async-gen-`
  - `export-default-asyncgenerator-declaration-binding.js`
  - `for-await-of/async-gen-` and `for-await-of/async-func-dstr-*-async-`

  Check the two `let-*-with-newline.js` files individually; they may be a parser issue.
- **Narrow the broad skip:** replace `"test/built-ins/Async"` with `"test/built-ins/AsyncFromSyncIteratorPrototype/"`, plus whatever AsyncFunction files still fail.
- **Remove from `skipList`:**
  - the privatename async-generator files
  - `scope-lex-async-generator.js`
  - `private-async-generator-method-name.js`
  - `expressions/async-generator/name.js`

  Re-check `optional-chaining/member-expression.js`.
- **Docs:** per AGENTS.md, add `docs/async-generators.md` and `docs/async-generators-ja.md`. Add `asyncgen.go` and `builtin_asyncgenerator.go` to the AGENTS.md file map.

### PR 2: `yield*` and AsyncFromSyncIterator
- **Code:**
  - the delegation in §2.4
  - remove the PR 1 SyntaxError
  - complete AsyncFromSyncIterator (`next(v)`, `return(v)`, `throw`), ideally as a shared `%AsyncFromSyncIteratorPrototype%`
- **tc39:** drop the `yield-star-` skips and the `test/built-ins/AsyncFromSyncIteratorPrototype/` skip.

### PR 3: Lift the feature flag
- **Remove the flag:** delete `"async-iteration"` from `featuresBlackList` and its exceptions entry.
- **Run the full suite.** This enables the `Array/fromAsync` cases that use async generators, the `Symbol.asyncIterator` tests, and the destructuring and `for await` variants.
- **Triage:** fix stragglers. Skip genuinely unrelated failures with a comment.
- **Optional:** switch `asyncRunner.step` to `awaitValue`; add async stack frames for async generators.
- **Docs:** update the README.md / README-ja.md feature lists and the docs pair.

---

## 5. Test plan (new `jswani/tests/asyncgen_test.go`)
Run scripts with `RunScript`, which drains the job queue in `leave()`, as in `for_await_test.go` and `compiler_test.go:247`. Record ordering with a `log` array.

**PR 1**
- **Prototype chain:**
  - `getPrototypeOf(async function*(){})` is `AGF.prototype`.
  - `AGF.prototype.prototype` is `%AsyncGeneratorPrototype%`, whose prototype is `%AsyncIteratorPrototype%`.
  - `[Symbol.asyncIterator]()` returns `this`.
  - Property descriptors and toStringTags are correct.
  - `new AGF("a", "yield a")` works.
  - `new (async function*(){})` throws a TypeError.
  - Functions and methods have an own `prototype` property.
- **Consumers:** `for await` and `Array.fromAsync(g())`.
- **Queueing:** `[g.next(), g.next(), g.next()]` settle in order. `next()` after completion gives `{undefined, true}`.
- **Awaits on yield and return:**
  - `yield Promise.resolve(1)` gives 1.
  - `yield Promise.reject(e)` can be caught inside the generator.
  - `return Promise.resolve(5)` gives `{5, true}`.
- **`return()`:**
  - At start, a promise value is awaited and the body does not run.
  - At a yield inside try/finally, the finally runs.
  - A finally that yields gives `{2, false}`, then `{9, true}`.
  - A finally that awaits works.
  - `return(Promise.reject(e))` throws into the generator.
- **`throw()`:** at start, it rejects and the generator reports done afterwards. At a yield inside try/catch, it is caught.
- **Reentrancy:** the generator calls its own `next()`. A getter on `Object.prototype.then` calls `next()` during resolution.
- **Synchronous errors:** a default parameter that throws makes the call throw synchronously. `AsyncGenerator.prototype.next.call({})` returns a rejected promise.
- **Syntax forms:** `static async *m`, `async *#m`, `async *[k](){}`, and `export default async function*` (module test).
- **Ordering snapshot:** interleave with `Promise.resolve().then` chains and compare against logs derived from the spec, using Node as a reference.

**PR 2**
- **Sources:** `yield*` over an async generator, a custom async iterator, an array, and an array of promises (whose values are awaited).
- **Forwarding:**
  - `next(v)` and `throw(e)` reach the inner iterator.
  - An inner iterator with no `throw` gets `return()` called, then a TypeError.
  - `return(v)` reaches the inner iterator.
  - An inner iterator with no `return` completes with `{v, true}`.
- **Errors:** an inner `next` that returns a non-object throws a TypeError inside the generator.
- **Values:** the `yield*` expression's value equals the inner iterator's return value. Nested `yield*` works.
- **Ordering:** tick-order tests for `yield*` next and return.

**PR 3**
- The full `go test ./jswani -run TestTC39` run with no new failures, and the existing `for await` suite still passing.
- `go test ./...` and `staticcheck`.

## Verification (each PR)
Run, in order:
1. `go test ./jswani -run 'AsyncGen|ForAwait|Generator|Async'`
2. `go test ./jswani -run TestTC39`, with the test262 checkout configured in the justfile
3. `go test ./...`
