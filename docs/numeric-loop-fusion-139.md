# Numeric loop fusion (Issue #139)

[日本語版はこちら](numeric-loop-fusion-139-ja.md)

## Goal

Beat the go-quickjs **interpreter** (no JIT) on the Mandelbrot benchmark.
Issue #132's spike showed that translating instruction handlers to
assembly only improves the per-instruction cost to 0.79–0.87x, because
the gap lives in the code representation, not in the handler language.
This change attacks the representation side: it extends the numeric
block fusion (expressions) to whole loops.

## Starting point (measured on this VM, linux/amd64, Go 1.27.3)

- benchmarks/compare, BenchmarkMandelbrot: jswani 404.5 ms/op,
  go-quickjs interpreter 162.9 ms/op (a 2.48x gap).
- CPU profile: `(*numericBlock).exec` accounted for 67.6% (cumulative).
- opcount (mandelbrot.js, 16,028,186 instructions): one inner-loop
  iteration is exactly 4 dispatches — the body numericBlock (including
  the escape comparison), jneP, regIncDec, regCmpJump. The inner loop
  runs about 3.9M iterations, about 97% of all dispatches, at roughly
  100 ns per iteration all-in. The floating-point arithmetic itself is
  not dominant; per-iteration guard re-checks, slot round trips, Value
  conversions and dispatch are.

## Design

`fuseNumericLoops` (jswani/compiler_loopfuse.go) runs at the end of
`fuseRegOps`, after `threadLoopEnds`. It recognises the bytecode shape
the compiler and the earlier fusion passes produce for

```js
for (i = ...; i < bound; i++) {
    <numeric slot assignments>
    if (<numeric comparison>) { flag = true; break }
}
```

and replaces only the loop-head test with a `numericLoop` instruction
(jswani/vm_numeric_loop.go). Every original instruction stays in
place, so any guard failure delegates to the replaced test instruction
and the original sequence — including the numeric block's own
deoptimisation — runs unchanged. The pattern is purely structural: it
names no variables and no specific program.

Eligibility (v1, deliberately narrow):

- the head test is a regCmpJump / regCmpJumpK in jneP form over a plain
  stack local (the induction variable) and a loop-invariant bound: a
  constant, a different stack local, or an argument slot (rkLex with a
  negative index, which provably never aliases the local frame region);
- the body is a single numericBlock whose terminal operation is a
  comparison it pushes, whose inputs are numeric slots and constants
  only, and which writes at least one numeric slot;
- the pushed comparison feeds a jneP to the update, followed by either
  a bare jump to the loop exit or the escape sequence
  loadVal(bool) / storeStackP / jump to the same exit, with the flag
  slot aliasing neither the induction variable nor the bound;
- the update is a regIncDec on the induction variable (+1 for
  rLt/rLte, -1 for rGt/rGte) whose threaded regLoopJump jumps back to
  the head with identical operands.

Execution:

- Entry guards run once: induction variable and bound must read as
  numbers, and every block input must be numeric. After that the
  invariant cannot break — the body is pure float arithmetic, which
  always yields float64 values.
- Loop-carried slots are forwarded in the register file: at each
  iteration start, a carried input register takes the register of the
  block's last write to its slot. Invariant inputs are loaded once.
- The induction variable is tracked as float64 plus a was-int flag, so
  write-back reproduces regIncDec's int/float behaviour exactly
  (including the 2^53 boundary, where JS number semantics is float64
  anyway).
- Write-back happens only when at least one iteration ran, so a loop
  whose test fails immediately leaves every slot untouched, exactly
  like the original test's false path.
- Every 1024 iterations the instruction commits its state and returns
  with the pc still at the loop head, keeping interrupt and profiler
  polling latency bounded like the ordinary dispatch loop.
- `setNumSlot` advances the pc once per write; writeBack saves and
  restores the pc around the slot writes instead of compensating with
  a skip count.

### Wide operations

The first fused version still interpreted the block's SSA operation
list and cost about 34.5 ns per iteration in a pure-loop micro test
(3M iterations): the per-operation dispatch and register round-trips
dominated, not the flops (an unsafe-pointer variant and an
index-based loop changed nothing; cross-iteration forwarding of the
escape squares saved only about 2 of 10 operations and measured
194 → 191 ms on Mandelbrot).

So the block's operations are combined at fusion time into wide
expression-tree operations (`buildWideOps`): an operation is absorbed
into its consumer when its register has exactly one use and no
external use (block write, compare operand, loop-carried source).
Shapes cover up to four primitive operations per dispatch (BIN, T1L,
T1R, T2, L3, R3, T2L, T2R). The operation tree of every value is
preserved exactly, so IEEE 754 results — NaN, infinities, signed
zero — are unchanged. The Mandelbrot body collapses from 10
operations to 3 wide operations.

## Results

All measurements on this VM (linux/amd64, Go 1.27.3). Checksum
274590562 verified.

Head-to-head, benchmarks/compare BenchmarkMandelbrot (benchtime=3x,
engines jswani,quickjs), five interleaved rounds:

| round | jswani (ms/op) | go-quickjs interpreter (ms/op) |
|---|---|---|
| 1 | 159.7 | 168.6 |
| 2 | 165.9 | 166.1 |
| 3 | 161.3 | 163.8 |
| 4 | 228.2 | 276.0 |
| 5 | 224.2 | 245.1 |
| median | **165.9** | **168.6** |

jswani wins all five rounds and the median (ratio 0.984) — a win, but
a narrow one. This VM's benchmark noise is large: rounds 4–5 inflated
both engines by 40–60%. In quieter conditions jswani measured
145–158 ms/op (standalone benchmarks package) against the interpreter's
163–169 ms/op. The claim is therefore "faster than the go-quickjs
interpreter on Mandelbrot on this machine, by a small margin", nothing
stronger. The JIT build is a different league and is not claimed.

Against the previous main (standalone benchmarks, benchtime=3x):
Mandelbrot 420 → 145 ms/op (0.345x). A pure fused-loop micro test
(3M iterations of a bounded orbit, one loop entry) runs at about
21.7 ns per iteration, down from about 83 ns unfused and about
100 ns per iteration all-in before this change.

All-19-benchmark regression check (main vs this branch, benchtime=3x):
no regressions outside noise. NSieve improved to 0.926x (one of its
loops also fuses). StringOps showed 1.349x in one run, but interleaved
re-runs (main 1187/1112/1127 ms vs branch 1089/1095/1124 ms) showed
that was VM noise.

Full test suite including Test262 passes (`go test ./jswani`, 94.9s),
as do `go vet ./...` and the race detector over the new tests.

Mutation testing (each mutation applied, TestNumericLoop run, then
restored from a backup copy):

- `applyNumOp` '+' → '−': detected.
- loop test rLt '<' → '<=': detected.
- carried copies removed from the executor: detected.
- carried-source external marking dropped from `buildWideOps`:
  survived — but that mutation is a no-op, because carried sources are
  the block's last-write registers, which the block-writes marking
  already covers. The line stays as redundant defence.

## Costs and limits

- The fusion is one more compiler pass that must track the exact
  bytecode shapes of four earlier passes; shape drift turns it off
  silently (the emission tests pin the current shapes).
- Only the narrow loop shape above is fused. Loops whose bodies read
  the induction variable, use `continue`, call functions, touch
  properties, or write stack (non-numeric-slot) locals stay on the
  ordinary path.
- The wide-operation shapes are a fixed menu; deeper expression trees
  fall back to more, narrower operations rather than failing.
- Debugging: a fused loop appears as one instruction in code dumps,
  and the profiler attributes its time to the loop head.

## Tests

`jswani/numeric_loop_internal_test.go`: emission (positive and
negative shapes), a differential suite run with fusion off and on
(NaN bounds and bodies, infinities, division by zero, -0, the 2^53
induction boundary, fractional induction, string and BigInt bounds,
TDZ, zero iterations, chunked long loops, generators, nested loops),
an interrupt test, and a shared-program concurrency test.
