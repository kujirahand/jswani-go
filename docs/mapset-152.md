# MapSet allocation reduction (Issue #152)

[日本語版はこちら](mapset-152-ja.md)

## Goal and starting point

`BenchmarkMapSet` allocated about 13x more than the go-quickjs
interpreter (no JIT): 2,443,764 vs 187k allocs/op, and ran about
3.15x slower (measured on main `e22dc9d` in the all-benchmark
analysis; re-measured on main `39c9243` below). The stated goal of
this round was **allocation reduction as an improvement**, not a
speed win against a C hash table.

An allocation probe (`testing.AllocsPerRun`, 2000 entries, this VM)
broke the baseline down as:

| Source | Share | Cause |
| --- | --- | --- |
| `orderedMap.insert` entry allocation | ~39% (963k/op, 58 MB) | one heap object per `mapEntry` |
| entries iteration | ~49% (1.2M/op) | per step: entry pair array (3 allocs, required by the spec-visible `[k, v]` array) + iterator object machinery (4 allocs) |
| `forEach` argument slice | ~12% (287k/op, 20 MB) | one `[]Value` per callback |
| bucket growth | 21 MB (bytes only) | doubling re-allocation |

## What landed

### 1. Chunked entry allocation in `orderedMap` (`jswani/map.go`)

Entries are now carved out of 256-entry chunks (`allocEntry`)
instead of one `make` per entry. Entry pointers stay stable for
the lifetime of the map (chunks are never moved), which the
doubly-linked iteration list and live iterators rely on. Deleted
slots are **not** recycled: an iterator may still point at a
removed entry and walks back through it, so reuse would corrupt
live iteration. The trade-off is memory retention — a map that
once held many entries keeps its chunks until `clear()` (which
drops them) or the map itself is collected. `lookup` now also
returns the bucket index it already computed, and `insert` /
`remove` reuse it instead of hashing twice (recomputed when the
table grows in between).

### 2. Direct array cursor in the iterator machinery (`jswani/runtime.go`, `jswani/builtin_iterator.go`)

This is the one change that reaches into the VM's iterator
machinery, so its scope is stated explicitly: `getIterator` (and
only it) may return a lightweight cursor record for a plain array
whose `@@iterator` is still the standard `Array.prototype.values`
**and** whose `ArrayIteratorPrototype.next` is still the original
function captured when the prototype was created. The cursor
reads elements with exactly the same operations as
`arrayIterObject.nextResult` (length re-read every step, element
read via `getIdx`, so getters, holes via the prototype, and live
length changes behave identically), and it is converted into a
real iterator record (`materialise`) wherever an iterator object
identity is observable: generator delegation (`yield*`),
`getAsyncIterator`, and the async-from-sync wrapper. Closing a
cursor never consults the array for a `return` method (there is
no iterator object). The win for MapSet comes from destructuring
the `[key, value]` entry pairs, which are plain arrays; the same
fast path also serves ordinary `for-of` over arrays, array
spreads and destructuring elsewhere.

Two guards proved load-bearing in testing:

- Replacing `ArrayIteratorPrototype.next` must disable the
  cursor (caught by the pre-existing `TestSetEvilStdIterator`).
- The standard values function is created lazily
  (`getArrayValues()`); comparing against the not-yet-created
  cached global silently disabled the cursor for e.g. the first
  `for-of` in a fresh runtime. Found by mutation testing (see
  below) and fixed by materialising through `getArrayValues()`.

### 3. Deliberately not done

- **Reusing the `forEach` argument slice** (~287k allocs/op):
  a native (Go) callback can retain `call.Arguments`, so recycling
  the slice would change observable behaviour for embedders. The
  rest of the codebase also allocates per callback call. Skipped.
- **Bucket growth policy**: doubling already bounds total bucket
  allocation to ~2x the final capacity; left as is.

## Semantics pinned before optimising

`jswani/tests/mapset_semantics_test.go` was written first and
verified against the unmodified engine: insertion order across
growth/deletion/churn, SameValueZero (NaN keys, -0 stored as +0),
object key identity, live iteration (add/delete/delete-and-re-add/
clear during iteration, deleting both the current and the next
entry), `forEach`, Set algebra, and — for the cursor — live
length changes, element mutation, prototype holes, index getters,
destructuring, `@@iterator` replacement (prototype and own),
`ArrayIteratorPrototype.next` replacement, no `return` lookup on
break, Array subclasses, `yield*` (sync/async, early return,
throw) and `for-await`.

## Results (development VM, interleaved medians of 5 rounds, `-benchtime=3x`)

| | main `39c9243` | this branch | change |
| --- | --- | --- | --- |
| MapSet time | 1056 ms/op | 1018 ms/op | −3.6% |
| MapSet B/op | 170.07 MB | 156.51 MB | −8.0% |
| MapSet allocs/op | 2,443,764 | 994,145 | **−59.3%** |

Against the go-quickjs interpreter (no JIT; single 1x duel run):
allocs ratio 13.0x → 5.3x (994,591 vs 187,382), time ratio
3.15x → ~2.8x. **Improved, not a win** — as expected, the goal
was allocation reduction. Time barely moved because the remaining
cost is hashing, property access, callback invocation and the
spec-required per-step objects (entry pair arrays ~516k,
`forEach` slices ~336k — the latter deliberately kept, see
above); the removed allocations were mostly small entries whose
GC pressure a 3-iteration benchmark only partly prices in.

Side effects: probe-measured array `for-of` and pair
destructuring allocations drop by the iterator machinery's
4/step everywhere they occur. The full 19-benchmark duel shows
no regression (Mandelbrot and StringLarge keep their wins over
the interpreter; Closure re-measured interleaved, unchanged).

## Verification

- `go vet ./...`, `go test -short ./...`, full
  `go test ./jswani ./jswani/tests ./benchmarks` including the
  Test262 suite, and `-race` over `jswani/tests` plus the
  Map/Set/Iterator/Array subsets of `jswani`: all pass.
- Mutation testing (mutants restored from backup copies):
  7 of 8 killed — entry-chunk cursor not advancing (suite hangs
  in `grow`), `remove` not clearing the entry key (killed by the
  new delete-current-and-next test; the pre-existing Go tests
  alone did not catch it), -0 canonicalisation dropped,
  bucket-index reuse after growth dropped, and the three cursor
  guards (`@@iterator` identity, `next` identity, no `return`
  lookup) each dropped. The one survivor — reading the array's
  cached `length` field instead of re-reading the `length`
  property in the cursor step — is behaviourally equivalent for
  arrays (the field is the own data property, kept in sync by
  `arrayObject`); the shipped code keeps the property re-read,
  matching the reference iterator implementation.
