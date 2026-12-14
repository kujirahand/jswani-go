# Analysis of the performance gap with go-quickjs

[日本語版](speedup-research-quickjs-gap-ja.md)

For the integrated main measurements and handwritten register P0 from 2026-12-14,
see the [Issue 91 follow-up](issue91-followup.md). The figures below are historical.

In the `just bench` total, jswani is about 4x slower than go-quickjs (v0.46.0,
JIT off): 9,814 ms vs 2,433 ms. The gap is largest on numeric loops
(about 8-10x on FannkuchRedux / Mandelbrot / NBody / NSieve) and smallest on
string and regexp work (about 2-2.6x). This records an investigation made on
2026-12-12 (main `680fde4`).

## Conclusion

The gap is not allocation or GC. jswani loses on both **the number of
instructions executed** and **the dispatch cost per instruction**, and both
come from its structure: a stack machine dispatched through Go interface calls.

## 1. go-quickjs is not "the same Go"

- Per its README and sources (`docs/design.md`, `docs/register-interpreter.md`),
  its interpreter is a **register machine** (three-address code compiled
  straight from the AST) whose handlers are **generated assembly** for
  amd64/arm64 (`internal/vm/native_*.s`: 51 `.s` files, about 41,800 lines).
  The Go function table is only the portable fallback for other architectures.
- Its own docs state that a Go dispatch costs 3-4 ns against about 1 ns for
  generated handlers. Each handler does its own dispatch (threaded code),
  which also avoids the spills forced by Go's ABI having no callee-saved
  registers.
- Values are NaN-boxed into 16 bytes (`float64` plus a pointer); frames are
  windows into one contiguous slice, so calls allocate nothing. It also has
  loop-kernel instructions, feedback-driven ICs and dedicated evaluators for
  leaf functions (`pureCall`/`leafCall`).
- It keeps QuickJS's name, but its execution model is its own, after V8's
  Ignition; its README measures it faster than C QuickJS.

So the comparison is not with a plain Go interpreter but with a register
interpreter whose hot path is written in assembly.

## 2. Measurements of jswani

From `-benchtime=3x -cpuprofile` and `-tags jswani_opcount` (Apple Silicon):

| Benchmark | ms/op | instructions | ns/instr | allocs/op |
|---|---:|---:|---:|---:|
| Recursive | 508 | 119.1M | 4.3 | 45 |
| FannkuchRedux | 471 | 115.7M | 4.1 | 151 |
| NBody | 506 | — | — | 137 |

- **Allocation is no longer the problem.** Tens to a hundred-odd per op; GC does
  not show in the profiles. Earlier work (rounds 1-20 and the value
  representation change) has solved that.
- **About 4 ns per instruction is essentially the floor of Go interface
  dispatch.** `vm.run`'s own flat time is 27-33% (the loop, bounds checks,
  indirect call). Round 9's switch-dispatch experiment, which made things
  slower, confirmed that floor.
- **Most instructions only move data.** FannkuchRedux breakdown:

| Instruction | Share |
|---|---:|
| `loadStack` | 37.3% |
| `loadVal` | 6.7% |
| `storeStackP` | 6.0% |
| `initStackP` | 3.0% |
| `loadStackLex` | 1.9% |
| `storeStack` | 1.0% |
| **Loads/stores total** | **about 56%** |
| `jneP` + `jump` | 12.0% |

  A register machine names operands inside the instruction, so most of that
  56% disappears; compare-and-branch (`_op_lt` → `jneP`) becomes one
  instruction.

## 3. Decomposing the gap (rough)

- Instruction count: stack form → register form, about 1/2 to 1/3
- Dispatch: Go interface call (about 4 ns) → generated assembly (about 1-1.5 ns), about 1/3
- Multiplied, 4-10x, which matches what is measured. String/regexp benchmarks
  show a smaller gap because their time is spent in built-in bodies, not dispatch.

## 4. Options

1. **Move to register-form bytecode (largest effect, large job).** A compiler
   emitting three-address code from the AST and a VM running it. Even in pure
   Go, the instruction-count reduction (estimated 1.5-2.5x) is available.
   Numeric slots (rounds 4-6) and fused instructions (rounds 3, 12, 14, 15, 17)
   have been partial steps in this direction.
2. **More superinstructions (medium, incremental).** Keep the stack machine and
   add instructions that absorb `loadStack` (e.g. `ltLocalConstJne`,
   `incLocal`, binary ops on two locals), prioritized by the table above.
3. **Assembly handlers (largest effect, very high maintenance).** go-quickjs's
   route. It conflicts with jswani's pure-Go, portable aims; not recommended.
4. **Small `vm.run` loop fixes (small).** The per-instruction
   `atomic.LoadUint32` (interrupt), the profiler check every 100 instructions,
   and the double indirection through `vm.prg.code`. Expect a few percent.

Realistically: cut instruction count with 2 while designing 1 in a form where
old and new code generators can be selected per function.
