[日本語版はこちら](string-concat-173-ja.md)

# StringConcat improvement (Issue #173)

Goal: cut the waste in the string-building paths exercised by the
StringConcat benchmark. Beating the go-quickjs interpreter was not
the goal; this round is an improvement pass.

## Baseline (main 5aecfdc)

- BenchmarkStringConcat: 155.32 MB/op, 1,516,985 allocs/op
  (deterministic). Wall time on this shared VM varies widely with
  load, so time is judged only by interleaved-rounds A/B medians.
- Ratio to the go-quickjs interpreter (compare harness, one pass
  each): jswani 7.47 s vs quickjs 2.20 s, about 3.40x. A win was
  not the goal.

Section breakdown (each section run as its own program):

| Section | Time | B/op | allocs/op |
| --- | --- | --- | --- |
| (a) `+=` loop, 12000 × 64 appends | ~301 ms | 36.0 MB | 768k |
| (b) join of 20000 pieces, ×80 | ~579 ms | 108.3 MB | 3.5k |
| (c) template literals, 240000 | ~163 ms | 6.9 MB | 480k |
| (d) repeat 8000 + concat() 160000 | ~109 ms | 4.2 MB | 266k |

## Where the bytes went

Allocation profiles (alloc_space / alloc_objects) split the gap
into path waste and workload-intrinsic cost:

Waste (addressed):

- **join's builder growth** (~43 MB per run): the dense fast path
  of `Array.prototype.join` wrote 20000 pieces into a
  `StringBuilder` that was never grown, so the underlying
  `strings.Builder` doubled repeatedly and copied the accumulated
  prefix again and again — several times the 7 MB of actual
  result.
- **integer-to-string conversions** (`strconv.FormatInt`, no
  caching): `String(c & 255)` in section (d) alone converts
  160000 small integers per run, each allocating.

Workload-intrinsic or already-tight (left alone, with reasons):

- **array growth in section (b)** (`arrayObject.expand`, ~94 MB
  per run after the join fix): building a 20000-element array by
  single pushes allocates geometrically under any growth factor
  (the sum of allocated capacities is ~3x the final array at both
  1.5x and 2x growth); the copies differ but the allocated bytes
  do not. The 1.5x medium-array policy is also a deliberate
  earlier decision (Issue #36) with its own growth tests.
- **`+=` rope nodes in section (a)** (~37 MB, ~800k objects per
  run): a rope (`concatString`) already exists — the earlier
  assumption that the gap was "no rope representation" was wrong.
  Each append past the 32-char threshold allocates one 48-byte
  node. The nodes are byte-cheap; their cost is GC scanning of a
  pointer-rich object, which only timing can judge (see the
  spike below).
- **template literals in section (c)**: ~2 allocations per
  literal (one number formatting, one result string); the
  substitutions of the loop variable go through the float
  formatting path, not `valueInt.String()`, so the integer cache
  barely touches this section. What remains is VM dispatch.

## Spike: raising the flat-concat threshold (rejected)

Pre-set criterion: adopt only if the affected sections improve
significantly without a byte regression. Raising
`concatThreshold` from 32 to 512 (more concatenations stay flat
instead of becoming rope nodes) measured: section (a) B/op
36.0 MB → 88.0 MB (flat copies of the accumulated prefix),
BenchmarkStringConcat B/op 131 MB → 183 MB, allocs only
768k → 756k in section (a). No time evidence in its favour
could be obtained, and the byte regression is large and
deterministic. **Not adopted**; the threshold stays 32. As with
the Closure S3 round (Issue #147), the record is kept here
instead of re-proposing without new evidence.

## What landed

1. **Exact-size join preallocation** (`builtin_array.go`): on
   the dense fast path, a pre-pass computes the exact result
   length when every slot is a plain string (or
   null/undefined/empty, which contribute nothing) and grows
   the builder once. The pass runs no user code — any property
   wrapper, non-string element, or index past the stored values
   skips preallocation — and the write loop below it is
   unchanged and still revalidates every slot, so `Grow` is
   only a capacity hint and semantics cannot change.
   Activation is observable via the `jswani_opcount` counter
   `JoinPreallocCount`.
2. **Small-integer string cache** (`value.go`):
   `valueInt.String()` now shares a precomputed table for
   integers in [-1024, 1024) instead of allocating through
   `strconv.FormatInt` on every conversion. Strings are
   immutable, so sharing is safe.

Semantics were pinned before optimising in
`jswani/tests/string_concat_semantics_test.go`: join conversion
and mutation rules (length read once, a `toString` that deletes a
later slot, holes falling back to the prototype, exactly one
conversion per element), rope immutability and UTF-16 behaviour
across concat boundaries (including a surrogate pair split
across a `+` boundary), conversion order and side effects of
`+` / `concat()` / template literals, and exact integer
formatting. All cases pass on the unmodified tree and after the
change.

## Measured results

Deterministic (single pass per tree, base 5aecfdc → after):

- BenchmarkStringConcat: B/op 155,322,072 → 131,051,864
  (−15.6%), allocs 1,516,985 → 1,416,825 (−6.6%).
- Section (b): B/op 108.3 MB → 84.8 MB (join's share of the
  profile dropped ~43 MB → ~9 MB per run).
- Section (d): B/op 4.20 MB → 3.42 MB, allocs 265,672 →
  168,174 (−37%) from the integer cache.
- Spillover (same cache): StringOps B/op −15.0%, StringLarge
  B/op −4.9%, StringRegexp allocs −2.9%. All other benchmarks'
  B/op and allocs are unchanged within ±0.1%, and every
  benchmark's expected result string is unchanged.

Timing (interleaved A/B rounds, GOMAXPROCS=1, 9 rounds,
medians): BenchmarkStringConcat ratio 0.880 (−12%), range
0.62–1.18. The session ran under extreme load (load average
above 20 on 4 CPUs from parallel work), so the spread is wide;
the untouched Mandelbrot measured a meaningless 1.39 median
with a 0.40–3.33 range in the same run, which is why the
deterministic byte counts above are the primary evidence and
the time figure is directional. StringLarge's A/B median was
0.917 with B/op improved, so its win over the interpreter is
not regressed by this round. As a reference, single-pass
compare-harness runs in this session gave a jswani/quickjs
ratio of ~3.40x before and ~2.01x after the change (single
passes under load; treat as indicative only).

## Review follow-up

A strict review of this PR found that the preallocation total
was not overflow-safe; the fixes are included in the PR:

- A rope's recorded length can wrap: repeated doubling
  (`s = s + s`) grows `concatString.length` without allocating,
  past 2^63 and into negative values. Two negative lengths can
  sum back into the range the original `0 <= total <= 1<<31`
  check accepted, so `[neg, neg].join(sep)` grew the builder by
  up to 2 GiB before the write loop failed the join with
  `RangeError` — an allocation the base engine never made. The
  pass now accumulates with per-step checks against
  `maxJoinPreallocLen` (1<<30, a cap that also stays
  representable in an `int` on 32-bit platforms, where the
  `1<<31` constant did not compile): a negative or over-cap
  element or separator length skips preallocation.
- When an element or the separator is a unicode string, the
  first write switches the builder to its unicode side and
  discards the ASCII-side grow, so the pass now calls
  `LikelyUnicode` instead of `Grow` in that case.
- Tests added from the review: integer-cache boundary values
  (-1025..1025), a separator whose `toString` splices the array
  shorter (exercises the stored-values bounds guard), a dense
  null/undefined join result, String-object and unicode opcount
  cases, and a wrapped-length case proving preallocation is
  skipped for untrustworthy lengths. Mutations that previously
  survived (removing the bounds guard; `<=` on the cache bound)
  are now detected.

## Verification

- `go vet ./...` clean; `go test -short ./...` all pass; full
  `go test ./jswani` including Test262 (real run against the
  test262 checkout) passes; `-race` passes for
  `jswani/tests` and the string/array tests in `jswani`.
- Mutation testing (mutants restored from backup copies):
  - M1: pre-pass treats non-string elements as zero length
    instead of bailing → detected by the opcount activation
    test (the counter fires for a mixed-type join).
  - M2: pre-pass converts non-strings with `toString()` (runs
    user code) → detected by the semantics case that counts
    conversions (result and call count both change).
  - M3: integer cache index off by one → detected by the
    integer-formatting semantics cases.
- Expected benchmark results are unchanged across all 19
  benchmarks (B/op and allocs compared per benchmark; no
  regressions beyond the improvements listed above).
