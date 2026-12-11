# Fix: prototype of async methods and of the AsyncFunction / GeneratorFunction constructors (Issue #11)

[日本語版はこちら](async-method-prototype-ja.md)

## Bug

- The `[[Prototype]]` of an async method (object literal, class instance,
  class static, computed name) was not `%AsyncFunction.prototype%`:

  ```js
  Object.getPrototypeOf(({ async om(){} }).om) === Object.getPrototypeOf(async function(){})
  // Node.js: true, jswani (before the fix): false
  ```

- The `[[Prototype]]` of the `AsyncFunction` and `GeneratorFunction`
  constructors was not `%Function%`. (`AsyncGeneratorFunction` was already
  correct.)

## Fix

1. `Runtime.newAsyncMethod` in `jswani/runtime.go` now sets
   `f.prototype = r.getAsyncFunctionPrototype()`, like `newAsyncFunc`.
2. `createAsyncFunction` in `jswani/builtin_function.go` sets
   `o.prototype = r.getFunction()`.
3. `createGeneratorFunction` in `jswani/builtin_function.go` sets
   `o.prototype = r.getFunction()`, like `createAsyncGeneratorFunction`.

Test262 `test/built-ins/AsyncFunction/AsyncFunction-is-subclass.js` was
removed from the skip list in `jswani/tc39_test.go`.

## Tests

New file `jswani/tests/async_method_proto_test.go`:

- Object literal, class instance, class static and computed-name async
  methods have `%AsyncFunction.prototype%` as their prototype.
- Async methods are `instanceof Function`.
- Regression guards: async function declarations and async arrows,
  bound async methods, and functions created through the
  `AsyncFunction` constructor.
- `Object.getPrototypeOf` of the `AsyncFunction`, `GeneratorFunction` and
  `AsyncGeneratorFunction` constructors is `Function`.
