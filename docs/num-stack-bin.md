# numStackBin: single-operator numeric statement fusion (Issue #122 spike)

[日本語版](num-stack-bin-ja.md)

## What it does

A statement such as `k += i` or `k = a * b` on `var` bindings that live on
the frame stack compiled to four instructions:

```
loadNumStack{tmp: t, a}; loadNumStack{tmp: t+1, b}; _nAdd{t}; storeNumStack{tmp: t, d, pop}
```

(the stack1 forms and `_nSub` / `_nMul` / `_nDiv` are also accepted).
Numeric blocks only take expressions with at least two operators, so these
one-operator statements stayed as four dispatches. `numStackBin`
(`jswani/compiler_numstackop.go`) replaces the FIRST instruction with a
single fused op and skips the other three, following the same pattern as
the neighbouring fusions: no pc moves, and a jump into the middle of the
sequence runs the untouched originals.

## Semantics

The fast path runs only when both operands are already ints or floats,
where the original sequence cannot call user code, throw or allocate; it
computes raw IEEE arithmetic and stores `floatToValue` of the result,
exactly as the original numeric path does. Anything else executes the
replaced `loadNumStack` and returns, so the remaining originals run as
before (coercions, string concatenation, BigInt errors and their source
positions). Both operands are read before the destination is written, so
a deoptimisation has written nothing and `k += k` / `i = k + i` behave as
in the original. Only the popping store form is fused, since the other
form pushes the assigned value.

## Measurements

Op counts (`-tags jswani_opcount`, single run, main `7d417e5`):

| Benchmark | Before | After | Change |
|---|---:|---:|---:|
| NSieve | 52,958,871 | 35,917,335 | −32.2% |

`numStackBin` executed 5,680,512 times, saving exactly 3 dispatches each.
Other benchmarks (Mandelbrot, NBody, FannkuchRedux, Closure) do not emit
the pattern and are unchanged.

Wall time (this VM, GOMAXPROCS=1, 9 alternating pairs, 1x per run):
NSieve median per-pair change −19.5% (about 1.24x), faster in all 9 pairs;
medians 769.9 ms → 625.9 ms. Mandelbrot as a control was unchanged
(423.6 ms → 423.5 ms). This VM's load varies widely, so the definitive
numbers should be re-measured in the Apple M4 environment used for
Issue #113.

## Context

This came out of the Issue #122 register-VM spike. The pre-agreed bar for
generalising to a register VM was a 1.5x additional gain on at least two
numeric benchmarks; this fusion reaches about 1.24x on NSieve only, so
the spike concluded against a general register VM migration for now, and
this change is proposed on its own as an incremental improvement under
Issue #123. See the Issue #122 comments for the full record.

## Verification

New tests in `jswani/compiler_numstackop_test.go` cover the firing and
non-firing patterns, the fast path, deoptimisation, and on/off semantic
equivalence (loops, sub/mul/div, `-0`, values above 2^53, string
concatenation, `valueOf` order, BigInt mixing errors, value-used
assignments, TDZ, and the nsieve function itself). Mutation testing
(operator swap, matcher disabled) was detected by the tests. `go vet`,
the full short test suite, and the three-engine output consistency tests
pass.
