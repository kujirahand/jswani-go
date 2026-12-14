# Issue 91: optimisation results and design

[日本語](issue91-optimizations-ja.md)

[Re-check of the small slowdowns (#120)](slowdowns-120.md)

## Results

The numeric-expression and first-property-write fast paths are enabled by
default. These production results compare main `99668da` with the implementation
in `42f0e52`, not the earlier handwritten P0.

Measured on 2026-12-14: Apple M4, Go 1.27.3, `GOMAXPROCS=1`, five alternating
old/new pairs, three measured iterations per sample. Compilation and Runtime
construction are excluded. Changes are medians of paired changes; displayed
times are separate medians.

| Benchmark | Main ms | Optimised ms | Paired change | Faster pairs |
|---|---:|---:|---:|---:|
| Mandelbrot | 322.79 | 232.53 | −28.43% | 5/5 |
| PartialSums | 393.62 | 340.97 | −13.78% | 5/5 |
| BinaryTrees | 619.42 | 534.00 | −12.39% | 5/5 |

The sum of 19 jswani medians falls from **9,704.28 to 9,442.71 ms (−2.70%)**.
All five whole-suite pairs are faster; their median change is −2.05%.
The no-JIT go-quickjs v0.46.0 control stays nearly flat at 3,364.01 to
3,367.02 ms. The sum-of-medians time ratio improves from **2.885x to 2.804x**.
This benchmark-weighted total is not an application-wide speedup guarantee.

Small slowdowns remain: Closure +2.04%, StringOps +2.54%, StringLarge +2.50%,
and ObjectAccess +0.85%. Controls also vary; this is not evidence of zero
regressions. Execution allocations are essentially unchanged: BinaryTrees stays
about 172.68 MB/op, Mandelbrot 2,762 B/15 allocations, and PartialSums
15,872 B/132 allocations.

Compilation has a cost. In the same new binary, enabling numeric blocks takes
1.876 to 1.961 ms for the 19-source corpus: +3.83% paired median, five pairs of
100 iterations. Compilation allocation rises 6.92%. Each VM gains a 256-byte
scratch array; creating a Runtime per short script also incurs this tradeoff.

## Why these changes

For 32,767 BinaryTrees nodes, initial probes measured construction at 14.17 ms,
traversal at 7.47 ms, first field writes at 7.34 ms and overwrites at 3.91 ms.
These are not additive partitions of full execution, but show costs beyond
allocation and motivate caching first writes.

A numeric-only handwritten P0 reached paired speedups of 2.13x on Mandelbrot
and 1.83x on NSieve; Value-register variants reached 1.02x and 1.45x. Those
restricted prototypes did not preserve all language semantics and were not
production performance claims. They motivated guarded float64 blocks.
Map/Set insertion and iterators, array growth and string allocation remain
separate opportunities.

## Implementation and boundaries

- **Numeric blocks:** after binding offsets are final, complete numeric
  assignment statements and comparisons with at least two operations use at
  most 32 float64 SSA registers. Inputs must already be Numbers. Failed guards
  replay the old bytecode, preserving coercion order, TDZ and error positions.
  Calls, property access, suspension, boxing-only returns, value-producing
  assignments and nonzero temporary windows retain the old path, preserving
  outer temporary Values across nested assignments.
- **Scratch storage:** each VM reuses one 256-byte array. Successful blocks
  cannot call JS, so no context swap is needed; every read follows a write.
  Bounded blocks preserve interrupt polling between finite work units.
- **Property additions:** an atomic shape-transition cache handles the first
  three ordinary inline fields. It checks extensibility, shape mode, the
  Runtime's shape root and up to four prototype links. Default Object.prototype
  changes invalidate the guard. Proxy/exotic prototypes, inherited properties,
  accessors, dictionary objects and larger shapes use ordinary writes. The
  addition cache holds no object or Runtime pointer.

`JSWANI_NUMERIC_BLOCKS=0` and `JSWANI_PROPERTY_ADDS=0`, set before process
startup, disable the respective paths. Stage E stays default-off. This is
intentionally narrower than a general register VM.

## Validation and maintenance

Normal tests including configured Test262, the short race suite, focused race
tests after cache refinement, Stage E enabled tests, instrumented tests, both
modules' `go vet`, and three-engine agreement on all 19 outputs and known
completion values passed. Regression tests cover coercions, signed zero/NaN,
arguments/this, nested assignments, reentry, suspension, interrupts, prototype
mutation, Proxy traps, shared Programs and Runtime collection.

Executed instructions fell 53.17% for Mandelbrot, 41.25% for PartialSums and
4.48% for NBody. Counter builds were separate from timing builds; these counts
are not isolated handler timings.

The existing atomic/noCopy warning was fixed using Load/Store into a fresh
property cache. The Value assertion cap stays 79; four exact instruction or
object-implementation switches are excluded from its regex's false positives.
Stage E's opcode test isolates Stage E from numeric blocks; the legacy fusion
test retains a single-operation loop to prove that path still executes.
