# Closure improvements, second round (Issue #147)

[日本語版はこちら](closure-improvements-149-ja.md)

## Goal and framing

A second round of Closure work under Issue #147, following the plan
recorded in the issue (steps S1, S2, S5, S3, in that order). The goal
is **improvement, not victory**: the go-quickjs interpreter remains
ahead on Closure, and this round narrows the gap further. All figures
are from this development VM (linux/amd64, Go 1.27.3,
benchmarks/compare, benchtime=3x, medians of interleaved rounds where
a verdict depends on them). The VM's load fluctuates, so single
readings are not quoted for verdicts.

**What merged is S1, S2 and S5.** S3 (copy-by-value captures) was
implemented as a spike, reviewed, fixed — and then **not adopted**:
after the re-measurement described below, the user decided the
effect did not justify the complexity, and S3 was reverted before
merge. Its design, measurements, review history and the reasons for
the rejection are preserved in the S3 record section below, so a
future retry does not have to start from zero.

## Starting point (main 22bfbf3, after PR #148)

- Closure: jswani **1248 ms**, 3,077,08x allocs/op, 588.4 MB/op;
  go-quickjs interpreter median 729 ms (ratio **1.71x**).
- The expected benchmark result
  `14323320:84984806:89172840:133623548` is unchanged throughout and
  is covered by the benchmark smoke test.

## Steps and measured effect (jswani, Closure)

| Step | Change | Closure median | Allocs/op | B/op |
| --- | --- | ---: | ---: | ---: |
| base | main 22bfbf3 | 1248 ms | 3,077,08x | 588.4 MB |
| S1 | length/name shape cache | 1092 ms (−12.5%) | unchanged | unchanged |
| S2 | length/name lazy materialisation | 891 ms (−18.4%, cumulative −28.6%) | unchanged | 534 MB |
| S5 | micro context for direct calls | ≈899 ms (within noise) | unchanged | unchanged |
| S3 | copy-by-value captures | **reverted — not adopted** (record below) | — | — |

Post-revert spot check on the final branch (four readings of
benchtime=3x, median): jswani **≈871 ms** vs go-quickjs interpreter
**≈635 ms** — ratio **≈1.37x** (from 1.71x), with the allocation
profile back at exactly the S5 state (3,077,07x allocs/op,
533.5 MB/op), as expected. Cumulative improvement over the starting
point is about −30% on these readings.

### S1: length/name shape cache

`shapeTable` now caches the {length, name} shape
(`funcLenNameShape()`), so installing a fresh function object's two
initial properties no longer pays two transition-map lookups. The
measured effect (−12.5%) was larger than the estimated −30…60 ms;
allocations did not change, as expected.

### S2: length/name lazy materialisation

`baseFuncObject` no longer stores two `valueProperty` slots (80 B)
for length/name. It keeps `funcName`/`funcLength` fields plus a
lazily allocated backing pair, and a per-property representation
state (virtual / original / gone / recreated) so that descriptors,
key order, assignment failure (the properties are non-writable),
deletion and re-creation, `Object.seal`/`freeze`,
`getOwnPropertyDescriptors`, and writes through
`Function.prototype` all behave exactly as with the eager slots.
Non-integer lengths (only `+Infinity`, from `bind`) still
materialise immediately. The shared function allocation dropped
from the 240 B to the 208 B size class; B/op fell by 55 MB,
matching the predicted 32 B × 1.72M function objects.

Semantics were pinned by tests written *before* the change
(`jswani/tests/func_lenname_lazy_test.go`, passing against the old
representation). Two behaviours of the existing engine were pinned
as-is: re-assigning `length` after `delete` fails against
`Function.prototype`'s non-writable `length` (as in V8), and the
own-key order reported by `getOwnPropertyDescriptors`.

A regression found later by the full Test262 run is recorded in the
verification section below.

### S5: micro context for direct calls

Analysis of `handleThrow` showed it only restores fused numeric
state from the frame a live try frame points at. So when the caller
has no live try frame of its own (decidable in O(1) from the top of
`tryStack`), a direct call may use a *micro* context that skips
saving/restoring `fusedTmp`/`slotGen`/`slotEpoch`. `newTarget`,
`result`, and the pending numeric capture must still be saved (they
are read across the call). A micro-benchmark of 5M stashless calls
improved 639 → 601 ms (−6.0%, above the 1.5% abort threshold);
the effect on Closure itself is below the noise floor (the
estimated −15…30 ms is not resolvable on this VM).

Implementation note: the new `micro` flag must be written by every
context-push variant; a recycled frame otherwise mis-dispatches in
`popCtx` (found by `TestNumSpecDifferential` during development).
The Copilot review additionally found that the micro path in
`popCtx` did not clear the frame the way the slim/full paths do
(reference retention only, no correctness impact); that is fixed
in this PR.

## S3 record: copy-by-value captures — implemented, then reverted

This section is the record of a step that is **not in the code**.
It is kept in full because the design, the measurements and the
failure modes are the useful output of the spike.

### Design (as implemented)

A captured binding that is never written after its initialisation —
a `const`, or a parameter that is never assigned and does not alias
the `arguments` object — does not need to live in its home scope's
stash. Each closure that captures it copies the value into its own
*copy stash* at creation time. The copy stash becomes the head of
the closure's stash chain, in exactly the position the home stash
would have occupied, so levels for other bindings stay valid (a
surviving home stash adds one extra link, accounted for at
finalise time).

- Eligibility was decided by a new compiler pass,
  `decideCbvCaptures`, running before any `finaliseVarAlloc` of
  the subtree, under nine conditions (read-only access forms
  only; no dynamic/eval scope on any access path; plain function
  literals only — no arrows, methods, async or generator
  functions; for a `const`, every directly capturing literal must
  be created after the initialisation in program order (TDZ
  dominance); parameters of one function convert only together
  and only when `argsInStash` can switch off; functions with
  parameter patterns/initialisers excluded as homes; the home
  must not be top-level; and more), plus a crossing check
  (`cbvCrossingOk`) blocking conversion when a stash-resident
  binding of an intermediate scope is accessed from inside the
  capturing literal.
- Copies lived in the function object's own allocation
  (`funcCbvAllocN`, up to 8 captures; beyond that a separate stash
  was allocated). The home bindings became stack slots, so a fully
  converted scope allocated no stash at all (and block scopes got
  their enter/leave sizes adjusted).

### Measured effect — and the re-measurement

- At implementation time, interleaved A/B against the S5 state
  (6 rounds each) gave Closure medians of **971 → 884 ms
  (−9.0%)**, narrowly clearing the spike's pre-set criterion of
  ≥8%. Allocs fell by the predicted ~960k (3,077,074 → 2,117,077).
- **B/op rose by 39 MB (533.5 → 572.9 MB)**: a maker's stash
  (128 B class) was previously shared by the closures of one
  activation, whereas each closure now carries its own copy stash
  (the 96 B stash struct plus values), moving a closure allocation
  from the 208 B to roughly the 352 B size class.
- Re-measured after the review fix, under stricter conditions
  (S3 on/off at the fixed state, 20 interleaved rounds), the
  effect was **≈ −3.3%** (medians 868.9 vs 889.7 ms, paired-median
  ratio 0.967), with the allocation reduction unchanged. **That
  is below the pre-set 8% criterion under these measurement
  conditions.** The exclusions added by the fix cost nothing
  measurable on Closure (the benchmark program contains neither
  loop-head consts nor catch-scope consts: full-S3 vs fixed
  medians 871.5 vs 874.2 ms).
- Spillover while it existed: AsyncPromise allocations fell
  4,863,137 → 4,754,342 (−2.2%) with time unchanged within noise;
  Recursive was unchanged.

### Correctness history

The Copilot review of this PR — every finding verified by
reproduction before acting on it — found two serious correctness
bugs, both in S3. The common cause: `decideCbvCaptures` repairs
only a converted scope's `enterBlock`/`leaveBlock` pair, but two
scope shapes carry compile-time artefacts sized from the
pre-decision stash shape, which it does not repair.

1. **Classic-for iteration scopes.**
   `compileLabeledForStatement` emits `copyStash` instructions
   when the iteration scope has a stash at compile time. After
   conversion the block creates no stash, so `copyStash` copied —
   and, because the adjusted `leaveBlock` no longer pops,
   permanently substituted — the enclosing function's stash. A
   closure created before the loop then reads stale values
   (`42:42:7,7,7` came out as `1:42:7,7,7`). Arrow-function
   captures never convert, which is why the existing tests missed
   it; reproduction needs a function expression.
2. **Catch scopes with an `enterCatchBlock` replacement.** When
   the catch parameter is stash-resident (or the scope has
   `dynLookup`), the `enterBlock` is replaced by an
   `enterCatchBlock` holding *copies* of the compile-time sizes.
   The copies went stale when a catch-body `const` converted,
   corrupting the stack (an expected `17` became a `TypeError`;
   a repeated catch inside a loop corrupted arrays). Pattern
   parameters do not trigger the replacement and did not
   reproduce it.

**Fix (also reverted with the rest of S3).** Both scope kinds
were marked and excluded as conversion homes (`scope.iterScope`
at the two loop-head scope creations, `scope.catchEnterReplaced`
at the replacement site in `compileTryStatement`), and — after
the Copilot re-review rightly refused to rest safety on an
indirect dominance argument — the for-in/of source-evaluation
scope was excluded explicitly as well (`scope.declSrcScope`).
Establishing that these were the *only* affected shapes required
a full audit of every scope shape against the common cause
(function scopes, plain blocks including switch and class-name
scopes, unreplaced catch scopes, `with`, parameter scopes,
module/global homes). Regression tests were written before the
fix (the five scope-shape cases failed first), the fix's own
mutation testing detected dropping either exclusion flag, and
the re-review verdict was *conditionally acceptable* with both
conditions discharged by that verification. The full Test262
suite and race runs passed at the fixed state.

### Why it was not adopted

- **Effect below the bar.** Under the stricter re-measurement
  the step is worth ≈ −3.3% on Closure, not the −9.0% first
  measured — below the spike's own pre-set 8% criterion.
- **Byte cost.** B/op +39 MB against the allocation-count win.
- **Complexity.** The spike commit alone was +1,054 lines
  (a new compiler analysis pass of ~800 implementation lines,
  plus ~470 lines of tests across the follow-ups) — the largest
  single complexity addition in this PR, against +26 lines for
  S1. The eligibility rules (nine conditions, a crossing check,
  and three exclusion flags added during the fix) are invariants
  every future compiler change has to respect.
- **Demonstrated correctness risk.** The two review-found bugs
  above are the concrete form of that risk: both were invisible
  to the existing test suite (one needed a function-expression
  capture, the other a specific catch shape), and ruling out
  further instances took a full scope-shape audit. Keeping S3
  would have kept that verification burden on every later change
  to scope or capture handling.

The user weighed ≈ −3.3% on one benchmark against that ongoing
burden and directed the revert; S1, S2 and S5 — which carry the
bulk of the round's improvement (−28.6% cumulative through S2) —
merge without it. If a slimmer stash representation is ever
introduced, the B/op trade-off above is the first thing to
revisit, and this record is the starting point.

## Verification (final state, S3 reverted)

- `go vet ./...` clean; `go test -short ./...` passes.
- Full Test262 (`go test ./jswani`, non-short): passes — after one
  fix. The full run initially failed exactly one test,
  `computed-property-names/class/static/method-number-order.js`:
  S2's key-order splicing placed the virtual length/name ahead of
  array-index keys, but `[[OwnPropertyKeys]]` always sorts index
  keys first (length/name are only the first *string* properties).
  Bisected to S2 (the base and S1 pass, S2 fails), fixed by
  inserting length/name after the leading index run, with a
  regression test (`TestLazyLenNameOrderWithIndexKeys`). This is
  why the full suite, not just the short one, matters for
  representation changes.
- Race: the new and affected tests pass under `-race`
  (`jswani/tests`, and the engine package in short mode). During
  development the full Test262 suite also passed under `-race`
  (507 s, at the with-S3 state; the reverted final state removes
  code rather than adding any).
- Mutation testing (mutants restored from backup copies, never
  `git checkout`): at the steps' critical points. The S1/S2/S5
  mutants were detected, including the S2 index-order mutant (by
  the new regression test). One honest qualification: the S5
  guard mutant (`canPushCtxMicro` forced true) was *not* caught
  by the dedicated micro-context tests but *was* caught by the
  wider suite (`TestCallFastPath`, `TestIssue78DirectCallSemantics`,
  `TestNumCaptureFusion`). (The S3 mutants were all detected too;
  they are recorded in the S3 section's history.)
- All-19-benchmark check on the final branch: no large regression
  anywhere. The Mandelbrot win over the go-quickjs interpreter is
  kept (155.3 vs 173.6 ms) and so is StringLarge (857.6 vs
  1033.0 ms), at the spot check above.
- The revert itself was verified by reconstruction: the final
  branch contains only the S1, S2, S5 and review-fix commits on
  top of main 22bfbf3; no `cbv` symbol, capture-conversion pass or
  S3 test file remains in the tree (grep-verified), and the kept
  files are byte-identical to the reviewed branch.
