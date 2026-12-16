# jswani - A Pure Go JavaScript Engine

[日本語版はこちら](README-ja.md)

A JavaScript engine written in Go, developed for [asagao-browser](https://github.com/kujirahand/asagao-browser).

This project is based on [grafana/sobek](https://github.com/grafana/sobek) with various improvements.

In particular, we focus on the following areas:

- Actively adopting the latest JavaScript specifications
- Improving execution speed

## Performance compared with goja

In the latest measurements of the [19 benchmarks](benchmarks/README.md), **jswani is 2.64× faster than goja on geomean** across the suite. The standout result is **Mandelbrot, at 20.67× faster than goja**.

| Metric | vs goja |
|---|---:|
| Geomean (19 benchmarks) | **2.64× faster** |
| Mandelbrot | **20.67× faster** |

Results vary by workload and environment. See [how to reproduce the measurements and which optimizations contributed](docs/stack-fuse.md).

## Highlights of v0.0.4

The fourth release, [v0.0.4](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.4), continues the performance work and adds catchable interrupts:

- **2.64× faster than goja on geomean** across the 19 benchmarks, with **Mandelbrot at 20.67× faster than goja** (see the comparison section above)
- **Catchable, staged interrupts** — a new `InterruptCatchable` path (PR #170, for asagao-browser #814) lets a timed-out script be caught in JavaScript first (soft), escalates through a `finally`-propagating interruption (hard), and only then aborts fatally, so frameworks such as React can restore their internal state instead of being left broken
- **Numeric loop fusion extended** — `arrayStoreLoop` fuses constant array-store loops (#162, PR #163; NSieve −68%) and its numeric-slot stride form (#164, PR #165)
- **Large allocation cuts** — ObjectAccess allocs −91.9% (#160, PR #161), ArrayOps allocs −78.9% and time −25.6% (#156, PR #157), Map/Set allocs −59.3% (#152, PR #153), StringRegexp bytes allocated −41.8% (#168, PR #169)
- **Faster core paths** — JSON time −27% (#154, PR #155), StringOps −33% plus specialised string-method bodies (#150/#158, PRs #151/#159), Closure and constructor entry improvements (#147/#166, PRs #148/#149/#167), and a snapshot fast path for `Array.prototype.sort` on dense arrays (#171, PR #172)

See the [release notes](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.4) for the full list of changes since v0.0.3.

## Highlights of v0.0.3

The third release, [v0.0.3](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.3), is another performance-focused release with no public API changes:

- **More instruction fusion** — `numStackBin` fuses a single-operator numeric assignment on a frame variable (such as `k += i`) from four instructions into one (#122, PR #131): the NSieve instruction count fell 32.2%, with execution time down about 19.5% in VM measurements. Two further patterns, `setElemLocalK` and `loadStackPair` (#133, PR #134), cut executed instructions by a further 21.4% on nsieve and 9.0% on fannkuch-redux
- **Leaner stack, array, native-call and Promise paths** (#133, PR #135) — comparisons, branches and property writes are fused with neighbouring operations, dense-array element stores skip redundant stack work, native calls use a lightweight frame, and internal Promises no longer allocate resolver functions they never expose. Together with the fusion above, the 19-benchmark total is now **about 2.14× goja** (see the comparison section above)
- **A documented benchmark method** (PR #134) — interleaved A/B rounds with order swapping and median-of-ratios reporting, written up in [docs/benchmark-method.md](docs/benchmark-method.md), so small speedups can be told apart from measurement noise
- **Bug fix** — `Array.fromAsync` on sparse arrays now converts holes to `undefined` as the specification requires; the bug was caught by Test262 (PR #135)

See the [release notes](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.3) for the full list of changes since v0.0.2.

## Highlights of v0.0.1

The first release, [v0.0.1](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.1), is out. Compared with the original sobek, its standout points are:

- **Faster execution: 4.26x on Mandelbrot, 1.8x on average across the benchmark suite** — achieved through numeric fast paths, instruction fusion, register-operand instructions, inline caches for property reads, and a hand-written JSON scanner
- **More efficient memory use** — a new value representation (a 16-byte tagged struct instead of an interface) and reduced object/runtime allocations cut total allocations by 73.2%, with individual benchmarks down by as much as 97.6% (Sorting allocs)
- **Latest specifications** — `Array.fromAsync`, async generators, and `for await...of` are supported, with Test262 at **39,243 passes / 0 failures (83.1%)**

Note that some API compatibility with sobek has been lost in the process: `Value` is now a struct, not an interface. See the [migration guide](docs/value-migration.md) for the conversions required, and the [release notes](https://github.com/kujirahand/jswani-go/releases/tag/v0.0.1) for the full list of changes.

Speedup work is ongoing — see Issues [#90](https://github.com/kujirahand/jswani-go/issues/90) and [#91](https://github.com/kujirahand/jswani-go/issues/91).

## License

MIT License (see [LICENSE](LICENSE) for details)
