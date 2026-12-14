# Production optimisations following Issue 91

[日本語](issue91-optimizations-ja.md)

This implements the [investigation's](issue91-followup.md) recommendations in the
engine. Both fast paths are **enabled by default**. The original investigation
measured main `99668da`; its P0 figures are not production performance claims.

## Measured production results

The three main targets improved in **all five pairs**: Mandelbrot **−28.43%**,
PartialSums **−13.78%**, and BinaryTrees **−12.39%**. These are actual old-main
versus production-implementation measurements, not the P0 speedups.

The sum of the 19 jswani medians falls **9,704.28 → 9,442.71 ms (−2.70%)**.
The median of the five paired whole-suite changes is **−2.05%**, with all five
suites faster (range −5.06% to −0.64%). The no-JIT go-quickjs control is nearly
flat at 3,364.01 → 3,367.02 ms, giving sum-of-medians time ratios of
**2.885x → 2.804x** (geometric mean of per-program ratios: 3.268x → 3.144x).
A sum weights these benchmark workloads equally; it is not a speedup forecast
for every application.

| Benchmark | Main ms | Optimised ms | Paired change | Faster pairs |
|---|---:|---:|---:|---:|
| ArrayOps | 684.71 | 679.94 | -0.41% | 3/5 |
| AsyncPromise | 674.80 | 676.47 | +1.03% | 2/5 |
| BinaryTrees | 619.42 | 534.00 | -12.39% | 5/5 |
| Closure | 698.61 | 713.34 | +2.04% | 1/5 |
| FannkuchRedux | 256.21 | 252.95 | -1.27% | 4/5 |
| JSON | 535.63 | 537.35 | +0.76% | 1/5 |
| Mandelbrot | 322.79 | 232.53 | -28.43% | 5/5 |
| MapSet | 699.43 | 687.39 | -0.43% | 3/5 |
| NBody | 389.95 | 383.54 | -1.64% | 3/5 |
| NSieve | 307.71 | 305.78 | -0.75% | 3/5 |
| ObjectAccess | 453.77 | 457.23 | +0.85% | 2/5 |
| PartialSums | 393.62 | 340.97 | -13.78% | 5/5 |
| Recursive | 305.83 | 307.46 | -0.11% | 3/5 |
| Sorting | 425.61 | 417.20 | -3.19% | 5/5 |
| SpectralNorm | 390.49 | 389.42 | +0.40% | 2/5 |
| StringConcat | 655.11 | 643.65 | -1.75% | 3/5 |
| StringLarge | 717.50 | 712.33 | +2.50% | 2/5 |
| StringOps | 537.13 | 541.14 | +2.54% | 2/5 |
| StringRegexp | 635.98 | 630.00 | +1.41% | 2/5 |

ObjectAccess changes +0.85%, compared with +1.14% in its quickjs control. Some
small slowdowns remain in this campaign: Closure +2.04% (4/5 slower), StringOps
+2.54% (3/5 slower), and StringLarge +2.50% (3/5 slower). The controls also vary;
this is not a claim of zero regressions or a measured gain for every workload.
Full samples and allocation statistics are in
[all19/summary.csv](measurements/issue91-optimization/final/all19/summary.csv).
The large targets retain essentially the same B/op: BinaryTrees stays about
172.68 MB/op; Mandelbrot stays 2,762 B/15 allocations, PartialSums 15,872 B/132.

The numeric-block pass alone reduces executed instructions as follows:

| Program | Disabled | Enabled | Reduction |
|---|---:|---:|---:|
| Mandelbrot | 67,916,128 | 31,808,350 | 53.17% |
| PartialSums | 62,670,390 | 36,819,510 | 41.25% |
| NBody | 64,225,307 | 61,345,307 | 4.48% |

[Counter log](measurements/issue91-optimization/final/numeric-counts.txt) confirms
11,875,526 / 5,483,520 / 720,000 actual numeric-block dispatches respectively.
Instrumented builds are not used for timing.

Compilation is a tradeoff: enabling numeric blocks in the same new binary takes
1.876 → 1.961 ms for the entire 19-source corpus, a **+3.83% paired median**
(5/5 slower). Allocation rises 1.960 → 2.096 MB (+6.92%; 29,891 → 31,599
allocations). This was measured separately with five pairs of 100 iterations.
Runtime construction is outside the execution benchmarks; its extra 256-byte
scratch allocation per VM should also be considered by users creating a Runtime
for every short script. [Compilation data](measurements/issue91-optimization/final/compile/summary.csv).

## Numeric expression blocks

`compiler_numeric_block.go` recognises complete, side-effect-free numeric
assignment statements and comparisons after enclosing scopes have finalised
all binding offsets. At least two arithmetic operations are required. Inputs
come only from ordinary local/argument slots, numeric slots or Number constants.
Property access, calls, dynamic scope operations and suspension are excluded.
Boxing-only return expressions are excluded because their initial measurement
regressed SpectralNorm. Assignment expressions used as values and nonzero
temporary windows retain the old path: an outer compound assignment can have a
live parked Value across a nested assignment.

At execution, all input values must already be Numbers. A miss runs the original
entry instruction and leaves the rest of the old bytecode intact, preserving
coercion order, TDZ and error positions. A hit evaluates arithmetic using at most
32 SSA float64 registers, then writes the final local or comparison result.
Each VM owns one reusable **256-byte** scratch array; no per-function allocation
or context swap is required because a successful block cannot call JS. Every
input and intermediate is defined before use. Blocks are bounded, so the normal
VM loop still polls interrupts between bounded pieces of work.

This is a compiler-generated production path, not handwritten benchmark code.
It is deliberately narrower than a general register VM.

## First property writes

`vm_set_add.go` caches adding a default named property in one of the first three
inline slots. An immutable atomic cache entry records the receiver's before and
after shapes. A hit checks extensibility, shape mode, the Runtime's unique shape
root and every prototype link (at most four). Plain prototypes must retain a
shape proving the name absent. The default Object.prototype is checked against
the current Runtime and its property generation. No object or Runtime pointer
is stored in the addition cache, so the addition cache itself does not retain a Runtime through its
Program. A weak-reference GC test covers a constructor-only Program.

Proxy/exotic prototypes, inherited properties, dictionary objects, larger
shapes, accessors and non-extensible receivers fall back to the original write.
Ordinary overwrites keep the existing cache. Sharing Programs across Runtimes
and goroutines is covered, including empty shapes and null prototypes.

## Reproduction

The process switches `JSWANI_NUMERIC_BLOCKS=0` and
`JSWANI_PROPERTY_ADDS=0` disable the respective new paths. Stage E remains a
separate, default-off experiment. Compile a comparison binary from main
`99668da` separately to obtain a real old/new comparison; do not use a new
binary with switches off as a substitute for the old source in that campaign.

```sh
baseline=$(mktemp -d)
git archive 99668da | tar -x -C "$baseline"
(cd "$baseline/benchmarks/compare" && go test -c -o /tmp/jswani-main-99668da.test .)
cd benchmarks/compare
go test -c -o /tmp/jswani-optimised.test .
cd ../..
python3 benchmarks/experiments/issue91/verify.py \
  /tmp/jswani-optimised.test /tmp/jswani-main-99668da.test \
  /tmp/issue91-optimisations
```

The verifier runs tests before measurements. The old/new campaign alternates
binary order and engine order across five rounds, three measured iterations
per sample, with `GOMAXPROCS=1` on Apple M4 / Go 1.27.3. Compilation and Runtime
construction are excluded. It measures jswani and no-JIT go-quickjs v0.46.0.
Per-benchmark changes are medians of paired changes, not ratios of separately
calculated medians. Compilation is measured separately on a 19-source corpus.

The earlier single-feature screens are retained under
[issue91-optimization](measurements/issue91-optimization/). The first numeric
screen included boxing-only exits; the next screen excluded them and reused
VM scratch registers. The final campaign uses the complete production changes
and the old main binary.

## Correctness and maintenance

- Numeric guards cover strings, BigInt, Symbol, NaN/infinities/signed zero,
  missing/extra arguments, `this`, TDZ, coercion reentry, captured locals,
  eval/with, nested assignments, async/generators and interrupts.
- Property guards cover setters on either prototype level, readonly fields,
  freeze/preventExtensions, changing prototypes, Proxy traps, null/deep
  prototypes, shared Programs and Runtime collection.
- The representation assertion cap remains 79. Four exact new switches over
  instruction/object-implementation interfaces are excluded from the line-based
  regex's false positives; new Value representation assertions still count.
- The existing atomic/noCopy warning in `compiler_fuse.go` is fixed by copying
  atomic contents with Load/Store into a fresh property cache instead of copying
  atomic containers. Both root and comparison-module `go vet` now pass.
- The Stage E instruction-count test explicitly disables the competing numeric
  block pass to continue testing Stage E in isolation. Combined execution is
  checked separately with Stage E on and off.

Validation logs and binary hashes are under
[final](measurements/issue91-optimization/final/).

The normal suite (including configured Test262), short race suite, Stage E short
suite, instrumented short suite, both `go vet` commands, and all three engines'
19-program output/known-result comparisons passed. After refining the cache to
avoid retaining a Runtime, the full core suite including Test262 and focused
race tests were rerun successfully. Test262 JSON counts include parent subtests
and must not be interpreted as a count of individual ECMAScript test files.

The previous numeric-fusion opcode test also runs a single-operator loop, which
keeps proving the legacy opcodes execute even when its original larger numeric
trees are replaced by the new blocks.
