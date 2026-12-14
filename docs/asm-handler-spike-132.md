# Assembly Handler Hybrid Spike (Issue #132)

[日本語版はこちら](asm-handler-spike-132-ja.md)

## Summary

This spike evaluated the hybrid design from Issue #132 — generated
assembly instruction handlers on amd64/arm64 with a Go fallback — using
a small, isolated prototype. The production VM was **not** modified.

**Verdict against the issue's criteria: the continuation condition is
NOT met.** Semantic equivalence between the Go and assembly paths was
achieved and is covered by tests, but the per-instruction cost only
improved to **0.87× (LoopSum) / 0.79× (Mandelbrot kernel)** of the Go
path, far from the required "half or less". The prototype shows that
transplanting the current decode-and-switch dispatch into assembly is
not where go-quickjs's advantage comes from: its speed comes from
*threaded code* (pre-decoded operands, handler addresses embedded in
the instruction stream), which requires changing jswani's compiled
code representation — a different and much larger project than
"handlers in assembly". Recommendation: **stop this design here**; if
the direction is pursued at all, it needs a separate threaded-code
spike and an explicit decision to give up the single Go execution
model. The full-migration decision remains the user's.

## What was built

`jswani/internal/asmspike/` — an independent experimental package:

- A tiny float64 register kernel: 12 opcodes (load constant, move,
  add/sub/mul/div, negate, unconditional and conditional branches),
  each instruction packed into one `uint64` (opcode, dst, srcA, srcB,
  signed immediate).
- `RunGo`: a Go switch-dispatch interpreter (the reference, mirroring
  the production VM's dispatch style).
- `runAsm`: on amd64, a generated Plan 9 assembly loop
  (`kernel_amd64.s`, 136 lines) emitted by a generator
  (`gen/main.go`, 167 lines; regenerate with `go generate
  ./jswani/internal/asmspike`). On all other architectures `runAsm`
  falls back to `RunGo`.
- Sample kernel programs: a loop-sum and a Mandelbrot escape-time
  iteration, shared by tests and benchmarks.

The opcode selection is grounded in a fresh opcount profile
(`go test -tags jswani_opcount -run TestOpCounts -v ./benchmarks`,
643,595,425 instructions total across the suite):

| Benchmark | Top instructions |
| --- | --- |
| mandelbrot.js (16,028,186) | regIncDec 25.76%, numericBlock 25.36%, jneP 25.36%, loadVal 6.97% |
| nsieve.js (26,003,229) | setElemLocalK 29.51%, numStackBin 21.85%, regLoopJump 20.90%, regIncDec 18.17%, elemJumpFalse 8.61% |
| fannkuch-redux.js (41,069,086) | regIncDec 13.42%, loadStackPair 10.87%, loadVal 10.23%, _setElemP 10.03%, regGetElem 9.63% |

Register load/store, numeric arithmetic and compare-and-branch loop
control dominate the numeric hot loops, so the kernel covers exactly
those families. Element/property access (the other large share) needs
the real VM's value representation and object model and is out of
scope for a dispatch-cost spike.

## Measurements

Environment: linux/amd64, Go 1.27.3, shared-CPU VM (numbers are
indicative, not lab-grade). Method: Go and assembly benchmarks
interleaved in the same process invocation, 5 rounds,
`-benchtime 20000x`, medians reported. Both paths: 0 B/op, 0 allocs/op.

### LoopSum kernel (5,006 instructions per run, n = 1000)

| Path | ns/op (5 runs) | Median ns/op | ns/instr |
| --- | --- | --- | --- |
| Go | 18441, 19709, 18672, 19256, 18390 | 18,672 | 3.73 |
| Asm | 16262, 16303, 16387, 16163, 16289 | 16,289 | 3.25 |

Ratio asm/go = **0.87**.

### Mandelbrot kernel (one point, maxIter = 100)

| Path | ns/op (5 runs) | Median ns/op |
| --- | --- | --- |
| Go | 4308, 4306, 4368, 4367, 4362 | 4,362 |
| Asm | 3455, 3431, 3410, 3432, 3456 | 3,432 |

Ratio asm/go = **0.79**.

### Production benchmarks (reference only — spike not integrated)

Single run, `-benchtime 3x`, current main VM, unchanged by this spike:

| Benchmark | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| Mandelbrot | 413,657,236 | 2,730 | 15 |
| NSieve | 534,117,341 | 36,461,240 | 314 |
| FannkuchRedux | 613,000,082 | 10,136 | 89 |

These are whole-program figures for the existing VM. The kernel
numbers above are a proxy for dispatch cost only; they do not predict
whole-benchmark gains, and no integration was attempted, so no
before/after whole-benchmark comparison exists. That gap is itself
part of the result: even a hypothetical 0.87× dispatch would be
diluted further at whole-program level.

## Semantic equivalence

Tests compare full register files and results bit-for-bit between the
Go and assembly paths over:

- all arithmetic ops × a value grid including ±0, ±Inf, NaN, subnormals,
  `MaxFloat64`, overflow/underflow producers;
- pinned special cases: `1/0 = +Inf`, `1/-0 = -Inf`, `0/0 = NaN`,
  `Inf*0 = NaN`, `-0 - 0 = -0`, `-(+0) = -0`, `-(-0) = +0` (negation is
  a sign-bit flip in the generated assembly, not a subtraction);
- all conditional branches × the value grid, including the rule that
  any comparison with NaN is false (the assembly checks the parity
  flag after `UCOMISD`, which `UCOMISD` sets for unordered operands);
- 200 random straight-line programs and 50 random loop programs;
- the Mandelbrot kernel against a plain-Go reference loop.

All pass on amd64. The fallback path was verified by cross-compiling
(`GOARCH=arm64 go vet`, `GOARCH=386 go build`); it was not executed on
real arm64 hardware.

## Mutation testing

Three mutants were tried (restored from backup copies afterwards):

1. Generator: `OpMul` handler `MULSD` → `ADDSD`, regenerate.
   **Detected** — equivalence tests failed immediately.
2. Generator: `OpAdd` handler `ADDSD` → `SUBSD`, regenerate.
   **Detected by hang** — the assembly loop-sum never incremented its
   counter and the test ran until killed.
3. Go reference: `OpAdd` case `+` → `-`.
   **Detected by timeout** — same loop-increment mechanism, in the Go
   path (60 s test timeout).

Lesson recorded honestly: mutants that corrupt a loop increment are
only caught by timeout/hang, not by an assertion. A production native
path would need bounded-execution guards (the current VM gets its
interrupt checks from Go-level dispatch polling, which a native loop
does not have) — this is one of the Issue's listed risks, now observed
in miniature.

## Maintenance cost (observed)

- **Generator scale**: 167 lines of generator produce 136 lines of
  assembly for 12 simple opcodes. jswani has well over a hundred
  instruction forms with operand variants; a full generator is a
  project of its own, and every compiler/VM change would have to be
  mirrored in it.
- **Debugging**: the two genuine bugs found during the spike were in
  the Go-side program construction (jump offsets), and the assembly
  matched the Go reference throughout — encouraging. But mutant 2
  showed the failure mode of native code: a silent infinite loop with
  no stack trace and no watchdog. Crash/hang triage gets materially
  harder.
- **Go version / ABI tracking**: the spike used only the stable stack
  ABI with explicit frame offsets (`ret+72(FP)`). `go vet` validates
  the offsets, but the layout is hand-maintained and must be updated
  with the signature. The register ABI was not used; using it would
  raise both the gains and the tracking cost, and GC write barriers
  and pointer handling — irrelevant for this float64-only kernel —
  become central the moment handlers touch real JS values.
- **Dual maintenance**: semantics would live in two implementations
  forever, with the equivalence tests as the only guard. The fallback
  architecture works (one Go implementation, native as accelerator),
  but the test matrix doubles per architecture.
- **arm64**: not attempted. It would roughly double the assembly work
  and cannot be validated in this environment.

## Criterion check

| Criterion (from Issue #132) | Result |
| --- | --- |
| ns/instr drops to half or less of the Go path | **Not met** (0.87× / 0.79×) |
| Semantic equivalence can be guaranteed by tests | Met for the float64 kernel subset |
| Generator + dual-maintenance cost justified by the gain | Not at this gain level |

## Recommendation

Stop the "assembly handlers with the current code representation"
design. The measured bottleneck split is now clearer: with identical
decode-and-dispatch structure, assembly buys only ~15–20%. The
remaining gap to go-quickjs (~1–1.5 ns/instr) is attributable to
threaded code and pre-decoded operands, i.e. a compiler/code-format
change, not a handler-language change. Pursuing that is a separate
decision with a separate spike, and it gives up the "one Go execution
model" premise — the user's call, as the issue states.
