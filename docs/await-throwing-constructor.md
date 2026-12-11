# Fix: await of a promise with a throwing `constructor` getter (Issue #10)

[日本語版はこちら](await-throwing-constructor-ja.md)

## Bug

Awaiting a promise whose `constructor` property is a throwing getter
crashed the whole script instead of rejecting the async function:

```js
var p = Promise.resolve(42);
Object.defineProperty(p, 'constructor', { get: function() { throw new Error('boom'); } });
async function f() { var v = await p; return v; }
f().then(function(v){ console.log('fulfilled', v); }, function(e){ console.log('rejected:', e.message); });
console.log('end of script');
```

- Node.js: prints `end of script`, then `rejected: boom`.
- jswani (before the fix): the error escaped and terminated the script
  (`Error: boom`, exit 1); the rejection handler never ran, and a
  `try/catch` around the `await` could not catch it either.

## Cause

`PromiseResolve` reads the promise's `constructor`. `asyncRunner.step`
in `jswani/func.go` called `Runtime.promiseResolve` with no guard, so
that read's exception propagated as a Go panic out of the job.
Async generators were not affected: `Runtime.awaitValue` already
guarded the same call.

## Fix

- Added `Runtime.tryPromiseResolve` in `jswani/asyncgen.go`: it runs
  `promiseResolve(%Promise%, v)` inside `vm.try` and returns the
  exception instead of propagating it. `awaitValue` now uses it
  (behaviour unchanged).
- `asyncRunner.step` uses it and, on error, calls `ar.onRejected`
  synchronously. That throws the error into the async function at the
  `await` point, so an enclosing `try/catch` catches it and otherwise
  the function's promise rejects. The reactions keep their
  `asyncRunner: ar` field, which async stack capture relies on.
- The same unguarded Await pattern in `Array.fromAsync`
  (`fromAsyncState.await` in `jswani/builtin_array.go`) now uses it
  too, routing the error to its `onRejected` callback under
  `pcap.try` (the same protection as the asynchronous rejection
  path). For a mapped value this is `closeAndReject`, so the source
  iterator is closed, as in Node.js; previously that case rejected
  without closing. An error thrown by the iterator's `return()`
  during that close still does not replace the original reason.

## Tests

New file `jswani/tests/await_constructor_test.go`:

- The issue reproduction (rejects, script continues).
- `try/catch` inside the async function catches it, including after a
  preceding `await`.
- Async arrow functions and async methods reject the same way.
- `Array.fromAsync`: a throwing-constructor element rejects, and a
  map function returning one closes the source iterator.

Mutation checks: removing the guard in `asyncRunner.step` fails the
first four tests; removing it in `fromAsyncState.await` fails the
iterator-closing test.
