# Compile overhead of numeric blocks (Issue #121)

[日本語版はこちら](compile-overhead-121-ja.md)

## Background

Introducing numeric blocks (`numericBlock`, built by `fuseNumericBlocks` /
`buildNumericBlock` in `jswani/compiler_numeric_block.go`) increased compile
time by +3.83% and allocations by +6.92%. Issue #121 asks to measure the
analysis cost and the scratch space spent on expressions that never become a
block, and to cut it with early rejection and reuse.

## Starting point

`BenchmarkCompileSuite` in `benchmarks` (build tag `jswani_compilebench`,
each of the 19 scripts compiled once per op), measured on 2026-12-31 on the
requester's VM at main `baf6ec2`:

| Configuration | allocs/op | B/op |
| --- | ---: | ---: |
| Numeric blocks on (default) | 41826 | 3121898 |
| `JSWANI_NUMERIC_BLOCKS=0` | 40137 | 2966743 |
| Difference | +1689 | +155155 |

So the numeric block scan accounts for about +1689 allocs/op and +155 KB/op.

## Where the waste was

`fuseNumericBlocks` calls `buildNumericBlock` at every instruction. Any
instruction whose type can start a block (`loadNumSlot`, `loadNumStack`,
`loadNumStack1`, `captureNum`, `loadVal`, `_nOp3`, `*stageEImmediate`) is a
candidate; `loadVal` alone makes every constant load in a program a candidate.
For each candidate the old code:

1. allocated the `numericBlock` itself before looking at anything
   (`b := &numericBlock{...}`); it escapes because it is returned on success,
   so it is always on the heap;
2. created `regs := make(map[uint32]uint8)`, whose storage is allocated on
   the first insert;
3. grew `b.inputs` and `b.ops` with `append` (several reallocations for a
   typical 2–4 element expression).

All of this was discarded when the candidate was rejected, which is the
common case: a `loadVal` not followed by `_toNum` (a string or object
constant), a candidate that is not the root of its expression (every interior
load of an expression is tried again after the root fails), a boxing-only exit
(`_nBox`, never accepted), a pushing store, or fewer than two operators.

## What changed

Only `jswani/compiler_numeric_block.go` changed. The semantics and the
generated blocks are unchanged; `fuseNumericBlocks`, the other fusion passes
and the VM are not touched.

- **Stack scratch state (`numericBlockScratch`).** Inputs, operators and the
  temporary-to-register bindings are kept in fixed arrays on the stack. Every
  register is either an input or an operator, so each of the first two is
  bounded by `numericBlockRegisters` (32). Each scanned instruction binds at
  most one temporary, so the bindings are bounded by the scan window
  (`numericBlockWindow`, 64, the same literal limit as before) and are looked
  up by linear scan; rebinding a temporary replaces its entry, matching the
  map semantics. The capacity check cannot fail inside the window and only
  guards the bound. The register limit (`next >= numericBlockRegisters`) and
  the finish conditions (`len(ops) >= 2`, no boxing exit, root expression,
  temporary 0, no pushed non-compare result) are evaluated exactly as before.
- **Heap only on success.** `finish` allocates the `numericBlock` and copies
  the used parts of the input and operator arrays. A rejected candidate
  allocates nothing. Field values are identical to the old code (`right` and
  `compare` stay zero except for compare exits; empty slices stay `nil`).
- **Type-only pre-scan (`numericBlockViable`).** Before the scratch state is
  even zeroed, the pre-scan walks the candidate using the builder's exact
  reading rules: `captureNum` and `loadVal` absorb the following entry
  (`loadVal` still requires that entry to be `_toNum`), `_nOp3` and
  `*stageEImmediate` advance by their `skip`, and the same 64-instruction
  window applies. It rejects only what the builder would reject anyway:
  an unsupported instruction before an exit, a `_nBox` exit, a store that
  pushes or does not use temporary 0, a `_nCmp` on a non-zero temporary, or
  fewer than two operators at the exit. Operand checks it does not model
  (register lookups, the duplicate `stageEImmediate` guard, `_nCmp3` operand
  kinds, `numericFloat` of constants, the 32-register limit) are left to the
  builder, so its operator count never undercounts and every candidate that
  used to become a block still does.
- The pre-scan uses the same `switch t := code[pc].(type) {` spelling that
  `TestReprGuardValueAssertions` already exempts for this file, so the
  representation-assertion cap is unchanged.

## Tests

`jswani/tests/compile_numeric_block_overhead_test.go`:

- `TestCompileNumericBlockOverheadAllocs` pins `testing.AllocsPerRun` of
  `jswani.Compile` for a string/object script (rejected `loadVal`
  candidates) and for a script of short boxing-only numeric expressions
  (candidates rejected after loads and operators). Each of the 24 generated
  functions has at least one rejected candidate, and the old code allocated at
  least one `numericBlock` per rejected candidate, so the expected saving is at
  least 24 allocations per script. The limit is the pre-change value minus
  half of that saving. The pre-change values in the test
  (`nonNumericCompileAllocsBefore` = 4529, `smallNumericCompileAllocsBefore` =
  2836) were measured on `baf6ec2`; with the fix the two scripts compile in
  4454 and 2571 allocations per run.
- `TestCompileNumericBlockOverheadScripts` checks that both scripts run. The
  string/object script's result is compared in full against all 24 entries
  (`a-b/k0,...,a-b/k23`) in order.
- `TestCompileNumericBlockOverheadEquivalence` runs representative block
  shapes (stack and slot stores, compare exits including a loop, immediate
  operators, merged assignment chains, folded constants, `-0`, `NaN`,
  `valueOf` guard misses, string operands, value-context stores, a long chain)
  and checks their results.

`jswani/numeric_block_viable_internal_test.go` (internal tests). A wrong
rejection by the pre-scan cannot be seen in results, because the original
instructions still run, so these tests pin block formation itself:

- `TestNumericBlockViableSources` compiles sources that the existing tests
  show to form blocks (parameter captures, a slot store chain with constants,
  a loop, and Stage E chains) and checks that a block is still formed.
- `TestNumericBlockViableShapes` hand-assembles each accepted shape (slot,
  stack and stack1 stores, `_nCmp` and `_nCmp3` compare exits, a `_nOp3`
  store, `stageEImmediate` as an operand and as a store, `captureNum`,
  `loadVal`+`_toNum` constants, and a chain that fills the 64-instruction
  window and the 32 registers exactly) and checks that the pre-scan accepts
  it, that `buildNumericBlock` returns a block, and its exit kind, `skip`,
  index, operator count, push flag and compare operator.
- `TestNumericBlockViableRejects` checks that boxing exits, a single
  operator, pushing stores and other rejected shapes return `nil`, and which
  of them the pre-scan rejects and which only the builder rejects
  (unregistered operand, non-root start, `_nCmp3` without temporary 0, the
  shadow `stageEImmediate` copy, the register limit).
- `TestNumericBlockRejectAllocs` measures `buildNumericBlock` with
  `testing.AllocsPerRun` on the same pre-assembled candidates and requires
  zero allocations on both rejection paths.

Existing tests are not changed. The existing internal tests
(`numeric_block_internal_test.go`, `numeric_block_stagee_internal_test.go`)
also exercise `buildNumericBlock` directly, including the shadow
`stageEImmediate` rejection.

## Mutation testing and review

Four mutants were applied to `compiler_numeric_block.go` (the file was
backed up and restored with `cp` after each run):

- Pre-scan rejects `_nCmp` exits: **killed** (internal shape tests fail).
- Builder finish bound relaxed from 2 operators to 1: **survived**. The
  pre-scan enforces the same bound before the builder runs, so this check
  is redundant defence; removing it changes no observable behaviour.
- Register lookup off by one (`tmp+1`): **killed**.
- Input de-duplication ignoring the index: **killed**.

Review: Codex GPT-6.2-Sol (Japanese, strict). No implementation defect
was found; its three test-strengthening points (pin block formation
directly, assert zero allocations on both rejection stages, compare the
full non-numeric result) were addressed by the internal tests above.

## Remaining work

- **Measurements after the change** (2026-12-31, this VM, interleaved runs):
  `BenchmarkCompileSuite` with numeric blocks on dropped from 41825–41826 to
  40209–40210 allocations per op (−1616, −3.9%) and from 3121502–3121898 to
  2972585–2972869 B/op (−4.8%), i.e. back to the numeric-blocks-off level
  (40137 allocations, 2966743 B/op). Wall-clock time was not conclusive
  because the VM was under shared load during measurement.
- If a measurable gap remains, the next candidates are the successful path
  (one `numericBlock` and two slice allocations per block; `appendBlock`
  growing `inputs`/`ops` when chaining) and the repeated scans of interior
  candidates when a root candidate fails late.
