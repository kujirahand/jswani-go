# NBody follow-up: Math call fusion (C1) and compound-assignment slot hand-off (C2) — C1 adopted under a re-scoped bar, C2 not adopted (Issue #180)

[日本語版はこちら](nbody-180-ja.md)

## Verdict

Both measures from the Issue #180 analysis were implemented in full,
validated for semantic equivalence, and measured with controlled
same-tree A/B comparisons. **Neither met its pre-registered adoption
bar, so neither is adopted and no pull request was made.** The full
implementation is preserved as a patch next to this record
(`c1-c2-full.patch` in the working notes) so a future attempt does
not have to start over.

| Measure | Pre-registered bar | Result |
| --- | --- | --- |
| C1: fuse calls to pure `Math` methods | NBody ≥ 5% faster in controlled A/B; no other benchmark > 2% slower | NBody samples straddle the bar (quiet-machine median ≈ −4%, mean ≈ −5%); not established. Other benchmarks: no regression (see below) |
| C2: compound-assignment slot hand-off | NBody ≥ 3% faster in controlled A/B; shape changes between read and store detectable by mutation testing | NBody ≈ −1% on average. **Bar missed.** Mutation detection: satisfied |

**Update (2026-12-17):** after the quiet-environment re-measurement
recorded at the end of this document, the bar for C1 was re-scoped
by the project owner's decision and C1 was adopted; see
"Adoption of C1 (revival)" below. C2 remains not adopted. The
sections above are the record as it stood at each step and are kept
unchanged.

## What was implemented

### C1: `stackMathCall`

A fusion in the style of `stackStrCall`: the sequence
`loadGlobalCached("Math"); getPropCallee(name); argLoads…; call/callNum`
is replaced at its head by one instruction that, at run time,

1. reads the `Math` binding purely (`loadGlobalCached.readCached`,
   extended — see below),
2. resolves the callee through the same inline caches as
   `getPropCallee`,
3. verifies the callee object is one of this Runtime's standard
   Math method objects (a table built by `getMath`), and uses the
   kind the callee actually is — so `Math.sqrt = Math.abs` evaluates
   `abs`, exactly like the generic path,
4. reads the absorbed arguments purely and converts them only when
   their kind converts without user code (int/float/bool/null/
   undefined/string); objects (valueOf), Symbols and BigInts decline
   to the original sequence,
5. evaluates the pure function directly (`evalMathPure`), replicating
   the builtins' edge behaviour (−0, NaN, `Math.round` half cases,
   `Math.max`/`min` converting every argument, and so on).

`readCached` had to be extended twice before the fusion fired at all
inside functions (it never fired in NBody as first written):

- It originally required the current stash to be the global stash.
  It now walks the stash chain the way `loadDynamic` would resolve
  the name, declining on any scope that binds the name (including
  bindings a direct `eval` created at run time) and on any `with`
  scope, whose binding checks can run user code.
- The global load cache is only populated by reads from the global
  stash, so from inside a function it stays cold. `readCached` now
  falls back to a pure read of the global object's own property
  (plain data values only; getters and not-yet-materialised template
  properties decline).

### C2: compound-assignment slot hand-off

`regGetPropDup`, when it resolves an own data property through its
shape IC (depth 0), records `{read IC, object, shape, slot}` in
`vm.dupSlot`. `arithSetProp` is paired at compile time with the
nearest preceding same-name `regGetPropDup` and, at store time,
re-validates the recording in full (paired IC, receiver identity,
shape, not dictionary mode, slot non-empty and not a
`*valueProperty`) and writes through the recorded slot instead of
re-running the store IC's shape validation.

Supporting change: `regSrcOf` gained an `rkGlobal` operand kind so a
global-variable receiver (`loadGlobalCached; _dup; getProp`, the
top-level form) also becomes a `regGetPropDup`. Its `get` is the same
pure `readCached`. `regCmpJumpK` explicitly excludes `rkGlobal`
(it indexes the stack by slot); the loop fusions require `rkLocal`
and are unaffected.

## Correctness validation (all passing, with the fusions on)

- Semantic batteries written before the optimisations
  (`jswani/tests/math_call_semantics_test.go`,
  `jswani/tests/compound_slot_semantics_test.go`): tampered methods
  and `Math` object, getters, `eval`-created shadowing bindings,
  valueOf ordering, Symbol/BigInt TypeErrors, RHS mutations between
  read and store (delete, add, defineProperty to accessor /
  non-writable, receiver reassignment), nested compound assignments,
  prototype and frozen receivers.
- On/off differential batteries (internal tests): every case is run
  twice per mode — the first run warms the inline caches through the
  generic path, the second is the one that can take the fast path.
  Single-run cases proved vacuous during this work (a cold IC always
  takes the generic path) and were rewritten in warmed form.
- Firing proofs (opcount build): NBody executes the fused Math path
  720,000 times and the slot hand-off 5,400,000 times per run;
  PartialSums 2,350,080 Math calls; the other 17 benchmarks fire
  neither fusion, and their compiled instruction sequences are
  byte-identical with the fusions on and off.
- Mutation testing (mutants restored from backup copies):
  - C1 callee-identity check removed — **killed** (replaced/swapped
    method cases).
  - C1 pure-kind argument gate removed — **killed**
    (`Math.max` skipping later valueOf calls after an early NaN).
  - C1 stash-chain shadow walk removed — **killed** (binding created
    by a later `eval` in an enclosing function scope).
  - C2 shape check removed — **killed** by the opcount test (the
    shape-changing iteration incorrectly took the hand-off; the
    resulting value stayed correct because shape growth is
    append-only, which is why the count, not the value, detects it).
  - C2 receiver-identity check removed — **survived, and analysed as
    redundant**: the write always targets the receiver's own slot,
    and (shape, slot) fixes the property name, so the IC, dictionary
    and slot-content checks carry the safety.
  - C2 `*valueProperty` slot check removed — **killed**
    (defineProperty-to-accessor case).
- `go vet ./...`, `go test -short ./...`, full `go test ./jswani`,
  `go test ./jswani/tests ./benchmarks` (expected result strings
  unchanged), and `-race` on the affected paths all pass. One
  adjustment was needed: the new instruction type switch tripped
  `TestReprGuardValueAssertions` (cap 79); it was rewritten with
  type assertions in the existing style instead of raising the cap.

## Measurements

Method: same-tree A/B — each variant compiled with the fusion flags
on/off, runs interleaved, medians reported. This machine is shared
and its absolute speed swung by more than 2× between sessions
(NBody baseline 0.92–2.33 s), so only within-session relative numbers
are meaningful, and loaded sessions are marked.

NBody, C1 only (wall clock): −10.2%, −3.9%, −5.4%, −1.8%, −2.9%
(25 rounds), and +2.6% / +1.7% / +3.7% (CPU time) in loaded sessions.
Deterministic bound: the fusion removes exactly 2 executed
instructions per call — 1,440,000 of 54,145,199 per run (2.7%) — plus
the native-call plumbing inside the `call` instruction, which the
instruction count does not capture. The Issue #180 analysis put the
whole `Math.sqrt` call column at ≈10% of NBody with ≈2% being the
`sqrt` body, so a quiet-machine effect of ≈5% is plausible but was
not established repeatably.

NBody, C2 only: −3.2%, +1.2%, −0.6%, and ≈ +0.5…+2% in loaded
sessions — centred near −1%, well under the 3% bar. The saving per
store is one atomic load and a few comparisons inside the store IC;
5.4M stores cannot repay more than ≈1–2%.

Both together tracked C1 alone within noise (−5.8%, −3.2% in the
quiet sessions).

PartialSums improved ≈ −10% in every sample (C1 fires 2.35M times
there and the benchmark is call-dominated), which confirms C1 is a
real optimisation for Math-heavy code in general — just not a
proven 5% on NBody specifically.

One wart worth recording: building the Math method table touches
every method name on the global Math object, which materialises all
of them — about +100 allocations once per Runtime (≈ +4 KB; a fresh
Runtime running `Math.sqrt(1);` allocates 132 times against 31 on
main). Repeat runs on one Runtime allocate identically (38 per
NBody run on both trees). A revival should build the table lazily,
per method actually used.

## What would change the conclusion

- Re-measuring C1 on a quiet machine (this VM's tenants made even
  CPU-time comparisons flip sign between sessions). If a quiet
  controlled A/B shows ≥ 5% on NBody, C1 alone is worth reviving —
  with the lazy method table above.
- C2 would need a different mechanism than skipping one shape
  validation; the measured ceiling of this design is ≈1–2%.

The go-quickjs comparison is unchanged: with nothing adopted, NBody
stays at ≈5.2× the go-quickjs interpreter (JIT excluded), as
recorded in the Issue #180 analysis.

## Re-measurement of C1 in a quiet environment (2026-12-17/18)

Following the note above, C1 was revived on its own — with the lazy
method table this time — and re-measured. The lazy table replaces
the eager build (which materialised all 31 methods at `getMath()`
time) with per-method capture: an identity is recorded only when a
fused call for that method first fires, and only while the Math
object is still in its templated, never-written state
(`propGen == 0`, i.e. no own property was ever assigned, defined or
deleted), where the stored value provably is the object the
template factory created. Entries are keyed on the object itself,
so `Math.sqrt = Math.abs` keeps resolving the abs object to its own
kind, exactly like the generic path. A fresh Runtime running
`Math.sqrt(2);` now allocates 66 times against 63 on main (same
harness) — the eager version's ≈ +100 is gone (+3 for the capture
map). `TestMathCallLazyTable` pins this behaviour.

The measurement ran in two parts, both paired on/off rounds of the
same tree (`GOMAXPROCS=1`, one pinned core), with process CPU time
(user+sys) as the primary metric because wall time on this shared
VM (1.5 shared CPUs) is meaningless under load:

- Part 1, 24 rounds, was NOT quiet (load average median 3.5, peaks
  10.9; other tenants compiling). NBody CPU median +2.0% with a
  standard deviation of 8.7 points — noise-dominated.
- Part 2, 16 rounds in a genuinely quiet window after a VM restart
  (load median 1.4, no competing jobs): NBody CPU median **+3.68%**,
  mean +3.64%, sd 1.46, all 16 rounds positive (+1.0% to +6.1%);
  the 95% confidence interval is roughly [2.9%, 4.4%] and excludes
  5%. Wall time agrees (median +3.73%; on 898.7 ms/op vs off
  924.6 ms/op). PartialSums CPU median **+11.85%**, all 16 rounds
  ≥ +9.2%.

Verdict: **C1 is not adopted.** The quiet re-measurement the
previous section called for has now been done, and it resolves the
question the other way: C1's true NBody effect is ≈3.7% (matching
the earlier quiet-session median of −3.9%), reproducibly below the
pre-set 5% bar. The PartialSums improvement of ≈12% is real and
consistent across every campaign, so the implementation is
preserved (`c1-lazy.patch`, 11 files, with tests) for the case the
criterion is ever re-scoped from "NBody ≥ 5%" to Math-heavy
benchmarks in general. Raw data: `ab_results.csv` (part 1),
`ab_results_quiet.csv` (part 2), driver `measure_ab.py`.

## Adoption of C1 (revival) — 2026-12-17

The re-measurement above settled C1's true NBody effect at
≈ +3.7% — real, but reproducibly below the pre-registered
"NBody ≥ 5%" bar, so under that bar C1 stayed unadopted. The
project owner then re-scoped the criterion: the PartialSums
improvement of ≈ +12% was consistent across every measurement
campaign, the other 17 benchmarks cannot regress (the fusion
never fires there and their instruction sequences are unchanged),
and the fixed cost had been removed by the lazy method table.
**Decision: adopt C1 as an optimisation for Math-heavy code in
general, with the NBody bar explicitly set aside — not silently
dropped.** This section exists so the record shows the bar was
missed first and re-scoped afterwards. C2 remains not adopted.

The revival is the lazy-table implementation preserved as
`c1-lazy.patch` (11 files), applied to main `1583468` (after the
Issue #52 stage-2 merge). The only conflict was one line in
`compiler_regops.go`: PR #185 had inserted `p.fuseElemCopy()`
into the pass order, and `p.fuseStackMathCalls()` now sits right
after `p.fuseStackStrCalls()` as before.

Re-verification on current main, all passing:

- `go vet ./...`, `go test -short ./...`, full `go test ./jswani`
  including the Test262 suite (TestTC39, run against the real
  checkout), and `-race` on the Math call paths.
- Mutation testing, re-run on current main (mutants restored from
  backup copies): M1 callee-identity check removed — killed
  (replacedMethod, mathObjectReplaced, lazy-table and
  differential tests fail); M2 pure-kind argument gate removed —
  killed (`Math.max` coercion-after-NaN case); M3 stash-chain
  shadow walk removed — killed (evalShadow cases).
- All 19 benchmark programs: run results (`__result`) identical
  with the fusion on and off; the compiled instruction listings
  are identical on/off for the 17 programs where the fusion never
  fires (Mandelbrot and StringLarge included, so their standing
  against the go-quickjs interpreter is structurally unchanged);
  firing counts on the two Math-heavy programs are 719,999 fused
  calls per NBody run and 2,350,077 per PartialSums run (the few
  calls before the first capture take the generic path).
- Confirmation A/B on current main (same-tree on/off, paired
  rounds, process CPU time as primary metric; negative = fusion
  on is faster): two 16-round runs under moderate load (load1
  medians 1.6 and 3.0, peaks ≈ 6–7 from other tenants) gave
  NBody medians of −2.87% and −2.46% (10/16 and 11/16 rounds
  improved) and PartialSums medians of −9.35% and −7.63% (13/16
  and 16/16 rounds improved) — the same direction and rough
  magnitude as the quiet-window campaign (−3.68% / −11.85%),
  attenuated by the noisier conditions.

## Review follow-up — 2026-12-17

The strict review of PR #188 (agy, Gemini 4 Neon, with every
finding verified against the code and by reproduction) found two
real semantic bugs in the fused path. Both are fixed in this PR;
the review verdict before the fixes was "do not merge".

1. **`loadGlobalCached.readCached` ignored the global lexical
   bindings.** The stash walk stopped before the global stash
   itself, so a name bound by a top-level `let`/`const`/`class`
   fell through to the direct global-object read. Reproductions:
   a global `let x` argument was replaced by `globalThis.x` once
   the call site warmed (`5,4,4` instead of `5,5,5`); a TDZ read
   returned the `globalThis` value instead of throwing
   `ReferenceError`; and a `let Math` in a later script did not
   shadow the standard Math for a warmed call site (returned 3
   instead of 42). Fix: `readCached` now declines any name bound
   in the global stash itself. The same review pass also aligned
   the cache-hit branch to decline accessor descriptors, matching
   the direct-read branch. Regression tests:
   `globalLetArgShadow`, `globalLetTDZ`, `globalLetMathSameScript`
   and `TestMathCallGlobalLetAcrossScripts`; removing the new
   check makes all of them fail (mutant killed).
2. **`Math.max`/`Math.min` skipped coercion after a pure NaN.**
   `evalMathPure` returned NaN at the first NaN argument without
   checking the rest, while the generic builtins coerce every
   argument (and can throw, e.g. on a `Symbol`). `Math.max(NaN,
   objWithValueOf)` therefore lost the observable conversion
   (5 `valueOf` calls instead of 9 over three warmed iterations).
   Fix: convert all arguments first, then apply the NaN shortcut.
   Regression tests: `maxMinPureNaNCoercesLaterArgs` plus
   differential cases; restoring the early return makes them fail
   (mutant killed).

Test strengthening from the same review: post-capture tampering
cases (replace / swap / delete / getter-ify / replace the whole
Math object *after* a warm loop has captured the standard method)
in both the semantics suite and the differential battery; the
remaining 13 fused methods (acos…tanh) exercised in a loop in the
differential battery; the opcount test now re-runs a warmed
sqrt-only program after replacing `Math.sqrt` and requires zero
direct evaluations and the replacement's results; a malformed
`atan2` differential case (operator precedence discarded the
value) was fixed.

Mutation re-check after these changes: M1 (identity check
removed) — killed (differential); M3 (shadow walk removed) —
killed (evalShadow cases); M2 (pure-kind gate removed) — now
**survives**: with the convert-all-first max/min fix, the gateless
path converts every argument through the same `ToFloat` machinery
and was observably equivalent to the generic path on all probed
cases (throwing `valueOf`, `Symbol.toPrimitive`, null-prototype
objects, BigInt, mid-call `Math` replacement). The gate stays in
the code as the guard that keeps the fused path from running user
code at all; the survival is recorded here rather than hidden.
