# Issue #154: JSON parse/stringify allocation reduction

[日本語版 (Japanese)](json-154-ja.md)

## Goal and positioning

Reduce the time and allocation cost of `JSON.parse` and `JSON.stringify`.
This is an **improvement, not a win attempt**: at the start, jswani's JSON
benchmark was about 2.2x slower than the go-quickjs interpreter (JIT off),
with about 2.5x the allocations. Closing part of that gap with general,
semantics-preserving changes was the goal; no benchmark-specific tricks
were used.

## Where the time and allocations were (baseline, main 0c0eb36)

Whole benchmark (`BenchmarkJSON`, benchtime=3x): 1168 ms/op,
386.7 MB/op, 3.439M allocs/op. Split by section (one round, Compile-based
scratch harness): stringify 13.4 ms / 3.20 MB / 27.9k allocs, parse
12.8 ms / 5.68 MB / 50.0k allocs.

Parse allocation profile (bytes): `newArray` 31% (Object and arrayObject
allocated separately), `newBaseObject` 19%, `addSlot` 18% (aux allocation
plus overflow growth one property at a time). Stringify allocation
profile: `bytes.growSlice` 55% (the output buffer grew repeatedly),
`Buffer.String` 22% (the final copy, unavoidable), integer formatting
about 5%. Stringify CPU was dominated by `shape.lookup` and `Object.get`:
every key cost a full property lookup.

## Changes

### Parse

- **Co-allocated array shell** (`builtin_array.go`): dense arrays now use
  a `plainArray` struct that embeds both the `Object` and the
  `arrayObject`, one allocation instead of two (same pattern as the
  existing `plainObject`). Touches the array constructor used everywhere;
  measured impact outside JSON was neutral (see regression check).
- **Bulk object construction** (`object.go`, `builtin_json_scanner.go`):
  the scanner already collects a container's keys and values before
  building it; it now folds the shape transition chain directly
  (`initShapeSlots`) and allocates the overflow slot array once at its
  final size, instead of one `addSlot` (with its own aux allocation and
  growth) per key. Eligibility is conservative: no duplicate keys, no
  index-like keys, at most 64 keys and a bounded duplicate check;
  anything else takes the previous per-key path. A one-entry memo maps
  the most recent key sequence to its folded shape, so repeated objects
  with the same keys skip re-folding; the memo only ever stores verified
  sequences.

### Stringify

- **Cached output buffer** (`runtime.go`, `builtin_json.go`): the
  outermost stringify call reuses a `bytes.Buffer` cached on the Runtime
  (capacity-capped at 32 MB), eliminating the repeated growth and most of
  the final churn. Re-entrant calls (a `toJSON` that itself stringifies)
  use fresh buffers, guarded by a depth counter.
- **Fetched-value fast path**: `str` is split into `str` / `strFetched`.
  When the caller already holds the property value (array elements,
  object slots), the per-key `getVStr` lookup is skipped.
- **Dense array fast path**: for a plain dense array without a replacer,
  value-property elements go straight to `strFetched`; holes and
  accessor elements keep the generic path (holes must consult the
  prototype chain).
- **Direct shape iteration for objects**: without a replacer or property
  list, a shape-mode object is serialized by reading its slots directly.
  Spec fidelity: the set of enumerable keys is snapshotted at entry as a
  bit mask (a getter or `toJSON` may delete keys or add new ones during
  the call; added keys must not appear, deleted keys must be omitted),
  values are read live, and any slot whose shape changed mid-call falls
  back to the generic per-key path instead of trusting a stale slot.
- **toJSON lookup skip**: shapes now record the slot position of an own
  `toJSON` property (`shape.toJSONPlus`, propagated through transitions).
  When the value's own shape provably has no `toJSON`, its prototype is
  the standard `Object.prototype` / `Array.prototype`, and that chain had
  no `toJSON` when the stringify call started (checked once per call),
  the lookup is skipped. Any actual `toJSON` invocation during the call
  disables the skip for the rest of the call, because user code can
  mutate prototypes. One pathological case remains theoretically
  unobservable: a getter that installs `Object.prototype.toJSON` during
  the same call and expects it to apply to a later sibling — getters
  cannot be detected without performing the lookup the fast path avoids.
- **Integer formatting**: `int64` values are appended with
  `strconv.AppendInt` instead of going through `FormatInt` plus a string
  conversion.

## Results

Section split after the change (same harness): stringify 13.4 ms ->
8.0 ms, 3.20 MB -> 1.70 MB, 27.9k -> 4.9k allocs; parse 12.8 ms ->
about 11.5 ms, 5.68 MB -> 4.80 MB, 50.0k -> 40.0k allocs.

Whole benchmark, interleaved duel (3 rounds, medians): main
1229 ms / 386.7 MB / 3.439M allocs -> this change 892 ms / 255.5 MB /
2.012M allocs (time -27%, bytes -34%, allocs -42%). Against the
go-quickjs interpreter (JIT off, median about 530-550 ms in the same
rounds) the ratio improved from about 2.22x to about 1.69x. **Still
slower than quickjs — an improvement, not a win.**

Parse improved less than stringify: after removing the avoidable
construction overhead, what remains is the per-value cost of building
real objects (shell, shape, slots) and scanning, which is diffuse across
many small functions rather than concentrated in one fixable hotspot.

## Semantics pinning and verification

- New pinning tests (`jswani/tests/json_fastpath_semantics_test.go`)
  written against the pre-change implementation first, covering: index
  key ordering, own getters, non-enumerable and attributed properties,
  siblings deleted/added by a child's `toJSON` (including
  delete-last-then-add, which reuses the vacated slot), re-entrant
  stringify from `toJSON`, array holes with a polluted prototype (both
  literal holes and `delete`-made holes in dense storage), accessor
  array elements, duplicate keys, index keys, >64 keys, overflow-slot
  objects, result mutability and non-aliasing after parse, null-prototype
  objects, dictionary-mode objects, gap formatting, `toJSON` on
  `Object.prototype` / `Array.prototype`, `toJSON` installed on
  `Object.prototype` during a call, class prototypes, and own `toJSON`
  added after creation.
- `go vet ./...`, `go test -short ./...`, full Test262
  (`go test ./jswani -run TestTC39`), and race runs over the JSON tests
  and Test262 all pass.
- Mutation testing (before review): 7 mutants at the critical points —
  bulk-construction slot offset, shape memo comparison, enumerability
  mask, dense-array hole check, toJSON skip condition, buffer depth
  guard, shape-change guard. 6 killed. Two initially survived and were
  closed by adding pinning tests (dense `delete`-hole; delete-last+add
  sibling). The buffer depth guard mutant survived: with take/put
  ownership the cached buffer is unreachable while in use, so the guard
  is defensive (it keeps nested calls from churning the cache), not
  load-bearing; it is kept.
- All-19 benchmark regression check: no systematic regression (readings
  within shared-machine noise, verified by interleaved re-runs against
  main for the six benchmarks that first looked worse). The benchmark's
  expected-result string is unchanged.

## Scope note

Most changes are confined to the JSON implementation. Two exceptions,
both general-purpose: the `plainArray` co-allocation in the array
constructor, and the `toJSONPlus` field recorded by shape transitions
(one int per shape, set during the existing `child()` walk).
