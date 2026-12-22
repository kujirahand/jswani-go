# Guarded inlining of pure numeric leaf functions (Issue #206, stage 1a)

[日本語版はこちら](leaf-call-inline-206-ja.md)

Stage 1a of Issue #205: the first of the two loop-fusion extensions
split out in Issue #206. The target was SpectralNorm, whose inner
loops call the pure leaf function `A(i, j)` 2,704,000 times.

## Design

A function declaration qualifies as a *pure numeric leaf* when:

- it is not async and not a generator, has no nested declarations,
  and takes at most 8 plain identifier parameters (no defaults, no
  rest, no destructuring, no duplicate names);
- its body is a single `return` of an expression built only from
  numeric literals, its own parameters, the binary operators
  `+ - * /` and the unary operators `- +`.

For a call to such a function in numeric expression context
(`emitNumericRec`), the compiler emits a `leafCall` instruction in
place of the generic sequence's first instruction; the original
sequence stays in place behind it.

`leafCall` resolves its execution plan lazily on first run: by then
`finaliseVarAlloc` and the register-operand fusion have rewritten the
placeholder loads into their final forms, so the plan is built from
the finished code with `absorbStrCallArg` (one callee reader plus one
reader per argument). A site whose finished sequence cannot be read
purely declines permanently to the generic sequence.

On each execution the fused instruction:

1. reads the callee through its reader and checks the identity guard:
   the callee must be the `*funcObject` whose `prg` is the Program
   compiled from that exact declaration literal (duplicate
   declarations are told apart by the literal). Reassignment of the
   binding — to another function, or to a non-function — fails the
   guard;
2. reads the arguments through their readers and requires every one
   to already be an int or float value;
3. evaluates the return-expression tree with the same helpers the
   callee's own numeric tree uses (`numericTmp`,
   `numericBinaryVals`, `numericNegVal`, `numericPlusVal`,
   `tmpValue`), pushes the result and skips the whole generic
   sequence.

Any failed check executes the original first instruction and lets
the generic sequence run unchanged, so the fusion is invisible
unless it fires. Readers are pure, so nothing has touched the VM
stack before a decline.

## Measurements (development VM, interleaved A/B, same tree)

`enableLeafInline` on/off, SpectralNorm, `-benchtime=3x`, 5 rounds:

| | median |
|---|---:|
| on | ≈495 ms |
| off | ≈848 ms |

**-41.6%**, far past the pre-set -10% bar of Issue #206.
Allocations are unchanged (86 vs 83 allocs/op, noise).

opcount (one run of each benchmark program):

- `jswani.leafCall` fires exactly **2,704,000** times in
  spectral-norm.js and nowhere else in the suite.
- SpectralNorm's total executed instructions fall from ≈56.9M to
  **19.0M** (-66.6%): the call, the context switch and the callee's
  ~29 instructions per call are gone.
- Side effect: Closure also improves (min-of-2 ratio 0.83 in the
  full-suite comparison), as it contains eligible leaf functions.
- No other benchmark regresses beyond session noise. Because
  `leafCall` instructions exist only in spectral-norm.js (and the
  Closure program), the ±5% wobble seen in MapSet / AsyncPromise in
  single-run comparisons is code-layout noise of the kind recorded
  in docs/object-access-160-ja.md; interleaved 5-round medians for
  those two were +6.7% / +4.8% on a heavily loaded shared VM, with
  zero leafCall sites in either program. This is recorded honestly
  as unresolved noise, not as a regression of the fusion itself.

## Verification

- New semantic tests `jswani/tests/leaf_call_test.go` (26 cases):
  reassignment (to another function, to a same-shape function, to a
  non-function, and restore), string and `valueOf` arguments
  (including a parameter used several times, compared against a
  generic-context reference in the same script), arity mismatch,
  leaves referencing outer variables or globals (not inlined),
  multi-statement bodies, division by zero, negative zero, integer
  precision, nested trees, strict-mode block functions, closures
  re-created per call, duplicate declarations, parameter shadowing,
  argument evaluation order.
- `jswani/tests/leaf_call_opcount_test.go` proves the path is taken
  (counts 100, then 10 after a swap-and-restore, then 0 off the
  numeric path). `benchmarks/opcount_test.go` now asserts
  leafCall >= 2,700,000 for spectral-norm.js instead of the old
  callDirect count for `A`.
- Mutation testing (before review): neutralising the `prg` identity
  guard — killed by the reassignment tests; swapping the evaluator's
  binary operands — killed. Removing the int/float argument check
  **survived**: analysis shows it is an equivalent mutant, because
  the evaluator uses the same `numericBinaryVals` helpers as the
  callee's own numeric tree, including its lazy generic fallback for
  non-numeric operands (a string argument follows the same
  concatenation path in both). The check is kept as a conservative
  guard.
- Full test suite including Test262: PASS. `-short -race`: PASS.
  `go vet ./...`: clean.

## Notes

- One existing quirk this work surfaced (not introduced by it): in
  the engine's numeric mode a string operand is converted lazily by
  the generic helpers, so `A("3", 1)` for the spectral-norm `A`
  yields the string-concatenation result `0.00020744…`, not the
  ToNumber result. The leaf evaluator reproduces the callee's
  behaviour exactly, and a test pins it.
- Stage 1b (PartialSums segment fusion) is tracked in Issue #206.
