[日本語版はこちら](arrow-arguments-203-ja.md)

# Arrow functions could not see the enclosing function's `arguments` (Issue #203)

## Problem

An arrow function has no own `arguments` binding: the name resolves to
the arguments object of the nearest enclosing non-arrow function. In
jswani this was shape-dependent and broken in three ways (measured with
asagao-browser's pinned pseudo-version, and reproduced on main):

1. `function outer() { const f = () => typeof arguments; return f(); }`
   panicked at runtime: `index out of range [7] with length 6`, raised in
   `loadStack1.exec` and re-panicked through `vm.handleThrow`.
2. In asagao-browser's WPT dom/nodes run,
   `MutationObserver-callback-arguments.html` saw `arguments` as
   undefined inside an arrow used as a testharness step callback.
3. Doubly nested arrows saw their own (empty) arguments object:
   `function outer() { const g = () => () => arguments.length; return g()(); }`
   returned 0 for `outer(1, 2, 3)` instead of 3.

Shapes with two or more references (e.g. `arguments[0] + arguments[1]`),
or with `.apply()` / `.call()` in some layouts, happened to work.

## Root cause

`scope.lookupName` (compiler.go) resolves `arguments` lazily: when the
walk reaches a non-arrow function scope that has no `arguments` binding
yet, it sets `argsNeeded` and creates the binding on the spot. Ordinary
variables are different: their bindings are created up front, before the
function body is compiled, so a lookup from a nested function finds them
in `boundNames` and the lookup moves them to the stash
(`binding.moveToStash()`) because the reference crosses a function
boundary.

The lazy `arguments` branch skipped that step. If the first (and only)
reference to `arguments` came from inside an arrow, the binding stayed
on the stack. When the enclosing function was finalised, `argsNeeded`
had moved the parameters to the stash (`moveArgsToStash`), so
`finaliseVarAlloc` rewrote the arrow's access point to `loadStack1` —
a load relative to the *current* frame base. Executed inside the arrow's
own frame, that reads whatever (or nothing) sits at that offset in the
wrong frame: garbage, undefined, or an out-of-range panic.

A second reference accidentally fixed it: by then the binding existed in
`boundNames`, so the normal lookup path moved it to the stash and every
access point (including the first) became `loadStash`. That is why the
bug depended on the shape of the code.

Compiled-code dumps for `() => typeof arguments` (broken) versus
`() => arguments[0] + arguments[1]` (working) show exactly this: the
former initialised the arguments object with `initStack1P` and read it
with `loadStack1` inside the arrow; the latter used `initStashP` /
`loadStash`.

## Fix

In the lazy branch of `lookupName`, mirror the `boundNames` path: if the
reference crosses a function boundary (`toStash`), move the freshly
created `arguments` binding to the stash.

```go
curScope.argsNeeded = true
binding, _ = curScope.bindName(name)
if toStash && !binding.inStash {
    binding.moveToStash()
}
return
```

References from within the same function keep `toStash == false`, so
plain functions keep the existing stack-based fast path; only
cross-function references pay for the stash, exactly like ordinary
captured variables. The finalisation code in
`compiledFunctionLiteral.compile` already handles an in-stash
`arguments` binding (it emits `createArgs*` plus an `initStashP`), as
the previously working shapes demonstrate.

## Tests

- `jswani/tests/arrow_arguments_test.go`: the three reported shapes
  plus boundary cases — single/triple nesting, `.call` / `.apply`,
  identity with the enclosing arguments object, methods and class
  methods, a normal function nested inside an arrow (keeps its own
  arguments), an arrow nested under a normal function under an arrow,
  a parameter named `arguments` (shadows), a closure called after the
  outer function returned, element access, a default-parameter arrow,
  async and generator enclosing functions, block scopes, and the WPT
  callback shape. All failed (panic or wrong value) before the fix in
  the affected shapes and pass after it.
- Full `go test ./...` passes.
- Test262, compared against pristine `main` (a8506ad): identical pass
  and fail sets in language/arguments-object (263 subtests),
  language/expressions/arrow-function (403),
  language/expressions/async-arrow-function (60),
  language/expressions/async-function (93),
  language/expressions/call (85), language/expressions/class (4037),
  language/expressions/function (760),
  language/expressions/generators (289), language/expressions/new (72),
  language/statements/class (4351), language/statements/function (525)
  and language/eval-code (346) — 11,284 subtests, no regressions.
- Mutation testing: deleting the new `moveToStash` call, and flipping
  its condition to `!toStash`, each made the new tests fail; both
  mutants were restored from backup copies and the tests pass again.
- Downstream check (no asagao changes): with asagao-browser at
  origin/main (113a1b6) and its jswani dependency replaced by this
  branch, WPT dom/nodes reports `MutationObserver-callback-arguments.html#0`
  as "now fixed" — pass 12,805 -> 12,806, known-fail 18 -> 17. The
  remaining failure of that test run is only the stale baseline entry,
  which asagao can drop when it bumps the jswani version.
