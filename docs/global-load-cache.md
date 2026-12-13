# Global binding read cache

[日本語](global-load-cache-ja.md)

The cache speeds up reads such as `Math` in `Math.sin(k)`. The compiler already emits direct slot reads for statically resolved locals. Names that can resolve through the global environment remain dynamic because a later script can introduce a global lexical binding with the same name. [Issue #95](https://github.com/kujirahand/jswani-go/issues/95)

## Resolution and invalidation

The compiler emits `loadGlobalCached` for unresolved identifier value reads. A site contains the name and a precomputed table index. Each Runtime lazily allocates a 32-entry cache that sites share by name. Programs remain immutable and can run concurrently in separate Runtimes.

The fast path requires the current stash to be the global stash and the name to resolve to an own property of the default global object. The hash folds in upper bits, and a colliding name can use a second slot in the same pair. A cache entry holds the raw property descriptor or plain value. Replacing or deleting that property invalidates the entry. Global `let` and `const` declarations invalidate the matching entry as soon as the binding exists, before initialization, so reads still enforce the temporal dead zone. `SetGlobalObject` drops the cache.

An intervening stash uses the original scope walk, preserving direct `eval`, `with`, and `Symbol.unscopables`. Own accessors cache only the descriptor. The getter is invoked on each read with the original global object as the receiver; the value it returns is never cached. Inherited properties, missing names, and replacement global objects use ordinary resolution. `typeof` and direct identifier calls keep their existing instructions and unresolved-reference handling.

## Verification

`go test ./jswani -run '^TestGlobalLoadCache'` checks both compiler settings for writes, descriptor changes, deletion and recreation, global declarations, TDZ, dynamic scopes and suspension. It also checks instruction selection and cache population, concurrent use of a shared Program, and Proxy traps after replacing the global object.

`just test-full` runs the full Go suite, including the pinned Test262 suite, with and without the race detector. To count executions of the new instruction, run `go test -tags jswani_opcount -run '^TestOpCounts$' -v ./benchmarks`. The instruction count includes executions that fall back to ordinary resolution.

On the pinned Test262 commit `3af36bec45bd4f72d4b57366653578e1e4dafef7`, the regular and race-enabled suites passed with zero failures among the cases run by the repository's Test262 runner. The instruction ran 3,133,442 times in PartialSums, 720,024 times in NBody and 250,602 times in AsyncPromise.

## Timing

The A/B build uses the same sources in both binaries. The disabled build uses `go test -overlay` to set `enableGlobalLoadCache` to `false` in `jswani/global_load.go`. Build both the `./benchmarks` and `./jswani` test binaries with `go test -c`. Run the suite with `-test.run '^$' -test.bench . -test.benchmem -test.benchtime 250ms -test.cpu 1`, and run `BenchmarkGlobalLoadCache` in the engine test binary with the same options and a 200 ms target. Alternate the order of the two binaries across pairs.

Five A/B pairs on an Apple M4 with Go 1.27.3, using `89dc965` plus the changes for Issue #95. Times are medians in ms/op. Negative changes mean less time.

| Benchmark | Disabled | Enabled | Change |
| --- | ---: | ---: | ---: |
| BinaryTrees | 744.51 | 746.58 | +0.28% |
| FannkuchRedux | 337.22 | 335.86 | −0.40% |
| Mandelbrot | 325.53 | 328.70 | +0.97% |
| NBody | 442.30 | 443.71 | +0.32% |
| NSieve | 431.10 | 445.41 | +3.32% |
| PartialSums | 458.63 | 423.29 | −7.71% |
| Recursive | 395.89 | 395.27 | −0.16% |
| SpectralNorm | 400.94 | 399.93 | −0.25% |
| StringConcat | 681.66 | 672.73 | −1.31% |
| StringOps | 588.02 | 555.54 | −5.52% |
| StringRegexp | 666.70 | 675.22 | +1.28% |
| ObjectAccess | 543.29 | 544.19 | +0.17% |
| Sorting | 641.59 | 644.85 | +0.51% |
| ArrayOps | 719.80 | 704.11 | −2.18% |
| StringLarge | 736.42 | 720.33 | −2.18% |
| JSON | 632.09 | 630.37 | −0.27% |
| Closure | 778.89 | 784.91 | +0.77% |
| MapSet | 737.04 | 728.92 | −1.10% |
| AsyncPromise | 741.61 | 738.73 | −0.39% |
| Sum of medians | 11,003.22 | 10,918.67 | −0.77% |

A same-binary follow-up alternated five pairs with two runs per setting in each pair. NSieve executed 98 `loadGlobalCached` instructions. Its separate medians were 454.70 and 464.68 ms/op (+2.19%), and the median of the changes between the two means within each pair was −0.15%. StringRegexp and Sorting were effectively flat by separate medians, and StringOps took 1.50% less time. These measurements leave the NSieve regression criterion inconclusive.

The microbenchmarks execute 20,000 reads per operation after warm-up. `Collision` alternates two names that occupy the same cache index.

| Path | Disabled (ms/op) | Enabled (ms/op) | Change |
| --- | ---: | ---: | ---: |
| Warm data property | 0.3945 | 0.1688 | −57.21% |
| Repeated collisions | 0.3882 | 0.4027 | +3.74% |
| Accessor | 1.8124 | 1.8452 | +1.81% |
| `with` | 1.9176 | 1.8027 | −5.99% |

Allocations per operation matched in all four warm microbenchmarks. A Runtime takes one additional allocation (1,152 bytes on this platform) when it first caches a property. This appears in cold benchmarks such as PartialSums (261 → 262 allocs/op).

The separate three-engine run (`just bench comparison.csv 250ms`) completed all 57 measurements. PartialSums took 409.7 ms/op in jswani, 763.9 ms/op in goja and 78.6 ms/op in quickjs.

## Collision and accessor follow-up (2026-12-13)

Measured on Linux amd64 (AMD EPYC 9V74), Go 1.27.3, pinned to one CPU. Each operation makes 20,000 reads: a data property, colliding names `a` and `A`, a getter, or a name inside a `with` scope. Compiled the enabled and disabled versions in the same binary, warmed separate runtimes, and alternated the order for nine pairs. The table reports the median within-pair time change (negative is faster). Warm allocations and allocated bytes matched in each case; initial cache allocation still has a cost.

| Path | Before (`b8fe5b9`) | With the collision/accessor fix |
| --- | ---: | ---: |
| Data property | −50.89% | −47.51% |
| Collision | +11.08% | −55.62% |
| Accessor | +5.40% | −13.57% |
| `with` | −7.86% | −6.98% |

Every corrected collision pair was faster. Some accessor pairs were slower, so its median should not be cited as a stable gain. Regression tests cover invalidating a secondary entry, deletion followed by inheritance or redefinition, global lexical shadowing, and getters that replace their own property.

## Follow-up on the 19 production benchmarks

Using the same Go version and Linux environment as above, we compiled each workload with and without the cache in the same binary, warmed separate runtimes, and timed one run per side in seven alternating-order pairs. The table reports the median within-pair wall-time ratio as a percentage change. The geometric mean across the 19 medians is **-1.80%**.

| Benchmark | Enabled vs. disabled |
| --- | ---: |
| array-ops | -0.48% |
| async-promise | -8.94% |
| binary-trees | -11.48% |
| closure | -1.72% |
| fannkuch-redux | -8.35% |
| json | +2.06% |
| mandelbrot | +0.41% |
| map-set | +7.15% |
| n-body | +6.05% |
| nsieve | -3.71% |
| object-access | +6.88% |
| partial-sums | -14.48% |
| recursive | +4.34% |
| sorting | -9.68% |
| spectral-norm | +3.42% |
| string-concat | -9.32% |
| string-large | -14.09% |
| string-ops | +16.82% |
| string-regexp | +7.89% |

A separate 11-pair run measured PartialSums at -9.24% and NSieve at -1.39%. NSieve timing also fluctuated with both sides disabled. The instruction counts were 98 cache-load instructions in NSieve and 3,133,442 in PartialSums. We rechecked the main initially slower cases in ABBA / BAAB blocks, averaging two runs per side.

| Recheck | Pairs | Enabled vs. disabled |
| --- | ---: | ---: |
| json | 7 | -2.56% |
| map-set | 12 | +1.98% |
| n-body | 12 | -3.00% |
| object-access | 5 | +1.12% |
| recursive | 9 | -1.84% |
| spectral-norm | 5 | -1.70% |
| string-ops | 5 | -5.88% |
| string-regexp | 5 | -7.76% |

StringRegexp executes only three affected instructions; its disabled/disabled control showed within-pair wall-time changes from -8.33% to +22.81%. Individual timing ratios are observations on this machine, not guaranteed improvements or regressions on other systems.
