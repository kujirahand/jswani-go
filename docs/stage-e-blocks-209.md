# Stage E immediates inside numeric blocks (Issue #209)

[日本語版はこちら](stage-e-blocks-209-ja.md)

Follow-up to [the #119 decision](stage-e-blocks-119.md): the revisit
condition recorded there was "once blocks can consume immediate
operations". This change teaches `buildNumericBlock` to consume
`stageEImmediate`, so enabling Stage E (config 11) no longer splits
the fused assignment chains that numeric blocks rely on.

**The default does not change.** Stage E stays opt-in
(`JSWANI_STAGE_E=1`); this record only proves that config 11 now
coexists with numeric blocks. Flipping the default is a separate
decision.

## Change

In `buildNumericBlock` (jswani/compiler_numeric_block.go),
`*stageEImmediate` is now a block start candidate and a scannable
operation:

- the source becomes a block input: a slot input for `srcSlot`, or
  the SSA register already defined for that fusedTmp index
  (declined if undefined);
- the immediate becomes a constant input, ordered by `immFirst`;
- with an absorbed store (`store >= 0`) the instruction terminates
  the block at `pc + skip` as a slot store; a store carrying `push`
  is declined as a block, so the original instruction sequence
  performs the `push` (wording corrected on review);
- otherwise its result defines the destination register and the
  scan advances by `skip`, past the absorbed load slot.

One subtlety: `fuseNumericOps` leaves a srcSlot immediate in two
adjacent code slots (the absorbed load position and the operator
position) as the same pointer; only the first owns the skip count.
A srcSlot immediate is therefore consumed only when the next code
entry is the same instruction, so a block can never start at the
shadow copy. Guards are unchanged: every block input is validated
as a number before any op runs, otherwise the original stream
replays from the block's first instruction.

## Instruction counts (opcount, same binary, env-switched)

All 19 programs produce identical `__result` strings in all four
configurations. Executed-instruction totals:

| Config | Total | Mandelbrot | PartialSums | SpectralNorm |
|---|---:|---:|---:|---:|
| 00 | 701,212,680 | 67,595,735 | 54,053,415 | 59,575,659 |
| 10 | 688,041,578 | 63,349,893 | 48,569,895 | 56,871,659 |
| 01 | 603,249,074 | 4,120,119 | 25,852,455 | 59,575,659 |
| 11 | 600,492,508 | 4,100,119 | 25,852,455 | 56,871,659 |

In config 11, `numericBlock` executions match config 01 exactly
(Mandelbrot 160,400; PartialSums 1,566,720) and no `stageEImmediate`
remains loose in PartialSums. 15 of 19 programs have instruction
streams identical to config 01; the four that differ (Mandelbrot
−20,000, NBody −1, Sorting −32,565, SpectralNorm −2,704,000) all
execute fewer instructions. Before this change, config 11 executed
777M instructions in the #119 measurement and split both chains.

## Timing (development VM, GOMAXPROCS=1, same binary)

Medians of four rotated rounds, `-benchtime=1x`, summed over the
19 benchmarks:

| Config | Sum of medians |
|---|---:|
| 00 | 19,030.0 ms |
| 10 | 18,835.0 ms |
| 01 | 18,225.3 ms |
| 11 | 18,169.3 ms |

Config 11 vs the default 01: **−0.31%** overall. Mandelbrot
169.4 → 169.3 ms (−0.08%); a focused interleaved repeat
(7 rounds, `-benchtime=3x`) gave 157.5 → 156.8 ms (−0.4%).
PartialSums measured +1.79% in the four-round table and +0.2% in
the focused repeat (711.6 → 713.1 ms); its instruction stream is
identical between 01 and 11, so the delta is run-to-run noise on
this shared VM, not a code-path difference. SpectralNorm keeps
the Stage E gain: 835.1 → 789.7 ms (−5.4%). Per-benchmark wobble
in the remaining identical-stream programs (e.g. StringLarge
+4.4%, MapSet −6.4%) is likewise noise by construction: same
binary, same instructions, only the environment differs.

Allocations are unchanged between 01 and 11 (the change is
compile-time only).

## Verification

- New tests `jswani/numeric_block_stagee_internal_test.go`:
  `TestNumericBlockStageEChain` (assignment chain, immediate-first
  chain and the Mandelbrot inner loop form merged blocks with
  Stage E on, with no loose immediates in the chains),
  `TestNumericBlockStageEShadowDeclined` (a block never starts at
  the shadow copy), and `TestNumericBlockStageEDifferential`
  (20 sources, both-on vs both-off: strings, `valueOf` order,
  BigInt `TypeError`, value-context assignments, −0/NaN/Infinity).
- Mutation testing (before review): ignoring `immFirst` —
  killed; removing the shadow-copy guard — killed (by the
  hand-built shadow test); not advancing by `skip` — killed;
  dropping `push` on the terminal store — killed (by the
  value-context assignment cases).
- Full test suite including Test262: PASS, also with
  `JSWANI_STAGE_E=1`. `-race -short`: PASS. `go vet ./...`: clean.
