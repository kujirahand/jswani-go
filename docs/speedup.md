# Speedup log (Issue #5)

[日本語版はこちら](speedup-ja.md)

A concise record of the performance work on the jswani engine.
Measurements are allocations per operation (`go test -bench -benchmem
-benchtime=1x` on the development VM), the deterministic figure on a
shared VM; wall-clock times vary too much between runs to quote.
Full benchmark tables live in [benchmarks.md](benchmarks.md).

## Pass 1 — integer cache and cheaper float conversion (PR #17, merged 2026-12-11)

Found by CPU-profiling Mandelbrot and N-Body: `floatToValue` ≈32%,
`toNumeric` ≈22%, `runtime.convT64` ≈17% cumulative.

- **Small-integer cache**: `intToValue` only cached -256..-1, so 0 and
  positive integers allocated on every use. The cache now covers
  -256..1023.
- **Cheaper `floatToInt`**: `math.Trunc` replaced by a range check plus
  an `int64` round-trip (NaN and ±Inf fail the range check; the -0
  exclusion is kept).

Results (allocs/op): Recursive 32,582 → 162; FannkuchRedux
86,108 → 67,353; SpectralNorm -3.0%; NSieve -1.7%; PartialSums -1.2%.
Float-dominated benchmarks (Mandelbrot, N-Body) barely move in
allocations; their gain is CPU time only.

## Pass 2 — fast path for `Array.prototype.push` (PR #18, merged 2026-12-11)

Found by allocation-profiling ArrayOps: `generic_push` was a top
allocator, and push was the only common array method without a fast
path (pop already had one).

- A real `*arrayObject` with a writable length is now handled directly:
  the length is read from the object instead of the string-keyed
  `getStr("length")` / `setOwnStr("length", …)` round-trip. Element
  writes still go through `obj.self.setOwnIdx`, so prototype setters,
  extensibility checks and sparse-array conversion behave exactly as in
  `generic_push`. Other receivers still use `generic_push`.

Result (allocs/op): ArrayOps 3,752,888 → 3,311,285 (-11.8%); other
benchmarks unchanged within noise.

## Tried and dropped

- **Thinning the interrupt check** in `vm.run` (checking
  `vm.interrupted` every ~100 instructions instead of every
  instruction): breaks the established semantics that an interrupt
  raised inside a Go callback takes effect on the next instruction.
  Four existing interrupt tests fail and the captured stack position
  changes. Not adopted.

## Candidates not yet done

- Property access: repeated string-map lookups in `getProp` /
  `baseObject.getStr` (map hashing is roughly a fifth of N-Body /
  ObjectAccess profiles). Needs a cache design that stays correct
  under property addition, deletion and prototype mutation.
- Float boxing: non-integer results still allocate through
  `floatToValue` / interface conversion; this is the main cost left in
  Mandelbrot-class loops and likely needs a value-representation
  change, not a local fix.
