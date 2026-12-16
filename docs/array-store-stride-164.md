# Array store loop fusion: numeric-slot stride form (Issue #164)

[Japanese version](array-store-stride-164-ja.md)

## Purpose

Issue #162 added the `arrayStoreLoop` fusion for loops whose body
is a single constant element store. Its stride form (form B)
accepts an update only when it is a `numStackBin` — which the
compiler emits only when both the induction variable and the stride
live on the frame stack. As recorded in
[array-store-loop-162.md](array-store-loop-162.md) ("Forms not
adopted"), when the stride binding lives in a **numeric slot**
instead, the update is the `_nOp3` form, with different storage
semantics, and #162 deliberately left it out. This follow-up
identifies that form in the real compiler output, proves where its
semantics differ, and extends the matcher and the fused instruction
to it (form C).

## Which shapes produce which update

For a store loop `for (k = ...; k < bound; k += s) { a[k] = C; }`,
the update sequence depends on where the stride binding `s` lives
(all shapes below verified in the finalised bytecode):

- **Frame stack** (the stride is read generically at least as often
  as numerically): `loadNumStack / loadNumStack / _nAdd /
  storeNumStack`, fused by `fuseNumStackBin` into a `numStackBin`
  — form B, supported since #162. This is the canonical nsieve:
  `i` is read by `if (flags[i])`, an element-index use, so it can
  never leave the stack.
- **Numeric slot** (this issue): a function-scope `var` whose
  accesses are all simple forms, whose numeric accesses are at
  least as frequent as its generic loads, and which is never used
  as an element index is *slot-allocated* by `finaliseVarAlloc`
  (slot index = `fusedDepthMax + slotCount` in the frame's
  `fusedTmp` array, epoch-tagged). Its read in the update is then a
  `loadNumSlot`, and `fuseNumericOps` folds the update into

  ```
  loadNumStack{tmp, k}; _nOp3{'+', a: tmp(k), b: slot(s), store: -1, skip: 1};
  _nAdd{tmp}; storeNumStack{tmp, k}
  ```

  (specialised to `*_nOp3AddTST` when numeric specialisation is
  on). The `regLoopJump` sits at the same offset as in form B.
  This arises for a plain local stride (`var s = 3; ... k += s`),
  a var initialised from a parameter, and a sieve-marking kernel
  whose outer variable is never used as an index.
- **Parameter**: contrary to the #162 record, a parameter stride
  does **not** produce the `_nOp3` form. Parameters are never
  slot-allocated, and their numeric read in the update is a
  `captureBinary` over a lexical load — a different instruction
  family (5 instructions, `regLoopJump` one slot later). It stays
  out of scope here and is recorded as a separate shape.
- **Captured (stash) stride**: the update reads it with
  `loadNumStash`; no `_nOp3` is formed. Out of scope.
- **Swapped operands** (`k = s + k`): no `_nOp3` is formed either
  (the loads stay separate). Out of scope.
- **`let` induction variables** update through a `regBin` block,
  not an `_nOp3`. Out of scope, as before.

The induction variable itself is always a frame-stack local in
every form: it is used as an element index (`a[k]`), and
`usedAsIndex` bindings are excluded from slot allocation. The loop
head therefore stays a `regCmpJump` over a stack local, and the
write-back target stays a stack slot.

## How the storage semantics differ

- **Read timing**: form B reads `vm.stack[sb+args+strideIdx]`;
  form C reads `vm.numSlot(strideAbs)`, which applies the current
  activation's epoch check (a slot the activation has not written
  reads as `undefined`). Both read at the position of the first
  update — the fused instruction reads the stride once at entry,
  in both forms.
- **Result store**: both forms compute the raw IEEE sum
  (`numericBinaryVals`) and the final store normalises it with
  `floatToValue` — form B directly in `numStackBin`, form C in the
  trailing `storeNumStack`'s `tmpValue`, which is the same
  normalisation. The fused write-back rule is therefore shared:
  `floatToValue` into the induction variable's stack slot.
- **Type change**: a non-numeric stride (string, `undefined`, …)
  makes the generic update run the full addition semantics
  (concatenation, `valueOf`, NaN). The fused entry validates the
  stride with `numericFloat` and deopts otherwise — the same
  discipline as form B. An unwritten slot reads as `undefined`
  through the epoch check and deopts the same way.
- **Invariance**: the loop body is the single element store, whose
  operands are the receiver and induction slots; it writes no
  numeric slot, and the update writes only the induction stack
  slot. So the stride read at entry stays valid for the whole
  fused run, exactly as in form B; chunk re-entry reads it afresh.
  The stride slot cannot alias the induction, bound or receiver
  slots: a slotted binding is by construction never an
  element-access or head-test operand.

## Design

The matcher (`matchArrayStoreLoop`) gains a third update branch.
When the update head is a `loadNumStack` of the induction slot, it
requires, in order: the `_nOp3` (unwrapped from either the plain
value or the specialised `*_nOp3AddTST` by `nOp3Of`) with
`op == '+'`, `store < 0`, no push, `skip == 1`, operand A = the
tmp the load just filled, operand B = a numeric slot other than
that tmp; the skipped `_nAdd` on the same tmp; a popping
`storeNumStack` back to the induction slot; and the same
`regLoopJump` checks as the other forms. The `loadNumStack` /
`storeNumStack` types are the `sb+args` forms, so the
stash-relative `*1` variants do not match, as in form B.

`arrayStoreLoop` gains `formC` and `strideAbs`. `exec` shares
everything with form B — stride validation (numeric, finite,
non-zero, integral, monotone with the test; factored into
`storeLoopStrideOK`), the remaining-iteration estimate gate, the
receiver guards, the direct backing-slice stores, the
sparse-density hand-over, the 1024-iteration chunking and the
`floatToValue` write-back — and differs only in where the stride
is read.

## Occurrence

A scan of all 19 benchmark programs (compiled with fusion off,
classifying the update of every store-loop head) finds **zero**
form C loops — and zero of the parameter `captureBinary` form.
The only store loops are nsieve's form A fill and form B marking,
already fused. Per the spike's pre-set criteria, the extension is
therefore evaluated on synthetic micro-benchmarks, stated as such:

- a strided-fill kernel whose only store loop is form C;
- a sieve-marking kernel whose outer variable is never used as an
  index (fill and scan use a different variable), so its marking
  loop is form C. This is a realistic kernel shape, but it is not
  one of the 19 benchmarks: the canonical nsieve reads
  `flags[i]` in its scan, which pins `i` to the stack (form B).

## Results

Controlled A/B, On/Off benchmark pairs compiled in one process
(`benchtime=10x`, median of 3):

| Shape | Off | On | Change |
|---|---:|---:|---:|
| Strided fill (form C only), n=30000, s=3 | 1,393,612 ns/op | 458,605 ns/op | **−67%** |
| Marking kernel (fill + marking), m=30000 | 22,392,142 ns/op | 10,200,649 ns/op | **−54%** |

For the marking kernel, the main binary (fill fused as form A,
marking generic) measures 20,217,325 ns/op in the same series, so
form C alone contributes ≈ −50% at program level and form A ≈
−10%. Allocations are unchanged everywhere (the fill kernel:
493,880 B/op and 77 allocs either way — the array allocation
dominates). The pre-set bar (≥ 15% on the target shape) is cleared
by a wide margin, so the extension stays.

No benchmark program changes matching, so the 19 benchmarks are
unaffected: the benchmarks package's result verification passes,
and interleaved spot checks of NSieve, Mandelbrot and StringLarge
against main overlap within the usual session jitter, with
identical allocations. Mandelbrot's and StringLarge's interpreter
wins are unaffected (neither program contains a store loop).

## Verification

- Semantics first: `jswani/array_store_stride_internal_test.go`
  pins emission (6 positive shapes including the marking kernel
  and a specialisation-off variant that exercises the plain
  `_nOp3` carrier, 8 negative shapes), deopt emission (proto
  setter, frozen, fractional and string strides, object
  receiver), 22 differential cases (strides 1–7 and negative,
  chunk crossing and post-loop write-back, fractional / string /
  undefined / infinite strides, proto setter, frozen, mid-loop
  sparse hand-over, stride rewritten between entries, recursion
  across activations, the parent's stride slot reused after a
  recursive call, an unwritten stride slot read through the
  epoch check, a non-array receiver, float-kind induction start)
  and internal state (objCount parity, sparse conversion).
- The #163 lesson was applied and still bit once: differential
  cases must clear the 32-iteration estimate gate to exercise a
  guard, because the stride guards run before the gate but the
  receiver/chain guards run after it. A first draft had a
  fractional-stride case at 20 iterations (gate-deopted), a proto
  setter and frozen case at 14, and a recursion inner loop at 15;
  all were raised above the gate. The fractional case's vacuity
  was caught by mutation testing (below), the others by audit.
- Mutation testing (mutants restored from backup copies, never
  `git checkout`): 5 mutants —
  - stride integrality check removed (exec): **killed** by the
    fractional-stride differential (after the gate fix above; it
    survived while that case was vacuous);
  - matcher store-target check removed: **killed** by the
    "update stores elsewhere" emission negative (the case's
    target variable is given generic reads so it stays on the
    stack and the shape under test really occurs);
  - matcher load-target check removed: **killed** by the "update
    loads elsewhere" emission negative (same stack-placement
    care);
  - matcher `op == '+'` check removed: **survived, analysed as a
    redundant pair** — `fuseAt` creates an `_nOp3` and the `_nAdd`
    it skips as a matched pair, so a `'-'` `_nOp3` always pairs
    with `_nSub` and the `_nAdd` identity check at the next slot
    rejects it first. The `op` check stays as defence in depth;
  - stride direction check flipped (exec): **survived the
    original suite; killed after the review fix below**. The
    original analysis called the check backstopped — a
    wrong-direction step makes the estimate negative, so the
    gate deopts before the body runs, and the [0, length)
    hand-over would catch any residual case — and semantically
    it is. But that explains why flipping the check is harmless,
    not why the mutant survived: no test verified that the fused
    body actually ran. Emission counts are compile-time, and a
    differential compares results, which an entry deopt leaves
    identical. The strict review found this by applying the
    flip and watching the whole suite stay green.
  Not mutated, with reasons: the `skip == 1` check (an `_nOp3`
  with a different skip cannot occur at the update position —
  `finish` absorbs only a `storeNumSlot`), estimate arithmetic
  (steers entry only; semantics are identical either way, the
  position taken in #162), and the write-back rule (the
  alternative rule is indistinguishable from JS for the float
  start case, the equivalence form B already accepts).
- Review follow-up (the fixes the strict review required before
  merge): emission now asserts the form C count per case, not
  only the total; a fused-iteration counter on the instruction
  (`fusedIters`) pins that the fused body itself ran —
  `TestArrayStoreStrideFusedExecution` requires exact fused
  iteration counts for the form-C-only shapes and a zero count
  for every deopt shape — and with it the flipped-direction
  mutant above is killed. The five emission negatives that used
  a parameter receiver (countdown subtract, swapped operands,
  captured stride, parameter stride, let induction) now use a
  local receiver, so they reach the update-shape checks they
  name; the matcher store/load target mutants are still killed
  by them. The stride validation is factored into
  `storeLoopStrideOK` with an explicit `math.IsInf` rejection —
  an infinite stride previously passed the integrality check
  (`Trunc(+Inf)` is `+Inf`) and was rejected only as a side
  effect of the estimate gate — and unit tests pin the helper,
  which also kills the IsInf-removal and integrality-removal
  mutants directly. Coverage added: the parent's stride slot
  reused after a recursive call, an unwritten stride slot (the
  epoch-miss read), and a non-array receiver differential; the
  deopt-emission fractional-stride bound now matches the
  differential case (200, not 50).
- `go vet ./...`, `go test -short ./...`, the full
  `go test ./jswani` including the Test262 suite (run with the
  main tree's test262 checkout temporarily linked in, as in
  #162), and `-race` over the array-store / numeric-loop tests
  and `jswani/tests` all pass.
- One unexplained one-off: in a combined command the stride suite
  failed once (0.041 s) before any mutation was applied; it has
  not reproduced across repeated runs (including `-count=5`) or
  in the full suite. Recorded here for honesty; no test was
  changed because of it.

## Correction to the #162 record

Two statements in the #162 record are corrected by this
investigation:

- A parameter stride produces the `captureBinary` form, not the
  `_nOp3` form (see "Which shapes produce which update" above).
- The #162 differential case commented "Stride loop (form B) with
  a plain stride" is in fact the form C shape (`var s = 3` is
  slot-allocated); before this issue it did not fuse at all, and
  the differential held trivially. The comment is fixed in this
  change.

## Remaining shapes

The parameter `captureBinary` stride form and the stash
(`loadNumStash`) stride form remain unfused, as do swapped
operands and `let` induction variables. Each is a different
instruction family from form C; they are follow-ups only if a
real program shape demands them.
