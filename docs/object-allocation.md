# Object allocation (Issue #96)

[日本語版はこちら](object-allocation-ja.md)

A plain JS object (`{a: 1, b: 2}`) used to cost 3 allocations / 240 bytes: the
`*Object`, the `*baseObject` and the `slots` slice. The three measures below
bring it down to 1 allocation. They keep the `Value` representation (#37) and
the shape / inline-cache design (#33) unchanged.

## 1. Combined allocation for plain objects

`Runtime.newBaseObject` allocates a `plainObject { obj Object; base baseObject }`
with a single `new` and links the two halves (`obj.self = &base`,
`base.val = &obj`). `newBaseObjectObj` (the caller supplies the `*Object`) is
unchanged, because those callers create the `*Object` earlier (lazy templates).

Other creation sites embed `baseObject` in a larger type (`arrayObject`,
`funcObject`, ...) and therefore cannot share the allocation with `Object`.

## 2. Inline slots

`baseObject` has `inl [3]Value`. `init()` points `slots` at `inl[:0:3]`, and
`addSlot` does the same if `slots` is nil, so the first three properties need no
extra allocation. Further properties fall back to the normal `append` growth.
`toDict()` and `initDict()` set `slots` to nil (dictionary mode never uses it).

### Never copy a baseObject

`slots` may point into the object's own `inl`, so a `baseObject` (and every type
embedding it) must never be copied by value after `init()`. The only code that
moves one is the standard <-> sparse array migration (`arrayObject.expand`,
`sparseArrayObject.expand`); it calls `relocateInline` right after the copy.

## 3. Slim baseObject and a small class ID

Rarely used state moved into a lazily allocated `*objectExtra`: `values`,
`propNames`, `lastSortedPropLen`, `idxPropCount`, `symValues` and
`privateElements`. Dictionary mode is `extra != nil && extra.values != nil`
(`baseObject.dict()`). `extra` may exist in shape mode (for symbols and private
elements), so never test `extra != nil` for the mode. Helpers: `dict()`,
`ensureExtra()`, `symVals()`, `ensureSymVals()`, `idxProps()`.

`class` is now `objectClass` (uint8). The `class*` constants are typed, there is a
new `classArguments`, and `objectClass.String()` returns exactly the old strings
(`className()` still returns a `string`).

## Notes

- `newGuardedObject` is not combined: `guardedObject` has its own type.
- `sparseArrayObject.expand` used to call `a._put("length", ...)` on the old
  object; it now calls `ar._put`, since `ar` no longer shares the slots storage
  with `a`.
- The inline size was chosen by measurement: `[2]Value` made ObjectAccess
  about 7% slower (objects with 3-6 properties reallocated the slots slice one
  extra time), and `[4]Value` raised the combined allocation to the 160-byte
  size class, costing BinaryTrees most of its B/op win. `[3]Value` keeps the
  combined allocation in the 144-byte size class and regressed nothing.

## Measurements

Main `89dc965` vs this change, alternating A/B runs on the project benchmarks
(1x runs x3 rounds for the first table row set, 3x runs x2 rounds for the
stabilised rows; ns/op are medians/approximations on a shared VM, B/op and
allocs/op are exact):

| Benchmark | ns/op before | ns/op after | B/op before | B/op after | allocs/op before | allocs/op after |
|---|---:|---:|---:|---:|---:|---:|
| BinaryTrees | 1,333M | 1,165M (-13%) | 323,766,129 | 194,264,674 (-40.0%) | 4,046,997 | 1,349,073 (-66.7%) |
| ObjectAccess | 1,369M | 1,351M (-1%) | 214,598,363 | 190,550,565 (-11.2%) | 3,996,508 | 3,688,695 (-7.7%) |
| JSON | 1,527M | 1,264M (-17%) | 534,574,874 | 436,006,690 (-18.4%) | 4,759,304 | 3,439,165 (-27.7%) |
| Closure | 1,548M | 1,439M (-7%) | 808,123,354 | 670,809,437 (-17.0%) | 9,581,338 | 7,864,915 (-17.9%) |
| ArrayOps | ~1,386M | ~1,399M (flat) | 396,627,984 | 390,819,984 (-1.5%) | 2,348,700 | 2,288,203 (-2.6%) |
| MapSet | ~1,377M | ~1,269M (-8%) | 232,452,520 | 210,232,760 (-9.6%) | 2,628,250 | 2,453,121 (-6.7%) |

A plain 2-property object now costs 1 allocation / 144 bytes (was 3 / 240).
BinaryTrees meets the proposed target of allocs/op <= 1.5M; B/op is down 40%
(the proposed "half" was not reached: the remaining bytes are the `Object`
header, the slimmed `baseObject` and the 3 inline slots).
