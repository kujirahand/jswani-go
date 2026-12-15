# Array store loop fusion (Issue #162)

[日本語版はこちら](array-store-loop-162-ja.md)

## Goal

Extend the whole-loop fusion of Issue #139 (`numericLoop`) beyond pure
numeric slot arithmetic. The five remaining numeric benchmarks —
NSieve (~2.66x), PartialSums (~2.94x), SpectralNorm (~3.54x),
FannkuchRedux (~3.77x) and NBody (~4.73x) against the go-quickjs
**interpreter** (no JIT) — all fall outside `numericLoop` eligibility.
This spike first splits out, per benchmark, exactly why it is
ineligible, then prototypes an extension for the single most
promising shape under a pre-set bar: if the target benchmark does not
improve by at least 15%, the extension direction stops and only the
analysis is recorded.

## Why each of the five is ineligible today

`numericLoop` requires: a `regCmpJump` head over a stack local against
an invariant bound; a body that is a single `numericBlock` of pure
float arithmetic on local slots, ending in a pushed comparison
(the escape pattern); and a `regIncDec` ±1 update.

- **PartialSums**: the body calls `Math.sin/cos/pow/sqrt` — it never
  becomes a numericBlock. It is also a plain accumulation loop with
  no terminal comparison.
- **SpectralNorm**: the hot inner loops call the user function
  `A(i, j)` and read/write array elements (`v[j]`, `av[i] = sum`).
  The dot-product loop reads elements. Two independent blockers:
  calls and element access. (Its two-store initialisation loops are
  also not single-store bodies.)
- **NSieve**: the loop bodies are array element loads/stores
  (`flags[i] = true`, `flags[k] = false`, `if (flags[i])`). The
  marking loop additionally updates with a slot stride (`k += i`),
  and the scan loop's body contains control flow plus the nested
  marking loop, so the scan loop itself stays ineligible.
- **FannkuchRedux**: `while (true)` structure with returns inside,
  a ternary, and element swaps — the loop shape itself does not
  match, on top of the element access.
- **NBody**: the body reads/writes object properties (`bi.x`,
  `bj.mass`, …) and calls `Math.sqrt`; the step loop calls
  `advance()`.

## Where NSieve's time goes

CPU profile of NSieve at the base commit: `setElemLocalK` accounts
for 34% cumulative, its `storeSlow` for 15%, with
`Object.setOwn` / `arrayObject._setOwnIdx` / `setForeignIdx` chains
underneath. The existing fast path (`plainArrayElem`) only covers
overwriting an already-materialised plain element. NSieve's stores
are mostly into *holes* (the fill loop) — every hole store walks the
generic path, including a prototype-chain `setForeignIdx`
consultation (Array.prototype is a templated object). Of the
7,674,208 element stores in one program run, the fill loop is ~29%
and the marking loop ~62%, and both are single-constant-store loops.

## Design

A sibling instruction, `arrayStoreLoop`
(jswani/vm_array_store_loop.go), matched by `fuseArrayStoreLoops`
(jswani/compiler_arrstoreloop.go), which runs last in `fuseRegOps`
so it consumes only finalised shapes and no later pass can rewrite a
matched loop's interior. It replaces only the loop-head test; every
original instruction stays in place.

Compile-time shape (structural only, no program-specific names):

- head: `regCmpJump`/`regCmpJumpK`, `onTrue == false`, op in
  {<, <=, >, >=}, induction variable a plain stack local, bound a
  constant / another stack local / an argument slot — the same rules
  as `matchNumericLoop`;
- body: exactly the `setElemLocalK` + `setElemLocal` pair (a popping
  constant store), receiver a plain stack local distinct from the
  induction and bound slots, index operand the induction slot itself;
- update: form A — a `regIncDec` of ±1 in the direction of the test;
  or form B — a `numStackBin` `+` whose destination is the induction
  slot and whose other operand is a distinct plain stack slot (the
  stride) that nothing in the loop writes;
- the threaded `regLoopJump` after the update jumps back to the head
  with identical operands, and the head's exit is the instruction
  right after it.

Runtime guards (any failure delegates to the replaced head test and
the original loop runs):

- induction variable and bound are numeric; the induction variable
  is integral and inside [0, 2^32);
- form B: the stride is integral, non-zero, and moves in the
  direction of the test;
- the receiver is a plain `*arrayObject`, extensible,
  `propValueCount == 0` (no element is a property cell — no
  accessors, no non-writable elements), and the whole prototype
  chain carries no indexed properties
  (`Runtime.protoChainNoIdxProps`, the same guard `Array.prototype.push`'s
  direct-append path uses). Under these conditions an in-length
  store can never be intercepted and is exactly the final write of
  `arrayObject._setOwnIdx`.

Execution: stores are written directly into the dense backing slice
as the loop runs, maintaining `objCount` on hole fills exactly like
`_setOwnIdx`. Because the writes are already the generic writes,
the loop can hand control back mid-loop — after writing the
induction variable back with the replaced update's own store
semantics (`regIncDec`'s int/raw-float rule for form A,
`numStackBin`'s `floatToValue` for form B) it re-runs the original
head test, and the generic path continues seamlessly. Hand-over
happens when an index leaves [0, length) (the generic path must
extend the array or write a named property) and when an extension
write would trip `arrayObject.expand`'s sparse-migration density
rule (index > 4096 and index/objCount > 10), which is mirrored
check-for-check. Execution is chunked at 1024 iterations with the
induction variable committed at each boundary, bounding interrupt
and profiler latency like `numericLoop`.

Entry is additionally gated on an estimate of the remaining
iteration count (`storeLoopEstimate`, from the induction value,
the bound and the step): below `arrayStoreLoopMinIters` (32)
iterations the instruction deopts before paying the entry guards.
See "Review follow-up" below for why.

## A shape that did not make the cut

A slot-stride update only reaches the `numStackBin` form when the
stride is an enclosing register-fused loop's induction variable
(the nsieve pattern). With a plain local or parameter stride the
compiler emits the `_nOp3` form instead, whose operands live in the
fusedTmp/numSlot storage — a different home for the induction value,
with different store semantics. That form is deliberately not
covered by this spike; it is a possible follow-up if a real program
shape demands it.

## Results

Controlled A/B on the same tree (fusion toggled by
`JSWANI_ARRAY_STORE_LOOPS=0`), benchtime=3x, median of 3:

| Benchmark | before (main) | after | change |
|---|---:|---:|---:|
| NSieve | 557 ms | 179 ms | **−68%** |

Allocations and B/op are unchanged (36.5 MB, ~218 allocs — the
program's own `new Array` traffic). The pre-set 15% bar is cleared
by a wide margin, so the extension stays.

Head-to-head against the go-quickjs interpreter (benchmarks/compare,
interleaved, median of 5): NSieve jswani **172 ms** vs interpreter
**207 ms** (ratio 0.83) — NSieve becomes the third benchmark win
over the interpreter, after Mandelbrot and StringLarge. In the same
series Mandelbrot holds its win (159 vs 165 ms, ratio 0.97) and
StringLarge holds its (741 vs 975 ms in the count=3 series). The
other four numeric benchmarks do not contain the fused shape
(verified: 0 fused loops in spectral-norm.js, fannkuch-redux.js,
n-body.js, partial-sums.js) and are unchanged; across all 19
benchmarks, allocations and expected results are identical to the
fusion-off run within run-to-run jitter.

## Verification

- Semantics first: the differential cases were pinned against the
  unmodified engine before the implementation existed (e.g. the
  Array.prototype setter case yields hits=1 / 9 own keys; the sparse
  case yields 19 keys). The suite (jswani/array_store_loop_internal_test.go)
  covers emission (fill = 1, sieve = 2), six negative shapes, 34
  differential cases centred on deopt scenarios (prototype setter
  and data property, accessor and non-writable elements, frozen /
  sealed / non-extensible arrays, strict-mode throw, length
  extension hand-over, negative-index hand-over, sparse hand-over,
  fractional induction, non-numeric stride), deopt-emission pins,
  a white-box internal-state test (objCount, backing length, sparse
  conversion), interrupt handling, and shared-program concurrency.
- `go vet ./...`, `go test -short ./...`, the full
  `go test ./jswani` including the complete Test262 suite, and
  `-race` over the affected paths all pass.
- Mutation testing (mutants restored from backup copies, never
  `git checkout`): 6 of 6 mutants killed — removing the
  `propValueCount` guard (killed by the accessor / non-writable
  differential cases), removing the prototype-chain guard (proto
  setter case), removing the sparse-density hand-over (white-box
  sparse test), dropping the hole-fill `objCount++` (white-box
  holey-fill test), removing the matcher's index==induction check
  (negative emission case), and removing the extensible guard
  (frozen / sealed cases). Two mutants initially survived because
  the tests themselves were vacuous (a top-level program shape that
  never fuses, and a fill whose writes all took the extension
  branch); the tests were fixed to assert fusion actually engages
  and to cover the in-storage hole branch, and both mutants then
  died. Not mutated, by analysis: the form-B stride guards
  (defensive for shapes the current compiler does not emit; the
  reachable form-B deopt — the density hand-over — is covered),
  the `ind < 0` check (backstopped by the density rule), and the
  write-back representation rule (copied verbatim from
  `numericLoop`, whose own suite covers it).

## Review follow-up: the short-loop entry gate

A pre-merge review measured a performance regression shape the
benchmarks do not contain: a deep prototype chain (depth ~200)
combined with a short loop (2 iterations) overwriting existing
elements, entered many times. The entry guard
`protoChainNoIdxProps` walks the whole chain on every entry, while
the generic overwrite path never walks the chain at all, so fusion
was ~12x *slower* there (same binary, fusion on/off: 478 ms vs
41 ms for 200k entries). No semantic issue — only guard cost.

Fix: before loading the receiver, `exec` estimates the remaining
iterations from the induction value, the bound and the step
(`storeLoopEstimate`: strict comparisons round the quotient up,
inclusive ones round it down and add the final iteration; the bound
need not be integral). Below `arrayStoreLoopMinIters` = 32 the
instruction delegates to the original head test and the generic
path runs, so the guards are never paid. The threshold is grounded
in two measurements: the chain walk costs roughly 11 ns per level,
and one fused iteration saves roughly 50 ns (the NSieve A/B delta
over its fused stores), so 32 iterations cover chains of well over
a hundred levels; loops turned away cost under a microsecond per
entry on the generic path, which was the only path before this
fusion existed. The estimate only steers the entry decision — both
paths are semantically identical — so it does not need to be
exact, and it is recomputed at every chunk re-entry, where the
remaining count of a long loop stays far above the threshold until
the tail, which then finishes on the generic path.

Re-measurement (same binary, fusion on/off, min of 3):

| shape | before fix (on) | after fix (on) | off |
|---|---:|---:|---:|
| chain depth 200, 2 iters × 200k entries | 478 ms | 43 ms | 41 ms |
| chain depth 200, 5000 iters × 200 entries | 13 ms | 12 ms | 89 ms |
| NSieve (benchtime=3x, median of 3) | 179 ms | 198 ms | 556 ms |

The regression is gone, the long-loop gain over the same deep
chain is intact, and NSieve keeps its controlled A/B win (−64%
in this series, within run-to-run variance of the −68% above).
Coverage: `TestArrayStoreLoopEstimate` pins the estimate's
arithmetic including the threshold boundary, and
`TestArrayStoreLoopDeepChain` pins both shapes (short and long
loops over a 200-deep chain) differentially against the generic
path, with `BenchmarkArrayStoreLoopDeepChainShortLoop` keeping
the regression shape measurable.

## Code review (agy, Gemini 4 Neon) and responses

The pre-merge review (Copilot's quota was exhausted, so the
review ran on agy per the user's fallback instruction; verdict:
conditionally OK) found one problem that mattered most — in the
review gate itself:

- **[high] The estimate gate hollowed out the existing tests.**
  Most differential, deopt and internal-state cases ran 3–19
  iterations, so at runtime they deopted at the new estimate gate
  before ever reaching the guards and body branches they existed
  to cover — and 5 of the 6 mutants recorded above survived
  again (verified directly: removing the prototype-chain guard
  left the whole suite green). Fix: every case that exercises a
  runtime guard, the fused body or a hand-over now runs at least
  32 iterations (typically 40; the sparse cases moved to a
  200,000-length array for 39 iterations), with a comment in the
  test recording why the counts must not shrink. All 6 mutants
  were then re-run and are killed again at the final HEAD.
  Added coverage from the same review: a chunk-boundary tail
  (1029 iterations: the last 4 finish on the generic path after
  re-entry), a sparse migration that trips the density rule's
  idx/objCount branch from a non-zero objCount mid-loop, a
  non-writable `length` (in-range stores succeed fused, extension
  hands over; strict mode throws), an indexed data property on
  an intermediate prototype, an infinite-stride case, and a
  fused countdown at 39 iterations. The generator case now
  stores a constant, as its comment always claimed.
- **[medium] Latent sign bug in the in-storage branch check.**
  `int(idx) < len(values)` converts a `uint32` index through the
  signed `int`; on a 32-bit build an index ≥ 2^31 would read as
  negative and take the branch with an empty backing slice. The
  check is now `idx < uint32(len(values))`, the same form
  `_setOwnIdx` uses. (The package does not currently build for
  32-bit at all — a pre-existing constant overflow in
  compiler_strcall.go, unrelated to this change — so this is
  latent-bug removal, not a platform fix.)
- **[low] NaN estimate.** With an infinite bound and an
  infinite form-B step, the estimate's quotient is NaN, which
  compared as "not below the threshold" and bypassed the gate.
  `storeLoopEstimate` now reports NaN as 0 (deopt); pinned by
  unit cases.
- **[low] Defensive matcher checks.** The matcher now also
  declines a stride slot with index < 1 (every other slot it
  accepts is a plain local with index ≥ 1) and a stored constant
  that is the empty (hole) marker — neither is producible by the
  current compiler passes, but both keep the eligibility proof
  local to the matcher.
- **[reference] Verified as sound**: the entry-guard proof
  (including that in-length stores cannot extend the array, so a
  non-writable `length` is respected), the write-back rules for
  both forms, the chunking, the density-rule mirror, the
  matcher's six pairwise slot-aliasing checks, and the
  observation that bound mutation inside the loop is impossible
  once the guards pass (nothing in the body can write the bound,
  stride or receiver slots, and no user code runs).
