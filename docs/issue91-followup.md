# Issue 91: integrated measurements and register P0

[日本語](issue91-followup-ja.md)

This is the pre-implementation investigation at `2e940c5`. For the actual engine
changes and newest before/after results, see [production optimisations](issue91-optimizations.md).

## Integrated main results

The sum of the 19 execution medians is **9,640.29 ms for jswani**, 19,193.51 ms
for goja and **3,341.06 ms for go-quickjs**: **2.885x** jswani/quickjs time.
The geometric mean of the 19 time ratios is **3.272x**. This replaces the
pre-merge 2.50x figure for this machine. Identical hardware and conditions with
the older measurement were not established, so this is not evidence of a 15%
regression.
The largest absolute gaps are MapSet, BinaryTrees and StringConcat, together
1,481.82 ms (23.5% of the total 6,299.23 ms gap).

| Benchmark | jswani ms | goja ms | go-quickjs ms | jswani / quickjs | Gap ms |
|---|---:|---:|---:|---:|---:|
| MapSet | 696.55 | 712.10 | 169.44 | 4.11 | 527.11 |
| BinaryTrees | 613.26 | 978.35 | 135.60 | 4.52 | 477.65 |
| StringConcat | 647.00 | 972.90 | 169.94 | 3.81 | 477.06 |
| ArrayOps | 681.22 | 888.96 | 237.23 | 2.87 | 443.99 |
| Closure | 693.64 | 926.96 | 337.79 | 2.05 | 355.85 |
| AsyncPromise | 678.60 | 942.28 | 324.61 | 2.09 | 353.99 |
| StringRegexp | 627.67 | 835.70 | 277.70 | 2.26 | 349.98 |
| StringOps | 532.23 | 968.63 | 182.72 | 2.91 | 349.51 |
| NBody | 387.24 | 1586.21 | 65.22 | 5.94 | 322.02 |
| JSON | 542.81 | 1446.60 | 226.20 | 2.40 | 316.61 |
| PartialSums | 393.32 | 1036.57 | 80.30 | 4.90 | 313.03 |
| SpectralNorm | 384.51 | 940.89 | 73.17 | 5.25 | 311.34 |
| Sorting | 429.85 | 993.59 | 136.19 | 3.16 | 293.65 |
| ObjectAccess | 451.43 | 895.32 | 158.51 | 2.85 | 292.93 |
| StringLarge | 705.06 | 1048.32 | 416.43 | 1.69 | 288.63 |
| Mandelbrot | 315.43 | 1826.13 | 59.27 | 5.32 | 256.16 |
| NSieve | 305.85 | 1071.00 | 80.33 | 3.81 | 225.52 |
| FannkuchRedux | 250.48 | 570.70 | 51.67 | 4.85 | 198.82 |
| Recursive | 304.15 | 552.29 | 158.76 | 1.92 | 145.39 |

Stage E on has a 9,544.59 ms sum of medians (−0.99%). Paired changes are
Mandelbrot **−3.53%** (4/5 pairs faster), NBody **+0.04%** (2/5 faster), and
StringOps **+9.47%** (4/5 slower). Effects vary by workload; retain the default-off
setting. Per-program Stage E samples and memory statistics are in the CSVs.

## Reproduction and scope

Base: main `99668dab83c1c77f04a4735db1cf7ddf9b2819bb`, 2026-12-14.
Apple M4, Darwin arm64, Go 1.27.3, `GOMAXPROCS=1`; CPU affinity was not pinned.
The comparison target is **go-quickjs v0.46.0 without JIT**, not the C QuickJS
engine. Other applications and macOS scheduling remain sources of noise.

Five rounds, three measured iterations per sample, serial processes, alternating
engine order (`jswani,goja,quickjs` and its reverse). Stage E off/on order also
alternates; on runs measure jswani only. Compilation and runtime construction are
excluded from the 19 execution benchmarks. Compilation of all 19 sources is
measured separately. Totals are sums of per-benchmark medians, not a prediction
for an application workload. Geometric ratios give each benchmark equal weight.
Paired changes use the median of the five within-round percentage changes.

```sh
cd benchmarks/compare
go test -c -o /tmp/issue91-compare.test .
cd ../..
python3 benchmarks/experiments/issue91/run.py /tmp/issue91-compare.test docs/measurements/issue91
python3 benchmarks/experiments/issue91/followup.py docs/measurements/issue91
python3 benchmarks/experiments/issue91/summarize.py docs/measurements/issue91
```

Use a fresh output directory when repeating an experiment. The scripts fail on
errors; `summarize.py` ignores incomplete logs. It retains all observations in
[samples.csv](measurements/issue91/samples.csv), with time ranges and medians for
time, bytes and allocation counts in [medians.csv](measurements/issue91/medians.csv).
Each Go benchmark sample also performs the Go benchmark runner's calibration run.
The root `bench.csv` and `bench.md` are independent existing user files.

## BinaryTrees decomposition

The added comparison benchmarks process **32,767 nodes** (a depth-14 tree).
`EmptyConstruct` and `ConstructTwoFields` retain a batch in a JS array, so they
include the array and loop cost. `FirstWrites` prepares fresh empty instances
outside timing; `Overwrite` similarly prepares two-field instances.
`TraverseOnly` prepares the tree outside timing. `BuildOnly` keeps the root alive
without traversing it. `BuildAndTraverse` measures both together.

These are controlled probes, **not additive partitions of the full BinaryTrees
runtime**. Allocation lifetime, GC, recursion depth, shape warming, and array
storage differ. Untimed preparation can still affect subsequent timed GC.
FirstWrites minus Overwrite and ConstructTwoFields minus EmptyConstruct are
diagnostics rather than exact isolated instruction costs.

Historical controls are isolated source archives: `d8266e0` versus main for #111;
for #103, main versus main with **only `regSrc.get`** restored from `8abdb32^`.
The exact restoration is recorded in
[without103.patch](measurements/issue91/without103.patch). Each uses five alternating
pairs with three measured iterations per sample and Stage E off.

## BinaryTrees probe results

| Probe (32,767 nodes) | jswani ms | goja ms | go-quickjs ms | jswani / quickjs |
|---|---:|---:|---:|---:|
| EmptyConstruct | 7.107 | 13.639 | 2.551 | 2.79 |
| ConstructTwoFields | 12.914 | 23.069 | 2.644 | 4.88 |
| FirstWrites | 7.336 | 12.330 | 1.149 | 6.38 |
| Overwrite | 3.907 | 8.909 | 0.857 | 4.56 |
| BuildOnly | 14.167 | 21.139 | 2.867 | 4.94 |
| TraverseOnly | 7.472 | 6.174 | 1.066 | 7.01 |
| BuildAndTraverse | 19.500 | 30.758 | 4.062 | 4.80 |

Build-only is heavier than traversal alone. The first two writes take 7.336 ms,
versus 3.907 ms for overwriting existing fields; constructor batches with writes
also exceed empty-constructor batches substantially. FirstWrites allocates only
664 B / 11 allocations per batch, versus 306 B / 5 for Overwrite: those writes
are expensive even without per-node heap allocation. TraverseOnly is also
7.0x the comparison target, so allocation reduction alone cannot close the gap.
The build/traverse combined time is not the sum of the isolated times.

## Historical controls and compilation

| #111 probe | Before ms | Main ms | Paired median change | Faster pairs |
|---|---:|---:|---:|---:|
| BinaryTrees | 630.182 | 609.563 | −3.59% | 5/5 |
| ObjectAccess | 451.963 | 453.834 | +0.41% | 2/5 |

ObjectAccess's paired changes range from −1.96% to +1.45%; the old +3.9%
regression does **not reproduce consistently**. BinaryTrees falls from 194.26 to
172.68 MB/op (−11.11%); ObjectAccess falls from 147.17 to 141.91 MB/op (−3.57%).
These are a separate A/B campaign, so main times differ slightly from the 19-program
campaign. The control isolates #111, not all changes since `95996b2`.

| #103 probe (only regSrc.get restored in control) | Control ms | Main ms | Paired median change | Faster pairs |
|---|---:|---:|---:|---:|
| FannkuchRedux | 274.454 | 252.186 | −8.57% | 4/5 |
| Mandelbrot | 310.339 | 314.459 | +1.45% | 2/5 |
| NBody | 405.271 | 389.328 | −3.73% | 4/5 |
| NSieve | 318.753 | 301.365 | −5.46% | 5/5 |
| PartialSums | 395.927 | 391.771 | −1.00% | 4/5 |
| SpectralNorm | 390.025 | 389.781 | −1.05% | 3/5 |

FannkuchRedux and NSieve gains reproduce, although the magnitudes differ from
the older −9.8% figures. This is not a claim of universal improvement across six
programs. NBody and SpectralNorm contain individual paired outliers of +50.7%
and +86.4%; use the raw ranges rather than interpreting tiny medians as stable.

Compilation of the **whole 19-source corpus** takes medians of 1.956 ms (jswani),
1.596 ms (goja), and 1.049 ms (go-quickjs). Stage E on is 1.922 ms by separate
medians, with the paired change reported in the raw data. These very short
three-iteration samples are noisy; they do not demonstrate a compilation gain.

## Profiles of the largest absolute gaps

CPU and allocation profiles are separate 10-iteration runs. The unfiltered CPU
profiles contain large `runtime.kevent`/`madvise` samples. The numbers below use
`pprof -focus=jswani.*vm.*run -relative_percentages` to select stacks rooted in
VM execution. **Cumulative percentages overlap and are not wall-time shares.**

- **BinaryTrees:** property writes (`setPropP`) account for 17.28% cumulative,
  returns (`_ret`) 21.30%, `newBaseObject` 9.26%, and write barriers 32.10% of
  VM-rooted samples. `newBaseObject` accounts for 99.82% of sampled allocation
  bytes. Allocation size matters, but context/return work and property writes
  remain clear targets. [CPU](measurements/issue91/profile-BinaryTrees-cpu-vm.txt),
  [allocation](measurements/issue91/profile-BinaryTrees-mem.txt).
- **MapSet:** native builtin calls account for 55.72% cumulative of VM-rooted
  samples. Allocation bytes concentrate in `orderedMap.insert` (55.34%),
  `newArray` (17.75%) and array iterators (13.82%). Map/Set insertion and iterator
  construction are better direct targets than numeric bytecode alone.
  [CPU](measurements/issue91/profile-MapSet-cpu-vm.txt),
  [allocation](measurements/issue91/profile-MapSet-mem.txt).
- **StringConcat:** native calls account for 41.70% cumulative. Allocation bytes
  concentrate in array backing-store expansion (58.14%), concat-string nodes
  (14.85%) and Builder writes (14.85%). Array growth, rope creation and join
  buffers therefore deserve separate experiments.
  [CPU](measurements/issue91/profile-StringConcat-cpu-vm.txt),
  [allocation](measurements/issue91/profile-StringConcat-mem.txt).

## Register P0 scope

[issue91_p0_internal_test.go](../jswani/issue91_p0_internal_test.go) contains
handwritten register bytecode for complete Mandelbrot(400) and NSieve workloads.
Each instruction runs through the existing `vm.run`, including its interrupt
polling. It forwards destinations, fuses loop increments/comparisons, preallocates
the register window, and avoids fusedTmp slot generation/epoch bookkeeping.

`Value` uses the existing Value representation with Number guards. `Raw` uses
direct float64 register reads and writes. Both assume Number locals and fixed
control flow; neither implements general coercion, TDZ, callbacks, exception
locations, suspension, or a compiler transformation. NSieve retains JS Array
allocation, dense-array guards and the ordinary property fallback; it is not a
native Go boolean sieve. Mandelbrot's unreachable partial-byte path is omitted
because 400 is divisible by eight. JS wrappers, function entry/exit and result
formatting are absent from P0; this biases the prototype in its favor.

Both full checksums are verified twice, and the interrupt path is checked.
Execution timing uses ordinary builds; opcounts use a separate instrumented
build and are never used as timing samples. Five P0 rounds alternate
Current/Value/Raw order with its reverse. The 1.5x P0 threshold from #91 is an
experimental decision aid, not a general lower bound or a promise of compiler
performance. P0 has no path into production compilation.

## P0 results and decision

Final results below use the same Array capacity policy as current JS. The first
prototype used `newArrayLength` instead of the integer constructor's
`newArrayOfLength`, accidentally growing NSieve's backing stores repeatedly:
181.88 MB/op instead of 36.46 MB/op. That mismatched campaign is retained under
[p0-unmatched-array-policy](measurements/issue91/p0-unmatched-array-policy/) and
excluded from the CSV summaries. After correcting the prototype, all P0 timing
pairs were rerun. The measured production source was never changed.

| Workload | Current ms | Value registers ms | Raw float registers ms | Paired Current/Value | Paired Current/Raw |
|---|---:|---:|---:|---:|---:|
| Mandelbrot | 291.820 | 284.094 | 139.019 | 1.02x | **2.13x** |
| NSieve | 332.824 | 225.190 | 177.003 | 1.45x | **1.83x** |

Every P0 variant was faster in 5/5 paired comparisons. Raw speedup ranges were
2.04–2.25x and 1.81–2.21x respectively. Speedups are medians of paired ratios,
not ratios of the displayed separate time medians. Current is the JS workload
run by the **P0 test binary**, a separate campaign from the comparison-module
measurements above; its runtime has no console installed.

NSieve's final allocation is 36.460 MB / 291 allocations per P0 operation,
versus 36.464 MB / 318 for Current. Mandelbrot has zero timed allocations for
P0 and 3,512 B / 20 for Current. The large numeric speedups are therefore not
explained by a different sieve-array allocation policy.

| Workload / mode | Executed instructions | Median time / instruction, ns |
|---|---:|---:|
| Mandelbrot / Current | 67,916,128 | 4.30 |
| Mandelbrot / Value | 53,333,078 | 5.33 |
| Mandelbrot / Raw | 53,333,078 | 2.61 |
| NSieve / Current | 52,958,871 | 6.28 |
| NSieve / Value | 29,281,636 | 7.69 |
| NSieve / Raw | 29,281,636 | 6.04 |

Counts fall 21.47% and 44.71%. The ns figures divide whole-workload time by
executed dispatches; they include array work and allocation and are not isolated
handler timings. Value and Raw have identical instruction counts, so representation,
guards and slot access costs matter in addition to dispatch reduction.
[Count log](measurements/issue91/p0-counts.txt).

The **Raw numeric class passes the provisional 1.5x P0 gate on both workloads**.
Value-only registers do not. This supports a next experiment restricted to
provably numeric blocks: entry guards and a fallback to current bytecode,
preallocated typed registers, and differential tests for evaluation order,
exceptions and interrupts. It does **not** establish a benefit for a full VM
migration or replace the missing general compiler analysis. The six numeric
benchmarks account for about 21% of the 19-program execution sum; object/library
work remains a separate priority. Keep Stage E default-off, and pursue property
writes/context handling, Map/Set insertion/iterators and array/string allocation
as independent measured changes.

## Validation

- All 19 outputs agree across the three engines with Stage E off and on; fixed
  BinaryTrees and AsyncPromise completion values also agree. All seven tree
  probes pass twice per engine in both modes.
- P0 produces Mandelbrot checksum `274590562` and NSieve `246208` twice in both
  representations, and observes interrupts through the normal VM loop.
- `go test -short -count=1 ./...`, `go test -short -race -count=1 ./...`, and
  `JSWANI_STAGE_E=1 go test -short -count=1 ./...` pass. **Test262 is excluded**
  by `-short`; this is not a fresh full Test262 validation.
- `go vet ./...` passes in `benchmarks/compare`. At the repository root it
  reports the **pre-existing** `jswani/compiler_fuse.go:105` copy of a `propIC`
  containing `atomic.Pointer`/`noCopy`; the exact expression is present in the
  pinned main commit. This investigation leaves that production-code finding
  open rather than changing the measured baseline.

Raw validation logs are [normal](measurements/issue91/tests-short.txt),
[race](measurements/issue91/tests-race.txt),
[Stage E](measurements/issue91/tests-stage-e.txt), and
[P0](measurements/issue91/p0-validation.txt).
