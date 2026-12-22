# PartialSums stage 1b: `Math.pow` argument fusion; segment loop rejected (Issue #206)

[日本語版はこちら](partialsums-pow-fusion-206-ja.md)

Stage 1b of Issue #205 began from the PartialSums profile in Issue
#206: 783,360 iterations of a body containing four Math calls. Three
were already fused into `stackMathCall`; one call per iteration still
used the generic call sequence.

## Profile split

An instruction dump identified the remaining call as
`Math.pow(twothirds, k - 1)`. The second argument was emitted as

```text
loadSlotBoxed k
loadVal       1
_sub
```

The existing argument absorption could not consume that
three-instruction argument, so the whole call declined fusion.

The accumulator traffic originally suspected as the main cost is real
(`loadSlotBoxed` and `storeSlotP` together accounted for about 7.05M
executions), but it was not the part removed by the accepted change.
The `a1`–`a9` bindings are already numeric slots; the boxed load and
the popping store are the boundary operations around the numeric
blocks and Math segments.

## Accepted change: absorb `slot ± constant`

`fuseStackMathCallAt` now tries a dedicated three-instruction
absorption before the ordinary one-slot absorption can claim the first
load:

```text
loadSlotBoxed idx
loadVal       constant
_sub | _add
```

The resulting `strArgSlotBinConst` reader is pure: it reads the slot,
evaluates only the float or exactly bounded integer cases for which
float64 arithmetic gives the same result as the original `_sub` /
`_add`, and returns a fallback outcome for every other value. Strings,
objects (including `valueOf`), `undefined`, BigInts and out-of-range
integer operands therefore execute the original instruction sequence,
including its coercions and exceptions. Method identity and all other
`stackMathCall` guards are unchanged.

With the change, an opcount run of the benchmark counts
**3,133,440** `stackMathCall` executions: four per iteration,
including `pow`. The new opcount test uses the full PartialSums body,
because a reduced function emits `k - 1` as a `regBin`, which the older
absorption already handled and would not prove this path.

## Rejected spike: segment loop

A stepping `segmentLoop` prototype was also built. It entered 2,322
times in the benchmark, but its 8,192-step cap covered only about 240
iterations per entry, and in a same-tree on/off comparison it added
only about **-0.3%** on top of the `pow` fusion (698.7M vs 700.5M
median ns/op), inside noise. The remaining time is dominated by the
instruction bodies themselves (libm, numeric blocks and slot
accesses), not by dispatch round-trips between segments.

The prototype, its opcode accounting and its tests were therefore
removed. No segment-loop code is retained.

## Measurements (development VM, interleaved A/B)

Final tree (pow fusion only) against base `e37f0cc`, PartialSums,
`-benchtime=3x`, seven interleaved rounds:

| | median |
|---|---:|
| base | ≈753.0M ns/op |
| pow fusion | ≈673.8M ns/op |

**-10.5%**, meeting the pre-set -10% bar of Issue #206.
Allocations are unchanged at 106 allocs/op; B/op is 15,408 → 15,413.

An earlier same-tree comparison measured the pow fusion alone at
-8.1% and pow+segment at -8.3%; the spread between that run and the
final binary is consistent with the code-layout sensitivity recorded
below, so the conservative claim is that the effect is around
-8% to -10.5%, with the final binary's interleaved median at -10.5%.

### SpectralNorm and code layout

One paired comparison showed SpectralNorm +6.9% slower in the new
binary. Its hot loop contains no instruction affected by this change
(its only Math call is one `Math.sqrt` per outer iteration), so the
same source was rebuilt with three different `-ldflags=-randlayout`
seeds: SpectralNorm then measured 803M–982M ns/op across layouts,
with the seed variants at 812M–840M overlapping the base range. The
apparent regression is binary code-layout noise, not an effect of the
fusion. NBody, which does contain fused Math calls, improved in all
five paired rounds (median ≈945.6M → ≈909.4M ns/op).

## Verification

- New semantic tests `jswani/tests/math_pow_fusion_test.go`:
  int/float slots and constants, `-0`, large values, non-absorption
  of `slot * c`, string concatenation through `+`, `undefined`,
  `valueOf` ordering, BigInt `TypeError`, and a replaced `Math.pow`.
- `jswani/tests/math_pow_fusion_opcount_test.go` asserts a
  `MathCallCount` delta of exactly 196 for `partial(50)`
  (4 fused calls × 50 iterations − 4 cold-cache warmups).
- Mutation testing (before review): flipping `_sub` to `_add` —
  killed; miscounting the absorbed slots (`j += 2`) — killed by the
  opcount test; also absorbing `_mul` as subtraction — killed.
  Removing the ±2^52 integer guard **survived**. The original
  analysis (the guarded state is unreachable) turned out to be
  inaccurate on review: `floatToInt` integerises up to 2^53, so an
  int-kind slot value above 2^52 is reachable and the guard can
  fire (harmlessly, as a fallback). The correct reason it survives
  is that int-kind operands stay within ±2^53, and rounding the
  int64 sum or difference (at most 2^54, no overflow) to float64
  matches the rounding of the float64 addition or subtraction, so
  the result never changes. The guard is kept as defence in depth.
- A test gap found on review is now closed: in a small function
  `k - 1` takes another shape and never reaches the new reader, so
  an internal differential test
  (`jswani/math_pow_fusion_internal_test.go`) compares fusion
  on/off on the full-body shape, including variants that store a
  string, a `valueOf` object, a BigInt, `undefined`, or a large
  integer into the induction variable's slot. A mutant returning 0
  for non-numeric slots is killed by it.
- Full test suite including Test262: PASS. `-race -short`: PASS.
  `go vet ./...`: clean.
