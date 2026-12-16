[日本語版はこちら](binary-trees-166-ja.md)

# BinaryTrees improvement (Issue #166)

Goal: improve the BinaryTrees benchmark. Beating the go-quickjs
interpreter was not the goal; this round is an improvement pass.

## Baseline (main 03d7556)

- About 830–960 ms/op in this environment (large run-to-run variance),
  151.0 MB/op, 1,349,051 allocs/op.
- The program builds 1,348,958 tree nodes, so allocations are already
  minimal: exactly one 112-byte allocation per node (the co-allocated
  `plainObject`: `Object` 32 bytes + `baseObject` 80 bytes).

## Where the time goes

Variant experiments (per node):

| Variant | Cost |
| --- | --- |
| Construction only (build depth-13 trees, no walk) | ~386 ns/node |
| Traversal only (walk a depth-13 tree) | ~177 ns/visit |
| Empty constructor body | ~279 ns/node |
| Object literal instead of a constructor | ~343 ns/node |

The instruction mix is diffuse (~31 instructions per node: returns,
direct calls, property stores/loads, `_newCall`, `_boxThis`, ...), and
the CPU profile is spread over VM dispatch (~17%), GC (write barriers,
span scanning, mallocgc; ~25%) and the recursive call machinery. A
micro-benchmark of fresh-object property additions shows the setIC
add-store hitting at ~8–15 ns per store, so the stores are not the
problem either.

Conclusion: there is no single dominant waste. The remaining cost is
the "wall" combination of per-call unit cost, GC pressure proportional
to the irreducible 112 bytes × 1.35M objects, and diffuse dispatch.
Shrinking the object representation would be a pervasive change to the
generic object machinery and is out of scope here.

## Change made

`_newCall` (the fast path for `new` on plain functions) entered the
constructor through `pushCtxSlim`. It now uses `pushCtxMicro` under
exactly the conditions `callDirect` already uses for ordinary calls:
the callee's program is `noNumSlots` and the calling activation has no
live try frame that would restore state from the new frame
(`canPushCtxMicro`). A micro frame does not save or restore the fused
numeric state (`fusedTmp`/`slotGen`/`slotEpoch`), which a `noNumSlots`
callee provably never swaps (the slim invariant). Prototype
resolution, the constructor return-value rule and `new.target`
handling are unchanged.

Safety argument, verified in the code: `handleThrow` restores context
only from the frame a try frame's `callStackLen` points at, and
`canPushCtxMicro` guarantees that no live try frame of the current
activation points at the frame about to be pushed (a live try frame of
this activation has `callStackLen == len(callStack)` at the call
site). The check is evaluated at push time, after prototype
resolution, so user code run by a prototype getter cannot invalidate
it.

A `NewMicroCount` counter (behind the `jswani_opcount` build tag,
same pattern as `CallDirectCount`) records how many constructions took
the micro path, so tests can assert the path is actually exercised.

### Considered and rejected

- Skipping the `getStr` layer in prototype resolution for
  `_newCall`: no measurable gain over the micro change in controlled
  A/B (construction-only medians 129.5 → 129.6 ms), so the extra
  fast path was dropped.
- Shrinking the object representation: out of scope (see above).

## Tests

- `jswani/tests/new_microctx_test.go`: 10 semantics cases pinned
  against the unmodified engine first (basic construction and the
  return-value rule, caller numeric state across constructions,
  constructor-local try/catch, throws crossing the construction
  frame, nested and recursive construction, `new.target`, numeric-
  slot constructors, prototype reassignment/primitive/null, finally).
  Four of the author's initial expectations were wrong and were
  corrected against the engine (spec-correct `instanceof` results,
  arithmetic slips, the non-configurable `prototype` property).
- `benchmarks/opcount_test.go`: `TestNewMicroPathSelection` asserts
  the path selection directly through the counter (plain constructor:
  micro; under a live try frame: never; numeric-slot constructor:
  never). The binary-trees assertion moved from `ctxSlim` to
  `newMicro` (~1.35M constructions take the micro path). The
  `recursive.js` `ctxSlim` assertion was already failing on main for
  the same reason (calls moved to the micro path earlier) and was
  replaced with an explanatory comment; `callDirect` remains the
  counter that proves that fast path.

## Mutation testing

Mutations were applied to the `_newCall` block specifically (an
identical condition exists in `callDirect`; the first two attempts hit
that copy and appeared to survive — the record is kept here because
it is the same trap as Issue #165):

- Removing the `canPushCtxMicro` guard: detected by
  `TestNewMicroPathSelection` (micro count 5 under a live try frame,
  want 0).
- Removing the `noNumSlots` condition: detected by the same test
  (micro count 10 for a numeric-slot constructor, want 0).
- Disabling the micro branch entirely: detected by the same test
  (0, want 30) and by the binary-trees opcount assertion.

Both guard removals are also detected by the semantics tests,
because the catching callers in them do use numeric slots across the
construction: removing the try-frame guard makes
`TestNewMicroCtxCtorThrowsToCallerCatch` produce `NaN` instead of
30 (and loses the sum in the throw-through case), and removing the
`noNumSlots` condition makes `TestNewMicroCtxNumSlotsCtor` produce
34 instead of 40. An earlier draft of this section claimed the
semantics tests could not detect them; that was wrong (the first
mutation attempts had hit the identical condition in `callDirect`,
see above) and was corrected after the strict review re-analysed
the slot allocation and the mutations were re-run against the
`_newCall` block itself. The counter-based path-selection assertion
remains the direct, deterministic detection route. All mutations
were reverted from backup copies.

## Validation

- `go vet ./...` clean; `go test -short ./...` all pass.
- Full `go test ./jswani` including Test262 (run with the main tree's
  test262 checkout temporarily linked in, then removed): pass.
- `go test -race ./jswani/tests/`: pass.
- All 19 benchmarks: expected results unchanged; allocations and
  B/op unchanged everywhere (the change performs no allocation
  changes).

## Measurements

This VM is shared and its load varies by more than the effect size,
so single runs are meaningless; numbers below are interleaved A/B
medians against the unmodified main binary.

Interleaved A/B on the full benchmark (benchtime=3x, 12 pairs):
medians 821 ms (base) vs 858 ms (changed), pair wins 7–5 — the
difference is inside the session noise (single runs of the same
binary ranged 762–1080 ms, and a later series under heavier external
load ranged 0.93–2.70 s for both binaries). The most controlled
series available, the construction-only variant (7 interleaved
rounds, benchtime=10x), gave medians of 131.8 ms (base) vs 129.5 ms
(changed), i.e. about −1.7% on the construction component, which is
about −1% of the whole benchmark. The honest summary: the change is
strictly less work per construction (fewer context field writes on
entry and return), its expected effect is on the order of 1%, and
that is at or below this environment's noise floor for the full
benchmark, so no larger number is claimed.

Allocations and B/op are identical before and after (1,349,05x
allocs/op, 151.0 MB/op), as expected: the change removes context
field writes, not allocations.

## What remains (the wall)

Per node the program still pays two function activations for
construction (the recursive builder and the constructor), one for
traversal, ~31 dispatched instructions, and the GC cost of 112 bytes
of short-lived object per node. Closing the remaining ~3x gap to the
go-quickjs interpreter would need cheaper calls, a smaller object
representation, or fewer dispatched instructions per node — the
structural themes already recorded for Recursive and Closure.
