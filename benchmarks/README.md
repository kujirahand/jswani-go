# Benchmarks

[日本語](README-ja.md)

This folder contains a benchmark suite for the speed work tracked in Issue #5
(created in Issue #6). It consists of classic, well-known benchmark algorithms
written as standalone, deterministic JavaScript programs, plus a Go harness
(`benchmark_test.go`) that runs them as Go benchmarks. Each program is
calibrated to take roughly **500 ms/op** on current `jswani`.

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
| `spectral-norm.js` | Spectral norm of an infinite matrix (n = 260) | Computer Language Benchmarks Game |
| `string-concat.js` | String building: `+=`, `join`, template literals, `repeat`, `concat` | Original (this suite) |
| `string-ops.js` | String methods: split/join, replace, indexOf, slice, case, trim, charCodeAt, startsWith | Original (this suite) |
| `string-regexp.js` | RegExp over 5000 log lines: test, exec, match, replace, split, search | Original (this suite) |
| `object-access.js` | Property access, method calls, `in`/hasOwnProperty, add/delete, keys/values/entries, for-in | Original (this suite) |
| `sorting.js` | Quick/merge/heap/insertion sort plus built-in `sort` | Original (this suite) |
| `array-ops.js` | Array methods: push/pop, map/filter/reduce, slice/splice, concat, flat, join, reverse, fill | Original (this suite) |
| `string-large.js` | Operations on one ~700000-character string: indexOf, includes, split, replace, match, slice | Original (this suite) |
| `json.js` | `JSON.stringify` / `JSON.parse` round trips of 5000 records (~1 MB) | Original (this suite) |
| `closure.js` | Lexical scope (`let`/`const`), closures, upvalue reads/writes, currying, callbacks | Original (this suite) |
| `map-set.js` | ES6 `Map` (int/string/object keys) and `Set` operations | Original (this suite) |
| `async-promise.js` | `async`/`await`, `Promise.resolve`/`.then` chains, `Promise.all`, `Promise.race` | Original (this suite) |

Every program is wrapped in an IIFE so it can be re-run in the same runtime.
Each one assigns its result to `globalThis.__result` and prints it with
`console.log` when `console` is defined. The expected result, when known, is
written in the header comment of each file.

## Running

Run all benchmarks from the repository root:

```sh
go test -bench . -benchmem -run '^$' ./benchmarks
# or, using the justfile (runs jswani/goja/quickjs with -benchtime=1s,
# live progress, bar charts, awards, and writes bench.csv & bench.md):
just bench
# thorough run with -benchtime=10s:
just bench-long
# customize output file or benchtime:
just bench bench.csv 5s
# re-render the colorful report from an existing bench.csv:
just bench-show bench.csv
```

Run the smoke test (every program runs once without error):

```sh
go test ./benchmarks
```

Run a single program with the CLI:

```sh
go run ./cmd/jswani benchmarks/n-body.js
```

## Comparing with goja and go-quickjs

The `compare/` subdirectory is a separate Go module that runs the same
programs on jswani, on goja (github.com/dop251/goja) and on go-quickjs
(github.com/go-quickjs/go-quickjs, a pure-Go reimplementation of
QuickJS-NG), side by side:

```sh
cd benchmarks/compare
go test -bench . -benchmem -run '^$' .
```

It is a separate module so the main module depends on neither goja nor
go-quickjs. The smoke test in that module also checks that all three
engines produce the same `__result` for every program.

### Selecting engines (Issue #29)

By default all three engines run. Select a subset without writing a
`-bench` regex, either with the `BENCH_ENGINES` environment variable or
with the `-bench-engines` flag (the flag wins). Accepted names are
`jswani`, `goja`, `quickjs` (`go-quickjs` is an alias) and
`quickjs-jit`; an unknown name is an error. The smoke test honours
the same selection.

```sh
BENCH_ENGINES=jswani,goja go test -bench . -benchmem -run '^$' .
go test -bench . -benchmem -run '^$' . -bench-engines=jswani
```

`quickjs` is always the interpreter with **no JIT optimisation**
(the runtime is created without `WithJIT`), so the no-JIT state can
be measured and checked on its own; it is part of the default set.
`quickjs-jit` is opt-in: it enables go-quickjs's experimental JIT
and only compiles natively in builds with `-tags quickjs_jit` on
supported platforms — in other builds it falls back to the
interpreter and the harness logs a warning saying so.

```sh
BENCH_ENGINES=quickjs,quickjs-jit go test -tags quickjs_jit -bench . -benchmem -run '^$' .
```

Note that selection is at run time: the compare module still compiles
all engines. To measure jswani alone without building the compare
module at all, use the `./benchmarks` package above.

## CSV output (Issue #29)

`tools/benchcsv` converts `go test -bench` text output into CSV with
the columns `benchmark,engine,iterations,ns_per_op,b_per_op,allocs_per_op,measured_at,git_revision`,
so results can be accumulated and compared over time:

```sh
# jswani only (no compare-module build):
just bench-csv bench.csv
# all engines / selected engines:
just bench-compare-csv bench-compare.csv
BENCH_ENGINES=jswani,goja just bench-compare-csv bench-compare.csv
# or by hand:
go test -bench . -benchmem -run '^$' ./benchmarks | go run ./benchmarks/tools/benchcsv -o bench.csv
```

Compare two CSV files to spot allocation regressions (rows whose
`allocs/op` grew by more than the threshold, 5% by default, are
flagged; add `-fail-on-regression` to exit non-zero):

```sh
just bench-diff before.csv after.csv
go run ./benchmarks/tools/benchcsv diff -threshold 10 before.csv after.csv
```
