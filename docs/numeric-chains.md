# Fusing consecutive numeric assignments (#114)

[日本語](numeric-chains-ja.md)

When a numeric block ends in a raw slot store, join the immediately following
numeric block. Reads of a written slot use its latest result register. Copies
of computed slots can also join the chain. Comparisons and stack stores may
only terminate it. Chains never cross calls or branches. To bound the interval
between interrupt polls, allow 32 registers and up to 32 writes before the exit.

Guard all inputs before computation, then commit writes in order. On a guard
miss, execute the original first instruction. Interior entries remain available
for branches and fallback, preserving evaluation order when exceptions occur.

## Validation

Checks include the Go suite, numeric block race tests and output comparisons
across jswani, goja and QuickJS on 19 programs. A separate build using
`go test -tags jswani_opcount -run TestOpCounts -v ./benchmarks` showed
31,808,355 → 16,188,187 instructions for Mandelbrot and 36,819,515 → 32,902,715
for PartialSums. The other 17 counts, including NBody (61,345,317), were unchanged.

On Apple M4, alternate binaries built with `go test -c ./benchmarks` before
(7f5d49a) and after the change for five pairs using
`-test.cpu=1 -test.run '^$' -test.bench . -test.benchtime=1x`.
Columns show medians. A single allocation figure indicates equal medians.

| Benchmark | Before ms | After ms | Change | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BinaryTrees | 536.51 | 548.77 | +2.28% | 172697392 | 1349124 |
| FannkuchRedux | 250.04 | 253.91 | +1.55% | 14680 | 128 |
| Mandelbrot | 229.84 | 172.69 | -24.87% | 4672 | 23 |
| NBody | 382.41 | 388.05 | +1.47% | 24424 | 210 |
| NSieve | 333.66 | 344.43 | +3.23% | 36467032 | 353 |
| PartialSums | 335.25 | 350.83 | +4.65% | 23968 | 200 |
| Recursive | 307.18 | 310.48 | +1.07% | 396792 | 42 |
| SpectralNorm | 388.07 | 393.81 | +1.48% | 123624 | 158 |
| StringConcat | 605.40 | 625.31 | +3.29% | 210838056 | 1677231 |
| StringOps | 569.50 | 536.23 | -5.84% | 179266080 → 179265976 | 1089394 → 1089392 |
| StringRegexp | 627.83 | 632.51 | +0.74% | 596918912 → 596920736 | 4432127 → 4432146 |
| ObjectAccess | 446.17 | 452.13 | +1.34% | 142022528 | 975840 |
| Sorting | 399.56 | 401.11 | +0.39% | 6014920 | 53055 |
| ArrayOps | 688.95 | 686.40 | -0.37% | 316969376 | 2186931 |
| StringLarge | 715.53 | 699.95 | -2.18% | 736039200 → 736029016 | 77564 → 77533 |
| JSON | 542.18 | 539.91 | -0.42% | 397290528 → 397290544 | 3439211 |
| Closure | 684.22 | 703.05 | +2.75% | 615890096 | 3076900 |
| MapSet | 697.16 | 693.45 | -0.53% | 210227272 | 2452798 |
| AsyncPromise | 631.36 | 635.26 | +0.62% | 1059123792 → 1059123760 | 9439583 |

The sum of the 19 medians was essentially flat at 9,370.83 → 9,368.27 ms.

A focused repeat with five alternating pairs of three iterations measured
Mandelbrot at 231.28 → 170.10 ms (−26.45%), NBody at 383.53 → 384.90 ms
(+0.36%) and PartialSums at 337.57 → 335.00 ms (−0.76%). Median allocations
were unchanged for all three. The PartialSums slowdown did not recur.
Only Mandelbrot showed a consistent time reduction.
