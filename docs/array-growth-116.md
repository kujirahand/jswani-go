# Array growth and copying (#116)

[日本語](array-growth-116-ja.md)

For dense capacities from 2,048 through 1,048,575, grow by 50% rounded up
to 512 slots when the requested length fits within 1.5 times the old capacity.
Other reallocations retain append. Check sparse migration before spare capacity.
Expose exactly the requested length and preserve zero-valued holes.

At 100,000 sequential writes, unrounded 1.5x growth starting at capacity
1,024 left 32,720 slots unused. The chosen policy reduced unused slots from
17,760 to 7,520, allocations of backing storage from 28 to 22, and copied
slots from 439,953 to 211,601. With stride four the corresponding values were
17,763 → 7,523, 27 → 21 and 440,434 → 212,100. Estimate copies by replaying
indices outside the timer and summing lengths before reallocations.
Other stopping points may retain more unused slots than before. Spare space
immediately after this growth is bounded by half the old capacity plus 511.

## Measurements

Apple M4, one Go CPU, medians of three alternating pairs against bda3ee1.
The first three rows use the same BenchmarkArrayGrowth on both builds with
20 iterations. The remaining rows use ./benchmarks with one iteration.
Single allocation figures indicate equal medians.

| Workload | Before ms | After ms | Change | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| Push | 14.316 | 15.408 | +7.62% | 8924720 → 5107248 | 36 → 30 |
| Index | 7.146 | 6.170 | -13.65% | 8924289 → 5106817 | 34 → 28 |
| Stride | 2.916 | 2.020 | -30.71% | 8933009 → 5115537 | 33 → 27 |
| BinaryTrees | 536.35 | 541.57 | +0.97% | 172697392 | 1349124 |
| FannkuchRedux | 258.15 | 253.75 | -1.70% | 14568 | 127 |
| Mandelbrot | 170.48 | 168.89 | -0.93% | 4672 | 23 |
| NBody | 400.67 | 391.58 | -2.27% | 24424 | 210 |
| NSieve | 353.46 | 343.98 | -2.68% | 36466920 | 352 |
| PartialSums | 348.18 | 335.13 | -3.75% | 23856 | 199 |
| Recursive | 318.87 | 310.69 | -2.57% | 396792 | 42 |
| SpectralNorm | 389.64 | 392.97 | +0.85% | 123512 | 157 |
| StringConcat | 613.40 | 566.79 | -7.60% | 210838024 → 162996456 | 1677231 → 1676991 |
| StringOps | 541.31 | 508.85 | -6.00% | 179265616 → 179180888 | 1089389 → 1089367 |
| StringRegexp | 630.51 | 643.75 | +2.10% | 596919008 → 596944440 | 4432126 → 4432133 |
| ObjectAccess | 448.43 | 448.95 | +0.12% | 142022528 → 142030720 | 975840 |
| Sorting | 414.20 | 405.40 | -2.13% | 6014808 | 53054 |
| ArrayOps | 688.89 | 623.71 | -9.46% | 316969248 → 275820816 | 2186930 → 2186837 |
| StringLarge | 707.23 | 748.42 | +5.82% | 736038976 → 735754952 | 77562 → 77492 |
| JSON | 539.70 | 558.54 | +3.49% | 397290480 → 397315008 | 3439210 |
| Closure | 694.67 | 690.83 | -0.55% | 615890096 | 3076900 |
| MapSet | 657.66 | 670.11 | +1.89% | 175657704 | 2444103 |
| AsyncPromise | 644.93 | 648.64 | +0.58% | 1059123168 → 1059123136 | 9439577 |

ArrayOps was faster in all three pairs and allocated about 13% fewer bytes.
The sum of 19 medians was 9,356.73 → 9,252.55 ms (−1.11%). Push alone
allocated about 43% fewer bytes, but a repeat with seven alternating pairs
of 60 iterations measured 14.399 → 14.929 ms (+3.68%, faster in three pairs).
The memory savings and ArrayOps improvement favor adoption, with a possible
slowdown for push-heavy workloads.
