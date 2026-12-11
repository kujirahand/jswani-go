# Benchmarks

This folder contains a benchmark suite for the speed work tracked in Issue #5
(created in Issue #6). It consists of classic, well-known benchmark algorithms
written as standalone, deterministic JavaScript programs, plus a Go harness
(`benchmark_test.go`) that runs them as Go benchmarks.

## Programs

| File | Algorithm | Known from |
| --- | --- | --- |
| `binary-trees.js` | Allocate and walk many binary trees | Computer Language Benchmarks Game |
| `fannkuch-redux.js` | Pancake flipping over permutations (n = 8) | Computer Language Benchmarks Game |
| `mandelbrot.js` | Mandelbrot set, byte checksum instead of PBM output | Computer Language Benchmarks Game |
| `n-body.js` | Jovian planet N-body simulation | Computer Language Benchmarks Game |
| `nsieve.js` | Sieve of Eratosthenes | SunSpider (`access-nsieve`) |
| `partial-sums.js` | Nine partial sums series | SunSpider (`math-partial-sums`) |
| `recursive.js` | Ackermann, Fibonacci, Takeuchi | SunSpider (`controlflow-recursive`) |
| `spectral-norm.js` | Spectral norm of an infinite matrix (n = 100) | Computer Language Benchmarks Game |

Every program is wrapped in an IIFE so it can be re-run in the same runtime.
Each one assigns its result to `globalThis.__result` and prints it with
`console.log` when `console` is defined. The expected result, when known, is
written in the header comment of each file.

## Running

Run all benchmarks from the repository root:

```sh
go test -bench . -benchmem -run '^$' ./benchmarks
# or, using the justfile:
just bench .
```

Run the smoke test (every program runs once without error):

```sh
go test ./benchmarks
```

Run a single program with the CLI:

```sh
go run ./cmd/jswani benchmarks/n-body.js
```

## Comparing with goja

The `compare/` subdirectory is a separate Go module that runs the same
programs on jswani and on goja (github.com/dop251/goja), side by side:

```sh
cd benchmarks/compare
go test -bench . -benchmem -run '^$' .
```

It is a separate module so the main module does not depend on goja.
