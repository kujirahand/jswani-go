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

Every program is deterministic and self-contained. Each one stores its
result in `globalThis.__result` and prints it when `console` is available,
so a program can also be run directly:

```
go run ./cmd/jswani benchmarks/n-body.js
```

All eight programs were verified to produce output identical to Node.js
v24 (2026-12-11), including the published n-body energies and the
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
| BinaryTrees | 176,379,216 | 73,937,660 | 953,656 |
| FannkuchRedux | 300,955,741 | 695,246 | 86,050 |
| Mandelbrot | 259,053,356 | 45,673,836 | 5,708,880 |
| NBody | 278,167,738 | 32,460,040 | 4,055,790 |
| NSieve | 220,351,991 | 49,466,865 | 2,095,425 |
| PartialSums | 92,521,490 | 10,566,524 | 1,319,750 |
| Recursive | 71,313,341 | 469,739 | 32,571 |
| SpectralNorm | 273,783,342 | 28,549,414 | 3,554,171 |

Absolute numbers depend on the machine; what matters for Issue #5 is the
relative change on the same machine. Save the output before a change
(`go test -bench . -benchmem -run '^$' ./benchmarks > before.txt`) and
compare afterwards, e.g. with `benchstat before.txt after.txt`.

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
