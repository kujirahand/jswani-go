# Combining Stage E and numeric blocks (#119)

[日本語](stage-e-blocks-119-ja.md) · [Stage E design](stage-e-registers.md) · [Assignment fusion](numeric-chains.md)

## Decision

**Keep the current default (01).** Retain Stage E as an opt-in experiment with
unit coverage and output comparisons against numeric blocks. Revisit the
default once blocks can consume immediate operations or the compiler can
avoid Stage E where it prevents fusion. Compare runtime and allocations
against the default and check that Mandelbrot and PartialSums keep their
fused assignment sequences.

## Method

Commit 7d417e5, Apple M4, Go 1.27.3 darwin/arm64, GOMAXPROCS=1.
The first digit sets JSWANI_STAGE_E and the second JSWANI_NUMERIC_BLOCKS.
One enables the feature and zero disables it. Run the same timing binary
in fresh processes for four rounds, placing each configuration in each
position once. Execution uses one iteration per sample, excluding compilation
and Runtime creation. Execution columns sum per-program medians over 19 scripts.
Compilation columns show medians per suite of 19 scripts across samples of
100 iterations, excluding source loading. Allocation figures are cumulative.
Peak memory was not measured.

| Mode | Run ms | Run B/op | Run allocs/op | Instructions | Compile ms | Compile B/op | Compile allocs/op |
|---|---:|---:|---:|---:|---:|---:|---:|
| 00 | 9,129.57 | 3,775,626,420 | 30,064,826.5 | 833,135,730 | 1.8583 | 1,960,744 | 29,891 |
| 10 | 9,007.01 | 3,775,668,796 | 30,064,831 | 805,428,499 | 1.8342 | 1,959,420 | 29,825 |
| 01 | 9,046.28 | 3,775,541,100 | 30,064,804 | 744,634,216 | 1.9662 | 2,117,966 | 31,614 |
| 11 | 9,094.00 | 3,775,540,860 | 30,064,805 | 777,273,964 | 1.9558 | 2,108,792.5 | 31,406 |

Stage E alone (10) led the default (01) by 39.27 ms in the 19-script sum.
StringOps alone measured 472.87 vs 592.83 ms despite identical counts for
every instruction and zero executions of both features. As a sensitivity
check, excluding that one script reverses the ranking at 8,534.14 ms for
10 and 8,453.45 ms for 01. Keep all 19 results and avoid basing a default
change on the small gap. Adding Stage E to the default increased the sum by
0.53% and shortened compilation by 0.53%.

## Execution time (ms)

The last column measures the effect of adding Stage E to the default.
Positive values indicate a slowdown.

| Benchmark | 00 | 10 | 01 | 11 | 11 vs 01 |
|---|---:|---:|---:|---:|---:|
| BinaryTrees | 535.84 | 521.18 | 526.57 | 527.67 | +0.21% |
| FannkuchRedux | 252.43 | 252.17 | 251.35 | 255.17 | +1.52% |
| Mandelbrot | 286.07 | 281.56 | 173.26 | 243.08 | +40.30% |
| NBody | 393.54 | 389.58 | 388.64 | 385.69 | -0.76% |
| NSieve | 321.75 | 328.30 | 321.59 | 320.16 | -0.44% |
| PartialSums | 391.89 | 369.57 | 333.12 | 366.18 | +9.92% |
| Recursive | 309.60 | 309.30 | 308.15 | 308.72 | +0.19% |
| SpectralNorm | 383.83 | 374.65 | 386.04 | 374.23 | -3.06% |
| StringConcat | 519.07 | 520.70 | 525.66 | 526.21 | +0.11% |
| StringOps | 530.14 | 472.87 | 592.83 | 585.63 | -1.22% |
| StringRegexp | 620.97 | 623.09 | 617.98 | 623.40 | +0.88% |
| ObjectAccess | 445.65 | 451.23 | 451.77 | 448.02 | -0.83% |
| Sorting | 421.75 | 410.70 | 399.34 | 413.07 | +3.44% |
| ArrayOps | 648.33 | 640.82 | 652.58 | 632.90 | -3.02% |
| StringLarge | 582.41 | 576.00 | 591.15 | 593.78 | +0.44% |
| JSON | 537.80 | 537.45 | 554.14 | 540.56 | -2.45% |
| Closure | 685.66 | 693.61 | 703.60 | 685.66 | -2.55% |
| MapSet | 636.41 | 632.84 | 643.98 | 643.48 | -0.08% |
| AsyncPromise | 626.46 | 621.38 | 624.52 | 620.40 | -0.66% |

## Coverage and instruction counts

A separate instrumented build produced identical `__result` strings across
all four configurations for each of the 19 programs. Rows show scripts
that executed either instruction. Totals cover all 19. E counts executions
of stageEImmediate (identical for 10 and 11), B counts executions of
numericBlock. Splitting a block can increase the number of block executions.

| Source | E | B 01 | B 11 | Total 00 | Total 10 | Total 01 | Total 11 |
|---|---:|---:|---:|---:|---:|---:|---:|
| array-ops.js | 1,300,000 | 0 | 0 | 35,442,537 | 34,142,537 | 35,442,537 | 34,142,537 |
| async-promise.js | 416,400 | 0 | 0 | 10,829,181 | 10,412,781 | 10,829,181 | 10,412,781 |
| binary-trees.js | 1 | 0 | 0 | 38,461,911 | 38,461,910 | 38,461,911 | 38,461,910 |
| closure.js | 516,000 | 0 | 0 | 44,035,750 | 43,519,750 | 44,035,750 | 43,519,750 |
| mandelbrot.js | 4,245,842 | 4,065,442 | 7,810,084 | 67,916,133 | 63,650,291 | 16,188,187 | 40,220,039 |
| map-set.js | 1,247,000 | 0 | 0 | 40,913,400 | 39,666,400 | 40,913,400 | 39,666,400 |
| n-body.js | 360,011 | 720,000 | 720,000 | 64,225,317 | 63,865,306 | 61,345,317 | 60,985,306 |
| partial-sums.js | 6,266,880 | 1,566,720 | 783,360 | 62,670,395 | 55,620,155 | 32,902,715 | 54,053,435 |
| recursive.js | 0 | 23 | 23 | 56,702,688 | 56,702,688 | 56,702,619 | 56,702,619 |
| sorting.js | 1,735,737 | 751,423 | 46,249 | 62,585,911 | 60,850,174 | 58,460,092 | 60,572,680 |
| spectral-norm.js | 10,816,000 | 0 | 0 | 75,800,138 | 64,984,138 | 75,800,138 | 64,984,138 |
| TOTAL | 26,903,871 | 7,103,608 | 9,359,716 | 833,135,730 | 805,428,499 | 744,634,216 | 777,273,964 |

[Stage E](../jswani/compiler_stagee.go) emits stageEImmediate, which the
[numeric block builder](../jswani/compiler_numeric_block.go) did not consume
at the time of these measurements (see [Follow-up](#follow-up-209)).
Inspection of the compiled instructions showed the following differences.
PCs are local to the function.

- In [Mandelbrot](../benchmarks/mandelbrot.js#L29-L33), 01 combines assignments
  to tr, ti, zr and zi with the comparison in one block at PCs 57–88 (10 ops).
  In 11, `2.0 * zr` in ti uses an immediate, separating tr (PCs 49–58)
  from the comparison (PCs 70–78).
- In [PartialSums](../benchmarks/partial-sums.js#L35-L39), 01 combines a3–a7 at
  PCs 76–123 (16 ops). In 11, immediate operations for `k + 1.0`, `1.0 / k`
  and related expressions prevent this block from forming.
- SpectralNorm executes no numeric blocks. Immediate operations save
  10,816,000 instructions, supporting continued experimental use of Stage E.

## Tests

With JSWANI_STAGE_E=1, TestNumericBlockChain failed because constants became
immediate operations and expressions such as `a = a * a + 1` were not fused.
The test targets numeric blocks, so it now pins Stage E off.

## Follow-up (#209)

`buildNumericBlock` now consumes stageEImmediate as one block operation, so
immediates no longer split assignment chains. The figures above predate this
change; the remeasurement is recorded in
[stage-e-blocks-209.md](stage-e-blocks-209.md): config 11 now matches
config 01's block counts, executes fewer instructions overall, and no
longer regresses Mandelbrot or PartialSums. The default remains 01.

- The immediate becomes a constant input; `immFirst` selects the operand
  order. A slot source (`srcSlot`) becomes a slot input; a register source
  must already be defined inside the block, otherwise the block is declined.
- With an absorbed store (`store >= 0`) the instruction ends the block at
  `pc + skip`. Otherwise its result defines the destination register and the
  scan skips the absorbed load.
- fuseNumericOps leaves the same `*stageEImmediate` in both the absorbed
  load position and the operator position. Only the first one owns the skip
  count, so a slot-source immediate is consumed only when the next code
  entry is the same instruction.
- Guards are unchanged: on a non-number input the original stream replays
  from the block's first instruction, which for a block starting at an
  immediate is the immediate itself with its generic coercion path.

TestNumericBlockStageEChain checks that the assignment chain, an
immediate-first chain and the Mandelbrot inner loop form merged blocks with
Stage E on. TestNumericBlockStageEDifferential compares results with both
features on and both off, covering strings, valueOf, BigInt, -0, NaN and
Infinity.

## Focused repeat

Medians from five alternating pairs of two iterations per sample.

| Benchmark | 01 ms | 11 ms | Change | Pairs faster in 11 |
|---|---:|---:|---:|---:|
| Mandelbrot | 173.00 | 244.24 | +41.18% | 0/5 |
| NBody | 386.62 | 386.02 | -0.15% | 4/5 |
| PartialSums | 331.92 | 368.40 | +10.99% | 0/5 |
| SpectralNorm | 383.54 | 375.16 | -2.19% | 5/5 |
| Sorting | 396.45 | 406.57 | +2.55% | 1/5 |

## Reproduction

Run in a subshell at the repository root. The dedicated build tag adds
BenchmarkCompileSuite without changing the ordinary 19-program suite.

```sh
d=$(mktemp -d)
go test -tags jswani_compilebench -c -o "$d/time" ./benchmarks
go test -tags jswani_opcount -c -o "$d/count" ./benchmarks
export GOMAXPROCS=1
for k in 00 10 01 11; do
  JSWANI_STAGE_E=${k%?} JSWANI_NUMERIC_BLOCKS=${k#?} JSWANI_OPCOUNT_OUT="$d/$k.tsv" \
    "$d/count" -test.run '^TestOpCounts$' -test.v > "$d/ops$k"
  grep ': result ' "$d/ops$k" > "$d/results$k"
  diff -u "$d/results00" "$d/results$k"
done
i=0
for k in 00 10 11 01  10 01 00 11  01 11 10 00  11 00 01 10; do
  export JSWANI_STAGE_E=${k%?} JSWANI_NUMERIC_BLOCKS=${k#?}
  "$d/time" -test.run '^$' -test.bench '^Benchmark([^C]|C[^o]).*' -test.benchtime=1x > "$d/t$i-$k"
  "$d/time" -test.run '^$' -test.bench '^BenchmarkCompileSuite$' -test.benchtime=100x > "$d/c$i-$k"
  i=$((i+1))
done
for k in 01 11 11 01 01 11 11 01 01 11; do
  JSWANI_STAGE_E=${k%?} JSWANI_NUMERIC_BLOCKS=1 "$d/time" -test.run '^$' \
    -test.bench '^Benchmark(Mandelbrot|PartialSums|SpectralNorm|Sorting|NBody)$' \
    -test.benchtime=2x >> "$d/follow$k"
done
```
