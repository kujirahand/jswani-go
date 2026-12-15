[日本語版はこちら](object-access-160-ja.md)

# ObjectAccess improvements (Issue #160)

Goal: cut the waste in the property-access paths exercised by the
ObjectAccess benchmark. This is an improvement round, not a duel:
the target was the generic-path overhead and the allocation churn,
not beating the go-quickjs interpreter.

## Starting point (main 00f309e, development VM)

ObjectAccess: ~1,048 ms/op, 124.3 MB/op, 662,862 allocs/op
(controlled A/B baseline, median of 5 interleaved rounds,
benchtime=3x). Against the go-quickjs interpreter (no JIT) in the
compare harness: ~1,048 vs ~427 ms ≈ 2.45x.

Section breakdown (the benchmark split into per-section programs
with the same IIFE structure, benchtime=3x):

| Section | Time | allocs/op | Note |
|---|---:|---:|---|
| S1 dot access | 86 ms | 15k | propIC hit path |
| S2 bracket / dynamic key | 181 ms | 15k | generic [[Get]], no IC |
| S3 nested | 65 ms | 15k | |
| S4 method calls | 85 ms | 15k | call machinery |
| S5 `in` / hasOwnProperty | 139 ms | 15k | hasOwnProperty is a native call |
| S6 add/delete | 166 ms | 36k | dictionary-mode map operations |
| S7 enumeration | 332 ms | 627k | ~95% of all allocations |
| S7a Object.keys | 9 ms | 2k | direct stringKeys |
| S7b Object.values | 56 ms | 6k | three iterator layers |
| S7c Object.entries | 142 ms | 606k | 2 allocations per pair |
| S7d for-in | 104 ms | 16k | visited-name hash set ~36 MB/op |

Profiles: `object_entries` accounted for ~91% of allocated objects
cumulatively (each entry pair cost one `plainArray` plus one
`[]Value{name, value}` literal); `recursivePropIter.next` was the
top alloc_space node (~26%) because every for-in enumeration built
a fresh hash set of visited names.

## Changes

1. **Direct own-enumerable loop for Object.values / Object.entries**
   (`baseObject.forEachOwnEnumerable`). For a plain `*baseObject`
   the built-ins no longer go through the three generic iterator
   layers (objectPropIter → enumerableIter → enumPropertiesIter).
   The loop snapshots the key list first (with the same
   copy-on-write protection as the iterator), then re-reads every
   key live: a property deleted by an earlier getter is skipped, a
   property that is (or became) non-enumerable is skipped, and an
   accessor is read through its getter with the object as receiver —
   exactly the traversal the generic layers compute. Embedded object
   types (arrays, templated objects, …) keep the generic path,
   because they may serve computed own properties that `ownProp`
   does not see.

2. **Bulk construction of entry pairs**
   (`Runtime.newEntryPairArrays`). Object.entries collects the
   name/value pairs into one flat slice first, then builds all pair
   arrays from one `[]plainArray` chunk, with the flat slice itself
   as the pairs' element storage. Each pair's storage is a full
   slice expression (`cap == len == 2`), so appending to a pair
   reallocates exactly as with an individually built array. The
   pairs are not reachable from JS while getters run, and the array
   prototype is a Runtime-internal object that cannot change during
   the call, so bulk construction is indistinguishable from
   per-pair construction.

3. **for-in visited names: list instead of hash set**
   (`recursivePropIter`). A name can only repeat across different
   levels of the prototype chain (each level's own names are
   unique), so membership is only consulted after the first level.
   The iterator now keeps the yielded names in a slice and scans it
   for deeper levels; a hash set is built lazily only once more
   than 128 names have been yielded at deeper levels (long chains
   of large prototypes). The common case — a short chain over an
   object whose own names dominate — never allocates the set.
   Yield/visited semantics are unchanged, including the recorded
   behaviour that a name enters the visited set only when actually
   yielded (an own property deleted before its turn therefore lets
   a same-named prototype property show through; pinned by test).

4. **Direct own-data read for dynamic string keys** (`ownDataProp`,
   consulted by `getElemLocal`, `_getElem`, `_getElemRecv` and
   `_getKey` after `toPropertyKey` has run). When the receiver is a
   plain baseObject (shape or dictionary mode) and the key names an
   own data property, the value is read directly from the slot.
   Accessors, absent properties and non-plain receivers fall back
   to the generic [[Get]]. Running `toPropertyKey` first matters:
   it may run user code (valueOf/toString) that mutates the
   receiver, and `ownProp` reads the live state afterwards, so such
   mutations are honoured. Integer keys are deliberately excluded:
   compiled integer-index reads are served by `getElemNum` and do
   not reach these instructions (verified by opcode counts and by a
   mutation experiment, see below).

## Results (controlled A/B, interleaved, median of 5, benchtime=3x)

| Metric | Before | After | Change |
|---|---:|---:|---:|
| ObjectAccess time | 1,048 ms | 940 ms | −10.4% |
| B/op | 124.3 MB | 115.9 MB | −6.8% |
| allocs/op | 662,864 | 53,863 | −91.9% |

Sections after the change: values 56 → ~34–40 ms, entries
142 → ~95–100 ms, for-in 104 → 69 ms (B/op 32.9 → 11.6 MB),
dynamic-key reads 181 → 173 ms. Same-session compare harness:
jswani 925.6 ms vs go-quickjs interpreter 427.1 ms ≈ 2.17x
(baseline ratio ~2.45x). Improvement, not a win, as intended.

What remains is mostly the wall: S4/S5 are dominated by call
machinery (method calls, the `hasOwnProperty` native call), S6 by
dictionary-mode map operations, S1/S3 by the propIC dispatch
itself, and the dynamic-key read still pays the generic
instruction shape around the slot read.

## Regression checks and an honest caveat

All 19 benchmarks were compared before/after (medians of 3,
benchtime=1x): allocation counts and B/op are identical everywhere
except ObjectAccess itself, and the expected-result strings are
unchanged (TestBenchmarkProgramsRun / TestCompareProgramsRun pass).
Mandelbrot and StringLarge still beat the go-quickjs interpreter
in the compare harness (162.2 vs 166.5 ms; 690.6 vs 962.4 ms,
medians of 3).

One measurement needs an honest note: an interleaved A/B of
StringLarge alone (benchtime=3x, 6 rounds) showed the new tree
~+4% slower (medians 731.7 vs 701.5 ms). Investigation:

- StringLarge's hot profile is identical before/after and none of
  the changed code paths execute in it (no Object.values/entries,
  no for-in; the dynamic-key fast path never fires — verified in
  the CPU profile).
- Disabling the dynamic-key call sites (the only behavioural
  change in vm.go) did not move the result (722.4 vs 731.7 ms,
  overlapping ranges).
- A null-change experiment — adding one never-called function to
  the *old* tree — shifted StringLarge by ~+2% median with wide
  variance (679–809 ms), i.e. this benchmark on this VM reacts to
  inert code-layout changes in the same band as the observed
  delta.

Conclusion: the StringLarge delta is attributed to code-layout /
  session noise, not to a changed execution path. It is recorded
  here so a future reader does not have to re-derive it.

## Verification

- Semantics pinned first in
  `jswani/tests/objectaccess_fastpath_semantics_test.go`
  (32 cases: key order, getters that delete/add/redefine later
  keys, setter-only accessors, dictionary mode, frozen objects,
  pair-array identity and append isolation, for-in shadowing and
  deletion behaviour, dynamic-key reads at warm sites with shape
  changes and late-installed prototype getters). Four initial
  expectations of the author were wrong and were corrected against
  the unmodified engine (documented in the test comments).
- Mutation testing (mutants restored from backup copies):
  7 mutants, all killed — 6 by the new semantics test
  (enumerable check removed, deleted-key skip removed, pair
  storage cap unlimited, for-in dedup removed, getter not invoked,
  and the descriptor-unwrap mutant killed by the existing suite,
  notably TestRegPropDifferential) — plus one instructive
  survivor: an off-by-one in the integer-key branch of the new
  helper survived every JS-level test because compiled
  integer-index reads go through `getElemNum`; the unreachable
  branch was removed rather than left as untested code.
- `go vet ./...`, `go test -short ./...`, full `go test ./jswani`
  including Test262 (test262 checkout linked in temporarily), and
  `go test -race ./jswani/tests/` all pass. No new shared mutable
  state was introduced (no new caches), so the parallel-Runtime
  sharing guarantees are unaffected.

## Post-review fixes (Copilot review of PR #161)

A Copilot review of the PR (overall: conditional pass; the
enumeration semantics, the pair-array isolation, and `ownDataProp`
were confirmed sound) produced four findings that were verified
against the code and fixed before merging:

1. **for-in quadratic blow-up on fully shadowed levels**
   (`recursivePropIter`): the visited-set upgrade counter only
   counted names *yielded* at deeper levels, so a prototype level
   whose names are all shadowed by own properties never reached the
   threshold and paid a linear scan of the visited list for every
   name. Measured: a 20,000-key prototype fully shadowed by the
   child took 494 ms in for-in, versus 15 ms after the fix. The
   counter now counts every name examined at deeper levels,
   duplicates included.
2. **DynamicObject duplicate keys in for-in**: the per-level
   uniqueness premise does not hold for a host-supplied
   `DynamicObject`, whose `Keys()` is explicitly not checked for
   duplicates. A for-in over such an object yielded a duplicated
   key twice ("a,b,a,c,b"). `enumerateRecursive` now builds the
   visited hash set eagerly for a dynamicObject root, restoring the
   previous map-based behaviour for that case only. Regression
   test: `TestObjectAccessDynamicObjectForInDuplicates`.
3. **`forEachOwnEnumerable` left the copy-on-write marker set**:
   `objectPropIter` clears the marker when iteration completes, the
   new loop did not, so a later mutation of a dictionary-mode object
   kept copying the names array once. The marker is now cleared on
   completion (a throwing getter leaves it, as with an abandoned
   generic iteration).
4. **Unbounded result preallocation** in `Object.values`/`entries`:
   the fast paths reserved capacity for all own names, where the
   existing generic hint (`enumerableResultBuffer`) is bounded. The
   reservations are now capped the same way (1024 values / 2048 flat
   slots).

Additional regression coverage from the review: pair-array mutation
isolation (length reset + push, index write, length extension),
a key object whose `toString` deletes the property being read, and
a for-in over a level with 200 shadowed duplicates followed by one
unique name (`forInDeepDuplicates`).
