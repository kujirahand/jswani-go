# Issue #90, round 28: VM dispatch loop

[日本語版](vm-loop-round28-ja.md)

The target was lower dispatch overhead **without** changing the bytecode,
interrupt timing, or profiling. This is separate from stage E's compiler work.

## Experiments

- **Unsigned-only bounds check (rejected on correctness):** loading
  `vm.prg.code` before rejecting a negative PC panics in the PartialSums
  benchmark. A native function such as `Array.prototype.map` can call back into
  JavaScript; on return to the native frame the VM can see a negative PC and a
  nil active program. The original signed short-circuit protects this path.
- **Guarded chunked loop:** check for a nil program before the unsigned bounds
  check, run up to 101 dispatches per outer iteration, and poll the profiler
  at the start of each chunk. The old countdown polls at the first dispatch and
  every 101 thereafter, not every 100. The interrupt check stays before each
  dispatch, with error construction and stack capture in a cold helper.
- **Signed split:** leave the profiler countdown unchanged, move interrupt error
  construction into a helper, and return immediately on a negative PC before
  loading the program's code. Check the upper bound, then fetch one instruction
  and use it for both counting and dispatch. The program and code are reloaded
  on every iteration because calls and returns can replace them.

- **Cold interrupt helper only:** keep the countdown, bounds expression and
  dispatch unchanged; handle the observed interrupt with the same helper plus
  an explicit return, and return directly on a failed bounds check.

The profiler's own dispatch loop was left unchanged in all variants. On
amd64 with Go 1.27.3, both the original and safe candidates already eliminated
Go's implicit slice bounds check; removing it was not a source of speedup.

## Results

On Linux amd64 (AMD EPYC 9V74), each comparison used one pinned logical
CPU and alternated base/candidate order. The table shows the median paired
wall-time change (negative is faster) and how often the candidate was faster.
The geometric mean is across the measured cases in each column.

| Benchmark | Guarded chunked (9 pairs) | Signed split (9 pairs) | Cold helper (5 pairs) |
|---|---:|---:|---:|
| FannkuchRedux | +5.1% (4/9) | +0.3% (4/9) | +6.5% (2/5) |
| Mandelbrot | +9.5% (4/9) | -1.3% (5/9) | — |
| NBody | +21.9% (4/9) | -3.8% (5/9) | — |
| NSieve | +17.3% (3/9) | -6.9% (6/9) | — |
| ObjectAccess | -0.5% (5/9) | +9.0% (3/9) | +9.9% (2/5) |
| PartialSums | +9.9% (4/9) | +1.5% (4/9) | -9.7% (3/5) |
| Recursive | -3.2% (5/9) | +7.3% (3/9) | +3.9% (2/5) |
| SpectralNorm | -7.6% (5/9) | -2.7% (5/9) | — |
| Geomean | +6.1% | +0.3% | +2.4% |

Individual timings varied substantially on this shared host. None of the
candidates demonstrated a broad, repeatable improvement, so no hot-loop
change is enabled. Keep regression tests for program switches, native
re-entry, generator resume, exceptions, PC termination, and interruption
before the next instruction.

## Reproduce

Use main at `95996b2`, Go 1.27.3, and build the base and each variant in
`benchmarks/compare` with `go test -c -o /tmp/round28-<variant>.test`.
Run these same benchmark names for each binary, alternating which binary goes
first and keeping both on the same isolated CPU where possible:

```sh
taskset -c "$CPU" /tmp/round28-base.test \
  -test.run '^$' -test.bench '^Benchmark(FannkuchRedux|Mandelbrot|NBody|NSieve|ObjectAccess|PartialSums|Recursive|SpectralNorm)$' \
  -test.benchtime=1x -test.cpu=1 -test.benchmem -bench-engines=jswani
```

For each workload, use the median of paired candidate/base ratios, not
the ratio of independently computed medians. Keep this comparison separate
from the absolute QuickJS gap: it isolates one change to jswani.
