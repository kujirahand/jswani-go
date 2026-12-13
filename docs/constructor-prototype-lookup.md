# Look up a plain function's prototype once

[日本語](constructor-prototype-lookup-ja.md)

`new C(...)` reads `C.prototype` before creating the instance. For ordinary
JavaScript functions, the own-property getter previously checked whether the
lazy property existed, then looked up the same key again if it did. Reuse the
value from the existence check. A missing property still takes the original
lazy creation path. The code does not cache a property value, skip descriptor
handling, or change the fallback to `Object.prototype` for a non-object value.

On main `95996b2`, a CPU profile of the full BinaryTrees fixture attributed
23.7% of CPU samples (cumulative) to entering plain constructors, and 23.5%
to the named property-write instruction. The allocation profile attributed
99.6% of allocated bytes to plain-object creation; this change does not
address that allocation cost.

## Reproduction

Copy `jswani/constructor_prototype_bench_test.go` into a clean checkout of
the base commit to build the same benchmarks there. Build each checkout with
`go test -c -o /tmp/proto-<variant>.test ./jswani`. Pin both to the same CPU
and swap the order each pair (Go 1.27.3, Linux amd64, AMD EPYC 9V74):

```sh
GOMAXPROCS=1 taskset -c "$CPU" /tmp/proto-<variant>.test \
  -test.run '^$' -test.bench '^BenchmarkPlain(FunctionPrototypeLookup|ConstructorBatch)$' \
  -test.benchtime=600ms -test.benchmem -test.cpu=1
```

For the full BinaryTrees fixture, build the existing comparison harness in
`benchmarks/compare` with `go test -c -o /tmp/binarytrees-<variant>.test`.
Run from that directory with `-test.run '^$' -test.bench '^BenchmarkBinaryTrees$'
-test.benchtime=2x -test.benchmem -test.cpu=1 -bench-engines=jswani`.

## Results

| Measurement | Main median | Changed median | Median paired time change |
| --- | ---: | ---: | ---: |
| Warm own prototype lookup (8 pairs) | 34.39 ns | 19.73 ns | −45.3% |
| Batch of 1,000 instances (11 pairs) | 653.75 µs | 582.82 µs | −11.3% |

The lookup was faster in all 8 pairs (450 ms per benchmark sample, zero
allocations both ways). The constructor batch was faster in 8 of 11 pairs
(600 ms per sample) with substantial variability. The full BinaryTrees
fixture was not a reliable win on the shared host: −8.9% in the first
7 pairs, then +6.8% in a second 13-pair run (2 iterations per sample).
Do not infer a whole-benchmark or QuickJS parity gain from the lookup
benchmark. BinaryTrees produced all seven expected checksum lines, and the
19 comparison fixture outputs still matched the go-quickjs interpreter.

A separate trial with only two inline property slots reduced BinaryTrees
allocation bytes from about 194 MB to 173 MB per run, but displaced the
third property and is not part of this change.
