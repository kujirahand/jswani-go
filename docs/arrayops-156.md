# Issue #156: ArrayOps — removing the generic property path from element stores and result construction

[日本語版 (Japanese)](arrayops-156-ja.md)

## Goal and positioning

Reduce the time and allocation cost of the ArrayOps benchmark
(push/pop, map/filter/forEach, slice/splice, indexOf, flat, fill,
concat, join). This is an **improvement, not a win attempt**: at the
start, jswani's ArrayOps was about 2.5x slower than the go-quickjs
interpreter (JIT off) with about 4.3x the allocations. No
benchmark-specific tricks were used; every change is a general fast
path guarded by conditions under which it is provably equivalent to
the generic path.

## Where the time and allocations were (baseline, main 4d2f828)

Whole benchmark (`BenchmarkArrayOps`, benchtime=3x): 2,034 ms/op,
274.8 MB/op, 2,126,409 allocs/op (interleaved median of 5 rounds
against the changed tree; same-session go-quickjs interpreter:
511 ms/op, 234.4 MB/op, 493,503 allocs/op). Section split of the
benchmark script (CLI, one process per section): big ~465 ms,
push/pop ~265 ms, slice/splice ~137 ms, indexOf ~116 ms,
map/filter ~120 ms, forEach ~66 ms, flat ~50 ms, fill ~44 ms,
join ~31 ms, concat ~30 ms, reverse ~11 ms.

Allocation profile (alloc_space, 3 rounds, 1,043 MB total):

- `baseObject._defineOwnProperty` 287.5 MB (27.6%) — *all* of it the
  `&valueProperty{}` allocation that the plain-data-descriptor early
  return then discarded.
- `arrayObject.expand` 282.4 MB, `newArrayOfLength` 174.6 MB.
- `arrayproto_filter` 152.3 MB — all of it the result slice growing
  by repeated `append` from nil.
- `Object.defineOwnProperty` cumulative 371.5 MB (35.6%), reached via
  `_defineIdxProperty` from `createDataPropertyOrThrow` in the
  generic element-store paths of concat/slice/splice/map/filter/flat.

Code inspection found that two "fast paths" never actually fired:

- slice/splice checked the species-created destination with
  `checkStdArrayObj`, which requires `length == len(values)`, but
  `ArraySpeciesCreate` via the Array constructor produces
  `length == count, len(values) == 0`. Every element therefore went
  through a per-element `createDataPropertyOrThrow`.
- fill's dense fast path has the same shape requirement, so
  `new Array(n).fill(v)` always used the per-index generic `setOwnIdx`.

A related latent fact: `Array.prototype` is a
`*templatedArrayObject` and `Object.prototype` a `*templatedObject`,
so the pre-existing `checkStdArrayObjWithProto` (which type-asserts
`*arrayObject` for the prototype) never matches ordinary arrays and
its callers silently fall back. This round does not change that
helper; the new paths use their own chain check (below).

## Changes

1. **`object.go` — `_defineOwnProperty`**: the plain data descriptor
   early return (writable/enumerable/configurable all true, with a
   value — exactly the `CreateDataProperty` shape) now runs
   immediately after the compatibility check, before
   `existing = &valueProperty{}` is allocated. Behaviour is unchanged;
   the discarded allocation (27.6% of the benchmark's alloc space)
   disappears for every caller, not just arrays.
2. **New destination check `checkArrayDstObj` + `dstValues`**: a
   species-created result array (`*arrayObject`, no property wrappers,
   no stored elements, `length == count`, extensible) is filled by
   bulk copy. The caller must write every slot in `[0, count)`, so no
   stale capacity content can leak. Wired into **slice** and
   **splice**, whose std fast paths now actually fire.
3. **filter**: the std path preallocates the result with capacity
   `min(length, 1<<20)` instead of appending from nil (the cap avoids
   over-reserving for huge sparse sources).
4. **concat**: when the destination is a dense standard array whose
   length has not changed since entry (an `@@isConcatSpreadable`
   getter may run user code first, so the check happens after it),
   spreadable dense standard sources are bulk-appended and
   non-spreadable items appended directly, instead of one
   `createDataPropertyOrThrow` per element. The fallback reuses the
   already-computed spreadable/item values so no getter runs twice.
5. **fill**: `checkFillArrayObj` accepts a standard array whose
   storage does not cover its length (preallocated `new Array(n)`,
   arrays extended via `length`) when it is extensible, holds no
   property wrappers, and its prototype chain has no indexed
   properties; the storage is grown once and the range written
   directly, counting newly filled holes into `objCount`.
6. **push**: under the same index-free-prototype-chain guard, appends
   at `idx == length` write slots directly, growing with the array's
   own `expand` policy. The loop bails to the existing `setOwnIdx`
   loop for any argument whose slot is occupied or whose write would
   make the array sparse (expand's own density rule), so prototype
   setters, sparse conversion and frozen/length semantics are
   preserved exactly.
7. **flat**: a dense standard source (and, recursively, dense
   standard element arrays) with an index-free prototype chain is
   collected into a plain `[]Value` and committed to a dense standard
   target in one `setArrayValues`. No user code can run during the
   traversal, so on bailout (a non-standard element array) the target
   is untouched and the generic `flattenIntoArray` restarts from
   scratch. `flatMap` (mapper present) is not affected.
8. **join**: a dense standard array is iterated by direct slot reads.
   Because an element's `toString` can mutate the array, every
   iteration re-validates that the receiver is still the same dense
   array and the slot still a plain value, falling back to `[[Get]]`
   otherwise — matching the generic path's live reads.
9. **indexOf / includes**: numeric search elements scan dense arrays
   with direct int/float comparisons that reproduce the exact
   equality rules: int/float cross-kind equality (`1` finds `1.0`),
   `-0 === 0`, NaN never matches in `indexOf` and matches in
   `includes` (SameValueZero).
10. **New guard `protoChainNoIdxProps` / `objHasNoIdxProps`**: walks
    the whole prototype chain and requires no own indexed properties
    on any link, handling each representation that can appear there
    (`*arrayObject`, `*templatedArrayObject`, `*templatedObject`,
    `*baseObject`). With no indexed properties on the chain, an
    indexed `[[Set]]` cannot be intercepted and a hole's `[[Get]]`
    finds nothing, which is what makes the direct writes above
    equivalent to the generic path.

Deliberately not done:

- `arrayObject.expand`'s growth policy was left alone: analysis
  showed its make+copy steps are not clearly worse in total allocated
  bytes than `append` growth.
- Reusing a species result's capacity in `map` was rejected: a custom
  species can return a reused array with stale slots beyond the
  written range, and `map` does not write every slot (holes stay
  holes), so stale values could leak.

## Semantics pinning and mutation testing

`jswani/tests/arrayops_fastpath_semantics_test.go` pins 48 cases:
prototype data-property shadowing and prototype setters for push and
fill, frozen/non-extensible throws (including a frozen *preallocated*
array), pushes after holes and onto preallocated arrays (including
sparse conversion), plain-descriptor `defineOwnProperty` (including
a descriptor that is plain except `configurable:false`, which must
not be stored as a bare value), slice/splice (negative indices,
species returning pre-shaped arrays, Array subclass species),
filter under callback mutation, concat (holes, non-spreadable,
array-like), flat (depth, prototype resolution of nested holes),
fill ranges and hole creation, join with prototype-resolved holes,
and indexOf/includes numeric edge cases (cross-kind, NaN, −0,
fromIndex). All cases pass on the pre-change implementation too,
except the ones covering behaviour the old code reached only through
the generic path — which is the point: both paths must agree.

Mutation testing (mutants applied to the guard conditions, restored
from backup copies): 5 of 6 killed —

- push prototype-chain guard removed → killed by `pushProtoSetter`.
- fill extensible check removed → killed by
  `fillFrozenPreallocThrows` (added after the mutant first survived).
- `_defineOwnProperty` early return dropping the `configurable`
  requirement → killed by `definePlainExceptConfigurable` (added
  after the mutant first survived).
- slice copying from index 0 → killed by the slice cases.
- indexOf int search ignoring float elements → killed by
  `indexOfNaNAndZero`.
- flat prototype-chain guard removed → **survived, and analysis shows
  it is redundant**: the fast path already requires a *dense* source,
  and a dense array's element reads never consult the prototype. The
  guard is kept as defence-in-depth in case the density precondition
  ever changes.

## Results (development VM, interleaved medians of 5 rounds, benchtime=3x)

| metric | before (4d2f828) | after | change |
| --- | --- | --- | --- |
| ArrayOps time | 2,034 ms | 1,513 ms | −25.6% |
| B/op | 274.8 MB | 164.7 MB | −40.1% |
| allocs/op | 2,126,409 | 447,599 | −78.9% |

Same-session go-quickjs interpreter: 511 ms / 234.4 MB / 493,503
allocs. The time ratio improves from ~4.0x to ~3.0x in this session's
load conditions (an earlier, quieter session measured the baseline
at ~2.5x) — **improved, not a win**. Allocations are now *below*
quickjs's (447,599 vs 493,503). The benchmark's expected result
string is unchanged.

Section split after (CLI): concat ~2 ms (−93%), indexOf ~41 ms
(−65%), slice/splice ~52 ms (−62%), fill ~17 ms (−61%),
flat ~28 ms (−44%), join ~24 ms (−23%), map/filter ~106 ms,
forEach ~63 ms, push/pop ~250 ms, big ~448 ms; total ~1,035 ms vs
~1,350 ms.

## What remains (the wall)

The two largest sections are now dominated by call machinery, not by
element stores: `big` (~448 ms) is a push loop plus map/filter/reduce
with JS callbacks, and push/pop (~250 ms) pays the native-method
invocation cost per call from a JS loop. The earlier CPU profile put
`nativeFuncObject.vmCall` at 57% cumulative; removing the generic
property path does not touch that. Callback invocation cost is the
same wall seen in Closure, AsyncPromise and Recursive, and is out of
scope for this round.

## Regression check

All 19 comparison benchmarks were run on both trees (benchtime=1x):
no regressions beyond noise (spot-checked Closure, Mandelbrot and
StringLarge with interleaved 3-round medians: parity; the Mandelbrot
and StringLarge wins over the go-quickjs interpreter are retained).
`go vet ./...`, `go test -short ./...`, the full `go test ./jswani`
including Test262, and `-race` runs of the tests package and the
array/JSON/object test selections all pass.

## Post-review fixes (Copilot review of PR #157)

The review found one class of bug the pinning tests had missed: user
code that runs *before* a fast path's checks (a species constructor,
an argument `valueOf`, an element `toString`) can break the
assumptions the direct access relies on. Each case was reproduced
against both the PR branch and main before fixing:

- **flat**: the fast path accepted any dense species result as the
  target and replaced its contents wholesale. A non-empty result
  lost its tail (generic semantics only overwrite the flattened
  prefix) and a non-extensible or frozen result silently succeeded
  where `CreateDataPropertyOrThrow` must throw. The target must now
  pass `checkArrayDstObj(a, 0)` (empty, extensible, length 0).
  Regression on the PR; main was correct.
- **fill**: a start-index `valueOf` that shrinks the array left the
  new `checkFillArrayObj` branch writing the pre-coercion range into
  storage without restoring `length` (the generic `[[Set]]`s
  re-extend it). Both direct-write branches now require
  `final <= arr.length` (the array's current length) and otherwise
  fall back to the generic path. Regression on the PR; the same
  guard also fixes a pre-existing panic in the older dense branch
  when the shrink kept the array's counts consistent.
- **join**: a hole created mid-join (an element's `toString` deletes
  a later slot) was read as an empty slot instead of going through
  `[[Get]]`, which consults the prototype chain. Empty slots in the
  fast path now fall back to `getIdx`. Regression on the PR; main
  was correct.
- **slice / splice**: `start`/`count` (and splice's manipulation
  block) are computed before `arraySpeciesCreate` runs user code
  that can shrink the source. Both fast paths now re-validate that
  the source storage still covers the pre-computed range and
  otherwise use the generic path. For splice this also fixes a
  pre-existing panic on main in the same scenario (the PR had only
  moved where it panicked); for slice, no panic could be reproduced
  (the copy is capacity-bounded and shrink paths clear the tail),
  but the expression no longer relies on that.

Regression tests for all of the above were added to
`jswani/tests/arrayops_fastpath_semantics_test.go`. The review's
remaining notes needed no change: `_defineOwnProperty`'s hoisted
return keeps the compatibility check (the only side-effecting step)
before it, and the numeric indexOf/includes loops compare int/float
exactly like `StrictEquals` does (the int kind only ever holds
|i| <= 2^53, so the float64 conversion is exact).
