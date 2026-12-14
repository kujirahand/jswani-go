# Stage E: fixed temporary registers for numeric expression trees (#90)

[日本語](stage-e-registers-ja.md)

[Numeric block interaction and default decision (#119)](stage-e-blocks-119.md)

For the production changes and execution/compilation measurement summary, see
[Issue 91](issue91-optimizations.md).

This is the first increment of Stage E, not a general register allocator for the
whole VM. It extends the existing numeric expression path. The compiler plans a
fixed window of activation-local scratch registers from the expression tree, then
emits into that window. For example, `(x * 2) - (20 / y + 3)` needs two live
temporary registers instead of three. An immediate arithmetic instruction names
its input register, literal operand, and destination register directly. Binding
allocation can still fuse an eligible numeric local read or write into this
instruction. Binary operations with two non-immediate inputs keep the existing
numeric instructions.

The compiler only selects trees made from identifiers, Number literals, unary
`+`/`-`, and binary `+`, `-`, `*`, `/`, with at least one immediate.
Other trees still use the existing compiler path. Reads and coercions remain in
JavaScript evaluation order; only materialization of a side-effect-free literal
is removed. Non-Number values use the existing generic arithmetic operations;
`+` still concatenates strings, BigInt mixing still throws, and reads through a
lexical binding still enforce the TDZ. This change does not move values across
statement, branch, call, or suspension boundaries.

## Reproduce

The experimental compiler path is **off by default**. Set
`JSWANI_STAGE_E=1` before starting a process to enable it:

```sh
JSWANI_STAGE_E=1 go run ./cmd/jswani benchmarks/mandelbrot.js
go test ./jswani -run '^TestStageE'
go test -tags jswani_opcount ./jswani -run '^TestStageEMandelbrot$' -v
```

The instrumentation test checks the real Mandelbrot fixture's result and
execution, not just static bytecode. Both modes produce checksum `274590562`.
The Stage E operation executes 4,245,842 times and total instruction dispatches
fall from 67,916,128 to 63,650,286 (−6.28%). Instrumented results are not used
for wall-time measurements. For an A/B comparison, compile once and alternate
the environment variable before each invocation:

```sh
cd benchmarks/compare
go test -c -o /tmp/jswani-compare.test
JSWANI_STAGE_E=0 /tmp/jswani-compare.test -test.run '^$' -test.bench '^BenchmarkMandelbrot$' -test.benchtime=1x -test.benchmem -bench-engines=jswani,quickjs
JSWANI_STAGE_E=1 /tmp/jswani-compare.test -test.run '^$' -test.bench '^BenchmarkMandelbrot$' -test.benchtime=1x -test.benchmem -bench-engines=jswani,quickjs
```

Fewer VM dispatches do not by themselves establish lower wall time or
performance parity with the QuickJS interpreter.

### Measured first slice

Linux amd64 (EPYC 9V74), Go 1.27.3, one pinned CPU, GOMAXPROCS=1. Nine
alternating ON/OFF pairs, one iteration per run; QuickJS interpreter (no JIT)
medians from five separate runs. All 19 benchmark fixture outputs matched
QuickJS with Stage E enabled.

| Fixture | jswani OFF median | jswani ON median | Median paired time change | QuickJS median |
| --- | ---: | ---: | ---: | ---: |
| Mandelbrot | 677.71 ms | 640.85 ms | −6.01% | 169.35 ms |
| NBody | 1,103.75 ms | 1,089.55 ms | −0.25% | 175.09 ms |

Mandelbrot ran faster in six of nine pairs; individual pairs ranged from
−32.5% to +30.3%. Both fixtures kept the same allocations per run. A separate
compile-only corpus benchmark observed 4.70 ms OFF vs 5.71 ms ON (five runs
each, noisy). This is not sufficient evidence to change the default. In
particular, the median Mandelbrot run still took 3.78× the QuickJS time.
