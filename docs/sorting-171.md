[日本語版はこちら](sorting-171-ja.md)

# Sorting improvement (Issue #171)

Goal: cut the waste in the sort paths exercised by the Sorting
benchmark. Beating the go-quickjs interpreter was not the goal;
this round is an improvement pass. Only two of the benchmark's six
sections call the built-in sort at all — the other four are
hand-written sorts running as JavaScript, i.e. plain VM work — so
the headroom was always bounded.

## Baseline (main cbea8fa)

- BenchmarkSorting: 6.02 MB/op, 53,001 allocs/op (deterministic).
  Wall time on this shared VM varies widely with load, so time is
  judged only by interleaved-rounds A/B medians: 1,053 ms/op
  (7 rounds, range 962–1,419).
- Ratio to the go-quickjs interpreter: about 2.9x in this
  session's runs (354 ms/op). A win was not the goal.

Section breakdown (13 rounds each, approximate; the built-in
sections dominate the addressable part):

| Section | Time |
| --- | --- |
| built-in sort, numeric comparator (10000) | ~365 ms |
| insertionSort (600), hand-written | ~154 ms |
| heapSort (2500), hand-written | ~148 ms |
| mergeSort (2500), hand-written | ~143 ms |
| quickSort (4000), hand-written | ~104 ms |
| built-in sort, default string compare (2000) | ~49 ms |

## Where the time went

CPU profile of the built-in numeric section, plus a pure-Go
machinery experiment, separated "path waste" from "engine wall":

Wall (not addressed):

- The comparator function's JavaScript execution is about
  18.5 ms of the ~26 ms one built-in numeric sort takes (~150–250
  ns per call). `arraySortCtx.Less` accumulates 25.5% of the whole
  benchmark's CPU, most of it the comparator itself.
- The four hand-written sections (~550 ms, over half the
  benchmark) are ordinary VM execution.

Path waste (fixed below):

- The built-in sort ran through `sort.Stable` over an interface:
  every element access went through `sortGet` / `arrayObject.swap`
  (generic property machinery, ~8.5 ms per 10000-element sort,
  ~31% of the section). A pure-Go experiment with an expensive
  comparator showed `slices.SortStableFunc` at about half the cost
  of `sort.Stable` over an interface (20.3 ms → 10.0 ms per
  10000 elements).
- The default comparison converted every element with `toString()`
  on **every comparison**. For numbers that allocates a string per
  conversion (~2 conversions × ~130k comparisons per sort).

## The change

1. **Snapshot fast path** in `arrayproto_sort`, taken only for a
   fully dense standard array (`checkStdArrayObj`: no holes, no
   property cells, `objCount == length`). The elements are copied
   to a snapshot buffer, sorted there with
   `slices.SortStableFunc` (comparisons still go through the
   existing `arraySortCtx.sortCompare`, unchanged), and written
   back: a direct slice copy when the array is provably untouched
   (same standard array, same length), otherwise a generic
   per-index write-back of the snapshot length, which also covers
   arrays the comparator grew, shrank, or spliced. If the
   comparator throws, nothing is written back.
2. **Decorated default comparison** (`sortValuesStable`, shared
   with `toSorted`): with no comparator, when every element's
   string conversion is pure and deterministic and at least one
   element is a non-string primitive (number, boolean, null,
   bigint), the string keys are computed once up front and the
   entries are sorted by key (undefined last, as the spec
   requires). All-string arrays skip decoration — converting a
   string is free, and decorating them measured as a small loss.
   Any other element kind (objects, symbols, cells) falls back to
   the per-comparison conversion in `sortCompare`.
3. **Pooled buffers**: the snapshot and entry buffers are cached
   per `Runtime` (the JSON round's take/put discipline, #154),
   with depth guards so a comparator that sorts re-entrantly never
   shares a buffer, size caps (1M / 256k elements), and clearing on
   return so no element references are retained. Activation of the
   fast path is observable via the `SortSnapshotCount` opcount.

Everything else — sparse arrays, array-like objects, frozen or
non-writable elements, holes with prototype properties — keeps the
previous generic path untouched.

## Intentional spec-conformance changes

The snapshot gives `Array.prototype.sort` the spec's actual
semantics, which the old in-place sort did not have. These are
behaviour changes, pinned by tests:

- A comparator that throws now leaves the array **completely
  unmodified** (before: partially permuted).
- Deleting elements from inside the comparator no longer affects
  the result (before: it did).
- The comparator always observes the original array while sorting.
- A comparator that shrinks the array (`a.length = 3` mid-sort)
  previously **crashed the process** with a Go index-out-of-range
  panic in the swap path. It no longer crashes — this was a bug,
  fixed by the snapshot.

Deliberately **not** changed: a comparator returning `-0` is still
treated as -1 by `sortCompare`'s sign-bit branch (an existing test,
`TestSortComparatorReturnValueNegZero`, depends on it); NaN
comparator results are still +0; elements pushed during the sort
stay appended at the tail; frozen arrays still throw `TypeError`.

## Measured

Interleaved A/B against main (medians; the shared VM is noisy, so
single runs are not used):

| Measurement | Before | After | Change |
| --- | --- | --- | --- |
| BenchmarkSorting (7 rounds) | 1,053 ms | 984 ms | −6.6% |
| BenchmarkSorting B/op | 6,019,408 | 6,265,168 | +4.1% |
| BenchmarkSorting allocs/op | 53,001 | 53,003 | ~0 |
| Section: built-in numeric | ~410 ms | ~365 ms | −11% |
| Section: built-in string | ~41 ms | ~37 ms | −10% |
| Micro: comparator sort ×20 (10000) | 24.3–26.7 ms/sort | 21.2–21.6 ms/sort | −11…−21% |
| Micro: default numeric sort ×20 | 651 ms | 276 ms | −58% |
| Micro: default numeric B/op | 107.7 MB | 6.6 MB | −94% |
| Micro: default string sort ×50 | — | — | ~neutral |
| Micro: toSorted w/ comparator ×20 | 543 ms | 500 ms | −8% |

The B/op increase of the whole benchmark (+246 KB) is the one-time
pooled buffers per Runtime (a 10000-element snapshot is 160 KB,
plus the entry buffer); it does not grow with the number of sorts.
The go-quickjs interpreter ratio moved from ~2.9x to ~2.8x —
an improvement, not a win. The other 18 benchmarks are unchanged
in B/op and allocs (±0.3%), and all benchmark programs still
produce their expected results.

The overall gain is modest because the addressable machinery was
only ~11% of the benchmark: the comparator's call cost and the
hand-written sections are the wall, and both remain.

## Verification

- Semantics first: `jswani/tests/sorting_fastpath_semantics_test.go`
  was written before the optimisation. On the old code the
  throw/delete cases fail and the shrink case crashes the test
  process with the panic described above; all cases pass after.
- Activation: `jswani/tests/sorting_snapshot_opcount_test.go`
  (build tag `jswani_opcount`) asserts the snapshot path is
  actually taken for dense arrays and not taken for sparse,
  holey, or array-like receivers.
- Full suite: `go vet ./...`, `go test -short ./...`, full
  `go test ./jswani` including Test262 (the
  `Array.prototype.sort` subset is 98 files), and `-race` over the
  sorting tests — all pass.
- Mutation testing of the fast path's guards (backup-copy
  restore): removing the write-back length check (detected by the
  splice-shrink case — the plain shrink/regrow cases are masked
  by `objCount` invariants, which is why the splice case exists),
  making objects decoratable (detected by the per-comparison
  `toString` call-count case), swapping the decorated undefined
  ordering (detected), and dropping the snapshot to sort in place
  (detected by the throw, delete, and shrink cases). One mutant
  survived: removing the buffer depth guard. It is defensive —
  `take` detaches the cached buffer, so a nested sort can never
  receive the same buffer — and is kept as defense in depth.
- Follow-up (pre-merge strict review): two further mutants were
  found to survive the original test set — removing the `clear`
  in `putSortEntries` (a stale decorated key could then leak
  into a later sort's `undefined` ordering, because
  `takeSortEntries` leaves the key slots of `undefined` values
  untouched) and reversing the generic write-back loop (the
  order is observable when the comparator installed a setter
  that inspects the partially written array). The current code
  was verified correct for both (including a differential probe
  against Node), and regression tests were added before merging:
  `defaultDecoratedBufferReuseUndefinedFirst`,
  `defaultDecoratedBufferReuseUndefinedMiddle`, and
  `cmpWriteBackAscendingOrderObservedBySetter` in the semantics
  test now detect both mutants.
