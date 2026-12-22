# ObjectAccess stage 4: fusing `obj.hasOwnProperty(key)` calls (Issue #210)

[日本語版はこちら](hasown-fusion-210-ja.md)

## Goal

The hasOwnProperty-only part of the ObjectAccess benchmark makes
360,000 calls. Before this change each call ran four dispatches
(`loadLocal; getPropCallee; loadVal; call(1)`) plus the native call
machinery. `stackHasOwnCall` (`jswani/compiler_hasown.go`) replaces
the head of that sequence with one guarded instruction in the style of
`stackMathCall`. When every guard holds it does the work in one
dispatch. Otherwise it runs the original head instruction and the
untouched sequence.

## Matched shape

```
recvLoad; getPropCallee("hasOwnProperty"); argLoad; call(1)   (or callNum with 1 argument)
```

- `recvLoad` is either the `stackCallee` head that `fuseStackConsumers`
  forms for a plain local (`loadStack` + `getPropCallee`), or any
  instruction that `absorbStrCallArg` reduces to exactly one value.
- `argLoad` is any instruction that `absorbStrCallArg` reduces to
  exactly one value.

The pass `fuseHasOwnCalls` runs in `fuseRegOps` right after
`fuseStackMathCalls`.

## Guards (fused path)

1. The receiver read is pure. A TDZ read starts the throw and the
   instruction returns. Any other non-pure read falls back.
2. The receiver is an object.
3. The callee resolves with pure reads (see below).
4. The callee is the builtin `Object.prototype.hasOwnProperty`: a
   `*nativeFuncObject` whose `f` has the same code pointer as
   `(*Runtime).objectproto_hasOwnProperty`. The last object that
   passed this check is memoised.
5. The argument read is pure, with the same TDZ handling as the
   receiver.
6. The key is a primitive whose `ToPropertyKey` runs no user code:
   int, float, bool, undefined, a genuine null, symbol, or any string
   representation. Objects (which may run `toString`/`valueOf`) and
   BigInt take the generic path.

On success the result of `(*Object).hasOwnProperty(key)`, the same
call the builtin makes, is pushed. `countHasOwnCall()` is incremented
only here.

## Finding: the property IC never covers this call

`propIC.record`/`load` only follow prototype links that are plain
shape-mode `*baseObject`s. `Object.prototype` is a `templatedObject`,
so a read of `plainObject.hasOwnProperty` is never cached. A fusion
that relied only on `getPropCallee.loadFast` would therefore never
fire for the benchmark's plain objects.

`stackHasOwnCall.resolveProtoMethod` covers this case when `loadFast`
misses. It walks the receiver and at most `icMaxProtoDepth` further
links. Each link must be an exact `*baseObject` (shape or dictionary
mode) with no own `hasOwnProperty` property. The walk must reach
`r.global.ObjectPrototype`. From there it reads the already
materialised own data property of that templated object. The read is
memoised per site on `(templatedObject, propGen)`, the same key that
`tmplEntry` uses. Every step is a plain read:

- An accessor anywhere in the walk declines (`tmplDataValue`).
- Exotic receivers or links decline (Proxy, arrays, functions,
  arguments).
- Replacing, deleting or redefining the method bumps `propGen`.
- An unmaterialised template property declines, and the generic path
  then materialises it.

## Tests

- `jswani/tests/hasown_fusion_test.go`: semantic cases, each warmed
  in a loop. They cover own, inherited and absent properties, a
  replaced and then restored prototype method, own shadowing (a
  function, and the non-callable `42`), a prototype getter named
  `hasOwnProperty`, `Object.create(null)`, nullish, string, array and
  Proxy receivers, every primitive key kind, object keys
  (`toString`/`valueOf`, plus a key that mutates the receiver),
  receivers reassigned at one site, deletion between calls,
  dictionary-mode receivers, prototype mutation and `setPrototypeOf`,
  TDZ receiver and argument, and the numeric-context (`callNum`)
  shape.
- `jswani/tests/hasown_fusion_opcount_test.go` (tag
  `jswani_opcount`): 200 warm calls must be fused. After the method is
  replaced, none may be fused. After it is restored, all 200 are fused
  again.

## Measurements (development VM, interleaved A/B)

Section profile before the change (same programs as the benchmark):
S5 (`in` + hasOwnProperty) ≈148 ms, of which the hasOwnProperty-only
variant is ≈89 ms; S6 (add/delete) ≈162 ms. The fusion targets the
≈89 ms slice.

ObjectAccess, base `e37f0cc` vs this change, `-benchtime=3x`, seven
interleaved rounds:

| | median |
|---|---:|
| base | ≈967.2M ns/op |
| fused | ≈906.9M ns/op |

**−6.2%**, meeting the pre-set −5% bar of Issue #210. Allocations are
unchanged (51,7xx allocs/op and ≈104.5 MB/op on both sides; the other
18 benchmarks also match within run noise). An opcount run of the
benchmark counts exactly **360,000** `stackHasOwnCall` executions —
every hasOwnProperty call in the program takes the fused path (on a
warmed run; on a fresh Runtime's first run the count is 359,999,
because the very first call materialises the template and takes the
generic path — wording added on review).

The dictionary-mode add/delete slice (S6) was profiled but not
changed: after this fusion it is the larger remaining slice, and it
is recorded here as the next candidate rather than bundled into
this change.

## Verification

- Mutation testing (before review): accepting any native function
  as the builtin — killed by the swapped-native test
  (`Object.prototype.hasOwnProperty = Object.prototype.toString`
  must be called); letting the prototype walk skip links that own
  `hasOwnProperty` — killed; allowing object keys into the fused
  path — **survived**: analysis shows `(*Object).hasOwnProperty`
  converts the key with the same `Value.string()` the builtin's
  ToPropertyKey path uses, in the same order relative to the own
  lookup, so results (including `valueOf`/`toString` side effects)
  agree. The restriction is kept anyway as a conservative guard:
  no user code should run inside a fused instruction, and the
  counter must only count calls that cannot throw mid-conversion.
- Full test suite including Test262: PASS. `-race -short`: PASS.
  `go vet ./...` (also with `-tags jswani_opcount`): clean.
