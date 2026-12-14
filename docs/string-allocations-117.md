# Temporary string allocations (#117)

[日本語](string-allocations-117-ja.md)

Sampled Go alloc_space profiles from one baseline iteration per benchmark
(8edb158), in MiB. A dash means the path did not appear in the samples.

| Workload | String.Concat | Flattening | borrowRunes | Collecting match ranges | Building replacement output |
|---|---:|---:|---:|---:|---:|
| StringConcat | 32.5 | 3 | — | — | — |
| StringOps | 19 | — | 2.16 | 107.32 | 7.59 |
| StringLarge | 1.5 | 0.5 | 2.67 | 383.45 | 173.70 |

- Collect UTF-16 match ranges in chunks and allocate the result array once
  after counting matches. Each chunk holds up to 8,192 integers or one full
  match if larger. Capture counts are fixed per pattern, including absent groups.
- For repeated ASCII matches with a literal ASCII replacement containing no
  dollar signs, compute the exact output length before allocating. Keep the
  incremental path for expansions exceeding both the input length and 1 MiB,
  callbacks, substitutions and Unicode strings.
- Store converted strings in a local array for concat with up to seven arguments.
  Flattening and character conversion accounted for relatively little allocation
  and remain unchanged.

## Measurements

Apple M4, one Go CPU. Medians from three alternating pairs of ./benchmarks
with one iteration per sample. Single allocation figures indicate equal medians.

| Workload | Before ms | After ms | Change | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BinaryTrees | 541.67 | 535.65 | -1.11% | 172697392 | 1349124 |
| FannkuchRedux | 250.55 | 250.41 | -0.05% | 14568 | 127 |
| Mandelbrot | 168.65 | 167.31 | -0.79% | 4672 | 23 |
| NBody | 384.13 | 388.01 | +1.01% | 24424 | 210 |
| NSieve | 313.69 | 331.58 | +5.70% | 36466920 | 352 |
| PartialSums | 335.82 | 333.21 | -0.78% | 23856 | 199 |
| Recursive | 306.71 | 304.62 | -0.68% | 396792 | 42 |
| SpectralNorm | 389.01 | 386.07 | -0.76% | 123512 | 157 |
| StringConcat | 573.24 | 548.52 | -4.31% | 162996456 → 155316440 | 1676991 → 1516991 |
| StringOps | 517.52 | 511.43 | -1.18% | 179265544 → 90042672 | 1089387 → 1086841 |
| StringRegexp | 621.76 | 628.92 | +1.15% | 596944048 → 518601288 | 4432130 → 4431680 |
| ObjectAccess | 451.13 | 449.63 | -0.33% | 142030720 | 975840 |
| Sorting | 413.39 | 404.35 | -2.19% | 6014808 | 53054 |
| ArrayOps | 641.94 | 656.21 | +2.22% | 275820832 | 2186837 |
| StringLarge | 728.87 | 592.62 | -18.69% | 735766496 → 268813664 | 77526 → 74321 |
| JSON | 536.43 | 547.94 | +2.15% | 397315008 → 397314992 | 3439210 |
| Closure | 686.32 | 682.25 | -0.59% | 615890096 | 3076900 |
| MapSet | 658.85 | 660.00 | +0.17% | 175657704 | 2444103 |
| AsyncPromise | 636.96 | 635.83 | -0.18% | 1059123200 → 1059123152 | 9439577 |

The sum of 19 medians fell from 9,156.63 to 9,014.56 ms (−1.55%). A repeat
of StringRegexp with five alternating pairs of two iterations measured
629.95 → 621.98 ms (−1.26%). The initial slowdown did not recur. Retain
the change for lower StringLarge runtime and allocation savings on all
three target workloads. The Go suite, string and regexp race tests, and
three-engine output comparisons on all 19 workloads passed.
