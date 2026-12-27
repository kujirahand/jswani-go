# NaN-boxing spike (Issue #224, candidate 2)

[Japanese version](value-nanbox-spike-224-ja.md)

## Question

Issue #224 candidate 2 asked what removing the current value
representation's overhead would buy. Note the starting point is
*not* the old interface `Value`: Issue #37 already replaced it
with a 16-byte tagged struct `{p unsafe.Pointer, bits uint64}`
(`jswani/value_repr.go`), which allocates nothing for numbers.
The spike therefore compares that struct against a NaN-boxed
float64, on numeric kernels only.

The spike code is in `docs/spikes/nanbox/` (a standalone module;
run `go test ./...` to verify results, then `go test -bench . -run '^$'` there).

## Kernels

- **Array**: streaming read of 1M mixed int/float values with a
  multiply-accumulate (current `Value` with its `kind()` anchor
  check vs NaN-boxed vs raw `[]float64`).
- **NBody-like**: 2,000 bodies with 7 numeric fields each; the
  inner loop reads positions/masses and read-modify-writes
  velocities through the value cells — the pattern the real
  NBody benchmark spends its time in.

## Measurement correction (2026-12-24)

The original PR #225 measurements did not compare equivalent work.

- The array benchmarks discarded their result with `_ = sink`.
  Disassembly on Go 1.27.3 / Linux amd64 shows that the timed
  multiply and add were eliminated. The original "~1.0x" and
  memory-bound conclusions are withdrawn. The old Mac results
  used the same source and need rerunning; elimination on Mac
  has not been verified.
- The raw array used `i*0.5` for every element. All three mixed
  implementations now use integer-valued `i` every third element
  and `i*0.5` otherwise. `BenchmarkNanFloatArray` is a separate
  float-only reference.
- Only the raw NBody-like bodies started with zero velocities.
  All three representations now start with the same fields.
  Both kernels publish their result to a package-level sink
  outside the timed region.
- Regression tests compare mixed array inputs and checksums,
  and every field of 5 and 2,000 bodies at initialization and
  after each of three steps.

Disassembly of the corrected binary confirms timed `MULSD` and
`ADDSD` in all four array benchmarks.

Illustrative rerun (Go 1.27.3, Linux amd64, AMD EPYC 9V74,
CPU 6 pinned, GOMAXPROCS=1, 200ms per case, one fresh process
per case, all six permutations of the three representations).
Median (min–max), ms/op:

| Kernel | current 16B | NaN-boxed | raw float64 |
| --- | --- | --- | --- |
| Array | 30.6 (4.3–175.9) | 6.8 (2.0–16.1) | 11.5 (3.1–19.3) |
| NBody | 229.9 (75.0–385.9) | 213.7 (46.9–814.9) | 114.5 (27.7–620.4) |

Shared-host variability is too large to establish a speed ratio
or ranking. The historical Linux and Mac ratios are withdrawn.
Repeat on a quiet machine. Example reproduction:

```sh
cd docs/spikes/nanbox
go test ./...
GOMAXPROCS=1 go test -run '^$' -bench '^(Benchmark(Cur|Nan|Raw)Array|BenchmarkNBody(Cur|Nan|Raw))$' -benchtime=1s -count=6 -cpu=1 -benchmem
go test -c -o /tmp/nanbox-spike.test
go tool objdump -s 'Benchmark(Cur|Nan|Raw|NanFloat)Array$' /tmp/nanbox-spike.test
```

The NBody-like kernel updates velocities for 2,000 bodies at
fixed positions; it is not the actual JS NBody (five bodies
also updating positions). Whole-VM gains depend on dispatch,
guards and fallbacks as well as value storage. Measure real
NBody and SpectralNorm separately before choosing a VM design.

## The blocker: Go's GC

Full NaN-boxing encodes object pointers in NaN payloads, which
makes them **invisible to Go's GC** — exactly what Issue #37
recorded as a hard constraint ("never hold a pointer in a form
the GC cannot see"). A NaN-boxed object reference would not keep
the object alive. The usual workarounds all give the win back:

- A handle table (values hold an index into a root table) adds
  an indirection to every object access, and the table roots
  objects until entries are recycled.
- A parallel shadow slice of the pointers doubles the memory
  traffic the change was meant to halve.

Two further mismatches: a NaN-box int tag is 32-bit (or ints are
stored as doubles, exact only to 2^53), while the current
representation keeps full int64 payloads; and every `Value` in
the engine (stack, slots, stash, constants) changes size, so
this is a rewrite on the scale of Issue #37 itself.

## Conclusion

- Numeric storage may offer a speedup, but the magnitude is
  not established until stable corrected measurements and
  whole-program JS benchmarks are available.
- Full adoption faces the GC constraint independently of
  the performance results.
- The viable form is **numeric-only NaN-boxing**: number-only
  storage (numeric slots / fused temporaries, packed numeric
  arrays) can use plain float64 cells — no pointers are ever
  stored there, so the GC constraint does not apply — while the
  general `Value` stays the 16-byte tagged struct. This pairs
  with Issue #224 candidates 1 and 3 as the value-layer design
  for any second-generation or second-tier code, where new
  storage is introduced anyway.
