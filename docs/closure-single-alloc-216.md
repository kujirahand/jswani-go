# Closure single allocation spike (Issue #216) — implemented, measured, not adopted

[日本語版はこちら](closure-single-alloc-216-ja.md)

## Goal

Proposal 3 of the closed overview Issue #205: co-allocate a closure and
its captured variables so that a closure + stash pair costs **one**
allocation instead of two, with the captured values held in an inline
array inside the function object's allocation (the QuickJS shape).
This is **not** PR #149's rejected S3 (copy-by-value captures decided by
a compiler eligibility pass): no per-closure copies, no compiler
analysis pass, no change to which variables are stash-resident.

Pre-set criteria (recorded in Issue #216 before implementation):
Closure interleaved median **−8% or better**, allocs/op **−20% or
more**, B/op increase **within +5%**, full tests (incl. Test262)
passing, `go vet` clean, no reproducible regression on other
benchmarks. Adoption requires **all** of them.

## Starting profile (main f524e4b, this VM, Go 1.27.3)

`BenchmarkClosure` (benchmarks/): **3,076,5xx allocs/op, 533.5 MB/op**.

| Site | alloc_objects (sampled) | alloc_space |
|---|---:|---:|
| `Runtime.newFunc` | 1,762,259 (59.02%) | 349.6 MB (69.37%) |
| `allocStash` | 1,191,621 (39.91%) | 142.0 MB (28.18%) |
| — via `enterFunc.enter` | 794,261 cum | 93.5 MB cum |
| — via `enterBlock.exec` | 397,360 cum | 48.5 MB cum |

Together 99.9% of allocations. Measured sizes: `Object` 32 B,
`funcObjectAlloc` 200 B (208 B class), `stash` 88 B, `stashInl2`
120 B (128 B class). Structural note: a plain function object is
already a single allocation (Object + function co-allocated); the
stash is a separate allocation made at **activation** time
(`enterFunc` / `enterBlock`), not at closure-creation time, so the
"2 mallocs" span an activation and a creation.

A ceiling estimate taken before the spike: interleaved GOGC=800 vs
default (5 rounds each, this VM) moved the median 1011 ms → 940 ms,
i.e. the whole GC cycle is worth only ≈7%; and S3 had already shown
that cutting 31% of allocations was worth only −3.3% on re-measurement.

## Spike design (implemented by Claude Code Opus, branch `perf/r2-closure-alloc`, commit ade40fd)

Deferred stash materialisation:

- `enterFunc` (non-extensible, no names, no extra arguments) and
  nameless `enterBlock` create a **pending stash**: its header lives
  in a per-vm pool (128 slots) and its values in a preallocated vm
  buffer, managed with LIFO discipline — zero heap allocation.
- On the first capture (any site storing `vm.stash` into a function
  object, via `captureStash`/`heapStash`), the pending stash is
  materialised **into the capturing function object's own
  allocation**; the pending header then forwards to and aliases the
  materialised copy, so the still-running activation and the closure
  share every binding exactly as before. Later captures reuse it.
- A pending stash that is never captured is released without ever
  being allocated.
- Fallbacks to the existing immediate `allocStash`: named or
  extensible scopes (eval/`with`), extra arguments, `enterFunc1`,
  `enterFuncBody`, `enterCatchBlock`, `copyStash`, module code.
  Generators/async materialise at `vm.suspend`. Mapped `arguments`
  and refs into pending values are re-pointed at materialisation.
- Cost: `stash` grew 88 → 96 B; hot paths (`pushCtx`, `popCtx`,
  `pushTryFrame`) gained small bookkeeping branches; ≈28 KB of
  buffers per vm.

## Results

| Metric | Base f524e4b | Spike | Verdict |
|---|---:|---:|---|
| allocs/op | 3,076,537 | 1,720,537 | **−44.1%** ✓ |
| B/op | 533.5 MB | 550.8 MB | +3.25% ✓ (within +5%) |
| Closure time, Mac (below) | 295.6 ms | 302.3 ms | **+2.3%** ✗ (bar: −8%) |
| Closure time, VM | ≈1132 ms | ≈1249 ms | slower (noisy, same direction) |

**Mac A/B (kujiramac, arm64, go1.27.3, interleaved, benchtime=1x,
7 rounds, medians)** — the VM's numbers fluctuate by ±10% with code
layout (randlayout) and load, so per the standing rule the Mac
figures decide: base 295.6 ms vs spike 302.3 ms, i.e. the spike is
**+2.3% slower**, with paired rounds consistently ≥ base. Spot checks
on the Mac (3 rounds, medians): Recursive +1.5%, AsyncPromise +2.9%,
BinaryTrees +1.1% — no spillover benefit either.

Correctness of the spike state:

- New semantics tests (`jswani/tests/closure_single_alloc_test.go`,
  8 groups: shared mutable state, blocks/loops, recursion,
  exceptions, nested calls, mapped arguments, generators, async) and
  the internal allocation test (`TestPendingStashCoAlloc`): pass.
- Test262 (`TestTC39`, full data): passes.
- `-race -short` on the new/internal tests: passes. `go vet ./jswani`:
  clean.
- **But** the full `go test ./jswani` run has exactly two failures,
  both guard tests that pass on base: `TestContextFieldsAllSaved`
  (the spike's pending-stash state is not covered by the context
  save/restore completeness contract) and
  `TestReprGuardValueAssertions` (representation type switches
  80 > cap 79). Both would have to be fixed for adoption.
- Mutation testing (mutants restored from cp backups): dropping the
  values copy in `heapStash` — detected by both new test packages;
  dropping the `s.values = n.values` aliasing after materialisation —
  survived the internal test, detected by `jswani/tests`.
- The implementer also flagged, and review confirmed as risks left
  open: any not-yet-audited site storing `vm.stash` long-term would
  silently read reused pool data; pool slots lost after a host-level
  panic are never reclaimed; arrow functions do not get the shared
  allocation.

## Verdict: not adopted

The allocation goal was achieved and exceeded (−44.1% allocs), yet
Closure got **slower** (+2.3% on the Mac). The malloc/GC saving is
fully offset by materialisation copies, larger function allocations
(the capturing function now carries the stash: B/op +3.25% and more
bytes to scan), and pool bookkeeping on call paths. This matches the
pre-spike ceiling estimate (whole GC cycle ≈7%) and repeats the S3
pattern at a larger scale: allocation count alone is not the binding
constraint on Closure any more; per-call dispatch and the remaining
per-activation work are. The branch `perf/r2-closure-alloc` is kept
(spike commit ade40fd + this record) for reference; nothing is merged
and no PR is opened. A future retry needs a different lever than
allocation count — e.g. shrinking the function allocation itself, or
reducing dispatch cost — and this record as its starting point.
