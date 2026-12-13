# Benchmarks

The `benchmarks/` directory contains a suite of well-known benchmark
algorithms implemented as standalone JavaScript programs, plus a Go harness
that runs them as Go benchmarks. The suite exists to give the speed work in
Issue #5 a stable before/after yardstick (Issue #6).

## Programs

| Program | Origin | What it stresses |
| --- | --- | --- |
| `binary-trees.js` | Benchmarks Game | allocation, object churn, GC pressure |
| `fannkuch-redux.js` | Benchmarks Game | array indexing, integer loops |
| `mandelbrot.js` | Benchmarks Game | floating-point loops |
| `n-body.js` | Benchmarks Game | floating-point math, property access |
| `nsieve.js` | SunSpider | array allocation and scanning |
| `partial-sums.js` | SunSpider | `Math.*` functions in loops |
| `recursive.js` | SunSpider | function-call overhead (ackermann / fib / tak) |
| `spectral-norm.js` | Benchmarks Game | floating-point loops, function calls |
| `string-concat.js` | Original | string building: `+=`, `join`, template literals, `repeat`, `concat` |
| `string-ops.js` | Original | String.prototype methods over a 20000-character text and 2000 words |
| `string-regexp.js` | Original | RegExp test/exec/match/replace/split/search over 5000 log lines |
| `object-access.js` | Original | property access, method calls, `in`/hasOwnProperty, add/delete, enumeration |
| `sorting.js` | Original | array indexing and comparisons: hand-written sorts and built-in `sort` |
| `array-ops.js` | Original | built-in Array methods: push/pop, map/filter/reduce, slice/splice, flat, fill |
| `string-large.js` | Original | String/RegExp operations on one ~700000-character string |
| `json.js` | Original | `JSON.stringify` / `JSON.parse` of 5000 records (~1 MB) |

Every program is deterministic and self-contained. Each one stores its
result in `globalThis.__result` and prints it when `console` is available,
so a program can also be run directly:

```
go run ./cmd/jswani benchmarks/n-body.js
```

All sixteen programs were verified to produce a `__result` identical to
Node.js v24 (2026-12-11), including the published n-body energies and the
spectral-norm value 1.274219991 for n = 100.

## Running

```
go test -bench . -benchmem -run '^$' ./benchmarks
# or, from the repository root:
just bench .
```

The harness (`benchmarks/benchmark_test.go`) compiles each program once,
creates one runtime with a no-op `console.log`, and loops `RunProgram`.
`TestBenchmarkProgramsRun` runs every program once as a smoke test and is
part of the normal test suite.

## Baseline (2026-12-11)

Measured on the development VM (AMD EPYC 9D25, linux/amd64, GOMAXPROCS=4),
Go 1.27.3, before any Issue #5 optimization:

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| BinaryTrees | 198,679,352 | 73,937,833 | 953,658 |
| FannkuchRedux | 316,688,953 | 695,246 | 86,050 |
| Mandelbrot | 264,964,104 | 45,673,852 | 5,708,880 |
| NBody | 272,217,146 | 32,460,032 | 4,055,790 |
| NSieve | 224,871,760 | 49,466,897 | 2,095,425 |
| PartialSums | 95,578,613 | 10,566,538 | 1,319,750 |
| Recursive | 62,090,954 | 470,018 | 32,571 |
| SpectralNorm | 272,360,842 | 28,549,406 | 3,554,171 |

Absolute numbers depend on the machine; what matters for Issue #5 is the
relative change on the same machine. Save the output before a change
(`go test -bench . -benchmem -run '^$' ./benchmarks > before.txt`) and
compare afterwards, e.g. with `benchstat before.txt after.txt`.

## First speedup pass (2026-12-11, Issue #5)

The first optimisation pass targeted the conversion overhead that CPU
profiles of Mandelbrot and N-Body pointed at (`floatToValue` ≈ 32% and
`toNumeric` ≈ 22% cumulative):

1. The small-integer cache in `intToValue` only covered -256..-1, so the
   most common values (0 and positive integers) allocated on every use
   (`runtime.convT64` ≈ 17% cumulative). The cache now covers -256..1023.
2. `floatToInt` used `math.Trunc` to test integrality. It now range-checks
   first and verifies with an `int64` round-trip, which rejects NaN and
   ±Inf through the range check and keeps the -0 exclusion.

Allocation counts (`-benchtime=1x`, same VM, before → after) are the
deterministic part of the result; wall-clock times on this shared VM vary
too much between runs to quote:

| Benchmark | allocs/op before | allocs/op after |
| --- | ---: | ---: |
| BinaryTrees | 953,732 | 952,561 |
| FannkuchRedux | 86,108 | 67,353 |
| Mandelbrot | 5,708,888 | 5,708,883 |
| NBody | 4,055,854 | 4,055,079 |
| NSieve | 2,095,496 | 2,060,555 |
| PartialSums | 1,319,896 | 1,304,357 |
| Recursive | 32,582 | 162 |
| SpectralNorm | 3,554,252 | 3,446,771 |

Recursive (small-integer function calls) benefits most, as expected.
Mandelbrot's allocations are float-dominated and barely move; its gain
is in CPU time only.

One idea was tried and dropped: checking `vm.interrupted` every ~100
instructions instead of every instruction breaks the established
interrupt semantics — a `Runtime.Interrupt` raised inside a Go callback
must take effect on the next instruction (four existing interrupt tests
fail, and the captured stack position changes). The per-instruction
check stays.
## Second speedup pass (2026-12-11, Issue #5)

Allocation profiling of ArrayOps showed `generic_push` among the top
allocators: `Array.prototype.push` was the only common array method
without a fast path (pop already had one). Every push paid for a
string-keyed `length` round-trip — `getStr("length")`, which boxes the
length through `getLengthProp`/`intToValue`, and `setOwnStr("length", …)`.

`arrayproto_push` now handles a real `*arrayObject` with a writable
length directly: it reads `a.length`, writes the elements through the
usual `obj.self.setOwnIdx` (so prototype setters, extensibility checks
and mid-loop conversion to a sparse array behave exactly as in
`generic_push`), and fixes the length up with `setLengthInt`. Lengths
at or above `math.MaxUint32` and non-array receivers still use
`generic_push`.

Result (allocs/op, `-benchtime=1x`, same VM): ArrayOps
3,752,888 → 3,311,285 (-11.8%), with the other benchmarks unchanged
within noise. Seven new tests in `jswani/tests/array_push_test.go`
cover the prototype-setter, frozen-array, array-like, sparse-conversion
and throwing-setter cases.

## Third speedup pass (2026-12-11, Issue #5)

Two changes aimed at float-heavy loops (details in
[docs/speedup.md](speedup.md)): numeric fast paths in
`_add`/`_sub`/`_mul`/`_div` that skip `toNumeric` (which re-boxed
`valueFloat` operands on every operation), and fused multiply-add
instruction pairs that keep the intermediate product unboxed in a
per-activation tmp slot while preserving the generic evaluation and
conversion order exactly.

Result (allocs/op, `-benchtime=1x`, same VM):

| Benchmark | Before | After |
| --- | ---: | ---: |
| Mandelbrot | 5,708,878 | 1,461,749 |
| NBody | 4,055,026 | 1,504,515 |
| SpectralNorm | 3,446,700 | 2,656,415 |
| PartialSums | 1,304,250 | 1,019,025 |

Other benchmarks are unchanged within noise.

## Fourth speedup pass (2026-12-11, Issue #21)

Numeric expression mode, following the design posted on Issue #21.
PR-0 added tagged numeric instructions (`_toNum`, `_nAdd`/`_nSub`/
`_nMul`/`_nDiv`, `_nNeg`/`_nPlus`, `_nCmp`, `_nBox`) that keep values
in the per-activation `fusedTmp` slots as unboxed floats or tagged
Values. PR-1 makes the compiler emit them for arithmetic trees with
at least two operators and for relational comparisons whose sides
contain arithmetic: intermediate results stay unboxed and only the
final result is boxed once. Trees containing a string literal stay
on the generic path. Evaluation and conversion order are identical
to the generic sequence (each operator converts its operands at the
same point), so `valueOf` side effects, BigInt mixing and string
concatenation behave exactly as before.

Result (allocs/op, `-benchtime=1x`, same VM):

| Benchmark | Before | After |
| --- | ---: | ---: |
| Mandelbrot | 1,461,752 | 495,493 |
| NBody | 1,504,539 | 1,054,445 |
| SpectralNorm | 2,656,409 | 1,200,968 |
| PartialSums | 1,019,026 | 775,456 |

StringConcat, Recursive and ObjectAccess are unchanged within noise.
Tests: `jswani/tests/numeric_expr_test.go` (semantics and conversion
order), `jswani/numeric_expr_internal_test.go` (emission) and
`jswani/numeric_ops_internal_test.go` (the instructions themselves).
Test262 still passes in full.

## Fifth speedup pass (2026-12-11, Issue #21 PR-2)

Numeric local slots, following the Issue #21 design. Eligible var
bindings (function scope, all access points simple, numeric-mode
uses at least as frequent as generic loads) live in tagged slots in
the fusedTmp frame above the program's numeric tmp region instead
of the Value stack, so numeric reads and writes of locals no longer
box at all. Slots are initialised by an activation-epoch scheme: a
generation array parallel to fusedTmp records which activation
wrote each slot, and unwritten slots read as undefined, so no entry
initialisation is needed even though slot slices are recycled
between calls. Generic loads and stores of slotted bindings are
rewritten to slot forms that box only at that boundary.

Result (allocs/op, `-benchtime=1x`, same VM):

| Benchmark | Before | After |
| --- | ---: | ---: |
| Mandelbrot | 495,493 | 2,634 |
| NBody | 1,054,445 | 854,390 |
| SpectralNorm | 1,200,968 | 1,201,129 |
| PartialSums | 775,456 | 775,516 |

Tests: `jswani/tests/numeric_slots_test.go` (semantics: recursion,
sibling calls, generators, async, exceptions, closures) and
`jswani/numeric_slots_internal_test.go` (emission and eligibility).
Test262 still passes in full.

## Baseline for the added programs (2026-12-11)

Measured in the same run as a re-check of the original eight, on the same
development VM (AMD EPYC 9D25, linux/amd64, GOMAXPROCS=4), Go 1.27.3.
The VM is shared, so absolute times vary considerably between runs
(the original eight measured 0.5x-5x their baseline above in the same
run); B/op and allocs/op are stable and are the more reliable figures.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| StringConcat | 485,753,854 | 69,045,453 | 2,545,468 |
| StringOps | 281,939,843 | 39,621,718 | 1,928,637 |
| StringRegexp | 329,134,289 | 59,942,494 | 1,010,868 |
| ObjectAccess | 305,108,826 | 33,915,358 | 1,400,483 |
| Sorting | 266,203,513 | 18,336,152 | 1,396,527 |
| ArrayOps | 412,366,916 | 144,507,965 | 3,801,021 |
| StringLarge | 154,456,497 | 53,896,336 | 998,200 |
| JSON | 280,437,719 | 112,952,156 | 2,533,723 |

Sorting was originally the heaviest of the new programs (about 1.8 s)
because it included a built-in sort of 100,000 numbers, so its sizes
were reduced (quicksort 4,000; merge/heap sort 2,500 each; insertion
sort 600; built-in numeric sort 10,000; built-in string sort 2,000).
Large arrays are still covered by ArrayOps (100,000 elements),
StringLarge and JSON. StringLarge works on a single
695,650-character string (12,000 lines). The JSON program round-trips
5,000 records; one `JSON.stringify` of the record array is 979,796
characters (the wrapped form is 989,819 characters).

All sixteen programs were verified to produce a `__result` identical to
Node.js v24 (2026-12-11).

## goja comparison (2026-12-11)

The `benchmarks/compare/` module runs the same programs on goja
(github.com/dop251/goja, the engine this fork ultimately derives from).
Both engines were measured in the same run, as paired sub-benchmarks:

| Benchmark | jswani (ms) | goja (ms) |
| --- | ---: | ---: |
| BinaryTrees | 234 | 253 |
| FannkuchRedux | 309 | 296 |
| Mandelbrot | 351 | 440 |
| NBody | 361 | 348 |
| NSieve | 314 | 319 |
| PartialSums | 98 | 104 |
| Recursive | 65 | 67 |
| SpectralNorm | 276 | 270 |

The two engines are currently at near parity: allocation counts are
virtually identical (same lineage), and the timings differ by only a few
percent in either direction — within this VM's run-to-run variance,
except possibly Mandelbrot. In other words, the fork has not diverged
from goja performance-wise yet; Issue #5 starts from here.
## go-quickjs comparison (2026-12-11)

The `benchmarks/compare/` module also runs every program on
go-quickjs (github.com/go-quickjs/go-quickjs v0.46.0, a pure-Go
reimplementation of QuickJS-NG), as a third sub-benchmark. All sixteen
programs produce a `__result` identical to jswani and goja on it (the
compare module's smoke test now checks all three engines).

One run on the development VM (`-benchtime=2x`; the jswani/goja
columns on this shared VM are noisy — treat them as indicative only,
the gap to go-quickjs is far larger than the noise):

| Benchmark | jswani (ms) | goja (ms) | go-quickjs (ms) | go-quickjs vs jswani |
| --- | ---: | ---: | ---: | ---: |
| BinaryTrees | 345 | 195 | 47 | ~7x faster |
| FannkuchRedux | 297 | 308 | 32 | ~9x faster |
| Mandelbrot | 323 | 268 | 11 | ~29x faster |
| NBody | 336 | 705 | 14 | ~25x faster |
| NSieve | 329 | 264 | 21 | ~16x faster |
| PartialSums | 90 | 110 | 16 | ~5.5x faster |
| Recursive | 64 | 72 | 19 | ~3.3x faster |
| SpectralNorm | 385 | 290 | 39 | ~10x faster |
| StringConcat | 298 | 510 | 53 | ~5.6x faster |
| StringOps | 212 | 260 | 51 | ~4.2x faster |
| StringRegexp | 164 | 160 | 46 | ~3.6x faster |
| ObjectAccess | 150 | 247 | 61 | ~2.5x faster |
| Sorting | 195 | 179 | 28 | ~7x faster |
| ArrayOps | 475 | 601 | 140 | ~3.4x faster |
| StringLarge | 124 | 120 | 68 | ~1.8x faster |
| JSON | 501 | 413 | 78 | ~6.5x faster |

Two caveats. First, this is go-quickjs's interpreter only: its
experimental JIT needs a build tag and an explicit option, neither of
which this run used (the harness can now measure the JIT separately
as the opt-in `quickjs-jit` engine; see the end of this document).
Second, `B/op` and `allocs/op` are not
comparable for go-quickjs — it manages values in its own heap, so its
Go-side allocations are tiny by construction. Only the timings are
meaningful, and they show how much headroom a register-based design
with native handlers has over the current tree-walking of values in
jswani/goja.

## Node.js comparison (2026-12-11)

The same eight programs run under Node.js v24.22.1 (V8), measured with a
`vm`-context runner: 3 warmup runs, median of 10 runs, fresh context per
run. jswani figures are the baseline above.

| Benchmark | jswani (ms) | Node.js (ms) | Node is faster by |
| --- | ---: | ---: | ---: |
| BinaryTrees | 199 | 4.7 | ~42x |
| FannkuchRedux | 317 | 8.5 | ~37x |
| Mandelbrot | 265 | 4.3 | ~62x |
| NBody | 272 | 15.8 | ~17x |
| NSieve | 225 | 8.2 | ~27x |
| PartialSums | 96 | 34.1 | ~2.8x |
| Recursive | 62 | 4.3 | ~14x |
| SpectralNorm | 272 | 5.3 | ~51x |

V8 is a JIT engine, so a large gap is expected; the table shows where it
is largest (tight floating-point and allocation loops) and smallest
(`Math.*`-heavy partial-sums, where both engines spend most of the time
in the same libm routines).

Raw output of the baseline run:

```
goos: linux
goarch: amd64
pkg: github.com/kujirahand/jswani-go/benchmarks
cpu: AMD EPYC 9D25 126-Core Processor
BenchmarkBinaryTrees-4           6   198679352 ns/op   73937833 B/op    953658 allocs/op
BenchmarkFannkuchRedux-4         4   316688953 ns/op     695246 B/op     86050 allocs/op
BenchmarkMandelbrot-4            4   264964104 ns/op   45673852 B/op   5708880 allocs/op
BenchmarkNBody-4                 4   272217146 ns/op   32460032 B/op   4055790 allocs/op
BenchmarkNSieve-4                5   224871760 ns/op   49466897 B/op   2095425 allocs/op
BenchmarkPartialSums-4          12    95578613 ns/op   10566538 B/op   1319750 allocs/op
BenchmarkRecursive-4            18    62090954 ns/op     470018 B/op     32571 allocs/op
BenchmarkSpectralNorm-4          4   272360842 ns/op   28549406 B/op   3554171 allocs/op
PASS
```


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

## Benchmark infrastructure: CSV output and engine selection (2026-12-11, Issue #29)

- New tool `benchmarks/tools/benchcsv` converts `go test -bench`
  text output (stdin or a file) into CSV with the columns
  `benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision`.
  `measured_at` defaults to the conversion time (RFC3339) and
  `git_revision` to `git rev-parse HEAD`; both can be overridden
  with `-time` / `-rev`. Non-benchmark lines (`goos:`, `PASS`, ...)
  are ignored, and sub-benchmark names (`BenchmarkX/jswani-4`) are
  split into benchmark + engine; top-level benchmarks get the
  `-engine` value (default `jswani`).
- The same tool compares two CSV files:
  `benchcsv diff [-threshold 5] [-fail-on-regression] before.csv after.csv`
  lists the allocs and ns percent changes per benchmark/engine and
  flags rows whose allocs grew beyond the threshold.
- The compare harness now selects engines without a `-bench`
  regex: the `BENCH_ENGINES` environment variable or the
  `-bench-engines` flag (flag wins) in `benchmarks/compare`.
  Accepted names are `jswani`, `goja`, `quickjs` (alias
  `go-quickjs`); unknown names are an error, duplicates are
  dropped, and the smoke test follows the same selection.
  Selection is run-time only — measuring jswani without building
  the compare module remains the `./benchmarks` package's job.
- `just bench [file]` writes comparison results to `bench.csv` by default
  and generates `bench.md` in the project root. The Markdown table shows
  ms/op and ratios relative to jswani; its total sums ms/op across benchmarks.
  To render an existing CSV, run `go run ./benchmarks/tools/benchmd bench.csv bench.md`.
- Other recipes include `just bench-csv [file]`, `just bench-compare-csv [file]` and
  `just bench-diff <before.csv> <after.csv> [threshold]`.
- Verified end to end on this VM: the jswani-only CSV contains
  all 16 benchmarks, `BENCH_ENGINES=jswani,goja` produces
  32 rows with no quickjs rows, `-bench-engines=quickjs` runs
  only quickjs, and a self-diff reports 0.0% everywhere.
  Mutation checks (regression comparison inverted, B/op and
  allocs/op swapped in the parser, engine filter bypassed) are
  all caught by the new tests.
- A Sol review pointed out three defects, all fixed: the file
  argument must precede no flags in the usage example (Go's flag
  package stops at the first positional argument), `readCSV` now
  rejects malformed or missing numeric values with a line number
  instead of treating them as 0, and conversion now fails when
  B/op or allocs/op are absent (a run without `-benchmem`)
  instead of writing 0 for an unmeasured metric.

## quickjs with and without JIT (2026-12-11, follow-up to Issue #29)

The `quickjs` engine in the compare harness is now explicitly the
no-JIT state: its runtime is created with `quickjs.New()` and no
options, which in go-quickjs v0.46.0 is the interpreter only, with
no JIT optimisation regardless of build tags. It stays in the
default engine set, so the no-JIT numbers are always available and
labelled as such in text and CSV output (`engine=quickjs`).

For comparison, an opt-in `quickjs-jit` engine (not in the default
set) creates the runtime with `quickjs.WithJIT()` plus
`WithJITBackground(false)` (on-the-spot compilation, so benchmark
runs are deterministic). It only compiles natively in builds with
`-tags quickjs_jit` on linux/amd64, windows/amd64, darwin/arm64 or
linux/arm64; in other builds go-quickjs silently falls back to the
interpreter, so the harness mirrors that build condition
(`jit_supported.go` / `jit_unsupported.go`) and logs a warning
whenever `quickjs-jit` is selected in an unsupported build.

```
cd benchmarks/compare
BENCH_ENGINES=quickjs,quickjs-jit go test -tags quickjs_jit -bench . -benchmem -run '^$' .
```

Measured on this VM (`-benchtime=10x`, with the tag): Mandelbrot
10.2 ms/op (quickjs) vs 2.8 ms/op (quickjs-jit), NBody 13.7 vs
5.4 ms/op. Without the tag, the warning appears in `-v` output and
the two engines agree, as the smoke/agreement tests verify in both
build modes. benchcsv keeps `quickjs` and `quickjs-jit` as distinct
engine values.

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

## Eighth speedup pass: shapes, slots and a read inline cache (Issue #33)

Property storage moved from a per-object map to a shared immutable
name layout (a *shape*) plus a per-object slot array, and the four
named property read instructions gained a monomorphic inline cache
keyed on (shape, slot):

- Storage alone (PR-1): BinaryTrees 951,254 → 679,532 allocs/op
  (-28.6%, per-object maps are gone), JSON -11.2%, ObjectAccess
  -3.8% allocs and -9.4% time. Objects demote to the previous
  dictionary storage on mid-list deletes, integer-like keys, more
  than 64 properties, template objects and a few other cases, so
  semantics are unchanged.
- Read cache (PR-2): NBody 155.0 ms → 135.8 ms (-12.4%, 3-run
  medians). A pure dot-read micro benchmark improves -4.1%.
  ObjectAccess is unchanged overall: most of its time is dynamic
  keys, prototype method calls, add/delete and enumeration of a
  500-key dictionary object, all outside the cache's v1 scope
  (own data properties of plain objects).
- Write cache (PR-3): the eight setProp instructions check the
  same (shape, slot) entry and write the slot directly when it
  holds a raw value. NBody moves 135.8 ms -> 133.3 ms (within
  noise of the read-cache figure; the generic write was already
  just a shape lookup plus a slot store after PR-1).
- Allocs are unchanged by the caches; they remove lookup work,
  not allocations. Full test suite and Test262 pass throughout.

## Ninth speedup pass (reverted): opcode dispatch (Issue #34)

An opcode-switch dispatch was built and measured, and the result
was negative: PRs #45, #47 and #48 were reverted, keeping only the
PR-0 measurement infrastructure. The record is kept so the
experiment is not repeated blindly.

What was built: the compiler kept emitting instruction objects,
and at finalisation each Program gained a parallel `ops []opWord`
array (8-byte fixed words, same indices as `code`). Jumps, stack
loads/stores, loadVal, the numeric/fused instructions and generic
arithmetic were converted to native opcodes executed in a switch
loop with a localised pc and interrupt checks thinned to every
128 instructions; everything else fell back to `exec`.

What the measurements showed:

- The entry-program gate (`hasNativeOps`) meant the benchmarks
  almost never entered the new loop: top-level programs contain
  few converted instructions, and JS-to-JS calls continue in the
  same `run()`. Earlier "neutral" results for the conversion PRs
  were therefore legacy-loop versus legacy-loop.
- With the loop forced on (interleaved, 4 rounds, -benchtime=10x):
  NBody +14.8%, Recursive +4.4%, ObjectAccess +2.8%,
  BinaryTrees +2.3%, Mandelbrot -3% versus main.
- Ablation — the switch loop with every instruction left
  generic — cost +42% (Mandelbrot), +35% (NBody) and +31%
  (Recursive) on its own. The loop's fixed cost (the ops fetch,
  the switch dispatch, pc synchronisation around every delegated
  `exec`, program-change checks) is far larger than what native
  cases can win back: a native case saves only one indirect call
  over its `exec` body, and Go's ABI (no callee-saved registers)
  means a localised pc is spilled and reloaded around every call
  anyway.

Conclusion: for this engine's instruction granularity and call
structure, partial opcode conversion cannot repay the generic
boundary's fixed costs. Future work should reduce the number of
instructions executed (more fusion) and the cost of the heavy
instructions themselves (calls, property access), not the
dispatch mechanism. The build-tagged instruction counter from
PR-0 (`jswani_opcount`) remains for that work.

## Tenth speedup pass: prototype-side inline cache (Issue #42)

The read inline cache from the eighth pass now also caches
properties found on the prototype chain. The entry holds no
object identity: it records the receiver's shape plus the shape
of every chain link up to and including the holder
(`protos [4]*shape`, depth capped at 4). A hit re-walks the live
prototype pointers, checking each link is a shape-mode
baseObject with exactly the recorded shape — which proves the
name is still absent from every earlier link — and then reads
the holder's slot live with the usual accessor checks. There is
no invalidation bookkeeping: shadowing, deletion, accessor
conversion, dictionary-mode demotion and setPrototypeOf all
surface as a shape or mode mismatch at hit time. A same-shape
prototype swap stays correct because the current holder's slot
is read. Dictionary-mode links (including Object.prototype) are
never cached, so `hasOwnProperty` and friends stay on the slow
path by design.

Measured against main (interleaved rounds, -benchtime=10x;
this shared VM's wall clock is noisy, so medians of longer runs
are given too):

- ObjectAccess: about -8% in the quietest batch (branch faster
  in 3/3 rounds, 133.8ms vs 146.1ms on average); medians of
  -benchtime=2s runs put it at about -3.5%. Allocations are
  unchanged.
- A method-call micro-benchmark (two prototype method calls
  per iteration over 100 instances): about -4% in the quiet
  batch, level medians under load — the call itself dominates
  this one, the load is a small share.
- No other benchmark regressed beyond noise.

Correctness work: about 40 warm-mutate-reread semantic cases
plus internal tests that pin the registered depth (0/1/2/4
registered, 5 not; accessors, dictionary links and Proxy links
not registered; nil-shape links register and later miss when
they demote), a concurrent-Runtimes race test, and mutation
checks (dropping the link shape check or the dictionary-mode
check is caught). Test262 stays at PASS 39,243 / FAIL 0.

## Eleventh speedup pass, part 1: toPropertyKey fast path (Issue #36, PR-1)

`toPropertyKey` used to call `key.ToString()` unconditionally.
For the primitive types whose `ToString()` returns the receiver
unchanged (`valueInt`, `valueFloat`, `valueBool`, `valueNull`,
`valueUndefined`, `*valueBigInt`, `*Symbol`, `asciiString`,
`unicodeString`, `*importedString`), that call threw away the
already-boxed `Value` and re-converted the concrete value into
an interface, allocating a new box for every integer outside
Go's interface cache range (-256..1023). Profiling had put
51.4% of NSieve's allocations on this path. The function now
returns its argument unchanged for those types and falls back
to `ToString()` for everything else, including `*Object` (goes
through toPrimitive) and `*concatString` (whose `ToString()`
may return its left operand rather than itself, so it is
deliberately excluded). Semantics do not change: the result is
the same value as before, and the property accessors
(get/set/setOwn/getOwnProp/defineOwnProperty) already dispatch
on it by type — `valueInt` to the index path, `*Symbol` to the
symbol path, anything else through `.string()`. All call sites
were audited (VM instructions, `builtin_object.go`,
`builtin_reflect.go`, `groupBy`) and none relies on the result
being a different value than what `ToString()` returned before.

Measured against main (fedadee), `-benchmem -benchtime=5x`,
two rounds each (allocations are deterministic and identical
across rounds; wall clock on this shared VM is noisy):

- NSieve: 2,060,459 → 1,139,453 allocs/op (-44.7%),
  49,184,976 → 41,783,936 B/op (-15.0%). The remaining
  allocations are dominated by value creation (`intToValue`),
  which is a separate path.
- ArrayOps: 2,959,899 → 2,948,114 allocs/op (-0.4%). This
  suite's keys mostly hit other paths, so PR-1 barely moves
  it; the append guard (PR-2) is the part aimed at ArrayOps.

Correctness work: 11 semantic test groups in
`jswani/tests/topropertykey_test.go` (large indices beyond the
cache range, the 2^32-1 array-index boundary, 1.0 / -0 / 1.5
float keys, Symbol and BigInt keys, object keys via the old
fallback, Reflect / defineProperty / computed keys). Mutation
checks: removing the fast path restores NSieve allocations to
2,060,472 (caught by the allocation measurement; the semantic
tests pass either way, as they must if semantics are truly
unchanged), dropping `valueInt` alone also restores the full
baseline, and adding `*Object` to the fast path is caught by
the object-key test. Adding `*concatString` survived the
tests — the exclusion is kept anyway because its `ToString()`
is not an unconditional self-return and the cost of excluding
it is negligible. Test262 stays at PASS 39,243 / FAIL 0.

## Eleventh speedup pass, part 2: the append guard (Issue #36, PR-2)

`templatedObject.setForeignIdx` used to stringify the index
unconditionally (`name.string()` plus a string-map lookup),
defeating the fast path `baseObject.setForeignIdx` already had.
It now mirrors that fast path: when the object has no own
index-like properties it goes straight to `_setForeignIdx`
with a nil property. Template properties never reach
`propNames`, so `idxPropCount` cannot see them; a new
`objectTemplate.hasIdxProp` flag (set in `putStr`) covers
them, and `hasNoIdxProps()` combines both. The check is
recomputed on every call, so prototype mutation, accessors,
dictionary-mode demotion and `setPrototypeOf` need no
invalidation bookkeeping. Design: Issue #36 comment
(#issuecomment-7624504775). `sparseArrayObject` appends share
the same call and benefit without changes.

Measured against main (6bbf792), interleaved rounds,
`-benchmem -benchtime=5x` (allocations deterministic; wall
clock on this shared VM is noisy, medians of three rounds):

- NSieve: 1,139,453 → 930,345 allocs/op (-18.3%), time
  about -6%. In the re-profile, `templatedObject.setForeignStr`
  and `FormatInt` are gone from the hot list and
  `_setElemP` cumulative share fell from 24.5% to 15.7%;
  the remaining foreign-check cost is ~1.5%, so the
  chain-skipping variant was not added. `expand` (~9%)
  is now the largest single item inside `_setOwnIdx` and
  stays out of scope here.
- ArrayOps: 2,948,114 → 2,565,414 allocs/op (-13.0%),
  time about -10%.

Correctness work: 16 semantic tests in
`jswani/tests/append_guard_test.go` (string-key index
setters on Array.prototype / Object.prototype / an
intermediate prototype, read-only and getter-only prototype
properties, holes reading through, warmup-then-mutate,
Proxy and array and typed-array prototypes, frozen arrays,
sparse arrays, length shrinking, dictionary-mode prototypes,
a Program shared across Runtimes) plus internal tests that
pin `hasNoIdxProps()` itself. Mutation checks: forcing
`hasNoIdxProps()` to true, dropping the `hasIdxProp` check,
dropping `ensurePropOrder()`, and dropping
`materialiseProto()` are each caught by the tests; removing
the fast path entirely restores NSieve allocations to
1,139,464 (caught by measurement). Test262 stays at
PASS 39,243 / FAIL 0.

## Eleventh speedup pass, part 3: cheaper expand growth (Issue #36, PR-3)

`arrayObject.expand` now regrows through append (the
runtime's growslice) instead of `make`+`copy`. The old code
zeroed the whole new slice with `make([]Value, tl,
growCap(...))`, including the part that the following `copy`
immediately overwrote. Re-profiling on post-PR-2 main put
`expand` at 8.35% cum for NSieve (74% of that in the copy,
23% in makeslice) and 10.06% for ArrayOps. growslice copies
the old elements once and zeroes only the newly exposed
ones. Two accompanying changes: the sparse-migration check
moved ahead of the capacity branch (migration should depend
on the index and density, not on spare capacity — with
append growth rounding capacity up, leaving the check in
the realloc branch would have suppressed migrations that
used to happen), and the capacity branch boundary changed
from `<` to `<=` (no realloc when `targetLen == cap`).

Interleaved measurement against main (5acfa05,
`-benchmem -benchtime=20x`; B/op and allocs are
deterministic, while wall time on the shared VM is
dominated by ±2x noise and is indicative only):

- NSieve: B/op 40,149,492 → 24,493,468 (-39.0%), allocs
  930,335 → 930,208 (unchanged). Re-profiling shows
  `expand` cum halved, 8.35% → 4.18%. Median time over
  dedicated rounds was about -1.5% (within noise).
- ArrayOps: B/op 131,661,770 → 97,837,393 (-25.7%),
  allocs 2,565,374 → 2,565,192 (unchanged).
- Corroboration on a Mac (Apple Silicon, Go 1.27.3)
  reproduced the same B/op values as on the VM, and time
  improved consistently if modestly there: about -2.1%
  for NSieve and -1.2% for ArrayOps.

The allocated-bytes drop comes from the growth curve and
size-class rounding being handled by the runtime. Allocs
staying flat shows the win is not fewer reallocations but
removing the per-realloc waste (zeroing the whole slice
and then overwriting most of it).

Correctness: six semantic tests in
`jswani/tests/expand_growth_test.go` (bulk push, capacity
boundary with shrink-and-regrow, around the sparse
threshold, preset length, frozen arrays, jump growth) —
they also pass on the baseline, pinning that behaviour did
not change. An internal test,
`TestExpandInternalExactLength`, pins `len(values)` to
exactly targetLen. Mutation checks: disabling the sparse
check is caught by `TestSparseArraySwitch`, overshooting
the multi-element append length is caught by the internal
test, and reverting to make+copy is caught by measurement
(B/op returns to the old values). A Sol review finding
(the capacity branch could bypass the 32-bit overflow
panic) was addressed by moving that check ahead of the
capacity branch. Test262 stays at PASS 39,243 / FAIL 0.
This completes PR-1 through PR-3 for Issue #36.
## Twelfth speedup pass: numeric instruction fusion (Issue #52, stage 1)

[Japanese version](benchmarks-ja.md)

Stage 1 of the instruction-fusion work: instead of changing the
dispatch mechanism (the ninth pass showed that does not pay off in
Go), the number of executed instructions is reduced. A peephole
pass (`Program.fuseNumericOps`, run after `finaliseVarAlloc`)
rewrites the `loadNumSlot` / `_n*` / `storeNumSlot` sequences the
numeric expression compiler emits into single 3-address
instructions (`_nOp3`, `_nCmp3`) that read operands directly from
numeric slots and optionally store the result back to a slot. The
fused instruction replaces the first instruction of the sequence
and skips the rest via a skip count, so no pc positions move and
jump targets / srcMap stay valid; the patterns only match the
exact sequences emitted inside numeric trees, whose interior
positions are never branch targets. Semantics are shared with the
unfused instructions by extracting the computation cores
(`numericBinaryVals`, `numericCmpVals`, `numericNegVal`,
`numericPlusVal`): evaluation and conversion order, valueOf side
effects (both slot operands are fetched before any conversion),
-0, NaN, BigInt errors, the epoch check on slot reads
(`numSlot`/`setNumSlot` are used unchanged) and the assignment
value push all behave exactly as before. Fused forms: slot+slot,
tmp+slot and tmp+tmp binary ops, unary neg/plus, comparisons with
a slot right operand, each with an optional fused store. Not
fused: left-slot + right-subtree (the loads are not adjacent),
stack/stash numeric forms, and plain var-to-var copies.

Instruction counts (opcount build tag, deterministic; one run of
each program, before -> after):

- Mandelbrot: 10,517,918 -> 6,845,738 instructions (-34.9%).
  `_nOp3` executed 1,963,816 times and `_nCmp3` 244,052 times;
  loadNumSlot 3,663,380 -> 489,404 (-86.6%), storeNumSlot
  986,308 -> 488,104 (-50.5%). The remaining storeNumSlot traffic
  is mostly plain var-to-var copies (`zr = tr`), which are not
  operator sequences.
- PartialSums: 3,714,478 -> 2,889,124 (-22.2%).
- NBody: 8,512,407 -> 7,662,180 (-10.0%).
- SpectralNorm: 20,485,876 -> 20,085,676 (-2.0%).
- FannkuchRedux: 24,876,923 -> 24,836,603 (-0.2%; its cost is
  element access and stack loads, which are stage 2 of #52).

Wall-clock (interleaved A/B runs of base 6bbf792 vs this change,
`-benchmem -benchtime 3x/5x`, on the shared VM whose load swings
wall-clock by 2-3x between batches): Mandelbrot improved by
roughly 20-26% in the least contended batches, PartialSums by
roughly 11-44% depending on the batch; the other three were
within noise to moderately better. Allocations are unchanged
everywhere (fusion removes value copies between slots, which
never allocated): e.g. Mandelbrot stays at 2,610 allocs/op and
FannkuchRedux at 57,015 allocs/op.

Correctness: `jswani/tests/numeric_fusion_test.go` adds semantic
tests for every fused pattern and the edge cases above (including
valueOf mutating a not-yet-converted local, throwing valueOf,
ternary/switch/try-catch control flow around fused sequences);
the same suite also passes with the pass disabled, which pins
the equivalence. `jswani/tests/numeric_fusion_opcount_test.go`
(build tag `jswani_opcount`) proves the fused instructions
actually execute (_nOp3 8,040 / _nCmp3 1,020 on a
Mandelbrot-shaped script) and fails when the pass is disabled —
the #34 lesson. Mutation testing: 5/5 mutants killed (swapped
binary operands in _nOp3, disabled fused store, removed _nCmp3
skip, dropped store push in the peephole, bypassed slot epoch
check). Codex Sol review raised one Critical (pc advance in
_nOp3) that was verified to be a false positive — `setFusedTmp`,
which _nOp3 calls on every path, already advances pc by 1, so
the total advance is 1 + skip — and two Medium notes (branch
targets into skipped positions, error-pc/profiler observability)
that are documented invariants of the design above. Test262
stays at PASS 39,243 / FAIL 0.

## Thirteenth speedup pass: function-call overhead (Issue #35)

[Japanese version](benchmarks-ja.md)

Profiling before the change (recorded on Issue #35):
Recursive makes 385,894 calls per run, and the call entry/exit
(call + vmCall + pushCtx + _ret + popCtx) accounts for roughly
30% of its CPU; allocations are only 148/op, so the target is
fixed cost, not allocation. BinaryTrees makes 271,718 ordinary
calls plus 135,854 `new` expressions, and those went through
the Go-side Construct -> __call path (argument restacking, a
try frame, a sentinel frame and a nested runTryInner loop)
instead of staying inside the VM.

Two changes:

1. **A VM-internal construct path for plain functions**
   (`_newCall` / `_newFixup`). When the callee of a `new`
   expression is a plain function (an exact `*funcObject` type
   assertion), the instance is created exactly as construct()
   does and the stack is arranged as [callee, this, args...],
   entering the body through a vmCall-shaped entry. The rule
   "a non-Object return value yields the instance" is applied
   by `_newFixup` in the caller right after _ret, reading the
   `this` slot (which no enterFunc variant ever overwrites).
   Classes, generators, async functions, methods, native
   functions, bound functions, proxies and variadic `new` keep
   the existing path.
2. **A slim pushCtx.** For plain functions whose Program
   provably never touches the numeric slot state (fusedTmp /
   slotGen) — `Program.noNumSlots`: numTmpDepth == 0 and a
   non-dynamic scope — pushCtx skips the slice swap, pool
   handling and slot-epoch allocation (`pushCtxSlim`), and
   popCtx skips the pool blocks for slim frames. saveCtx /
   restoreCtx are unchanged, so exception unwinding and epoch
   monotonicity are preserved.

Proof the paths are taken (opcount call-path counters,
deterministic): BinaryTrees newFast = 135,854 (every `new`
takes the fast path), ctxSlim = 271,709; Recursive ctxSlim =
385,891 (nearly every call). Constructors with numeric bodies
and itemCheck (which uses numeric mode) correctly stay off
the slim path.

Wall clock (alternating runs against base b2dd4a2, medians;
shared VM, so indicative): BinaryTrees about -9 to -12%,
allocs 679,456 -> 543,601 (-20.0%, exactly one allocation per
construction — the extra allocation of the __call route).
Recursive about -3% (same direction in all three rounds but
small; a call micro-benchmark also shows only about -2 to
-4%, i.e. the ctx swap is only part of the per-call fixed
cost). A constructor micro-benchmark improves about -15 to
-24%. The all-16 totals from `just bench` are recorded on
Issue #5.

Correctness: `jswani/tests/call_fastpath_test.go` adds 32
semantic tests (return-value Object override, prototype
replacement and non-object fallback, new.target including
through a nested arrow function, throwing constructors and
stack traces, arguments, class / generator / async / native /
bound constructors, numeric<->plain mutual, sibling and
recursive calls, exceptions across slim frames, and stack
overflow under SetMaxCallStackSize). Mutation testing killed
4 of 5 mutants (dropping _newFixup's Object check, dropping
the newTarget assignment, disabling slim — caught by the
counters — and removing pushCtxSlim's overflow check —
caught by test timeout). The surviving mutant (dropping the
isDynamic condition from noNumSlots) was analysed: dynamic
-scope code never emits slot instructions (its own fused use
raises fusedDepthMax and disables slim), and eval'd code is
itself compiled as dynamic, so the guarded path appears
unreachable; the condition stays as defence in depth. Codex
Sol review raised no correctness findings. Test262 stays at
PASS 39,243 / FAIL 0.

## Value-representation migration, stage 2 (Issue #37): replacing == and the nil sentinel

Stage 2 of the #37 migration replaced, in three PRs (2a PR #60,
2b1 PR #61, 2b2 this PR), every comparison of a Value against a
sentinel constant or nil in non-test code with the stage-1
predicates (isUndefinedValue, isNullValue, isFloatZeroValue,
isEmptyValue, identical, and SameAs where the spec requires
SameValue). Counts from a type-aware (go/types) audit: sentinel
comparisons 176 -> 0 outside the predicate bodies, and Value nil
comparisons 333 -> 0 outside value_kind.go (the predicate
implementations).

The predicates' bodies are the current == semantics, so this
stage changes no observable behavior. Its purpose is that stage 6
can make Value incomparable and let the compiler find any
leftovers. `repr_guard_test.go` is the ratchet: mixed
sentinel+nil lines are now capped at 0, and total nil
comparisons are capped at 1350.

Two semantics traps were found and pinned by new safety-net
tests in `jswani/tests/value_semantics_test.go`:

- `== _negativeZero` is an IEEE check that catches both signs of
  float zero (an unnormalized valueFloat(+0) is produced by
  _inc/_dec and parseFloat), so the replacement is the new
  isFloatZeroValue, not the bit-exact isNegZeroValue.
- SpeciesConstructor's undefined-constructor fallback (both
  variants) was not covered by any existing test.

Deliberate non-replacements:

- valueInt.SameAs keeps its direct comparison. It is the leaf
  SameValue definition, and routing it through identical() cost
  +2.0M allocs/op in ArrayOps (measured).
- The two yieldEmpty pointer comparisons also stay: yieldMarker
  embeds valueNull, so a kind-based identical would equate any
  null with it.

`modules_namespace.go` now uses SameAs (SameValue) for descriptor
values, as its spec algorithm requires; the old interface
comparison could panic on unicodeString values.

Results (`just bench`, 16 programs, totals; baseline = main
5a6087c before stage 2):

- jswani allocs/op: 14,390,488 at baseline, and 14,390,443 (2a) /
  14,390,467 (2b1) / 14,390,498 (2b2) after each PR — no change.
- Wall-clock totals moved within shared-VM noise each time (the
  goja time ratio was x1.24-x1.29 across the four runs).
- Test262 stayed at PASS 39,243 / FAIL 0 throughout.
- Mutation testing: 8 mutants across the three PRs, all killed
  (two initially survived and are now covered by the new
  safety-net tests above).
- Codex Sol reviewed all three diffs: one Medium (the
  modules_namespace SameValue point, addressed in 2a), otherwise
  no findings.

## Value representation stage 3a1: builtin layer, part 1 (issue #37)

Stage 3 replaces type switches and type assertions on `Value` with
the stage-1 abstraction API (`kindOf`, `asObject`, `asInt`,
`asFloat`, `asString`, `asProp`, and the new `asBigInt`, `asSymbol`,
`asBool`). The split is by layer; this PR covers
`builtin_object.go`, `builtin_array.go`, `builtin_json.go`,
`builtin_iterator.go` and `builtin_string.go`: 89 audited sites
(go/types audit over the non-test sources), all replaced. A new
ratchet in `repr_guard_test.go` caps the total number of
representation-type assertion spellings in the non-test sources
(613 before stage 3; 535 after this PR, including the residual
below).

One deliberate residual: the final dispatch switch of JSON
stringify in `builtin_json.go` keeps its type-switch form. The
`kindOf` + `asString` form measured +75,009 allocs/op on the JSON
benchmark (2,202,184 -> 2,277,185, bisected to that switch alone):
`asString` returns a `String` interface value through a
non-inlined function boundary, which boxes every string value,
while the type switch keeps it stack-local. Revisit at stage 6,
when `String` becomes a struct.

Known intentional difference (stage-1 design, pinned by
`TestValueKindAccessors`): `asString` reports `ok=false` for a
typed-nil `*concatString` / `*importedString`, where `.(String)`
reported true. Such values are not producible (the string
constructors never create them), and at every replaced site the
old behaviour for one was a nil-receiver panic. Codex Sol's review
flagged exactly this class at seven sites (Medium/Low) and found
no other semantic differences; the class is accepted for the
reason above.

Results (`just bench`, 16 programs, totals; baseline = main
e96909d):

- jswani allocs/op: 14,390,466 at baseline, 14,390,477 after this
  PR (the +11 is per-benchmark noise of a few allocs; the JSON
  regression above was found and reverted during this PR).
- Wall-clock totals are shared-VM noise (goja time ratio x1.25 in
  this run; x1.31 for the baseline run).
- Test262: PASS 39,243 / FAIL 0.
- Mutation testing: 3 mutants, all killed (the JSON BigInt
  toJSON case and the Object.prototype.toString null/undefined
  swap are killed by Test262; the asString concat case by unit
  tests).

## Value representation stage 3a2: builtin layer, part 2 (issue #37)

The remaining `builtin_*.go` files (typedarrays, bigint, symbol,
regexp, number, function, date, proxy, math, boolean, error,
promise, weakmap, set, asyncgenerator): 81 audited sites, 79
replaced. The assertion-spelling ratchet drops from 535 to 449.

Two deliberate residuals, both single-form assertions that are
the check itself:

- `bigintproto_toString`: `thisBigIntValue` can return a
  non-BigInt from an `objectGoReflect` valueOf, and the assertion
  panic is the current failure behaviour.
- `regexpproto_stdMatcherAll`: `call.This` is not guaranteed to
  be an `*Object` (toObject boxes primitives), and the assertion
  panic is the current failure behaviour. Replacing either needs
  a semantics decision, not a mechanical rewrite; both sites
  carry a comment.

One rewrite worth noting: `functionproto_bind`'s length handling
compared a `valueFloat` against the `_positiveInf` /
`_negativeInf` / `_negativeZero` sentinels inside a type switch.
It now compares the `float64` from `asFloat` against
`math.Inf(+-1)` and `0`. This is equivalent: Go float equality
makes `case 0` match both signs of zero, exactly as the IEEE
comparison against `_negativeZero` did. Codex Sol confirmed the
equivalence in review and reported no findings for this PR.

Results (`just bench`, 16 programs, totals; baseline = after
stage 3a1):

- jswani allocs/op: 14,390,477 -> 14,390,509 (+32, noise; no
  benchmark moved by more than 50).
- Wall-clock goja ratio x1.28 in this run (shared-VM noise).
- Test262: PASS 39,243 / FAIL 0.
- Mutation testing: 3 mutants, all killed by the full suite
  (BigInt Equals int case, Symbol.keyFor ok inversion, Date
  primitive-to-time int off-by-one).

## Value representation stage 3b: object layer (issue #37)

The object layer (`object.go`, `object_args.go`,
`object_template.go`, `object_goreflect.go`, `array.go`,
`array_sparse.go`, `proxy.go`, `func.go`, `typedarrays.go`,
`asyncgen.go`, and the Value-facing helpers in
`string_ascii.go` / `string_unicode.go` / `string_imported.go`):
110 audited sites, 107 replaced. The assertion-spelling ratchet
drops from 449 to 344.

Two representation distinctions cannot be made with `kindOf`,
so they became accessors whose bodies are the original
assertions, centralised in `value_kind.go`:

- `asMappedProperty`: `mappedProperty` embeds `valueProperty`,
  so its kind is kindProperty either way.
- `asYieldMarker`: `yieldMarker` embeds `valueNull`, so its
  kind is kindNull either way (the same reason stage 2 kept the
  yieldEmpty pointer comparisons).

Three deliberate residuals: the `StrictEquals` switches in the
three string implementation files are the string types' own
representation dispatch; their cases use concrete internals (an
importedString's unscanned raw string, a concatString's
flatten) that the stage-1 accessors do not expose. They belong
to the representation implementation itself, like `value.go`,
and carry a comment.

Mutation testing found a real coverage gap: narrowing
`toUint8Exact`'s range from <= 255 to < 255 survived the whole
suite including Test262. The new
`jswani/tests/stage3_safety_test.go` pins the exact-conversion
boundaries for all six integer TypedArray kinds through
indexOf/includes, and the mutant is now killed. The other two
mutants (Object.get int routing, asMappedProperty) were killed
by the existing suite. Codex Sol reported no findings.

Results (`just bench`, 16 programs, totals; baseline = after
stage 3a2):

- jswani allocs/op: 14,390,509 -> 14,390,472 (-37, noise; the
  proxy asString site did not regress ObjectAccess).
- Wall-clock goja ratio x1.26 in this run (shared-VM noise).
- Test262: PASS 39,243 / FAIL 0.

## Value representation stage 3c: runtime layer and value.go (issue #37)

The last stage-3 layer: `runtime.go`, `value.go`, `compiler.go`,
`compiler_expr.go` and `modules_namespace.go` — all 82 audited
sites replaced, no residuals in this layer. The
assertion-spelling ratchet drops from 344 to 262. What remains
of the 613 pre-stage-3 spellings is: vm.go / vm_numeric.go (133,
stage 5), the accessors' own bodies in value_kind.go (36), type
switches on non-Value operands (compiler AST switches, object
`self` switches), and the documented residuals of stages
3a1-3b.

One real trap, found by Codex Sol and fixed in this PR:
`toPropertyKey` was rewritten to a `kindOf` switch, but
`*yieldMarker` embeds `valueNull`, so it reports kindNull even
though the original type switch did not list it and sent it
through `ToString()`. The kindNull case now re-checks with
`isNullValue` (an exact dynamic-type comparison), restoring
exact equivalence; `TestToPropertyKeyYieldMarker` pins it. The
same review claimed the same problem for
`valueNull.SameAs`/`Equals` and `checkObjectCoercible`; those
were verified not to apply, because
`isNullValue`/`isUndefinedValue` are interface `==` comparisons
against the sentinels and already reject `*yieldMarker`
(empirically confirmed, and pinned by the same test).

Mutation testing: 3 mutants. The valueInt.Equals float
inversion was killed by the full suite. Adding kindConcat to
toPropertyKey's self-returning set turned out to be an
equivalent mutant, not a coverage gap (a concatString's
ToString() returns itself, so both forms return the same
value). Dropping kindFloat from the exported `IsNumber` helper
survived everything — it has no in-repo callers, being public
API for embedders — so `TestPublicValuePredicates` now pins
`IsNumber` / `IsString` / `IsBigInt` directly, and the mutant
is killed.

Results (`just bench`, 16 programs, totals; baseline = after
stage 3b):

- jswani allocs/op: 14,390,472 -> 14,390,466 (-6, noise; no
  benchmark moved by more than 50).
- Wall-clock goja ratio x1.30 in this run (shared-VM noise).
- Test262: PASS 39,243 / FAIL 0.
- Codex Sol: the yieldMarker finding above (addressed); the
  two refuted claims are recorded here and in the test comment.

## Value representation stage 4a: implicit conversions, builtin layer part 1 (issue #37)

Stage 4 makes implicit conversions to `Value` explicit with the
stage-1 constructors (`valInt` / `valFloat` / `valBool` / `valStr` /
`valObj` / `valSym` / `valBig` / `valProp`). The work list comes
from a type-aware (go/types) audit over the non-test sources of
package jswani: an expression whose static type is a concrete
representation type (or the `String` interface) and which flows
into a `Value`-typed slot (assignment, return, call argument,
variadic argument, `append`, composite literal element, struct
field). The audit found 1,427 such sites in total; vm.go /
vm_numeric.go (127) belong to stage 5, the constructors' own
bodies in value_kind.go (5) and the sentinel definitions and
self-returning `ToString` methods in value.go (4) stay as
representation-implementation bodies, leaving 1,291 sites for
stage 4. A further 515 sites pass an untyped `nil` into a
`Value` slot; `nil` is the canonical empty-Value literal until
the struct switch (stage 6 turns it into the zero value), has no
stage-1 constructor, and is recorded as a stage-6 hand-over.

This PR covers the first builtin slice (489 audited sites in
builtin_string/array/typedarrays/regexp/json/number/math/
boolean/bigint/date/error; 472 unique expressions — some sites
are one expression recorded in two contexts). The replacements
were applied by a deterministic AST rewriter driven by the
audit's byte offsets and verified by re-running the audit: the
eleven files now report zero remaining sites. Note that
`valInt` / `valFloat` / `valBool` take the plain Go types, so
expressions already typed `valueInt` / `valueFloat` / `valueBool`
are wrapped as `valInt(int64(x))` and analogues.

Mutation testing: 4 mutants at wrapped sites (array length +1,
string empty -> undefined, JSON holder -> nil object, typed-array
reduce index +1). The first was killed by the unit tests, the
other three by Test262; no safety-net additions were needed.

Results (`just bench`, 16 programs, totals; baseline = after
stage 3c):

- jswani allocs/op: 14,390,473 -> 14,360,555 (-29,918; no
  benchmark increased — the repeated ~-767 step across string
  and array benchmarks is a shared setup path, not per-site
  noise in the other direction).
- Wall-clock goja ratio x1.36 in this run (shared-VM noise;
  allocs are the reliable signal for this stage).
- Test262: PASS 39,243 / FAIL 0.
- Codex Sol review: no findings in any category (false-positive
  flows, evaluation order / nil semantics, double conversions,
  composite-literal / variadic / map-key identity).
- Implementation note: the Claude Code Sonnet session limit was
  hit before work started, so per the standing fallback the
  generation side switched to Codex Terra for review support
  and the mechanical application was done by the deterministic
  rewriter under supervisor verification (audit re-run, build,
  full suite, Test262, benchmarks).

## Value representation stage 4b: implicit conversions, builtin layer part 2 and modules (issue #37)

The second stage-4 slice: 383 audited sites (381 unique
expressions) in builtin_promise/iterator/global/set/map/object/
function/reflect/symbol/weakmap/weakset/proxy/asyncgenerator
and modules/modules_namespace, replaced with the stage-1
constructors by the same audit-driven deterministic rewriter
and verified by re-running the audit (zero remaining sites in
these fifteen files; 423 sites remain for stage 4c, including
the 4 pinned representation bodies in value.go).

Mutation testing: 4 mutants at wrapped sites (promise result ->
undefined, Object prototype -> null, iterator `This` -> nil
object, the global `Object` property -> the `Function` object);
all four were killed by the unit tests alone.

Results (`just bench`, 16 programs, totals; baseline = after
stage 4a):

- jswani allocs/op: 14,360,555 -> 14,360,575 (+20 in total; no
  benchmark moved by more than 8 — noise, no systematic
  worsening).
- Wall-clock goja ratio x1.26 in this run (shared-VM noise).
- Test262: PASS 39,243 / FAIL 0.
- Codex Sol review: no findings; it explicitly confirmed that
  `valObj(nil)` keeps the typed-nil interface behavior of the
  previous implicit conversion, and that the numeric double
  conversions preserve signed zero and NaN payloads.

## Value representation stage 4c: implicit conversions, object and runtime layer (issue #37)

The last stage-4 slice: 423 audited sites in the object/runtime
layer (object*.go, array*.go, proxy.go, runtime.go, value.go,
func.go, string*.go, regexp.go, typedarrays.go, asyncgen.go,
destruct.go, compiler*.go), of which 392 were replaced and 31
left as the residuals below. Two trap families were
found and deliberately left implicit, as representation
bodies/pass-throughs for stage 6:

- value.go (24 sites): the sentinel variable definitions
  (wrapping them is an initialization cycle — the constructors
  refer back to the sentinels), the self-returning method
  bodies of valueInt/valueFloat/valueBool (ToString / ToNumber /
  ToObject / Equals — wrapping the receiver with the normalizing
  valInt/valFloat would change the dynamic type of a possibly
  unnormalized representation value), and the intCache `init()`
  loop (intToValue reads the cache being filled, so wrapping it
  would fill the cache with nils).
- object_gomap_reflect.go (7 sites, Codex Sol finding,
  empirically confirmed): getIdx/getOwnPropIdx/setOwnIdx pass
  their `valueInt` parameter to `_get`/`toKey` raw. valInt
  normalizes an out-of-range valueInt into a valueFloat, which
  rounds keys above 2^53 (2^53+1 becomes 2^53) and changes which
  Go map entry a lookup hits. The new
  `TestStage4GoMapReflectHugeValueIntKey` pins the raw
  pass-through: it passes on the residual form and fails on the
  wrapped form.

With this PR the stage-4 audit is exhausted: of the 1,427
audited concrete-type -> Value sites, 1,264 were replaced
(489 + 383 + 392 across 4a/4b/4c), and the remaining 163 are
vm.go / vm_numeric.go (127, stage 5), the constructors' own
bodies in value_kind.go (5), and the documented representation
residuals in value.go (24) and object_gomap_reflect.go (7).
The 515 nil -> Value sites remain a stage-6 hand-over, as
recorded in the stage-4a entry.

Mutation testing: 4 mutants at wrapped sites (object get ->
undefined, Proxy.toValue -> null, imported-string conversion ->
empty string, array iterator index +1); three were killed by
the unit tests and the fourth by Test262. Two first attempts
were invalid mutants (did not compile) and were replaced.

Results (`just bench`, 16 programs, totals; baseline = after
stage 4b):

- jswani allocs/op: 14,360,575 -> 14,360,581 (+6 in total; no
  benchmark moved by more than 10 — noise). Against the
  pre-stage-4 baseline the stage total is 14,390,473 ->
  14,360,581 (-29,892).
- Wall-clock goja ratio x1.24 in this run (shared-VM noise).
- Test262: PASS 39,243 / FAIL 0.
- Codex Sol review: one Medium finding (the gomap_reflect
  pass-through above; addressed by leaving the sites implicit
  and pinning them with a test), no other findings.

## Value representation stage 5a: type switches/assertions in the VM hot path (issue #37)

Stage 5 moves to vm.go / vm_numeric.go, which stages 3 and 4 left
behind: 133 audited type-switch/assertion sites (vm.go 128,
vm_numeric.go 5). 125 were replaced with the stage-1 accessors
(asObject / asInt / asFloat / asProp / asBigInt), kindOf switches
(toNumeric, _typeof, isIntOrFloat) and predicates (isEmptyValue /
isNullishValue). The representation-assertion ratchet in
repr_guard_test.go drops 262 -> 144.

Implementation note: Claude Code Sonnet was at its session limit,
so the supervisor applied the change with a deterministic AST
rewrite tool (comma-ok assertions only; semantics-identical) plus
hand rewrites of the 37 type switches, verifying with a re-audit,
the build, the full test suite and Test262 — the fallback route
recorded in stage 4.

Left in place, with reasons (8 spelling sites in vm.go):
- toCallee's switch: kindOf cannot distinguish memberUnresolved
  from valueUnresolved (both are kindUnresolved) and there is no
  asUnresolved accessor. The joptc/joptdelc/joptdelcP/_typeof
  rewrites keep an exact memberUnresolved assertion for the same
  reason.
- Two `o.self.(type)` switches: objectImpl switches, not Value.
- concatStrings (switch + 3 assertions): extracting the concrete
  string representations (*importedString / *concatString) has no
  stage-1 accessor.
- exceptionFromValue's switch: the operand is interface{}, not
  Value.
- _pushArrayItem / _pushArraySpread: the panicking assertion is
  itself the compiler-invariant check (Codex Sol, Low).

Two traps were found and reverted during measurement:
- asString flattens *concatString and re-wraps unicodeString, so
  the string operands of addValues, cmp and callEval keep their raw
  .(String) assertions (StringConcat +111k and Sorting +4k
  allocs/op with asString; back to baseline after the revert).
  Stage 6 needs a raw-String accessor for these sites.
- In cmp, identical() now receives the still-boxed px/py instead
  of the unboxed float, which would have re-boxed on every call.

Mutation testing: 6 mutants at rewritten sites; 5 killed by the
unit tests. The 6th (dropping the negation in negValue's int
branch) survived both the unit tests and Test262, so a direct
safety-net test (TestStage5NegValueSafetyNet) was added and now
kills it.

Results (`just bench`, 16 programs, totals; baseline = stage 4
complete, main 9d9f693):

- jswani allocs/op: 14,360,602 -> 14,360,571 (-31 in total; the
  five hot-path benchmarks Mandelbrot / FannkuchRedux / NBody /
  SpectralNorm / Recursive are exactly unchanged).
- Wall-clock goja ratio x1.33 in this run (shared-VM noise).
- Test262: PASS 39,243 / FAIL 0.
- Codex Sol review: one Low finding (the _pushArrayItem panic
  type above; addressed by keeping the assertion), no other
  findings.

## Value representation stage 5b: implicit conversions in the VM hot path (issue #37)

The second half of stage 5: implicit concrete-type -> Value
conversions in vm.go / vm_numeric.go. Of the 125 audited sites
(vm.go 120, vm_numeric.go 5; the count dropped by 2 from the
stage-4 audit because stage 5a rewrote the cmp() identical()
call sites), 110 were wrapped with the identity constructors
(valObj 63, valStr 23, valBig 21, valProp 2, valSym 1) using the
same audit-driven deterministic rewrite as stage 4. The stage-5
audit is now exhausted for both files.

Left in place, with reasons (15 sites):
- The constructors' own bodies: intToValue / floatToValue returns
  (3 sites). valInt is intToValue and valFloat is floatToValue,
  so wrapping would recurse or duplicate the normalization.
- Raw representation producers (6 sites): _neg / negValue /
  _inc / _dec deliberately produce unnormalized valueInt /
  valueFloat results (e.g. valueFloat(6.0) after incrementing a
  float 5.0, a -0 or a non-canonical NaN from negation).
  valInt / valFloat would normalize (int conversion, -0 and NaN
  canonicalization) and change the dynamic type and identity of
  the produced value.
- No stage-1 constructor exists (6 sites): valueUnresolved
  composite literals (2), *yieldMarker (3), *mappedProperty (1).
  Stage 6, which rewrites the representation types themselves,
  is expected to absorb these together with the stage-4
  residuals in value.go / object_gomap_reflect.go. The nil ->
  Value sites (515) also remain stage-6 handover.

Mutation testing: 3 mutants at wrapped sites (a valBig return
replaced by undefined, a valObj wrap of the global object
replaced by nil, a valStr wrap in _typeof swapped to another
string); all three were killed by the unit tests.

Results (`just bench`, 16 programs, totals; baseline = after
stage 5a):

- jswani allocs/op: 14,360,571 -> 14,360,583 (+12 in total; per-
  benchmark moves are at most 16 in either direction — noise.
  The five hot-path benchmarks are exactly unchanged).
- Wall-clock goja ratio x1.24 in this run (shared-VM noise).
- Test262: PASS 39,243 / FAIL 0.
- Codex Sol review: no findings.

Stage 5 is complete with this PR. Remaining for issue #37:
stage 6 (the representation flip itself) needs the user's
decisions D1 (accepting the public-API breakage) and D2
(2-E 16-byte layout vs the 2-C 24-byte fallback), and stage 7
(cleanups).

## Issue #37 stage 6: the representation flip (2-E)

`Value` changed from an interface to the 16-byte tagged struct
(design: docs/value-representation.md). Baseline is the tree
after stage 5 (main d35d5cd), measured with `just bench` on the
same machine; goja ratios use the goja numbers of the same run.

| Benchmark | ms/op before | ms/op after | allocs/op before | allocs/op after |
|---|---:|---:|---:|---:|
| ArrayOps | 370.80 | 334.13 | 2,546,902 | 472,899 |
| BinaryTrees | 145.12 | 130.63 | 543,606 | 543,523 |
| FannkuchRedux | 301.01 | 278.50 | 57,005 | 59 |
| JSON | 230.63 | 199.36 | 2,201,367 | 1,483,564 |
| Mandelbrot | 85.38 | 83.22 | 2,605 | 19 |
| NBody | 139.81 | 103.81 | 854,193 | 115 |
| NSieve | 221.09 | 147.93 | 930,224 | 240 |
| ObjectAccess | 125.38 | 123.53 | 653,269 | 315,897 |
| PartialSums | 68.49 | 55.12 | 363,984 | 66 |
| Recursive | 67.26 | 64.11 | 144 | 43 |
| Sorting | 144.00 | 127.15 | 677,617 | 171,704 |
| SpectralNorm | 224.27 | 224.19 | 404,273 | 301 |
| StringConcat | 228.74 | 181.09 | 1,761,523 | 209,635 |
| StringLarge | 98.58 | 70.63 | 917,997 | 72,270 |
| StringOps | 158.78 | 126.12 | 1,599,223 | 96,432 |
| StringRegexp | 152.01 | 124.81 | 846,669 | 477,440 |
| **total** | **2761.35** | **2374.33** | **14,360,601** | **3,844,207** |

- Total wall time -14.0%; total allocations -73.2%
  (bytes/op 458,462,118 -> 344,841,434, -24.8%). The numeric
  benchmarks (FannkuchRedux, Mandelbrot, NBody, NSieve,
  PartialSums, SpectralNorm) drop to near-zero allocations:
  number values no longer box into interface words.
- Same-run goja totals: 3744.89 -> 3383.21 ms/op, so the
  total goja ratio moves x1.36 -> x1.42 (goja's own numbers
  vary between runs; jswani's total is the -14.0% above).
- No benchmark regressed in time or allocations.
- Test262: PASS 39,243 / FAIL 0. Full suite, `-race`
  (checkptr) and `-tags jswani_reprcheck` pass.
- Mutation testing: 8 representation-layer mutants, all killed.

## Issue #37 stage 7: cleanup (fusedTmpVal removal, migration guide, guard final form)

Stage 7 is cleanup only: `fusedTmpVal` (the 32-byte
`{float64, Value, bool}` tag used by the numeric fused instructions)
is gone; fusedTmp / numeric slots now hold plain `Value`s, with
numeric values kept in raw float form via `valFloatRaw` /
`numericTmp` and normalized by `tmpValue` exactly where the old
`.value()` was applied. Slots halve in size (32 -> 16 bytes). The
change also finalises the repr guard (see
docs/value-representation.md §11) and adds the consumer migration
guide (docs/value-migration.md). Baseline is the stage-6 tree
(main ff3b93e), measured with `just bench` on the same machine.

| Benchmark | ms/op before | ms/op after | allocs/op before | allocs/op after |
|---|---:|---:|---:|---:|
| ArrayOps | 334.13 | 307.71 | 472,899 | 472,965 |
| BinaryTrees | 130.63 | 135.10 | 543,523 | 543,536 |
| FannkuchRedux | 278.50 | 287.63 | 59 | 65 |
| JSON | 199.36 | 214.87 | 1,483,564 | 1,483,592 |
| Mandelbrot | 83.22 | 83.48 | 19 | 20 |
| NBody | 103.81 | 102.10 | 115 | 123 |
| NSieve | 147.93 | 146.62 | 240 | 249 |
| ObjectAccess | 123.53 | 126.72 | 315,897 | 315,955 |
| PartialSums | 55.12 | 54.79 | 66 | 66 |
| Recursive | 64.11 | 63.57 | 43 | 43 |
| Sorting | 127.15 | 157.33 | 171,704 | 171,715 |
| SpectralNorm | 224.19 | 209.20 | 301 | 315 |
| StringConcat | 181.09 | 201.90 | 209,635 | 209,655 |
| StringLarge | 70.63 | 72.96 | 72,270 | 72,285 |
| StringOps | 126.12 | 117.60 | 96,432 | 96,610 |
| StringRegexp | 124.81 | 126.51 | 477,440 | 477,472 |
| **total** | **2374.33** | **2408.07** | **3,844,207** | **3,844,215** |

- Total allocations are unchanged (+8 on 3.84M, run-to-run jitter).
  Total time moved +1.4% while goja's own total moved +6.2%
  between the same two runs (3383.21 -> 3591.89 ms/op), so the
  total goja ratio improves x1.42 -> x1.49; the per-benchmark time
  deltas are shared-VM noise. A back-to-back A/B of Sorting
  (the largest single delta) showed run variance larger than the
  delta itself, and a targeted back-to-back run of the numeric
  benchmarks showed the fusedTmp users flat to better
  (Mandelbrot 95.3 -> 80.3 ms, NBody 105.7 -> 98.6 ms,
  SpectralNorm 206.0 -> 195.8 ms, PartialSums 54.9 -> 54.2 ms at
  benchtime 3x). No benchmark regressed beyond noise.
- Test262: PASS 39,243 / FAIL 0 (counted). Full suite, `-race`
  (checkptr) and `-tags jswani_reprcheck` pass.
- Mutation testing: 5 mutants in the changed code, all killed.
  One (the `_mulToTmp` float product) initially survived the
  short suite; a safety-net test
  (`jswani/tests/stage7_safety_test.go`) now pins it.
- Codex Sol review: no correctness issues.

## Fourteenth speedup pass: element-access load fusion (Issue #5 candidate 1, Issue #52 stage 2)

[Japanese version](benchmarks-ja.md)

When both the receiver and the index of a bracket access are plain
local-variable references, the compiler now fuses the access into a
single instruction: `getElemLocal` for reads (`loadStack`/`loadStackLex`
+ `loadStack`/`loadStackLex` + `_getElem` become one instruction) and
`setElemLocal` for writes. Both operands are access points of their
bindings and are rewritten by `finaliseVarAlloc` into a `localSlotRef`
(stack / lex / stack1 / stash kinds), so captured variables, arguments
and TDZ checks behave exactly as the corresponding load instructions
(a fused access also makes its bindings ineligible for numeric slots,
which a `localSlotRef` cannot address).

The fused instructions and the generic `_setElem`/`_setElemP`/
`_setElemStrict`/`_setElemStrictP` share a dense-array fast path
(`plainArrayElem`): an in-range integer index whose slot holds a plain
data value (not a hole, not a `valueProperty`) is read/written directly
in `arrayObject.values`. Accessor, non-writable and frozen elements are
stored as `valueProperty` and are excluded, as are holes (prototype
lookup must still happen); anything else falls back to the exact
generic code path (`baseObject`/`ToObject` + `toPropertyKey` +
`get`/`setOwn`), preserving prototype traversal, accessor calls,
receiver handling and exception behaviour.

Write fusion is deliberately narrower than read fusion: `setElemLocal`
is only emitted when the assigned value is a literal or a plain
identifier load. Any other value expression (bracket/dot reads, binary
operators, calls, assignments) can run user code — getters, Proxy
traps, `valueOf` — that reassigns the receiver or index locals, and the
unfused sequence reads those locals before the value runs. A Codex Sol
review demonstrated the divergence with Proxy/getter/`valueOf`
examples (all reproduced locally: `0,9` instead of `9,0`); the
restriction plus regression tests in
`jswani/tests/elem_local_fusion_test.go` pin the correct order, and
non-fused writes still benefit from the in-instruction fast path above.

Executed instructions (`go test -tags jswani_opcount -run TestOpCounts
./benchmarks`, baseline main e02f8c0):

| Program | before | after | change |
|---|---:|---:|---:|
| array-ops.js | 10,535,939 | 10,511,933 | -0.23% |
| binary-trees.js | 5,712,881 | 5,712,881 | +0.00% |
| fannkuch-redux.js | 24,836,606 | 23,131,300 | -6.87% |
| json.js | 1,115,157 | 1,095,157 | -1.79% |
| mandelbrot.js | 6,845,738 | 6,845,738 | +0.00% |
| n-body.js | 7,662,185 | 7,462,115 | -2.61% |
| nsieve.js | 11,917,081 | 10,058,185 | -15.60% |
| object-access.js | 5,863,631 | 5,271,631 | -10.10% |
| partial-sums.js | 2,889,124 | 2,889,124 | +0.00% |
| recursive.js | 5,565,631 | 5,565,631 | +0.00% |
| sorting.js | 8,209,748 | 7,143,664 | -12.99% |
| spectral-norm.js | 20,085,698 | 19,276,498 | -4.03% |
| string-concat.js | 8,168,859 | 8,168,859 | +0.00% |
| string-large.js | 1,608,255 | 1,608,255 | +0.00% |
| string-ops.js | 4,251,851 | 4,095,851 | -3.67% |
| string-regexp.js | 1,165,373 | 1,105,373 | -5.15% |
| **total** | **126,433,757** | **119,942,195** | **-5.13%** |

- No program executes more instructions than before, and allocations
  are unchanged in interleaved A/B runs (FannkuchRedux 65 -> 65,
  NSieve 250 -> 249 allocs/op in the same session; the bench-base.csv
  run at e02f8c0 recorded 77 / 263 under different harness settings).
- In NSieve every `_getElem`/`_setElemP` fused away (209,991 reads and
  719,457 writes now run as fused instructions); its writes are
  literals (`flags[i] = true`), so they take the fully fused form.
  FannkuchRedux fuses all 783,365 eligible reads and the
  identifier-valued writes; its bracket-valued writes
  (`perm[i] = perm1[i]`) keep the generic sequence but take the
  in-instruction fast write path.
- Wall-clock A/B (interleaved, medians): FannkuchRedux -13.2% and
  -17.5% in the quieter batches (benchtime 2x/3x), NSieve -15.5% in
  the first batch and -11.7% in the last; later batches ran under a
  load average of ~2.0 on 1.5 CPUs with per-sample swings of several
  hundred percent (the unchanged PartialSums control swung +47.5% in
  one batch), so the deterministic instruction counts above are the
  primary evidence.
- Test262: PASS 39,243 / FAIL 0 (counted, before and after the
  evaluation-order fix). Full short suite passes.
- Mutation testing: 5 mutants in the new code (dropped `valueProperty`
  guard, dropped hole guard, wrong getter receiver, lex-kind ignored
  in `bindLocalRefs`, `fusionSafeValue` always true), all killed; the
  `valueProperty`-guard mutant was re-checked after the fix (5 failing
  subtests).
- Codex Sol review: one major finding (setter evaluation order, see
  above), reproduced and fixed; the remaining points (fast-path
  guards, stack discipline, `bindLocalRefs` idempotence, slot
  exclusion) were confirmed sound.

## Fifteenth speedup pass: numeric capture fusion (Issue #5 candidate 2)

[Japanese version](benchmarks-ja.md)

In numeric expression mode, a leaf that is not already a numeric slot
was compiled as a generic load/call followed by `_toNum`, which pops
the value straight back into a numeric tmp. `fuseNumericOps` now
absorbs that `_toNum` into the producing instruction:

- `getElemLocalNum` (element load with local receiver/index),
  `getElemNum` (stack element load) and `getPropNum` (property load,
  inline cache carried over) store `numericTmp(result)` directly.
- `callNum` replaces `call`+`_toNum`: it arms a pending capture
  (`vm.numCapture`, saved/restored with the call context) before
  delegating to the callee's `vmCall`. Frame-switching callees are
  captured by `_ret`; synchronous callees (native, async, generator,
  bound) are captured on the spot. Both paths verify that the return
  target really is the absorbed `_toNum`, and exception unwinding
  (`handleThrow`) drops a pending capture, so a stale flag can never
  capture an unrelated value.
- `captureNum` wraps a single stack/stash/slot load
  (`loadStack`/`loadStackLex`/`loadStash`/`loadSlotBoxed` family),
  which covers function arguments — the dominant `_toNum` source
  inside SpectralNorm's `A(i, j)`.

The loads and calls themselves are unchanged (same fast paths, same
generic paths, same evaluation order and exceptions); `_toNum`
performs no ToNumber conversion either, so semantics are identical.
`finaliseVarAlloc` was taught the new forms (inner-load rewriting for
`captureNum`, `bindLocalRefs` for `getElemLocalNum`) after Test262
exposed a closure-capture compile failure.

Executed instructions (opcount, base = main 9b63298 after candidate 1):

| program | before | after | change |
|---|---:|---:|---:|
| array-ops.js | 10,511,933 | 10,175,547 | -3.20% |
| binary-trees.js | 5,712,881 | 5,577,029 | -2.38% |
| fannkuch-redux.js | 23,131,300 | 23,131,300 | +0.00% |
| json.js | 1,095,157 | 1,025,152 | -6.39% |
| mandelbrot.js | 6,845,738 | 6,835,638 | -0.15% |
| n-body.js | 7,462,115 | 6,761,835 | -9.38% |
| nsieve.js | 10,058,185 | 10,058,176 | -0.00% |
| object-access.js | 5,271,631 | 4,951,591 | -6.07% |
| partial-sums.js | 2,889,124 | 2,825,636 | -2.20% |
| recursive.js | 5,565,631 | 5,565,631 | +0.00% |
| sorting.js | 7,143,664 | 7,061,216 | -1.15% |
| spectral-norm.js | 19,276,498 | 16,476,098 | -14.53% |
| string-concat.js | 8,168,859 | 7,903,329 | -3.25% |
| string-large.js | 1,608,255 | 1,568,247 | -2.49% |
| string-ops.js | 4,095,851 | 3,899,721 | -4.79% |
| string-regexp.js | 1,105,373 | 1,067,873 | -3.39% |
| **total** | **119,942,195** | **114,884,019** | **-4.22%** |

- `_toNum` executions across all programs drop 16,062,352 ->
  5,946,000 (-63.0%); in the target programs: SpectralNorm
  4,400,400 -> 1,600,000 (-63.6%), NBody 725,301 -> 25,021
  (-96.6%). No program executes more instructions
  than before; allocations are unchanged (all programs within noise,
  e.g. NBody 112 -> 112, SpectralNorm 297 -> 297 allocs/op).
- Wall-clock A/B (interleaved, medians of 5, benchtime 1x):
  SpectralNorm 200.79 -> 194.01 ms (-3.4%), NBody 98.97 -> 97.51 ms
  (-1.5%), BinaryTrees -1.6%, NSieve -0.3%, Sorting +1.1%. StringOps
  measured +1 to +5% depending on batch order while its instruction
  count fell -4.79% and allocations were unchanged; the absolute
  times of both versions drifted upward together across batches, so
  this is recorded as measurement drift on the shared VM rather than
  a demonstrated regression. The deterministic instruction counts
  are the primary evidence.
- Test262: PASS 39,243 / FAIL 0 (maintained; a unique-file
  extraction gives 39,242 on both main and this branch). Full suite
  passes, including the repr guard (the new pass cases avoid new
  `.(type)` spellings).
- Mutation testing: 5 mutants (captureNum not popping, callNum not
  arming the capture, getElemNum popping one slot instead of two,
  getElemLocalNum writing tmp+1, _ret capture not popping), all
  killed — the stack-discipline mutants are caught by array-literal
  shapes whose `pushArrayItem` reads a fixed stack slot, the arming
  mutant by the opcount test's `_toNum == 0` assertion.
- Implementation note: the initial implementation was drafted with
  Codex Terra (gpt-5.6-terra) after the Claude Code Sonnet session
  limit was reached; the call-capture design, the finaliseVarAlloc
  integration and all verification were done by the supervising
  agent.
- Codex Sol review: one finding — the slot-eligibility scan counted
  every `captureNum` as a numeric op, while the slotted rewrite only
  supports a plain `loadStack` inner load. The scan now only counts
  `captureNum{loadStack}` and marks any other inner load ineligible
  for numeric slots; lexical/argument shapes from the report were
  added as regression tests (they pass before and after the fix, the
  fix closes the remaining theoretical path).

## Sixteenth speedup pass: JSON allocation reduction (Issue #5 candidate 3)

[Japanese version](benchmarks-ja.md)

JSON was the largest allocator of the suite (1,483,587 allocs/op).
A fresh alloc profile on main f80ef07 (after candidates 1–2) showed,
per op: `encoding/json` `Decoder.Token` ~380k flat, 
`asciiString.utf16Reader` ~297k (every `quote()` in stringify built a
reader), `(*baseObject).addSlot` ~268k (the slots slice regrew on
almost every property), `(*baseObject).stringKeys` ~106k (stringify's
key list regrew per object), `builtinJSON_decodeArray` appends ~75k,
plus `jsontext.Token.String` ~69k inside the decoder.

Implemented (semantics unchanged):

- `quote()` quotes `kindASCII` strings byte-wise, with exactly the
  same escaping as the utf16-reader path, instead of allocating a
  reader per string. Non-ASCII kinds keep the generic path.
- `jo()` reuses the property-key slice per nesting depth
  (`ctx.keysStack`): a nested `jo()` uses a deeper slot, so the
  parent's slice is never overwritten while it is iterated.
- `(*baseObject).stringKeys` pre-sizes the result when the caller
  passes a nil slice (capacity = number of own names).
- `(*baseObject).addSlot` starts the slots slice with capacity 4 so
  small objects do not reallocate on each of the first properties.
- `builtinJSON_decodeArray` starts its element slice with capacity 8.

Left alone, deliberately: replacing the `encoding/json` decoder with a
hand-written scanner is the largest remaining item (~450k/op across
`Token` and its helpers) but it owns JSON.parse's error behaviour and
edge-case acceptance; the measured win above already reaches the
candidate's -20–30% expectation without that risk. It stays a
possible follow-up on Issue #5.

Results (interleaved A/B, median of 3 runs for JSON; allocs are
deterministic and identical in every run):

| benchmark | allocs/op before | allocs/op after | time before | time after |
|---|---:|---:|---:|---:|
| JSON | 1,483,564 | 998,560 | ~199 ms | ~152 ms |

- JSON: allocs **-32.7%**, bytes/op 64,525,436 → 51,686,494
  (**-19.9%**), time **≈ -24%**.
- All 16 programs: no allocation regression anywhere (total allocs
  3,844,768 → 3,201,892, -16.7%; BinaryTrees also improves -25.0%
  from the addSlot change, ObjectAccess -3.0%). Byte totals rise
  slightly on a few programs (BinaryTrees +7.1%) from the capacity-4
  slots; their times do not regress beyond shared-VM noise.
- Executed instructions are identical for every program (total
  114,884,019 before and after).
- Verification: full test suite passes, Test262 PASS 39,243 /
  FAIL 0 (unique-file extraction: 39,242, identical to main), new
  JSON semantics tests in `jswani/tests/json_alloc_semantics_test.go`
  (key order, duplicate keys, circular structures, toJSON,
  replacer/reviver, deep nesting, large arrays/objects, escaping).
- Mutation testing: 5 mutants (wrong `\n` escape in the ASCII path,
  keysStack depth forced to 0, inverted enumerable check in
  stringKeys, decodeArray `make` with length instead of capacity,
  control characters left unescaped), all killed.
- Implementation note: the initial draft was generated with Codex
  Terra (gpt-5.6-terra) after the Claude Code Sonnet session limit
  was reached; a >= 0x80 safety case in the ASCII quoting path was
  added by the supervising agent, which also did all verification.
- Codex Sol review: no findings.

## Seventeenth speedup pass: variable-to-variable copy fusion (Issue #5 candidate 4)

[Japanese version](benchmarks-ja.md)

The last item left out of the #52 stage-1 three-address conversion:
plain variable-to-variable copies in numeric code. A fresh opcount on
main 13f425b (after candidates 1–3) showed Mandelbrot executing
`loadNumSlot` 489,404 times and `storeNumSlot` 488,104 times — and
`storeNumSlot` occurred in no other program at all. All but 1,300 of
those loads are the `loadNumSlot`/`storeNumSlot` pairs emitted by
`tryEmitNumericAssign` for `zr = tr` / `zi = ti`; every other
benchmark's numeric stores already disappear into `_nOp3`'s fused
store. NBody, SpectralNorm, PartialSums and NSieve execute
`loadNumSlot` (350k / 400k / 381k / 9) but zero `storeNumSlot`, so no
copy pairs exist there and this pass does not change them.

Implemented (semantics unchanged): `fuseNumericOps` now rewrites a
`loadNumSlot` directly followed by a `storeNumSlot` of the same tmp
into a single `copyNumSlot{src, dst, push, skip}` instruction. Its
`exec` is exactly the pair's behaviour composed: read via `numSlot`
(epoch check; an unwritten source reads as `undefined`), write via
`setNumSlot` (epoch marking), and push the copied value when the
store was not a pop (assignment-expression result). `src == dst`
self-copies are preserved as-is.

Results (opcount is deterministic; times are interleaved A/B medians):

| benchmark | instructions before | instructions after | time before | time after |
|---|---:|---:|---:|---:|
| Mandelbrot | 6,835,639 | 6,347,535 | 80.10 ms | 75.70 ms |
| total (16 programs) | 114,884,019 | 114,395,915 | — | — |

- Mandelbrot: instructions **-488,104 (-7.14%)** — every copy pair
  fused (`copyNumSlot` executes 488,104 times, `storeNumSlot` drops
  to 0, residual `loadNumSlot` 1,300 feeds other shapes). Time
  **-5.5%** median of 7 interleaved runs (first 5-run round measured
  -2.6%; both rounds agree on the direction).
- The other 15 programs: executed-instruction counts are **identical**
  instruction by instruction, and allocations are unchanged (full-suite
  1x run totals 3,203,965 → 3,203,930 allocs, within run variance).
  NSieve showed +13.6% in one timing round and -0.18% in the repeat
  round with identical instruction counts, i.e. shared-VM drift, not
  a regression.
- Verification: full test suite passes, Test262 PASS 39,243 /
  FAIL 0, `-race` and `-tags jswani_reprcheck` pass on the new tests,
  new semantics tests in `jswani/tests/num_copy_fusion_test.go`
  (chained/self copies, assignment-expression values, non-numeric
  reassignment through the same slots, closures, unwritten source,
  a Mandelbrot-like loop) and an opcount test in
  `jswani/tests/num_copy_fusion_opcount_test.go` proving `copyNumSlot`
  executes and no `storeNumSlot` remains in the copy loop.
- Mutation testing: 5 mutants (read the destination slot instead of
  the source, never push, write without epoch marking, fusion never
  matching, skip = 0 so the absorbed store also runs), all killed.
- Implementation note: the initial draft was generated with Codex
  Terra (gpt-5.6-terra) after the Claude Code Sonnet session limit
  was reached; the supervising agent applied it and did all
  verification.
- Codex Sol review: no findings.
## Eighteenth speedup pass: direct enter for stashless functions (Issue #78 PR1)

[Japanese version](benchmarks-ja.md)

The first step of Issue #78 (call-path specialisation, designed by
Opus; full design on the issue). A plain call to a stashless function
previously cost five dispatches on the call path alone (`loadUndef`,
callee load, `call`, `enterFuncStashless`, `_ret`), plus the
`toCallee` call and the `vmCall` interface dispatch inside `call`.

Implemented (semantics unchanged): when the callee of `call` or
`callNum` is a `*funcObject` whose program starts with
`enterFuncStashless`, `vm.callDirect` performs `funcObject.vmCall`
(extracted verbatim as `vm.enterFuncObject`) and the enter (extracted
as `enterFuncStashless.enter`, without the pc advance) in one step and
resumes the callee at pc 1. The JS frame is still pushed through
`pushCtx`/`pushCtxSlim`, so stack traces, overflow timing,
`arguments` and `this` are unaffected. `Program.directEnter` is
derived from `code[0]` at the end of function compilation, which
guarantees `directEnter == code[0]` by construction. `_newCall`
(PR1b) does the same for stashless constructors. Arrow, generator,
async, class, bound, native and Proxy callees are excluded by the
exact `*funcObject` type assertion; stashful functions have
`directEnter == nil`. A new `CallDirectCount()` counter (the existing
`CallPathCounts` signature is unchanged) and assertions in
`benchmarks/opcount_test.go` prove the path is taken: Recursive
385,891 calls, SpectralNorm 400,061, BinaryTrees 271,709, and
`enterFuncStashless` is dispatched at most 10 times in Recursive.

Results (opcount is deterministic; times are interleaved A/B medians
against main 9105de4):

| benchmark | instructions before | instructions after | time change |
|---|---:|---:|---:|
| Recursive | 5,565,631 | 5,179,740 (-6.93%) | about -1% (medians of 7- and 15-run rounds: -2.2%, -0.7%) |
| BinaryTrees | 5,577,029 | 5,169,466 (-7.31%) | -5.5% (median of 15 runs, 12/15 wins) |
| SpectralNorm | 16,476,098 | 16,076,037 (-2.43%) | no measurable change |
| total (16 programs) | 114,395,915 | 113,001,437 (-1.22%) | — |

- No program's instruction count increased; allocations are
  unchanged (call-path work allocates nothing per call in these
  benchmarks).
- The time gain on Recursive is much smaller than the design
  estimate (-5 to -8% for this step): the removed enter dispatch and
  interface call were cheap, and the remaining per-call cost is the
  context save/restore and the run loop itself. Following the
  design's continuation criterion (stop if Recursive improves by
  less than 3%), PR2 (callee-load fusion), PR3 (direct calls to
  never-reassigned declarations) and PR4 (guarded inlining of pure
  numeric leaf functions) are **not** pursued: each removes strictly
  cheaper work than PR1 did, at higher compiler risk. The decision
  and the measurements are recorded on Issue #78.
- Verification: full test suite passes, Test262 PASS 39,243 /
  FAIL 0 (counted from the test run), new semantics tests in
  `jswani/tests/issue78_pr1_test.go` (reassignment fallback, callee
  swapped to arrow/bound/native/class/generator/Proxy, argument
  count mismatch, this binding, new.target, stack traces, overflow
  recovery, default/rest/destructured parameters, generators,
  numeric-context capture including a throwing callee, constructors
  with locals).
- Mutation testing: 4 mutants. Killed: resuming at pc 0 in
  callDirect, removing the callee/this swap in enterFuncObject,
  resuming at pc 0 in _newCall (this one initially survived and the
  constructor-with-locals test above was added to kill it).
  Survived: removing the `numCapture` reset on the callNum fallback
  path — the reset is defensive; in every reachable flow the stale
  value is overwritten by saveCtx/restoreCtx or re-armed by the
  generic path, and no JS-level reproducer could be constructed.
  The reset is kept.
- Implementation note: the initial implementation was written by
  Claude Code Sonnet; build/test verification, the review fixes and
  the additional tests were done by the supervising agent.
- Codex Sol review: no Critical/High findings. A Medium finding
  (the first draft changed the public `CallPathCounts` signature)
  was fixed by adding `CallDirectCount()` instead; a Low finding
  (the `directEnter == code[0]` invariant was not enforced) was
  fixed by deriving `directEnter` from `code[0]` after compilation;
  a Low finding (no test proving the fast path fires) was fixed by
  the opcount assertions above.
## Nineteenth speedup pass: hand-written JSON scanner (Issue #80)

[Japanese version](benchmarks-ja.md)

`JSON.parse` no longer goes through `encoding/json`'s
`Decoder.Token` on the fast path — the item left behind by the
sixteenth pass (~450k allocs/op). The replacement is a hand-written
scanner (`jswani/builtin_json_scanner.go`) over the input string:
no token boxing, unescaped strings and object keys are substrings,
numbers are `strconv.ParseFloat` on a substring (with a
15-digit-integer fast path), and arrays/objects are built directly.

Compatibility strategy (the risk that deferred this work): the
scanner accepts only input it can prove equivalent to the legacy
decoder, and **any** rejection — grammar error, trailing content,
raw control characters, invalid UTF-8 handling it does not model,
nesting deeper than 10000 — falls back to the legacy decoder path
(`builtinJSON_parseLegacy`, the old code verbatim), which then
either succeeds or panics with the byte-identical legacy
`SyntaxError` message. Before replacing anything, the legacy
behaviour was pinned by a new safety-net test
(`jswani/tests/json_scanner_safety_test.go`, ~120 cases: exact error
messages such as `missing value after object key` and
`Unexpected token at the end: %v`, acceptance boundaries for
literals/numbers/strings, overflow `1e999` vs underflow `1e-999`,
lone-surrogate coercion to U+FFFD, invalid-UTF-8 coercion). A
differential internal test
(`jswani/builtin_json_scanner_internal_test.go`) mutates seed
documents (truncate/delete/insert at every position) and asserts
scanner and legacy agree on accept/reject and on the stringified
value. The replacement is therefore effectively total for valid
input, with the legacy path retained only for error production and
out-of-model inputs.

Results (`just bench`, this VM, main 437d502 vs this branch, single
runs; allocs are deterministic):

| benchmark | time before | time after | allocs before | allocs after |
|---|---:|---:|---:|---:|
| JSON | 148.19 ms | 113.31 ms (-23.5%) | 998,556 | 443,552 (-55.6%) |
| total (16 programs) | 2231.60 ms | 2138.43 ms (-4.2%) | — | — |

- JSON bytes/op: 51,685,786 → 45,179,807 (-12.6%). The alloc
  reduction (-555,004/op) exceeds the ~450k estimate from the
  sixteenth pass.
- Every other program's allocs are identical (±0.0% by
  `benchcsv diff`); their times move only within shared-VM noise.
- Total goja ratio (sum of ms/op): x1.49 → x1.54 in these runs;
  JSON alone x1.90 → x2.37.

Verification:

- Full test suite passes; Test262 PASS 39,243 / FAIL 0 (counted
  from the test run; unique files 39,242, same as main).
- Mutation testing: 6 mutants, all killed (no surrogate pairing,
  trailing check removed, raw control characters allowed, `\n`
  escape mapped to `\r`, number overflow accepted, leading-zero
  numbers consumed greedily). One further mutant (removing the
  explicit lone-surrogate → U+FFFD assignment) was equivalent:
  `utf8.AppendRune` already coerces surrogates to U+FFFD, so the
  assignment is defensive and stays.
- Codex Sol review: one High and one Low finding, both about the
  surrogate-pair cursor arithmetic (`i += 6` plus the common
  `i++`). Checked against the real code and by live reproducer:
  after the first `\uXXXX`, `i` sits on its last hex digit, so
  `i += 6` lands on the second escape's last hex digit and the
  common `i++` steps past it — the arithmetic is correct. Sol's
  reproducer (`["\uD800\uDC00\",0]`) is rejected with the legacy
  message, and pair-terminated strings parse correctly; the cases
  were added to the safety net. No code change resulted.
- Implementation note: the initial implementation was written by
  Claude Code Sonnet (which could not run Bash in this VM, so it
  was delivered untested); the supervising agent ran all
  verification and fixed two findings from the differential test
  (invalid-UTF-8 coercion to U+FFFD, and accepting non-overflow
  `ParseFloat` range results such as denormals).

## Twentieth speedup pass: StringRegexp allocation reduction (Issue #82)

[Japanese version](benchmarks-ja.md)

Profile first (`go tool pprof`, alloc_objects / alloc_space,
BenchmarkStringRegexp on main 854b280, 464,968 allocs/op, 44.5 MB/op).
The dominant allocation sites were:

| site | share of alloc_objects |
|---|---:|
| `findAllSubmatchIndexUTF16` callback (flat/results append growth) | 18.2% |
| `asciiString.Concat` (program-level string building, not regexp-specific) | 11.9% |
| `baseObject.addSlot` (result/object construction) | 7.7% |
| `regexpPattern.clone` (regexp literals re-evaluated in loops) | 7.1% flat / 9.5% cum |
| `asciiString.utf16Runes` (per-call []rune conversion) | 6.4% (21.9% of alloc_space) |
| `findSubmatchIndexUTF16` callback (per-match indexes + groups slices) | 4.5% |

Changes (all in `jswani/regexp.go`):

1. Group names are computed once per compiled pattern and cached on
   the wrapper (`groupNamesFor`), shared with clones and across all
   match results. Patterns without named groups now carry a nil (or
   shared empty) groups slice instead of allocating a fresh
   `[]string` for every match in exec/test/search and find-all.
2. Find-all preallocates its results and flat index arrays
   (`len(runes)/8 + 2`, capped at 256) instead of growing them from
   nil for every match.
3. The find-all UTF-16 path borrows its []rune conversion buffer
   from a `sync.Pool` (returning the pool's own slice pointer, not
   the address of a local — that variant measured no gain at all).

Not pursued: Concat and object construction are shared with all
string/object workloads, and the single-match path must keep its
runes for the match cache, so its conversion stays allocated.

Results (`just bench`, this VM, main 854b280 vs this branch, single
runs; allocs are deterministic):

| benchmark | time before | time after | allocs before | allocs after |
|---|---:|---:|---:|---:|
| StringRegexp | 127.67 ms | 123.65 ms (-3.2%) | 464,919 | 387,049 (-16.7%) |

- StringRegexp bytes/op: 44,502,432 → 39,760,697 (-10.7%).
  Direct single-benchmark runs showed a larger time gain
  (145.3 ms → 113–123 ms over repeated 3x runs); the `just bench`
  run above was taken on a noisy shared VM (the goja total moved
  +6.4% in the same pair of runs), so the time figure is the
  conservative one.
- Every other program's allocs are identical (±0.0%), except
  FannkuchRedux 52 → 55 (+3 allocs on a program with no regexp use;
  flagged by the diff tool at the 5% threshold, absolute value is
  negligible).
- Total goja ratio (sum of ms/op): x1.55 → x1.60 in these runs.

Verification:

- New semantics test `jswani/tests/regexp_alloc_test.go` (18 cases:
  named/unnamed groups in exec, matchAll, replace callbacks and
  `$<name>`, interleaved patterns, unicode and sticky find-all,
  split with captures, fresh literals in loops) plus the full test
  suite pass; Test262 PASS 39,242 unique files / FAIL 0 — identical
  count to main under the same counting method (previous passes
  recorded 39,243 with a different counting convention).
- Mutation testing: 4 mutants, all killed (group-name index shifted
  by one, unicode rune conversion including the string marker word,
  find-all names forced to the empty sentinel, submatch groups
  dropped).
- Codex Sol review: one High finding claiming unnamed captures get
  numeric names from `GroupNameFromNumber`, which would mark every
  capturing pattern as named. Checked against the real code and the
  regexp2 source: patterns are compiled with `regexp2.ECMAScript`,
  where unnamed groups have no name (the regexp2 doc comment states
  this explicitly), and the original code used the same call for
  group names. The new test case for unnamed groups
  (`groups === undefined`) passes, as do the full suite and
  Test262. No code change resulted. Sol found no issue with the
  pooled buffer lifetime.
- Implementation note: the group-name cache and find-all
  preallocation were written by Claude Code Sonnet (edit-only, no
  shell in this VM); the pooled rune buffer and all verification
  were done by the supervising agent, which also fixed the first
  pool implementation (returning `&localSlice` to the pool
  allocated once per call and measured zero gain).

## Twenty-first speedup pass: register-operand instructions (Issue #90 stages A-C)

New instructions name local variables and constants directly. A peephole pass
run once compilation is complete (`jswani/compiler_regops.go`) fuses:

| Before | Instruction | Stage |
|---|---|---|
| `X` `Y` op | `regBin` (pushes the result) | A |
| `X` `Y` compare `jneP`/`jeqP` | `regCmpJump` (compare and branch) | B |
| `X` `Y` op `storeP d` | `regBin` (writes the result in place) | C |
| `L` `inc`/`dec` `storeP L` | `regIncDec` (`i++` as a statement) | C |

`X` and `Y` are locals (`var`/`let`/`const`, arguments) or constants; the
operators are `+ - * % < <= > >= === !==`.

How semantics are preserved:

- The fast path runs only when every operand is initialised and the operation
  can neither have a side effect nor throw (numbers for arithmetic and
  relational operators, any value for `===`/`!==`). Otherwise only the replaced
  first instruction runs and the untouched rest of the sequence follows
  (deoptimisation by fall-through), so TDZ, `valueOf`, string concatenation and
  BigInt are handled by the original instructions.
- Only the first instruction is replaced and the rest skipped, so no pc, jump
  target or srcMap entry moves.
- A nested function's access instructions are rewritten later by the enclosing
  scope's `finaliseVarAlloc`, so fusion runs after the top-level compile.

`jswani/regops_internal_test.go` compares runs with `enableRegOps` on and off
and checks that the instructions are actually selected. Test262 has 0 failures.

### Results

Instruction counts from `-tags jswani_opcount`; times are medians of 5
alternating A/B runs against main (`-benchtime=3x`, Apple Silicon). allocs/op
is effectively unchanged on every program.

| Benchmark | instr. before | instr. after | ms/op before | ms/op after |
|---|---:|---:|---:|---:|
| ArrayOps | 48.1M | 39.5M (-18.0%) | 500.7 | 471.7 (-5.8%) |
| AsyncPromise | 14.7M | 12.2M (-16.8%) | 507.0 | 497.6 (-1.9%) |
| BinaryTrees | 51.3M | 44.5M (-13.2%) | 469.8 | 450.5 (-4.1%) |
| Closure | 55.6M | 47.1M (-15.2%) | 508.3 | 483.2 (-4.9%) |
| FannkuchRedux | 115.7M | 73.8M (-36.2%) | 476.3 | 346.5 (-27.2%) |
| JSON | 10.8M | 10.2M (-6.2%) | 489.0 | 482.5 (-1.3%) |
| Mandelbrot | 101.5M | 80.1M (-21.1%) | 502.7 | 415.1 (-17.4%) |
| MapSet | 54.4M | 46.1M (-15.3%) | 506.3 | 481.1 (-5.0%) |
| NBody | 97.3M | 88.2M (-9.3%) | 516.8 | 480.3 (-7.1%) |
| NSieve | 107.3M | 67.4M (-37.2%) | 501.0 | 326.1 (-34.9%) |
| ObjectAccess | 71.4M | 64.4M (-9.8%) | 514.5 | 497.3 (-3.3%) |
| PartialSums | 69.7M | 69.7M (0.0%) | 524.5 | 527.7 (+0.6%) |
| Recursive | 119.1M | 65.6M (-45.0%) | 520.5 | 392.8 (-24.5%) |
| Sorting | 91.6M | 69.7M (-23.9%) | 528.0 | 462.5 (-12.4%) |
| SpectralNorm | 108.4M | 94.8M (-12.6%) | 495.2 | 446.5 (-9.8%) |
| StringConcat | 63.2M | 48.8M (-22.9%) | 508.4 | 457.7 (-10.0%) |
| StringLarge | 36.5M | 28.2M (-22.7%) | 510.8 | 487.4 (-4.6%) |
| StringOps | 46.1M | 38.2M (-17.3%) | 516.2 | 492.7 (-4.5%) |
| StringRegexp | 12.5M | 10.6M (-15.6%) | 538.8 | 531.8 (-1.3%) |
| **total** | **1,275.1M** | **998.8M (-21.7%)** | **9,635** | **8,731 (-9.4%)** |

PartialSums runs on numeric slots and fused instructions, so it has almost no
matching sequences.

Remaining (Issue #90): property/element access and call arguments (stage D) and
register allocation for temporaries (stage E). `/`, bitwise operators and `==`
are not covered yet.

### Compile-time cost

The table above compiles before the timer starts, so it excludes the fusion
pass. `BenchmarkRegOpsCompile` in package `jswani` compares fusion off and on
(medians of `-count=6`, Apple Silicon).

| Workload | time off → on | bytes/op | allocs/op |
|---|---:|---:|---:|
| Short script via `RunString` (includes creating the runtime) | 6.66 → 6.89 µs (+3.5%) | 15,000 → 15,272 | 203 → 207 |
| Compiling all 19 `benchmarks/*.js` | 1.17 → 1.24 ms (+5.8%) | 1,884,833 → 1,910,112 | 28,811 → 29,221 |

Each fused site costs one instruction allocation. A script that runs even a
short loop earns it back at run time; code that mostly runs once pays it as
overhead.

## Twenty-second speedup pass: fused loop-end branches (Issue #90)

The end of a loop iteration, `regIncDec > jump > regCmpJump`, is now one
instruction.

- A `jump` that leads to a condition (`regCmpJump`) becomes `regLoopJump`,
  which tests the condition in place. Off the fast path (non-numbers, for
  instance) it just jumps and the original code handles it.
- `i++`/`i--` (`regIncDec`) also takes the `jump` that follows it.
- Rewritten instructions stay where they were, so reaching them from elsewhere
  behaves as before.

`enableRegOps` turns it off. The differential tests now cover `break`,
`continue`, nesting and loops whose condition changes type part way. Test262:
39,244 passed, 0 failed.

### Results

Instruction counts from `-tags jswani_opcount`; times are medians of 5
alternating A/B runs against main (round 21). allocs/op is effectively
unchanged.

| Benchmark | instr. before | instr. after | ms/op before | ms/op after |
|---|---:|---:|---:|---:|
| ArrayOps | 39.5M | 37.4M (-5.4%) | 472.1 | 469.4 (-0.6%) |
| AsyncPromise | 12.2M | 11.6M (-4.7%) | 499.5 | 496.5 (-0.6%) |
| BinaryTrees | 44.5M | 44.5M (-0.0%) | 451.4 | 447.4 (-0.9%) |
| Closure | 47.1M | 45.4M (-3.6%) | 481.2 | 480.2 (-0.2%) |
| FannkuchRedux | 73.8M | 63.7M (-13.7%) | 346.0 | 334.9 (-3.2%) |
| JSON | 10.2M | 9.9M (-2.2%) | 482.1 | 484.1 (+0.4%) |
| Mandelbrot | 80.1M | 72.2M (-9.9%) | 415.0 | 408.9 (-1.5%) |
| MapSet | 46.1M | 43.0M (-6.6%) | 480.7 | 474.3 (-1.3%) |
| NBody | 88.2M | 85.2M (-3.4%) | 480.4 | 470.5 (-2.1%) |
| NSieve | 67.4M | 53.0M (-21.4%) | 325.2 | 306.7 (-5.7%) |
| ObjectAccess | 64.4M | 60.9M (-5.4%) | 496.0 | 492.2 (-0.8%) |
| PartialSums | 69.7M | 69.7M (-0.0%) | 525.4 | 529.7 (+0.8%) |
| Recursive | 65.6M | 65.6M (-0.0%) | 390.5 | 391.7 (+0.3%) |
| Sorting | 69.7M | 66.6M (-4.5%) | 460.7 | 452.8 (-1.7%) |
| SpectralNorm | 94.8M | 89.3M (-5.7%) | 445.9 | 443.6 (-0.5%) |
| StringConcat | 48.8M | 43.2M (-11.4%) | 458.9 | 451.6 (-1.6%) |
| StringLarge | 28.2M | 27.1M (-4.1%) | 488.5 | 487.1 (-0.3%) |
| StringOps | 38.2M | 35.8M (-6.2%) | 493.0 | 490.5 (-0.5%) |
| StringRegexp | 10.6M | 10.0M (-5.5%) | 530.9 | 531.9 (+0.2%) |
| **total** | **998.8M** | **933.9M (-6.5%)** | **8,723** | **8,644 (-0.9%)** |

Time fell much less than the instruction count: the removed `jump`s are cheap,
well-predicted instructions, and the work of the condition remains. Instruction
counts alone do not predict time. PartialSums executes the same instructions,
so its +0.8% is taken to be noise.

Compile-time cost (`BenchmarkRegOpsCompile`, fusion off → on, rounds 21 and 22
together): a short script via `RunString` 7.10 → 7.11 µs, allocs 203 → 208;
compiling all 19 programs 1.21 → 1.28 ms (+6.5%), allocs 28,811 → 29,358.
Round 22 alone (rounds 21 and 22 compared, both with fusion on) adds allocs:
29,221 → 29,358 (+137) over all 19 programs and 207 → 208 for the short script.
The time difference was within noise.

### Loops off the fast path (review of PR #93)

At first, when `regLoopJump` failed its operand checks it jumped to the
`regCmpJump`, which ran the same checks again. On failure it now runs the
instruction that `regCmpJump` replaced directly instead.

`BenchmarkRegOpsLoopEnd` (package `jswani`) compares a loop whose condition is
`i < 1` (numbers) with one whose condition is `i < true` (never on the fast
path). Medians of 9 alternating runs (ms/op).

| Condition | Round 21 | Round 22 (before fix) | Round 22 (after fix) |
|---|---:|---:|---:|
| Number | 7.22 | 6.54 | 6.64 (-8.1% vs round 21) |
| Non-number | 16.20 | 17.92 | 15.45 (-4.6% vs round 21) |

After the fix the number case is about 1.5% slower than before it, but still
faster than round 21.

## Twenty-third speedup pass: specialised numeric instructions (Issue #90)

Round 22 showed that removing cheap instructions barely moves time, so the
plan in Issue #90 switched to making the expensive instructions cheaper. In
Mandelbrot, `_nOp3` and its callees took 41% of the time. Every `_nOp3`
execution chose the operator (twice), where each operand lives (twice), and
checked the destination's capacity.

- `_nOp3` is split into 48 specialised instructions: operator (`+ - * /`) ×
  where each operand lives (temporary T / numeric slot S) × destination
  (T / S / S plus push). `_nCmp3` is split into 16 (comparison × operand
  places). The type fixes the combination, so the run-time choices collapse
  into the one instruction dispatch.
- A specialised instruction computes only when both operands are floats (the
  normal content of numeric slots and temporaries) and the destination has
  room; otherwise it runs the original instruction unchanged.
- The numeric constant pair `loadVal n; _toNum t` became one `_nConstSkip`.
- The specialised instructions are generated (`jswani/vm_numeric_spec.go`,
  from `jswani/gen_numspec.go` via `go generate ./jswani`); the rewrite is in
  `jswani/compiler_numspec.go`. `enableNumSpecialize` turns it off.

Tests (`jswani/numspec_internal_test.go`):

- `TestNumSpecEachType` runs each of the 64 specialised instructions next to
  the generic one from the same VM state and compares temporaries, slot
  epochs, stack, pc, exceptions and `valueOf` calls. It covers every pair of
  17 values (special floats, int-kind values, non-numbers, an uninitialised
  slot), including destinations too short to write without growing. It caught
  all three mutations tried on the generated code (comparison operator, slot
  epoch, normalising the pushed value).
- `TestNumSpecDifferential` compares whole-script results with the pass on and
  off for every pair of 21 values. The scripts produce only some of the 64
  instructions (11 arithmetic, 0 comparison), so the per-instruction check is
  the test above (review of PR #94).

Test262: 39,244 passed, 0 failed.

### Results

Medians of 5 alternating A/B runs against main (round 22), ms/op,
`-benchtime=3x`, Apple Silicon. allocs/op is effectively unchanged.

| Benchmark | before | after |
|---|---:|---:|
| ArrayOps | 473.1 | 476.4 (+0.7%) |
| AsyncPromise | 503.9 | 508.0 (+0.8%) |
| BinaryTrees | 457.4 | 450.5 (-1.5%) |
| Closure | 492.1 | 490.5 (-0.3%) |
| FannkuchRedux | 334.2 | 329.4 (-1.4%) |
| JSON | 492.4 | 495.2 (+0.6%) |
| **Mandelbrot** | 412.0 | **341.0 (-17.2%)** |
| MapSet | 480.1 | 477.7 (-0.5%) |
| **NBody** | 474.2 | **445.4 (-6.1%)** |
| NSieve | 311.7 | 309.9 (-0.6%) |
| ObjectAccess | 493.3 | 481.0 (-2.5%) |
| **PartialSums** | 532.2 | **455.1 (-14.5%)** |
| Recursive | 392.5 | 392.4 (-0.0%) |
| Sorting | 459.1 | 452.2 (-1.5%) |
| **SpectralNorm** | 446.9 | **399.9 (-10.5%)** |
| StringConcat | 456.6 | 449.0 (-1.7%) |
| StringLarge | 488.4 | 487.7 (-0.1%) |
| StringOps | 498.5 | 491.1 (-1.5%) |
| StringRegexp | 548.0 | 544.4 (-0.7%) |
| **total** | **8,747** | **8,477 (-3.1%)** |

Executed instructions fell 3.3% in total (SpectralNorm -12.1%, PartialSums
-10.1%, Mandelbrot -5.9%, NBody -0.4%). Time fell more than the instruction
count, the opposite of round 22.

`BenchmarkNumSpec` (package `jswani`, medians of 11 alternating runs). The
loops compute `s = x * y + s * 0.5 - y / x` and `s = x * y * y`.

| Workload | off | on |
|---|---:|---:|
| Floats (all on the fast path) | 4.40 ms | 2.74 ms (-38%) |
| Numeric strings, first expression (`x * y` and `y / x` fall back; the operations on their numeric results stay on the fast path, so the two are mixed) | 23.52 ms | 22.95 ms (-2.4%) |
| Numeric strings, `x * y * y` (both operations read a string, so every one falls back) | 17.96 ms | 17.95 ms (±0%) |
| Compiling all 19 `benchmarks/*.js` | 1.31 ms, 29,358 allocs | 1.33 ms, 29,590 allocs |

When every operation falls back, the difference is within noise (±2% in
other runs of the same setup). The first version of this table described the
second row as never on the fast path; it is mixed, so the rows are now
separate (review of PR #94). Compilation allocates 232 more times (0.8%); the
time difference was within noise.

## Twenty-fourth speedup pass: cheaper function calls (Issue #90)

- `_loadUndef` + `loadStashLex`, run before calling an enclosing function, is one instruction (`enableCallPreamble`).
- A conditional branch comparing a slot with an int constant (`n < 2`, `n === 0`) is specialised as `regCmpJumpK` (`enableIntCompare`).
- `===`/`!==` compare two ints directly.
- A call frame is no longer zeroed before being filled (`vm.newCtx`). Adding a field to `context` fails a test until it is assigned.

Medians of 5 alternating A/B runs against main (`89dc965`), ms/op, `-benchtime=3x`, Apple Silicon. The other 14 benchmarks are within ±1.3%.

| Benchmark | before | after |
|---|---:|---:|
| Recursive | 390.7 | 331.4 (-15.2%) |
| Mandelbrot | 333.9 | 319.0 (-4.5%) |
| BinaryTrees | 445.1 | 430.2 (-3.4%) |
| SpectralNorm | 396.4 | 385.3 (-2.8%) |
| PartialSums | 450.9 | 455.6 (+1.0%) |
| total (19) | 8,356 | 8,235 (-1.4%) |

Test262: 39,244 passed, 0 failed.

## Twenty-fifth speedup pass: array element reads and writes (Issue #90)

- `new Array(n)` reserves backing capacity up front when n is at most 100,000 (`enableArrayPrealloc`). The backing slice stays empty until writes grow it, so enumeration does not scan unwritten holes and isolated writes may still migrate to sparse storage. Before, it only set the length, and filling the array grew the backing slice by repeated doubling and copying. The limit is V8's for the same decision (`kInitialMaxFastElementArray`).
  - NSieve now allocates **36.5 MB/op instead of 181.9 MB**, and 314 allocs/op instead of 2,139 (quickjs: 36.5 MB, 302 allocs).
- Element stores (`_setElem`, `_setElemP`, `_setElemStrict`, `_setElemStrictP`) try a write of an existing element of a dense array at an int index before `ToObject` and `toPropertyKey` (`enableSetElemFast`). For an object receiver and an int key those two do nothing, so nothing observable changes.
- An element read or write whose array, index and value are register operands is one instruction (`regGetElem`, `regSetElem`, `enableRegElem`). The index may also be a binary arithmetic expression such as `k - i`. Off the fast path, the replaced first instruction runs as before.

Medians of 5 alternating A/B runs against main (`e5cc60e`), ms/op, `-benchtime=3x`, Apple Silicon.

| Benchmark | before | after |
|---|---:|---:|
| FannkuchRedux | 328.6 | 273.9 (-16.7%) |
| NSieve | 312.4 | 288.6 (-7.6%) |
| Sorting | 444.5 | 432.8 (-2.6%) |
| ArrayOps | 462.7 | 454.8 (-1.7%) |
| total (19) | 8,173 | 8,059 (-1.4%) |

The same runs showed PartialSums +2.7%, Recursive +2.3% and Mandelbrot +2.2%. I compared again using builds of the same code that differ only in the three switches. That gave PartialSums +1.0%, Recursive -0.5%, and Mandelbrot +0.3% over 15 runs. These benchmarks do not use arrays, or do not reach the changed paths, so I put the difference down to code layout.

Compile cost (`BenchmarkRegOpsCompile`, median of 5): 7.22 → 7.53 µs, 15,064 → 15,512 B, 206 → 212 allocs.

Tests:
- `TestArrayElemDifferential`: 122 scripts give the same result with the three switches on and off.
- `TestArrayElemEmitted`.
- `TestArrayPrealloc`.

Four deliberately introduced bugs were all caught: a write to a hole, a swapped index operator, the hole check in `setElemFast`, and `objCount`. Test262: 39,244 passed, 0 failed.

## Twenty-sixth speedup pass: property reads with a register receiver (Issue #90 stage D)

- A named property read whose receiver is a local, an argument or `this` is one instruction (`enableRegProp`, `jswani/compiler_regprops.go`):
  - `R getProp n` → `regGetProp` (`o.x`)
  - `R _dup getProp n` → `regGetPropDup` (the start of `o.x op= v`)
  - `R getPropNum n` → `regGetPropNum` (`o.x` inside a numeric expression)

  The fused instruction uses the inline cache of the getProp that follows it. If the receiver slot is uninitialised or the cache misses, the replaced load runs, and the original getProp runs and fills the cache.
- A named read of `length` on an array returns `a.length` without `getStr` (`enableArrayLengthFast`). This applies to `getProp`, `getPropNum` and the fused reads. An array's `length` is an own, non-configurable data property whose value is always `a.length`, so the result is the same. This helps loop conditions such as `i < recs.length`.

Medians of 5 alternating A/B runs against main (`86648e7`), ms/op, `-benchtime=3x`, Apple Silicon.

| Benchmark | before | after |
|---|---:|---:|
| ObjectAccess | 491.8 | 437.7 (-11.0%) |
| NBody | 451.6 | 411.8 (-8.8%) |
| StringConcat | 478.5 | 459.1 (-4.0%) |
| SpectralNorm | 415.5 | 400.9 (-3.5%) |
| JSON | 479.2 | 463.1 (-3.4%) |
| Sorting | 449.3 | 437.3 (-2.7%) |
| BinaryTrees | 415.4 | 405.3 (-2.4%) |
| total (19) | 8,279 | 8,137 (-1.7%) |

B/op and allocs/op are unchanged. Mandelbrot was +5.5% in the same runs (+3.6% in 12 more runs), but it has no property reads in its loops. A build of the same code with both switches off was as slow (337.3 vs 335.8 ms/op, 12 runs), so I put the difference down to code layout, as in the twenty-fifth pass.

Compile cost (`BenchmarkRegOpsCompile`, median of 5): 7.62 → 7.94 µs; bytes (15,064) and allocs (206) are unchanged.

Tests:
- `TestRegPropDifferential`: 55 scripts give the same result with the two switches on and off. Receivers include own and inherited accessors, a Proxy, primitives, `null`/`undefined`, a dictionary-mode object, arrays (holes, `new Array(n)`, frozen, shortened, a subclass), `arguments`, a TypedArray, `this` in methods with arguments, shape changes after the cache warmed up, and a `let` receiver read before initialisation.
- `TestRegPropEmitted`, and `TestRegPropOpCounts` (build tag `jswani_opcount`), which shows that the unfused getProp/getPropNum run only on cold first reads.

Seven deliberately introduced bugs were caught: the receiver dropped by `regGetPropDup`, a wrong skip in `regGetPropNum`, `this` read from the wrong slot, a wrong array length (two variants), and the length path applied to any name. One more (ignoring the uninitialised-slot check) gives the same behaviour, because an empty value is never an object, so the replaced load still throws. Test262: 0 failed.

Not done in this pass: built-in objects such as `Math` are `templatedObject`s, which the inline cache skips. `Math.sqrt` in NBody costs about 4% of CPU time on the slow path.

## Twenty-seventh speedup pass: inline cache for built-in objects and string length (Issue #90)

- Built-in objects such as `Math`, `JSON` and the constructors are `templatedObject`s, which are always in dictionary mode. The shape inline cache never applied to them, so each `Math.sqrt` looked the name up in the property map. The inline cache of named reads (`propIC`) now also keeps one own data property of one such object (`tmplEntry`, `enableTmplIC`).
  - An entry is valid while the object's `propGen` is unchanged. `propGen` is bumped by every path that adds, replaces, redefines or deletes an own string-keyed property of the object (`propsChanged`). These are the same four places that invalidate the global load cache of #95.
  - A cached `valueProperty` is re-read on each hit, so in-place writes to its value are seen as well. Accessors are never cached.
  - `templatedArrayObject` (`Array.prototype`) is excluded, because its `length` is computed on access.
  - `getPropCallee` (the `Math.sqrt(...)` form) now goes through `loadFast` as well.
- A named read of `length` on a primitive string returns its length directly (`enableStringLengthFast`). The String wrapper's own `length` shadows anything on the prototype chain, so the result is the same. This also saves allocating the wrapper.

Medians of 5 alternating A/B runs against main (`dfb3a9f`, the twenty-sixth pass), ms/op, `-benchtime=3x`, Apple Silicon.

| Benchmark | before | after |
|---|---:|---:|
| PartialSums | 419.5 | 379.1 (-9.6%) |
| StringOps | 475.2 | 430.0 (-9.5%) |
| StringConcat | 444.6 | 411.1 (-7.5%) |
| JSON | 439.5 | 429.1 (-2.4%) |
| total (19) | 7,755 | 7,619 (-1.7%) |

Allocations are unchanged apart from the cache entries (at most a few per program). Sorting (+1.7%) and ObjectAccess (+1.1%) were within noise in 10 more runs (-0.8% and +0.3%).

Compile cost (`BenchmarkRegOpsCompile`, median of 5): 7.63 → 7.72 µs, 15,064 → 15,560 B, 206 → 212 allocs (`propIC` holds one more pointer).

An entry refers to an object of the Runtime that recorded it, so a Program that outlives that Runtime keeps the object alive. Shape entries already do the same with shapes.

Tests:
- `TestTmplICDifferential`: 18 scripts give the same result with the two switches on and off. 16 of them change `Math`, `JSON`, `Object` or the global object after the caches have warmed up: assignment, `delete`, `defineProperty` (accessor and read-only), `Object.assign`, `Reflect.set`, `Object.freeze`, `setPrototypeOf`, global assignments and `var` declarations, and `eval`. The other two cover strings of every representation (ASCII, Unicode, surrogate pairs, a lone surrogate, concatenations) and a getter on `Object.prototype.length`.
- `TestTmplICSharedProgram`: a Program shared by two Runtimes whose `Math` objects have the same `propGen` never reads the other Runtime's entry.
- `TestTmplICRecorded`: a warm `Math.sqrt` / `Math.PI` site holds `Math` at its current `propGen`.

Five deliberately introduced bugs were caught: no `propGen` check, no object identity check, no bump in `setOwnStr` or in `deleteStr`, and the UTF-8 length instead of the UTF-16 length. One more (accepting accessors) gives the same behaviour, because an accessor's value is always empty. Test262: 0 failed.

The pass on the `vm.run` loop that was planned as the twenty-seventh becomes the next one.
