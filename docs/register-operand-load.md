# Register-operand slot reads

[日本語](register-operand-load-ja.md)

For the production changes and a summary of the measurements, see
[Issue 91](issue91-optimizations.md).

This follow-up to [#91](https://github.com/kujirahand/jswani-go/issues/91) keeps the
existing VM and instruction stream. In `regSrc.get`, the operand kind determines
an offset, then all frame-based reads share a single slot access. Constants and
missing arguments still return directly. An empty slot still causes the original
instruction to handle the uninitialised binding.

On Linux amd64 (AMD EPYC 9V74, Go 1.27.3), `regSrc.get` accounted for 14.36% of
flat CPU samples in FannkuchRedux on `7d43dc7`. Seven alternating baseline/spike
pairs, each with two timed iterations per side on one pinned CPU, produced these
median within-pair time changes:

| Benchmark | Time change | Faster pairs |
| --- | ---: | ---: |
| FannkuchRedux | −9.8% | 6/7 |
| NSieve | −9.8% | 7/7 |

B/op and allocs/op matched in every pair. This is a targeted result, not a
claim about the full suite. To repeat it, build `./benchmarks` with
`go test -c` from the baseline and candidate, and alternate the binaries with
`-test.run '^$' -test.bench '^(BenchmarkFannkuchRedux|BenchmarkNSieve)$' -test.benchtime=2x -test.benchmem -test.cpu=1`.
