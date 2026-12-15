# StringOps round 2: method specialisation in the fused call (Issue #158)

[日本語版はこちら](string-ops2-158-ja.md)

## Goal

Beat the go-quickjs **interpreter** (no JIT) on the StringOps
benchmark, picking up the item round 1 (`docs/string-ops-150.md`)
left as the next step: specialised bodies for individual string
methods inside the fused call instruction. **Result: not a win
yet** — the ratio improved from 1.36x to about 1.27x (jswani
523 ms against the interpreter's 410 ms, interleaved medians;
a controlled same-tree A/B against the base commit gives −4.7%).
The remaining gap is the VM's per-iteration dispatch floor, not
the method bodies, as analysed at the end.

## Starting point (this VM, linux/amd64, Go 1.27.3, main dee45a5)

Re-measured at the round's start: StringOps jswani 580 ms vs the
go-quickjs interpreter 431 ms (about 1.35x), 40.8 MB / 605k
allocations per run. The intervening JSON (#154) and ArrayOps
(#156) rounds did not move StringOps outside noise.

Section timings of string-ops.js as standalone scripts (CLI,
best of 3):

| Section | Time |
|---|---:|
| s5 slice / substring | 111 ms |
| s7 trim family | 110 ms |
| s9 startsWith / endsWith | 93 ms |
| s8 charCodeAt loop | 83 ms |
| s3 replace (regexp) | 66 ms |
| s4 indexOf / includes | 48 ms |
| s6 toUpperCase / toLowerCase | 40 ms |
| s1 split / join | 29 ms |
| s2 replace (string) | 19 ms |

A micro-measurement of the charCodeAt loop put the fused call's
surcharge at about 44 ns per call over the bare loop floor
(about 69 ns per iteration for `r += n` with a `text.length`
condition): worth attacking, but bounded.

## Design: specialisation inside stackStrCall

Round 1's fused instruction (`stackStrCall`) already resolves the
callee through the string inline cache and memoises
(callee, kind) atomically. Round 2 adds a compile-time `spec`
field to the instruction: when the call site's method name is one
of the specialisable names (charCodeAt, startsWith, endsWith,
slice, substring, trim, trimStart, trimEnd, and the legacy
aliases trimLeft/trimRight), the fused exec first tries a
specialised body. The discipline mirrors the generic fused path:

1. The receiver and **all** arguments are read first, in order.
   A throwing read (a TDZ slot) starts the throw and aborts,
   exactly as the generic path does — including arguments the
   method itself ignores, because evaluating them is observable.
   A non-pure read declines.
2. The callee is resolved through the existing IC/memo. The
   specialised body runs only for the resolved kind, dispatched
   on that kind: a swapped method (say `startsWith` replaced by
   `endsWith`) therefore executes the swapped method's body or
   declines to the generic path, never the site name's body.
   A user function, a getter-installed value or a deleted method
   resolves to a kind outside the set (or fails resolution) and
   declines.
3. Declining is always safe: nothing has been mutated yet, so
   the generic fused path (and behind it the original
   instruction sequence) re-reads and executes with full
   semantics.

No new memoisation was introduced: `spec` is fixed at fuse time
and never mutated, and callee resolution reuses round 1's atomic
memo, so a compiled Program shared by concurrent Runtimes gains
no new shared mutable state.

Specialised bodies:

- **charCodeAt**: the position gate (`strPosArg`) plus an
  inlined bounds check and `CharAt`, skipping the generic
  `argv` materialisation, the `callStringMethod` switch and the
  `toString` round-trip.
- **startsWith / endsWith**: when receiver and search string are
  both flat ASCII, the payloads are compared directly
  (`strings.HasPrefix`-equivalent); otherwise the body runs the
  same code-unit loop as the generic body.
- **slice / substring**: the same position conversions and
  clamping as the generic body, inlined.
- **trim / trimStart / trimEnd**: flat ASCII receivers run the
  same byte scan as `trimString`'s ASCII path (exact, because
  the remaining whitespace code points are non-ASCII); any other
  receiver representation declines.

## Spike course and what was not done

- **Stage 1** (charCodeAt, startsWith/endsWith): a same-session
  measurement showed −11%, well over the 5% continuation bar, so
  the direction continued. (The formal duel later showed part of
  that figure was inter-session drift; see below.)
- **Stage 2** (slice/substring, trim family): only about −1% on
  top — the bodies themselves (substring view construction,
  register-operand argument evaluation) dominate there. The
  bodies are general and low-risk, so they stay.
- **indexOf search algorithm (BMH)**: rejected by measurement.
  A Boyer-Moore-Horspool scan beat `strings.Index` by about 20%
  on the benchmark's pattern (short haystack, dense first byte),
  but lost badly on long texts (skip-table construction and no
  SIMD byte search: 210 ns vs 18 ns for a present needle,
  11.8 µs vs 6.2 µs for an absent one). A general replacement
  would regress real workloads.
- **Folding charCodeAt into the surrounding numeric expression**
  (the `[loadNumSlot][call][_toNum][add][storeNumSlot]` chain):
  estimated at about 15–17 ms (about 3%), against a deep
  intervention in the numeric capture machinery that the
  Mandelbrot win depends on. It would not reach a win
  (about 1.15x at best), so it was not attempted.
- **indexOf/includes/lastIndexOf specialisation**: estimated
  under 0.5%; not worth the extra specialised-body surface.

## Formal measurement

Protocol: compare harness, `benchtime=1x`, engines interleaved.

- Controlled A/B (same tree, the change toggled by `git stash`,
  alternating, 10 samples each): base 548.6 ms → specialised
  523.0 ms = **−4.7%**. Allocations unchanged (605k, 40.7 MB).
- Duel (9 interleaved samples each): jswani 523 ms vs the
  go-quickjs interpreter 410 ms = **about 1.27x — not a win**.
  Round 1 ended at 1.36x.
- The benchmark's expected result string is unchanged.
- All-19 regression pass (jswani, medians of 3): StringOps
  −7.2%, StringLarge −4.4%; every other benchmark's delta is
  within the ±5–8% drift band observed this session on
  benchmarks that contain no string method calls at all
  (allocations and B/op identical everywhere). Mandelbrot
  against the interpreter stays at parity or better
  (medians 171.6 vs 174.9 ms).

An honest note on the stage measurements: the −11% seen during
the spike was measured against a baseline taken in an earlier,
slower session. Only the controlled A/B above is quoted as the
effect size.

## Semantics tests and mutation testing

`jswani/tests/string_spec_test.go` was written **before** the
implementation and passes on the base commit. It pins, per
method: warm-site prototype swaps (to a sibling method, to a
user function, to a getter, after `delete`), argument objects
whose `valueOf` runs exactly once, evaluation order with a swap
mid-evaluation, TDZ arguments (including ignored extra
arguments), surrogate pairs, rope receivers, boxed and numeric
receivers, RegExp arguments, non-ASCII whitespace, and a
concurrent-Runtimes test over a shared specialised program.

One testing lesson: a call site reaches the specialised path
only from its second execution (the IC records on the first), so
one-shot test cases silently exercise the generic path. Two
mutants survived for exactly this reason until loop-warmed cases
were added.

Mutation testing of `jswani/compiler_strcall.go` (restore by
backup copy): 4 of 5 mutants killed — inverted ASCII payload
comparison (startsWith), `>=`→`>` in the charCodeAt bounds
check, skipping the read of ignored extra arguments, and
removing the substring argument swap. The survivor — removing
the `kind == spec` agreement check — was analysed as not
load-bearing: the specialised entry re-dispatches on the
*resolved* kind, so a swapped method still runs its own body or
declines. The check is kept as a guard that keeps the invariant
local and obvious.

## Verification

- `go vet ./...` clean; `go test -short ./...` all pass;
  `go test ./jswani ./jswani/tests` all pass; the full Test262
  suite (TestTC39) passes.
- `-race` over the string test files, including both
  concurrent-Runtime sharing tests, passes.

## Residual analysis: what a win would still need

At 523 ms vs 410 ms, about 110 ms remains. Profiling the
specialised build shows the time spread across `vm.run`
dispatch (about 17% flat), the remaining generic string bodies
(indexOf's `strings.Index`, case conversion) and the loop
machinery itself. A single StringOps iteration is roughly
19–20 dispatched instructions; the specialised bodies removed
the *call* overhead, not the *dispatch* overhead. Closing the
rest needs loop-level fusion (folding a method call into the
surrounding numeric/register expression, or fewer, fatter
instructions per iteration) — the same structural wall recorded
for the assembly-handler spike (#132) and the Closure strategy
(#147). Method specialisation alone has reached its limit here;
the round's −4.7% and the StringLarge side improvement are what
it had to give.
