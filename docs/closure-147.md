# Closure speedups (Issue #147)

[日本語版はこちら](closure-147-ja.md)

## Goal

Close the gap to the go-quickjs **interpreter** (no JIT) on the
Closure benchmark. Prior rounds: Mandelbrot (Issue #139, won),
StringLarge (Issue #141, won), AsyncPromise (Issue #144, narrowed
1.53x → ~1.3x but not won).

## Starting point (measured on this VM, linux/amd64, Go 1.27.3, main 97527f0)

- benchmarks/compare (benchtime=3x): jswani 2,428 ms/op vs
  go-quickjs interpreter 1,085 ms/op in one series; in the calmer
  interleaved series below, main's median was 1,262 ms vs 672 ms
  (1.88x). This VM's load fluctuates a lot, so only interleaved
  medians are used for verdicts.
- 3.08M allocs/op, 588 MB/op. The allocation profile is concentrated
  in exactly two places: `Runtime.newFunc` (~57% of allocated
  objects) and `allocStash` (~43%).
  - ~1.72M function objects per op (240 B each: Object +
    funcObject). Creation also paid two generic `_put` calls for
    "length"/"name" (own-property lookup + slot append + shape
    transition map lookup each).
  - ~1.33M stashes per op (88 B + inline values). Most are
    semantically required: one per activation of a function or
    block that declares captured variables.
- Section split (jswani only, benchtime=3x): (1) counters 57 ms,
  (2) pipeline 433 ms, (3) block-let 137 ms, (4) compose 639 ms.
- Op counts: 44.2M instructions/op. Of 2.27M `call` instructions,
  1.72M took the Issue #78 callDirect fast path; the remaining
  876k were calls to stashing functions, which had to go through
  the generic vmCall path because callDirect only recognised
  `enterFuncStashless` as a program's first instruction.

## Changes

1. **Direct shape transition for function "length"/"name"**
   (`baseFuncObject.initLengthNameSlots`): a fresh function object
   provably has the empty shape, so init now transitions
   empty → +length → +name directly and writes the two inline
   slots, instead of two generic `_put` calls. If the transition is
   unavailable (e.g. the shape table is full), it falls back to
   `_put`, which demotes to dictionary mode exactly as before.
   This applies to every function kind created through
   `baseFuncObject.init` (plain, method, arrow, async, generator,
   native, ...).
2. **Direct enter for stashing functions** (`directEnterFunc`):
   `enterFunc.exec` was split into `enter` + pc advance, mirroring
   `enterFuncStashless.enter`. Programs whose code[0] is an
   `*enterFunc` now expose it as `Program.directEnterFunc`, and
   both `callDirect` and `_newCall` run it inline and resume at
   pc 1, skipping one interface dispatch and one instruction
   dispatch per call to a stashing function.

Both changes are general-purpose; nothing is specialised to the
benchmark. Observable semantics are pinned by new tests
(`jswani/tests/closure_fastpath_test.go`,
`jswani/closure_direct_internal_test.go`): length/name descriptors
and own-name ordering (including the pre-existing quirk that an
unmaterialised "prototype" is reported first by stringKeys),
lazy-prototype behaviour, redefinition of length/name, arrows and
methods having no own "prototype", counter factories, missing /
extra arguments, the arguments object, direct eval in a stashing
function, recursion, `new` on a stashing constructor, per-iteration
`let` bindings, and default/rest parameters.

## Results (this VM, interleaved, benchtime=3x, medians)

| Series | jswani main | jswani this PR | go-quickjs interp. |
|---|---:|---:|---:|
| Duel (compare) | 1,262 ms (3 rounds) | 1,136 ms (5 rounds) | 655–672 ms |
| Sections sum (jswani only) | 1,266 ms | 1,034 ms | — |

Section changes (jswani only): (1) 57→44 ms, (2) 433→397 ms,
(3) 137→126 ms, (4) 639→514 ms. The fast init alone took the full
benchmark from 1,398 to 1,079 ms in the jswani-only series
measured before the direct enter landed.

**Verdict: not a win.** The gap narrowed from 1.88x to ~1.73x
(duel medians), but the interpreter is still clearly ahead.

## Remaining gap

What is left is diffuse rather than concentrated:

- The per-closure function object (240 B) and the per-activation
  stash are semantically required allocations; together they keep
  GC pressure (mallocgc, scanning, write barriers) at roughly a
  fifth of the profile. Shrinking them means restructuring the
  object/stash layout, which affects the whole engine.
- Tiny closure bodies execute only a handful of instructions, so
  the per-call dispatch cost dominates — the same wall that
  AsyncPromise (Issue #144) hit, shared with Recursive.

## Verification

- Mutation testing (restored from backup copies): swapping the
  length/name slot values in `initLengthNameSlots` — detected;
  swapping the shape transition order (name before length) —
  detected; dropping `enterFuncObject` from the directEnterFunc
  branch of `callDirect` — detected. One attempted mutation
  (duplicating the `vm.pc = 1` assignment) was a no-op and
  survived trivially; it is recorded as such, not as a detection.
- `go vet ./...`, `go test -short ./...`, the full
  `go test ./jswani` including Test262, and race runs of the new
  and call-path tests: all pass.
- All-19-benchmark regression check (interleaved re-runs for the
  four benchmarks that first looked worse): no reproducible
  regression. Mandelbrot and StringLarge remain in their
  established win bands against the interpreter in spot checks
  (StringLarge won both spot rounds; Mandelbrot split 1–1,
  consistent with its narrow margin on main).
