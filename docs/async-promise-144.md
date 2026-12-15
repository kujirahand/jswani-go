# Promise / async path speedups (Issue #144)

[日本語版はこちら](async-promise-144-ja.md)

## Goal

Beat the go-quickjs **interpreter** (no JIT) on the AsyncPromise
benchmark, the closest remaining benchmark after Mandelbrot
(Issue #139, won) and StringLarge (Issue #141, in progress in PR #142).

## Starting point (measured on this VM, linux/amd64, Go 1.27.3, main 2c1fd18)

- benchmarks/compare (benchtime=1x): jswani 1051.8 ms/op vs
  go-quickjs interpreter 686.3 ms/op — a 1.53x gap.
- 6,784,171 allocs/op, 660 MB/op: the benchmark is allocation-bound.
  GC/allocation helpers account for roughly 35% of the CPU profile.
- Section breakdown (5x-scaled variants, divided by 5): await chains
  ≈352 ms, then-chains ≈223 ms, Promise.all ≈384 ms, Promise.race
  ≈116 ms. The waste is spread over the whole promise/async path.

## What the profiles identified as jswani-specific waste

1. **The saved generator context was thrown away on every yield.**
   `generator.step()` reset `g.ctx` to the zero value before every
   suspend, so `vm.suspend` reallocated the stack/try/iter/ref copies
   every time. `suspend` also re-copied fusedTmp/slotGen per suspend.
2. **The job queue was a `[]func()` of closures.** Every reaction job
   cost a job closure, a second closure for `vm.try`, and a variadic
   argument slice. The reaction-job family was the largest single
   allocation site in the profile.
3. **Promise combinators went through JS-visible calls per element.**
   `Promise.all` / `Promise.race` (and the resolve step of `any` /
   `allSettled`) called the constructor's `resolve` and each element's
   `then` through full JS call machinery, and `all` created a native
   function object per element.
4. **Pending-reaction slices allocated per promise**, and `then()`
   handlers were stored as method values (one heap allocation per
   handler).

## Changes

- `vm.suspend` now always leaves the saved stack buffers at the
  correct length (truncating ones it does not refill), and
  `generator.step()` no longer zeroes the saved context, so the
  buffers keep their capacities and are reused across yields/awaits.
- The job queue is now `[]promiseJob`, a value struct. Reaction jobs
  carry the reaction and its argument; thenable jobs (rare) carry
  their fields instead of a closure. A new `vm.tryCall` runs a job
  callback without a caller-side closure.
- `jobCallback` can hold the callable `*Object` directly
  (`performPromiseThen` uses this for object handlers); the callable
  is resolved at call time, so no method value is materialised per
  `then()`.
- `Promise` keeps inline backing for the first pending reaction of
  each kind, so the common single-attachment case does not allocate
  a slice.
- Combinator fast paths: when the constructor is the intrinsic
  `Promise`, its `resolve` property still holds the intrinsic
  function, and an element is a *plain* promise (intrinsic prototype,
  no own `then`/`constructor`, and `Promise.prototype` still carries
  the intrinsic `then`/`constructor`), `all` and `race` attach
  internal reactions directly and every combinator calls
  `Runtime.promiseResolve` directly. Any deviation (subclass,
  overridden `Promise.resolve`, replaced `Promise.prototype.then`,
  own `then`, thenables, …) falls back to the previous generic path,
  and the observable order of lookups and calls is unchanged.

## Results (this VM, interleaved, benchtime=3x)

AsyncPromise, medians of the interleaved rounds:

| | before (main) | after | go-quickjs interpreter |
|---|---:|---:|---:|
| ms/op | 1157 | 927 (battle rounds: 954) | 724 |
| allocs/op | 6,784,392 | 4,863,143 | 5,217,965 |
| B/op | 660 MB | 546 MB | 448 MB |

- Against main: **0.80x the time, −28% allocations**.
- Against the go-quickjs interpreter: the gap narrowed from 1.53x to
  **≈1.3x — not a win**. The result string
  `9180000:22480994:162490265:11113382` matches.
- The remaining gap is no longer allocation count (jswani now
  allocates *fewer* objects than go-quickjs) but the per-operation
  cost of running many small JS function bodies (handlers, executors,
  async bodies) — the same call/dispatch wall measured by the
  Recursive benchmark (2.1x). Closing it would need the call path
  itself to get cheaper, which is a separate project.

## Regression check

All 19 benchmarks were re-measured; interleaved re-measurement of
the two largest apparent regressions (NSieve, JSON) showed parity
with main (medians within ~1%, i.e. VM noise). Mandelbrot still
beats the interpreter; StringLarge is unchanged relative to main
(the #142 work is separate). StringOps and Closure improved as side
effects in single runs but within noise in interleaved checks.

## Mutation testing

Four mutants, all detected (restored from backup copies):

1. `plainPromise`: own-property check removed → `TestPromiseCombinatorOwnThen` fails.
2. Job queue drained LIFO → `TestPromiseJobOrderPreserved` fails.
3. `vm.suspend`: try-stack truncation removed → generator/async tests hang (stale try frames loop); detected by timeout.
4. Promise.all fast path: reject reaction's capability dropped → `TestPromiseAllFastPathBasic` fails.

New tests live in `jswani/tests/promise_fastpath_test.go` and pin,
among others: combinator behaviour under a replaced
`Promise.prototype.then`, an overridden `Promise.resolve`, a Promise
subclass (species), an own `then` property, thenable resolution,
job ordering, and try/finally routing across suspends with changing
try depth (the stale-frame class mutant 3 belongs to).

## Verification

- `go vet ./...`, `go test -short ./...`: pass.
- Full `go test ./jswani` including Test262 (pinned suite): pass.
- Race detector on the new and existing promise/generator tests: pass.

## Model attribution

Design, implementation, measurement and verification were done by
the agent running this task directly; no external coding model was
delegated to for this change.
