# Speedup log (Issue #5)

[日本語版はこちら](speedup-ja.md)

A concise record of the performance work on the jswani engine.
Measurements are allocations per operation (`go test -bench -benchmem
-benchtime=1x` on the development VM), the deterministic figure on a
shared VM; wall-clock times vary too much between runs to quote.
Full benchmark tables live in [benchmarks.md](benchmarks.md).

## Pass 1 — integer cache and cheaper float conversion (PR #17, merged 2026-12-11)

Found by CPU-profiling Mandelbrot and N-Body: `floatToValue` ≈32%,
`toNumeric` ≈22%, `runtime.convT64` ≈17% cumulative.

- **Small-integer cache**: `intToValue` only cached -256..-1, so 0 and
  positive integers allocated on every use. The cache now covers
  -256..1023.
- **Cheaper `floatToInt`**: `math.Trunc` replaced by a range check plus
  an `int64` round-trip (NaN and ±Inf fail the range check; the -0
  exclusion is kept).

Results (allocs/op): Recursive 32,582 → 162; FannkuchRedux
86,108 → 67,353; SpectralNorm -3.0%; NSieve -1.7%; PartialSums -1.2%.
Float-dominated benchmarks (Mandelbrot, N-Body) barely move in
allocations; their gain is CPU time only.

## Pass 2 — fast path for `Array.prototype.push` (PR #18, merged 2026-12-11)

Found by allocation-profiling ArrayOps: `generic_push` was a top
allocator, and push was the only common array method without a fast
path (pop already had one).

- A real `*arrayObject` with a writable length is now handled directly:
  the length is read from the object instead of the string-keyed
  `getStr("length")` / `setOwnStr("length", …)` round-trip. Element
  writes still go through `obj.self.setOwnIdx`, so prototype setters,
  extensibility checks and sparse-array conversion behave exactly as in
  `generic_push`. Other receivers still use `generic_push`.

Result (allocs/op): ArrayOps 3,752,888 → 3,311,285 (-11.8%); other
benchmarks unchanged within noise.

## Pass 3 — numeric fast paths and fused multiply-add (Issue #5)

Profiling Mandelbrot showed three hot spots: `toNumeric` (about 22%
cumulative), `_mul` (36%) and `floatToValue`/`floatToInt` (about 57%
combined). `toNumeric` re-canonicalised `valueFloat` operands through
`floatToValue` on every arithmetic operation, allocating a fresh box
for a value that was already a float.

- `_add`, `_sub`, `_mul` and `_div` now take a numeric fast path when
  both operands are `valueInt`/`valueFloat`, skipping `toNumeric`
  entirely. Non-numeric operands use the extracted `addValues` /
  `subValues` / `mulValues` helpers, which are the previous generic
  bodies unchanged, so BigInt mixing, string concatenation and
  `valueOf` order behave exactly as before.
- `(a*b) +/- X` and `(a*b) +/- (c*d)` compile to fused instruction
  pairs: `_mulToTmp` converts and multiplies the left operands and
  parks the product unboxed in a per-activation slot
  (`vm.fusedTmp`), the trailing operand(s) are then evaluated and
  converted in the usual position, and `_tmpAdd` / `_tmpSub` /
  `_tmpAddMul` / `_tmpSubMul` combine. Evaluation and conversion order
  is identical to the generic sequence — an earlier stack-form design
  that evaluated the trailing operands before converting the left
  ones was rejected in review because a `valueOf` that mutates a
  trailing variable must be observed (there is a regression test).
  The tmp slice is saved and restored with the vm context, exchanged
  on `pushCtx` and recycled through a spare slot, and `suspend`
  stores a private copy, so fused patterns stay correct across calls,
  recursion, direct `eval`, `yield` and `await`.

Result (allocs/op): Mandelbrot 5,708,878 → 1,461,749 (-74%),
N-Body 4,055,026 → 1,504,515 (-63%), SpectralNorm
3,446,700 → 2,656,415 (-23%), PartialSums 1,304,250 → 1,019,025
(-22%). Other benchmarks are unchanged within noise. Tests:
`jswani/tests/fused_ops_test.go` (semantics, conversion order,
re-entrancy, suspension) and `jswani/fused_ops_internal_test.go`
(emission and the write-before-read pairing invariant).

## Pass 4 — numeric expression mode (Issue #21, PR #25 and the PR-1 follow-up)

The design posted on Issue #21 chose tagged slots over a static
float proof: a slot holds either an unboxed float64 or an ordinary
Value, so no type proof and no deopt are needed, and values that
come from arguments or properties can still take the fast path.

- PR-0 (PR #25) added the instructions only: `_toNum`, `_nConst`,
  `_nAdd`/`_nSub`/`_nMul`/`_nDiv`, `_nNeg`/`_nPlus`, `_nCmp`,
  `_nBox`, operating on the existing `fusedTmp` slots.
- PR-1 connects the compiler: an arithmetic tree with at least two
  operators (and no string literal) is compiled with
  `emitNumericTree`, which reserves the tree's slots by moving
  `fusedDepth` above them while the tree is emitted, so fused
  patterns inside leaf expressions cannot clobber live results.
  Relational comparisons with an arithmetic side use `_nCmp`.
  Each operator still converts its operands at exactly the generic
  position, preserving `valueOf` order. The fused multiply-add
  forms remain for the shapes numeric mode does not take (the
  fused emission test now disables numeric mode to test them in
  isolation). `enableNumericExpr` can turn the mode off for
  differential testing.

Result (allocs/op): Mandelbrot 1,461,752 → 495,493 (-66%),
N-Body 1,504,539 → 1,054,445 (-30%), SpectralNorm
2,656,409 → 1,200,968 (-55%), PartialSums 1,019,026 → 775,456
(-24%). Test262 still passes in full. Remaining: numeric slots for
`var` locals themselves (PR-2 of the Issue #21 plan), which should
remove the one remaining box per store in Mandelbrot's inner loop.

## Pass 5 — numeric local slots (Issue #21, PR-2)

Eligible var bindings now live in numeric slots: tagged entries in
the fusedTmp frame at `numTmpDepth + slotNo`, above the program's
numeric tmp region (`Program.numTmpDepth` is the tracked maximum
fusedDepth). The compiler emits `loadNumVar`/`storeNumVar`
access-point placeholders for numeric reads/writes of var bindings
(arithmetic-tree assignments and initializers, identifier copies,
and leaves of numeric trees); `finaliseVarAlloc` rewrites them to
slot forms when the binding is eligible, and to boxing stack,
stack1 or stash forms otherwise. Generic loads/stores/inits of an
eligible binding are rewritten to `loadSlotBoxed`/`storeSlot`/
`storeSlotP`, which box only at the boundary.

Eligibility: function scope, var, not an argument, all access
points in the simple set, and numeric uses at least as frequent as
generic loads — a generic load of a slotted value re-boxes it, so
generic-dominated bindings (loop counters, `+=` accumulators) stay
on the stack and are unchanged.

Slots need no entry initialisation: `vm.slotGen`, parallel to
fusedTmp, records the activation epoch that wrote each index, and
epochs come from a monotonic allocator that is never restored with
a context (restoring them would repeat epochs across sibling
calls, whose slot slices recycle through the spare — a review
finding, now covered by a regression test). Suspend copies the
generation array with the tmp array.

Result (allocs/op): Mandelbrot 495,493 → 2,634 (-99.5%),
N-Body 1,054,445 → 854,390 (-19%), SpectralNorm and PartialSums
unchanged. Test262 still passes in full. Remaining from the
Issue #21 plan (PR-3): compound assignment (`+=`) in numeric mode,
which is what the accumulator-heavy benchmarks need, and a
decision on folding the fused multiply-add forms into numeric mode.

## Tried and dropped

- **Thinning the interrupt check** in `vm.run` (checking
  `vm.interrupted` every ~100 instructions instead of every
  instruction): breaks the established semantics that an interrupt
  raised inside a Go callback takes effect on the next instruction.
  Four existing interrupt tests fail and the captured stack position
  changes. Not adopted.

## Candidates not yet done

- Property access: repeated string-map lookups in `getProp` /
  `baseObject.getStr` (map hashing is roughly a fifth of N-Body /
  ObjectAccess profiles). Needs a cache design that stays correct
  under property addition, deletion and prototype mutation.
- Float boxing: pass 3 removed the re-boxing inside arithmetic and
  the intermediate box within fused multiply-add patterns, and
  pass 4 (Issue #21) removed the intermediate boxes inside larger
  arithmetic trees. What remains is the box when a result is stored
  into a Value local, passed as an argument or stored into a
  property; the Issue #21 plan covers locals with numeric slots
  (its PR-2), and the rest likely needs a value-representation
  change, not a local fix.


## Sixth speedup pass: numeric compound assignment (Issue #21, PR-3)

- Compound assignments (`+=`, `-=`, `*=`, `/=`) to identifiers now
  compile through the numeric access points: the target is loaded
  into a tmp register, the right-hand side is evaluated into the
  next register (as a numeric tree when it is one), the numeric
  operator combines them, and the result is stored back. Evaluation
  and conversion order match the generic path exactly (target read
  first, conversions inside the operator).
- Accumulator variables thereby gain numeric access points and
  become eligible for numeric local slots: PartialSums allocs fell
  53% (775,516 → 364,185) and SpectralNorm allocs fell 66%
  (1,201,129 → 404,776). Mandelbrot (2,633) and N-Body (854,311)
  are unchanged, and StringConcat also improved
  (2,137,837 → 1,968,494).
- A nested compound assignment inside the right-hand side
  (`a += (b += 2)`) initially overwrote the saved target register;
  the compiler now reserves both temporaries for the whole
  right-hand side emission. Found by review, covered by regression
  tests and a mutation check.
- Decision on the fused multiply-add instructions: they are kept.
  Numeric expression mode subsumes them for pure arithmetic trees,
  but fused instructions remain the fast path for trees containing
  string literals and the fallback when numeric mode is disabled.
- Remaining follow-ups (not in this pass): `%=` and other compound
  operators, `let`/`const` slots, and three-address forms.


## Seventh speedup pass: fixing the BinaryTrees and NSieve regressions (Issue #21 follow-up)

The full comparison posted on Issue #21 showed two regressions
against the pre-#21 baseline. Both are fixed here, with no other
benchmark moving:

- BinaryTrees 1,082,996 → 951,258 allocs/op (baseline 952,563).
  Root cause: `setFusedTmp` grew the tmp slices by exact size, so
  every fresh activation paid several allocations (profile:
  setFusedTmp was 12% of all allocations), and the single spare
  slice could not serve deep recursion. The growth is now
  geometric and finished activations return their slices to a
  per-VM pool (stack), so call-heavy numeric code allocates no
  tmp slices after warmup.
- NSieve 2,551,949 → 2,060,549 allocs/op (baseline 2,060,547).
  Root cause: `k += i` (PR-3) made the loop counter eligible for
  a numeric slot, and its generic read as an array index
  (`flags[k]`) then re-boxed the value every iteration. Bindings
  used as a bracket index are now excluded from numeric slots.

A review note: the epoch-wraparound handler now also clears the
pooled generation slices.

## Pass 8 — shapes, slots and a read inline cache (Issue #33)

Profiles showed property access dominating the remaining time
(map hashing and lookup were roughly a quarter of ObjectAccess +
NBody CPU). The pass follows the design posted on Issue #33
(name-sequence shapes plus a monomorphic site cache; a
pointer+version cache was measured to hit ~0% on this suite
because the hot benchmarks are same-shape / many-instance):

- PR-0: centralised all direct `values`/`propNames` accesses
  behind `own*` helpers, no behaviour change (allocs identical).
- PR-1: a *shape* is an immutable node holding only the property
  name sequence (no attributes, no prototype), shared through a
  per-Runtime transition table; values live in a per-object
  `slots []Value` under the same raw/`valueProperty` convention
  as the old map. Because a shape says nothing about attributes
  or prototypes, the invalidation surface is minimal: plain
  assignment and `defineProperty` keep the shape, only structural
  changes move it (last-property delete steps back to the parent
  shape; anything else structural demotes to dictionary mode).
- PR-2: `getProp`/`getPropRecv`/`getPropCallee`/
  `getPropRecvCallee` became pointer instructions holding an
  `atomic.Pointer[icEntry]`; a hit needs an exact `*baseObject`
  in shape mode with a pointer-equal shape, and returns the slot
  (raw value, or a getter-less `*valueProperty`'s value) with no
  allocation. Misses stop registering after 8 attempts
  (megamorphic guard). A shared-Program race test covers the
  atomic publication.
- Results: see docs/benchmarks.md, "Eighth speedup pass".
- PR-3: the write side got the same treatment. All eight
  `setProp*` instructions are pointer instructions with their
  own entries; a hit writes `slots[slot]` directly, which is
  exactly the branch `setOwnStr` takes for a raw slot (an own
  data property shadows prototype setters, and a raw slot is by
  convention a writable default-attribute property). Anything
  stored as a `*valueProperty`, missing, on a prototype, or on a
  non-plain object stays on the generic path.
- Noted for later: prototype-hit caching needs validity cells
  (separate issue).

## Pass 9 (reverted): opcode dispatch (Issue #34) — a negative result

The hypothesis: `code[pc].exec(vm)`, one interface call per
instruction, was the largest remaining cost (vm.run itself was
35.1% flat on Recursive+Mandelbrot), so dispatch should move to
an opcode switch loop. The hypothesis was wrong for this
engine, and the way it failed is the interesting part.

What was built (PRs #44-#48): a build-tagged instruction
counter (PR-0, kept); lowering at finalisation to a parallel
`ops []opWord` array of 8-byte fixed words with the same indices
as `code` (PR-1); native opcodes for jumps, stack loads/stores
and loadVal (PR-2) and for the numeric/fused and generic
arithmetic instructions (PR-3); then a localised pc and
interrupt checks thinned to every 128 instructions. Unconverted
instructions fell back to `exec` (opGeneric).

Three findings, in the order they surfaced:

1. **The benchmarks never ran the new loop.** The loop was
   gated on the entry Program's `hasNativeOps`, but a script's
   top-level Program holds few converted instructions (loops
   and loads live in the function Programs), and JS-to-JS calls
   continue inside the same `run()`. A profile showing
   `runCode` at 100% cumulative exposed it. The "neutral"
   results reported for PR-2/PR-3 were legacy loop versus
   legacy loop. Lesson: a dispatch change needs a test or
   counter proving the new path is actually taken, not just
   equivalence tests (those forced the new loop and did pass).
2. **Forced on, the switch loop is slower.** Interleaved,
   4 rounds, -benchtime=10x, versus main: NBody +14.8%,
   Recursive +4.4%, ObjectAccess +2.8%, BinaryTrees +2.3%;
   only pure-numeric Mandelbrot improved (-3%).
3. **The skeleton alone costs +31-42%.** An ablation with
   every instruction left generic — the switch loop as pure
   overhead — measured Mandelbrot +42%, NBody +35%,
   Recursive +31%. Native conversion recovered only part of
   that tax, so no realistic conversion order could break even.

Why the fixed cost is so large (analysis reviewed by the
design's author and an independent reviewer):

- A native case saves only one indirect call over its `exec`
  body; the body itself is unchanged and dominates.
- The generic path is the legacy loop's work *plus* the ops
  fetch and bounds check, the switch dispatch, a pc
  store/reload pair around every delegated `exec`, a
  program-change comparison and two counters — and the heavy
  instructions (call, property access, return) all take this
  path in a partial conversion.
- Go's ABI has no callee-saved registers, so a localised pc
  (the classic threaded-code win in C) is spilled and reloaded
  around every non-inlined call anyway; pc localisation
  bought almost nothing.
- The legacy dispatch is one shared indirect branch that the
  CPU predicts well because the instruction at a given pc is
  almost always the same type; the switch's jump table is
  also one indirect branch, so there was little prediction
  advantage to win.

Conclusion: at this engine's instruction granularity and call
structure, partial opcode conversion cannot repay the generic
boundary's fixed costs, and a full conversion would mostly
move the same bodies into a larger switch. What works in Go
is reducing the *number* of instructions executed (fusion,
as in Pass 7) and the cost of the heavy instructions
themselves (inline caches, Pass 8; call paths), not changing
the dispatch mechanism. PRs #45/#47/#48 were reverted; the
PR-0 counter remains as infrastructure. Numbers also in
docs/benchmarks.md, "Ninth speedup pass (reverted)".

## Pass 10: prototype-side inline cache (Issue #42)

- Extended the Pass 8 read IC to properties found on the
  prototype chain: the entry stores the receiver shape and
  the shape of every link up to the holder (depth <= 4), no
  object identities and no validity cells. A hit re-walks the
  live prototype pointers and re-checks each link's shape, so
  invalidation needs no bookkeeping at all.
- ObjectAccess improves by roughly 3.5-8% (median vs quiet
  batch; the shared VM is noisy), a method-call micro-benchmark
  by about 4% in the quiet batch. Dictionary-mode links such
  as Object.prototype are deliberately not cached.
- Full record: docs/benchmarks.md, "Tenth speedup pass".

## Twelfth speedup pass: numeric instruction fusion (Issue #52, stage 1)

- A peephole pass fuses the numeric compiler's
  loadNumSlot/_n*/storeNumSlot sequences into 3-address
  instructions that read numeric slots directly, cutting
  Mandelbrot's executed instructions by 34.9% (loadNumSlot
  -86.6%, storeNumSlot -50.5%), PartialSums by 22.2% and
  NBody by 10.0%, with wall-clock gains of roughly 20-26%
  for Mandelbrot in quiet batches and allocations unchanged.
  FannkuchRedux is unaffected (-0.2% of instructions); its
  load fusion is stage 2 of Issue #52.
- Full record: docs/benchmarks.md, "Twelfth speedup pass".

## Thirteenth speedup pass: function-call overhead (Issue #35)

- `new` on plain functions now enters the constructor body
  directly in the VM (`_newCall`/`_newFixup`) instead of the
  Go-side __call route: BinaryTrees improves about -9 to
  -12% in time and -20.0% in allocations (679,456 ->
  543,601, one allocation per construction). Plain functions
  that use no numeric slots also get a slim context push
  (no fusedTmp/slotGen swap); Recursive improves about -3%
  (the swap is only part of the per-call fixed cost — the
  rest is dispatch and the enter sequence itself).
- Full record: docs/benchmarks.md, "Thirteenth speedup pass".

## Fourteenth speedup pass: element-access load fusion (Issue #5 candidate 1, Issue #52 stage 2)

- `a[i]` with both operands in local slots now compiles to a single
  `getElemLocal`/`setElemLocal` instruction, and the generic
  `_setElem*` instructions gained the same dense-array direct-write
  fast path the fused write uses. Executed instructions:
  NSieve -15.60%, Sorting -12.99%, ObjectAccess -10.10%,
  FannkuchRedux -6.87%, total -5.13% (126,433,757 ->
  119,942,195), no program worse, allocations unchanged.
  Write fusion is restricted to literal/identifier values after a
  Sol review showed that richer value expressions can reassign the
  index through getters/Proxy/`valueOf` while they run.
- Full record: docs/benchmarks.md, "Fourteenth speedup pass".

## Fifteenth speedup pass: numeric capture fusion (Issue #5 candidate 2)

- Loads and calls whose result a numeric expression needs no longer
  round-trip through the generic stack plus a separate `_toNum`:
  element/property loads capture directly into the numeric tmp
  (`getElemLocalNum`/`getElemNum`/`getPropNum`), plain calls arm a
  return capture (`callNum`), and single variable loads are wrapped
  (`captureNum`). Executed instructions: SpectralNorm -14.53%
  (`_toNum` 4,400,400 -> 1,600,000), NBody -9.38% (`_toNum` 725,301
  -> 25,021), ObjectAccess -6.07%, JSON -6.39%, total -4.22%
  (119,942,195 -> 114,884,019), no program worse, allocations
  unchanged.
- Full record: docs/benchmarks.md, "Fifteenth speedup pass".

## Sixteenth speedup pass: JSON allocation reduction (Issue #5 candidate 3)

- JSON.stringify/parse allocations cut without touching semantics:
  ASCII strings are quoted byte-wise instead of through an allocated
  utf16 reader, stringify reuses its property-key slice per nesting
  depth, `stringKeys` pre-sizes its result, shape slots start with
  capacity 4, and parsed arrays start with capacity 8. JSON allocs
  1,483,564 -> 998,560 (**-32.7%**), bytes -19.9%, time ≈ -24%
  (interleaved A/B); no program's allocations regress (total
  -16.7%), executed instructions identical. The `encoding/json`
  decoder itself (~450k allocs/op) was left in place on purpose —
  see the full record.
- Full record: docs/benchmarks.md, "Sixteenth speedup pass".

## Seventeenth speedup pass: variable-to-variable copy fusion (Issue #5 candidate 4)

- Plain numeric copies (`zr = tr`) no longer round-trip through a
  tmp: `fuseNumericOps` rewrites a `loadNumSlot`/`storeNumSlot` pair
  into one `copyNumSlot` instruction with identical epoch, read/write
  ordering and push semantics. Mandelbrot was the only program with
  such pairs: instructions **-488,104 (-7.14%)**, time **-5.5%**
  (interleaved A/B median). The other 15 programs' instruction counts
  are identical and allocations are unchanged.
- Full record: docs/benchmarks.md, "Seventeenth speedup pass".
## Eighteenth speedup pass: direct enter for stashless functions (Issue #78 PR1)

- `call`/`callNum` to a stashless plain function now skip the
  `vmCall` interface dispatch and the enter dispatch: `vm.callDirect`
  runs the extracted `enterFuncObject` and the stashless enter
  inline and resumes at pc 1; `_newCall` does the same for
  constructors. Instructions: Recursive **-6.93%**, BinaryTrees
  **-7.31%**, SpectralNorm **-2.43%**, total **-1.22%**, no program
  worse. Time: BinaryTrees **-5.5%** (interleaved A/B median),
  Recursive about -1%, SpectralNorm unchanged — the remaining
  per-call cost is context save/restore and the run loop, so the
  follow-up stages of Issue #78 (load fusion, direct declaration
  calls, guarded inlining) are not pursued; see Issue #78.
- Full record: docs/benchmarks.md, "Eighteenth speedup pass".
## Nineteenth speedup pass: hand-written JSON scanner (Issue #80)

- `JSON.parse` now runs a hand-written scanner over the input
  string instead of `encoding/json`'s `Decoder.Token`. Anything the
  scanner does not accept cleanly falls back to the legacy decoder,
  so every `SyntaxError` message stays byte-identical (pinned by a
  ~120-case safety net written before the replacement). JSON:
  allocs 998,556 → 443,552 (**-55.6%**), time **-23.5%**
  (`just bench`); all other programs' allocs are identical. Total
  goja ratio x1.49 → x1.54 in the same runs.
- Full record: docs/benchmarks.md, "Nineteenth speedup pass".
## Twentieth speedup pass: StringRegexp allocation reduction (Issue #82)

- A pprof pass over StringRegexp (464,968 allocs/op) put the
  find-all callback's append growth first (18.2% of alloc_objects),
  followed by the per-match group-name slices and the per-call
  []rune conversions. Group names are now cached per compiled
  pattern and shared across matches, find-all results are
  preallocated, and the find-all rune buffer is recycled through a
  `sync.Pool`. StringRegexp: allocs 464,919 → 387,049 (**-16.7%**),
  bytes **-10.7%**, time **-3.2%** in the (noisy) `just bench` pair
  and -15% or more in direct runs; other programs' allocs are
  unchanged. Total goja ratio x1.55 → x1.60 in the same runs.
- Full record: docs/benchmarks.md, "Twentieth speedup pass".

## Twenty-first pass: register-operand instructions (Issue #90 stages A-C)

- Added `regBin` / `regCmpJump` / `regIncDec`, which name locals and constants in the instruction. Executed instructions fell **21.7%** in total (Recursive -45.0%, NSieve -37.2%, FannkuchRedux -36.2%) and time **9.4%** (NSieve -34.9%, FannkuchRedux -27.2%, Recursive -24.5%; medians of alternating A/B runs). Cases off the fast path fall through to the original sequence, so semantics are unchanged, as are allocations.
- Full record: "Twenty-first speedup pass" in docs/benchmarks.md.

## Twenty-second pass: fused loop-end branches (Issue #90)

- `i++` → `jump` → condition is now one instruction. Executed instructions fell **6.5%** in total (NSieve -21.4%, FannkuchRedux -13.7%), but time only **0.9%** (NSieve -5.7%).
- Full record: "Twenty-second speedup pass" in docs/benchmarks.md.

## Twenty-third pass: specialised numeric instructions (Issue #90)

- `_nOp3`/`_nCmp3` are split into generated instructions specialised by operator and operand place, and numeric constants take one instruction. Time: Mandelbrot **-17.2%**, PartialSums **-14.5%**, SpectralNorm **-10.5%**, NBody **-6.1%**, total **-3.1%** (medians of alternating A/B runs). Values off the fast path are not slower, and allocations are unchanged.
- Full record: "Twenty-third speedup pass" in docs/benchmarks.md.

## Twenty-fourth pass: cheaper function calls (Issue #90)

- Fusing the call preamble and specialising int-constant branches, among others: Recursive **-15.2%**, total -1.4%.
- Full record: "Twenty-fourth speedup pass" in docs/benchmarks.md.

## Twenty-fifth pass: array element reads and writes (Issue #90)

- Preallocating `new Array(n)`, a fast path for element stores, and element reads and writes with register operands: FannkuchRedux **-16.7%**, NSieve -7.6% (allocation 181.9 MB → 36.5 MB/op).
- Full record: "Twenty-fifth speedup pass" in docs/benchmarks.md.

## Twenty-sixth pass: property reads with a register receiver (Issue #90 stage D)

- Property reads whose receiver is a local, an argument or `this` are one instruction, and an array's `length` skips `getStr`: ObjectAccess **-11.0%**, NBody **-8.8%**, total -1.7% (medians of alternating A/B runs). Allocations are unchanged.
- Full record: "Twenty-sixth speedup pass" in docs/benchmarks.md.

## Twenty-seventh pass: inline cache for built-in objects and string length (Issue #90)

- Reads such as `Math.sqrt` are served by the inline cache, keyed on the object and a counter of changes to its own properties, and `s.length` on a string skips the wrapper: PartialSums **-9.6%**, StringOps **-9.5%**, StringConcat -7.5%, total -1.7% (medians of alternating A/B runs).
- Full record: "Twenty-seventh speedup pass" in docs/benchmarks.md.

## Closing the gap to go-quickjs (2026-12-14 – 2026-12-15)

From this point the headline target is the gap to go-quickjs
**without JIT** (the interpreter), so the figures below are
wall-clock times (development VM, or the user's Mac M4 where
noted), not the allocation counts used above. Wins against
go-quickjs below always mean the interpreter; the JIT build
remains faster.

### 2026-12-14 — register VM spike rejected; v0.0.2 and v0.0.3 released

- **Issue #122 (register VM spike)**: the pre-set criterion
  (at least two target benchmarks at 1.5x or more over the
  then-current code) was not met, so a full migration to a
  general register VM is not adopted. The by-product
  instruction fusion `numStackBin` was merged in PR #131
  (NSieve executed instructions -32.2%, time about -19.5%).
- **Definitive measurement on the user's Mac (M4)**, totals
  over all 19 benchmarks: jswani 7,032.94 ms, goja
  13,798.48 ms, go-quickjs without JIT 2,429.99 ms — a
  2.89x total gap to go-quickjs.
- **Premise revised by the Ekuma survey**: hajimehoshi/ekuma
  (Pure Go, register machine plus instruction fusion, shapes
  and inline caches, no assembly) measures 8-15% ahead of
  the go-quickjs interpreter, so "Pure Go cannot catch
  go-quickjs" was a conclusion about jswani's current
  structure, not a ceiling for Pure Go in general.
- **Issue #132 opened** to evaluate the assembly-handler
  hybrid (native handlers on amd64/arm64, Go fallback
  elsewhere), the design go-quickjs itself uses.
- **Releases**: v0.0.2 (performance only; the go-quickjs
  ratio improved 2.885x → 2.804x) and v0.0.3 (performance
  only; about 2.14x against goja on the M4 totals).

### 2026-12-15 — assembly-handler spike: a negative result (Issue #132, PR #138, merged)

- A self-contained spike in `jswani/internal/asmspike`: a
  minimal generator producing amd64 Plan 9 assembly
  handlers for a 12-instruction float64 kernel, with the
  pure-Go implementation as the fallback on other
  architectures. The main VM was not touched.
- Measured (interleaved medians): LoopSum 3.73 → 3.25
  ns/instruction (0.87x), Mandelbrot kernel 0.79x. The
  pass criterion — ns/instruction at most half of the Go
  path — was **not met**.
- Conclusion: with the decode and dispatch structure
  unchanged, translating handlers to assembly gains only
  about 15-20%; the remaining gap to go-quickjs lies in
  threaded code, i.e. in the code representation itself.
  This design is dropped; pursuing it would need a
  separate spike and an explicit decision to give up the
  single Go execution path. Full record:
  [asm-handler-spike-132.md](asm-handler-spike-132.md).

### 2026-12-15 — first win over the interpreter: numeric loop fusion (Issue #139, PR #140, merged)

- Eligible `for` loops are fused into a single
  `numericLoop` instruction (one entry guard, loop-carried
  values held in registers, a commit every 1024 iterations
  to bound interrupt latency, deoptimisation to the
  original instruction sequence on guard failure), and
  the block's SSA operations are combined into wide
  expression-tree operations (the Mandelbrot body went
  from 10 operations to 3).
- Mandelbrot: 420 → 145 ms against the pre-change main.
  Head-to-head on the development VM (interleaved, median
  of 5 rounds): jswani **165.9 ms** vs go-quickjs
  interpreter **168.6 ms** — the first win over the
  go-quickjs interpreter. The post-merge `just bench`
  confirmed it at 156.67 vs 174.55 ms (x1.11). Overall
  that run was 19-0 against goja (geomean 2.45x) and
  1-18 against go-quickjs.
- The PR was merged (merge commit `2c1fd18`) after a
  Copilot review whose findings were checked and
  addressed. Full record:
  [numeric-loop-fusion-139.md](numeric-loop-fusion-139.md).

### 2026-12-15 — second win: string processing (Issue #141, PR #142, merged)

- Profiling StringLarge found three jswani-specific
  wastes, all fixed generally (no benchmark-specific
  tuning): primitive-string property reads never used
  the object inline cache and built a String wrapper on
  every call (a string IC, `propIC.scache`, was added);
  `split` built an intermediate `[]string` (`splitASCII`
  now builds the `[]Value` result directly); and regexp
  replace/match pre-collected a result object per match
  (`findAllMatchPairs` collects flat match ranges for
  group-free patterns).
- StringLarge: 1119 → 871 ms against main (0.778x).
  Head-to-head in two independent series: jswani 892.6 /
  913.9 ms vs go-quickjs interpreter 964.5 / 972.5 ms
  (median ratios 0.925-0.940) — the second win. Side
  gains: StringOps 0.787x, StringConcat 0.937x, JSON
  0.926x, and the Mandelbrot win is retained. Full
  record: `docs/string-large-141.md` in PR #142
  (Issue #141).

### 2026-12-15 — third target: AsyncPromise (Issue #144, PR #145, merged)

- AsyncPromise was the next-closest benchmark (1.53x) and
  allocation-dominated (6.78M allocs/op). Suspend/resume
  buffer reuse, value-struct job queues, and combinator
  fast paths (built-ins only, with fallback) cut it from
  1157 to 927 ms and allocs by 28% (4.86M, below
  go-quickjs's 5.22M), but the head-to-head is still
  about 1.3x behind the go-quickjs interpreter (724 ms).
  The remaining gap is the per-call dispatch cost of many
  small JS functions — the same wall as Recursive — not
  allocation. Full record: `docs/async-promise-144.md`.

### 2026-12-15 — Closure, second round (Issue #147, PR #149, merged)

- Three steps merged, framed as improvement, not victory.
  Closure (development VM, interleaved medians): 1248 →
  1092 ms (S1: the {length, name} shape is cached in the
  shape table) → 891 ms (S2: length/name are served from
  plain fields until touched, shrinking the shared
  function allocation from the 240 B to the 208 B size
  class, −55 MB/op) → ≈899 ms (S5: a micro context for
  direct calls whose caller has no live try frame; −6.0%
  on a 5M-call micro-benchmark, within noise on Closure
  itself). Post-merge spot check: jswani ≈871 ms vs the
  go-quickjs interpreter ≈635 ms — ≈1.37x, from 1.71x at
  the round's start. The Mandelbrot and StringLarge wins
  are kept, and the full Test262 suite passes; the full
  run caught one S2 key-order regression against
  array-index keys, fixed with a regression test.
  Full record: `docs/closure-improvements-149.md`.
- S3 (copy-by-value captures for read-only bindings) was
  implemented as a spike and **reverted before merge**:
  it measured −9.0% in the first A/B but ≈ −3.3% under a
  stricter 20-round re-measurement — below its pre-set 8%
  criterion — while raising B/op by 39 MB. It also added
  the PR's largest complexity (a new ~800-line compiler
  analysis pass; eligibility rules every future compiler
  change would have to respect), and the Copilot review
  found two serious correctness bugs in it (classic-for
  head consts corrupting the enclosing stash via
  compile-time `copyStash`; stale `enterCatchBlock` sizes
  for catch-scope consts), whose fix required a full
  scope-shape audit. The design, measurements and bug
  record are preserved in `docs/closure-improvements-149.md`
  for a future retry.

### 2026-12-15 — StringOps round (Issue #150)

- StringOps (development VM, interleaved medians): jswani
  804 → 538 ms, B/op 83 → 41 MB, allocs 1.09M → 0.61M; the
  go-quickjs interpreter measured 397 ms in the same window,
  so the ratio improves 2.03x → 1.36x — **improved, not a
  win**. The profile said the dominant cost was the per-call
  price of native string methods, not the regexp.
- What landed: a fused string-method call instruction
  (`stackStrCall`) that runs the standard String.prototype
  method directly when the string IC resolves it, with the
  callee→kind resolution memoised in the instruction; an
  ASCII byte-scan trim; a streaming regexp replace
  (`forEachMatchPair` + `stringReplaceEach`) with chunked
  pair collection; and a `concatChain3` fusion for
  `a + b + "literal"` chains, restricted to a string-literal
  third operand after the unrestricted form slowed Closure
  by ~8% (extra dispatch in front of hot numeric adds).
- Side effects: StringLarge 865 → 737 ms with B/op −42%
  (the win grows), StringRegexp unchanged after a
  chunk-size fix, Mandelbrot's duel ratio unchanged, and
  no other benchmark regressed under interleaved
  re-measurement. Mutation testing killed five mutants in
  the new gates; the trim whitespace mutant had survived
  the pre-existing suite and is now covered by new tests.
  Full record: `docs/string-ops-150.md`.

### 2026-12-15 — MapSet allocation round (Issue #152)

- MapSet (development VM, interleaved medians): allocs
  2,443,764 → 994,145 per op (−59%), B/op 170 → 157 MB,
  time 1056 → 1018 ms. Against the go-quickjs interpreter
  (no JIT) the allocation ratio improves 13.0x → 5.3x and
  the time ratio 3.15x → ~2.8x — **improved, not a win**;
  the round's goal was allocation reduction.
- What landed: chunked (slab) allocation of `orderedMap`
  entries with the lookup bucket index reused by
  insert/remove, and a direct array cursor in `getIterator`
  for plain arrays still using the standard
  `Array.prototype.values` and the original
  `ArrayIteratorPrototype.next`, materialised into a real
  iterator wherever iterator identity is observable
  (`yield*`, async iteration). Map/Set entry-pair
  destructuring is the main beneficiary; plain array
  `for-of` gets the same 4-allocs-per-step saving.
- Deliberately skipped: reusing the `forEach` argument
  slice (a native callback may retain `call.Arguments`).
  Mutation testing killed 7 of 8 mutants, including one
  that exposed a lazy-materialisation gap which had
  silently disabled the cursor on the first `for-of` in a
  fresh runtime. Full record: `docs/mapset-152.md`.

### 2026-12-15 — JSON allocation round (Issue #154)

- JSON (development VM, interleaved medians of 3 duel rounds):
  time 1229 → 892 ms, B/op 386.7 → 255.5 MB, allocs
  3,439,177 → 2,011,887 per op (−42%). Against the go-quickjs
  interpreter (no JIT) the time ratio improves ~2.22x → ~1.69x —
  **improved, not a win**; the round's goal was allocation and
  lookup reduction, not beating quickjs.
- Parse: dense arrays co-allocate their Object and arrayObject
  shells (`plainArray`), and parsed objects are built in bulk —
  the shape transition chain is folded directly and the overflow
  slots allocated once at final size, with a one-entry memo for
  repeated key sequences, instead of one growing `addSlot` per key.
- Stringify: the output buffer is cached on the Runtime (outermost
  call only), already-fetched values skip the per-key lookup,
  dense arrays and shape-mode objects are serialized by direct
  slot reads with an entry-time enumerable-key snapshot and
  per-key fallback on mid-call shape changes, the `toJSON` lookup
  is skipped when the value's shape and prototype chain provably
  lack one, and integers are appended via `strconv.AppendInt`.
- Mutation testing killed 6 of 7 mutants; two gaps it exposed
  (dense-array `delete` holes, delete-last-then-add siblings)
  were closed with new pinning tests, and the one survivor (the
  buffer depth guard) was analysed as defensive rather than
  load-bearing. Full record: `docs/json-154.md`.

### 2026-12-15 — ArrayOps allocation round (Issue #156)

- ArrayOps (development VM, interleaved medians of 5 rounds):
  time 2,034 → 1,513 ms, B/op 274.8 → 164.7 MB, allocs
  2,126,409 → 447,599 per op (−79%, now below the go-quickjs
  interpreter's 493,503). Against the go-quickjs interpreter
  (no JIT) the time ratio improves ~4.0x → ~3.0x under this
  session's load (a quieter session measured the baseline at
  ~2.5x) — **improved, not a win**.
- Root causes: `_defineOwnProperty` allocated a `valueProperty`
  for plain data descriptors and discarded it (27.6% of alloc
  space) — the early return now precedes the allocation; the
  slice/splice std fast paths never fired because
  `checkStdArrayObj` rejects the species-created shape
  (`length == count, len(values) == 0`) — a new destination check
  fills them by bulk copy; filter built its result by append
  from nil (152 MB of growth copies) — now preallocated; concat,
  fill (preallocated arrays), push (direct append), flat and
  join gained dense-array fast paths guarded by an index-free
  prototype chain check (`protoChainNoIdxProps`, which handles
  the templated built-in prototypes), and indexOf/includes got
  exact-semantics numeric scan loops.
- Mutation testing killed 5 of 6 mutants (two initially
  surviving guards got new pinning tests); the survivor (flat's
  prototype-chain guard) was analysed as redundant given the
  density precondition and kept as defence-in-depth. Full
  record: `docs/arrayops-156.md`.

### 2026-12-15 — StringOps round 2: method specialisation (Issue #158)

- StringOps (development VM): controlled same-tree A/B against
  dee45a5 gives 548.6 → 523.0 ms (−4.7%, allocations unchanged);
  against the go-quickjs interpreter (no JIT) the ratio improves
  1.36x → ~1.27x (523 vs 410 ms interleaved medians) —
  **improved, not a win**.
- Implementation: `stackStrCall` gains a compile-time `spec`
  field; for charCodeAt, startsWith/endsWith, slice/substring
  and the trim family the fused exec runs a specialised body
  when the IC-resolved kind matches, after reading the receiver
  and all arguments with the generic path's decline/throw
  discipline. Resolution reuses round 1's atomic memo — no new
  shared mutable state. Flat-ASCII startsWith/endsWith compare
  payloads directly; trim specialises flat ASCII receivers only.
- Rejected by measurement: a BMH scan for indexOf (wins on the
  benchmark's short-haystack pattern, loses badly on long
  texts) and folding charCodeAt into the surrounding numeric
  expression (~3% for a deep intervention in the numeric
  capture machinery, still short of a win). Side effect:
  StringLarge −4.4%; other benchmarks unchanged within session
  drift. Mutation testing killed 4 of 5 mutants (the survivor,
  the kind-agreement check, was analysed as a non-load-bearing
  guard since the entry re-dispatches on the resolved kind).
  Full record: `docs/string-ops2-158.md`.

### 2026-12-15 — ObjectAccess: enumeration and dynamic-key paths (Issue #160)

- ObjectAccess (development VM): controlled interleaved A/B
  against 00f309e gives 1,048 → 940 ms (−10.4%), B/op
  124.3 → 115.9 MB, allocations 662,864 → 53,863 (−91.9%).
  Against the go-quickjs interpreter (no JIT) the ratio improves
  ~2.45x → ~2.17x — **improved, not a win**. The remaining time
  is mostly the call-machinery wall (method calls,
  `hasOwnProperty`) and dictionary-mode map operations.
- Implementation: Object.values/Object.entries iterate a plain
  baseObject directly (`forEachOwnEnumerable`: key snapshot,
  then a live ownProp read per key — getters, deletions and
  enumerability changes behave exactly as through the generic
  iterator layers); entry pairs are built in bulk from one
  []plainArray chunk over a flat name/value slice; for-in's
  visited-name hash set becomes a scanned list with a lazily
  built set only for long deep chains (for-in B/op in the
  section bench 32.9 → 11.6 MB); dynamic string-key reads serve
  own data properties of plain baseObjects directly from the
  slot after ToPropertyKey has run (`ownDataProp` in
  getElemLocal/_getElem/_getElemRecv/_getKey; accessors and
  misses fall back). Integer keys deliberately stay on
  getElemNum.
- An interleaved StringLarge A/B showed ~+4%, but the changed
  paths never execute there and a null change (one dead
  function added to the old tree) reproduced a similar shift;
  recorded as code-layout noise in the full record. All other
  benchmarks unchanged in allocations and results; Mandelbrot
  and StringLarge keep their interpreter wins. Mutation
  testing killed 7 of 7 mutants (one, an unreachable
  integer-key branch found by a surviving mutant, was removed
  instead of kept untested). Full record:
  `docs/object-access-160.md`.

### 2026-12-15 — third win: NSieve via array store loop fusion (Issue #162)

- A spike first split out why each of the five remaining numeric
  benchmarks is ineligible for `numericLoop` (PartialSums: Math
  calls; SpectralNorm: a user-function call plus element access;
  NSieve: element stores and a slot-stride update; FannkuchRedux:
  loop structure; NBody: property access and Math.sqrt), then
  prototyped the most promising shape under a pre-set 15% bar.
- New `arrayStoreLoop` instruction: a loop whose body is a single
  constant element store (`a[i] = <constant>`, with a `regIncDec`
  ±1 update or a `numStackBin` slot-stride update) is fused at the
  head test. Entry guards prove the stores uninterceptible (plain
  extensible dense array, no property cells, no indexed properties
  on the prototype chain); stores write directly into the backing
  slice, and the loop hands back to the original instructions —
  seamlessly, since the writes are already in place — when an
  index leaves the array's length or an extension write would
  trip the sparse-migration density rule.
- NSieve (development VM): controlled same-tree A/B 557 → 179 ms
  (−68%), allocations unchanged. Head-to-head against the
  go-quickjs interpreter (no JIT): **172 vs 207 ms (0.83x)** —
  the third interpreter win, after Mandelbrot and StringLarge,
  both of which hold in the same series. The other four numeric
  benchmarks contain no fused shape and are unchanged.
  Mutation testing killed 6 of 6 mutants (two initially survived
  through vacuous tests, which were fixed to assert fusion
  actually engages). Full record:
  [array-store-loop-162.md](array-store-loop-162.md).
- Review follow-up: a pre-merge review found a regression shape —
  a deep prototype chain plus a short overwrite loop made fusion
  ~12x slower than the generic path, because the entry guard walks
  the whole chain per entry while the generic overwrite path never
  walks it. Entry is now gated on an estimated remaining-iteration
  count (< 32 deopts before the guards). Re-measured: the shape is
  back on par (43 vs 41 ms), the long-loop gain over the same
  chain is intact, and NSieve keeps its win (198 vs 556 ms A/B in
  the re-check series). The agy code review then caught that the
  gate had silently vacated most of the runtime test coverage
  (cases ran 3–19 iterations and deopted at the gate): the cases
  now run ≥ 32 iterations, all 6 mutants were re-verified killed
  at the final HEAD, and a latent `int(idx)` sign bug, a NaN
  estimate edge and two defensive matcher checks were fixed or
  added. Details in the same record.

### 2026-12-16 — array store loop fusion: numeric-slot stride form (Issue #164)

- The #162 fusion's stride form accepted only the `numStackBin`
  update, which the compiler emits when the stride lives on the
  frame stack. When the stride binding is slot-allocated instead
  (a plain local `var s = 3`, a var initialised from a parameter,
  a sieve-marking outer variable), the update is the `_nOp3`
  form over the frame's numeric-slot storage, and it did not
  fuse. The matcher now accepts that shape (form C) and the fused
  instruction reads the stride from the slot; everything else —
  entry guards, estimate gate, sparse hand-over, chunking,
  write-back — is shared with form B.
- Occurrence: a scan of all 19 benchmark programs finds zero
  form C loops (the canonical nsieve reads `flags[i]`, which
  pins its stride to the stack), so the extension is evaluated
  on synthetic micro-benchmarks, stated as such: a form-C-only
  strided fill improves −67% and a sieve-marking kernel improves
  −54% in controlled On/Off A/B (form C alone ≈ −50% at program
  level), allocations unchanged. The 19 benchmarks are
  unaffected; Mandelbrot's and StringLarge's interpreter wins
  hold.
- Two corrections to the #162 record: a parameter stride
  produces the `captureBinary` form, not `_nOp3` (still
  unfused), and the #162 differential case commented as form B
  with a plain stride was in fact the form C shape.
- Mutation testing killed 3 of 5 mutants; the two survivors
  were analysed as redundant defences (the `op == '+'` check is
  subsumed by the paired `_nAdd` identity check; the direction
  check is backstopped by the estimate gate and the hand-over).
  A strict review then corrected the direction check's analysis:
  the flip is indeed harmless, but it survived because no test
  verified the fused body actually ran — emission counts are
  compile-time and differentials compare results, which an entry
  deopt leaves identical. The follow-up fix (per-case form C
  emission asserts, a fused-iteration counter on the
  instruction, local receivers for the five matcher negatives,
  and an explicit `IsInf` rejection in the stride guard) kills
  the flipped mutant; only the `op == '+'` survivor stands, as
  a redundant pair. Full record:
  [array-store-stride-164.md](array-store-stride-164.md).

### 2026-12-16 — BinaryTrees: micro context for constructions (Issue #166)

- Profiling found no single dominant waste: allocations are already
  minimal (exactly one 112-byte co-allocated object per tree node),
  the add-store IC hits at ~8–15 ns, and the cost is the wall
  combination of recursive call unit cost, GC pressure proportional
  to 112 B × 1.35M short-lived objects, and diffuse dispatch
  (~31 instructions per node; construction ~386 ns/node, traversal
  ~177 ns/visit in variant experiments).
- One asymmetry was left: `_newCall` entered constructors through
  pushCtxSlim while ordinary direct calls already used pushCtxMicro
  under the same conditions. `_newCall` now takes the micro context
  when the constructor is noNumSlots and `canPushCtxMicro` holds,
  with a `NewMicroCount` opcount counter so tests can assert the
  path is exercised (~1.35M constructions in BinaryTrees).
- Measured effect: construction-only variant medians 131.8 → 129.5 ms
  (−1.7% on the construction component, ~−1% of the whole bench);
  the full-benchmark A/B is inside this shared VM's noise (single
  runs of one binary range 762–1080 ms), so no larger number is
  claimed. Allocs and B/op are identical. A prototype-resolution
  shortcut for `_newCall` was measured and dropped (no gain over
  the micro change). Semantics are pinned by
  jswani/tests/new_microctx_test.go and the path selection by
  TestNewMicroPathSelection; all three guard mutations are
  detected. Full record:
  [binary-trees-166.md](binary-trees-166.md).

### 2026-12-16 — StringRegexp: regexp path waste (Issue #168)

- Profiling split the gap into path waste and engine wall. The
  waste: the match-pair collector's first chunk was 256 ints
  regardless of match count (its `add` alone was 31% of the
  benchmark's allocated bytes); the single-match path converted
  the target to UTF-16 into a fresh buffer on every call and
  cleared its cache on every non-match; split materialised full
  capture results even for group-less patterns. The wall: the
  regexp2 engine's scan cost (~37% of the match section's CPU),
  replace's callback call cost, and per-literal RegExp
  construction.
- Fixes: the collector starts at 32 ints and doubles as before;
  `findSubmatchIndexUTF16` recycles the detached cache entry's
  rune buffer via a new `fillRunes` helper and caches the
  conversion whether or not the call matched (readers guard on
  `target.SameAs`); split streams match ranges through
  `forEachMatchPair` into a `splitFieldBuilder` for group-less
  patterns, running the scan to completion past the limit so
  the legacy RegExp properties still reflect the last match of
  the whole scan. A wrapper scratch field and a
  collect-then-convert split were measured and rejected (the
  first regressed search — the wrapper is cloned per literal
  evaluation; the second cost more than the collected path).
- Measured (alternating-rounds A/B, 7 rounds, medians): the
  whole benchmark 0.930x, sections test 0.780 / match 0.786 /
  exec 0.836 / search 0.877 / split 0.904, replace 1.020
  (untouched). Deterministic totals: B/op 677.9 → 394.8 MB
  (−41.8%), allocs −10.5%. Same-session 1x ratio to the
  go-quickjs interpreter moved ~3.2x → ~2.3x — an improvement,
  not a win; the remaining gap is the engine wall above.
  Semantics are pinned by
  jswani/tests/regexp_fastpath_semantics_test.go (written
  before optimising) and the streaming path's activation by an
  opcount test; five guard mutations are detected and one is
  equivalent by construction (the split `mstart == 0` skip is
  subsumed by `mstart == lastIndex`). Full record:
  [string-regexp-168.md](string-regexp-168.md).

### 2026-12-16 — Sorting: snapshot sort for dense arrays (Issue #171)

- Profiling split the gap into path waste and engine wall.
  Only two of the benchmark's six sections call the built-in
  sort; the rest is hand-written sorts running as JavaScript.
  The waste: the built-in sort ran through `sort.Stable` over
  an interface, so every element access paid generic
  `sortGet`/`swap` property machinery (~8.5 ms per
  10000-element sort, ~31% of the section), and the default
  comparison re-ran `toString()` — allocating for numbers —
  on every comparison. The wall: the comparator's JavaScript
  execution (~18.5 ms of a ~26 ms sort) and the hand-written
  sections (~550 ms).
- Fixes: fully dense standard arrays are sorted on a pooled
  snapshot with `slices.SortStableFunc` and written back
  (directly when provably untouched, generically otherwise);
  the default comparison decorates string keys once when a
  non-string primitive is present (skipped for all-string
  arrays, where conversion is free); `toSorted` shares the
  same machinery. The snapshot also gives sort the spec's
  semantics — a throwing comparator now leaves the array
  unmodified — and fixes a crash: a comparator that shrank
  the array previously panicked the process with an
  index-out-of-range in the swap path.
- Measured (interleaved A/B, 7 rounds, medians): the whole
  benchmark 1,053 → 984 ms (−6.6%), sections built-in
  numeric −11% / built-in string −10%; micro-benchmarks:
  comparator sort −11…−21%, default numeric sort −58%
  (B/op −94%), toSorted −8%, default string sort neutral.
  B/op +4.1% is the one-time pooled buffers per Runtime;
  allocs unchanged. Same-session ratio to the go-quickjs
  interpreter moved ~2.9x → ~2.8x — an improvement, not a
  win; the remaining gap is the wall above. Semantics are
  pinned by jswani/tests/sorting_fastpath_semantics_test.go
  (written before optimising; the shrink case crashes the
  old code) and activation by an opcount test; four guard
  mutations are detected and one is defensive by
  construction (the buffer depth guard — `take` detaches
  the cache). Full record: [sorting-171.md](sorting-171.md).

### 2026-12-16 — StringConcat: exact-size join and integer strings (Issue #173)

- Profiling split the gap into path waste and intrinsic cost.
  The waste: the dense fast path of `Array.prototype.join`
  never grew its builder, so joining 20000 pieces copied the
  accumulated prefix on every doubling (~43 MB per run for
  ~7 MB of result), and `valueInt.String()` allocated through
  `strconv.FormatInt` on every conversion (160000 small
  integers per run in the `String(c & 255)` section alone).
  Intrinsic, left alone: the array growth behind `push`
  (~94 MB per run — geometric growth allocates ~3x the final
  array at any growth factor, and the 1.5x policy is a
  deliberate Issue #36 decision), and the `+=` rope nodes
  (~37 MB — a rope already exists; the nodes are byte-cheap
  and their cost is GC scanning, which only timing can judge).
- Fixes: join's fast path precomputes the exact result length
  when every element is a plain string (or null/undefined/
  empty) in a pre-pass that runs no user code, and grows the
  builder once (`JoinPreallocCount` opcount proves
  activation); `valueInt.String()` shares a precomputed table
  for [-1024, 1024).
- Spike rejected: raising `concatThreshold` 32 → 512 (more
  flat concats, fewer rope nodes) regressed section (a) B/op
  36 → 88 MB and the whole benchmark 131 → 183 MB with no
  time evidence in its favour. Not adopted; the record is in
  the issue doc instead of re-proposing without new evidence.
- Measured (deterministic): BenchmarkStringConcat B/op
  155.32 → 131.05 MB (−15.6%), allocs −6.6%; join section
  B/op 108.3 → 84.8 MB; the repeat/concat section allocs
  −37%. Spillover from the integer cache: StringOps B/op
  −15.0%, StringLarge B/op −4.9%, StringRegexp allocs
  −2.9%; all other benchmarks unchanged within ±0.1%.
  Interleaved A/B time median 0.880 (−12%) under extreme
  load (wide spread; directional only). Semantics pinned
  before optimising in
  jswani/tests/string_concat_semantics_test.go; three guard
  mutations detected. Full record:
  [string-concat-173.md](string-concat-173.md).

### 2026-12-17 — NBody analysis and Math call fusion (Issue #180)

- The analysis split NBody's ≈5.2× gap to the go-quickjs
  interpreter (JIT excluded) into property reads (≈35%),
  numeric materialisation (≈30%), dispatch (≈20–25%) and the
  Math.sqrt call column (≈10%, of which the sqrt body is ≈2%);
  function calls turned out negligible (0.13%), correcting the
  earlier assumption. Two measures were implemented and
  measured: C1, fusing calls to pure Math methods into one
  instruction (`stackMathCall`, in the style of `stackStrCall`),
  and C2, a compound-assignment slot hand-off skipping one
  store-IC shape validation.
- C2 centred on ≈−1% against its 3% bar and is not adopted.
  C1's quiet-window controlled A/B (process CPU time, 16 paired
  rounds) measured NBody +3.68% (95% CI ≈ [2.9%, 4.4%]) — a
  real effect reproducibly below the pre-set 5% NBody bar —
  while PartialSums improved +11.85% with every round ≥ +9.2%.
  The bar was then re-scoped by the project owner's decision
  from "NBody ≥ 5%" to adopting C1 as a Math-heavy-code
  optimisation, and C1 is merged on that basis; the missed bar
  and the re-scoping are both on record in the issue doc.
- The adopted form carries the lazy method table: callee
  identities are captured per method on first fused use, only
  while the Math object is still in its never-written templated
  state, so a fresh Runtime running `Math.sqrt(2);` allocates
  66 times against 63 on main (the eager table cost ≈ +100).
  Firing is proven by opcount (NBody 719,999 fused calls per
  run, PartialSums 2,350,077); the other 17 benchmarks never
  fire it and their instruction sequences are identical with
  the fusion on and off, so Mandelbrot's and StringLarge's
  wins are structurally unchanged. Semantics are pinned in
  jswani/tests/math_call_semantics_test.go (replaced methods
  and Math object, getters, eval-created shadowing, valueOf
  ordering, Symbol/BigInt declines); the three guard mutations
  (identity check, pure-kind gate, stash shadow walk) are all
  detected. Confirmation A/B on current main under moderate
  load: NBody median −2.5…−2.9%, PartialSums −7.6…−9.4%
  (CPU time). Full record: [nbody-180.md](nbody-180.md).
