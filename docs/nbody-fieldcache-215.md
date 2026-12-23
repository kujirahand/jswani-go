# NBody: fusing `o.n op= rhs` statements into one dispatch (Issue #215)

[日本語版はこちら](nbody-fieldcache-215-ja.md)

## Problem

NBody (`benchmarks/n-body.js`) executes **52.7M instructions per run**
on main (opcount build; the 54,145,199 recorded in
[nbody-180.md](nbody-180.md) minus the 1,440,000 removed by the Math
call fusion adopted there). About **37%** of them are property
instructions: register-receiver reads (`regGetProp`,
`regGetPropDup`, `regGetPropNum`) and the fused compound stores
(`arithSetProp`).

Most of these come from the compound assignments to body fields:

```js
// advance(), inner loop: 10 pairs x 72,000 steps = 720,000 iterations
bi.vx -= dx * bj.mass * mag;   // x3 (vx, vy, vz)
bj.vx += dx * bi.mass * mag;   // x3
// advance(), position loop: 5 bodies x 72,000 steps = 360,000 iterations
b.x += dt * b.vx;              // x3 (x, y, z)
```

That is 6 x 720,000 + 3 x 360,000 = **5,400,000 statements per run**
(the same count Issue #180 measured for the `arithSetProp` hand-off).
Each statement compiles to

```
R dup getProp n  <rhs>  op setPropP n
```

which the register fusions turn into `regGetPropDup` ... `arithSetProp`.
Every inline cache on this path already hits, so the remaining cost
is the dispatches themselves: two for the head and tail plus one per
`<rhs>` instruction, for every statement.

## Design

The implementation is `jswani/compiler_rmwprop.go`; the pass
`fuseRegArithSetProps` runs from `fuseRegOps` after
`fuseNumericBlocks`/`fuseNumStackBin` and **before**
`specialiseNumeric` and the register fusions, so it matches the
generic numeric forms and the raw `R dup getProp` head. It is gated
by `enableRegArithSetProp` (and requires `enableRegOps` and
`enableRegProp`).

### Measure 1: `regArithSetProp`

A statement `o.n op= rhs` is fused when all of the following hold:

- `op` is `+=` or `-=` (the compound operator is `add` or `sub`);
- the receiver `R` is a register load: a local, an argument or
  `this` (`regRecvOf`);
- the store is a popping named store of the same name
  (`setPropP`, or `setPropStrictP` in strict code);
- `<rhs>` consists only of steps the fusion can evaluate without any
  observable effect: register and numeric slot loads, number
  constants, register-receiver property reads (`R getProp`,
  `R getPropNum _toNum`), numeric expression mode arithmetic
  (`_nAdd`..`_nDiv`, `_nNeg`, `_nPlus`, non-storing `_nOp3`,
  `_nBox`) and the stack operators `+ - *`;
- static limits: at most 16 steps, 4 stack cells and 8 numeric
  registers.

Only `R` is replaced. All original instructions of the statement stay
in the code unchanged (the later passes still fuse them as before),
so a jump to any of them behaves exactly as without the fusion.

At run time the fast path, in one dispatch:

1. reads the receiver and the old value of `o.n` through the head
   `getProp`'s inline cache (the `regGetPropDup` fast path, minus
   primitive string receivers, which the store could not serve);
2. evaluates `<rhs>`, declining on any value that is not a number and
   on any read that misses its inline cache;
3. computes `old op rhs` with `regArith` and writes it through the
   store's inline cache (the `arithSetProp` fast path).

### Decline: fall back to the original sequence

Nothing is written before step 3, which is the only effect, and step
3 either completes or writes nothing. On any decline the instruction
runs its `orig` — a `regGetPropDup` over the replaced `R` — which
continues into the untouched original instructions, **from the
beginning of the statement**. Reading twice is unobservable because
every read on the fast path is a cached data property read or a
register read. The fusedTmp scratch slots and stack cells the
originals would have used are not written by the fast path; they are
dead after the statement.

### Measure 2: batching

Consecutive statements that all became `regArithSetProp` (up to 8)
are grouped into one `regArithSetPropBatch` placed at the first
statement's head. The other members keep their own
`regArithSetProp`, so jumping to any of them still works.

Partial-execution semantics: the batch runs the members in order.
When member *m* declines, members 0..*m*-1 have completed exactly as
sequential execution would have (each one finished its own store),
and member *m* has written nothing. The batch moves `pc` to member
*m*'s head and runs member *m*'s original sequence. Members after *m*
are then reached through ordinary execution and run as lone
`regArithSetProp`s.

In NBody each of the two loop bodies becomes one batch: 720,000 +
360,000 = 1,080,000 batch dispatches replace the 5.4M statements.

### Read CSE and its scope

Within **one instruction execution** (a batch, or a lone
`regArithSetProp`), property reads with the same receiver register
and the same name are served once: the first read goes through the
inline cache and its value is kept in a small local cache
(`rmwCache`, at most 8 entries) for later reads of the same key.
NBody reads `bj.mass` and `bi.mass` three times each per iteration,
so 12 reads per inner batch become 8.

This is sound because, between two such reads on the fast path:

- no user code runs (every step is a cached data property read, a
  register read or arithmetic on numbers);
- no register is written, so the receiver register still holds the
  same object;
- the only property writes are the members' own inline cache stores.
  A cached store writes one plain data slot of one shape-mode object
  (or adds one property to it) and cannot change any other
  property's value. Any store of name `n` conservatively ends the
  reuse of every cached read of `n`, whatever its receiver, because
  receivers may alias (`bi === bj`).

A value is cached only after a successful inline cache read, so it
is always a data property value; a getter, Proxy or dictionary-mode
object declines the statement before anything is cached. Cache
entries are assigned at compile time (`assignRMWCSE`); a member run
on its own starts with an empty cache and simply misses.

## Why the CSE stops at one instruction execution

A general CSE across separate instructions (for example reusing a
`regGetPropNum` result in a later statement) was not done:

- The second read would have to know at run time that **every**
  instruction in between took a pure fast path. A `regGetPropNum`, a
  numeric operation or a property store can each fall back to its
  slow path and run user code (getter, setter, `valueOf`, Proxy
  trap), which may change the property. Proving this would need a
  per-instruction "stayed pure" flag on the hot path.
- The cached value would need per-activation storage that survives
  re-entrant calls made from those fallbacks (recursion, nested calls
  into the same function, generator suspension), plus invalidation on
  exceptions.

Inside a single instruction execution both problems disappear: the
fast path either runs to the end without user code or declines
before anything is reused, and the cache lives in a Go local.
In NBody every repeated read across statements is separated by a
property store anyway, which a static cross-statement CSE would have
had to exclude.

## Why the cross-loop field cache (the original proposal) was dropped

The issue started as a "field cache": keep body field values across
loop iterations and skip the property reads. It was not pursued:

- **Invalidation is global.** A field value cached across iterations
  is invalidated by any write to that property through any reference
  (aliases, other functions, setters, `defineProperty`, `delete`,
  prototype changes, Proxy). Every call and every store between the
  cached read and its reuse would need a check, which costs at least
  what the inline cache already costs.
- **It would not hit in NBody.** The repeated fields are written in
  the same loop: `bi.vx`/`bj.vx` are updated every inner iteration,
  and `x`/`y`/`z` are updated by the position loop of every step.
  Only `mass` is loop-invariant, and keeping it would save a handful
  of reads.
- **The reads are already cheap.** With warm monomorphic caches a
  property read is a shape compare and a slot load; the measurable
  cost is the dispatch per instruction. Removing dispatches
  (measures 1 and 2) attacks that cost directly and needs no state
  outside one instruction execution.
- **Lifetime and re-entrancy.** Cross-iteration state needs a home
  per activation and must stay correct across calls, exceptions and
  generator suspension — the same problems as the cross-instruction
  CSE above, over a longer window.

## Guards and semantic equivalence

Everything that can be observed runs on the original sequence, in the
original order:

- **Conversions** (`valueOf`, `toString`, `Symbol.toPrimitive`): any
  non-number operand declines before anything is written.
- **BigInt**: a BigInt is not a number for the fast path; mixing
  errors are thrown by the original sequence.
- **Getters, setters, Proxy traps**: they miss the inline cache, so
  the read or store declines and the original instructions run the
  accessor or trap.
- **Dictionary-mode objects**: not served by the inline caches;
  declined.
- **TDZ**: a lexical binding still holding the empty value is not a
  number (and `regSrc.get` refuses it), so the original load throws
  the `ReferenceError`.
- **Strict mode**: `setPropStrictP` differs from `setPropP` only on
  its slow path (a failed write throws), which the fast path never
  takes.
- **Arithmetic**: the same IEEE operations the originals perform (raw
  floats in numeric mode, `regArith` on the stack), so NaN and `-0`
  results are identical.

Tests:

- `jswani/tests/rmw_prop_fusion_test.go` (`TestRegArithSetPropSemantics`):
  NaN, `-0`, int32 overflow, undefined properties, string operands,
  BigInt (mixing error and BigInt on both sides), `valueOf` order,
  getters/setters, rhs getters and calls that mutate the target,
  Proxy receivers, dictionary mode, prototype data properties, frozen
  and non-writable targets (sloppy and strict), `array.length`, null
  receivers, TDZ in the rhs, aliased receivers, a batch member that
  falls back, and a cached read after the member's own store.
- `jswani/rmw_prop_internal_test.go`: emission shape
  (`TestRegArithSetPropEmission`), the CSE assignment for the NBody
  loop and its invalidation by stores (`TestRegArithSetPropNBodyCSE`,
  `TestRegArithSetPropCSEKill`), and an on/off differential over the
  flag combinations off / single / single+cse / batch / batch+cse
  (`TestRegArithSetPropDifferential`).
- `jswani/tests/rmw_prop_fusion_opcount_test.go` (`-tags
  jswani_opcount`): proves the warm path is taken (the batch runs
  once per iteration; `regGetPropDup` and `arithSetProp` do not run)
  and that a Proxy receiver takes the original sequence.
- `TestRegPropEmitted` (`jswani/regprop_internal_test.go`) is an
  instruction-shape test. Its `o.x += 1;` now compiles to a
  `regArithSetProp` whose decline head is a `regGetPropDup`, so the
  expectation changed from `regGetPropDup=1` to `regGetPropDup=0,
  regArithSetProp=1` (the other counts are unchanged), with the reason
  recorded in the test.

## Remaining risks

- **The purity invariant is load-bearing.** Correct decline depends
  on every fast-path step being free of effects. Adding a step kind
  that can run user code or write a binding (a storing `_nOp3`, a
  call, a non-cached read) would break re-execution from the
  statement start. New step kinds must keep this property.
- **Dead scratch state.** The fast path does not write the fusedTmp
  slots and stack cells the originals use; this relies on them being
  dead after the statement, as the numeric fusions guarantee today.
- **CSE soundness depends on store invalidation by name.** If a
  future store form could change a property of a different name (or
  an accessor could be installed by a cached store), the
  "same name invalidates" rule would no longer be enough.
- **Coverage.** Only `+=` and `-=` with the listed `<rhs>` forms are
  fused; `*=`, `/=`, element receivers (`a[i].x`) and global
  receivers are not.
- **Profiling and opcounts.** A batch counts as one instruction, so
  opcount and profiler output for such loops is not comparable with
  earlier records instruction by instruction.
- **Code size.** The originals are kept, plus one fused instruction
  (and possibly a batch) per statement.

## Measurements

Same-tree interleaved runs, medians (NBody, ms/op):

| Environment | main | this change | Change |
| --- | --- | --- | --- |
| Linux VM (interleaved median) | 943 | 756 | **−19.8%** |
| Mac (kujiramac, M4, interleaved median of 5) | 328.3 ms | 261.8 ms | **−20.3%** |

The NBody result (`__result`) is identical to main.

Instruction counts (opcount build, NBody, totals): 52,705,265 on
main → 18,145,320 with this change. On main the property
instructions were regGetPropNum 8,640,260, regGetPropDup 5,400,000
and arithSetProp 5,400,000; after the change regGetPropNum is
4,320,266 and the fused statements appear as regArithSetPropBatch
1,080,000 (a batch counts once regardless of how many statements
it runs internally).

Regression spot checks (VM, interleaved medians): ObjectAccess
841 → 833 ms (−1.0%), SpectralNorm 506 → 511 ms (+1.0%), both
within layout noise. Full suite: `go vet ./...` clean,
`go test ./...` all pass, Test262 (TestTC39) passes,
`go test -race -short ./jswani/ ./jswani/tests/` passes.

Mutation testing of the new code: 2 of 3 mutants killed
(skipping the final store; moving the batch decline resume point
to the batch end). One mutant survived: swapping `a - b` for
`a + b` in the rsNumBin step, a step kind the fusion tests do not
exercise (the tested right-hand sides go through the rsArith
step, whose arithmetic is shared with the generic path and covered
there).
