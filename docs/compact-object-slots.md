# Compact property storage for small objects

[日本語](compact-object-slots-ja.md)

In shape mode the shape already describes the number of property slots.
Keep the first three values directly in the object instead of carrying a
slice header that points back into the object. A fourth property allocates
a separate block that holds the next three slots in the same allocation.
After six properties, the overflow buffer grows on demand. Dictionary-mode
storage is unchanged. Dense/sparse array conversion transfers the overflow
pointer, and the inline slots move by value, so inline storage no longer
needs pointer relocation. Deleting a property clears its value without
shrinking the shared overflow: an iterator that began before migration may
still reference the old shape.

The number and order of properties, prototype lookups, and property
attributes are unchanged. The named-property caches still check the
receiver and any prototype shapes before using indices from those shapes.

## Allocation measurements

Go 1.27.3, Linux amd64, AMD EPYC 9V74. Base: `95996b2`. Measurements
exclude VM setup and show Go heap bytes allocated per new object, not live
heap size or process RSS.

| Own string properties | Base B/op | Compact B/op | Allocations/op (both) |
| --- | ---: | ---: | ---: |
| 0, 2, or 3 | 144 | 128 | 1 |
| 4 or 6 | 240 | 208 | 2 |

Reproduce with `go test ./jswani -run '^$' -bench '^BenchmarkPlainObjectSlots$'
-benchmem -count=3`. Copy `jswani/object_layout_bench_test.go` into the base
checkout to run the same microbenchmark there.

## Execution of benchmark fixtures

In seven alternating base/candidate pairs on the same pinned CPU
(`GOMAXPROCS=1`, one iteration per timed sample), the full BinaryTrees
fixture allocated 11.1% fewer bytes. Execution timings are medians of the
paired relative changes, not a claim of parity with QuickJS.

| Fixture | Allocated MB/op (base → compact) | Time change | Pairs faster |
| --- | ---: | ---: | ---: |
| BinaryTrees | 194.28 → 172.70 | -9.3% | 5/7 |
| ObjectAccess | 147.28 → 142.02 | +3.9% | 2/7 |
| Closure | 670.81 → 615.89 | -2.7% | 5/7 |
| MapSet | 215.77 → 210.23 | -4.3% | 4/7 |

Measurements were noisy, particularly ObjectAccess; do not assume a
speedup across all workloads. To repeat, build each variant with
`go test -c -o /tmp/compare-<variant>.test` from `benchmarks/compare`.
From that directory, run each binary with
`-test.run '^$' -test.bench '^Benchmark(BinaryTrees|ObjectAccess|Closure|MapSet)$'
-test.benchtime=1x -test.cpu=1 -test.benchmem -bench-engines=jswani`,
alternating each pair's order.

The full suite with Test262 and the targeted object/array/cache race tests
passed. All 19 comparison fixture outputs matched the JIT-off go-quickjs
interpreter.
